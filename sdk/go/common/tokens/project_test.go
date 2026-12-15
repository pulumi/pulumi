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

package tokens

import (
	"strings"
	"testing"

	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestValidateProjectName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		desc string
		give string

		// Expect success if wantErr is empty.
		wantErr string
	}{
		{desc: "valid", give: "foo"},
		{desc: "empty", wantErr: "project names may not be empty"},
		{
			desc:    "too long",
			give:    strings.Repeat("a", 101),
			wantErr: "project names are limited to 100 characters",
		},
		{
			desc:    "not a name",
			give:    "foo bar",
			wantErr: "project names may only contain alphanumerics, hyphens, underscores, and periods",
		},
		{
			desc:    "Correct Project Name",
			give:    "SampleProject",
			wantErr: "",
		},
		{
			desc:    "Project Name with unsupported punctuation",
			give:    "SampleProject!",
			wantErr: "project names may only contain alphanumerics, hyphens, underscores, and periods",
		},
		{
			desc:    "Project Name starting with the word Pulumi",
			give:    "PulumiProject",
			wantErr: "",
		},
		{
			desc:    "Project Name greater than 100 characters",
			give:    "cZClTe6xrjgKzH5QS8rFEPqYK1z4bbMeMr6n89n87djq9emSAlznQXXkkCEpBBCaZAFNlCvbfqVcqoifYlfPl11hvekIDjXVIY7m1",
			wantErr: "project names are limited to 100 characters",
		},
		{
			desc:    "Empty Project Name",
			give:    "",
			wantErr: "project names may not be empty",
		},
	}

	for _, tt := range tests {
		t.Run(tt.desc, func(t *testing.T) {
			t.Parallel()

			err := ValidateProjectName(tt.give)
			if tt.wantErr == "" {
				require.NoError(t, err)
			} else {
				assert.ErrorContains(t, err, tt.wantErr)
			}
		})
	}
}

func TestParseProjectName_AcceptsValidInput(t *testing.T) {
	t.Parallel()

	tests := []string{
		"my-project",
		"project",
		"p-92",
		"project_foo",
		"foo_bar_123",
		"SampleProject",
	}

	for _, tt := range tests {
		pn, err := ParseProjectName(tt)
		require.NoError(t, err)
		assert.Equal(t, tt, pn.String())
		assert.Equal(t, PackageName(tt), pn.Package())
		assert.False(t, pn.IsEmpty())
	}
}

func TestParseProjectName_RejectsInvalidInput(t *testing.T) {
	t.Parallel()

	tests := []struct {
		desc  string
		input string
		err   string
	}{
		{
			desc:  "empty",
			input: "",
			err:   "project names may not be empty",
		},
		{
			desc:  "too long",
			input: strings.Repeat("a", 101),
			err:   "project names are limited to 100 characters",
		},
		{
			desc:  "invalid start",
			input: "!my project!",
			err: "project names may only contain alphanumerics, hyphens, underscores, and periods: " +
				"invalid character '!' at position 0",
		},
		{
			desc:  "invalid middle",
			input: "my bad",
			err: "project names may only contain alphanumerics, hyphens, underscores, and periods: " +
				"invalid character ' ' at position 2",
		},
		{
			desc:  "invalid end",
			input: "mybad%",
			err: "project names may only contain alphanumerics, hyphens, underscores, and periods: " +
				"invalid character '%' at position 5",
		},
		{
			desc:  "slash",
			input: "foo/bar",
			err: "project names may only contain alphanumerics, hyphens, underscores, and periods: " +
				"invalid character '/' at position 3",
		},
	}

	for _, tt := range tests {
		t.Run(tt.desc, func(t *testing.T) {
			t.Parallel()

			_, err := ParseProjectName(tt.input)
			assert.EqualError(t, err, tt.err)
		})
	}
}

func TestProjectNameValidation_AssertsNonEmpty(t *testing.T) {
	t.Parallel()

	pn := &ProjectName{}

	assert.PanicsWithValue(t, "fatal: An assertion has failed: project name must not be empty", func() {
		contract.Ignore(pn.String())
	})
}

func TestProjectNameValidation_CanBeDisabled(t *testing.T) {
	t.Setenv("PULUMI_DISABLE_VALIDATION", "true")

	pn1 := ProjectName{}
	pn2, err := ParseProjectName("")

	require.NoError(t, err)
	assert.Equal(t, "", pn1.String())
	assert.Equal(t, "", pn2.String())
}
