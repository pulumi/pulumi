// Copyright 2024, Pulumi Corporation.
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

package diy

import (
	"os"
	"testing"

	ptesting "github.com/pulumi/pulumi/sdk/v3/go/common/testing"
)

func skipIfNoCredentials(t *testing.T) {
	// In CI we always set GOOGLE_APPLICATION_CREDENTIALS to a filename, but that file might be
	// empty if we have no credentials.  Check for that here.
	path := ptesting.RequireSecret(t, "GOOGLE_APPLICATION_CREDENTIALS")
	st, err := os.Stat(path)
	if err != nil {
		ptesting.SecretUnavailablef(t, "could not read GOOGLE_APPLICATION_CREDENTIALS: %v", err)
	}
	if st.Size() == 0 {
		ptesting.SecretUnavailablef(t, "GOOGLE_APPLICATION_CREDENTIALS is an empty file")
	}
}

//nolint:paralleltest // this test sets the global login state
func TestGcpLogin(t *testing.T) {
	t.Chdir("project")

	skipIfNoCredentials(t)

	cloudURL := "gs://pulumitesting"
	loginAndCreateStack(t, cloudURL)
}
