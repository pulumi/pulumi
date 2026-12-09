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

package cloud

import (
	"context"
	"errors"
	"testing"

	"github.com/Azure/azure-sdk-for-go/sdk/security/keyvault/azkeys"
	"github.com/stretchr/testify/require"
)

type fakeAzureGetKeyClient struct {
	kid      string
	err      error
	vaultURI string
	keyName  string
}

func (f *fakeAzureGetKeyClient) GetKey(_ context.Context, name string, version string,
	_ *azkeys.GetKeyOptions,
) (azkeys.GetKeyResponse, error) {
	if f.err != nil {
		return azkeys.GetKeyResponse{}, f.err
	}
	if version != "" {
		return azkeys.GetKeyResponse{}, errors.New("unexpected version")
	}
	f.keyName = name
	resp := azkeys.GetKeyResponse{KeyBundle: azkeys.KeyBundle{Key: &azkeys.JSONWebKey{}}}
	if f.kid != "" {
		id := azkeys.ID(f.kid)
		resp.Key.KID = &id
	}
	return resp, nil
}

func TestPinAzureKeyVersion(t *testing.T) {
	t.Parallel()

	const kid = "https://v.vault.azure.net/keys/k/0123abcd"
	tests := []struct {
		name    string
		url     string
		kid     string
		err     error
		want    string
		getKeys bool
	}{
		{
			name: "unversioned", url: "azurekeyvault://v.vault.azure.net/keys/k", kid: kid,
			want: "azurekeyvault://v.vault.azure.net/keys/k/0123abcd", getKeys: true,
		},
		{
			name: "algorithm kept", url: "azurekeyvault://v.vault.azure.net/keys/k?algorithm=RSA-OAEP", kid: kid,
			want: "azurekeyvault://v.vault.azure.net/keys/k/0123abcd?algorithm=RSA-OAEP", getKeys: true,
		},
		{
			name: "GetKey fails", url: "azurekeyvault://v.vault.azure.net/keys/k", err: errors.New("forbidden"),
			want: "azurekeyvault://v.vault.azure.net/keys/k", getKeys: true,
		},
		{
			name: "no version in response", url: "azurekeyvault://v.vault.azure.net/keys/k",
			want: "azurekeyvault://v.vault.azure.net/keys/k", getKeys: true,
		},
		{
			name: "already versioned", url: "azurekeyvault://v.vault.azure.net/keys/k/v1", kid: kid,
			want: "azurekeyvault://v.vault.azure.net/keys/k/v1",
		},
		{
			name: "not a vault host", url: "azurekeyvault://example.com/keys/k", kid: kid,
			want: "azurekeyvault://example.com/keys/k",
		},
		{name: "other scheme", url: "awskms://alias/k", kid: kid, want: "awskms://alias/k"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			client := &fakeAzureGetKeyClient{kid: tt.kid, err: tt.err}
			called := false
			makeClient := func(vaultURI string) (azureGetKeyClient, error) {
				called = true
				client.vaultURI = vaultURI
				return client, nil
			}
			require.Equal(t, tt.want, pinAzureKeyVersion(t.Context(), tt.url, makeClient))
			require.Equal(t, tt.getKeys, called)
			if tt.getKeys {
				require.Equal(t, "https://v.vault.azure.net/", client.vaultURI)
			}
		})
	}
}

func TestIsPinnedVersionOf(t *testing.T) {
	t.Parallel()

	const base = "azurekeyvault://v.vault.azure.net/keys/k"
	tests := []struct {
		pinned      string
		unversioned string
		want        bool
	}{
		{base + "/abc", base, true},
		{base + "/abc?algorithm=RSA-OAEP", base + "?algorithm=RSA-OAEP", true},
		{base + "/abc?algorithm=RSA-OAEP", base, false},
		{base, base, false},
		{base + "/abc", base + "/abc", false},
		{base + "/abc/def", base, false},
		{"azurekeyvault://other.vault.azure.net/keys/k/abc", base, false},
		{base + "2/abc", base, false},
		{"awskms://alias/k", "awskms://alias/k", false},
	}
	for _, tt := range tests {
		require.Equal(t, tt.want, isPinnedVersionOf(tt.pinned, tt.unversioned), "%s vs %s", tt.pinned, tt.unversioned)
	}
}
