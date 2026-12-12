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

package console

import (
	"bytes"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag/colors"
	"github.com/stretchr/testify/assert"
)

func TestLaunchConsole(t *testing.T) {
	t.Parallel()

	const url = "https://app.pulumi.com/org/project/dev"
	for _, tt := range []struct {
		name      string
		noBrowser bool
		openErr   error
		color     colors.Colorization
	}{
		{name: "default opens browser", color: colors.Never},
		{name: "no browser", noBrowser: true, color: colors.Never},
		{name: "browser failure", openErr: assert.AnError, color: colors.Never},
		{name: "hyperlink", noBrowser: true, color: colors.Always},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var output bytes.Buffer
			opened := false
			launchConsole(&output, url, tt.noBrowser, tt.color, func(got string) error {
				opened = true
				assert.Equal(t, url, got)
				assert.Contains(t, output.String(), url, "print the URL before opening the browser")
				return tt.openErr
			})

			assert.Equal(t, !tt.noBrowser, opened)
			plain := ansi.Strip(output.String())
			assert.Equal(t, 1, strings.Count(plain, url))
			if tt.color == colors.Always {
				assert.Contains(t, output.String(), "\x1b]8;;"+url+"\x1b\\")
			} else {
				assert.NotContains(t, output.String(), "\x1b")
			}
			if tt.openErr == nil {
				assert.Equal(t, url+"\n", plain)
			} else {
				assert.Contains(t, output.String(), "Could not open your browser")
			}
		})
	}
}
