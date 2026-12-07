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
	"runtime"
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

func releaseFrom(t *testing.T, version string, files map[string]string) release {
	t.Helper()
	dir := filepath.Join(t.TempDir(), version)
	require.NoError(t, archive.ExtractTGZWithRemap(bytes.NewReader(tarball(t, files, nil)), dir, skillPath))
	rel, err := loadRelease(dir, semver.MustParse(version))
	require.NoError(t, err)
	return rel
}

func testRelease(t *testing.T) release {
	t.Helper()
	return releaseFrom(t, "1.0.0", testFiles)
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
	require.Contains(t, full.String(), "pulumi-cdk-to-pulumi  migration            yes")
	require.True(t, strings.HasSuffix(full.String(), "\nSkills from pulumi/agent-skills v1.0.0. Print one with "+
		"`pulumi skill get <name>`, or install them for your coding agents with `pulumi skill install [<skill>...]`.\n"))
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
		Name: "pulumi-overview", Group: "pulumi", Description: "Use this skill for Pulumi.", Default: true,
	}, listed.Skills[0])
	require.False(t, listed.Skills[2].Default)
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
	require.NoError(t, printSkill(&stdout, &stderr, rel, "pulumi-overview"))
	require.Contains(t, stdout.String(), "# Pulumi")
	require.Equal(t, "\nBase directory for this skill: "+rel.Skills[0].Dir+"\n"+
		"Paths in SKILL.md, such as references/ and scripts/, are relative to it.\n", stderr.String())
	require.FileExists(t, filepath.Join(rel.Skills[0].Dir, "scripts", "run.sh"))

	err := printSkill(io.Discard, io.Discard, rel, "nope")
	require.ErrorContains(t, err, `unknown skill "nope"; run `+"`pulumi skill list`")
}

func TestFindSkills(t *testing.T) {
	t.Parallel()
	rel := testRelease(t)

	defaults, err := rel.find(nil)
	require.NoError(t, err)
	require.Len(t, defaults, 2)

	named, err := rel.find([]string{"upstream-patches"})
	require.NoError(t, err)
	require.Equal(t, "upstream-patches", named[0].Name)

	_, err = rel.find([]string{"nope"})
	require.ErrorContains(t, err, `unknown skill "nope"`)

	onlyMaintenance := releaseFrom(t, "9.0.0", map[string]string{
		"agent-skills-9.0.0/package-maintenance/skills/upstream-patches/SKILL.md": "---\ndescription: x\n---\n",
	})
	_, err = onlyMaintenance.find(nil)
	require.ErrorContains(t, err, "has no skills this version of the Pulumi CLI installs by default")
}

func installSkills(t *testing.T, dir string, rel release, skills []skill) (int, string) {
	t.Helper()
	hashes := make(map[string]string, len(skills))
	for _, s := range skills {
		hash, err := hashDir(s.Dir)
		require.NoError(t, err)
		hashes[s.Name] = hash
	}
	var out bytes.Buffer
	installed, err := install(&out, dir, rel, skills, hashes)
	require.NoError(t, err)
	return installed, out.String()
}

func TestInstall(t *testing.T) {
	t.Parallel()
	rel := testRelease(t)
	dir := t.TempDir()

	foreign := filepath.Join(dir, "pulumi-cdk-to-pulumi", "SKILL.md")
	require.NoError(t, os.MkdirAll(filepath.Dir(foreign), 0o755))
	require.NoError(t, os.WriteFile(foreign, []byte("mine"), 0o600))

	skills, err := rel.find(nil)
	require.NoError(t, err)
	installed, out := installSkills(t, dir, rel, skills)
	require.Equal(t, 1, installed)
	require.Equal(t, "  skipped pulumi-cdk-to-pulumi: it already exists and wasn't installed by Pulumi\n", out)

	content, err := os.ReadFile(foreign)
	require.NoError(t, err)
	require.Equal(t, "mine", string(content))

	info, err := os.Stat(filepath.Join(dir, "pulumi-overview", "scripts", "run.sh"))
	require.NoError(t, err)
	if runtime.GOOS != "windows" {
		require.NotZero(t, info.Mode().Perm()&0o100)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "pulumi-overview", markerFile))
	require.NoError(t, err)
	var m marker
	require.NoError(t, json.Unmarshal(raw, &m))
	require.Equal(t, "1.0.0", m.Version)
	require.Len(t, m.Hash, 64)

	installed, _ = installSkills(t, dir, rel, skills)
	require.Equal(t, 1, installed)

	edited := filepath.Join(dir, "pulumi-overview", "SKILL.md")
	require.NoError(t, os.WriteFile(edited, []byte("my edits"), 0o600))
	installed, out = installSkills(t, dir, rel, skills)
	require.Equal(t, 0, installed)
	require.Contains(t, out,
		"  skipped pulumi-overview: it was changed since Pulumi installed it; remove it to reinstall\n")
	content, err = os.ReadFile(edited)
	require.NoError(t, err)
	require.Equal(t, "my edits", string(content))

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 2)
}

func TestInstallRemovesSkillsDroppedFromTheRelease(t *testing.T) {
	t.Parallel()
	files := maps.Clone(testFiles)
	files["agent-skills-0.9.0/pulumi/skills/renamed/SKILL.md"] = "---\ndescription: old\n---\n"
	files["agent-skills-0.9.0/pulumi/skills/edited/SKILL.md"] = "---\ndescription: old\n---\n"
	old := releaseFrom(t, "0.9.0", files)
	rel := testRelease(t)
	dir := t.TempDir()

	oldSkills, err := old.find([]string{"renamed", "edited"})
	require.NoError(t, err)
	installSkills(t, dir, old, oldSkills)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "edited", "SKILL.md"), []byte("mine"), 0o600))

	_, out := installSkills(t, dir, rel, rel.Skills[:1])
	require.Equal(t, "  kept edited: it is no longer part of pulumi/agent-skills, but was changed since Pulumi "+
		"installed it\n  removed renamed: it is no longer part of pulumi/agent-skills\n", out)
	require.NoDirExists(t, filepath.Join(dir, "renamed"))
	require.DirExists(t, filepath.Join(dir, "edited"))
}

func TestInstallTreatsLineEndingChangesAsUnmodified(t *testing.T) {
	t.Parallel()
	rel := testRelease(t)
	dir := t.TempDir()
	installSkills(t, dir, rel, rel.Skills[:1])

	path := filepath.Join(dir, "pulumi-overview", "SKILL.md")
	content, err := os.ReadFile(path)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, bytes.ReplaceAll(content, []byte("\n"), []byte("\r\n")), 0o600))

	installed, out := installSkills(t, dir, rel, rel.Skills[:1])
	require.Equal(t, 1, installed)
	require.Empty(t, out)
}

func TestGlobalTargets(t *testing.T) {
	tests := []struct {
		name   string
		dirs   []string
		env    map[string]string
		expect []string
	}{
		{name: "no agents", expect: []string{".agents/skills"}},
		{name: "only Claude Code", dirs: []string{".claude"}, expect: []string{".claude/skills"}},
		{
			name: "Claude Code and .agents", dirs: []string{".claude", ".agents"},
			expect: []string{".agents/skills", ".claude/skills"},
		},
		{
			name: "Claude Code and Codex", dirs: []string{".claude", ".codex"},
			expect: []string{".agents/skills", ".claude/skills"},
		},
		{
			name: "Claude Code and OpenCode", dirs: []string{".claude", ".config/opencode"},
			expect: []string{".agents/skills", ".claude/skills"},
		},
		{
			name: "CODEX_HOME", dirs: []string{".claude", "codex-home"}, env: map[string]string{"CODEX_HOME": "codex-home"},
			expect: []string{".agents/skills", ".claude/skills"},
		},
		{
			name: "XDG_CONFIG_HOME", dirs: []string{".claude", "xdg/opencode"}, env: map[string]string{"XDG_CONFIG_HOME": "xdg"},
			expect: []string{".agents/skills", ".claude/skills"},
		},
		{
			name: "CLAUDE_CONFIG_DIR", dirs: []string{"claude-config"},
			env:    map[string]string{"CLAUDE_CONFIG_DIR": "claude-config"},
			expect: []string{"claude-config/skills"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home := t.TempDir()
			for _, name := range []string{"CLAUDE_CONFIG_DIR", "CODEX_HOME", "XDG_CONFIG_HOME"} {
				value := ""
				if v, ok := tt.env[name]; ok {
					value = filepath.Join(home, v)
				}
				t.Setenv(name, value)
			}
			for _, dir := range tt.dirs {
				require.NoError(t, os.MkdirAll(filepath.Join(home, dir), 0o755))
			}

			targets := globalTargets(home)
			got := make([]string, 0, len(targets))
			for _, target := range targets {
				rel, err := filepath.Rel(home, target.dir)
				require.NoError(t, err)
				got = append(got, filepath.ToSlash(rel))
			}
			require.Equal(t, tt.expect, got)
		})
	}
}
