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

package tests

import (
	"github.com/pulumi/pulumi/pkg/v3/resource/plugin"
	"github.com/pulumi/pulumi/pkg/v3/testing/pulumi-test-language/providers"
	"github.com/stretchr/testify/require"
)

func init() {
	LanguageTests["l2-component-id-output"] = LanguageTest{
		Providers: []func() plugin.Provider{
			func() plugin.Provider { return &providers.ComponentIDProvider{} },
		},
		Runs: []TestRun{
			{
				Assert: func(l *L, res AssertArgs) {
					RequireStackResource(l, res.Err, res.Changes)

					component := RequireSingleNamedResource(l, res.Snap.Resources, "myComponent")
					require.Equal(l, "id-hello", component.Outputs["id"].StringValue(),
						"expected the component's id output, built from its id input, in state")

					stack := RequireSingleResource(l, res.Snap.Resources, "pulumi:pulumi:Stack")
					require.Equal(l, "id-hello", stack.Outputs["componentId"].StringValue(),
						"expected the program to read the component's id output")
				},
			},
		},
	}
}
