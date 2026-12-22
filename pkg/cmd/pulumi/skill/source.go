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

package skill

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/blang/semver"
	"github.com/pulumi/pulumi/pkg/v3/util/atomicinstall"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/archive"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/httputil"
	"github.com/pulumi/pulumi/sdk/v3/go/common/version"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
)

const (
	repository  = "pulumi/agent-skills"
	httpTimeout = time.Minute
	// The release archive is about 230 KiB, so anything larger than this 64 MiB limit is not a skills release.
	maxDownload = 64 << 20
	latestTTL   = time.Hour
	// formatFile marks the format of a release's layout. Releases without it use format 1.
	formatFile = "pulumi-agent-skills.json"
)

// releaseFormat is the content of a release's formatFile.
type releaseFormat struct {
	// FormatVersion is the version of the release's layout. Format 1 puts each skill in <group>/skills/<name>/.
	FormatVersion int `json:"formatVersion"`
}

var skillName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

var defaultGroups = []string{"pulumi", "migration", "delegation"}

type skill struct {
	// Name is the skill's name, which is also its directory name.
	Name string
	// Group is the group of skills in pulumi/agent-skills the skill belongs to, such as "pulumi" or "migration".
	Group string
	// Description is the description from the skill's SKILL.md, which tells agents when to use it.
	Description string
	// Dir is the skill's directory in the extracted release.
	Dir string
}

type release struct {
	// Version is the release's version, such as 2.0.11 for the tag v2.0.11.
	Version semver.Version
	// Skills holds the release's skills, sorted by group and then by name.
	Skills []skill
}

type fetcher struct {
	cacheDir string
	baseURL  string
	now      func() time.Time
}

func fetchRelease(ctx context.Context) (release, error) {
	cacheDir, err := workspace.GetPulumiPath("agent-skills", "cache")
	if err != nil {
		return release{}, fmt.Errorf("finding the agent skills cache: %w", err)
	}
	return fetcher{cacheDir: cacheDir, baseURL: "https://github.com", now: time.Now}.fetch(ctx)
}

type latestCache struct {
	// Version is the version of the latest release when it was last checked.
	Version semver.Version `json:"version"`
	// CheckedAt is when the latest release was last checked.
	CheckedAt time.Time `json:"checkedAt"`
}

func (f fetcher) fetch(ctx context.Context) (release, error) {
	store := atomicinstall.NewStore(f.cacheDir)
	latestPath := filepath.Join(f.cacheDir, "latest.json")
	var cached latestCache
	if raw, err := os.ReadFile(latestPath); err == nil && json.Unmarshal(raw, &cached) != nil {
		cached = latestCache{}
	}
	if !cached.CheckedAt.IsZero() && f.now().Sub(cached.CheckedAt) < latestTTL {
		if dir, ok, err := store.Lookup(cached.Version.String()); err == nil && ok {
			return loadRelease(dir, cached.Version)
		}
	}

	latest, err := f.latest(ctx)
	var dir string
	if err != nil {
		err = fmt.Errorf("finding the latest release of %s: %w", repository, err)
	} else {
		dir, err = store.Install(ctx, latest.String(), func(ctx context.Context, dir string) error {
			return f.download(ctx, latest, dir)
		})
		if err != nil {
			err = fmt.Errorf("downloading %s v%s: %w", repository, latest, err)
		}
	}
	if err != nil {
		if !cached.CheckedAt.IsZero() {
			if cachedDir, ok, lookupErr := store.Lookup(cached.Version.String()); lookupErr == nil && ok {
				slog.Info("using the cached agent skills release", "version", cached.Version, "err", err)
				return loadRelease(cachedDir, cached.Version)
			}
		}
		return release{}, err
	}

	raw, err := json.Marshal(latestCache{Version: latest, CheckedAt: f.now()})
	contract.AssertNoErrorf(err, "marshaling the latest agent skills release")
	if err := os.WriteFile(latestPath, raw, 0o600); err != nil {
		slog.Info("could not write the agent skills cache", "path", latestPath, "err", err)
	}
	if keys, err := store.List(); err == nil {
		for _, key := range keys {
			if key != latest.String() {
				contract.IgnoreError(store.Remove(ctx, key))
			}
		}
	}
	return loadRelease(dir, latest)
}

var httpClient = &http.Client{
	Timeout: httpTimeout,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("too many redirects")
		}
		return nil
	},
}

func newRequest(ctx context.Context, method, url string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", fmt.Sprintf("pulumi-cli/1 (%s; %s)", version.Version, runtime.GOOS))
	return req, nil
}

func (f fetcher) latest(ctx context.Context) (semver.Version, error) {
	url := fmt.Sprintf("%s/%s/releases/latest", f.baseURL, repository)
	req, err := newRequest(ctx, http.MethodHead, url)
	if err != nil {
		return semver.Version{}, err
	}
	client := *httpClient
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := httputil.DoWithRetry(req, &client)
	if err != nil {
		return semver.Version{}, err
	}
	defer contract.IgnoreClose(resp.Body)
	_, tag, ok := strings.Cut(resp.Header.Get("Location"), "/releases/tag/")
	if !ok {
		return semver.Version{}, fmt.Errorf("HEAD %s: %s", url, resp.Status)
	}
	v, ok := strings.CutPrefix(tag, "v")
	version, err := semver.Parse(v)
	if !ok || err != nil {
		return semver.Version{}, fmt.Errorf("unexpected release tag %q", tag)
	}
	return version, nil
}

func (f fetcher) download(ctx context.Context, version semver.Version, dir string) error {
	url := fmt.Sprintf("%s/%s/archive/refs/tags/v%s.tar.gz", f.baseURL, repository, version)
	req, err := newRequest(ctx, http.MethodGet, url)
	if err != nil {
		return err
	}
	resp, err := httputil.DoWithRetry(req, httpClient)
	if err != nil {
		return err
	}
	defer contract.IgnoreClose(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	return archive.ExtractTGZWithLimits(
		http.MaxBytesReader(nil, resp.Body, maxDownload),
		dir,
		skillPath,
	)
}

func skillPath(name string) string {
	_, rest, ok := strings.Cut(name, "/")
	if !ok {
		return ""
	}
	if rest == formatFile {
		return formatFile
	}
	parts := strings.SplitN(rest, "/", 4)
	if len(parts) < 4 || parts[1] != "skills" {
		return ""
	}
	group, skill, rel := parts[0], parts[2], parts[3]
	if !skillName.MatchString(group) || !filepath.IsLocal(group) ||
		!skillName.MatchString(skill) || !filepath.IsLocal(skill) ||
		strings.ContainsAny(rel, `\:`) || path.Clean(rel) != rel || !filepath.IsLocal(filepath.FromSlash(rel)) {
		return ""
	}
	return filepath.FromSlash(rest)
}

func loadRelease(dir string, version semver.Version) (release, error) {
	if raw, err := os.ReadFile(filepath.Join(dir, formatFile)); err == nil {
		var format releaseFormat
		if err := json.Unmarshal(raw, &format); err != nil {
			return release{}, fmt.Errorf("reading the format of %s v%s: %w", repository, version, err)
		}
		if format.FormatVersion > 1 {
			return release{}, fmt.Errorf("%s v%s uses format %d, which this version of the Pulumi CLI doesn't support; "+
				"upgrade the Pulumi CLI", repository, version, format.FormatVersion)
		}
	}

	paths, err := filepath.Glob(filepath.Join(dir, "*", "skills", "*", "SKILL.md"))
	contract.AssertNoErrorf(err, "matching skills in %s", dir)
	skills := make([]skill, 0, len(paths))
	for _, p := range paths {
		md, err := os.ReadFile(p)
		if err != nil {
			return release{}, fmt.Errorf("reading %s v%s: %w", repository, version, err)
		}
		skillDir := filepath.Dir(p)
		skills = append(skills, skill{
			Name:        filepath.Base(skillDir),
			Group:       filepath.Base(filepath.Dir(filepath.Dir(skillDir))),
			Description: description(md),
			Dir:         skillDir,
		})
	}
	if len(skills) == 0 {
		return release{}, fmt.Errorf("%s v%s has no skills", repository, version)
	}

	rank := func(group string) int {
		if i := slices.Index(defaultGroups, group); i >= 0 {
			return i
		}
		return len(defaultGroups)
	}
	slices.SortFunc(skills, func(a, b skill) int {
		return cmp.Or(
			cmp.Compare(rank(a.Group), rank(b.Group)),
			strings.Compare(a.Group, b.Group),
			strings.Compare(a.Name, b.Name),
		)
	})
	return release{Version: version, Skills: skills}, nil
}

func description(md []byte) string {
	rest, ok := bytes.CutPrefix(md, []byte("---\n"))
	if !ok {
		return ""
	}
	front, _, ok := bytes.Cut(rest, []byte("\n---"))
	if !ok {
		return ""
	}
	var meta struct {
		Description string `yaml:"description"`
	}
	if yaml.Unmarshal(front, &meta) != nil {
		return ""
	}
	return strings.Join(strings.Fields(meta.Description), " ")
}
