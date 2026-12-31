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

package codegen

import (
	"crypto/sha256"
	"errors"
	"fmt"

	"github.com/blang/semver"
)

// PluginVersionForChecksums validates the checksums and resolves the version to embed with them.
func PluginVersionForChecksums(
	pluginVersion string, schemaVersion *semver.Version, checksums map[string][]byte,
) (string, error) {
	if len(checksums) == 0 {
		return pluginVersion, nil
	}
	if pluginVersion == "" && schemaVersion != nil {
		pluginVersion = schemaVersion.String()
	}
	if pluginVersion == "" {
		return "", errors.New("a provider plugin version is required to include checksums")
	}
	for platform, digest := range checksums {
		switch platform {
		case "darwin-amd64", "darwin-arm64", "linux-amd64", "linux-arm64", "windows-amd64", "windows-arm64":
		default:
			return "", fmt.Errorf("unsupported plugin checksum platform %q", platform)
		}
		if len(digest) != sha256.Size {
			return "", fmt.Errorf("plugin checksum for %s must be a SHA-256 digest", platform)
		}
	}
	return pluginVersion, nil
}
