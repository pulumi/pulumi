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
	"errors"
	"fmt"
	"regexp"

	"github.com/pulumi/pulumi/sdk/v3/go/common/env"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
)

// ProjectName is a valid project name. It should always be initialised via ParseProjectName, the use of its zero
// value will panic.
type ProjectName struct {
	str string
}

// IsEmpty returns true if the project name is empty.
func (pn ProjectName) IsEmpty() bool {
	return pn.str == ""
}

// String implements fmt.Stringer. This method panics if ProjectName was zero initialized.
func (pn ProjectName) String() string {
	if !env.DisableValidation.Value() {
		contract.Assertf(pn.str != "", "project name must not be empty")
	}
	return pn.str
}

// Package returns the project name as a PackageName. This method panics if ProjectName was zero initialized.
func (pn ProjectName) Package() PackageName {
	return PackageName(pn.String())
}

var projectNameRegex = regexp.MustCompile("^[A-Za-z0-9_.-]*")

// ValidateProjectName validates that the given string is a valid project name.
// The string must meet the following criteria:
//
//   - must be non-empty
//   - must be at most 100 characters
//   - must contain only alphanumeric characters,
//     hyphens, underscores, and periods (see [IsName])
//
// Returns a descriptive error if the string is not a valid project name. Unlike [ParseProjectName], this function
// always validates, regardless of the PULUMI_DISABLE_VALIDATION env var.
func ValidateProjectName(s string) error {
	if s == "" {
		return errors.New("project names may not be empty")
	}
	if len(s) > 100 {
		return errors.New("project names are limited to 100 characters")
	}

	failure := -1
	if match := projectNameRegex.FindStringIndex(s); match == nil {
		failure = 0
	} else if match[1] != len(s) {
		failure = match[1]
	}

	if failure != -1 {
		return fmt.Errorf(
			"project names may only contain alphanumerics, hyphens, underscores, and periods: "+
				"invalid character %q at position %d", s[failure], failure)
	}

	return nil
}

// ParseProjectName parses a project name from a string.
func ParseProjectName(s string) (ProjectName, error) {
	// Temporary flag to allow project name validation to be disabled for the time being. Be sure to update the
	// DisableValidation help text when this is removed.
	if env.DisableValidation.Value() {
		return ProjectName{s}, nil
	}
	if err := ValidateProjectName(s); err != nil {
		return ProjectName{}, err
	}
	return ProjectName{s}, nil
}

// MustParseProjectName parses a project name from a string, panicking if the string is not a valid project name.
func MustParseProjectName(s string) ProjectName {
	n, err := ParseProjectName(s)
	contract.AssertNoErrorf(err, "failed to parse project name %q", s)
	return n
}
