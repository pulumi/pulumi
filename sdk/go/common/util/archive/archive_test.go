// Copyright 2016, Pulumi Corporation.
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

package archive

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/text/unicode/norm"
)

func TestIgnoreSimple(t *testing.T) {
	t.Parallel()

	doArchiveTest(t, ".",
		fileContents{name: ".gitignore", contents: []byte("node_modules/pulumi/"), shouldRetain: true},
		fileContents{name: "included.txt", shouldRetain: true},
		fileContents{name: "node_modules/included.txt", shouldRetain: true},
		fileContents{name: "node_modules/pulumi/excluded.txt", shouldRetain: false},
		fileContents{name: "node_modules/pulumi/excluded/excluded.txt", shouldRetain: false})
}

func TestIgnoreNegate(t *testing.T) {
	t.Parallel()

	doArchiveTest(t, ".",
		fileContents{name: ".gitignore", contents: []byte("/*\n!/foo\n/foo/*\n!/foo/bar"), shouldRetain: false},
		fileContents{name: "excluded.txt", shouldRetain: false},
		fileContents{name: "foo/excluded.txt", shouldRetain: false},
		fileContents{name: "foo/baz/exlcuded.txt", shouldRetain: false},
		fileContents{name: "foo/bar/included.txt", shouldRetain: true})
}

func TestNested(t *testing.T) {
	t.Parallel()

	doArchiveTest(t, ".",
		fileContents{name: ".gitignore", contents: []byte("node_modules/pulumi/"), shouldRetain: true},
		fileContents{name: "node_modules/.gitignore", contents: []byte("@pulumi/"), shouldRetain: true},
		fileContents{name: "included.txt", shouldRetain: true},
		fileContents{name: "node_modules/included.txt", shouldRetain: true},
		fileContents{name: "node_modules/pulumi/excluded.txt", shouldRetain: false},
		fileContents{name: "node_modules/@pulumi/pulumi-cloud/excluded.txt", shouldRetain: false})
}

func TestTypicalPythonPolicyPackDir(t *testing.T) {
	t.Parallel()

	doArchiveTest(t, ".",
		fileContents{name: "__main__.py", shouldRetain: true},
		fileContents{name: ".gitignore", contents: []byte("*.pyc\nvenv/\n"), shouldRetain: true},
		fileContents{name: "PulumiPolicy.yaml", shouldRetain: true},
		fileContents{name: "requirements.txt", shouldRetain: true},
		fileContents{name: "venv/bin/activate", shouldRetain: false},
		fileContents{name: "venv/bin/pip", shouldRetain: false},
		fileContents{name: "venv/bin/python", shouldRetain: false},
		fileContents{name: "__pycache__/__main__.cpython-37.pyc", shouldRetain: false})
}

func TestIgnoreContentOfDotGit(t *testing.T) {
	t.Parallel()

	doArchiveTest(t, ".",
		fileContents{name: ".git/HEAD", shouldRetain: false},
		fileContents{name: ".git/objects/00/02ae827766d77ee9e2082fee9adeaae90aff65", shouldRetain: false},
		fileContents{name: "__main__.py", shouldRetain: true},
		fileContents{name: "PulumiPolicy.yaml", shouldRetain: true},
		fileContents{name: "requirements.txt", shouldRetain: true})
}

func TestNestedPath(t *testing.T) {
	t.Parallel()

	doArchiveTest(t, "pkg/",
		fileContents{name: "excluded.txt", shouldRetain: false},
		fileContents{name: "pkg/.gitignore", contents: []byte("node_modules/pulumi/"), shouldRetain: true},
		fileContents{name: "pkg/node_modules/included.txt", shouldRetain: true},
		fileContents{name: "pkg/node_modules/pulumi/excluded.txt", shouldRetain: false},
		fileContents{name: "pkg/node_modules/pulumi/excluded/excluded.txt", shouldRetain: false})
}

func TestIgnoreNestedGitignore(t *testing.T) {
	t.Parallel()

	doArchiveTest(t, "pkg/",
		fileContents{name: ".gitignore", contents: []byte("*.ts"), shouldRetain: false},
		fileContents{name: "excluded.txt", shouldRetain: false},
		fileContents{name: "pkg/.gitignore", contents: []byte("node_modules/pulumi/"), shouldRetain: true},
		fileContents{name: "pkg/node_modules/excluded.ts", shouldRetain: false},
		fileContents{name: "pkg/node_modules/included.txt", shouldRetain: true},
		fileContents{name: "pkg/node_modules/pulumi/excluded.txt", shouldRetain: false},
		fileContents{name: "pkg/node_modules/pulumi/excluded/excluded.txt", shouldRetain: false})
}

// TestIgnorePrecomposesUnicode verifies that a .gitignore pattern authored in
// composed (NFC) form matches a directory whose name is stored decomposed (NFD)
// on disk — mirroring git's core.precomposeunicode. This is macOS-only behavior:
// precomposeUnicode normalizes readdir output to NFC there and is a no-op
// elsewhere, so the test only runs on darwin.
func TestIgnorePrecomposesUnicode(t *testing.T) {
	t.Parallel()

	if runtime.GOOS != "darwin" {
		t.Skip("precomposeUnicode only normalizes on macOS")
	}

	// The directory is created on disk in NFD (decomposed) form while the
	// .gitignore pattern uses NFC (precomposed). APFS preserves the exact bytes
	// we write, so readdir hands the name back in NFD; the match then succeeds
	// only because precomposeUnicode brings it back to NFC before matching.
	nfc := norm.NFC.String("café")
	nfd := norm.NFD.String("café")
	require.NotEqual(t, nfc, nfd, "expected NFC and NFD forms to differ")

	doArchiveTest(t, ".",
		fileContents{name: ".gitignore", contents: []byte(nfc + "/"), shouldRetain: true},
		fileContents{name: "included.txt", shouldRetain: true},
		fileContents{name: nfd + "/excluded.txt", shouldRetain: false})
}

func doArchiveTest(t *testing.T, path string, files ...fileContents) {
	doTest := func(prefixPathInsideTar, path string) {
		tarball, err := archiveContents(t, prefixPathInsideTar, path, files...)
		require.NoError(t, err)

		tarReader := bytes.NewReader(tarball)
		gzr, err := gzip.NewReader(tarReader)
		require.NoError(t, err)
		r := tar.NewReader(gzr)

		checkFiles(t, prefixPathInsideTar, path, files, r)
	}
	for _, prefix := range []string{"", "package"} {
		doTest(prefix, path)
	}
}

func archiveContents(t *testing.T, prefixPathInsideTar, path string, files ...fileContents) ([]byte, error) {
	dir := t.TempDir()

	for _, file := range files {
		name := file.name
		if os.PathSeparator != '/' {
			name = strings.ReplaceAll(name, "/", string(os.PathSeparator))
		}

		err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755)
		if err != nil {
			return nil, err
		}

		err = os.WriteFile(filepath.Join(dir, name), file.contents, 0o600)
		if err != nil {
			return nil, err
		}
	}

	return TGZ(filepath.Join(dir, path), prefixPathInsideTar, true /*useDefaultExcludes*/)
}

func checkFiles(t *testing.T, prefixPathInsideTar, path string, expected []fileContents, r *tar.Reader) {
	var expectedFiles []string
	var actualFiles []string

	for _, f := range expected {
		if f.shouldRetain {
			name := f.name
			if path != "." {
				name = strings.Replace(name, path, "", 1)
			}
			if prefixPathInsideTar != "" {
				// Joining with '/' rather than platform-specific `filepath.Join` because we expect
				// the name in the tar to be using '/'.
				name = fmt.Sprintf("%s/%s", prefixPathInsideTar, name)
			}
			expectedFiles = append(expectedFiles, name)
		}
	}

	for {
		header, err := r.Next()
		if err == io.EOF {
			break
		}
		require.NoError(t, err)

		// Ignore anything other than regular files (e.g. directories) since we only care
		// that the files themselves are correct.
		if header.Typeflag != tar.TypeReg {
			continue
		}

		actualFiles = append(actualFiles, header.Name)
	}

	sort.Strings(expectedFiles)
	sort.Strings(actualFiles)

	assert.Equal(t, expectedFiles, actualFiles)
}

type fileContents struct {
	name         string
	contents     []byte
	shouldRetain bool
}

// buildTGZ produces an in-memory .tar.gz containing the given regular-file entries.
func buildTGZ(t *testing.T, entries map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	for name, content := range entries {
		typ := tar.TypeReg
		if len(content) == 0 {
			typ = tar.TypeDir
		}

		require.NoError(t, tw.WriteHeader(&tar.Header{
			Name:     name,
			Mode:     0o600,
			Size:     int64(len(content)),
			Typeflag: byte(typ),
		}))
		_, err := tw.Write(content)
		require.NoError(t, err)
	}
	require.NoError(t, tw.Close())
	require.NoError(t, gw.Close())
	return buf.Bytes()
}

func TestExtractTGZ(t *testing.T) {
	t.Parallel()

	tarball := buildTGZ(t, map[string][]byte{
		"file.txt":        []byte("hello"),
		"sub":             {},
		"sub/nested.txt":  []byte("world"),
		"sub/dir/leaf.go": []byte("package main"),
	})

	dest := t.TempDir()
	require.NoError(t, ExtractTGZ(bytes.NewReader(tarball), dest))

	for name, want := range map[string]string{
		"file.txt":        "hello",
		"sub/nested.txt":  "world",
		"sub/dir/leaf.go": "package main",
	} {
		got, err := os.ReadFile(filepath.Join(dest, filepath.FromSlash(name)))
		require.NoError(t, err)
		assert.Equal(t, want, string(got))
	}
}

func TestExtractTGZRejectsPathTraversal(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		entry string
	}{
		{"parent", "../escape.txt"},
		{"nested-parent", "a/../../escape.txt"},
		{"deep-parent", "../../../../etc/passwd"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			tarball := buildTGZ(t, map[string][]byte{tc.entry: []byte("malicious")})

			// Extract into a nested directory so the parent of dest is itself a temp dir
			// — that way if the guard fails, the escape lands somewhere observable but
			// still inside the test's tempdir tree.
			parent := t.TempDir()
			dest := filepath.Join(parent, "dest")
			require.NoError(t, os.Mkdir(dest, 0o700))

			err := ExtractTGZ(bytes.NewReader(tarball), dest)
			require.Error(t, err) //nolint:forbidigo // pre-existing
			assert.Contains(t, err.Error(), "escapes destination directory")

			// Make sure nothing was written outside dest.
			escaped, err := filepath.Glob(filepath.Join(parent, "escape.txt"))
			require.NoError(t, err)
			assert.Empty(t, escaped, "file escaped destination directory")
		})
	}
}

//nolint:paralleltest // t.Chdir() requires sequential test execution
func TestExtractTGZRelativePathWithEscape(t *testing.T) {
	// Test that path traversal is caught even when passing a relative destination path.
	// This ensures the absolute path conversion in ExtractTGZ is working.
	tarball := buildTGZ(t, map[string][]byte{
		"../../../../escape.txt": []byte("malicious"),
	})

	// Create a temp directory and use a relative path.
	parent := t.TempDir()
	dest := filepath.Join(parent, "dest")
	require.NoError(t, os.Mkdir(dest, 0o700))

	t.Chdir(parent)

	// Extract using relative path "dest".
	err := ExtractTGZ(bytes.NewReader(tarball), "dest")
	require.Error(t, err) //nolint:forbidigo // pre-existing
	assert.Contains(t, err.Error(), "escapes destination directory")

	// Verify no file was written outside dest.
	escaped, err := filepath.Glob("escape.txt")
	require.NoError(t, err)
	assert.Empty(t, escaped, "file escaped destination directory using relative path")
}

func TestExtractTGZSymlink(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("Skipped on Windows: symlink creation requires elevated privileges")
	}

	buffer := &bytes.Buffer{}
	gw := gzip.NewWriter(buffer)
	tw := tar.NewWriter(gw)

	contents := []byte("hello")
	require.NoError(t, tw.WriteHeader(&tar.Header{
		Name:     "target.txt",
		Typeflag: tar.TypeReg,
		Mode:     0o600,
		Size:     int64(len(contents)),
	}))
	_, err := tw.Write(contents)
	require.NoError(t, err)

	require.NoError(t, tw.WriteHeader(&tar.Header{
		Name:     "link.txt",
		Typeflag: tar.TypeSymlink,
		Linkname: "target.txt",
		Mode:     0o777,
	}))

	require.NoError(t, tw.Close())
	require.NoError(t, gw.Close())

	dir := t.TempDir()
	require.NoError(t, ExtractTGZ(buffer, dir))

	linkPath := filepath.Join(dir, "link.txt")
	target, err := os.Readlink(linkPath)
	require.NoError(t, err)
	assert.Equal(t, "target.txt", target)

	got, err := os.ReadFile(linkPath)
	require.NoError(t, err)
	assert.Equal(t, contents, got)
}

func TestExtractTGZSymlinkEscape(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("Skipped on Windows: symlink creation requires elevated privileges")
	}

	tgzWithSymlink := func(t *testing.T, name, linkname string) io.Reader {
		buffer := &bytes.Buffer{}
		gw := gzip.NewWriter(buffer)
		tw := tar.NewWriter(gw)
		require.NoError(t, tw.WriteHeader(&tar.Header{
			Name:     name,
			Typeflag: tar.TypeSymlink,
			Linkname: linkname,
			Mode:     0o777,
		}))
		require.NoError(t, tw.Close())
		require.NoError(t, gw.Close())
		return buffer
	}

	cases := []struct {
		name     string
		linkname string
		linkpath string
	}{
		{name: "relative parent escape", linkname: "../escape.txt", linkpath: "link.txt"},
		{name: "nested relative escape", linkname: "../../escape.txt", linkpath: "sub/link.txt"},
		{name: "absolute escape", linkname: "/etc/passwd", linkpath: "link.txt"},
		{name: "relative within escape", linkname: "sub/../../../escape.txt", linkpath: "link.txt"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			err := ExtractTGZ(tgzWithSymlink(t, tc.linkpath, tc.linkname), dir)
			require.ErrorContains(t, err, "points outside the extraction directory")

			// Nothing should have been created.
			_, statErr := os.Lstat(filepath.Join(dir, tc.linkpath))
			assert.ErrorIs(t, statErr, os.ErrNotExist)
		})
	}

	t.Run("relative within is allowed", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		err := ExtractTGZ(tgzWithSymlink(t, "sub/link.txt", "../target.txt"), dir)
		require.NoError(t, err)
		target, err := os.Readlink(filepath.Join(dir, "sub", "link.txt"))
		require.NoError(t, err)
		assert.Equal(t, "../target.txt", target)
	})
}

// tarEntry is a single entry for buildTGZEntries.
type tarEntry struct {
	// name is the entry's path inside the archive.
	name string
	// linkname makes the entry a symlink to this target.
	linkname string
	// dir makes the entry a directory.
	dir bool
	// contents is the body of a regular file entry.
	contents string
}

func buildTGZEntries(t testing.TB, entries []tarEntry) *bytes.Buffer {
	t.Helper()

	buffer := &bytes.Buffer{}
	gw := gzip.NewWriter(buffer)
	tw := tar.NewWriter(gw)
	for _, e := range entries {
		hdr := &tar.Header{Name: e.name, Typeflag: tar.TypeReg, Mode: 0o600, Size: int64(len(e.contents))}
		switch {
		case e.dir:
			hdr.Typeflag, hdr.Mode, hdr.Size = tar.TypeDir, 0o700, 0
		case e.linkname != "":
			hdr.Typeflag, hdr.Linkname, hdr.Size = tar.TypeSymlink, e.linkname, 0
		}
		require.NoError(t, tw.WriteHeader(hdr))
		if hdr.Size > 0 {
			_, err := tw.Write([]byte(e.contents))
			require.NoError(t, err)
		}
	}
	require.NoError(t, tw.Close())
	require.NoError(t, gw.Close())
	return buffer
}

func snapshotOutside(t testing.TB, base, dest string) map[string]string {
	t.Helper()

	files := map[string]string{}
	err := filepath.WalkDir(base, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == dest {
			return filepath.SkipDir
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		entry := info.Mode().String()
		if d.Type().IsRegular() {
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			entry += " " + string(b)
		}
		files[path] = entry
		return nil
	})
	require.NoError(t, err)
	return files
}

func requireNoEscapingSymlinks(t testing.TB, dest string) {
	t.Helper()

	realDest, err := filepath.EvalSymlinks(dest)
	require.NoError(t, err)
	err = filepath.WalkDir(dest, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.Type()&fs.ModeSymlink == 0 {
			return err
		}
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil {
			return nil
		}
		require.True(t, resolved == realDest || strings.HasPrefix(resolved, realDest+string(os.PathSeparator)),
			"symlink %s resolves to %s outside of %s", path, resolved, realDest)
		return nil
	})
	require.NoError(t, err)
}

func TestExtractTGZChainedSymlinkEscape(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("Skipped on Windows: symlink creation requires elevated privileges")
	}

	cases := []struct {
		name    string
		entries []tarEntry
		wantErr string
	}{
		{
			name: "link under link",
			entries: []tarEntry{
				{name: "a", linkname: "."},
				{name: "a/b", linkname: ".."},
				{name: "b/victim/bin", contents: "PWNED"},
			},
			wantErr: "is inside symlinked directory a",
		},
		{
			name: "link through sibling link",
			entries: []tarEntry{
				{name: "a", linkname: "."},
				{name: "b", linkname: "a/.."},
				{name: "b/victim/bin", contents: "PWNED"},
			},
			wantErr: "goes up after going down",
		},
		{
			name: "link through nested link",
			entries: []tarEntry{
				{name: "d/a", linkname: ".."},
				{name: "b", linkname: "d/a/.."},
				{name: "b/victim/bin", contents: "PWNED"},
			},
			wantErr: "goes up after going down",
		},
		{
			name: "file through leaf link",
			entries: []tarEntry{
				{name: "a", linkname: "."},
				{name: "b", linkname: "a/../victim/bin"},
				{name: "b", contents: "PWNED"},
			},
			wantErr: "goes up after going down",
		},
		{
			name: "file through chain of leaf links",
			entries: []tarEntry{
				{name: "a", linkname: "."},
				{name: "b", linkname: "a/.."},
				{name: "c", linkname: "b/victim/bin"},
				{name: "c", contents: "PWNED"},
			},
			wantErr: "goes up after going down",
		},
		{
			name: "earlier link redirected by later link",
			entries: []tarEntry{
				{name: "b", linkname: "a/.."},
				{name: "a", linkname: "."},
			},
			wantErr: "goes up after going down",
		},
		{
			name: "dir through link",
			entries: []tarEntry{
				{name: "a", linkname: "."},
				{name: "b", linkname: "a/.."},
				{name: "b/victim/new", dir: true},
			},
			wantErr: "goes up after going down",
		},
		{
			name: "dangling link through missing dir",
			entries: []tarEntry{
				{name: "a", linkname: "."},
				{name: "x", linkname: "a/missing/../.."},
			},
			wantErr: "goes up after going down",
		},
		{
			name: "up after down within destination",
			entries: []tarEntry{
				{name: "link.txt", linkname: "sub/../target.txt"},
			},
			wantErr: "goes up after going down",
		},
		{
			name: "file under link to subdirectory",
			entries: []tarEntry{
				{name: "sub", dir: true},
				{name: "a", linkname: "sub"},
				{name: "a/file.txt", contents: "hello"},
			},
			wantErr: "is inside symlinked directory a",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			base := t.TempDir()
			dest := filepath.Join(base, "dest")
			require.NoError(t, os.Mkdir(dest, 0o700))
			require.NoError(t, os.Mkdir(filepath.Join(base, "victim"), 0o700))
			require.NoError(t, os.WriteFile(filepath.Join(base, "victim", "bin"), []byte("ORIGINAL CONTENTS"), 0o600))
			before := snapshotOutside(t, base, dest)

			err := ExtractTGZ(buildTGZEntries(t, tc.entries), dest)
			require.ErrorContains(t, err, tc.wantErr)

			assert.Equal(t, before, snapshotOutside(t, base, dest))
			requireNoEscapingSymlinks(t, dest)
		})
	}
}

func TestExtractTGZPreexistingEscapingSymlink(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("Skipped on Windows: symlink creation requires elevated privileges")
	}

	base := t.TempDir()
	dest := filepath.Join(base, "dest")
	require.NoError(t, os.Mkdir(dest, 0o700))
	require.NoError(t, os.Symlink("..", filepath.Join(dest, "up")))
	before := snapshotOutside(t, base, dest)

	err := ExtractTGZ(buildTGZEntries(t, []tarEntry{{name: "up/escape.txt", contents: "PWNED"}}), dest)
	require.ErrorContains(t, err, "is inside symlinked directory up")

	assert.Equal(t, before, snapshotOutside(t, base, dest))
}

func TestExtractTGZKeepsUnrelatedSymlinks(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("Skipped on Windows: symlink creation requires elevated privileges")
	}

	dest := t.TempDir()
	require.NoError(t, os.Symlink("..", filepath.Join(dest, "up")))

	require.NoError(t, ExtractTGZ(buildTGZEntries(t, []tarEntry{{name: "file.txt", contents: "hello"}}), dest))

	target, err := os.Readlink(filepath.Join(dest, "up"))
	require.NoError(t, err)
	assert.Equal(t, "..", target)
}

func TestExtractTGZTruncatesExistingFile(t *testing.T) {
	t.Parallel()

	dest := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dest, "file.txt"), []byte("a much longer original"), 0o600))

	require.NoError(t, ExtractTGZ(buildTGZEntries(t, []tarEntry{{name: "file.txt", contents: "short"}}), dest))

	got, err := os.ReadFile(filepath.Join(dest, "file.txt"))
	require.NoError(t, err)
	assert.Equal(t, "short", string(got))
}

func TestExtractTGZChainedSymlinkWithin(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("Skipped on Windows: symlink creation requires elevated privileges")
	}

	dest := t.TempDir()
	require.NoError(t, ExtractTGZ(buildTGZEntries(t, []tarEntry{
		{name: "pkg/lib/file.txt", contents: "hello"},
		{name: "pkg/current", linkname: "lib"},
		{name: "pkg/bin/link.txt", linkname: "../current/file.txt"},
		{name: "top", linkname: "pkg/current"},
	}), dest))

	got, err := os.ReadFile(filepath.Join(dest, "pkg", "bin", "link.txt"))
	require.NoError(t, err)
	assert.Equal(t, "hello", string(got))
	got, err = os.ReadFile(filepath.Join(dest, "top", "file.txt"))
	require.NoError(t, err)
	assert.Equal(t, "hello", string(got))
}

func TestExtractTGZMaxBytes(t *testing.T) {
	t.Parallel()

	tarball := buildTGZEntries(t, []tarEntry{
		{name: "a.txt", contents: strings.Repeat("a", 600)},
		{name: "b.txt", contents: strings.Repeat("b", 600)},
	}).Bytes()
	identity := func(path string) string { return path }

	dest := t.TempDir()
	err := extractTGZ(bytes.NewReader(tarball), dest, identity, 1000, 100)
	require.ErrorContains(t, err, "archive expands to more than 1000 bytes")
	got, err := os.ReadFile(filepath.Join(dest, "a.txt"))
	require.NoError(t, err)
	require.Len(t, got, 600)
	assert.NoFileExists(t, filepath.Join(dest, "b.txt"))

	dest = t.TempDir()
	require.NoError(t, extractTGZ(bytes.NewReader(tarball), dest, identity, 1200, 100))
	assert.FileExists(t, filepath.Join(dest, "b.txt"))
}

func TestExtractTGZBomb(t *testing.T) {
	t.Parallel()

	const size = 64 << 20
	var buf bytes.Buffer
	gw, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	require.NoError(t, err)
	tw := tar.NewWriter(gw)
	require.NoError(t, tw.WriteHeader(&tar.Header{Name: "bomb", Mode: 0o600, Size: size, Typeflag: tar.TypeReg}))
	_, err = tw.Write(make([]byte, size))
	require.NoError(t, err)
	require.NoError(t, tw.Close())
	require.NoError(t, gw.Close())
	require.Less(t, buf.Len(), 1<<20)

	dest := t.TempDir()
	err = extractTGZ(&buf, dest, func(path string) string { return path }, 1<<20, 100)
	require.ErrorContains(t, err, "archive expands to more than 1048576 bytes")
	assert.NoFileExists(t, filepath.Join(dest, "bomb"))
}

// buildTGZDeclaredDirSize builds an archive whose leading directory entry declares
// dirSize without carrying a body, followed by a regular file of contents.
func buildTGZDeclaredDirSize(t *testing.T, dirSize int64, contents string) []byte {
	t.Helper()

	var buffer bytes.Buffer
	gw := gzip.NewWriter(&buffer)
	tw := tar.NewWriter(gw)
	require.NoError(t, tw.WriteHeader(&tar.Header{
		Name: "dir/", Typeflag: tar.TypeDir, Mode: 0o700, Size: dirSize,
	}))
	require.NoError(t, tw.WriteHeader(&tar.Header{
		Name: "dir/file.txt", Typeflag: tar.TypeReg, Mode: 0o600, Size: int64(len(contents)),
	}))
	_, err := tw.Write([]byte(contents))
	require.NoError(t, err)
	require.NoError(t, tw.Close())
	require.NoError(t, gw.Close())
	return buffer.Bytes()
}

func TestExtractTGZDeclaredDirSize(t *testing.T) {
	t.Parallel()

	identity := func(path string) string { return path }

	// A negative declared size must not raise the remaining byte budget.
	dest := t.TempDir()
	tarball := buildTGZDeclaredDirSize(t, -(8 << 30), strings.Repeat("a", 600))
	err := extractTGZ(bytes.NewReader(tarball), dest, identity, 500, 100)
	require.ErrorContains(t, err, "archive expands to more than 500 bytes")
	assert.NoFileExists(t, filepath.Join(dest, "dir", "file.txt"))

	// A size the entry does not carry must not consume the budget either.
	dest = t.TempDir()
	tarball = buildTGZDeclaredDirSize(t, 1<<40, strings.Repeat("a", 600))
	require.NoError(t, extractTGZ(bytes.NewReader(tarball), dest, identity, 1000, 100))
	got, err := os.ReadFile(filepath.Join(dest, "dir", "file.txt"))
	require.NoError(t, err)
	require.Len(t, got, 600)
}

func TestExtractTGZMaxEntries(t *testing.T) {
	t.Parallel()

	entries := make([]tarEntry, 0, 11)
	for i := range 11 {
		entries = append(entries, tarEntry{name: fmt.Sprintf("file%d.txt", i), contents: "x"})
	}
	tarball := buildTGZEntries(t, entries).Bytes()
	dropAll := func(string) string { return "" }

	dest := t.TempDir()
	err := extractTGZ(bytes.NewReader(tarball), dest, func(path string) string { return path }, 1000, 10)
	require.ErrorContains(t, err, "archive has more than 10 entries")
	extracted, err := os.ReadDir(dest)
	require.NoError(t, err)
	require.Len(t, extracted, 10)

	err = extractTGZ(bytes.NewReader(tarball), t.TempDir(), dropAll, 1000, 10)
	require.ErrorContains(t, err, "archive has more than 10 entries")

	require.NoError(t, extractTGZ(bytes.NewReader(tarball), t.TempDir(), dropAll, 1000, 11))
}

func FuzzExtractTGZ(f *testing.F) {
	if runtime.GOOS == "windows" {
		f.Skip("Skipped on Windows: symlink creation requires elevated privileges")
	}

	names := []string{"a", "b", "c", "a/b", "b/c", "c/a", "a/victim/bin", "b/victim/bin", "victim/bin", "d/e"}
	targets := []string{".", "..", "a", "b", "c", "a/..", "b/..", "c/..", "a/b/..", "../victim/bin", "d/../.."}

	f.Add([]byte{2, 0, 0, 2, 3, 1, 1, 7, 0})
	f.Add([]byte{2, 0, 0, 2, 1, 5, 1, 7, 0})
	f.Add([]byte{2, 1, 5, 2, 0, 0})
	f.Add([]byte{0, 9, 0, 1, 2, 0, 2, 4, 10})

	f.Fuzz(func(t *testing.T, ops []byte) {
		var entries []tarEntry
		for i := 0; i+2 < len(ops) && len(entries) < 16; i += 3 {
			e := tarEntry{name: names[int(ops[i+1])%len(names)]}
			switch ops[i] % 3 {
			case 0:
				e.dir = true
			case 1:
				e.contents = "PWNED"
			case 2:
				e.linkname = targets[int(ops[i+2])%len(targets)]
			}
			entries = append(entries, e)
		}

		base := t.TempDir()
		dest := filepath.Join(base, "dest")
		require.NoError(t, os.Mkdir(dest, 0o700))
		require.NoError(t, os.Mkdir(filepath.Join(base, "victim"), 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(base, "victim", "bin"), []byte("ORIGINAL"), 0o600))
		before := snapshotOutside(t, base, dest)

		_ = ExtractTGZ(buildTGZEntries(t, entries), dest)

		assert.Equal(t, before, snapshotOutside(t, base, dest))
		requireNoEscapingSymlinks(t, dest)
	})
}

func TestExtractTGZStripsSpecialModeBits(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("Skipped on Windows: no setuid, setgid or sticky bits")
	}

	modes := map[string]int64{
		"go-special":  0o755 | int64(os.ModeSetuid|os.ModeSetgid|os.ModeSticky),
		"tar-special": 0o7755,
		"file-type":   0o100755,
	}
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	for name, mode := range modes {
		for suffix, content := range map[string]string{"empty": "", "full": "#!/bin/sh\n"} {
			require.NoError(t, tw.WriteHeader(&tar.Header{
				Name:     name + "-" + suffix,
				Mode:     mode,
				Size:     int64(len(content)),
				Typeflag: tar.TypeReg,
			}))
			_, err := tw.Write([]byte(content))
			require.NoError(t, err)
		}
	}
	require.NoError(t, tw.Close())
	require.NoError(t, gw.Close())

	dest := t.TempDir()
	require.NoError(t, ExtractTGZ(&buf, dest))

	for name := range modes {
		for _, suffix := range []string{"empty", "full"} {
			fi, err := os.Stat(filepath.Join(dest, name+"-"+suffix))
			require.NoError(t, err)
			require.True(t, fi.Mode().IsRegular(), name)
			require.Zero(t, fi.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky), name)
			require.Equal(t, os.FileMode(0o100), fi.Mode().Perm()&0o100, name)
		}
	}
}
