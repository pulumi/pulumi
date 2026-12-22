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

// Package archive provides support for creating .tar.gz/.tgz archives of local folders and returning the
// in-memory buffer.
package archive

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/logging"
)

// TGZ adds the contents of the provided directory to an in-memory .tar.gz/.tgz and returns the bytes.
func TGZ(dir, prefixPathInsideTar string, useDefaultExcludes bool) ([]byte, error) {
	buffer := &bytes.Buffer{}
	gw := gzip.NewWriter(buffer)
	writer := tar.NewWriter(gw)

	// We trim `dir` from the pathname of every file we add, but we actually want to ensure the files
	// directly under `path` are not added with a path prefix, so we add an extra os.PathSeparator
	// here to the end of the string if it doesn't already end with one.
	if !os.IsPathSeparator(dir[len(dir)-1]) {
		dir = dir + string(os.PathSeparator)
	}

	if err := addDirectoryToTar(writer, dir, dir, prefixPathInsideTar, useDefaultExcludes, nil); err != nil {
		return nil, err
	}

	// Close the tar and gzip writers to flush and write footers.
	if err := writer.Close(); err != nil {
		return nil, err
	}
	if err := gw.Close(); err != nil {
		return nil, err
	}

	logging.V(5).Infof("project archive is %v bytes", buffer.Len())

	return buffer.Bytes(), nil
}

func extractFile(r *tar.Reader, header *tar.Header, root *os.Root, dir string, rename func(string) string) error {
	// Guard against ZipSlip path traversal: ensure the resolved target stays inside dir.
	cleanDir := filepath.Clean(dir)
	relName := rename(header.Name)
	if relName == "" {
		return nil
	}

	path := filepath.Join(cleanDir, relName)
	if path != cleanDir && !strings.HasPrefix(path, cleanDir+string(os.PathSeparator)) {
		return fmt.Errorf("tar entry %q escapes destination directory", header.Name)
	}

	rel, err := filepath.Rel(cleanDir, path)
	if err != nil {
		return err
	}
	for parent := filepath.Dir(rel); parent != "."; parent = filepath.Dir(parent) {
		fi, err := root.Lstat(parent)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		} else if err != nil {
			return fmt.Errorf("extracting %s: %w", path, err)
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("tar entry %q is inside symlinked directory %s", header.Name, parent)
		}
	}

	switch header.Typeflag {
	case tar.TypeDir:
		// Create any directories as needed.
		if _, err := root.Stat(relName); err != nil {
			if err = root.MkdirAll(relName, 0o0700); err != nil {
				return fmt.Errorf("extracting dir %s: %w", path, err)
			}
		}
	case tar.TypeReg:
		// Create any directories as needed. Some tools (notably `npm pack`) don't list
		// directories individually, so if a file is in a directory that doesn't exist, we need
		// to create it here.
		dir := filepath.Dir(relName)
		if _, err := root.Stat(dir); err != nil {
			if err = root.MkdirAll(dir, 0o0700); err != nil {
				return fmt.Errorf("extracting dir %s: %w", filepath.Dir(path), err)
			}
		}

		// Expand files into the target directory.
		if header.Mode > math.MaxUint32 {
			return fmt.Errorf("unexpected file mode %v for %s", header.Mode, header.Name)
		}
		dst, err := root.OpenFile(relName, os.O_CREATE|os.O_RDWR|os.O_TRUNC, os.FileMode(header.Mode))
		if err != nil {
			return fmt.Errorf("opening file %s for extraction: %w", path, err)
		}
		defer contract.IgnoreClose(dst)

		if _, err = io.Copy(dst, r); err != nil {
			return fmt.Errorf("untarring file %s: %w", path, err)
		}
	case tar.TypeSymlink:
		// Guard against symlinks that point outside the extraction directory.
		target := header.Linkname
		if !filepath.IsAbs(target) {
			//nolint:gosec // The resolved target is checked against the destination directory below.
			target = filepath.Join(filepath.Dir(path), target)
		}
		target = filepath.Clean(target)
		if target != cleanDir && !strings.HasPrefix(target, cleanDir+string(os.PathSeparator)) {
			return fmt.Errorf("symlink %s points outside the extraction directory", header.Name)
		}
		slashTarget := filepath.ToSlash(header.Linkname)
		if !filepath.IsAbs(header.Linkname) &&
			(filepath.VolumeName(header.Linkname) != "" || strings.HasPrefix(slashTarget, "/")) {
			return fmt.Errorf("symlink %s points outside the extraction directory", header.Name)
		}
		descended := false
		for component := range strings.SplitSeq(slashTarget, "/") {
			switch component {
			case "", ".":
			case "..":
				if descended {
					return fmt.Errorf("symlink %s target %q goes up after going down", header.Name, header.Linkname)
				}
			default:
				descended = true
			}
		}

		linkDir := filepath.Dir(relName)
		if _, err := root.Stat(linkDir); err != nil {
			if err = root.MkdirAll(linkDir, 0o0700); err != nil {
				return fmt.Errorf("extracting dir %s: %w", filepath.Dir(path), err)
			}
		}

		if _, err := root.Lstat(relName); err == nil {
			if err = root.Remove(relName); err != nil {
				return fmt.Errorf("removing existing file %s before creating symlink: %w", path, err)
			}
		}
		if err := root.Symlink(header.Linkname, relName); err != nil {
			return fmt.Errorf("extracting symlink %s: %w", path, err)
		}
	default:
		return fmt.Errorf("unexpected plugin file type %s (%v)", header.Name, header.Typeflag)
	}

	return nil
}

// ExtractTGZ uncompresses a .tar.gz/.tgz file into a specific directory.
func ExtractTGZ(r io.Reader, dir string) error {
	return ExtractTGZWithRemap(r, dir, func(path string) string { return path })
}

// ExtractTGZ uncompresses a .tar.gz/.tgz file into a specific directory.
//
// rename is called on each file header and can be used to rename files during
// unpacking. If rename returns "", the file will be dropped.
func ExtractTGZWithRemap(r io.Reader, dir string, rename func(path string) string) error {
	return extractTGZ(r, dir, rename, extractLimits{})
}

// ExtractTGZWithLimits is ExtractTGZWithRemap, but fails once the archive expands past 4 GiB or 100,000 entries.
// Use it for archives from partially trusted sources, such as plugins, policy packs and skills.
func ExtractTGZWithLimits(r io.Reader, dir string, rename func(path string) string) error {
	return extractTGZ(r, dir, rename, extractLimits{maxBytes: 4 << 30, maxEntries: 100_000})
}

// extractLimits bounds how much an archive may expand to when it is extracted.
type extractLimits struct {
	// maxBytes is the maximum total size of all entries in the archive. Zero means no limit.
	maxBytes int64
	// maxEntries is the maximum number of entries in the archive. Zero means no limit.
	maxEntries int
}

func extractTGZ(r io.Reader, dir string, rename func(path string) string, limits extractLimits) error {
	// Convert to absolute path so that path traversal checks in extractFile are reliable.
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return fmt.Errorf("resolving destination path: %w", err)
	}

	gzr, err := gzip.NewReader(r)
	if err != nil {
		return fmt.Errorf("uncompressing: %w", err)
	}
	defer contract.IgnoreClose(gzr)

	if err := os.MkdirAll(absDir, 0o0700); err != nil {
		return fmt.Errorf("creating destination directory: %w", err)
	}
	root, err := os.OpenRoot(absDir)
	if err != nil {
		return fmt.Errorf("opening destination directory: %w", err)
	}
	defer contract.IgnoreClose(root)

	tr := tar.NewReader(gzr)
	var entries int
	var size int64
	for {
		header, err := tr.Next()
		if err != nil {
			if err == io.EOF {
				return nil
			}
			return fmt.Errorf("extracting: %w", err)
		}

		entries++
		if limits.maxEntries > 0 && entries > limits.maxEntries {
			return fmt.Errorf("archive has more than %d entries", limits.maxEntries)
		}
		if limits.maxBytes > 0 && header.Size > limits.maxBytes-size {
			return fmt.Errorf("archive expands to more than %d bytes", limits.maxBytes)
		}
		size += header.Size

		if err = extractFile(tr, header, root, absDir, rename); err != nil {
			return err
		}
	}
}

const (
	gitDir        = ".git"
	gitIgnoreFile = ".gitignore"
)

func addDirectoryToTar(writer *tar.Writer, root, dir, prefixPathInsideTar string,
	useDefaultIgnores bool, ignores *ignoreState,
) error {
	ignoreFilePath := filepath.Join(dir, gitIgnoreFile)

	// If there is an ignorefile, process it before looking at any child paths.
	if stat, err := os.Stat(ignoreFilePath); err == nil && !stat.IsDir() {
		logging.V(9).Infof("processing ignore file in %v", dir)

		ignore, err := newGitIgnoreIgnorer(ignoreFilePath)
		if err != nil {
			return fmt.Errorf("could not read ignore file in %v: %w", dir, err)
		}

		ignores = ignores.Append(ignore)
	}

	// If we're at root, also add any .gitignores above us
	if root == dir {
		parent := filepath.Dir(dir)
		// Keep going up till we hit the root of the file system
		for ; parent != filepath.Dir(parent); parent = filepath.Dir(parent) {
			// If there is an ignorefile, process it before looking at any child paths.
			ignoreFilePath := filepath.Join(parent, gitIgnoreFile)
			if stat, err := os.Stat(ignoreFilePath); err == nil && !stat.IsDir() {
				logging.V(9).Infof("processing ignore file in %v", dir)

				ignore, err := newGitIgnoreIgnorer(ignoreFilePath)
				if err != nil {
					return fmt.Errorf("could not read ignore file in %v: %w", dir, err)
				}

				ignores = ignores.Append(ignore)
			}
		}
	}

	if useDefaultIgnores {
		dotGitPath := filepath.Join(dir, gitDir)
		if stat, err := os.Stat(dotGitPath); err == nil {
			ignores = ignores.Append(newPathIgnorer(dotGitPath, stat.IsDir()))
		}
	}

	file, err := os.Open(dir)
	if err != nil {
		return err
	}
	// No defer because we want to close file as soon as possible (right after we call Readdir).

	infos, err := file.Readdir(-1)
	contract.IgnoreClose(file)
	if err != nil {
		return err
	}

	for _, info := range infos {
		// Precompose the entry name to NFC on filesystems that decompose Unicode
		// (macOS), mirroring git's core.precomposeunicode, so NFC-authored ignore
		// patterns match files the filesystem hands back in decomposed form.
		fullName := filepath.Join(dir, precomposeUnicode(info.Name()))

		if !info.IsDir() && ignores.IsIgnored(fullName) {
			logging.V(9).Infof("skip archiving of %v due to ignore file", fullName)
			continue
		}

		// Resolve symlinks (Readdir above calls os.Lstat which does not follow symlinks).
		if info.Mode()&os.ModeSymlink == os.ModeSymlink {
			info, err = os.Stat(fullName)
			if err != nil {
				return err
			}
		}

		if info.Mode().IsDir() {
			err = addDirectoryToTar(writer, root, fullName, prefixPathInsideTar, useDefaultIgnores, ignores)
			if err != nil {
				return err
			}
		} else if info.Mode().IsRegular() {
			logging.V(9).Infof("adding %v to archive", fullName)

			header, err := tar.FileInfoHeader(info, info.Name())
			if err != nil {
				return err
			}

			// Specify the file name, by removing the root prefix.
			// If prefixPathInsideTar is set, use it as a prefix path inside the tar (this, for example,
			// enables all files to be added in the tar file within a "packages" parent directory).
			name := strings.TrimPrefix(fullName, root)
			if prefixPathInsideTar != "" {
				name = filepath.Join(prefixPathInsideTar, name)
			}
			header.Name = filepath.ToSlash(name)

			if err := writer.WriteHeader(header); err != nil {
				return err
			}

			file, err := os.Open(fullName)
			if err != nil {
				return err
			}
			// no defer because we want to close file as soon as possible (right after we call Copy)

			n, err := io.Copy(writer, file)
			contract.IgnoreClose(file)
			if err != nil {
				return err
			}
			if n != header.Size {
				return fmt.Errorf("failed to copy all bytes from %v to tar file", fullName)
			}
		} else {
			logging.V(9).Infof("ignoring special file %v with mode %v", fullName, info.Mode())
		}
	}

	return nil
}
