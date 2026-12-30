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

package workspace

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"strings"
	"testing"
	stdiotest "testing/iotest"
	"time"

	"github.com/blang/semver"
	git "github.com/go-git/go-git/v6"
	"github.com/go-git/go-git/v6/plumbing"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag"
	"github.com/pulumi/pulumi/sdk/v3/go/common/testing/diagtest"
	"github.com/pulumi/pulumi/sdk/v3/go/common/testing/iotest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPluginNameRegexp(t *testing.T) {
	t.Parallel()

	type expect struct{ Source, Publisher, Name string }
	tests := []struct {
		input    string
		expected *expect
	}{
		{
			input:    "",
			expected: nil,
		},
		{
			input:    "plain",
			expected: &expect{Name: "plain"},
		},
		{
			input:    "publisher/name",
			expected: &expect{Publisher: "publisher", Name: "name"},
		},
		{
			input:    "source/publisher/name",
			expected: &expect{Source: "source", Publisher: "publisher", Name: "name"},
		},
		{
			input:    "extra/source/publisher/name",
			expected: nil,
		},
		{
			input:    "long-name",
			expected: &expect{Name: "long-name"},
		},
		{
			input:    "./some/path",
			expected: nil,
		},
		{
			input:    "/leading/slash",
			expected: nil,
		},
		{
			input:    "../file",
			expected: nil,
		},
	}

	for _, tt := range tests {
		t.Run("", func(t *testing.T) {
			t.Parallel()

			match := PluginNameRegexp.FindStringSubmatch(tt.input)
			if match == nil {
				require.Nil(t, tt.expected)
				return
			}

			assert.Equal(t, tt.expected.Name, match[PluginNameRegexp.SubexpIndex("Name")], "Name")
			assert.Equal(t, tt.expected.Publisher, match[PluginNameRegexp.SubexpIndex("Publisher")], "Publisher")
			assert.Equal(t, tt.expected.Source, match[PluginNameRegexp.SubexpIndex("Source")], "Source")
		})
	}
}

func TestLegacyPluginSelection_Prerelease(t *testing.T) {
	t.Parallel()

	v1 := semver.MustParse("0.1.0")
	v2 := semver.MustParse("0.2.0")
	v3 := semver.MustParse("0.3.0-alpha")
	candidatePlugins := []PluginInfo{
		{
			Name:    "myplugin",
			Kind:    apitype.ResourcePlugin,
			Version: &v1,
		},
		{
			Name:    "myplugin",
			Kind:    apitype.ResourcePlugin,
			Version: &v2,
		},
		{
			Name:    "myplugin",
			Kind:    apitype.ResourcePlugin,
			Version: &v3,
		},
		{
			Name:    "notmyplugin",
			Kind:    apitype.ResourcePlugin,
			Version: &v3,
		},
		{
			Name:    "myplugin",
			Kind:    apitype.AnalyzerPlugin,
			Version: &v3,
		},
	}

	result := LegacySelectCompatiblePlugin(candidatePlugins,
		PluginDescriptor{Kind: apitype.ResourcePlugin, Name: "myplugin", Version: nil})
	require.NotNil(t, result)
	assert.Equal(t, "myplugin", result.Name)
	assert.Equal(t, "0.2.0", result.Version.String())
}

func TestLegacyPluginSelection_PrereleaseRequested(t *testing.T) {
	t.Parallel()

	v1 := semver.MustParse("0.1.0")
	v2 := semver.MustParse("0.2.0-alpha")
	v3 := semver.MustParse("0.3.0-alpha")
	candidatePlugins := []PluginInfo{
		{
			Name:    "myplugin",
			Kind:    apitype.ResourcePlugin,
			Version: &v1,
		},
		{
			Name:    "myplugin",
			Kind:    apitype.ResourcePlugin,
			Version: &v2,
		},
		{
			Name:    "myplugin",
			Kind:    apitype.ResourcePlugin,
			Version: &v3,
		},
		{
			Name:    "notmyplugin",
			Kind:    apitype.ResourcePlugin,
			Version: &v3,
		},
		{
			Name:    "myplugin",
			Kind:    apitype.AnalyzerPlugin,
			Version: &v3,
		},
	}

	v := semver.MustParse("0.2.0")
	result := LegacySelectCompatiblePlugin(candidatePlugins,
		PluginDescriptor{Kind: apitype.ResourcePlugin, Name: "myplugin", Version: &v})
	require.NotNil(t, result)
	assert.Equal(t, "myplugin", result.Name)
	assert.Equal(t, "0.3.0-alpha", result.Version.String())
}

func TestPluginSelection_ExactMatch(t *testing.T) {
	t.Parallel()

	v1 := semver.MustParse("0.1.0")
	v2 := semver.MustParse("0.2.0")
	v3 := semver.MustParse("0.3.0")
	candidatePlugins := []PluginInfo{
		{
			Name:    "myplugin",
			Kind:    apitype.ResourcePlugin,
			Version: &v1,
		},
		{
			Name:    "myplugin",
			Kind:    apitype.ResourcePlugin,
			Version: &v2,
		},
		{
			Name:    "myplugin",
			Kind:    apitype.ResourcePlugin,
			Version: &v3,
		},
		{
			Name:    "notmyplugin",
			Kind:    apitype.ResourcePlugin,
			Version: &v3,
		},
		{
			Name:    "myplugin",
			Kind:    apitype.AnalyzerPlugin,
			Version: &v3,
		},
	}

	version := semver.MustParse("0.2.0")
	result := SelectCompatiblePlugin(candidatePlugins,
		PluginDescriptor{Kind: apitype.ResourcePlugin, Name: "myplugin", Version: &version})
	require.NotNil(t, result)
	assert.Equal(t, "myplugin", result.Name)
	assert.Equal(t, "0.2.0", result.Version.String())
}

func TestPluginSelection_ExactMatchNotFound(t *testing.T) {
	t.Parallel()

	v1 := semver.MustParse("0.1.0")
	v2 := semver.MustParse("0.2.1")
	v3 := semver.MustParse("0.3.0")
	candidatePlugins := []PluginInfo{
		{
			Name:    "myplugin",
			Kind:    apitype.ResourcePlugin,
			Version: &v1,
		},
		{
			Name:    "myplugin",
			Kind:    apitype.ResourcePlugin,
			Version: &v2,
		},
		{
			Name:    "myplugin",
			Kind:    apitype.ResourcePlugin,
			Version: &v3,
		},
		{
			Name:    "notmyplugin",
			Kind:    apitype.ResourcePlugin,
			Version: &v3,
		},
		{
			Name:    "myplugin",
			Kind:    apitype.AnalyzerPlugin,
			Version: &v3,
		},
	}

	version := semver.MustParse("0.2.0")
	result := SelectCompatiblePlugin(candidatePlugins,
		PluginDescriptor{Kind: apitype.ResourcePlugin, Name: "myplugin", Version: &version})
	assert.Nil(t, result)
}

func TestPluginSelection_EmptyVersionNoAlternatives(t *testing.T) {
	t.Parallel()

	v1 := semver.MustParse("0.1.0")
	v2 := semver.MustParse("0.2.1")
	v3 := semver.MustParse("0.3.0")
	candidatePlugins := []PluginInfo{
		{
			Name:    "myplugin",
			Kind:    apitype.ResourcePlugin,
			Version: &v1,
		},
		{
			Name:    "myplugin",
			Kind:    apitype.ResourcePlugin,
			Version: &v2,
		},
		{
			Name:    "myplugin",
			Kind:    apitype.ResourcePlugin,
			Version: nil,
		},
		{
			Name:    "myplugin",
			Kind:    apitype.ResourcePlugin,
			Version: &v3,
		},
		{
			Name:    "notmyplugin",
			Kind:    apitype.ResourcePlugin,
			Version: &v3,
		},
		{
			Name:    "myplugin",
			Kind:    apitype.AnalyzerPlugin,
			Version: &v3,
		},
	}

	version := semver.MustParse("0.2.0")
	result := SelectCompatiblePlugin(candidatePlugins,
		PluginDescriptor{Kind: apitype.ResourcePlugin, Name: "myplugin", Version: &version})
	require.NotNil(t, result)
	assert.Equal(t, "myplugin", result.Name)
	assert.Nil(t, result.Version)
}

func TestPluginSelection_EmptyVersionWithAlternatives(t *testing.T) {
	t.Parallel()

	v1 := semver.MustParse("0.1.0")
	v2 := semver.MustParse("0.2.0")
	v3 := semver.MustParse("0.3.0")
	candidatePlugins := []PluginInfo{
		{
			Name:    "myplugin",
			Kind:    apitype.ResourcePlugin,
			Version: &v1,
		},
		{
			Name:    "myplugin",
			Kind:    apitype.ResourcePlugin,
			Version: &v2,
		},
		{
			Name:    "myplugin",
			Kind:    apitype.ResourcePlugin,
			Version: nil,
		},
		{
			Name:    "myplugin",
			Kind:    apitype.ResourcePlugin,
			Version: nil,
		},
		{
			Name:    "myplugin",
			Kind:    apitype.ResourcePlugin,
			Version: &v3,
		},
		{
			Name:    "notmyplugin",
			Kind:    apitype.ResourcePlugin,
			Version: &v3,
		},
		{
			Name:    "myplugin",
			Kind:    apitype.AnalyzerPlugin,
			Version: &v3,
		},
	}

	version := semver.MustParse("0.2.0")
	result := SelectCompatiblePlugin(candidatePlugins,
		PluginDescriptor{Kind: apitype.ResourcePlugin, Name: "myplugin", Version: &version})
	require.NotNil(t, result)
	assert.Equal(t, "myplugin", result.Name)
	assert.Equal(t, "0.2.0", result.Version.String())
}

func newMockReadCloser(data []byte) (io.ReadCloser, int64, error) {
	return io.NopCloser(bytes.NewReader(data)), int64(len(data)), nil
}

func newMockReadCloserString(data string) (io.ReadCloser, int64, error) {
	return newMockReadCloser([]byte(data))
}

//nolint:paralleltest // mutates environment variables
func TestPluginDownload(t *testing.T) {
	expectedBytes := []byte{1, 2, 3}
	token := "RaNd0m70K3n_"

	t.Run("Pulumi GitHub Releases", func(t *testing.T) {
		t.Setenv("GITHUB_TOKEN", "")
		version := semver.MustParse("4.30.0")
		spec := PluginDescriptor{
			PluginDownloadURL: "",
			Name:              "mockdl",
			Version:           &version,
			Kind:              apitype.PluginKind("resource"),
		}
		source, err := spec.GetSource()
		require.NoError(t, err)
		getHTTPResponse := func(req *http.Request) (io.ReadCloser, int64, error) {
			//nolint:lll
			assert.Equal(t,
				"https://github.com/pulumi/pulumi-mockdl/releases/download/v4.30.0/pulumi-resource-mockdl-v4.30.0-darwin-amd64.tar.gz",
				req.URL.String())
			return newMockReadCloser(expectedBytes)
		}
		r, l, err := source.Download(t.Context(), *spec.Version, "darwin", "amd64", getHTTPResponse)
		require.NoError(t, err)
		readBytes, err := io.ReadAll(r)
		require.NoError(t, err)
		assert.Equal(t, int(l), len(readBytes))
		assert.Equal(t, expectedBytes, readBytes)
	})
	t.Run("get.pulumi.com", func(t *testing.T) {
		version := semver.MustParse("4.32.0")
		spec := PluginDescriptor{
			PluginDownloadURL: "",
			Name:              "otherdl",
			Version:           &version,
			Kind:              apitype.PluginKind("resource"),
		}
		source, err := spec.GetSource()
		require.NoError(t, err)
		getHTTPResponse := func(req *http.Request) (io.ReadCloser, int64, error) {
			//nolint:lll
			if req.URL.String() ==
				"https://github.com/pulumi/pulumi-otherdl/releases/download/v4.32.0/pulumi-resource-otherdl-v4.32.0-darwin-amd64.tar.gz" {
				return nil, -1, errors.New("404 not found")
			}
			if req.URL.String() == "https://api.github.com/repos/pulumi/pulumi-otherdl/releases/tags/v4.32.0" {
				return nil, -1, errors.New("404 not found")
			}
			assert.Equal(t,
				"https://get.pulumi.com/releases/plugins/pulumi-resource-otherdl-v4.32.0-darwin-amd64.tar.gz",
				req.URL.String())
			return newMockReadCloser(expectedBytes)
		}
		r, l, err := source.Download(t.Context(), *spec.Version, "darwin", "amd64", getHTTPResponse)
		require.NoError(t, err)
		readBytes, err := io.ReadAll(r)
		require.NoError(t, err)
		assert.Equal(t, int(l), len(readBytes))
		assert.Equal(t, expectedBytes, readBytes)
	})
	t.Run("Custom http URL", func(t *testing.T) {
		version := semver.MustParse("4.32.0")
		spec := PluginDescriptor{
			PluginDownloadURL: "http://customurl.jfrog.io/artifactory/pulumi-packages/package-name/v${VERSION}/${OS}/${ARCH}",
			Name:              "mockdl",
			Version:           &version,
			Kind:              apitype.PluginKind("resource"),
		}
		source, err := spec.GetSource()
		require.NoError(t, err)
		getHTTPResponse := func(req *http.Request) (io.ReadCloser, int64, error) {
			assert.Equal(t,
				"http://customurl.jfrog.io/artifactory/pulumi-packages/"+
					"package-name/v4.32.0/darwin/amd64/pulumi-resource-mockdl-v4.32.0-darwin-amd64.tar.gz",
				req.URL.String())
			return newMockReadCloser(expectedBytes)
		}
		r, l, err := source.Download(t.Context(), *spec.Version, "darwin", "amd64", getHTTPResponse)
		require.NoError(t, err)
		readBytes, err := io.ReadAll(r)
		require.NoError(t, err)
		assert.Equal(t, int(l), len(readBytes))
		assert.Equal(t, expectedBytes, readBytes)
	})
	t.Run("Custom https URL", func(t *testing.T) {
		version := semver.MustParse("4.32.0")
		spec := PluginDescriptor{
			PluginDownloadURL: "https://customurl.jfrog.io/artifactory/pulumi-packages/" +
				"package-name/${NAME}/v${VERSION}/${OS}/${ARCH}/",
			Name:    "mockdl",
			Version: &version,
			Kind:    apitype.PluginKind("resource"),
		}
		source, err := spec.GetSource()
		require.NoError(t, err)
		getHTTPResponse := func(req *http.Request) (io.ReadCloser, int64, error) {
			assert.Equal(t,
				"https://customurl.jfrog.io/artifactory/pulumi-packages/"+
					"package-name/mockdl/v4.32.0/darwin/amd64/pulumi-resource-mockdl-v4.32.0-darwin-amd64.tar.gz",
				req.URL.String())
			return newMockReadCloser(expectedBytes)
		}
		r, l, err := source.Download(t.Context(), *spec.Version, "darwin", "amd64", getHTTPResponse)
		require.NoError(t, err)
		readBytes, err := io.ReadAll(r)
		require.NoError(t, err)
		assert.Equal(t, int(l), len(readBytes))
		assert.Equal(t, expectedBytes, readBytes)
	})
	t.Run("Private Pulumi GitHub Releases", func(t *testing.T) {
		t.Setenv("GITHUB_TOKEN", token)
		version := semver.MustParse("4.32.0")
		spec := PluginDescriptor{
			PluginDownloadURL: "",
			Name:              "mockdl",
			Version:           &version,
			Kind:              apitype.PluginKind("resource"),
		}
		source, err := spec.GetSource()
		require.NoError(t, err)
		getHTTPResponse := func(req *http.Request) (io.ReadCloser, int64, error) {
			//nolint:lll
			if req.URL.String() ==
				"https://github.com/pulumi/pulumi-mockdl/releases/download/v4.32.0/pulumi-resource-mockdl-v4.32.0-darwin-amd64.tar.gz" {
				return nil, -1, errors.New("404 not found")
			}
			if req.URL.String() == "https://api.github.com/repos/pulumi/pulumi-mockdl/releases/tags/v4.32.0" {
				assert.Equal(t, "token "+token, req.Header.Get("Authorization"))
				assert.Equal(t, "application/json", req.Header.Get("Accept"))
				// Minimal JSON from the releases API to get the test to pass
				return newMockReadCloserString(`{
					"assets": [
					  {
						"url": "https://api.github.com/repos/pulumi/pulumi-mockdl/releases/assets/654321",
						"name": "pulumi-mockdl_4.32.0_checksums.txt"
					  },
					  {
						"url": "https://api.github.com/repos/pulumi/pulumi-mockdl/releases/assets/123456",
						"name": "pulumi-resource-mockdl-v4.32.0-darwin-amd64.tar.gz"
					  }
					]
				  }
				`)
			}

			assert.Equal(t, "https://api.github.com/repos/pulumi/pulumi-mockdl/releases/assets/123456", req.URL.String())
			assert.Equal(t, "token "+token, req.Header.Get("Authorization"))
			assert.Equal(t, "application/octet-stream", req.Header.Get("Accept"))
			return newMockReadCloser(expectedBytes)
		}
		r, l, err := source.Download(t.Context(), *spec.Version, "darwin", "amd64", getHTTPResponse)
		require.NoError(t, err)
		readBytes, err := io.ReadAll(r)
		require.NoError(t, err)
		assert.Equal(t, int(l), len(readBytes))
		assert.Equal(t, expectedBytes, readBytes)
	})
	t.Run("Internal GitHub Releases", func(t *testing.T) {
		t.Setenv("GITHUB_TOKEN", token)
		version := semver.MustParse("4.32.0")
		spec := PluginDescriptor{
			PluginDownloadURL: "github://api.git.org/ourorg/mock",
			Name:              "mockdl",
			Version:           &version,
			Kind:              apitype.PluginKind("resource"),
		}
		source, err := spec.GetSource()
		require.NoError(t, err)
		getHTTPResponse := func(req *http.Request) (io.ReadCloser, int64, error) {
			// Test that the asset isn't on github
			if req.URL.String() == "https://api.github.com/repos/pulumi/pulumi-mockdl/releases/tags/v4.32.0" {
				return nil, -1, errors.New("404 not found")
			}

			if req.URL.String() == "https://api.git.org/repos/ourorg/mock/releases/tags/v4.32.0" {
				assert.Equal(t, "token "+token, req.Header.Get("Authorization"))
				assert.Equal(t, "application/json", req.Header.Get("Accept"))
				// Minimal JSON from the releases API to get the test to pass
				return newMockReadCloserString(`{
					"assets": [
					  {
						"url": "https://api.git.org/repos/ourorg/mock/releases/assets/654321",
						"name": "pulumi-mockdl_4.32.0_checksums.txt"
					  },
					  {
						"url": "https://api.git.org/repos/ourorg/mock/releases/assets/123456",
						"name": "pulumi-resource-mockdl-v4.32.0-darwin-amd64.tar.gz"
					  }
					]
				  }
				`)
			}

			assert.Equal(t, "https://api.git.org/repos/ourorg/mock/releases/assets/123456", req.URL.String())
			assert.Equal(t, "token "+token, req.Header.Get("Authorization"))
			assert.Equal(t, "application/octet-stream", req.Header.Get("Accept"))
			return newMockReadCloser(expectedBytes)
		}
		r, l, err := source.Download(t.Context(), *spec.Version, "darwin", "amd64", getHTTPResponse)
		require.NoError(t, err)
		readBytes, err := io.ReadAll(r)
		require.NoError(t, err)
		assert.Equal(t, int(l), len(readBytes))
		assert.Equal(t, expectedBytes, readBytes)
	})
	t.Run("Pulumi GitHub Releases With Checksum", func(t *testing.T) {
		t.Setenv("GITHUB_TOKEN", "")
		version := semver.MustParse("4.30.0")
		getHTTPResponse := func(req *http.Request) (io.ReadCloser, int64, error) {
			//nolint:lll
			assert.Equal(t,
				"https://github.com/pulumi/pulumi-mockdl/releases/download/v4.30.0/pulumi-resource-mockdl-v4.30.0-darwin-amd64.tar.gz",
				req.URL.String())
			assert.Equal(t, "application/octet-stream", req.Header.Get("Accept"))
			return newMockReadCloser(expectedBytes)
		}

		chksum := "039058c6f2c0cb492c533b0a4d14ef77cc0f78abccced5287d84a1a2011cfb81"

		t.Run("Invalid Checksum", func(t *testing.T) {
			spec := PluginDescriptor{
				PluginDownloadURL: "",
				Name:              "mockdl",
				Version:           &version,
				Kind:              apitype.PluginKind("resource"),
				Checksums: map[string][]byte{
					"darwin-amd64": {0},
				},
			}
			source, err := spec.GetSource()
			require.NoError(t, err)
			r, l, err := source.Download(t.Context(), *spec.Version, "darwin", "amd64", getHTTPResponse)
			require.NoError(t, err)
			readBytes, err := io.ReadAll(r)
			assert.Error(t, err, "invalid checksum, expected 00, actual "+chksum) //nolint:forbidigo // pre-existing
			assert.Equal(t, int(l), len(readBytes))
			assert.Equal(t, expectedBytes, readBytes)
		})

		t.Run("Valid Checksum", func(t *testing.T) {
			checksum, err := hex.DecodeString(chksum)
			require.NoError(t, err)

			spec := PluginDescriptor{
				PluginDownloadURL: "",
				Name:              "mockdl",
				Version:           &version,
				Kind:              apitype.PluginKind("resource"),
				Checksums: map[string][]byte{
					"darwin-amd64": checksum,
				},
			}
			source, err := spec.GetSource()
			require.NoError(t, err)
			r, l, err := source.Download(t.Context(), *spec.Version, "darwin", "amd64", getHTTPResponse)
			require.NoError(t, err)
			readBytes, err := io.ReadAll(r)
			require.NoError(t, err)
			assert.Equal(t, int(l), len(readBytes))
			assert.Equal(t, expectedBytes, readBytes)
		})

		t.Run("Missing Checksum", func(t *testing.T) {
			// In this test the specification has checksums, but is missing the checksum for the current platform.
			// There are two sensible ways to handle this:
			// 1. Behave as if no checksums were specified at all, and simply fall back to not checking anything.
			// 2. Error that the checksum for the current platform is missing.
			// We choose to do the former, for now as that's more lenient.
			spec := PluginDescriptor{
				PluginDownloadURL: "",
				Name:              "mockdl",
				Version:           &version,
				Kind:              apitype.PluginKind("resource"),
				Checksums: map[string][]byte{
					"windows-amd64": {0},
				},
			}
			source, err := spec.GetSource()
			require.NoError(t, err)
			r, l, err := source.Download(t.Context(), *spec.Version, "darwin", "amd64", getHTTPResponse)
			require.NoError(t, err)
			readBytes, err := io.ReadAll(r)
			require.NoError(t, err)
			assert.Equal(t, int(l), len(readBytes))
			assert.Equal(t, expectedBytes, readBytes)
		})
	})
	t.Run("GitLab Releases", func(t *testing.T) {
		t.Setenv("GITLAB_TOKEN", token)
		version := semver.MustParse("1.23.4")
		spec := PluginDescriptor{
			PluginDownloadURL: "gitlab://gitlab.com/278964",
			Name:              "mock-gitlab",
			Version:           &version,
			Kind:              apitype.PluginKind("resource"),
		}
		source, err := spec.GetSource()
		require.NoError(t, err)
		getHTTPResponse := func(req *http.Request) (io.ReadCloser, int64, error) {
			assert.Equal(t,
				"https://gitlab.com/api/v4/projects/278964/releases/v1.23.4/downloads/"+
					"pulumi-resource-mock-gitlab-v1.23.4-windows-arm64.tar.gz", req.URL.String())
			assert.Equal(t, "Bearer "+token, req.Header.Get("Authorization"))
			assert.Equal(t, "application/octet-stream", req.Header.Get("Accept"))
			return newMockReadCloser(expectedBytes)
		}
		r, l, err := source.Download(t.Context(), *spec.Version, "windows", "arm64", getHTTPResponse)
		require.NoError(t, err)
		readBytes, err := io.ReadAll(r)
		require.NoError(t, err)
		assert.Equal(t, int(l), len(readBytes))
		assert.Equal(t, expectedBytes, readBytes)
	})
	t.Run("GitHub Releases with invalid token", func(t *testing.T) {
		t.Setenv("GITHUB_TOKEN", token)
		version := semver.MustParse("4.32.0")
		spec := PluginDescriptor{
			PluginDownloadURL: "",
			Name:              "mockdl",
			Version:           &version,
			Kind:              apitype.PluginKind("resource"),
		}
		source, err := spec.GetSource()
		require.NoError(t, err)
		attempts := 0
		getHTTPResponse := func(req *http.Request) (io.ReadCloser, int64, error) {
			attempts++

			//nolint:lll
			if req.URL.String() ==
				"https://github.com/pulumi/pulumi-mockdl/releases/download/v4.32.0/pulumi-resource-mockdl-v4.32.0-darwin-amd64.tar.gz" {
				return nil, -1, errors.New("404 not found")
			}

			if req.Header.Get("Authorization") == "token "+token {
				// Fail with a 401 Unauthorized
				return nil, -1, &downloadError{code: 401}
			}

			if req.URL.String() ==
				"https://api.github.com/repos/pulumi/pulumi-mockdl/releases/tags/v4.32.0" {
				assert.Equal(t, "", req.Header.Get("Authorization"))
				assert.Equal(t, "application/json", req.Header.Get("Accept"))
				// Minimal JSON from the releases API to get the test to pass
				return newMockReadCloserString(`{
					"assets": [
					  {
						"url": "https://api.github.com/repos/pulumi/pulumi-mockdl/releases/assets/654321",
						"name": "pulumi-mockdl_4.32.0_checksums.txt"
					  },
					  {
						"url": "https://api.github.com/repos/pulumi/pulumi-mockdl/releases/assets/123456",
						"name": "pulumi-resource-mockdl-v4.32.0-darwin-amd64.tar.gz"
					  }
					]
				  }
				`)
			}

			assert.Equal(t, "https://api.github.com/repos/pulumi/pulumi-mockdl/releases/assets/123456", req.URL.String())
			assert.Equal(t, "application/octet-stream", req.Header.Get("Accept"))
			return newMockReadCloser(expectedBytes)
		}
		r, l, err := source.Download(t.Context(), *spec.Version, "darwin", "amd64", getHTTPResponse)
		require.NoError(t, err)
		readBytes, err := io.ReadAll(r)
		require.NoError(t, err)
		// Direct download, failed API attempt with token, then two successful attempts without token.
		assert.Equal(t, 4, attempts)
		assert.Equal(t, int(l), len(readBytes))
		assert.Equal(t, expectedBytes, readBytes)
	})
	t.Run("GitHub Releases with disallowed", func(t *testing.T) {
		t.Setenv("GITHUB_TOKEN", token)
		version := semver.MustParse("5.32.0")
		spec := PluginDescriptor{
			PluginDownloadURL: "",
			Name:              "mockdl",
			Version:           &version,
			Kind:              apitype.PluginKind("resource"),
		}
		source, err := spec.GetSource()
		require.NoError(t, err)
		attempts := 0
		getHTTPResponse := func(req *http.Request) (io.ReadCloser, int64, error) {
			attempts++

			//nolint:lll
			if req.URL.String() ==
				"https://github.com/pulumi/pulumi-mockdl/releases/download/v5.32.0/pulumi-resource-mockdl-v5.32.0-darwin-amd64.tar.gz" {
				return nil, -1, errors.New("404 not found")
			}

			if req.Header.Get("Authorization") == "token "+token {
				// Fail with a 403 Forbidden
				return nil, -1, &downloadError{
					code:   403,
					header: http.Header{"x-ratelimit-remaining": []string{"42"}},
				}
			}

			if req.URL.String() == "https://api.github.com/repos/pulumi/pulumi-mockdl/releases/tags/v5.32.0" {
				assert.Equal(t, "", req.Header.Get("Authorization"))
				assert.Equal(t, "application/json", req.Header.Get("Accept"))
				// Minimal JSON from the releases API to get the test to pass
				return newMockReadCloserString(`{
					"assets": [
					  {
						"url": "https://api.github.com/repos/pulumi/pulumi-mockdl/releases/assets/654321",
						"name": "pulumi-mockdl_5.32.0_checksums.txt"
					  },
					  {
						"url": "https://api.github.com/repos/pulumi/pulumi-mockdl/releases/assets/123456",
						"name": "pulumi-resource-mockdl-v5.32.0-darwin-amd64.tar.gz"
					  }
					]
				  }
				`)
			}

			assert.Equal(t, "https://api.github.com/repos/pulumi/pulumi-mockdl/releases/assets/123456", req.URL.String())
			assert.Equal(t, "application/octet-stream", req.Header.Get("Accept"))
			return newMockReadCloser(expectedBytes)
		}
		r, l, err := source.Download(t.Context(), *spec.Version, "darwin", "amd64", getHTTPResponse)
		require.NoError(t, err)
		readBytes, err := io.ReadAll(r)
		require.NoError(t, err)
		// Direct download, failed API attempt with token, then two successful attempts without token.
		assert.Equal(t, 4, attempts)
		assert.Equal(t, int(l), len(readBytes))
		assert.Equal(t, expectedBytes, readBytes)
	})
}

//nolint:paralleltest // mutates environment variables
func TestPluginGetLatestVersion(t *testing.T) {
	token := "RaNd0m70K3n_"

	t.Run("Pulumi GitHub Releases", func(t *testing.T) {
		t.Setenv("GITHUB_TOKEN", "")
		spec := PluginDescriptor{
			PluginDownloadURL: "",
			Name:              "mock-latest",
			Kind:              apitype.PluginKind("resource"),
		}
		expectedVersion := semver.MustParse("4.37.5")
		source, err := spec.GetSource()
		require.NoError(t, err)
		getHTTPResponse := func(req *http.Request) (io.ReadCloser, int64, error) {
			assert.Equal(t,
				"https://api.github.com/repos/pulumi/pulumi-mock-latest/releases/latest",
				req.URL.String())
			// Minimal JSON from the releases API to get the test to pass
			return newMockReadCloserString(`{
				"tag_name": "v4.37.5"
			}`)
		}
		version, err := source.GetLatestVersion(t.Context(), getHTTPResponse)
		require.NoError(t, err)
		assert.Equal(t, expectedVersion, *version)
	})
	t.Run("Custom http URL", func(t *testing.T) {
		spec := PluginDescriptor{
			PluginDownloadURL: "http://customurl.jfrog.io/artifactory/pulumi-packages/package-name",
			Name:              "mock-latest",
			Kind:              apitype.PluginKind("resource"),
		}
		source, err := spec.GetSource()
		require.NoError(t, err)
		version, err := source.GetLatestVersion(t.Context(), getHTTPResponse)
		assert.Nil(t, version)
		assert.EqualError(t, err, "GetLatestVersion is not supported for plugins from http sources")
	})
	t.Run("Custom https URL", func(t *testing.T) {
		spec := PluginDescriptor{
			PluginDownloadURL: "https://customurl.jfrog.io/artifactory/pulumi-packages/package-name",
			Name:              "mock-latest",
			Kind:              apitype.PluginKind("resource"),
		}
		source, err := spec.GetSource()
		require.NoError(t, err)
		version, err := source.GetLatestVersion(t.Context(), getHTTPResponse)
		assert.Nil(t, version)
		assert.EqualError(t, err, "GetLatestVersion is not supported for plugins from http sources")
	})
	t.Run("Private Pulumi GitHub Releases", func(t *testing.T) {
		t.Setenv("GITHUB_TOKEN", token)
		spec := PluginDescriptor{
			PluginDownloadURL: "",
			Name:              "mock-private",
			Kind:              apitype.PluginKind("resource"),
		}
		expectedVersion := semver.MustParse("4.37.5")
		source, err := spec.GetSource()
		require.NoError(t, err)
		getHTTPResponse := func(req *http.Request) (io.ReadCloser, int64, error) {
			if req.URL.String() == "https://api.github.com/repos/pulumi/pulumi-mock-private/releases/latest" {
				assert.Equal(t, "token "+token, req.Header.Get("Authorization"))
				assert.Equal(t, "application/json", req.Header.Get("Accept"))
				// Minimal JSON from the releases API to get the test to pass
				return newMockReadCloserString(`{
					"tag_name": "v4.37.5"
				}`)
			}

			panic("Unexpected call to getHTTPResponse")
		}
		version, err := source.GetLatestVersion(t.Context(), getHTTPResponse)
		require.NoError(t, err)
		assert.Equal(t, expectedVersion, *version)
	})
	t.Run("Internal GitHub Releases", func(t *testing.T) {
		t.Setenv("GITHUB_TOKEN", token)
		spec := PluginDescriptor{
			PluginDownloadURL: "github://api.git.org/ourorg/mock",
			Name:              "mock-private",
			Kind:              apitype.PluginKind("resource"),
		}
		expectedVersion := semver.MustParse("4.37.5")
		source, err := spec.GetSource()
		require.NoError(t, err)
		getHTTPResponse := func(req *http.Request) (io.ReadCloser, int64, error) {
			if req.URL.String() == "https://api.git.org/repos/ourorg/mock/releases/latest" {
				assert.Equal(t, "token "+token, req.Header.Get("Authorization"))
				assert.Equal(t, "application/json", req.Header.Get("Accept"))
				// Minimal JSON from the releases API to get the test to pass
				return newMockReadCloserString(`{
					"tag_name": "v4.37.5"
				}`)
			}

			panic("Unexpected call to getHTTPResponse")
		}
		version, err := source.GetLatestVersion(t.Context(), getHTTPResponse)
		require.NoError(t, err)
		assert.Equal(t, expectedVersion, *version)
	})
	t.Run("GitLab Releases", func(t *testing.T) {
		t.Setenv("GITLAB_TOKEN", token)
		spec := PluginDescriptor{
			PluginDownloadURL: "gitlab://gitlab.com/278964",
			Name:              "mock-gitlab",
			Kind:              apitype.PluginKind("resource"),
		}
		expectedVersion := semver.MustParse("1.23.0")
		source, err := spec.GetSource()
		require.NoError(t, err)
		getHTTPResponse := func(req *http.Request) (io.ReadCloser, int64, error) {
			if req.URL.String() == "https://gitlab.com/api/v4/projects/278964/releases/permalink/latest" {
				assert.Equal(t, "Bearer "+token, req.Header.Get("Authorization"))
				assert.Equal(t, "application/json", req.Header.Get("Accept"))

				// Minimal JSON from the releases API to get the test to pass
				return newMockReadCloserString(`{
					"tag_name": "v1.23"
				}`)
			}

			panic("Unexpected call to getHTTPResponse")
		}
		version, err := source.GetLatestVersion(t.Context(), getHTTPResponse)
		require.NoError(t, err)
		assert.Equal(t, expectedVersion, *version)
	})
	t.Run("Hit GitHub ratelimit", func(t *testing.T) {
		t.Setenv("GITHUB_TOKEN", "")
		spec := PluginDescriptor{
			PluginDownloadURL: "",
			Name:              "mock-latest",
			Kind:              apitype.PluginKind("resource"),
		}
		source, err := spec.GetSource()
		require.NoError(t, err)
		getHTTPResponse := func(req *http.Request) (io.ReadCloser, int64, error) {
			return nil, 0, newDownloadError(403, req.URL, http.Header{"X-Ratelimit-Remaining": []string{"0"}})
		}
		_, err = source.GetLatestVersion(t.Context(), getHTTPResponse)
		assert.ErrorContains(t, err, "rate limit exceeded")
		assert.ErrorContains(t, err, "https://api.github.com/repos/pulumi/pulumi-mock-latest/releases/latest")
	})
}

func TestParsePluginDownloadURLOverride(t *testing.T) {
	t.Parallel()

	type match struct {
		name string
		url  string
		ok   bool
	}

	tests := []struct {
		input         string
		expected      pluginDownloadOverrideArray
		matches       []match
		expectedError string
	}{
		{
			input:    "",
			expected: pluginDownloadOverrideArray{},
		},
		{
			input: "^foo.*=https://foo",
			expected: pluginDownloadOverrideArray{
				{
					reg: regexp.MustCompile("^foo.*"),
					url: "https://foo",
				},
			},
			matches: []match{
				{
					name: "foo",
					url:  "https://foo",
					ok:   true,
				},
				{
					name: "foo-bar",
					url:  "https://foo",
					ok:   true,
				},
				{
					name: "fo",
					url:  "",
					ok:   false,
				},
				{
					name: "",
					url:  "",
					ok:   false,
				},
				{
					name: "nope",
					url:  "",
					ok:   false,
				},
			},
		},
		{
			input: "^foo.*=https://foo,^bar.*=https://bar",
			expected: pluginDownloadOverrideArray{
				{
					reg: regexp.MustCompile("^foo.*"),
					url: "https://foo",
				},
				{
					reg: regexp.MustCompile("^bar.*"),
					url: "https://bar",
				},
			},
			matches: []match{
				{
					name: "foo",
					url:  "https://foo",
					ok:   true,
				},
				{
					name: "foo-bar",
					url:  "https://foo",
					ok:   true,
				},
				{
					name: "fo",
					url:  "",
					ok:   false,
				},
				{
					name: "",
					url:  "",
					ok:   false,
				},
				{
					name: "bar",
					url:  "https://bar",
					ok:   true,
				},
				{
					name: "barbaz",
					url:  "https://bar",
					ok:   true,
				},
				{
					name: "ba",
					url:  "",
					ok:   false,
				},
				{
					name: "nope",
					url:  "",
					ok:   false,
				},
			},
		},
		{
			input:         "=", // missing regex and url
			expectedError: "expected format to be \"regexp1=URL1,regexp2=URL2\"; got \"=\"",
		},
		{
			input:         "^foo.*=", // missing url
			expectedError: "expected format to be \"regexp1=URL1,regexp2=URL2\"; got \"^foo.*=\"",
		},
		{
			input:         "=https://foo", // missing regex
			expectedError: "expected format to be \"regexp1=URL1,regexp2=URL2\"; got \"=https://foo\"",
		},
		{
			input:         "^foo.*=https://foo,", // trailing comma
			expectedError: "expected format to be \"regexp1=URL1,regexp2=URL2\"; got \"^foo.*=https://foo,\"",
		},
		{
			input:         "[=https://foo", // invalid regex
			expectedError: "error parsing regexp: missing closing ]: `[`",
		},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			t.Parallel()

			actual, err := parsePluginDownloadURLOverrides(tt.input)
			if tt.expectedError != "" {
				assert.EqualError(t, err, tt.expectedError)
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, tt.expected, actual)

			if len(tt.matches) > 0 {
				for _, match := range tt.matches {
					actualURL, actualOK := actual.get(match.name)
					assert.Equal(t, match.url, actualURL)
					assert.Equal(t, match.ok, actualOK)
				}
			}
		})
	}
}

func TestParsePluginHostOverrides(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		input       string
		expected    map[string]hostOverride
		expectedErr string
	}{
		{
			name:     "empty string returns empty map",
			input:    "",
			expected: map[string]hostOverride{},
		},
		{
			name:  "bare hostname assumes https and empty path",
			input: "api.github.com=github-api.myproxy.test",
			expected: map[string]hostOverride{
				"api.github.com": {scheme: "https", host: "github-api.myproxy.test", path: ""},
			},
		},
		{
			name:  "full URL with subpath (Artifactory generic remote)",
			input: "api.github.com=https://testartifactory.my.de/artifactory/github-api-remote",
			expected: map[string]hostOverride{
				"api.github.com": {
					scheme: "https",
					host:   "testartifactory.my.de",
					path:   "/artifactory/github-api-remote",
				},
			},
		},
		{
			name:  "full URL with subpath — trailing slash stripped",
			input: "api.github.com=https://testartifactory.my.de/artifactory/github-api-remote/",
			expected: map[string]hostOverride{
				"api.github.com": {
					scheme: "https",
					host:   "testartifactory.my.de",
					path:   "/artifactory/github-api-remote",
				},
			},
		},
		{
			name:  "full URL without path",
			input: "api.github.com=https://simpleproxy.myproxy.test",
			expected: map[string]hostOverride{
				"api.github.com": {scheme: "https", host: "simpleproxy.myproxy.test", path: ""},
			},
		},
		{
			name: "multiple pairs with subpaths",
			input: "api.github.com=https://artifactory.example.com/artifactory/github-api," +
				"github.com=https://artifactory.example.com/artifactory/github-com",
			expected: map[string]hostOverride{
				"api.github.com": {
					scheme: "https",
					host:   "artifactory.example.com",
					path:   "/artifactory/github-api",
				},
				"github.com": {
					scheme: "https",
					host:   "artifactory.example.com",
					path:   "/artifactory/github-com",
				},
			},
		},
		{
			name:  "host with port",
			input: "localhost:8080=https://proxy.example.com:9090/base",
			expected: map[string]hostOverride{
				"localhost:8080": {scheme: "https", host: "proxy.example.com:9090", path: "/base"},
			},
		},
		{
			name: "three pairs covering all default sources",
			input: "api.github.com=https://a.proxy.test/gh-api," +
				"github.com=https://a.proxy.test/gh-com," +
				"get.pulumi.com=https://a.proxy.test/pulumi",
			expected: map[string]hostOverride{
				"api.github.com": {scheme: "https", host: "a.proxy.test", path: "/gh-api"},
				"github.com":     {scheme: "https", host: "a.proxy.test", path: "/gh-com"},
				"get.pulumi.com": {scheme: "https", host: "a.proxy.test", path: "/pulumi"},
			},
		},
		{
			name:  "missing value",
			input: "api.github.com=",
			expectedErr: `expected format to be "host1=https://proxy1/path,host2=https://proxy2"; ` +
				`got "api.github.com="`,
		},
		{
			name:  "missing key",
			input: "=https://myproxy.test",
			expectedErr: `expected format to be "host1=https://proxy1/path,host2=https://proxy2"; ` +
				`got "=https://myproxy.test"`,
		},
		{
			name:  "no equals sign",
			input: "api.github.com",
			expectedErr: `expected format to be "host1=https://proxy1/path,host2=https://proxy2"; ` +
				`got "api.github.com"`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := parsePluginHostOverrides(tt.input)
			if tt.expectedErr != "" {
				require.EqualError(t, err, tt.expectedErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.expected, got)
		})
	}
}

// TestPluginHostOverridesBuildRequest verifies that host overrides are applied transparently
// in buildHTTPRequest for every source type, including the Artifactory subpath case.
//
//nolint:paralleltest // mutates pluginHostOverridesParsed
func TestPluginHostOverridesBuildRequest(t *testing.T) {
	const (
		artifactoryHost = "testartifactory.my.de"
		apiPath         = "/artifactory/github-api-generic-remote"
		dlPath          = "/artifactory/github-com-generic-remote"
		pulumiPath      = "/artifactory/pulumi-generic-remote"
	)
	expectedBytes := []byte{1, 2, 3}
	version := semver.MustParse("1.2.3")

	// setOverrides sets pluginHostOverridesParsed for the duration of the sub-test and
	// restores it on cleanup.
	setOverrides := func(t *testing.T, m map[string]hostOverride) {
		t.Helper()
		orig := pluginHostOverridesParsed
		pluginHostOverridesParsed = m
		t.Cleanup(func() { pluginHostOverridesParsed = orig })
	}

	t.Run("Artifactory subpath - GetLatestVersion prepends path prefix", func(t *testing.T) {
		setOverrides(t, map[string]hostOverride{
			"api.github.com": {scheme: "https", host: artifactoryHost, path: apiPath},
		})

		spec := PluginDescriptor{Name: "mockdl", Kind: apitype.ResourcePlugin}
		source, err := spec.GetSource()
		require.NoError(t, err)

		getHTTPResponse := func(req *http.Request) (io.ReadCloser, int64, error) {
			assert.Equal(t, artifactoryHost, req.URL.Host)
			assert.Equal(t, artifactoryHost, req.Host)
			assert.Equal(t,
				"https://"+artifactoryHost+apiPath+"/repos/pulumi/pulumi-mockdl/releases/latest",
				req.URL.String())
			return newMockReadCloserString(`{"tag_name":"v1.2.3"}`)
		}
		got, err := source.GetLatestVersion(t.Context(), getHTTPResponse)
		require.NoError(t, err)
		assert.Equal(t, version, *got)
	})

	t.Run("Artifactory subpath - direct archive download prepends path prefix", func(t *testing.T) {
		setOverrides(t, map[string]hostOverride{
			"api.github.com": {scheme: "https", host: artifactoryHost, path: apiPath},
			"github.com":     {scheme: "https", host: artifactoryHost, path: dlPath},
		})

		spec := PluginDescriptor{
			Name:    "mockdl",
			Kind:    apitype.ResourcePlugin,
			Version: &version,
		}
		source, err := spec.GetSource()
		require.NoError(t, err)

		getHTTPResponse := func(req *http.Request) (io.ReadCloser, int64, error) {
			assert.Equal(t, artifactoryHost, req.URL.Host)
			assert.Equal(t, artifactoryHost, req.Host)
			assert.Equal(t,
				"https://"+artifactoryHost+dlPath+
					"/pulumi/pulumi-mockdl/releases/download/v1.2.3/"+
					"pulumi-resource-mockdl-v1.2.3-linux-amd64.tar.gz",
				req.URL.String())
			return newMockReadCloser(expectedBytes)
		}
		r, l, err := source.Download(t.Context(), version, "linux", "amd64", getHTTPResponse)
		require.NoError(t, err)
		b, err := io.ReadAll(r)
		require.NoError(t, err)
		assert.Equal(t, int(l), len(b))
		assert.Equal(t, expectedBytes, b)
	})

	t.Run("Artifactory subpath - API fallback rewrites asset URL host+path", func(t *testing.T) {
		// Direct download returns 404 → falls back to release API.
		// The asset URL in the API JSON references api.github.com; buildHTTPRequest rewrites it
		// to the Artifactory path before the follow-up download is made.
		setOverrides(t, map[string]hostOverride{
			"api.github.com": {scheme: "https", host: artifactoryHost, path: apiPath},
			"github.com":     {scheme: "https", host: artifactoryHost, path: dlPath},
		})

		spec := PluginDescriptor{
			Name:    "mockdl",
			Kind:    apitype.ResourcePlugin,
			Version: &version,
		}
		source, err := spec.GetSource()
		require.NoError(t, err)

		assetName := "pulumi-resource-mockdl-v1.2.3-linux-amd64.tar.gz"
		// GitHub API always returns api.github.com-absolute asset URLs in its JSON.
		apiAssetURL := "https://api.github.com/repos/pulumi/pulumi-mockdl/releases/assets/99"

		var seen []string
		getHTTPResponse := func(req *http.Request) (io.ReadCloser, int64, error) {
			seen = append(seen, req.URL.String())
			assert.Equal(t, artifactoryHost, req.Host)
			switch req.URL.String() {
			case "https://" + artifactoryHost + dlPath +
				"/pulumi/pulumi-mockdl/releases/download/v1.2.3/" + assetName:
				return nil, -1, errors.New("404 not found")
			case "https://" + artifactoryHost + apiPath +
				"/repos/pulumi/pulumi-mockdl/releases/tags/v1.2.3":
				return newMockReadCloserString(
					`{"assets":[{"name":"` + assetName + `","url":"` + apiAssetURL + `"}]}`)
			case "https://" + artifactoryHost + apiPath +
				"/repos/pulumi/pulumi-mockdl/releases/assets/99":
				return newMockReadCloser(expectedBytes)
			default:
				t.Errorf("unexpected request: %s", req.URL)
				return nil, -1, errors.New("unexpected request")
			}
		}
		r, l, err := source.Download(t.Context(), version, "linux", "amd64", getHTTPResponse)
		require.NoError(t, err)
		b, err := io.ReadAll(r)
		require.NoError(t, err)
		assert.Equal(t, int(l), len(b))
		assert.Equal(t, expectedBytes, b)

		require.Len(t, seen, 3)
		assert.Equal(t,
			"https://"+artifactoryHost+dlPath+"/pulumi/pulumi-mockdl/releases/download/v1.2.3/"+assetName,
			seen[0])
		assert.Equal(t,
			"https://"+artifactoryHost+apiPath+"/repos/pulumi/pulumi-mockdl/releases/tags/v1.2.3",
			seen[1])
		assert.Equal(t,
			"https://"+artifactoryHost+apiPath+"/repos/pulumi/pulumi-mockdl/releases/assets/99",
			seen[2])
	})

	t.Run("Artifactory subpath - get.pulumi.com fallback prepends path prefix", func(t *testing.T) {
		setOverrides(t, map[string]hostOverride{
			// Make GitHub attempts fail so fallbackSource reaches get.pulumi.com.
			"api.github.com": {scheme: "https", host: artifactoryHost, path: apiPath},
			"github.com":     {scheme: "https", host: artifactoryHost, path: dlPath},
			"get.pulumi.com": {scheme: "https", host: artifactoryHost, path: pulumiPath},
		})

		spec := PluginDescriptor{
			// "otherdl" has no real GitHub releases, so both GitHub download attempts
			// return 404 and fallbackSource falls through to get.pulumi.com.
			Name:    "otherdl",
			Kind:    apitype.ResourcePlugin,
			Version: &version,
		}
		source, err := spec.GetSource()
		require.NoError(t, err)

		getHTTPResponse := func(req *http.Request) (io.ReadCloser, int64, error) {
			if req.URL.Host == artifactoryHost && req.URL.Path == pulumiPath+
				"/releases/plugins/pulumi-resource-otherdl-v1.2.3-linux-amd64.tar.gz" {
				assert.Equal(t, artifactoryHost, req.Host)
				return newMockReadCloser(expectedBytes)
			}
			// GitHub attempts return 404 to trigger the fallback.
			return nil, -1, errors.New("404 not found")
		}
		r, l, err := source.Download(t.Context(), version, "linux", "amd64", getHTTPResponse)
		require.NoError(t, err)
		b, err := io.ReadAll(r)
		require.NoError(t, err)
		assert.Equal(t, int(l), len(b))
		assert.Equal(t, expectedBytes, b)
	})

	t.Run("Artifactory subpath - GitLab download prepends path prefix", func(t *testing.T) {
		setOverrides(t, map[string]hostOverride{
			"gitlab.com": {scheme: "https", host: artifactoryHost, path: "/artifactory/gitlab-remote"},
		})

		spec := PluginDescriptor{
			Name:              "mockdl",
			Kind:              apitype.ResourcePlugin,
			Version:           &version,
			PluginDownloadURL: "gitlab://gitlab.com/12345",
		}
		source, err := spec.GetSource()
		require.NoError(t, err)

		getHTTPResponse := func(req *http.Request) (io.ReadCloser, int64, error) {
			assert.Equal(t, artifactoryHost, req.URL.Host)
			assert.Equal(t, artifactoryHost, req.Host)
			assert.True(t, strings.HasPrefix(req.URL.Path, "/artifactory/gitlab-remote/"),
				"expected path to start with Artifactory prefix, got: %s", req.URL.Path)
			return newMockReadCloser(expectedBytes)
		}
		r, l, err := source.Download(t.Context(), version, "linux", "amd64", getHTTPResponse)
		require.NoError(t, err)
		b, err := io.ReadAll(r)
		require.NoError(t, err)
		assert.Equal(t, int(l), len(b))
		assert.Equal(t, expectedBytes, b)
	})

	t.Run("bare hostname (no path) still works", func(t *testing.T) {
		setOverrides(t, map[string]hostOverride{
			"api.github.com": {scheme: "https", host: "simpleproxy.myproxy.test", path: ""},
		})

		spec := PluginDescriptor{Name: "mockdl", Kind: apitype.ResourcePlugin}
		source, err := spec.GetSource()
		require.NoError(t, err)

		getHTTPResponse := func(req *http.Request) (io.ReadCloser, int64, error) {
			assert.Equal(t, "simpleproxy.myproxy.test", req.URL.Host)
			assert.Equal(t, "simpleproxy.myproxy.test", req.Host)
			assert.Equal(t,
				"https://simpleproxy.myproxy.test/repos/pulumi/pulumi-mockdl/releases/latest",
				req.URL.String())
			return newMockReadCloserString(`{"tag_name":"v1.2.3"}`)
		}
		got, err := source.GetLatestVersion(t.Context(), getHTTPResponse)
		require.NoError(t, err)
		assert.Equal(t, version, *got)
	})

	t.Run("no overrides leaves URLs unchanged", func(t *testing.T) {
		setOverrides(t, map[string]hostOverride{})

		spec := PluginDescriptor{Name: "mockdl", Kind: apitype.ResourcePlugin}
		source, err := spec.GetSource()
		require.NoError(t, err)

		getHTTPResponse := func(req *http.Request) (io.ReadCloser, int64, error) {
			assert.Equal(t, "api.github.com", req.URL.Host)
			assert.Equal(t, "api.github.com", req.Host)
			return newMockReadCloserString(`{"tag_name":"v1.2.3"}`)
		}
		_, err = source.GetLatestVersion(t.Context(), getHTTPResponse)
		require.NoError(t, err)
	})
}

func TestPluginDownloadOverrideArray_Get(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name          string
		overrides     pluginDownloadOverrideArray
		input         string
		expectedURL   string
		expectedMatch bool
	}{
		{
			name: "No match",
			overrides: pluginDownloadOverrideArray{
				{reg: regexp.MustCompile(`^test-plugin$`), url: "https://example.com/test-plugin"},
			},
			input:         "another-plugin",
			expectedURL:   "",
			expectedMatch: false,
		},
		{
			name: "Simple match",
			overrides: pluginDownloadOverrideArray{
				{reg: regexp.MustCompile(`^test-plugin$`), url: "https://example.com/test-plugin"},
			},
			input:         "test-plugin",
			expectedURL:   "https://example.com/test-plugin",
			expectedMatch: true,
		},
		{
			name: "Match with name placeholders",
			overrides: pluginDownloadOverrideArray{
				{
					reg: regexp.MustCompile(`^(?P<org>[\w-]+)-v(?P<repo>\d+\.\d+\.\d+)$`),
					url: "https://example.com/${org}/${repo}/plugin.zip",
				},
			},
			input:         "my-plugin-v1.2.3",
			expectedURL:   "https://example.com/my-plugin/1.2.3/plugin.zip",
			expectedMatch: true,
		},
		{
			name: "Match with index placeholders",
			overrides: pluginDownloadOverrideArray{
				{
					reg: regexp.MustCompile(`^(?P<org>[\w-]+)-v(?P<repo>\d+\.\d+\.\d+)$`),
					url: "https://example.com/$1/$2/plugin.zip",
				},
			},
			input:         "my-plugin-v1.2.3",
			expectedURL:   "https://example.com/my-plugin/1.2.3/plugin.zip",
			expectedMatch: true,
		},
		{
			name: "Match with $0 placeholder",
			overrides: pluginDownloadOverrideArray{
				{reg: regexp.MustCompile(`^.+$`), url: "https://example.com/downloads?source=$0"},
			},
			input:         "test-plugin",
			expectedURL:   "https://example.com/downloads?source=test-plugin",
			expectedMatch: true,
		},
		{
			name: "Multiple overrides, second matches",
			overrides: pluginDownloadOverrideArray{
				{reg: regexp.MustCompile(`^test-plugin$`), url: "https://example.com/test-plugin"},
				{reg: regexp.MustCompile(`^another-plugin$`), url: "https://example.com/another-plugin"},
			},
			input:         "another-plugin",
			expectedURL:   "https://example.com/another-plugin",
			expectedMatch: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			actualURL, actualMatch := tt.overrides.get(tt.input)
			if actualURL != tt.expectedURL {
				assert.Equal(t, tt.expectedURL, actualURL)
			}
			if actualMatch != tt.expectedMatch {
				assert.Equal(t, tt.expectedMatch, actualMatch)
			}
		})
	}
}

func TestDownloadToFile_retries(t *testing.T) {
	t.Parallel()

	// Verifies that DownloadToFile retries on transient errors
	// when trying to download plugins,
	// and that it calls the wrapper and retry functions as expected.
	//
	// Regression test for https://github.com/pulumi/pulumi/issues/12456.

	var numRequests int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodGet, r.Method, "expected GET request")
		assert.Regexp(t, `/pulumi-language-myplugin-v1.0.0-\S+\.tar\.gz`, r.URL.Path,
			"unexpected URL path")

		// Fails all requests with a 500 error.
		// This will cause every download attempt to fail
		// and be retried.
		w.WriteHeader(http.StatusInternalServerError)

		numRequests++
	}))
	t.Cleanup(server.Close)
	defer func() {
		assert.Equal(t, 5, numRequests,
			"server received more requests than expected")
	}()

	// Create a fake plugin.
	version := semver.MustParse("1.0.0")
	spec := PluginDescriptor{
		Name:              "myplugin",
		Kind:              apitype.LanguagePlugin,
		Version:           &version,
		PluginDownloadURL: server.URL,
	}

	// numRetries is tracked separately from numRequests.
	// numRequests is the number of requests received by the server,
	// while numRetries is the number of times the retry function is called.
	// These should match--the function is called on all failures.
	var numRetries int
	currentTime := time.Now()
	_, err := (&pluginDownloader{
		OnRetry: func(err error, attempt, limit int, delay time.Duration) {
			assert.Equal(t, 5, limit, "unexpected retry limit")
			numRetries++
			assert.Equal(t, numRetries, attempt, "unexpected attempt number")
		},
		After: func(d time.Duration) <-chan time.Time {
			currentTime = currentTime.Add(d)
			ch := make(chan time.Time, 1)
			ch <- currentTime
			return ch
		},
	}).DownloadToFile(t.Context(), spec)
	assert.ErrorContains(t, err, "failed to download plugin: myplugin-1.0.0")
	assert.Equal(t, numRequests, numRetries)
}

func TestChecksumSource_finalReadWithEOF(t *testing.T) {
	t.Parallel()

	// Verifies that bytes returned together with io.EOF are covered by the checksum.
	// net/http returns the end of a body with a known Content-Length this way.

	archive := []byte("plugin archive")
	checksum := sha256.Sum256(archive)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, err := w.Write(archive)
		require.NoError(t, err)
	}))
	t.Cleanup(server.Close)

	version := semver.MustParse("1.0.0")
	spec := PluginDescriptor{
		Name:              "myplugin",
		Kind:              apitype.ResourcePlugin,
		Version:           &version,
		PluginDownloadURL: server.URL,
		Checksums:         map[string][]byte{"linux-amd64": checksum[:]},
	}
	source, err := spec.GetSource()
	require.NoError(t, err)

	t.Run("valid archive", func(t *testing.T) {
		t.Parallel()

		r, _, err := source.Download(t.Context(), version, "linux", "amd64", getHTTPResponse)
		require.NoError(t, err)
		defer r.Close()
		readBytes, err := io.ReadAll(r)
		require.NoError(t, err)
		assert.Equal(t, archive, readBytes)
	})

	t.Run("trailing data", func(t *testing.T) {
		t.Parallel()

		// The archive matches the checksum, but more bytes follow it in the final read.
		getHTTPResponse := func(*http.Request) (io.ReadCloser, int64, error) {
			body := io.MultiReader(
				bytes.NewReader(archive),
				stdiotest.DataErrReader(strings.NewReader("trailing data")))
			return io.NopCloser(body), -1, nil
		}
		r, _, err := source.Download(t.Context(), version, "linux", "amd64", getHTTPResponse)
		require.NoError(t, err)
		_, err = io.ReadAll(r)
		var checksumErr *checksumError
		require.ErrorAs(t, err, &checksumErr)
	})
}

func TestUnmarshalProjectWithProviderList(t *testing.T) {
	t.Parallel()
	tempdir := t.TempDir()
	pyaml := filepath.Join(tempdir, "Pulumi.yaml")

	// write to pyaml
	err := os.WriteFile(pyaml, []byte(`name: test-yaml
runtime: yaml
description: "Test Pulumi YAML"
plugins:
  providers:
  - name: aws
    version: 1.0.0
    path: ../bin/aws`), 0o600)
	require.NoError(t, err)

	proj, err := LoadProject(pyaml)
	require.NoError(t, err)
	require.NotNil(t, proj.Plugins)
	require.Len(t, proj.Plugins.Providers, 1)
	assert.Equal(t, "aws", proj.Plugins.Providers[0].Name)
	assert.Equal(t, "1.0.0", proj.Plugins.Providers[0].Version)
	assert.Equal(t, "../bin/aws", proj.Plugins.Providers[0].Path)
}

//nolint:paralleltest // mutates pluginDownloadURLOverridesParsed
func TestPluginSpec_GetSource(t *testing.T) {
	tests := []struct {
		name               string
		spec               PluginDescriptor
		overrides          pluginDownloadOverrideArray
		expectedSourceType string
		expectedURL        string
		expectedErrMsg     string
	}{
		{
			name: "Use PluginDownloadURL (HTTP)",
			spec: PluginDescriptor{
				Name:              "test-plugin",
				Kind:              apitype.PluginKind("resource"),
				PluginDownloadURL: "https://example.com/test-plugin",
			},
			expectedSourceType: "*workspace.httpSource",
			expectedURL:        "https://example.com/test-plugin",
		},
		{
			name: "Use PluginDownloadURL (GitHub)",
			spec: PluginDescriptor{
				Name:              "test-plugin",
				Kind:              apitype.PluginKind("resource"),
				PluginDownloadURL: "github://api.github.com/owner/repo",
			},
			expectedSourceType: "*workspace.githubSource",
			expectedURL:        "github://api.github.com/owner/repo",
		},
		{
			name: "Use PluginDownloadURL (GitLab)",
			spec: PluginDescriptor{
				Name:              "test-plugin",
				Kind:              apitype.PluginKind("resource"),
				PluginDownloadURL: "gitlab://mygitlab.example.com/proj1",
			},
			expectedSourceType: "*workspace.gitlabSource",
			expectedURL:        "gitlab://mygitlab.example.com/proj1",
		},
		{
			name: "Use PluginDownloadURL (Git)",
			spec: PluginDescriptor{
				Name:              "test-plugin",
				Kind:              apitype.PluginKind("resource"),
				PluginDownloadURL: "git://github.com/test/test",
			},
			expectedSourceType: "*workspace.gitSource",
			expectedURL:        "https://github.com/test/test.git",
		},
		{
			name: "Use fallback source",
			spec: PluginDescriptor{
				Name: "test-plugin",
				Kind: apitype.PluginKind("resource"),
			},
			expectedSourceType: "*workspace.fallbackSource",
			expectedURL:        "github://api.github.com/pulumi/pulumi-test-plugin",
		},
		{
			name: "Apply override (HTTP)",
			spec: PluginDescriptor{
				Name: "test-plugin",
				Kind: apitype.PluginKind("resource"),
			},
			overrides: pluginDownloadOverrideArray{
				{reg: regexp.MustCompile(`test-plugin`), url: "https://example.com/test-plugin"},
			},
			expectedSourceType: "*workspace.httpSource",
			expectedURL:        "https://example.com/test-plugin",
		},
		{
			name: "Apply override (GitHub)",
			spec: PluginDescriptor{
				Name: "test-plugin",
				Kind: apitype.PluginKind("resource"),
			},
			overrides: pluginDownloadOverrideArray{
				{reg: regexp.MustCompile(`test-plugin`), url: "github://api.github.com/test-org/test-plugin"},
			},
			expectedSourceType: "*workspace.githubSource",
			expectedURL:        "github://api.github.com/test-org/test-plugin",
		},
		{
			name: "Apply checksums",
			spec: PluginDescriptor{
				Name:      "test-plugin",
				Kind:      apitype.PluginKind("resource"),
				Checksums: map[string][]byte{"checksum1": []byte("checksum2")},
			},
			expectedSourceType: "*workspace.checksumSource",
			expectedURL:        "github://api.github.com/pulumi/pulumi-test-plugin",
		},
		{
			name: "Invalid URL",
			spec: PluginDescriptor{
				Name:              "test-plugin",
				Kind:              apitype.PluginKind("resource"),
				PluginDownloadURL: "://invalid-url",
			},
			expectedErrMsg: "parse \"://invalid-url\": missing protocol scheme",
		},
		{
			name: "Unknown scheme",
			spec: PluginDescriptor{
				Name:              "test-plugin",
				Kind:              apitype.PluginKind("resource"),
				PluginDownloadURL: "unknown://example.com/plugin",
			},
			expectedErrMsg: `unknown plugin source scheme: "unknown"`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pluginDownloadURLOverridesParsed = tt.overrides

			source, err := tt.spec.GetSource()
			assert.Equal(t, tt.expectedErrMsg != "", err != nil)
			if err != nil {
				assert.Equal(t, tt.expectedErrMsg, err.Error())
				return
			}
			actualSourceType := reflect.TypeOf(source).String()
			assert.Equal(t, tt.expectedSourceType, actualSourceType)
			assert.Equal(t, tt.expectedURL, source.URL())
		})
	}
}

//nolint:paralleltest // mutates pluginDownloadURLOverridesParsed
func TestFallbackSource_URLOverride(t *testing.T) {
	var requestReceived bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestReceived = true
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(server.Close)

	pluginDownloadURLOverridesParsed = pluginDownloadOverrideArray{
		{
			reg: regexp.MustCompile(`^https://get\.pulumi\.com/releases/plugins$`),
			url: server.URL,
		},
	}
	t.Cleanup(func() {
		pluginDownloadURLOverridesParsed = nil
	})

	source := newFallbackSource("test-plugin", apitype.ResourcePlugin)
	version := semver.MustParse("1.0.0")
	_, _, err := source.Download(
		t.Context(), version, "linux", "amd64",
		func(req *http.Request) (io.ReadCloser, int64, error) {
			if strings.Contains(req.URL.String(), "api.github.com/pulumi") {
				return nil, -1, errors.New("GitHub API: 404 not found")
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				return nil, -1, err
			}
			if resp.StatusCode < 200 || resp.StatusCode > 299 {
				resp.Body.Close()
				return nil, -1, fmt.Errorf("HTTP %d: %s", resp.StatusCode, resp.Status)
			}
			return resp.Body, resp.ContentLength, nil
		})
	assert.ErrorContains(t, err, "404")
	assert.True(t, requestReceived, "expected override URL to be used")
}

func TestMissingErrorText(t *testing.T) {
	t.Parallel()

	v1 := semver.MustParse("0.1.0")
	tests := []struct {
		Name              string
		Plugin            PluginInfo
		IncludeAmbient    bool
		PluginDownloadURL string
		ExpectedError     string
	}{
		{
			Name: "ResourceWithVersion",
			Plugin: PluginInfo{
				Name:    "myplugin",
				Kind:    apitype.ResourcePlugin,
				Version: &v1,
			},
			IncludeAmbient: true,
			ExpectedError: "no resource plugin 'pulumi-resource-myplugin' found in the workspace at version v0.1.0 " +
				"or on your $PATH",
		},
		{
			Name: "ResourceWithVersion_ExcludeAmbient",
			Plugin: PluginInfo{
				Name:    "myplugin",
				Kind:    apitype.ResourcePlugin,
				Version: &v1,
			},
			IncludeAmbient: false,
			ExpectedError:  "no resource plugin 'pulumi-resource-myplugin' found in the workspace at version v0.1.0",
		},
		{
			Name: "ResourceWithoutVersion",
			Plugin: PluginInfo{
				Name:    "myplugin",
				Kind:    apitype.ResourcePlugin,
				Version: nil,
			},
			IncludeAmbient: true,
			ExpectedError:  "no resource plugin 'pulumi-resource-myplugin' found in the workspace or on your $PATH",
		},
		{
			Name: "ResourceWithoutVersion_ExcludeAmbient",
			Plugin: PluginInfo{
				Name:    "myplugin",
				Kind:    apitype.ResourcePlugin,
				Version: nil,
			},
			IncludeAmbient: false,
			ExpectedError:  "no resource plugin 'pulumi-resource-myplugin' found in the workspace",
		},
		{
			Name: "LanguageWithoutVersion",
			Plugin: PluginInfo{
				Name:    "dotnet",
				Kind:    apitype.LanguagePlugin,
				Version: nil,
			},
			IncludeAmbient: true,
			ExpectedError:  "no language plugin 'pulumi-language-dotnet' found in the workspace or on your $PATH",
		},
		{
			Name: "ResourceWithVersionAndDownloadURL",
			Plugin: PluginInfo{
				Name:    "myplugin",
				Kind:    apitype.ResourcePlugin,
				Version: &v1,
			},
			PluginDownloadURL: "https://example.com/myplugin",
			IncludeAmbient:    true,
			ExpectedError: "no resource plugin 'pulumi-resource-myplugin' found in the workspace at version v0.1.0 " +
				"or on your $PATH from https://example.com/myplugin",
		},
	}

	for _, tt := range tests {
		t.Run(tt.Name, func(t *testing.T) {
			t.Parallel()
			err := NewMissingError(
				PluginDescriptor{
					Kind:              tt.Plugin.Kind,
					Name:              tt.Plugin.Name,
					Version:           tt.Plugin.Version,
					PluginDownloadURL: tt.PluginDownloadURL,
				},
				tt.IncludeAmbient)
			assert.EqualError(t, err, tt.ExpectedError)
		})
	}
}

// exeName returns the file name that plugin lookup expects for the executable name on this platform.
func exeName(name string) string {
	return name + getCandidateExtensions()[0]
}

func TestBundledPluginSearch(t *testing.T) {
	// Get the path of this executable
	exe, err := os.Executable()
	require.NoError(t, err)
	ctx := t.Context()

	// Create a fake side-by-side plugin next to this executable, it must match one of our bundled names
	bundledPath := filepath.Join(filepath.Dir(exe), exeName("pulumi-language-nodejs"))
	err = os.WriteFile(bundledPath, []byte{}, 0o700) //nolint: gosec // we intended to write an executable file here
	require.NoError(t, err)
	bundledPath, _ = filepath.EvalSymlinks(bundledPath)
	t.Cleanup(func() {
		err := os.Remove(bundledPath)
		require.NoError(t, err)
	})

	// Create another copy of the fake plugin in $PATH
	pathDir := t.TempDir()
	t.Setenv("PATH", pathDir)
	ambientPath := filepath.Join(pathDir, exeName("pulumi-language-nodejs"))
	err = os.WriteFile(ambientPath, []byte{}, 0o700) //nolint: gosec
	require.NoError(t, err)

	d := diagtest.LogSink(t)

	// Lookup the plugin with ambient search turned on
	t.Setenv("PULUMI_IGNORE_AMBIENT_PLUGINS", "false")
	path, err := GetPluginPath(ctx, d, PluginDescriptor{Name: "nodejs", Kind: apitype.LanguagePlugin}, nil)
	require.NoError(t, err)
	assert.Equal(t, ambientPath, path)

	// Lookup the plugin with ambient search turned off
	t.Setenv("PULUMI_IGNORE_AMBIENT_PLUGINS", "true")
	path, err = GetPluginPath(ctx, d, PluginDescriptor{Name: "nodejs", Kind: apitype.LanguagePlugin}, nil)
	require.NoError(t, err)
	assert.Equal(t, bundledPath, path)
}

func TestAmbientPluginsWarn(t *testing.T) {
	ctx := t.Context()
	// Create a fake plugin in the path
	pathDir := t.TempDir()
	t.Setenv("PATH", pathDir)
	ambientPath := filepath.Join(pathDir, exeName("pulumi-resource-mock"))
	err := os.WriteFile(ambientPath, []byte{}, 0o700) //nolint: gosec
	require.NoError(t, err)

	var stderr bytes.Buffer
	d := diag.DefaultSink(
		iotest.LogWriter(t), // stdout
		&stderr,
		diag.FormatOptions{Color: "never"},
	)

	// Lookup the plugin with ambient search turned on
	t.Setenv("PULUMI_IGNORE_AMBIENT_PLUGINS", "false")
	path, err := GetPluginPath(ctx, d, PluginDescriptor{Name: "mock", Kind: apitype.ResourcePlugin}, nil)
	require.NoError(t, err)
	assert.Equal(t, ambientPath, path)

	// Check we get a warning about loading this plugin
	expectedMessage := fmt.Sprintf("warning: using pulumi-resource-mock from $PATH at %s\n", ambientPath)
	assert.Equal(t, expectedMessage, stderr.String())
}

func TestAmbientBundledPluginsWarn(t *testing.T) {
	if runtime.GOOS == "darwin" {
		// TODO[pulumi/pulumi#19675]: Fix this test on MacOS
		t.Skip("Skipping tests on MacOS")
	}
	// Get the path of this executable
	exe, err := os.Executable()
	require.NoError(t, err)
	ctx := t.Context()

	// Create a fake side-by-side plugin next to this executable, it must match one of our bundled names
	bundledPath := filepath.Join(filepath.Dir(exe), exeName("pulumi-language-nodejs"))
	err = os.WriteFile(bundledPath, []byte{}, 0o700) //nolint: gosec // we intended to write an executable file here
	require.NoError(t, err)
	t.Cleanup(func() {
		err := os.Remove(bundledPath)
		require.NoError(t, err)
	})

	// Create a copy of the fake plugin in the path
	pathDir := t.TempDir()
	t.Setenv("PATH", pathDir)
	ambientPath := filepath.Join(pathDir, exeName("pulumi-language-nodejs"))
	err = os.WriteFile(ambientPath, []byte{}, 0o700) //nolint: gosec
	require.NoError(t, err)

	var stderr bytes.Buffer
	d := diag.DefaultSink(
		iotest.LogWriter(t), // stdout
		&stderr,
		diag.FormatOptions{Color: "never"},
	)

	// Lookup the plugin with ambient search turned on
	t.Setenv("PULUMI_IGNORE_AMBIENT_PLUGINS", "false")
	path, err := GetPluginPath(ctx, d, PluginDescriptor{Name: "nodejs", Kind: apitype.LanguagePlugin}, nil)
	require.NoError(t, err)
	assert.Equal(t, ambientPath, path)

	// Check we get a warning about loading this plugin
	expectedMessage := fmt.Sprintf("warning: using pulumi-language-nodejs from $PATH at %s expected %s\n",
		ambientPath, filepath.Join(filepath.Dir(exe), exeName("pulumi-language-nodejs")))
	assert.Equal(t, expectedMessage, stderr.String())
}

func TestBundledPluginsDoNotWarn(t *testing.T) {
	ctx := t.Context()
	// Get the path of this executable
	exe, err := os.Executable()
	require.NoError(t, err)

	// Create a fake side-by-side plugin next to this executable, it must match one of our bundled names
	bundledPath := filepath.Join(filepath.Dir(exe), exeName("pulumi-language-nodejs"))
	err = os.WriteFile(bundledPath, []byte{}, 0o700) //nolint: gosec // we intended to write an executable file here
	require.NoError(t, err)
	t.Cleanup(func() {
		err := os.Remove(bundledPath)
		require.NoError(t, err)
	})

	// Add the executable directory to PATH
	t.Setenv("PATH", filepath.Dir(exe))

	var stderr bytes.Buffer
	d := diag.DefaultSink(
		iotest.LogWriter(t), // stdout
		&stderr,
		diag.FormatOptions{Color: "never"},
	)

	// Lookup the plugin with ambient search turned on
	t.Setenv("PULUMI_IGNORE_AMBIENT_PLUGINS", "false")
	path, err := GetPluginPath(ctx, d, PluginDescriptor{Name: "nodejs", Kind: apitype.LanguagePlugin}, nil)
	require.NoError(t, err)
	assert.Equal(t, bundledPath, path)

	// Check we don't get a warning about loading this plugin, because it's the bundled one _even_ though it's also on PATH
	assert.Empty(t, stderr.String())
}

// Regression test for https://github.com/pulumi/pulumi/issues/13656
func TestSymlinkPathPluginsDoNotWarn(t *testing.T) {
	ctx := t.Context()
	// Get the path of this executable
	exe, err := os.Executable()
	require.NoError(t, err)

	// Create a fake side-by-side plugin next to this executable, it must match one of our bundled names
	bundledPath := filepath.Join(filepath.Dir(exe), exeName("pulumi-language-nodejs"))
	err = os.WriteFile(bundledPath, []byte{}, 0o700) //nolint: gosec
	require.NoError(t, err)
	t.Cleanup(func() {
		err := os.Remove(bundledPath)
		require.NoError(t, err)
	})

	// Create a fake plugin in the path that is a symlink to the bundled plugin
	pathDir := t.TempDir()
	t.Setenv("PATH", pathDir)
	ambientPath := filepath.Join(pathDir, exeName("pulumi-language-nodejs"))
	err = os.Symlink(bundledPath, ambientPath)
	require.NoError(t, err)

	var stderr bytes.Buffer
	d := diag.DefaultSink(
		iotest.LogWriter(t), // stdout
		&stderr,
		diag.FormatOptions{Color: "never"},
	)

	// Lookup the plugin with ambient search turned on
	t.Setenv("PULUMI_IGNORE_AMBIENT_PLUGINS", "false")
	path, err := GetPluginPath(ctx, d, PluginDescriptor{Name: "nodejs", Kind: apitype.LanguagePlugin}, nil)
	require.NoError(t, err)
	// We expect the ambient path to be returned, but not to warn because it resolves to the same file as the
	// bundled path.
	assert.Equal(t, ambientPath, path)
	assert.Empty(t, stderr.String())
}

// Test that GetPluginInfo works against shimless plugins (i.e. those without a direct executable file).
//
//nolint:paralleltest // modifies environment variables
func TestPluginInfoShimless(t *testing.T) {
	ctx := t.Context()
	// Create a fake plugin in temp
	pathDir := t.TempDir()

	pluginPath := filepath.Join(pathDir, "pulumi-resource-mock")
	err := os.MkdirAll(pluginPath, 0o700)
	require.NoError(t, err)
	err = os.WriteFile(filepath.Join(pluginPath, "PulumiPlugin.yaml"), []byte(`runtime: nodejs`), 0o600)
	require.NoError(t, err)
	err = os.WriteFile(filepath.Join(pluginPath, "test.ts"), []byte(`testcode`), 0o600)
	require.NoError(t, err)

	stat, err := os.Stat(pluginPath)
	require.NoError(t, err)

	var stderr bytes.Buffer
	d := diag.DefaultSink(
		iotest.LogWriter(t), // stdout
		&stderr,
		diag.FormatOptions{Color: "never"},
	)

	info, err := GetPluginInfo(ctx, d, PluginDescriptor{Kind: apitype.ResourcePlugin, Name: "mock"}, []ProjectPlugin{
		{
			Name: "mock",
			Kind: apitype.ResourcePlugin,
			Path: pluginPath,
		},
	})
	require.NoError(t, err)
	assert.Equal(t, pluginPath, info.Path)
	assert.Equal(t, uint64(23), info.Size())
	assert.Equal(t, stat.ModTime(), info.InstallTime())
}

func TestProjectPluginsWithUncleanPath(t *testing.T) {
	ctx := t.Context()
	tempdir := t.TempDir()

	err := os.WriteFile(filepath.Join(tempdir, exeName("pulumi-resource-aws")), []byte{}, 0o600)
	require.NoError(t, err)

	t.Setenv("PULUMI_IGNORE_AMBIENT_PLUGINS", "false")
	path, err := GetPluginPath(ctx, diagtest.LogSink(t), PluginDescriptor{Kind: apitype.ResourcePlugin, Name: "aws"},
		[]ProjectPlugin{
			{
				Name: "aws",
				Kind: apitype.ResourcePlugin,
				Path: tempdir + "/", // path with a trailing slash
			},
		})
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(tempdir, exeName("pulumi-resource-aws")), path)
}

func TestProjectPluginsWithSymlink(t *testing.T) {
	ctx := t.Context()
	tempdir := t.TempDir()

	err := os.Mkdir(filepath.Join(tempdir, "subdir"), 0o700)
	require.NoError(t, err)
	err = os.Symlink(filepath.Join(tempdir, "subdir"), filepath.Join(tempdir, "symlink"))
	require.NoError(t, err)
	err = os.WriteFile(filepath.Join(tempdir, "subdir", exeName("pulumi-resource-aws")), []byte{}, 0o600)
	require.NoError(t, err)

	t.Setenv("PULUMI_IGNORE_AMBIENT_PLUGINS", "false")
	path, err := GetPluginPath(ctx, diagtest.LogSink(t), PluginDescriptor{Kind: apitype.ResourcePlugin, Name: "aws"},
		[]ProjectPlugin{
			{
				Name: "aws",
				Kind: apitype.ResourcePlugin,
				Path: filepath.Join(tempdir, "symlink"),
			},
		})
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(tempdir, "symlink", exeName("pulumi-resource-aws")), path)
}

func TestLastUsedTimeFromMarker(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	pluginDir := filepath.Join(dir, "resource-mock-v1.0.0")
	require.NoError(t, os.Mkdir(pluginDir, 0o700))

	markPluginUsed(pluginDir)

	stat, err := os.Stat(pluginDir + pluginLastUsedSuffix)
	require.NoError(t, err)

	version := semver.MustParse("1.0.0")
	info := PluginInfo{
		Name:    "mock",
		Kind:    apitype.ResourcePlugin,
		Version: &version,
		Path:    pluginDir,
	}
	assert.Equal(t, stat.ModTime(), info.LastUsedTime())

	require.NoError(t, info.Delete())
	_, err = os.Stat(pluginDir + pluginLastUsedSuffix)
	assert.True(t, os.IsNotExist(err))
}

func TestGetPluginPathMarksLastUsed(t *testing.T) {
	ctx := t.Context()
	home := t.TempDir()
	t.Setenv("PULUMI_HOME", home)
	t.Setenv("PULUMI_IGNORE_AMBIENT_PLUGINS", "true")

	pluginDir := filepath.Join(home, "plugins", "resource-mock-v1.0.0")
	require.NoError(t, os.MkdirAll(pluginDir, 0o700))
	err := os.WriteFile(filepath.Join(pluginDir, exeName("pulumi-resource-mock")), []byte{}, 0o700) //nolint:gosec
	require.NoError(t, err)

	version := semver.MustParse("1.0.0")
	spec := PluginDescriptor{Name: "mock", Kind: apitype.ResourcePlugin, Version: &version}

	// Querying plugin info is not a use.
	_, err = GetPluginInfo(ctx, diagtest.LogSink(t), spec, nil)
	require.NoError(t, err)
	_, err = os.Stat(pluginDir + pluginLastUsedSuffix)
	assert.True(t, os.IsNotExist(err))

	// Resolving the plugin's path for execution is.
	path, err := GetPluginPath(ctx, diagtest.LogSink(t), spec, nil)
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(pluginDir, exeName("pulumi-resource-mock")), path)
	_, err = os.Stat(pluginDir + pluginLastUsedSuffix)
	require.NoError(t, err)
}

func TestMarkPluginUsed(t *testing.T) {
	ctx := t.Context()
	t.Setenv("PULUMI_HOME", t.TempDir())
	t.Setenv("PULUMI_IGNORE_AMBIENT_PLUGINS", "true")

	version := semver.MustParse("1.0.0")
	spec := PluginDescriptor{Name: "mock", Kind: apitype.ResourcePlugin, Version: &version}
	pluginDir, err := spec.DirPath()
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(pluginDir, 0o700))
	err = os.WriteFile(filepath.Join(pluginDir, exeName("pulumi-resource-mock")), []byte{}, 0o700) //nolint:gosec
	require.NoError(t, err)

	MarkPluginUsed(spec)

	info, err := GetPluginInfo(ctx, diagtest.LogSink(t), spec, nil)
	require.NoError(t, err)
	stat, err := os.Stat(pluginDir + pluginLastUsedSuffix)
	require.NoError(t, err)
	assert.Equal(t, stat.ModTime(), info.LastUsedTime())
}

// Each run of a cached plugin must move its last-use time forward, not only the first run.
func TestGetPluginPathUpdatesLastUsed(t *testing.T) {
	ctx := t.Context()
	home := t.TempDir()
	t.Setenv("PULUMI_HOME", home)
	t.Setenv("PULUMI_IGNORE_AMBIENT_PLUGINS", "true")

	pluginDir := filepath.Join(home, "plugins", "resource-mock-v1.0.0")
	require.NoError(t, os.MkdirAll(pluginDir, 0o700))
	err := os.WriteFile(filepath.Join(pluginDir, exeName("pulumi-resource-mock")), []byte{}, 0o700) //nolint:gosec
	require.NoError(t, err)

	version := semver.MustParse("1.0.0")
	spec := PluginDescriptor{Name: "mock", Kind: apitype.ResourcePlugin, Version: &version}

	_, err = GetPluginPath(ctx, diagtest.LogSink(t), spec, nil)
	require.NoError(t, err)
	old := time.Now().Add(-48 * time.Hour)
	require.NoError(t, os.Chtimes(pluginDir+pluginLastUsedSuffix, old, old))

	_, err = GetPluginPath(ctx, diagtest.LogSink(t), spec, nil)
	require.NoError(t, err)

	info, err := GetPluginInfo(ctx, diagtest.LogSink(t), spec, nil)
	require.NoError(t, err)
	assert.WithinDuration(t, time.Now(), info.LastUsedTime(), time.Minute)
}

func TestGetPluginPathRequiresExactCachedVersion(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PULUMI_HOME", home)
	t.Setenv("PULUMI_IGNORE_AMBIENT_PLUGINS", "")
	ambient := t.TempDir()
	t.Setenv("PATH", ambient+string(os.PathListSeparator)+os.Getenv("PATH"))

	version := semver.MustParse("1.0.0")
	spec := PluginDescriptor{
		Name: "mock", Kind: apitype.ResourcePlugin, Version: &version, RequireExactCacheMatch: true,
	}
	executable := spec.File() + getCandidateExtensions()[0]
	require.NoError(t, os.WriteFile(filepath.Join(ambient, executable), nil, 0o700)) //nolint:gosec
	other := filepath.Join(home, "plugins", "resource-mock-v2.0.0")
	require.NoError(t, os.MkdirAll(other, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(other, executable), nil, 0o700)) //nolint:gosec

	_, err := GetPluginPath(t.Context(), diagtest.LogSink(t), spec, nil)
	require.ErrorAs(t, err, new(*MissingError))

	exact := filepath.Join(home, "plugins", "resource-mock-v1.0.0")
	require.NoError(t, os.MkdirAll(exact, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(exact, executable), nil, 0o700)) //nolint:gosec
	path, err := GetPluginPath(t.Context(), diagtest.LogSink(t), spec, nil)
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(exact, executable), path)
}

func TestNewPluginSpec(t *testing.T) {
	t.Parallel()

	v1 := semver.MustParse("1.0.0")
	v0deadbeef := semver.MustParse("0.0.0-xdeadbeefdeadbeefdeadbeefdeadbeefdeadbeef")
	cases := []struct {
		name               string
		source             string
		version            *semver.Version
		kind               apitype.PluginKind
		pluginDownloadURL  string
		ExpectedPluginSpec PluginDescriptor
		Error              error
	}{
		{
			name:   "regular plugin",
			source: "pulumi-example",
			kind:   apitype.ResourcePlugin,
			ExpectedPluginSpec: PluginDescriptor{
				Name:              "pulumi-example",
				Kind:              apitype.ResourcePlugin,
				Version:           nil,
				PluginDownloadURL: "",
				Checksums:         nil,
			},
		},
		{
			name:   "plugin with version",
			source: "pulumi-example@v1.0.0",
			kind:   apitype.ResourcePlugin,
			ExpectedPluginSpec: PluginDescriptor{
				Name:              "pulumi-example",
				Kind:              apitype.ResourcePlugin,
				Version:           &v1,
				PluginDownloadURL: "",
				Checksums:         nil,
			},
		},
		{
			name:   "plugin with invalid semver",
			source: "pulumi-example@v1.0.0.0",
			kind:   apitype.ResourcePlugin,
			Error:  errors.New("VERSION must be valid semver: v1.0.0.0"),
		},
		{
			name:   "git plugin with version",
			source: "github.com/pulumi/pulumi-example@v1.0.0",
			kind:   apitype.ResourcePlugin,
			ExpectedPluginSpec: PluginDescriptor{
				Name:              "github.com_pulumi_pulumi-example.git",
				Kind:              apitype.ResourcePlugin,
				Version:           &v1,
				PluginDownloadURL: "git://github.com/pulumi/pulumi-example",
				Checksums:         nil,
			},
		},
		{
			name:   "git plugin with commit hash version",
			source: "github.com/pulumi/pulumi-example@deadbeefdeadbeefdeadbeefdeadbeefdeadbeef",
			kind:   apitype.ResourcePlugin,
			ExpectedPluginSpec: PluginDescriptor{
				Name:              "github.com_pulumi_pulumi-example.git",
				Kind:              apitype.ResourcePlugin,
				Version:           &v0deadbeef,
				PluginDownloadURL: "git://github.com/pulumi/pulumi-example",
				Checksums:         nil,
			},
		},
		{
			name:   "git plugin with invalid version hash",
			source: "github.com/pulumi/pulumi-example@abcdxyz",
			kind:   apitype.ResourcePlugin,
			Error:  errors.New("VERSION must be valid semver or git commit hash: abcdxyz"),
		},
		{
			name:   "https prefixed git plugin with version",
			source: "https://github.com/pulumi/pulumi-example@v1.0.0",
			kind:   apitype.ResourcePlugin,
			ExpectedPluginSpec: PluginDescriptor{
				Name:              "github.com_pulumi_pulumi-example.git",
				Kind:              apitype.ResourcePlugin,
				Version:           &v1,
				PluginDownloadURL: "git://github.com/pulumi/pulumi-example",
				Checksums:         nil,
			},
		},
		{
			name:   "https prefixed git plugin with commit hash version",
			source: "https://github.com/pulumi/pulumi-example@deadbeefdeadbeefdeadbeefdeadbeefdeadbeef",
			kind:   apitype.ResourcePlugin,
			ExpectedPluginSpec: PluginDescriptor{
				Name:              "github.com_pulumi_pulumi-example.git",
				Kind:              apitype.ResourcePlugin,
				Version:           &v0deadbeef,
				PluginDownloadURL: "git://github.com/pulumi/pulumi-example",
				Checksums:         nil,
			},
		},
		{
			name:   "https prefixed git plugin with invalid version hash",
			source: "https://github.com/pulumi/pulumi-example@abcdxyz",
			kind:   apitype.ResourcePlugin,
			Error:  errors.New("VERSION must be valid semver or git commit hash: abcdxyz"),
		},
		{
			name:   "https:// prefixed with no . in URL",
			source: "https://localhost/test/repo@v1.0.0",
			kind:   apitype.ResourcePlugin,
			ExpectedPluginSpec: PluginDescriptor{
				Name:              "localhost_test_repo.git",
				Kind:              apitype.ResourcePlugin,
				PluginDownloadURL: "git://localhost/test/repo",
				Version:           &v1,
			},
		},
		{
			name:   "no . in URL gets treated as local path",
			source: "localhost/test/repo",
			kind:   apitype.ResourcePlugin,
			ExpectedPluginSpec: PluginDescriptor{
				Name: "localhost/test/repo",
				Kind: apitype.ResourcePlugin,
			},
		},
		{
			name:   "local plugin",
			source: "./test/plugin",
			kind:   apitype.ResourcePlugin,
			ExpectedPluginSpec: PluginDescriptor{
				Name:              "./test/plugin",
				Kind:              apitype.ResourcePlugin,
				Version:           nil,
				PluginDownloadURL: "",
				Checksums:         nil,
			},
		},
		{
			name:   "local plugin absolute path",
			source: "/test/plugin",
			kind:   apitype.ResourcePlugin,
			ExpectedPluginSpec: PluginDescriptor{
				Name:              "/test/plugin",
				Kind:              apitype.ResourcePlugin,
				Version:           nil,
				PluginDownloadURL: "",
				Checksums:         nil,
			},
		},
		{
			name:    "conflicting versions error",
			source:  "plugin@v1.0.0",
			version: &v1,
			kind:    apitype.ResourcePlugin,
			Error:   errors.New("cannot specify a version when the version is part of the name"),
		},
		{
			name:    "passed in version is used",
			source:  "plugin",
			kind:    apitype.ResourcePlugin,
			version: &v1,
			ExpectedPluginSpec: PluginDescriptor{
				Name:              "plugin",
				Kind:              apitype.ResourcePlugin,
				Version:           &v1,
				PluginDownloadURL: "",
				Checksums:         nil,
			},
		},
		{
			name:              "plugin download url and git url",
			source:            "github.com/pulumi/pulumi-example@v1.0.0",
			kind:              apitype.ResourcePlugin,
			pluginDownloadURL: "https://example.com/pulumi-example",
			Error:             errors.New("cannot specify a plugin download URL when the plugin name is a URL"),
		},
		{
			name:   "invalid version with git plugin",
			source: "github.com/pulumi/pulumi-example@v1.0.0.0",
			kind:   apitype.ResourcePlugin,
			Error:  errors.New("VERSION must be valid semver or git commit hash: v1.0.0.0"),
		},
		{
			name:   "url with auth info",
			source: "https://abc:token@github.com/pulumi/pulumi-example@v1.0.0",
			kind:   apitype.ResourcePlugin,
			ExpectedPluginSpec: PluginDescriptor{
				Name:              "github.com_pulumi_pulumi-example.git",
				Kind:              apitype.ResourcePlugin,
				Version:           &v1,
				PluginDownloadURL: "git://abc:token@github.com/pulumi/pulumi-example",
			},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			spec, err := NewPluginDescriptor(t.Context(), c.source, c.kind, c.version, c.pluginDownloadURL, nil)
			if c.Error != nil {
				require.EqualError(t, err, c.Error.Error())
				return
			}
			require.NoError(t, err)
			require.Equal(t, c.ExpectedPluginSpec, spec)
		})
	}
}

func TestGitSourceDownloadSemver(t *testing.T) {
	t.Parallel()

	// Create a fake plugin.
	version := semver.MustParse("1.0.0")

	gitSource := &gitSource{
		url:  "https://example.com/repo/test",
		path: "path",
		cloneOrPull: func(ctx context.Context, url string, ref plumbing.ReferenceName, tmpdir string, shallow bool) error {
			require.Equal(t, "https://example.com/repo/test", url)
			require.Equal(t, plumbing.ReferenceName("refs/tags/v1.0.0"), ref)
			err := os.MkdirAll(filepath.Join(tmpdir, "path"), 0o700)
			require.NoError(t, err)
			err = os.WriteFile(filepath.Join(tmpdir, filepath.Join("path", "test")), []byte("a string"), 0o600)
			require.NoError(t, err)

			return nil
		},
	}
	readCloser, l, err := gitSource.Download(t.Context(), version, "unused", "unused",
		func(*http.Request) (io.ReadCloser, int64, error) { panic("unused") })
	require.NoError(t, err)
	require.NotNil(t, readCloser)
	require.Greater(t, l, int64(0))

	zip, err := gzip.NewReader(readCloser)
	require.NoError(t, err)

	tarReader := tar.NewReader(zip)
	for {
		header, err := tarReader.Next()
		require.NoError(t, err)
		if header.Name == "path/" {
			// Some of the implementations of tar in Go (in particular Go 1.23 and earlier) don't
			// include the directory entry in the tar stream.  So we can skip over that here, and
			// make sure we find the file entry we really care about.
			continue
		}
		require.Equal(t, "path/test", header.Name)
		break
	}

	buf, err := io.ReadAll(tarReader)
	require.NoError(t, err)
	require.Equal(t, "a string", string(buf))
}

func TestGitSourceDownloadUnprefixedTag(t *testing.T) {
	t.Parallel()

	prefixed := plumbing.ReferenceName("refs/tags/v1.0.0")
	unprefixed := plumbing.ReferenceName("refs/tags/1.0.0")
	prefixedNotFound := fmt.Errorf("%w: %s", git.ErrRemoteRefNotFound, prefixed)
	unprefixedNotFound := fmt.Errorf("%w: %s", git.ErrRemoteRefNotFound, unprefixed)
	errAuth := errors.New("authentication required")

	cases := []struct {
		name         string
		cloneErrs    map[plumbing.ReferenceName]error
		expectedRefs []plumbing.ReferenceName
		expectedErrs []error
	}{
		{
			name:         "only unprefixed tag exists",
			cloneErrs:    map[plumbing.ReferenceName]error{prefixed: prefixedNotFound},
			expectedRefs: []plumbing.ReferenceName{prefixed, unprefixed},
		},
		{
			name: "no tag exists",
			cloneErrs: map[plumbing.ReferenceName]error{
				prefixed:   prefixedNotFound,
				unprefixed: unprefixedNotFound,
			},
			expectedRefs: []plumbing.ReferenceName{prefixed, unprefixed},
			expectedErrs: []error{prefixedNotFound, unprefixedNotFound},
		},
		{
			name:         "other clone error",
			cloneErrs:    map[plumbing.ReferenceName]error{prefixed: errAuth},
			expectedRefs: []plumbing.ReferenceName{prefixed},
			expectedErrs: []error{errAuth},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			var refs []plumbing.ReferenceName
			gitSource := &gitSource{
				url: "https://example.com/repo/test",
				cloneOrPull: func(_ context.Context, _ string, ref plumbing.ReferenceName, tmpdir string, _ bool) error {
					refs = append(refs, ref)
					if err := c.cloneErrs[ref]; err != nil {
						return err
					}
					return os.WriteFile(filepath.Join(tmpdir, "test"), []byte("a string"), 0o600)
				},
			}
			readCloser, _, err := gitSource.Download(t.Context(), semver.MustParse("1.0.0"), "unused", "unused",
				func(*http.Request) (io.ReadCloser, int64, error) { panic("unused") })
			require.Equal(t, c.expectedRefs, refs)
			if len(c.expectedErrs) > 0 {
				for _, expected := range c.expectedErrs {
					require.ErrorIs(t, err, expected)
				}
				return
			}
			require.NoError(t, err)
			require.NotNil(t, readCloser)
		})
	}
}

func TestGitSourceDownloadHEAD(t *testing.T) {
	t.Parallel()

	// Create a fake plugin.
	version := semver.Version{}

	gitSource := &gitSource{
		url:  "https://example.com/repo/test",
		path: "path",
		cloneOrPull: func(ctx context.Context, url string, ref plumbing.ReferenceName, tmpdir string, shallow bool) error {
			require.Equal(t, "https://example.com/repo/test", url)
			require.Equal(t, plumbing.HEAD, ref)
			err := os.MkdirAll(filepath.Join(tmpdir, "path"), 0o700)
			require.NoError(t, err)
			err = os.WriteFile(filepath.Join(tmpdir, filepath.Join("path", "test")), []byte("a string"), 0o600)
			require.NoError(t, err)

			return nil
		},
	}
	readCloser, l, err := gitSource.Download(t.Context(), version, "unused", "unused",
		func(*http.Request) (io.ReadCloser, int64, error) { panic("unused") })
	require.NoError(t, err)
	require.NotNil(t, readCloser)
	require.Greater(t, l, int64(0))

	zip, err := gzip.NewReader(readCloser)
	require.NoError(t, err)

	tarReader := tar.NewReader(zip)
	for {
		header, err := tarReader.Next()
		require.NoError(t, err)
		if header.Name == "path/" {
			// Some of the implementations of tar in Go (in particular Go 1.23 and earlier) don't
			// include the directory entry in the tar stream.  So we can skip over that here, and
			// make sure we find the file entry we really care about.
			continue
		}
		require.Equal(t, "path/test", header.Name)
		break
	}

	buf, err := io.ReadAll(tarReader)
	require.NoError(t, err)
	require.Equal(t, "a string", string(buf))
}

func TestGitSourceDownloadHash(t *testing.T) {
	t.Parallel()

	// Create a fake plugin.
	version := semver.MustParse("0.0.0-xdeadbeefdeadbeefdeadbeefdeadbeefdeadbeef")

	gitSource := &gitSource{
		url:  "https://example.com/repo/test",
		path: "path",
		cloneAndCheckoutRevision: func(ctx context.Context, url string, revision plumbing.Revision, tmpdir string) error {
			require.Equal(t, "https://example.com/repo/test", url)
			require.Equal(t, plumbing.Revision("deadbeefdeadbeefdeadbeefdeadbeefdeadbeef"), revision)
			err := os.MkdirAll(filepath.Join(tmpdir, "path"), 0o700)
			require.NoError(t, err)
			err = os.WriteFile(filepath.Join(tmpdir, filepath.Join("path", "test")), []byte("a string"), 0o600)
			require.NoError(t, err)

			return nil
		},
	}
	readCloser, l, err := gitSource.Download(t.Context(), version, "unused", "unused",
		func(*http.Request) (io.ReadCloser, int64, error) { panic("unused") })
	require.NoError(t, err)
	require.NotNil(t, readCloser)
	require.Greater(t, l, int64(0))

	zip, err := gzip.NewReader(readCloser)
	require.NoError(t, err)

	tarReader := tar.NewReader(zip)
	for {
		header, err := tarReader.Next()
		require.NoError(t, err)
		if header.Name == "path/" {
			// Some of the implementations of tar in Go (in particular Go 1.23 and earlier) don't
			// include the directory entry in the tar stream.  So we can skip over that here, and
			// make sure we find the file entry we really care about.
			continue
		}
		require.Equal(t, "path/test", header.Name)
		break
	}

	buf, err := io.ReadAll(tarReader)
	require.NoError(t, err)
	require.Equal(t, "a string", string(buf))
}

func TestGitSourceGetLatestVersion(t *testing.T) {
	t.Parallel()

	gitSource := &gitSource{
		url: "testdata/latest-version.git",
	}
	version, err := gitSource.GetLatestVersion(t.Context(), func(*http.Request) (io.ReadCloser, int64, error) {
		panic("should not be called")
	})
	require.NoError(t, err)
	require.Equal(t, semver.MustParse("0.1.1"), *version)
}

func TestLocalName(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name              string
		pluginName        string
		pluginDownloadURL string
		expectedName      string
		expectedPath      string
	}{
		{
			name:         "simple",
			pluginName:   "pulumi-example",
			expectedName: "pulumi-example",
		},
		{
			name:              "git plugin download url",
			pluginName:        "pulumi-example",
			pluginDownloadURL: "git://github.com/pulumi/pulumi-example",
			expectedName:      "github.com_pulumi_pulumi-example.git",
		},
		{
			name:              "git plugin download url with path",
			pluginName:        "pulumi-example",
			pluginDownloadURL: "git://github.com/pulumi/pulumi-example/path",
			expectedName:      "github.com_pulumi_pulumi-example.git_path",
			expectedPath:      "path",
		},
		{
			name:              "invalid git plugin download url",
			pluginName:        "pulumi-example",
			pluginDownloadURL: "git://github",
			expectedName:      "github",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			spec := PluginDescriptor{
				Name:              c.pluginName,
				PluginDownloadURL: c.pluginDownloadURL,
			}
			name, path := spec.LocalName()
			require.Equal(t, c.expectedName, name)
			require.Equal(t, c.expectedPath, path)
		})
	}
}

func TestIsExternalURL(t *testing.T) {
	t.Parallel()

	is := func(source string) { t.Helper(); assert.Truef(t, IsExternalURL(source), "source = %q", source) }
	isnot := func(source string) { t.Helper(); assert.Falsef(t, IsExternalURL(source), "source = %q", source) }

	is("git://anything")
	is("https://anything")
	is("gitlab.com/project/subgroup/component-test")
	is("gitlab.com/project/subgroup/component-test.git")
	is("gitlab.com/project/subgroup/component-test@v4.0.0")
	is("gitlab.com/project/subgroup/component-test.git@v4.0.0")
	is("github.com/pulumi/pulumi-aws")
	is("github.com/org/repo@deadbeef")
	is("example.com/a")
	is("registry.io/org/plugin/")
	is("my-registry.com/org/repo")
	is("https://example.com/path")
	is("git://example.com/repo")
	is("a.co/x")
	is("http://example.com")

	isnot("word")
	isnot("")
	isnot("./relative/path")
	isnot("/absolute/path")
	isnot("../parent/path")
	isnot("just-a-name")
	isnot("pulumi-aws")
	isnot("name@v1.0.0")
	isnot(".hidden")
	isnot("local.exe")
}
