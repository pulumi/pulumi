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

package lockfile

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/BurntSushi/toml"
	"github.com/blang/semver"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWrite(t *testing.T) {
	t.Parallel()

	version := semver.MustParse("1.2.3")
	otherVersion := semver.MustParse("2.0.0")
	customVersion := semver.MustParse("3.0.0")
	darwin := sha256.Sum256([]byte("provider for darwin-arm64"))
	linux := sha256.Sum256([]byte("provider for linux-amd64"))
	providers := []workspace.PluginDescriptor{
		{Name: "example", Kind: apitype.ResourcePlugin, Version: &otherVersion},
		{
			Name: "example", Kind: apitype.ResourcePlugin, Version: &customVersion,
			PluginDownloadURL: "https://example.com/plugins",
		},
		{
			Name: "example", Kind: apitype.ResourcePlugin, Version: &version,
			Checksums: map[string][]byte{"linux-amd64": linux[:]},
		},
		{
			Name: "example", Kind: apitype.ResourcePlugin, Version: &version,
			Checksums: map[string][]byte{"darwin-arm64": darwin[:], "linux-amd64": linux[:]},
		},
	}

	root := t.TempDir()
	path := filepath.Join(root, filename)
	require.NoError(t, Write(root, providers))
	contents, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(contents), "# This lockfile format is experimental")
	assert.Contains(t, string(contents), "version = 0\n")

	var parsed lock
	meta, err := toml.Decode(string(contents), &parsed)
	require.NoError(t, err)
	assert.Empty(t, meta.Undecoded())
	assert.Equal(t, formatVersion, parsed.Version)
	require.Len(t, parsed.Plugins, 3)
	assert.Equal(t, "1.2.3", parsed.Plugins[0].Version)
	assert.Nil(t, parsed.Plugins[0].Source)
	assert.NotContains(t, string(contents), "default = true")
	assert.Equal(t, map[string]string{
		"darwin-arm64": fmt.Sprintf("sha256:%x", darwin),
		"linux-amd64":  fmt.Sprintf("sha256:%x", linux),
	}, parsed.Plugins[0].Archives)
	assert.Equal(t, "2.0.0", parsed.Plugins[1].Version)
	require.NotNil(t, parsed.Plugins[2].Source)
	assert.Equal(t, "https://example.com/plugins", parsed.Plugins[2].Source.URL)
	assert.Contains(t, string(contents), "[plugin.archives]")
	assert.Contains(t, string(contents), fmt.Sprintf("darwin-arm64 = %q", fmt.Sprintf("sha256:%x", darwin)))
	assert.NotContains(t, string(contents), "[[plugin.archives]]")
	assert.Empty(t, parsed.Plugins[2].Archives)

	slices.Reverse(providers)
	require.NoError(t, Write(root, providers))
	reordered, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, contents, reordered)

	require.NoError(t, Write(root, providers[3:]))
	updated, err := os.ReadFile(path)
	require.NoError(t, err)
	parsed = lock{}
	_, err = toml.Decode(string(updated), &parsed)
	require.NoError(t, err)
	require.Len(t, parsed.Plugins, 1)
	assert.Equal(t, "2.0.0", parsed.Plugins[0].Version)
}

func TestWritePreservesExistingOnError(t *testing.T) {
	t.Parallel()

	version := semver.MustParse("1.2.3")
	first := sha256.Sum256([]byte("first archive"))
	second := sha256.Sum256([]byte("second archive"))
	provider := workspace.PluginDescriptor{
		Name: "example", Kind: apitype.ResourcePlugin, Version: &version,
		Checksums: map[string][]byte{"linux-amd64": first[:]},
	}
	conflicting := provider
	conflicting.Checksums = map[string][]byte{"linux-amd64": second[:]}

	root := t.TempDir()
	path := filepath.Join(root, filename)
	require.NoError(t, Write(root, []workspace.PluginDescriptor{provider}))
	before, err := os.ReadFile(path)
	require.NoError(t, err)
	require.ErrorContains(t, Write(root, []workspace.PluginDescriptor{provider, conflicting}),
		"conflicting archive checksums")
	after, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, before, after)

	newer := []byte("version = 1\n")
	require.NoError(t, os.WriteFile(path, newer, 0o600))
	require.ErrorContains(t, Write(root, []workspace.PluginDescriptor{provider}),
		"unsupported lockfile format version 1 (this Pulumi CLI supports version 0)")
	after, err = os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, newer, after)
}

func TestLoadRequiresExplicitVersion(t *testing.T) {
	t.Parallel()

	_, err := decodeLock([]byte("# No version\n"))
	require.ErrorContains(t, err, "missing lockfile format version")
}

func TestConflictingReleaseSources(t *testing.T) {
	t.Parallel()

	const want = "cannot record provider example@1.2.3 from two download sources"
	root := t.TempDir()
	path := filepath.Join(root, filename)
	version := semver.MustParse("1.2.3")
	provider := workspace.PluginDescriptor{
		Name: "example", Kind: apitype.ResourcePlugin, Version: &version,
	}
	custom := provider
	custom.PluginDownloadURL = "https://example.com/plugins"
	require.NoError(t, Write(root, []workspace.PluginDescriptor{provider}))
	before, err := os.ReadFile(path)
	require.NoError(t, err)

	require.ErrorContains(t, Write(root, []workspace.PluginDescriptor{provider, custom}), want)
	after, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, before, after)

	_, err = decodeLock(append(before, []byte(`
[[plugin]]
kind = "resource"
name = "example"
version = "1.2.3"
[plugin.source]
url = "https://example.com/plugins"
`)...))
	require.ErrorContains(t, err, want)
}

func TestLockfileDownloadURLCredentials(t *testing.T) {
	t.Parallel()

	const authenticatedURL = "https://alice:password@example.com/plugins?channel=stable&signature=original-secret"
	const rotatedURL = "https://bob:new-password@example.com/plugins?signature=rotated-secret&channel=stable"
	const lockedSourceURL = "https://example.com/plugins?channel=stable&signature=redacted"

	root := t.TempDir()
	path := filepath.Join(root, filename)
	version := semver.MustParse("1.2.3")
	digest := sha256.Sum256([]byte("provider archive"))
	platform := runtime.GOOS + "-" + runtime.GOARCH
	provider := workspace.PluginDescriptor{
		Name: "example", Kind: apitype.ResourcePlugin, Version: &version,
		PluginDownloadURL: authenticatedURL,
		Checksums:         map[string][]byte{platform: digest[:]},
	}
	require.NoError(t, Write(root, []workspace.PluginDescriptor{provider}))
	contents, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(contents), "url = "+fmt.Sprintf("%q", lockedSourceURL))
	assert.NotContains(t, string(contents), "alice")
	assert.NotContains(t, string(contents), "password")
	assert.NotContains(t, string(contents), "original-secret")

	file, err := Load(root)
	require.NoError(t, err)
	request := provider
	request.PluginDownloadURL = rotatedURL
	request.Checksums = nil
	download, err := file.ForDownload(request)
	require.NoError(t, err)
	assert.Equal(t, rotatedURL, download.PluginDownloadURL)
	assert.Equal(t, provider.Checksums, download.Checksums)

	require.NoError(t, Write(root, []workspace.PluginDescriptor{request, provider}))
	after, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, contents, after)

	request.PluginDownloadURL = "https://example.com/plugins?channel=beta&signature=rotated-secret"
	_, err = file.ForDownload(request)
	require.ErrorContains(t, err, "download source for provider example@1.2.3 differs from pulumi.lock")
	assert.NotContains(t, err.Error(), "rotated-secret")

	_, err = decodeLock(bytes.Replace(contents, []byte(lockedSourceURL), []byte(authenticatedURL), 1))
	require.ErrorContains(t, err, "plugin download source contains credentials")
	assert.NotContains(t, err.Error(), "password")
}

func TestResolveLockedProvider(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	noLock, err := Load(root)
	require.NoError(t, err)
	require.Nil(t, noLock)

	version := semver.MustParse("1.2.3")
	digest := sha256.Sum256([]byte("provider archive"))
	platform := runtime.GOOS + "-" + runtime.GOARCH
	provider := workspace.PluginDescriptor{
		Name: "example", Kind: apitype.ResourcePlugin, Version: &version,
		PluginDownloadURL: "https://example.com/plugins",
		Checksums:         map[string][]byte{platform: digest[:]},
	}
	require.NoError(t, Write(root, []workspace.PluginDescriptor{provider}))
	file, err := Load(root)
	require.NoError(t, err)

	request := provider
	request.Version = nil
	request.Checksums = nil
	resolved, err := file.ForDownload(request)
	require.NoError(t, err)
	assert.Equal(t, &version, resolved.Version)
	assert.Equal(t, digest[:], resolved.Checksums[platform])

	bad := sha256.Sum256([]byte("a different archive"))
	request.Checksums = map[string][]byte{platform: bad[:]}
	_, err = file.ForDownload(request)
	require.ErrorContains(t, err, fmt.Sprintf("provider metadata has sha256:%x, pulumi.lock has sha256:%x", bad, digest))

	request = provider
	request.PluginDownloadURL = "https://other.example.com/plugins"
	_, err = file.Resolve(request)
	require.ErrorContains(t, err, "download source for provider example@1.2.3 differs from pulumi.lock")
	require.ErrorContains(t, err, `Requested "https://other.example.com/plugins". Recorded "https://example.com/plugins".`)
	require.ErrorContains(t, err, "pulumi install --write-lockfile")

	request.PluginDownloadURL = ""
	_, err = file.Resolve(request)
	require.ErrorContains(t, err, `Requested the default plugin download source. Recorded "https://example.com/plugins".`)

	other := semver.MustParse("2.0.0")
	second := provider
	second.Version = &other
	second.Checksums = nil
	require.NoError(t, Write(root, []workspace.PluginDescriptor{provider, second}))
	file, err = Load(root)
	require.NoError(t, err)
	request = provider
	request.Version = nil
	_, err = file.Resolve(request)
	require.ErrorContains(t, err, "multiple releases of provider")
	_, err = file.Resolve(second)
	require.NoError(t, err, "only a download requires a platform checksum")
	_, err = file.ForDownload(second)
	require.ErrorContains(t, err, "has no checksum for "+platform)

	thirdVersion := semver.MustParse("3.0.0")
	third := second
	third.Version = &thirdVersion
	third.PluginDownloadURL = "https://mirror.example.com/plugins"
	require.NoError(t, Write(root, []workspace.PluginDescriptor{provider, second, third}))
	file, err = Load(root)
	require.NoError(t, err)
	request.PluginDownloadURL = ""
	_, err = file.Resolve(request)
	require.ErrorContains(t, err, `Recorded "https://example.com/plugins", "https://mirror.example.com/plugins".`)
}
