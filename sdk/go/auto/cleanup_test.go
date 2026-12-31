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

package auto

import (
	"context"
	"strings"
	"testing"

	"github.com/pulumi/pulumi/sdk/v3/go/auto/optremove"
)

// removeStackOnCleanup destroys then force-removes the stack when the test ends; register it
// immediately after creating one. Unforced removal is rejected after an aborted `up`.
func removeStackOnCleanup(t *testing.T, s *Stack) {
	t.Helper()
	t.Cleanup(func() {
		//nolint:usetesting // t.Context is already canceled by the time cleanup functions run.
		ctx := context.Background()

		notFound := func(err error) bool { return strings.Contains(err.Error(), "no stack named") }
		if _, err := s.Destroy(ctx); err != nil && !notFound(err) {
			t.Logf("failed to destroy stack %q, its resources may have leaked: %v", s.Name(), err)
		}
		if err := s.Workspace().RemoveStack(ctx, s.Name(), optremove.Force()); err != nil && !notFound(err) {
			t.Errorf("failed to remove stack %q, it has leaked: %v", s.Name(), err)
		}
	})
}
