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

package fsutil

import (
	"path/filepath"
	"strings"
)

// NormalizeFileURLPath removes the leading slash before a Windows drive letter in a file URL path.
// For example, file:///C:/app has the path /C:/app, which becomes C:/app on Windows.
func NormalizeFileURLPath(path string) string {
	if withoutSlash, ok := strings.CutPrefix(path, "/"); ok {
		if volume := filepath.VolumeName(withoutSlash); len(volume) == 2 && volume[1] == ':' {
			return withoutSlash
		}
	}
	return path
}
