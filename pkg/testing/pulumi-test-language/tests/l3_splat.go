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
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/property"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func init() {
	LanguageTests["l3-splat"] = LanguageTest{
		Providers: []func() plugin.Provider{
			func() plugin.Provider { return &providers.NestedObjectProvider{} },
			func() plugin.Provider { return &providers.OptionalPrimitiveRefProvider{} },
		},
		Runs: []TestRun{
			{
				Assert: func(l *L, res AssertArgs) {
					require.NoError(l, res.Err)

					sink := RequireSingleNamedResource(l, res.Snap.Resources, "sink")
					assert.Equal(l, property.NewMap(map[string]property.Value{
						"inputs": property.New([]property.Value{
							property.New("computed-a"),
							property.New("computed-b"),
						}),
					}), resource.FromResourcePropertyMap(sink.Inputs))

					// A splat over a value that is not a list wraps the value in a list, and a splat over null
					// gives an empty list. A splat over an empty list gives an empty list, not null. A splat that
					// projects an optional primitive keeps the null elements.
					stack := RequireSingleResource(l, res.Snap.Resources, "pulumi:pulumi:Stack")
					assert.Equal(l, property.NewMap(map[string]property.Value{
						"setOptionalSplat": property.New([]property.Value{
							property.New("set"),
						}),
						"unsetOptionalSplat": property.New([]property.Value{}),
						"listSplat": property.New([]property.Value{
							property.New("set"),
							property.New(property.Null),
						}),
						"emptyListSplat": property.New([]property.Value{}),
					}), resource.FromResourcePropertyMap(stack.Outputs))
				},
			},
		},
	}
}
