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

package packagecmd

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestReadPluginChecksums(t *testing.T) {
	t.Parallel()

	const platform = "linux-amd64"
	digest := strings.Repeat("ab", sha256.Size)
	for _, tt := range []struct {
		name    string
		value   string
		wantErr string
	}{
		{name: "sha256", value: "sha256:" + digest},
		{name: "unprefixed", value: digest, wantErr: "must use sha256:<hex>"},
		{name: "unsupported algorithm", value: "sha512:" + digest, wantErr: "must use sha256:<hex>"},
		{name: "invalid hex", value: "sha256:xyz", wantErr: "decoding plugin checksum for linux-amd64"},
		{name: "short digest", value: "sha256:ab", wantErr: "must contain a 32-byte SHA-256 digest"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			path := filepath.Join(t.TempDir(), "checksums.json")
			data := fmt.Sprintf(`{%q:%q}`, platform, tt.value)
			require.NoError(t, os.WriteFile(path, []byte(data), 0o600))

			checksums, err := readPluginChecksums(path)
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, map[string][]byte{platform: bytes.Repeat([]byte{0xab}, sha256.Size)}, checksums)
		})
	}
}
