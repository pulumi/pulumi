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

// l2-plain-object passes object literals to optional and required plain object inputs, and as the elements of plain
// lists and maps.
func init() {
	LanguageTests["l2-plain-object"] = LanguageTest{
		Providers: []func() plugin.Provider{
			func() plugin.Provider { return &providers.PlainObjectProvider{} },
		},
		Runs: []TestRun{
			{
				Assert: func(l *L, res AssertArgs) {
					RequireStackResource(l, res.Err, res.Changes)
					snap := res.Snap

					require.Len(l, snap.Resources, 3, "expected 3 resources in snapshot")
					RequireSingleResource(l, snap.Resources, "pulumi:providers:plainobject")

					inner := func(value string) property.Value {
						return property.New(map[string]property.Value{"value": property.New(value)})
					}
					data := func(name string) property.Value {
						return property.New(map[string]property.Value{
							"optional": inner(name + " optional"),
							"required": inner(name + " required"),
						})
					}
					want := property.NewMap(map[string]property.Value{
						"nonPlainData": data("non-plain"),
						"optionalData": data("optional"),
						"requiredData": data("required"),
						"dataList":     property.New([]property.Value{data("list")}),
						"dataMap":      property.New(map[string]property.Value{"key": data("map")}),
					})

					r := RequireSingleResource(l, snap.Resources, "plainobject:index:Resource")
					assert.Equal(l, want, resource.FromResourcePropertyMap(r.Inputs))
					assert.Equal(l, want, resource.FromResourcePropertyMap(r.Outputs))
				},
			},
		},
	}
}
