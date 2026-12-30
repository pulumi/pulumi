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

package backend

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/pulumi/pulumi/pkg/v3/backend/httpstate"
	pkgWorkspace "github.com/pulumi/pulumi/pkg/v3/workspace"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag/colors"
	ptesting "github.com/pulumi/pulumi/sdk/v3/go/common/testing"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/cmdutil"
)

//nolint:paralleltest // isolates credentials with t.Setenv
func TestEphemeralRefusesDIYBackend(t *testing.T) {
	ptesting.IsolateCredentials(t)
	ctx := httpstate.ContextWithEphemeralAccount(t.Context(), true)
	lm := NewLoginManager(cmdutil.Diag(), nil)
	url := "file://" + filepath.ToSlash(t.TempDir())

	_, err := lm.Login(ctx, pkgWorkspace.Instance, cmdutil.Diag(), url, nil, false, false, colors.Never)
	assert.ErrorContains(t, err, "--ephemeral uses a temporary Pulumi Cloud account")
	_, err = lm.Current(ctx, pkgWorkspace.Instance, cmdutil.Diag(), url, nil, false)
	assert.ErrorContains(t, err, "--ephemeral uses a temporary Pulumi Cloud account")
}
