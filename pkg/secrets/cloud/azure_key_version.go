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

func parseUnversionedAzureKeyURL(url string) (*netUrl.URL, bool) {
	u, err := netUrl.Parse(url)
	if err != nil || u.Scheme != azurekeyvault.Scheme || !strings.Contains(u.Host, ".vault.") ||
		!azureUnversionedKeyPathRE.MatchString(u.Path) {
		return nil, false
	}
	return u, true
}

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
