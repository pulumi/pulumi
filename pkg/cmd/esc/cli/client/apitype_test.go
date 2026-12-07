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
	"testing"

	"github.com/stretchr/testify/assert"

	cloudapitype "github.com/pulumi/pulumi-cloud-sdk/go/apitype"
)

func TestEnvironmentErrorResponseIncludesDiagnosticLocation(t *testing.T) {
	t.Parallel()

	err := EnvironmentErrorResponse{
		Code:    400,
		Message: "Bad Request",
		Diagnostics: []EnvironmentDiagnostic{
			{
				Range: &cloudapitype.EscRange{
					Environment: "aws/login",
					Begin:       cloudapitype.EscPos{Line: 7, Column: 22},
					End:         cloudapitype.EscPos{Line: 7, Column: 60},
				},
				Path:    `values.aws.login["fn::open::aws-login"].oidc.sessionName`,
				Summary: "expected a string of at most length 64",
			},
			{Summary: "no location"},
		},
	}

	assert.Equal(t, "[400] Bad Request\nDiags: "+
		`aws/login:7:22: values.aws.login["fn::open::aws-login"].oidc.sessionName: `+
		"expected a string of at most length 64\n"+
		"no location\n", err.Error())
}
