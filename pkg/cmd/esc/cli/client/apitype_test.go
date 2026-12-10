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

package client

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The service's 400 body for an environment that fails to evaluate has no code, only diagnostics.
func TestOpenYAMLEnvironmentErrorIncludesDiagnosticLocation(t *testing.T) {
	t.Parallel()

	client := newTestClient(t, http.MethodPost, "/api/esc/environments/test-org/yaml/open",
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
			_, err := w.Write([]byte(`{"diagnostics": [
				{
					"range": {
						"environment": "aws/login",
						"begin": {"line": 7, "column": 22, "byte": 140},
						"end": {"line": 7, "column": 60, "byte": 178}
					},
					"summary": "expected a string of at most length 64",
					"path": "values.aws.login[\"fn::open::aws-login\"].oidc.sessionName"
				},
				{"range": {"environment": "aws/base"}, "summary": "no position"},
				{"summary": "no location"}
			]}`))
			require.NoError(t, err)
		})

	_, diags, err := client.OpenYAMLEnvironment(t.Context(), "test-org", []byte("{}"), 2*time.Hour)
	require.Empty(t, diags)
	assert.EqualError(t, err, "[0] \nDiags: "+
		"aws/login:7:22: expected a string of at most length 64\n"+
		`    at values.aws.login["fn::open::aws-login"].oidc.sessionName`+"\n"+
		"aws/base: no position\n"+
		"no location\n")
}
