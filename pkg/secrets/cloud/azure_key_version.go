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
	netUrl "net/url"
	"regexp"
	"strings"

	"github.com/Azure/azure-sdk-for-go/sdk/security/keyvault/azkeys"
	"gocloud.dev/secrets/azurekeyvault"
)

var azureUnversionedKeyPathRE = regexp.MustCompile(`^/keys/[^/]+$`)

type azureGetKeyClient interface {
	GetKey(ctx context.Context, name string, version string,
		options *azkeys.GetKeyOptions) (azkeys.GetKeyResponse, error)
}

func newAzureGetKeyClient(vaultURI string) (azureGetKeyClient, error) {
	return azurekeyvault.DefaultClientMaker(vaultURI)
}

// parseUnversionedAzureKeyURL parses url and returns it if it names an Azure Key Vault key without a key version,
// i.e. azurekeyvault://{vault}.vault.azure.net/keys/{key-name}. The host must contain ".vault." because that is what
// gocloud's azurekeyvault keeper accepts; any other URL is left for gocloud to handle (and reject) exactly as before,
// and we never fetch Azure credentials or call Key Vault for a host that isn't a Key Vault.
func parseUnversionedAzureKeyURL(url string) (*netUrl.URL, bool) {
	u, err := netUrl.Parse(url)
	if err != nil || u.Scheme != azurekeyvault.Scheme || !strings.Contains(u.Host, ".vault.") ||
		!azureUnversionedKeyPathRE.MatchString(u.Path) {
		return nil, false
	}
	return u, true
}

// pinAzureKeyVersion returns url with the current version of its Azure Key Vault key appended, e.g.
// azurekeyvault://{vault}.vault.azure.net/keys/{key-name}/{key-version}. Key Vault ciphertexts don't record which key
// version produced them, and an unversioned URL always uses the latest version, so without pinning a key rotation
// would leave the stack unable to decrypt its data key. url is returned unchanged if it isn't an unversioned Key Vault
// key URL, or if the current version can't be determined (for example without the keys/get permission).
func pinAzureKeyVersion(ctx context.Context, url string, makeClient func(string) (azureGetKeyClient, error)) string {
	u, ok := parseUnversionedAzureKeyURL(url)
	if !ok {
		return url
	}
	client, err := makeClient("https://" + u.Host + "/")
	if err != nil {
		return url
	}
	resp, err := client.GetKey(ctx, strings.TrimPrefix(u.Path, "/keys/"), "", nil)
	if err != nil || resp.Key == nil || resp.Key.KID == nil || resp.Key.KID.Version() == "" {
		return url
	}
	u.Path += "/" + resp.Key.KID.Version()
	return u.String()
}

// isPinnedVersionOf reports whether pinned is unversioned with a key version appended, i.e. both name the same Azure
// Key Vault key and differ only in pinned naming a specific version.
func isPinnedVersionOf(pinned, unversioned string) bool {
	u, ok := parseUnversionedAzureKeyURL(unversioned)
	if !ok {
		return false
	}
	p, err := netUrl.Parse(pinned)
	if err != nil || p.Scheme != u.Scheme || p.Host != u.Host || p.RawQuery != u.RawQuery {
		return false
	}
	version, found := strings.CutPrefix(p.Path, u.Path+"/")
	return found && version != "" && !strings.Contains(version, "/")
}
