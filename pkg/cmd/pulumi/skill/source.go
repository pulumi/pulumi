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
)

var (
	skillName  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	releaseTag = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z._+-]*$`)
)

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
	// Version is the release's tag, such as "v2.0.11".
	Version string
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
	// Version is the tag of the latest release when it was last checked.
	Version string `json:"version"`
	// CheckedAt is when the latest release was last checked.
	CheckedAt time.Time `json:"checkedAt"`
}

func (f fetcher) fetch(ctx context.Context) (release, error) {
	latestPath := filepath.Join(f.cacheDir, "latest.json")
	var cached latestCache
	if raw, err := os.ReadFile(latestPath); err == nil && json.Unmarshal(raw, &cached) != nil {
		cached = latestCache{}
	}
	if cached.Version != "" && f.now().Sub(cached.CheckedAt) < latestTTL {
		return loadRelease(filepath.Join(f.cacheDir, cached.Version), cached.Version)
	}

	tag, err := f.latest(ctx)
	if err != nil {
		err = fmt.Errorf("finding the latest release of %s: %w", repository, err)
	} else if tag != cached.Version {
		if err = f.extract(ctx, tag); err != nil {
			err = fmt.Errorf("downloading %s %s: %w", repository, tag, err)
		}
	}
	if err != nil {
		if cached.Version == "" {
			return release{}, err
		}
		slog.Info("using the cached agent skills release", "version", cached.Version, "err", err)
		return loadRelease(filepath.Join(f.cacheDir, cached.Version), cached.Version)
	}

	raw, err := json.Marshal(latestCache{Version: tag, CheckedAt: f.now()})
	contract.AssertNoErrorf(err, "marshaling the latest agent skills release")
	if err := os.WriteFile(latestPath, raw, 0o600); err != nil {
		slog.Info("could not write the agent skills cache", "path", latestPath, "err", err)
	}
	return loadRelease(filepath.Join(f.cacheDir, tag), tag)
}

func (f fetcher) extract(ctx context.Context, tag string) error {
	if err := os.MkdirAll(f.cacheDir, 0o700); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(f.cacheDir, "."+tag+"-")
	if err != nil {
		return err
	}
	defer func() { contract.IgnoreError(os.RemoveAll(tmp)) }()
	if err := f.download(ctx, tag, tmp); err != nil {
		return err
	}
	dir := filepath.Join(f.cacheDir, tag)
	if err := os.Rename(tmp, dir); err != nil { //nolint:forbidigo // same directory
		// If the directory already exists, we assume another process won
		// the race, and we can ignore the error.
		if info, statErr := os.Stat(dir); statErr != nil || !info.IsDir() {
			return err
		}
	}

	entries, err := os.ReadDir(f.cacheDir)
	if err != nil {
		return nil
	}
	for _, e := range entries {
		if e.IsDir() && e.Name() != tag && !strings.HasPrefix(e.Name(), ".") {
			contract.IgnoreError(os.RemoveAll(filepath.Join(f.cacheDir, e.Name())))
		}
	}
	return nil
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

func (f fetcher) latest(ctx context.Context) (string, error) {
	url := fmt.Sprintf("%s/%s/releases/latest", f.baseURL, repository)
	req, err := newRequest(ctx, http.MethodHead, url)
	if err != nil {
		return "", err
	}
	client := *httpClient
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := httputil.DoWithRetry(req, &client)
	if err != nil {
		return "", err
	}
	defer contract.IgnoreClose(resp.Body)
	_, tag, ok := strings.Cut(resp.Header.Get("Location"), "/releases/tag/")
	if !ok {
		return "", fmt.Errorf("HEAD %s: %s", url, resp.Status)
	}
	if !releaseTag.MatchString(tag) || !filepath.IsLocal(tag) {
		return "", fmt.Errorf("unexpected release name %q", tag)
	}
	return tag, nil
}

func (f fetcher) download(ctx context.Context, tag, dir string) error {
	url := fmt.Sprintf("%s/%s/archive/refs/tags/%s.tar.gz", f.baseURL, repository, tag)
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
	return archive.ExtractTGZWithRemap(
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

func loadRelease(dir, tag string) (release, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*", "skills", "*", "SKILL.md"))
	contract.AssertNoErrorf(err, "matching skills in %s", dir)
	skills := make([]skill, 0, len(paths))
	for _, p := range paths {
		md, err := os.ReadFile(p)
		if err != nil {
			return release{}, fmt.Errorf("reading %s %s: %w", repository, tag, err)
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
		return release{}, fmt.Errorf("%s %s has no skills", repository, tag)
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
	return release{Version: tag, Skills: skills}, nil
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
