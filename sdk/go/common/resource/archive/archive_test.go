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
	"io"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFromFileURI(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "archive.tar")
	var contents bytes.Buffer
	require.NoError(t, tar.NewWriter(&contents).Close())
	require.NoError(t, os.WriteFile(path, contents.Bytes(), 0o600))
	archive := &Archive{}
	stream, err := archive.openURLStream(&url.URL{Scheme: "file", Path: path})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, stream.Close()) })
	data, err := io.ReadAll(stream)
	require.NoError(t, err)
	require.Equal(t, contents.Bytes(), data)

	for _, test := range []struct {
		uri     string
		message string
	}{
		{"file://example.com/archive.tar", "file:// URIs cannot have a host"},
		{"file://user:password@example.com/archive.tar", "file:// URIs cannot have user information"},
		{"file:///archive.tar?token=value", "file:// URIs cannot have a query string"},
		{"file:///archive.tar#member", "file:// URIs cannot have a fragment"},
	} {
		_, err := FromURI(test.uri)
		require.EqualError(t, err, test.message)
	}
}

func TestTarArchiveReaderUnsupportedEntry(t *testing.T) {
	t.Parallel()

	var contents bytes.Buffer
	writer := tar.NewWriter(&contents)
	require.NoError(t, writer.WriteHeader(&tar.Header{
		Name:     "link",
		Typeflag: tar.TypeSymlink,
		Linkname: "target",
	}))
	require.NoError(t, writer.Close())

	reader, err := readTarArchive(io.NopCloser(&contents))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, reader.Close()) })

	_, _, err = reader.Next()
	require.ErrorContains(t, err, `unsupported tar entry "link"`)
}

func TestFileExtentionSniffing(t *testing.T) {
	t.Parallel()

	assert.Equal(t, Format(ZIPArchive), detectArchiveFormat("./some/path/my.zip"))
	assert.Equal(t, Format(TarArchive), detectArchiveFormat("./some/path/my.tar"))
	assert.Equal(t, Format(TarGZIPArchive), detectArchiveFormat("./some/path/my.tar.gz"))
	assert.Equal(t, Format(TarGZIPArchive), detectArchiveFormat("./some/path/my.tgz"))
	assert.Equal(t, Format(JARArchive), detectArchiveFormat("./some/path/my.jar"))
	assert.Equal(t, Format(NotArchive), detectArchiveFormat("./some/path/who.knows"))

	// In #2589 we had cases where a file would look like it had an longer extension, because the suffix would include
	// some stuff after a dot. i.e. we failed to treat "my.file.zip" as a ZIPArchive.
	assert.Equal(t, Format(ZIPArchive), detectArchiveFormat("./some/path/my.file.zip"))
	assert.Equal(t, Format(TarArchive), detectArchiveFormat("./some/path/my.file.tar"))
	assert.Equal(t, Format(TarGZIPArchive), detectArchiveFormat("./some/path/my.file.tar.gz"))
	assert.Equal(t, Format(TarGZIPArchive), detectArchiveFormat("./some/path/my.file.tgz"))
	assert.Equal(t, Format(JARArchive), detectArchiveFormat("./some/path/my.file.jar"))
	assert.Equal(t, Format(NotArchive), detectArchiveFormat("./some/path/who.even.knows"))
}
