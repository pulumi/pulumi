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
	"crypto/fips140"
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
	// stateVersionLegacy encrypts secrets directly with a key derived using PBKDF2-HMAC-SHA256 with 1,000,000
	// iterations and an 8 byte salt. States of this version are still read, but no longer created.
	stateVersionLegacy = "v1"
	// stateVersionPBKDF2 wraps a random data key with a key derived using PBKDF2-HMAC-SHA256 with 1,000,000
	// iterations and a 16byte salt. It is used in FIPS 140-3 mode, where Argon2id isn't an approved algorithm.
	stateVersionPBKDF2 = "v2"
	// stateVersionArgon2id wraps a random data key with a key derived using Argon2id with 64 MiB of memory, 3 passes
	// and 4 threads, RFC 9106's second recommended option, for environments that can't spare 2 GiB.
	stateVersionArgon2id = "v3"
)

const wrappedKeySaltBytes = 16

func defaultStateVersion() string {
	if fips140.Enabled() {
		return stateVersionPBKDF2
	}
	return stateVersionArgon2id
}

func deriveKey(version, phrase string, salt []byte) ([]byte, error) {
	switch version {
	case stateVersionLegacy, stateVersionPBKDF2:
		return pbkdf2.Key(sha256.New, phrase, salt, 1_000_000, config.SymmetricCrypterKeyBytes)
	case stateVersionArgon2id:
		return argon2.IDKey([]byte(phrase), salt, 3, 64*1024, 4, config.SymmetricCrypterKeyBytes), nil
	default:
		return nil, errors.New("unknown state version")
	}
}

// newState generates the state for a new passphrase secrets manager, using the default state version, and returns
// it with the crypter for the stack's secrets.
func newState(ctx context.Context, phrase string) (string, config.Crypter, error) {
	return newStateWithVersion(ctx, phrase, defaultStateVersion())
}

// newStateWithVersion generates a random data key and wraps it with a key derived from the passphrase using the
// algorithm the version stands for. The state has the form `<version>:<salt>:<wrapped data key>`.
func newStateWithVersion(ctx context.Context, phrase, version string) (string, config.Crypter, error) {
	contract.Requiref(version != stateVersionLegacy, "version", "legacy states can't be created")

	salt := make([]byte, wrappedKeySaltBytes)
	_, err := cryptorand.Read(salt)
	contract.AssertNoErrorf(err, "could not read from system random")

	dataKey := make([]byte, config.SymmetricCrypterKeyBytes)
	_, err = cryptorand.Read(dataKey)
	contract.AssertNoErrorf(err, "could not read from system random")

	wrappingKey, err := deriveKey(version, phrase, salt)
	if err != nil {
		return "", nil, fmt.Errorf("deriving key from passphrase: %w", err)
	}
	wrappedKey, err := config.NewSymmetricCrypter(wrappingKey).EncryptValue(ctx, string(dataKey))
	contract.AssertNoErrorf(err, "could not wrap data key")

	state := fmt.Sprintf("%s:%s:%s", version, base64.StdEncoding.EncodeToString(salt), wrappedKey)
	return state, config.NewSymmetricCrypter(dataKey), nil
}

// symmetricCrypterFromPhraseAndState returns the crypter for a stack's secrets from its passphrase and state. The
// state has the form `<version>:<salt>:<ciphertext>`. For legacy states the ciphertext is "pulumi" encrypted with
// the derived key, which also encrypts the secrets. For all other versions it is the wrapped data key.
func symmetricCrypterFromPhraseAndState(ctx context.Context, phrase string, state string) (config.Crypter, error) {
	splits := strings.SplitN(state, ":", 3)
	if len(splits) != 3 {
		return nil, errors.New("malformed state value")
	}
	version, encodedSalt, ciphertext := splits[0], splits[1], splits[2]
	if version != stateVersionLegacy && version != stateVersionPBKDF2 && version != stateVersionArgon2id {
		return nil, errors.New("unknown state version")
	}

	salt, err := base64.StdEncoding.DecodeString(encodedSalt)
	if err != nil {
		return nil, fmt.Errorf("malformed state value: %w", err)
	}
	if version != stateVersionLegacy && len(salt) != wrappedKeySaltBytes {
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

	if version == stateVersionLegacy {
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
