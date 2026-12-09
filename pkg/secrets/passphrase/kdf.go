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
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"

	"github.com/pulumi/pulumi/sdk/v3/go/common/resource/config"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/logging"
)

const v2SaltBytes = 16

// keyDerivation derives the key that wraps a stack's data key from its passphrase.
type keyDerivation interface {
	// name is the algorithm identifier stored in the state.
	name() string
	// params is the algorithm's parameter list stored in the state.
	params() string
	// deriveKey derives a key of config.SymmetricCrypterKeyBytes bytes.
	deriveKey(phrase string, salt []byte) ([]byte, error)
}

// argon2idKDF derives keys with Argon2id (RFC 9106).
type argon2idKDF struct {
	// memory is the memory cost in KiB.
	memory uint32
	// time is the number of passes over the memory.
	time uint32
	// threads is the degree of parallelism.
	threads uint8
}

func (k argon2idKDF) name() string {
	return "argon2id"
}

func (k argon2idKDF) params() string {
	return fmt.Sprintf("m=%d,t=%d,p=%d", k.memory, k.time, k.threads)
}

func (k argon2idKDF) deriveKey(phrase string, salt []byte) ([]byte, error) {
	return argon2.IDKey([]byte(phrase), salt, k.time, k.memory, k.threads, config.SymmetricCrypterKeyBytes), nil
}

// pbkdf2SHA256KDF derives keys with PBKDF2-HMAC-SHA256 (NIST SP 800-132).
type pbkdf2SHA256KDF struct {
	// iterations is the PBKDF2 iteration count.
	iterations int
}

func (k pbkdf2SHA256KDF) name() string {
	return "pbkdf2-sha256"
}

func (k pbkdf2SHA256KDF) params() string {
	return fmt.Sprintf("i=%d", k.iterations)
}

func (k pbkdf2SHA256KDF) deriveKey(phrase string, salt []byte) ([]byte, error) {
	return pbkdf2.Key(sha256.New, phrase, salt, k.iterations, config.SymmetricCrypterKeyBytes)
}

func defaultKDF() keyDerivation {
	if fips140.Enabled() {
		return pbkdf2SHA256KDF{iterations: 1_000_000}
	}
	// RFC 9106's second recommended option, for environments that can't spare 2 GiB.
	return argon2idKDF{memory: 64 * 1024, time: 3, threads: 4}
}

// paramBounds is the accepted range of a key derivation parameter.
type paramBounds struct {
	// min is the smallest accepted value.
	min uint64
	// max is the largest accepted value.
	max uint64
}

func parseKDFParams(params string, bounds map[string]paramBounds) (map[string]uint64, error) {
	values := make(map[string]uint64, len(bounds))
	for kv := range strings.SplitSeq(params, ",") {
		k, v, _ := strings.Cut(kv, "=")
		b, ok := bounds[k]
		if !ok {
			return nil, fmt.Errorf("unknown key derivation parameter %q", k)
		}
		if _, ok := values[k]; ok {
			return nil, fmt.Errorf("duplicate key derivation parameter %q", k)
		}
		n, err := strconv.ParseUint(v, 10, 64)
		if err != nil || n < b.min || n > b.max {
			return nil, fmt.Errorf("invalid key derivation parameter %q", kv)
		}
		values[k] = n
	}
	if len(values) != len(bounds) {
		return nil, fmt.Errorf("missing key derivation parameters in %q", params)
	}
	return values, nil
}

func parseKDF(name, params string) (keyDerivation, error) {
	switch name {
	case "argon2id":
		v, err := parseKDFParams(params, map[string]paramBounds{
			"m": {min: 8, max: 4 * 1024 * 1024},
			"t": {min: 1, max: 64},
			"p": {min: 1, max: 255},
		})
		if err != nil {
			return nil, err
		}
		return argon2idKDF{memory: uint32(v["m"]), time: uint32(v["t"]), threads: uint8(v["p"])}, nil
	case "pbkdf2-sha256":
		v, err := parseKDFParams(params, map[string]paramBounds{
			"i": {min: 1, max: 100_000_000},
		})
		if err != nil {
			return nil, err
		}
		return pbkdf2SHA256KDF{iterations: int(v["i"])}, nil
	default:
		return nil, fmt.Errorf("unknown key derivation function %q", name)
	}
}

// newV2State generates a random data key and wraps it with a key derived from the passphrase. The state has the form
// `v2:<kdf>:<kdf params>:<salt>:<wrapped data key>`.
func newV2State(ctx context.Context, phrase string, kdf keyDerivation) (string, config.Crypter, error) {
	salt := make([]byte, v2SaltBytes)
	_, err := cryptorand.Read(salt)
	contract.AssertNoErrorf(err, "could not read from system random")

	dataKey := make([]byte, config.SymmetricCrypterKeyBytes)
	_, err = cryptorand.Read(dataKey)
	contract.AssertNoErrorf(err, "could not read from system random")

	wrappingKey, err := kdf.deriveKey(phrase, salt)
	if err != nil {
		return "", nil, fmt.Errorf("deriving key from passphrase: %w", err)
	}
	wrappedKey, err := config.NewSymmetricCrypter(wrappingKey).EncryptValue(ctx, string(dataKey))
	contract.AssertNoErrorf(err, "could not wrap data key")

	state := fmt.Sprintf("v2:%s:%s:%s:%s",
		kdf.name(), kdf.params(), base64.StdEncoding.EncodeToString(salt), wrappedKey)
	return state, config.NewSymmetricCrypter(dataKey), nil
}

func symmetricCrypterFromPhraseAndV2State(
	ctx context.Context, phrase string, state string,
) (config.Crypter, error) {
	splits := strings.SplitN(state, ":", 5)
	if len(splits) != 5 {
		return nil, errors.New("malformed state value")
	}

	kdf, err := parseKDF(splits[1], splits[2])
	if err != nil {
		return nil, fmt.Errorf("malformed state value: %w", err)
	}

	salt, err := base64.StdEncoding.DecodeString(splits[3])
	if err != nil {
		return nil, fmt.Errorf("malformed state value: %w", err)
	}
	if len(salt) < v2SaltBytes {
		return nil, errors.New("malformed state value: salt is too short")
	}

	wrappingKey, err := kdf.deriveKey(phrase, salt)
	if err != nil {
		return nil, fmt.Errorf("deriving key from passphrase: %w", err)
	}
	dataKey, err := config.NewSymmetricCrypter(wrappingKey).DecryptValue(ctx, splits[4])
	if err != nil {
		logging.V(7).Infof("incorrect passphrase: %v", err)
		return nil, ErrIncorrectPassphrase
	}
	if len(dataKey) != config.SymmetricCrypterKeyBytes {
		return nil, errors.New("malformed state value: data key has the wrong length")
	}

	return config.NewSymmetricCrypter([]byte(dataKey)), nil
}
