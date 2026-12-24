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

package ocikms

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"testing"

	"github.com/oracle/oci-go-sdk/v65/common"
	"github.com/oracle/oci-go-sdk/v65/keymanagement"
	"github.com/stretchr/testify/require"
	"gocloud.dev/gcerrors"
)

type fakeCrypto struct {
	encrypt func(context.Context, keymanagement.EncryptRequest) (keymanagement.EncryptResponse, error)
	decrypt func(context.Context, keymanagement.DecryptRequest) (keymanagement.DecryptResponse, error)
}

func (f fakeCrypto) Encrypt(
	ctx context.Context, request keymanagement.EncryptRequest,
) (keymanagement.EncryptResponse, error) {
	if f.encrypt == nil {
		return keymanagement.EncryptResponse{}, errors.New("unexpected OCI Encrypt call")
	}
	return f.encrypt(ctx, request)
}

func (f fakeCrypto) Decrypt(
	ctx context.Context, request keymanagement.DecryptRequest,
) (keymanagement.DecryptResponse, error) {
	if f.decrypt == nil {
		return keymanagement.DecryptResponse{}, errors.New("unexpected OCI Decrypt call")
	}
	return f.decrypt(ctx, request)
}

type fakeServiceError struct {
	status int
	code   string
}

func (e fakeServiceError) Error() string          { return fmt.Sprintf("OCI %s (%d)", e.code, e.status) }
func (e fakeServiceError) GetHTTPStatusCode() int { return e.status }
func (e fakeServiceError) GetMessage() string     { return e.code }
func (e fakeServiceError) GetCode() string        { return e.code }
func (e fakeServiceError) GetOpcRequestID() string {
	return "request-id"
}

func newKeeper(client cryptoClient) *keeper {
	return &keeper{client: client, keyid: "ocid1.key.oc1..example", algo: "AES_256_GCM"}
}

func TestKeeperEncryptSendsBase64Plaintext(t *testing.T) {
	t.Parallel()

	plaintext := []byte{0x00, 0x01, 0xfe, 0xff}
	var request keymanagement.EncryptRequest
	ciphertext := "opaque-ciphertext"
	k := newKeeper(fakeCrypto{
		encrypt: func(_ context.Context, req keymanagement.EncryptRequest) (keymanagement.EncryptResponse, error) {
			request = req
			return keymanagement.EncryptResponse{
				EncryptedData: keymanagement.EncryptedData{Ciphertext: &ciphertext},
			}, nil
		},
	})

	got, err := k.Encrypt(t.Context(), plaintext, nil)
	require.NoError(t, err)
	require.Equal(t, ciphertext, string(got))
	require.NotNil(t, request.Plaintext)
	require.Equal(t, base64.StdEncoding.EncodeToString(plaintext), *request.Plaintext)
	require.NotNil(t, request.KeyId)
	require.Equal(t, k.keyid, *request.KeyId)
	require.Equal(t, keymanagement.EncryptDataDetailsEncryptionAlgorithmAes256Gcm, request.EncryptionAlgorithm)
}

func TestKeeperDecryptDecodesBase64Plaintext(t *testing.T) {
	t.Parallel()

	plaintext := []byte{0x00, 0x01, 0xfe, 0xff}
	encoded := base64.StdEncoding.EncodeToString(plaintext)
	var request keymanagement.DecryptRequest
	k := newKeeper(fakeCrypto{
		decrypt: func(_ context.Context, req keymanagement.DecryptRequest) (keymanagement.DecryptResponse, error) {
			request = req
			return keymanagement.DecryptResponse{
				DecryptedData: keymanagement.DecryptedData{Plaintext: &encoded},
			}, nil
		},
	})

	got, err := k.Decrypt(t.Context(), []byte("opaque-ciphertext"), nil)
	require.NoError(t, err)
	require.Equal(t, plaintext, got)
	require.NotNil(t, request.Ciphertext)
	require.Equal(t, "opaque-ciphertext", *request.Ciphertext)
}

func TestKeeperRejectsIncompleteResponses(t *testing.T) {
	t.Parallel()

	encryptKeeper := newKeeper(fakeCrypto{
		encrypt: func(context.Context, keymanagement.EncryptRequest) (keymanagement.EncryptResponse, error) {
			return keymanagement.EncryptResponse{}, nil
		},
	})
	_, err := encryptKeeper.Encrypt(t.Context(), []byte("x"), nil)
	require.ErrorContains(t, err, "omitted ciphertext")

	decryptKeeper := newKeeper(fakeCrypto{
		decrypt: func(context.Context, keymanagement.DecryptRequest) (keymanagement.DecryptResponse, error) {
			return keymanagement.DecryptResponse{}, nil
		},
	})
	_, err = decryptKeeper.Decrypt(t.Context(), []byte("x"), nil)
	require.ErrorContains(t, err, "omitted plaintext")
}

func TestKeeperRejectsInvalidPlaintextEncoding(t *testing.T) {
	t.Parallel()

	invalid := "not-base64"
	k := newKeeper(fakeCrypto{
		decrypt: func(context.Context, keymanagement.DecryptRequest) (keymanagement.DecryptResponse, error) {
			return keymanagement.DecryptResponse{
				DecryptedData: keymanagement.DecryptedData{Plaintext: &invalid},
			}, nil
		},
	})
	_, err := k.Decrypt(t.Context(), []byte("x"), nil)
	var corrupt base64.CorruptInputError
	require.ErrorAs(t, err, &corrupt)
}

func TestKeeperClassifiesNativeServiceErrors(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		status int
		want   gcerrors.ErrorCode
	}{
		{400, gcerrors.InvalidArgument},
		{401, gcerrors.PermissionDenied},
		{403, gcerrors.PermissionDenied},
		{404, gcerrors.NotFound},
		{429, gcerrors.ResourceExhausted},
		{500, gcerrors.Unknown},
	} {
		k := newKeeper(nil)
		err := fmt.Errorf("wrapped: %w", fakeServiceError{status: tc.status, code: "code"})
		require.Equal(t, tc.want, k.ErrorCode(err), "status %d", tc.status)
		var native common.ServiceError
		require.True(t, k.ErrorAs(err, &native), "status %d: ErrorAs did not expose the OCI error", tc.status)
		require.Equal(t, tc.status, native.GetHTTPStatusCode())
	}
}

func TestKeeperPropagatesCancellation(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	k := newKeeper(fakeCrypto{
		encrypt: func(ctx context.Context, _ keymanagement.EncryptRequest) (keymanagement.EncryptResponse, error) {
			return keymanagement.EncryptResponse{}, ctx.Err()
		},
	})
	_, err := k.Encrypt(ctx, []byte("x"), nil)
	require.ErrorIs(t, err, context.Canceled)
	require.Equal(t, gcerrors.Canceled, k.ErrorCode(err))
}
