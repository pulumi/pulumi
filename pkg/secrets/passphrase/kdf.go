// Copyright 2026, Pulumi Corporation.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package passphrase

import (
	"context"
	"crypto/pbkdf2"
	cryptorand "crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"

	"github.com/pulumi/pulumi/sdk/v3/go/common/resource/config"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/logging"
)

const (
	// stateVersionPBKDF2 encrypts secrets directly with a key derived using PBKDF2-HMAC-SHA256 with 1,000,000
	// iterations. New states use a 16 byte salt, older states an 8 byte salt.
	stateVersionPBKDF2 = "v1"
	// stateVersionArgon2id wraps a random data key with a key derived using Argon2id with 64 MiB of memory, 3 passes
	// and 4 threads, RFC 9106's second recommended option, for environments that can't spare 2 GiB.
	stateVersionArgon2id = "v2"
)

const saltBytes = 16

func deriveKey(version, phrase string, salt []byte) ([]byte, error) {
	switch version {
	case stateVersionPBKDF2:
		return pbkdf2.Key(sha256.New, phrase, salt, 1_000_000, config.SymmetricCrypterKeyBytes)
	case stateVersionArgon2id:
		return argon2.IDKey([]byte(phrase), salt, 3, 64*1024, 4, config.SymmetricCrypterKeyBytes), nil
	default:
		return nil, fmt.Errorf("unknown state version %q", version)
	}
}

// newState generates the state for a new passphrase secrets manager and returns it with the crypter for the stack's
// secrets. It creates v1 states, so CLIs that can't read v2 states yet can still use the stack.
func newState(ctx context.Context, phrase string) (string, config.Crypter, error) {
	return newStateWithVersion(ctx, phrase, stateVersionPBKDF2)
}

// newStateWithVersion generates a state of the given version. The state has the form `<version>:<salt>:<ciphertext>`.
// For v1 the ciphertext is "pulumi" encrypted with the key derived from the passphrase, which also encrypts the
// secrets. For v2 it is a random data key wrapped with the key derived from the passphrase.
func newStateWithVersion(ctx context.Context, phrase, version string) (string, config.Crypter, error) {
	salt := make([]byte, saltBytes)
	_, err := cryptorand.Read(salt)
	contract.AssertNoErrorf(err, "could not read from system random")

	key, err := deriveKey(version, phrase, salt)
	if err != nil {
		return "", nil, fmt.Errorf("deriving key from passphrase: %w", err)
	}
	crypter := config.NewSymmetricCrypter(key)

	plaintext := "pulumi"
	if version == stateVersionArgon2id {
		dataKey := make([]byte, config.SymmetricCrypterKeyBytes)
		_, err = cryptorand.Read(dataKey)
		contract.AssertNoErrorf(err, "could not read from system random")
		plaintext = string(dataKey)
	}
	ciphertext, err := crypter.EncryptValue(ctx, plaintext)
	contract.AssertNoErrorf(err, "could not encrypt state")

	state := fmt.Sprintf("%s:%s:%s", version, base64.StdEncoding.EncodeToString(salt), ciphertext)
	if version == stateVersionArgon2id {
		crypter = config.NewSymmetricCrypter([]byte(plaintext))
	}
	return state, crypter, nil
}

// symmetricCrypterFromPhraseAndState returns the crypter for a stack's secrets from its passphrase and state. See
// newStateWithVersion for the format of the state.
func symmetricCrypterFromPhraseAndState(ctx context.Context, phrase string, state string) (config.Crypter, error) {
	splits := strings.SplitN(state, ":", 3)
	if len(splits) != 3 {
		return nil, errors.New("malformed state value")
	}
	version, encodedSalt, ciphertext := splits[0], splits[1], splits[2]
	if version != stateVersionPBKDF2 && version != stateVersionArgon2id {
		return nil, fmt.Errorf("unknown state version %q", version)
	}

	salt, err := base64.StdEncoding.DecodeString(encodedSalt)
	if err != nil {
		return nil, fmt.Errorf("malformed state value: %w", err)
	}
	if version == stateVersionArgon2id && len(salt) != saltBytes {
		return nil, errors.New("malformed state value: salt has the wrong length")
	}

	key, err := deriveKey(version, phrase, salt)
	if err != nil {
		return nil, err
	}
	crypter := config.NewSymmetricCrypter(key)
	plaintext, err := crypter.DecryptValue(ctx, ciphertext)
	if err != nil {
		logging.V(7).Infof("incorrect passphrase: %v", err)
		return nil, ErrIncorrectPassphrase
	}

	if version == stateVersionPBKDF2 {
		if plaintext != "pulumi" {
			return nil, ErrIncorrectPassphrase
		}
		return crypter, nil
	}

	if len(plaintext) != config.SymmetricCrypterKeyBytes {
		return nil, errors.New("malformed state value: data key has the wrong length")
	}
	return config.NewSymmetricCrypter([]byte(plaintext)), nil
}
