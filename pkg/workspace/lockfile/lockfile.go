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
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/blang/semver"
	"github.com/natefinch/atomic"
	"github.com/pulumi/pulumi/pkg/v3/util"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/httputil"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
)

const (
	filename      = "pulumi.lock"
	formatVersion = 0
)

type lock struct {
	Version int      `toml:"version"`
	Plugins []plugin `toml:"plugin,omitempty"`
}

// release identifies a provider release in the lockfile. An empty URL selects
// Pulumi's default plugin download rules.
type release struct {
	Kind    apitype.PluginKind
	Name    string
	Version string
	URL     string
}

// releaseSources enforces one download source per plugin kind, name, and version
// because releases with those same fields share a cache directory. For example,
// example@1.2.3 from the default source and from a custom URL would both use
// resource-example-v1.2.3 in the plugin cache.
type releaseSources map[release]string

func (s releaseSources) add(id release) error {
	url := id.URL
	id.URL = ""
	if previous, ok := s[id]; ok && previous != url {
		return fmt.Errorf(
			"pulumi.lock cannot record provider %s@%s from two download sources because they share a plugin cache directory. "+
				"Use one source or give the custom build a distinct version", id.Name, id.Version)
	}
	s[id] = url
	return nil
}

type source struct {
	URL string `toml:"url"`
}

type plugin struct {
	Kind     apitype.PluginKind `toml:"kind"`
	Name     string             `toml:"name"`
	Version  string             `toml:"version"`
	Source   *source            `toml:"source,omitempty"`
	Archives map[string]string  `toml:"archives,omitempty"`
}

var platformPattern = regexp.MustCompile(`^[a-z0-9]+-[a-z0-9]+$`)

// Lock contains the provider releases and archive checksums read from pulumi.lock.
type Lock struct {
	plugins map[release]lockedPlugin
}

type lockedPlugin struct {
	version   semver.Version
	checksums map[string][]byte
}

// Load reads a project's lockfile. A project with no lockfile returns nil.
func Load(projectRoot string) (*Lock, error) {
	if projectRoot == "" {
		return nil, nil
	}
	path := filepath.Join(projectRoot, filename)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	result, err := decodeLock(data)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	return result, nil
}

func decodeDocument(data []byte) (lock, error) {
	var doc lock
	meta, err := toml.NewDecoder(bytes.NewReader(data)).Decode(&doc)
	if err != nil {
		return lock{}, err
	}
	if !meta.IsDefined("version") {
		return lock{}, errors.New("missing lockfile format version")
	}
	if doc.Version != formatVersion {
		return lock{}, fmt.Errorf("unsupported lockfile format version %d (this Pulumi CLI supports version %d)",
			doc.Version, formatVersion)
	}
	if unknown := meta.Undecoded(); len(unknown) != 0 {
		return lock{}, fmt.Errorf("unsupported lockfile field %q", unknown[0])
	}
	return doc, nil
}

func decodeLock(data []byte) (*Lock, error) {
	doc, err := decodeDocument(data)
	if err != nil {
		return nil, err
	}
	result := &Lock{plugins: make(map[release]lockedPlugin, len(doc.Plugins))}
	sources := make(releaseSources, len(doc.Plugins))
	for _, entry := range doc.Plugins {
		version, err := semver.Parse(entry.Version)
		if err != nil {
			return nil, fmt.Errorf("invalid version %q for provider %q: expected a semantic version such as 1.2.3: %w",
				entry.Version, entry.Name, err)
		}
		if entry.Name == "" || entry.Kind != apitype.ResourcePlugin {
			return nil, fmt.Errorf("invalid provider release %q@%q", entry.Name, entry.Version)
		}
		id := release{Kind: entry.Kind, Name: entry.Name, Version: entry.Version}
		if entry.Source != nil {
			if entry.Source.URL == "" {
				return nil, fmt.Errorf("invalid source for provider %s@%s", entry.Name, version)
			}
			id.URL = entry.Source.URL
			sourceURL, err := archiveSourceURL(id.URL)
			if err != nil {
				return nil, fmt.Errorf("provider %s@%s: %w", entry.Name, version, err)
			}
			if sourceURL != id.URL {
				return nil, fmt.Errorf("provider %s@%s: plugin download source contains credentials", entry.Name, version)
			}
		}
		if _, ok := result.plugins[id]; ok {
			return nil, fmt.Errorf("duplicate entry for provider %s@%s", entry.Name, version)
		}
		if err := sources.add(id); err != nil {
			return nil, err
		}
		checksums := make(map[string][]byte, len(entry.Archives))
		for platform, checksum := range entry.Archives {
			hash, ok := strings.CutPrefix(checksum, "sha256:")
			digest, err := hex.DecodeString(hash)
			if !ok || err != nil || len(digest) != sha256.Size || !platformPattern.MatchString(platform) {
				return nil, fmt.Errorf("invalid archive checksum for provider %s@%s on %q",
					entry.Name, version, platform)
			}
			checksums[platform] = digest
		}
		result.plugins[id] = lockedPlugin{version: version, checksums: checksums}
	}
	return result, nil
}

// Resolve selects the locked release for a provider request and returns an error
// if no matching release is recorded. A nil lock leaves the request unchanged,
// as do requests for built-in or bundled providers and non-resource plugins.
func (l *Lock) Resolve(spec workspace.PluginDescriptor) (workspace.PluginDescriptor, error) {
	resolved, _, err := l.resolve(spec)
	return resolved, err
}

// ForDownload sets the expected checksum for the archive that will be downloaded on this platform.
func (l *Lock) ForDownload(spec workspace.PluginDescriptor) (workspace.PluginDescriptor, error) {
	spec, locked, err := l.resolve(spec)
	if err != nil || locked == nil {
		return spec, err
	}
	platform := runtime.GOOS + "-" + runtime.GOARCH
	digest, ok := locked.checksums[platform]
	if !ok {
		return workspace.PluginDescriptor{}, fmt.Errorf(
			"provider %s@%s has no checksum for %s in pulumi.lock",
			spec.Name, spec.Version, platform)
	}
	if expected, ok := spec.Checksums[platform]; ok && !bytes.Equal(expected, digest) {
		return workspace.PluginDescriptor{}, fmt.Errorf(
			"conflicting archive checksums for provider %s@%s on %s: "+
				"provider metadata has sha256:%x, pulumi.lock has sha256:%x. "+
				"Check both against the provider release before updating pulumi.lock",
			spec.Name, spec.Version, platform, expected, digest)
	}
	spec.Checksums = map[string][]byte{platform: bytes.Clone(digest)}
	return spec, nil
}

func (l *Lock) resolve(spec workspace.PluginDescriptor) (workspace.PluginDescriptor, *lockedPlugin, error) {
	if l == nil || spec.Kind != apitype.ResourcePlugin || spec.Name == "pulumi" ||
		workspace.IsPluginBundled(spec.Kind, spec.Name) {
		return spec, nil, nil
	}

	util.SetKnownPluginDownloadURL(&spec)
	sourceURL, err := archiveSourceURL(spec.PluginDownloadURL)
	if err != nil {
		return workspace.PluginDescriptor{}, nil, fmt.Errorf(
			"resolving provider %q with pulumi.lock: %w", spec.Name, err)
	}

	id := release{Kind: spec.Kind, Name: spec.Name, URL: sourceURL}
	var selected *lockedPlugin
	if spec.Version != nil {
		id.Version = spec.Version.String()
		if entry, ok := l.plugins[id]; ok {
			selected = &entry
		}
	} else {
		for key, entry := range l.plugins {
			if key.Kind != id.Kind || key.Name != id.Name || key.URL != id.URL {
				continue
			}
			if selected != nil {
				return workspace.PluginDescriptor{}, nil, fmt.Errorf(
					"pulumi.lock contains multiple releases of provider %q for this source; specify the provider version",
					spec.Name)
			}
			selected = &entry
		}
	}
	if selected == nil {
		name := spec.Name
		if spec.Version != nil {
			name += "@" + spec.Version.String()
		}
		var sources []string
		for key := range l.plugins {
			if key.Kind == id.Kind && key.Name == id.Name && (id.Version == "" || key.Version == id.Version) {
				sources = append(sources, describeDownloadSource(key.URL))
			}
		}
		if len(sources) > 0 {
			slices.Sort(sources)
			return workspace.PluginDescriptor{}, nil, fmt.Errorf(
				"download source for provider %s differs from pulumi.lock. Requested %s. Recorded %s. "+
					"If you intended to change the source, regenerate the lockfile with "+
					"`pulumi install --write-lockfile` and review the changes.",
				name, describeDownloadSource(id.URL), strings.Join(slices.Compact(sources), ", "))
		}
		return workspace.PluginDescriptor{}, nil, fmt.Errorf(
			"provider %s is missing from pulumi.lock. If the project's dependencies changed, "+
				"regenerate the lockfile with `pulumi install --write-lockfile` and review the changes.", name)
	}
	spec.Version = &selected.version
	spec.RequireExactCacheMatch = true
	return spec, selected, nil
}

func describeDownloadSource(rawURL string) string {
	if rawURL == "" {
		return "the default plugin download source"
	}
	return fmt.Sprintf("%q", httputil.RedactURL(rawURL))
}

// Write replaces the project's lockfile with the resolved provider releases and their known archive digests.
func Write(projectRoot string, descriptors []workspace.PluginDescriptor) error {
	path := filepath.Join(projectRoot, filename)
	if err := write(path, descriptors); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	return nil
}

func write(path string, descriptors []workspace.PluginDescriptor) error {
	file, err := lockFromPlugins(descriptors)
	if err != nil {
		return err
	}

	var data bytes.Buffer
	data.WriteString("# This lockfile format is experimental and may change between Pulumi releases.\n\n")
	if err := toml.NewEncoder(&data).Encode(file); err != nil {
		return err
	}

	existing, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return err
	case bytes.Equal(existing, data.Bytes()):
		return nil
	default:
		if _, err := decodeDocument(existing); err != nil {
			return fmt.Errorf("reading existing lockfile: %w", err)
		}
	}

	return atomic.WriteFile(path, &data)
}

func lockFromPlugins(descriptors []workspace.PluginDescriptor) (lock, error) {
	releases := make(map[release]map[string]string)
	sources := make(releaseSources)
	for _, spec := range descriptors {
		// The installer records local providers with the path as Name and leaves Kind empty.
		if spec.Kind == "" {
			return lock{}, fmt.Errorf("cannot lock local provider %q", spec.Name)
		}
		if spec.Kind != apitype.ResourcePlugin {
			continue
		}
		if spec.Version == nil {
			return lock{}, fmt.Errorf("missing version for provider %q. "+
				"If it's declared under `packages` in Pulumi.yaml, set an exact version there.", spec.Name)
		}

		util.SetKnownPluginDownloadURL(&spec)
		sourceURL, err := archiveSourceURL(spec.PluginDownloadURL)
		if err != nil {
			return lock{}, fmt.Errorf("recording provider %s@%s: %w", spec.Name, spec.Version, err)
		}
		id := release{Kind: spec.Kind, Name: spec.Name, Version: spec.Version.String(), URL: sourceURL}
		if err := sources.add(id); err != nil {
			return lock{}, err
		}
		digests, ok := releases[id]
		if !ok {
			digests = make(map[string]string, len(spec.Checksums))
			releases[id] = digests
		}
		for platform, digest := range spec.Checksums {
			if !platformPattern.MatchString(platform) || len(digest) != sha256.Size {
				return lock{}, fmt.Errorf("invalid archive checksum for provider %s@%s on %q",
					spec.Name, spec.Version, platform)
			}
			hash := "sha256:" + hex.EncodeToString(digest)
			if previous, ok := digests[platform]; ok && previous != hash {
				return lock{}, fmt.Errorf("conflicting archive checksums for provider %s@%s on %s",
					spec.Name, spec.Version, platform)
			}
			digests[platform] = hash
		}
	}

	result := lock{Version: formatVersion, Plugins: make([]plugin, 0, len(releases))}
	for id, digests := range releases {
		entry := plugin{Kind: id.Kind, Name: id.Name, Version: id.Version, Archives: digests}
		if id.URL != "" {
			entry.Source = &source{URL: id.URL}
		}
		result.Plugins = append(result.Plugins, entry)
	}
	slices.SortFunc(result.Plugins, func(a, b plugin) int {
		return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Name, b.Name),
			cmp.Compare(a.Version, b.Version), cmp.Compare(sourceURL(a.Source), sourceURL(b.Source)))
	})
	return result, nil
}

func sourceURL(src *source) string {
	if src == nil {
		return ""
	}
	return src.URL
}

// archiveSourceURL returns the URL used to identify an archive source in the lockfile.
// The original URL stays on the plugin descriptor for authenticated downloads.
func archiveSourceURL(rawURL string) (string, error) {
	if rawURL == "" {
		return "", nil
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return "", errors.New("invalid plugin download source")
	}
	if u.User != nil {
		u.User = nil
		rawURL = u.String()
	}
	if _, err := url.ParseQuery(u.RawQuery); err != nil {
		return "", errors.New("invalid query in plugin download source")
	}
	switch u.Scheme {
	case "github", "gitlab", "http", "https":
		return httputil.RedactURL(rawURL), nil
	default:
		return "", fmt.Errorf("pulumi.lock only supports plugin release archives. "+
			"The provider's download URL uses the unsupported scheme %q.", u.Scheme)
	}
}
