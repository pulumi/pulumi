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

package cmd

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/pulumi/pulumi/pkg/v3/backend/backenderr"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/cmdutil"
)

const billingURL = "https://app.pulumi.com/myorg/settings/billing-usage"

func TestOfferBillingPage(t *testing.T) {
	t.Parallel()

	t.Run("enter opens the billing page", func(t *testing.T) {
		t.Parallel()

		var opened []string
		var stderr bytes.Buffer
		offerBillingPage(strings.NewReader("\n"), &stderr, billingURL, func(url string) error {
			opened = append(opened, url)
			return nil
		})

		assert.Equal(t, []string{billingURL}, opened)
		assert.Contains(t, stderr.String(), "Press <ENTER> to open the billing page")
	})

	t.Run("a closed input opens nothing", func(t *testing.T) {
		t.Parallel()

		opened := false
		offerBillingPage(strings.NewReader(""), &bytes.Buffer{}, billingURL, func(string) error {
			opened = true
			return nil
		})

		assert.False(t, opened, "the billing page should not open")
	})

	t.Run("a browser that won't open prints the URL", func(t *testing.T) {
		t.Parallel()

		var stderr bytes.Buffer
		offerBillingPage(strings.NewReader("\n"), &stderr, billingURL, func(string) error {
			return errors.New("no browser")
		})

		assert.Contains(t, stderr.String(), "Could not open a browser; visit "+billingURL)
	})
}

// Outside an interactive terminal, such as in CI or these tests, the refusal is printed like any other error.
func TestProcessCmdErrors_WorkflowMinutesCapNonInteractive(t *testing.T) {
	t.Parallel()
	if cmdutil.Interactive() {
		t.Skip("run in an interactive terminal, which would prompt")
	}

	err := backenderr.WorkflowMinutesCapError{Err: errors.New("over the cap"), BillingURL: billingURL}
	assert.Equal(t, error(err), processCmdErrors(t.Context(), err, &bytes.Buffer{}))
}
