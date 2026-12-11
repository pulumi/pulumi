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
	"encoding/base64"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/pulumi/pulumi/sdk/v3/go/common/resource/config"
)

const (
	legacyState      = "v1:fozI5u6B030=:v1:F+6ZduKKd8G0/V7L:PGMFeIzwobWRKmEAzUdaQHqC5mMRIQ=="
	legacyCiphertext = "v1:IJFHHV9lIb2YKIX/:8/EovyybeUONh8smvjbgtAF6whzy"
	pbkdf2State      = "v1:rFzmxBg3tOFb9EYwLU6+Xg==:v1:VMtP+Dqps9b+43fu:Cdsw+hU6j/uySJLiUzcm5Q8iEcMwxw=="
	pbkdf2Ciphertext = "v1:WDunYjM6dMLnM5b2:3WjkxdHq8pXbUCiLs0ZZtbLSGMmc"
	argon2idState    = "v2:MQPIWjpi62m8JRaiSILC+A==:" +
		"v1:uSEFLqpOWL+Wj3o9:Jdfyuv56jCOv9eA0AczRvzj8mBgQ9E0jyueIJCr20QajoXEvuElgRCDoJJxbb/TQ"
	argon2idCiphertext = "v1:veQXEF0Au4Ar4JL0:HvIlh8DfREaAkc34lG+2E/ed2V+A"
)

func TestStateDecryptsKnownCiphertext(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name       string
		state      string
		ciphertext string
	}{
		{"legacy", legacyState, legacyCiphertext},
		{"pbkdf2", pbkdf2State, pbkdf2Ciphertext},
		{"argon2id", argon2idState, argon2idCiphertext},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			crypter, err := symmetricCrypterFromPhraseAndState(t.Context(), "password", tt.state)
			require.NoError(t, err)
			plaintext, err := crypter.DecryptValue(t.Context(), tt.ciphertext)
			require.NoError(t, err)
			require.Equal(t, "hello", plaintext)

			_, err = symmetricCrypterFromPhraseAndState(t.Context(), "wrong", tt.state)
			require.ErrorIs(t, err, ErrIncorrectPassphrase)
		})
	}
}

func TestNewPassphraseSecretsManagerWritesV1State(t *testing.T) {
	t.Parallel()

	state, sm, err := NewPassphraseSecretsManager(t.Context(), "password")
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(state, stateVersionPBKDF2+":"), state)
	salt, err := base64.StdEncoding.DecodeString(strings.SplitN(state, ":", 3)[1])
	require.NoError(t, err)
	require.Len(t, salt, 16)

	ciphertext, err := sm.Encrypter().EncryptValue(t.Context(), "secret")
	require.NoError(t, err)
	crypter, err := symmetricCrypterFromPhraseAndState(t.Context(), "password", state)
	require.NoError(t, err)
	plaintext, err := crypter.DecryptValue(t.Context(), ciphertext)
	require.NoError(t, err)
	require.Equal(t, "secret", plaintext)
}

func TestV1StateReadableByOlderCLIs(t *testing.T) {
	t.Parallel()

	state, encrypter, err := newState(t.Context(), "password")
	require.NoError(t, err)
	ciphertext, err := encrypter.EncryptValue(t.Context(), "secret")
	require.NoError(t, err)

	splits := strings.SplitN(state, ":", 3)
	require.Equal(t, "v1", splits[0])
	salt, err := base64.StdEncoding.DecodeString(splits[1])
	require.NoError(t, err)
	decrypter := config.NewSymmetricCrypterFromPassphrase("password", salt)
	check, err := decrypter.DecryptValue(t.Context(), splits[2])
	require.NoError(t, err)
	require.Equal(t, "pulumi", check)
	plaintext, err := decrypter.DecryptValue(t.Context(), ciphertext)
	require.NoError(t, err)
	require.Equal(t, "secret", plaintext)
}

func TestStateRoundTrip(t *testing.T) {
	t.Parallel()

	for _, version := range []string{stateVersionPBKDF2, stateVersionArgon2id} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()

			state, encrypter, err := newStateWithVersion(t.Context(), "password", version)
			require.NoError(t, err)

			require.True(t, strings.HasPrefix(state, version+":"), state)
			salt, err := base64.StdEncoding.DecodeString(strings.SplitN(state, ":", 3)[1])
			require.NoError(t, err)
			require.Len(t, salt, 16)

			ciphertext, err := encrypter.EncryptValue(t.Context(), "secret")
			require.NoError(t, err)

			crypter, err := symmetricCrypterFromPhraseAndState(t.Context(), "password", state)
			require.NoError(t, err)
			plaintext, err := crypter.DecryptValue(t.Context(), ciphertext)
			require.NoError(t, err)
			require.Equal(t, "secret", plaintext)
		})
	}
}

func TestStateUsesRandomDataKey(t *testing.T) {
	t.Parallel()

	_, first, err := newStateWithVersion(t.Context(), "password", stateVersionArgon2id)
	require.NoError(t, err)
	_, second, err := newStateWithVersion(t.Context(), "password", stateVersionArgon2id)
	require.NoError(t, err)

	ciphertext, err := first.EncryptValue(t.Context(), "secret")
	require.NoError(t, err)
	_, err = second.DecryptValue(t.Context(), ciphertext)
	require.ErrorContains(t, err, "message authentication failed")
}

func TestStateSwappedVersion(t *testing.T) {
	t.Parallel()

	for _, state := range []string{
		stateVersionArgon2id + strings.TrimPrefix(pbkdf2State, stateVersionPBKDF2),
		stateVersionPBKDF2 + strings.TrimPrefix(argon2idState, stateVersionArgon2id),
	} {
		_, err := symmetricCrypterFromPhraseAndState(t.Context(), "password", state)
		require.ErrorIs(t, err, ErrIncorrectPassphrase, state)
	}
}

func TestStateMalformed(t *testing.T) {
	t.Parallel()

	wrapped := strings.SplitN(argon2idState, ":", 3)[2]
	for _, tt := range []struct {
		state string
		err   string
	}{
		{"v2:NG+PIFJOGIuGWfe9vr5HVA==", "malformed state value"},
		{"v3:NG+PIFJOGIuGWfe9vr5HVA==:" + wrapped, `unknown state version "v3"`},
		{"v3:fozI5u6B030=:" + wrapped, `unknown state version "v3"`},
		{"v1:!!!:" + wrapped, "malformed state value"},
		{"v2:fozI5u6B030=:" + wrapped, "salt has the wrong length"},
		{"v2:MQPIWjpi62m8JRaiSILC+AA=:" + wrapped, "salt has the wrong length"},
		{"v2:!!!:" + wrapped, "malformed state value"},
	} {
		_, err := symmetricCrypterFromPhraseAndState(t.Context(), "password", tt.state)
		require.ErrorContains(t, err, tt.err, tt.state)
		require.NotErrorIs(t, err, ErrIncorrectPassphrase, tt.state)
	}
}
