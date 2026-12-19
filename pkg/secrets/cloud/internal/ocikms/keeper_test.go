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
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != ciphertext {
		t.Fatalf("Encrypt returned %q, want %q", got, ciphertext)
	}
	if request.Plaintext == nil || *request.Plaintext != base64.StdEncoding.EncodeToString(plaintext) {
		t.Fatalf("OCI received plaintext %v, want its Base64 form", request.Plaintext)
	}
	if request.KeyId == nil || *request.KeyId != k.keyid {
		t.Fatalf("OCI received key %v, want %s", request.KeyId, k.keyid)
	}
	if request.EncryptionAlgorithm != keymanagement.EncryptDataDetailsEncryptionAlgorithmAes256Gcm {
		t.Fatalf("OCI received algorithm %s, want AES_256_GCM", request.EncryptionAlgorithm)
	}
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
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(plaintext) {
		t.Fatalf("Decrypt returned %v, want %v", got, plaintext)
	}
	if request.Ciphertext == nil || *request.Ciphertext != "opaque-ciphertext" {
		t.Fatalf("OCI received ciphertext %v unchanged from the keeper", request.Ciphertext)
	}
}

func TestKeeperRejectsIncompleteResponses(t *testing.T) {
	t.Parallel()

	encryptKeeper := newKeeper(fakeCrypto{
		encrypt: func(context.Context, keymanagement.EncryptRequest) (keymanagement.EncryptResponse, error) {
			return keymanagement.EncryptResponse{}, nil
		},
	})
	if _, err := encryptKeeper.Encrypt(t.Context(), []byte("x"), nil); err == nil {
		t.Fatal("Encrypt accepted a response without ciphertext")
	}

	decryptKeeper := newKeeper(fakeCrypto{
		decrypt: func(context.Context, keymanagement.DecryptRequest) (keymanagement.DecryptResponse, error) {
			return keymanagement.DecryptResponse{}, nil
		},
	})
	if _, err := decryptKeeper.Decrypt(t.Context(), []byte("x"), nil); err == nil {
		t.Fatal("Decrypt accepted a response without plaintext")
	}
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
	if _, err := k.Decrypt(t.Context(), []byte("x"), nil); err == nil {
		t.Fatal("Decrypt accepted a non-Base64 plaintext from OCI")
	}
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
		if got := k.ErrorCode(err); got != tc.want {
			t.Errorf("status %d: ErrorCode = %v, want %v", tc.status, got, tc.want)
		}
		var native common.ServiceError
		if !k.ErrorAs(err, &native) {
			t.Errorf("status %d: ErrorAs did not expose the OCI error", tc.status)
			continue
		}
		if native.GetHTTPStatusCode() != tc.status {
			t.Errorf("status %d: ErrorAs exposed status %d", tc.status, native.GetHTTPStatusCode())
		}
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
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Encrypt returned %v, want context.Canceled", err)
	}
	if got := k.ErrorCode(err); got != gcerrors.Canceled {
		t.Fatalf("ErrorCode = %v, want Canceled", got)
	}
}
