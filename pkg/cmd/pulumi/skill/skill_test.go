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
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/blang/semver"
	"github.com/stretchr/testify/require"

	"github.com/pulumi/pulumi/pkg/v3/util/atomicinstall"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/archive"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
)

var testFiles = map[string]string{
	"agent-skills-1.0.0/README.md": "readme",
	"agent-skills-1.0.0/pulumi/skills/pulumi-overview/SKILL.md": "---\nname: pulumi-overview\n" +
		"description: >\n  Use this skill\n  for Pulumi.\n---\n# Pulumi\n",
	"agent-skills-1.0.0/pulumi/skills/pulumi-overview/scripts/run.sh":         "#!/bin/sh\n",
	"agent-skills-1.0.0/migration/skills/pulumi-cdk-to-pulumi/SKILL.md":       "---\ndescription: Migrate CDK.\n---\n",
	"agent-skills-1.0.0/package-maintenance/skills/upstream-patches/SKILL.md": "---\ndescription: Patches.\n---\n",
	"agent-skills-1.0.0/pulumi/skills/no-skill-md/README.md":                  "not a skill",
}

func tarball(t *testing.T, files map[string]string, links map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	require.NoError(t, tw.WriteHeader(&tar.Header{
		Name: "pax_global_header", Typeflag: tar.TypeXGlobalHeader, PAXRecords: map[string]string{"comment": "abc"},
	}))
	for name, content := range files {
		require.NoError(t, tw.WriteHeader(&tar.Header{
			Name: name, Mode: 0o755, Size: int64(len(content)), Typeflag: tar.TypeReg,
		}))
		_, err := tw.Write([]byte(content))
		require.NoError(t, err)
	}
	for name, target := range links {
		require.NoError(t, tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeSymlink, Linkname: target}))
	}
	require.NoError(t, tw.Close())
	require.NoError(t, gz.Close())
	return buf.Bytes()
}

func testRelease(t *testing.T) release {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "1.0.0")
	require.NoError(t, archive.ExtractTGZWithRemap(bytes.NewReader(tarball(t, testFiles, nil)), dir, skillPath))
	rel, err := loadRelease(dir, semver.MustParse("1.0.0"))
	require.NoError(t, err)
	return rel
}

func TestLoadRelease(t *testing.T) {
	t.Parallel()
	rel := testRelease(t)

	names := make([]string, 0, len(rel.Skills))
	for _, s := range rel.Skills {
		names = append(names, s.Group+"/"+s.Name)
	}
	require.Equal(t, []string{
		"pulumi/pulumi-overview", "migration/pulumi-cdk-to-pulumi", "package-maintenance/upstream-patches",
	}, names)
	require.Equal(t, "Use this skill for Pulumi.", rel.Skills[0].Description)
	require.FileExists(t, filepath.Join(rel.Skills[0].Dir, "scripts", "run.sh"))
	require.NoFileExists(t, filepath.Join(filepath.Dir(rel.Skills[0].Dir), "..", "..", "README.md"))
}

func TestSkillPath(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		want string
	}{
		{"top/pulumi/skills/good/SKILL.md", filepath.Join("pulumi", "skills", "good", "SKILL.md")},
		{"top/pulumi/skills/good/references/more.md", filepath.Join("pulumi", "skills", "good", "references", "more.md")},
		{"pax_global_header", ""},
		{"top/pulumi-agent-skills.json", "pulumi-agent-skills.json"},
		{"top/pulumi/pulumi-agent-skills.json", ""},
		{"top/README.md", ""},
		{"top/pulumi/skills/good/", ""},
		{"top/pulumi/skills/good/../../escape", ""},
		{`top/pulumi/skills/good/..\..\escape`, ""},
		{"top/pulumi/skills/good/C:/escape", ""},
		{"top/pulumi/skills/good/./SKILL.md", ""},
		{"top/pulumi/skills/../SKILL.md", ""},
		{"top/pulumi/skills/Bad Name/SKILL.md", ""},
		{"top/pulumi/skills/.hidden/SKILL.md", ""},
		{"top/../skills/escape/SKILL.md", ""},
		{"top/pulumi/other/good/SKILL.md", ""},
	}
	for _, tt := range tests {
		require.Equal(t, tt.want, skillPath(tt.name), tt.name)
	}
}

func TestExtractRejectsEscapingSymlinks(t *testing.T) {
	t.Parallel()
	for _, target := range []string{filepath.Join(t.TempDir(), "outside"), "../../../../../outside"} {
		body := tarball(t, testFiles, map[string]string{
			"agent-skills-1.0.0/pulumi/skills/pulumi-overview/secrets": target,
		})
		err := archive.ExtractTGZWithRemap(bytes.NewReader(body), t.TempDir(), skillPath)
		require.ErrorContains(t, err, "points outside the extraction directory", target)
	}
}

type testServer struct {
	*httptest.Server
	mu           sync.Mutex
	latest       string
	latestStatus int
	body         []byte
	failures     int
	latestCalls  int
	downloads    int
	userAgents   []string
}

func newTestServer(t *testing.T) *testServer {
	t.Helper()
	ts := &testServer{latest: "v1.0.0", body: tarball(t, testFiles, nil)}
	ts.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ts.mu.Lock()
		defer ts.mu.Unlock()
		ts.userAgents = append(ts.userAgents, r.UserAgent())
		switch {
		case r.Method == http.MethodHead && r.URL.Path == "/pulumi/agent-skills/releases/latest":
			ts.latestCalls++
			if ts.latestStatus != 0 {
				w.WriteHeader(ts.latestStatus)
				return
			}
			http.Redirect(w, r, "/pulumi/agent-skills/releases/tag/"+ts.latest, http.StatusFound)
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/pulumi/agent-skills/archive/refs/tags/"):
			ts.downloads++
			if ts.failures > 0 {
				ts.failures--
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			_, err := w.Write(ts.body)
			contract.IgnoreError(err)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(ts.Close)
	return ts
}

func latestVersion(t *testing.T, cacheDir string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(cacheDir, "latest.json"))
	require.NoError(t, err)
	var cached latestCache
	require.NoError(t, json.Unmarshal(raw, &cached))
	return cached.Version.String()
}

func TestFetcherCachesRelease(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	f := fetcher{cacheDir: t.TempDir(), baseURL: ts.URL, now: func() time.Time { return now }}

	for range 2 {
		rel, err := f.fetch(t.Context())
		require.NoError(t, err)
		require.Equal(t, "1.0.0", rel.Version.String())
		require.Len(t, rel.Skills, 3)
	}
	require.Equal(t, 1, ts.latestCalls)
	require.Equal(t, 1, ts.downloads)
	for _, ua := range ts.userAgents {
		require.True(t, strings.HasPrefix(ua, "pulumi-cli/1 ("), ua)
	}

	now = now.Add(2 * time.Hour)
	ts.latest = "v1.0.1"
	rel, err := f.fetch(t.Context())
	require.NoError(t, err)
	require.Equal(t, "1.0.1", rel.Version.String())
	require.Equal(t, 2, ts.downloads)
	require.NoDirExists(t, filepath.Join(f.cacheDir, "1.0.0"))
	require.Equal(t, "1.0.1", latestVersion(t, f.cacheDir))
}

func TestFetcherFallsBackToTheCachedRelease(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	f := fetcher{cacheDir: t.TempDir(), baseURL: ts.URL, now: func() time.Time { return now }}
	_, err := f.fetch(t.Context())
	require.NoError(t, err)

	now = now.Add(2 * time.Hour)
	ts.latestStatus = http.StatusNotFound
	rel, err := f.fetch(t.Context())
	require.NoError(t, err)
	require.Equal(t, "1.0.0", rel.Version.String())
	require.Equal(t, 2, ts.latestCalls)

	ts.latestStatus, ts.latest, ts.body = 0, "v1.0.1", []byte("not a tarball")
	rel, err = f.fetch(t.Context())
	require.NoError(t, err)
	require.Equal(t, "1.0.0", rel.Version.String())
	require.Equal(t, 3, ts.latestCalls)
	require.Equal(t, "1.0.0", latestVersion(t, f.cacheDir))
	require.NoDirExists(t, filepath.Join(f.cacheDir, "1.0.1"))
}

func TestFetcherRejectsReleasesWithoutSkills(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	ts.body = tarball(t, map[string]string{"agent-skills-1.0.0/skills/pulumi-overview/SKILL.md": "moved"}, nil)
	f := fetcher{cacheDir: t.TempDir(), baseURL: ts.URL, now: time.Now}

	_, err := f.fetch(t.Context())
	require.ErrorContains(t, err, "pulumi/agent-skills v1.0.0 has no skills")
}

func TestFetcherReinstallsAMissingCachedRelease(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	f := fetcher{cacheDir: t.TempDir(), baseURL: ts.URL, now: time.Now}
	_, err := f.fetch(t.Context())
	require.NoError(t, err)

	require.NoError(t, os.RemoveAll(filepath.Join(f.cacheDir, "1.0.0")))
	rel, err := f.fetch(t.Context())
	require.NoError(t, err)
	require.Len(t, rel.Skills, 3)
	require.Equal(t, 2, ts.latestCalls)
	require.Equal(t, 2, ts.downloads)
}

func TestFetcherRetriesFailedDownloads(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	ts.failures = 1
	f := fetcher{cacheDir: t.TempDir(), baseURL: ts.URL, now: time.Now}

	rel, err := f.fetch(t.Context())
	require.NoError(t, err)
	require.Len(t, rel.Skills, 3)
	require.Equal(t, 2, ts.downloads)
}

func TestFetcherLeavesNoPartialReleaseBehind(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	ts.body = ts.body[:len(ts.body)/2]
	f := fetcher{cacheDir: t.TempDir(), baseURL: ts.URL, now: time.Now}

	_, err := f.fetch(t.Context())
	require.ErrorContains(t, err, "downloading pulumi/agent-skills v1.0.0")

	installed, err := atomicinstall.NewStore(f.cacheDir).List()
	require.NoError(t, err)
	require.Empty(t, installed)
	require.NoDirExists(t, filepath.Join(f.cacheDir, "1.0.0"))
	require.NoFileExists(t, filepath.Join(f.cacheDir, "latest.json"))
}

func TestPrintList(t *testing.T) {
	t.Parallel()
	rel := testRelease(t)
	rel.Skills[0].Description = strings.Repeat("long ", 30)

	var full, truncated bytes.Buffer
	require.NoError(t, printList(&full, rel, false))
	require.NoError(t, printList(&truncated, rel, true))
	require.Contains(t, full.String(), strings.TrimSpace(rel.Skills[0].Description))
	require.NotContains(t, truncated.String(), strings.TrimSpace(rel.Skills[0].Description))
	require.Contains(t, truncated.String(), "...")
	require.Contains(t, full.String(), "pulumi-cdk-to-pulumi  migration")
	require.True(t, strings.HasSuffix(full.String(),
		"\nSkills from pulumi/agent-skills v1.0.0. Print one with `pulumi skill get <name>`.\n"))
}

func TestPrintListJSON(t *testing.T) {
	t.Parallel()
	rel := testRelease(t)

	var buf bytes.Buffer
	require.NoError(t, printListJSON(&buf, rel))
	var listed struct {
		Version string        `json:"version"`
		Skills  []listedSkill `json:"skills"`
	}
	require.NoError(t, json.Unmarshal(buf.Bytes(), &listed))
	require.Equal(t, "1.0.0", listed.Version)
	require.Equal(t, listedSkill{
		Name: "pulumi-overview", Group: "pulumi", Description: "Use this skill for Pulumi.",
	}, listed.Skills[0])
	require.Len(t, listed.Skills, 3)
}

func TestFetcherRejectsUnexpectedReleaseNames(t *testing.T) {
	t.Parallel()
	for _, tag := range []string{".hidden", "C:v1", `..\v1`, "v1 2", "2.0.11", "v2", "latest"} {
		ts := newTestServer(t)
		ts.latest = tag
		f := fetcher{cacheDir: t.TempDir(), baseURL: ts.URL, now: time.Now}
		_, err := f.fetch(t.Context())
		require.ErrorContains(t, err, "unexpected release tag", tag)
	}
}

func TestLoadReleaseFormat(t *testing.T) {
	t.Parallel()
	load := func(format string) (release, error) {
		files := maps.Clone(testFiles)
		files["agent-skills-1.0.0/pulumi-agent-skills.json"] = format
		dir := filepath.Join(t.TempDir(), "1.0.0")
		require.NoError(t, archive.ExtractTGZWithRemap(bytes.NewReader(tarball(t, files, nil)), dir, skillPath))
		return loadRelease(dir, semver.MustParse("1.0.0"))
	}

	rel, err := load(`{"formatVersion": 1}`)
	require.NoError(t, err)
	require.Len(t, rel.Skills, 3)

	_, err = load(`{"formatVersion": 2}`)
	require.ErrorContains(t, err, "pulumi/agent-skills v1.0.0 uses format 2, which this version of the Pulumi CLI "+
		"doesn't support; upgrade the Pulumi CLI")

	_, err = load(`not json`)
	require.ErrorContains(t, err, "reading the format of pulumi/agent-skills v1.0.0")
}

func TestPrintSkill(t *testing.T) {
	t.Parallel()
	rel := testRelease(t)

	var stdout, stderr bytes.Buffer
	require.NoError(t, printSkill(&stdout, &stderr, rel, "pulumi-overview", "SKILL.md"))
	require.Contains(t, stdout.String(), "# Pulumi")
	require.Equal(t, "\nThe pulumi-overview skill has these other files; print one with "+
		"`pulumi skill get pulumi-overview --file <file>`:\n  scripts/run.sh\n", stderr.String())

	stdout.Reset()
	stderr.Reset()
	require.NoError(t, printSkill(&stdout, &stderr, rel, "pulumi-overview", "./scripts/run.sh"))
	require.Equal(t, "#!/bin/sh\n", stdout.String())
	require.Empty(t, stderr.String())

	stdout.Reset()
	require.NoError(t, printSkill(&stdout, &stderr, rel, "pulumi-cdk-to-pulumi", "SKILL.md"))
	require.Contains(t, stdout.String(), "Migrate CDK.")
	require.Empty(t, stderr.String())
}

func TestPrintSkillErrors(t *testing.T) {
	t.Parallel()
	rel := testRelease(t)

	err := printSkill(io.Discard, io.Discard, rel, "nope", "SKILL.md")
	require.ErrorContains(t, err, `unknown skill "nope"; run `+"`pulumi skill list`")

	err = printSkill(io.Discard, io.Discard, rel, "pulumi-overview", "nope.md")
	require.ErrorContains(t, err, `skill pulumi-overview has no file "nope.md"; its files are: SKILL.md, scripts/run.sh`)

	for _, file := range []string{"../../../README.md", filepath.Join(rel.Skills[0].Dir, "SKILL.md")} {
		err = printSkill(io.Discard, io.Discard, rel, "pulumi-overview", file)
		require.ErrorContains(t, err, "escapes", file)
	}
}
