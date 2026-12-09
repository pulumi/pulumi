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
	"crypto/fips140"
	"encoding/base64"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	argon2idV2State = "v2:argon2id:m=64,t=1,p=1:NG+PIFJOGIuGWfe9vr5HVA==:" +
		"v1:NF3UCy27kNmXihnv:qfKTo0JEaD0GC/WmDnKx01o85JPcNNA9ZVysUi1OV/0T56UCnUHFPQRSo0l4ikhq"
	argon2idV2Ciphertext = "v1:bbsw8gUv4YjxThpo:5lrbutTvvMGM384k03ZLGlORabZC"
	pbkdf2V2State        = "v2:pbkdf2-sha256:i=1000:vr5B5wmyBPSn69DJifxJIQ==:" +
		"v1:Cuq+moYNQ5TTWLvN:OnZcEB3RBD+S5IEKJCq9rx1KZ/Tl6FD/83jefcnN+N2zVX9Ui7Noc4F5oUNGmF3+"
	pbkdf2V2Ciphertext = "v1:19Jb3lFgFErRttF1:yX0Wt3fGNxkEhh/0SXYlw0efRbT9"
)

func TestV2StateDecryptsKnownCiphertext(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name       string
		state      string
		ciphertext string
	}{
		{"argon2id", argon2idV2State, argon2idV2Ciphertext},
		{"pbkdf2-sha256", pbkdf2V2State, pbkdf2V2Ciphertext},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			crypter, err := symmetricCrypterFromPhraseAndState(t.Context(), "password", tt.state)
			require.NoError(t, err)
			plaintext, err := crypter.DecryptValue(t.Context(), tt.ciphertext)
			require.NoError(t, err)
			require.Equal(t, "hello", plaintext)
		})
	}
}

func TestNewPassphraseSecretsManagerWritesV2State(t *testing.T) {
	t.Parallel()

	state, sm, err := NewPassphraseSecretsManager(t.Context(), "password")
	require.NoError(t, err)
	kdf := defaultKDF()
	require.True(t, strings.HasPrefix(state, "v2:"+kdf.name()+":"+kdf.params()+":"), state)

	ciphertext, err := sm.Encrypter().EncryptValue(t.Context(), "secret")
	require.NoError(t, err)
	crypter, err := symmetricCrypterFromPhraseAndState(t.Context(), "password", state)
	require.NoError(t, err)
	plaintext, err := crypter.DecryptValue(t.Context(), ciphertext)
	require.NoError(t, err)
	require.Equal(t, "secret", plaintext)
}

func TestV2StateRoundTrip(t *testing.T) {
	t.Parallel()

	for _, kdf := range []keyDerivation{
		argon2idKDF{memory: 64, time: 1, threads: 1},
		pbkdf2SHA256KDF{iterations: 1000},
	} {
		t.Run(kdf.name(), func(t *testing.T) {
			t.Parallel()

			state, encrypter, err := newV2State(t.Context(), "password", kdf)
			require.NoError(t, err)

			require.True(t, strings.HasPrefix(state, "v2:"+kdf.name()+":"+kdf.params()+":"), state)
			salt, err := base64.StdEncoding.DecodeString(strings.SplitN(state, ":", 5)[3])
			require.NoError(t, err)
			require.Len(t, salt, 16)

			ciphertext, err := encrypter.EncryptValue(t.Context(), "secret")
			require.NoError(t, err)

			crypter, err := symmetricCrypterFromPhraseAndState(t.Context(), "password", state)
			require.NoError(t, err)
			plaintext, err := crypter.DecryptValue(t.Context(), ciphertext)
			require.NoError(t, err)
			require.Equal(t, "secret", plaintext)

			_, err = symmetricCrypterFromPhraseAndState(t.Context(), "wrong", state)
			require.ErrorIs(t, err, ErrIncorrectPassphrase)
		})
	}
}

func TestV2StateUsesRandomDataKey(t *testing.T) {
	t.Parallel()

	kdf := argon2idKDF{memory: 64, time: 1, threads: 1}
	_, first, err := newV2State(t.Context(), "password", kdf)
	require.NoError(t, err)
	_, second, err := newV2State(t.Context(), "password", kdf)
	require.NoError(t, err)

	ciphertext, err := first.EncryptValue(t.Context(), "secret")
	require.NoError(t, err)
	_, err = second.DecryptValue(t.Context(), ciphertext)
	require.ErrorContains(t, err, "message authentication failed")
}

func TestV2StateTamperedParams(t *testing.T) {
	t.Parallel()

	for _, state := range []string{
		strings.Replace(argon2idV2State, "m=64", "m=72", 1),
		strings.Replace(argon2idV2State, "t=1", "t=2", 1),
		strings.Replace(argon2idV2State, "p=1", "p=2", 1),
		strings.Replace(pbkdf2V2State, "i=1000", "i=1001", 1),
	} {
		_, err := symmetricCrypterFromPhraseAndState(t.Context(), "password", state)
		require.ErrorIs(t, err, ErrIncorrectPassphrase, state)
	}
}

func TestV2StateMalformed(t *testing.T) {
	t.Parallel()

	const salt = "NG+PIFJOGIuGWfe9vr5HVA=="
	const wrapped = "v1:NF3UCy27kNmXihnv:qfKTo0JEaD0GC/WmDnKx01o85JPcNNA9ZVysUi1OV/0T56UCnUHFPQRSo0l4ikhq"
	for _, tt := range []struct {
		state string
		err   string
	}{
		{"v2:argon2id:m=64,t=1,p=1:" + salt, "malformed state value"},
		{"v2:scrypt:N=1:" + salt + ":" + wrapped, `unknown key derivation function "scrypt"`},
		{"v2:argon2id:m=64,t=1:" + salt + ":" + wrapped, "missing key derivation parameters"},
		{"v2:argon2id:m=64,t=1,p=1,x=1:" + salt + ":" + wrapped, `unknown key derivation parameter "x"`},
		{"v2:argon2id:m=64,m=64,t=1,p=1:" + salt + ":" + wrapped, `duplicate key derivation parameter "m"`},
		{"v2:argon2id:m=x,t=1,p=1:" + salt + ":" + wrapped, `invalid key derivation parameter "m=x"`},
		{"v2:argon2id:m=64,t=0,p=1:" + salt + ":" + wrapped, `invalid key derivation parameter "t=0"`},
		{"v2:argon2id:m=64,t=1,p=256:" + salt + ":" + wrapped, `invalid key derivation parameter "p=256"`},
		{"v2:argon2id:m=4194305,t=1,p=1:" + salt + ":" + wrapped, `invalid key derivation parameter "m=4194305"`},
		{"v2:pbkdf2-sha256:i=0:" + salt + ":" + wrapped, `invalid key derivation parameter "i=0"`},
		{"v2:pbkdf2-sha256:i=-1:" + salt + ":" + wrapped, `invalid key derivation parameter "i=-1"`},
		{"v2:argon2id:m=64,t=1,p=1:fozI5u6B030=:" + wrapped, "salt is too short"},
		{"v2:argon2id:m=64,t=1,p=1:!!!:" + wrapped, "malformed state value"},
	} {
		_, err := symmetricCrypterFromPhraseAndState(t.Context(), "password", tt.state)
		require.ErrorContains(t, err, tt.err, tt.state)
		require.NotErrorIs(t, err, ErrIncorrectPassphrase, tt.state)
	}
}

//nolint:paralleltest // re-executes the test binary
func TestDefaultKDF(t *testing.T) {
	if os.Getenv("PULUMI_TEST_FIPS_CHILD") == "1" {
		require.True(t, fips140.Enabled())
		require.Equal(t, pbkdf2SHA256KDF{iterations: 1_000_000}, defaultKDF())
		return
	}

	if !fips140.Enabled() {
		require.Equal(t, argon2idKDF{memory: 64 * 1024, time: 3, threads: 4}, defaultKDF())
	}

	cmd := exec.Command(os.Args[0], "-test.run=^TestDefaultKDF$", "-test.v")
	cmd.Env = append(os.Environ(), "GODEBUG=fips140=on", "PULUMI_TEST_FIPS_CHILD=1")
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
	require.Contains(t, string(out), "--- PASS: TestDefaultKDF")
}
