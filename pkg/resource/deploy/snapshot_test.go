// Copyright 2022, Pulumi Corporation.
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

package deploy

import (
	"sort"
	"testing"

	pkgresource "github.com/pulumi/pulumi/pkg/v3/resource"

	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/common/slice"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSnapshotVerifyIntegrityDuplicateProviderReferences(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name       string
		typ        string
		secondName string
		secondID   resource.ID
		bothDelete bool
		wantError  bool
	}{
		{"duplicate provider", "pulumi:providers:p", "a", "id", false, true},
		{"duplicate deleted providers", "pulumi:providers:p", "a", "id", true, true},
		{"distinct provider IDs", "pulumi:providers:p", "a", "other", false, false},
		{"distinct provider URNs", "pulumi:providers:p", "b", "id", false, false},
		{"duplicate ordinary resource", "p:index:Resource", "a", "id", false, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			firstURN := resource.URN("urn:pulumi:stack::project::" + tt.typ + "::a")
			snap := Snapshot{Resources: []*pkgresource.State{
				{URN: firstURN, Type: firstURN.Type(), Custom: true, ID: "id", Delete: tt.bothDelete},
				{
					URN:  resource.URN("urn:pulumi:stack::project::" + tt.typ + "::" + tt.secondName),
					Type: firstURN.Type(), Custom: true, ID: tt.secondID, Delete: true,
				},
			}}
			if tt.wantError {
				require.ErrorContains(t, snap.VerifyIntegrity(), "duplicate provider reference "+string(firstURN)+"::id")
			} else {
				require.NoError(t, snap.VerifyIntegrity())
			}
		})
	}
}

func createSnapshot() Snapshot {
	resourceUrns := []resource.URN{
		resource.NewURN("stack", "test", "typ", "aws:resource", "bar"),
		resource.NewURN("stack", "test", "typ", "aws:resource", "aname"),
		resource.NewURN("stack", "test", "typ", "azure:resource", "bar"),
	}
	resources := slice.Prealloc[*pkgresource.State](len(resourceUrns))
	for _, u := range resourceUrns {
		resources = append(resources, &pkgresource.State{URN: u, Type: "pulumi:pulumi:Stack"})
	}
	return Snapshot{Resources: resources}
}

func TestSnapshotNormalizeURNReferences(t *testing.T) {
	t.Parallel()
	s1 := new(createSnapshot())
	s1n, err := s1.NormalizeURNReferences()
	require.NoError(t, err)
	assert.Same(t, s1, s1n)

	s2 := new(createSnapshot())
	r0 := s2.Resources[0]
	r0.Aliases = []resource.URN{r0.URN}
	s2.Resources[2].Parent = r0.URN
	r0.URN += "!"
	s2n, err := s2.NormalizeURNReferences()
	require.NoError(t, err)
	assert.NotSame(t, s2, s2n)
	// before normalize in s2, Parent link uses outdated URL
	assert.Equal(t, s2.Resources[2].Parent+"!", s2.Resources[0].URN)
	// after normalize in s2n, Parent link uses the real URL rewritten via aliases
	assert.Equal(t, s2n.Resources[2].Parent, s2n.Resources[0].URN)
}

func TestSnapshotWithUpdatedResources(t *testing.T) {
	t.Parallel()
	s1 := new(createSnapshot())

	s := s1.withUpdatedResources(func(r *pkgresource.State) *pkgresource.State {
		return r
	})
	assert.Same(t, s, s1)

	s = s1.withUpdatedResources(func(r *pkgresource.State) *pkgresource.State {
		out := r.Copy()
		out.URN += "!"
		return out
	})
	assert.NotSame(t, s, s1)
	assert.Equal(t, s1.Resources[0].URN+"!", s.Resources[0].URN)
}

func TestSnapshotPrune_IgnoresDanglingProviderReferences(t *testing.T) {
	t.Parallel()

	// Arrange.
	danglingProviderRef := "urn:pulumi:stack::project::pulumi:providers:p::a::id"
	snap := &Snapshot{
		Resources: []*pkgresource.State{
			{
				URN:      "urn:pulumi:stack::project::t::b",
				Provider: danglingProviderRef,
				Type:     "pulumi:pulumi:Stack",
			},
		},
	}

	// Act.
	snap.Prune()

	// Assert.
	assert.Equal(t, danglingProviderRef, snap.Resources[0].Provider)
}

func TestSnapshotPrune_PreservesValidSnapshots(t *testing.T) {
	t.Parallel()

	// Arrange.
	cases := []struct {
		name  string
		given []*pkgresource.State
	}{
		{
			name:  "empty",
			given: []*pkgresource.State{},
		},
		{
			name: "a single resource",
			given: []*pkgresource.State{
				{URN: "urn:pulumi:stack::project::t::a", Type: "pulumi:pulumi:Stack"},
			},
		},
		{
			name: "two unrelated resources",
			given: []*pkgresource.State{
				{URN: "urn:pulumi:stack::project::t::a", Type: "pulumi:pulumi:Stack"},
				{URN: "urn:pulumi:stack::project::t::b", Type: "pulumi:pulumi:Stack"},
			},
		},
		{
			name: "two resources with a valid provider dependency",
			given: []*pkgresource.State{
				{
					Type:   "pulumi:providers:p",
					URN:    "urn:pulumi:stack::project::pulumi:providers:p::a",
					ID:     "id",
					Custom: true,
				},
				{
					URN:      "urn:pulumi:stack::project::pulumi:providers:t::b",
					Provider: "urn:pulumi:stack::project::pulumi:providers:p::a::id",
					Type:     "pulumi:providers:p",
				},
			},
		},
		{
			name: "two resources with a valid parent-child relationship",
			given: []*pkgresource.State{
				{URN: "urn:pulumi:stack::project::pulumi:providers:t::a", Type: "pulumi:pulumi:Stack"},
				{
					URN:    "urn:pulumi:stack::project::pulumi:providers:t$pulumi:providers:t::b",
					Parent: "urn:pulumi:stack::project::pulumi:providers:t::a",
					Type:   "pulumi:providers:p",
				},
			},
		},
		{
			name: "two resources with a valid dependency",
			given: []*pkgresource.State{
				{URN: "urn:pulumi:stack::project::pulumi:providers:t::a", Type: "pulumi:pulumi:Stack"},
				{
					URN:          "urn:pulumi:stack::project::pulumi:providers:t::b",
					Type:         "pulumi:providers:p",
					Dependencies: []resource.URN{"urn:pulumi:stack::project::pulumi:providers:t::a"},
				},
			},
		},
		{
			name: "two resources with a valid property dependency",
			given: []*pkgresource.State{
				{URN: "urn:pulumi:stack::project::t::a", Type: "pulumi:pulumi:Stack"},
				{
					URN:  "urn:pulumi:stack::project::pulumi:providers:t::b",
					Type: "pulumi:providers:t",
					PropertyDependencies: map[resource.PropertyKey][]resource.URN{
						"p": {"urn:pulumi:stack::project::t::a"},
					},
				},
			},
		},
		{
			name: "two resources with a valid deleted-with relationship",
			given: []*pkgresource.State{
				{URN: "urn:pulumi:stack::project::pulumi:providers:t::a", Type: "pulumi:providers:t"},
				{
					URN:         "urn:pulumi:stack::project::pulumi:providers:t::b",
					Type:        "pulumi:providers:t",
					DeletedWith: "urn:pulumi:stack::project::pulumi:providers:t::a",
				},
			},
		},
		{
			name: "duplicate URNs due to deleted/non-deleted",
			given: []*pkgresource.State{
				{URN: "urn:pulumi:stack::project::t::a", Type: "pulumi:pulumi:Stack"},
				{
					URN:          "urn:pulumi:stack::project::t::b",
					Type:         "pulumi:pulumi:Stack",
					Dependencies: []resource.URN{"urn:pulumi:stack::project::t::a"},
				},
				{
					URN:    "urn:pulumi:stack::project::t::a",
					Type:   "pulumi:pulumi:Stack",
					Delete: true,
				},
				{
					URN:          "urn:pulumi:stack::project::t::b",
					Type:         "pulumi:pulumi:Stack",
					Delete:       true,
					Dependencies: []resource.URN{"urn:pulumi:stack::project::t::a"},
				},
			},
		},
		{
			name: "duplicate URNs due to deleted/non-deleted (false cycle)",
			given: []*pkgresource.State{
				{URN: "urn:pulumi:stack::project::t::a", Type: "pulumi:pulumi:Stack"},
				{
					URN:          "urn:pulumi:stack::project::t::b",
					Type:         "pulumi:pulumi:Stack",
					Dependencies: []resource.URN{"urn:pulumi:stack::project::t::a"},
				},
				{
					URN:          "urn:pulumi:stack::project::t::a",
					Type:         "pulumi:pulumi:Stack",
					Delete:       true,
					Dependencies: []resource.URN{"urn:pulumi:stack::project::t::b"},
				},
			},
		},
		{
			name: "multiple sets of dependent resources",
			given: []*pkgresource.State{
				{URN: "urn:pulumi:stack::project::t::a", Type: "pulumi:pulumi:Stack"},
				{
					URN:          "urn:pulumi:stack::project::t::b",
					Type:         "pulumi:pulumi:Stack",
					Dependencies: []resource.URN{"urn:pulumi:stack::project::t::a"},
				},
				{
					URN:          "urn:pulumi:stack::project::t::c",
					Type:         "pulumi:pulumi:Stack",
					Dependencies: []resource.URN{"urn:pulumi:stack::project::t::a"},
				},
				{
					URN:  "urn:pulumi:stack::project::t::d",
					Type: "pulumi:pulumi:Stack",
					PropertyDependencies: map[resource.PropertyKey][]resource.URN{
						"pa": {"urn:pulumi:stack::project::t::a"},
						"pb": {"urn:pulumi:stack::project::t::b"},
					},
				},
				{
					URN:  "urn:pulumi:stack::project::t::e",
					Type: "pulumi:pulumi:Stack",
					Dependencies: []resource.URN{
						"urn:pulumi:stack::project::t::c",
						"urn:pulumi:stack::project::t::d",
					},
				},
				{
					URN:  "urn:pulumi:stack::project::t::f",
					Type: "pulumi:pulumi:Stack",
				},
				{
					URN:         "urn:pulumi:stack::project::t::g",
					Type:        "pulumi:pulumi:Stack",
					DeletedWith: "urn:pulumi:stack::project::t::f",
				},
			},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			snap := &Snapshot{Resources: c.given}
			require.NoError(t, snap.VerifyIntegrity())

			// Act.
			snap.Prune()

			// Assert.
			require.NoError(t, snap.VerifyIntegrity())
		})
	}
}

func TestSnapshotPrune_FixesDanglingReferences(t *testing.T) {
	t.Parallel()

	// Arrange.
	cases := []struct {
		name    string
		given   []*pkgresource.State
		want    []*pkgresource.State
		results []PruneResult
	}{
		{
			name: "missing parent",
			given: []*pkgresource.State{
				{
					URN:    "urn:pulumi:stack::project::t$t::b",
					Parent: "urn:pulumi:stack::project::t::a",
					Type:   "pulumi:pulumi:Stack",
				},
			},
			want: []*pkgresource.State{
				{
					URN:  "urn:pulumi:stack::project::t::b",
					Type: "pulumi:pulumi:Stack",
				},
			},
			results: []PruneResult{
				{
					OldURN: "urn:pulumi:stack::project::t$t::b",
					NewURN: "urn:pulumi:stack::project::t::b",
					RemovedDependencies: []pkgresource.StateDependency{
						{Type: pkgresource.ResourceParent, URN: "urn:pulumi:stack::project::t::a"},
					},
				},
			},
		},
		{
			name: "missing dependency",
			given: []*pkgresource.State{
				{
					URN:          "urn:pulumi:stack::project::t::b",
					Type:         "pulumi:pulumi:Stack",
					Dependencies: []resource.URN{"urn:pulumi:stack::project::t::a"},
				},
			},
			want: []*pkgresource.State{
				{
					URN:          "urn:pulumi:stack::project::t::b",
					Type:         "pulumi:pulumi:Stack",
					Dependencies: []resource.URN{},
				},
			},
			results: []PruneResult{
				{
					OldURN: "urn:pulumi:stack::project::t::b",
					NewURN: "urn:pulumi:stack::project::t::b",
					RemovedDependencies: []pkgresource.StateDependency{
						{Type: pkgresource.ResourceDependency, URN: "urn:pulumi:stack::project::t::a"},
					},
				},
			},
		},
		{
			name: "some missing dependencies",
			given: []*pkgresource.State{
				{URN: "urn:pulumi:stack::project::t::b", Type: "pulumi:pulumi:Stack"},
				{
					URN:  "urn:pulumi:stack::project::t::c",
					Type: "pulumi:pulumi:Stack",
					Dependencies: []resource.URN{
						"urn:pulumi:stack::project::t::a",
						"urn:pulumi:stack::project::t::b",
					},
				},
			},
			want: []*pkgresource.State{
				{URN: "urn:pulumi:stack::project::t::b", Type: "pulumi:pulumi:Stack"},
				{
					URN:  "urn:pulumi:stack::project::t::c",
					Type: "pulumi:pulumi:Stack",
					Dependencies: []resource.URN{
						"urn:pulumi:stack::project::t::b",
					},
				},
			},
			results: []PruneResult{
				{
					OldURN: "urn:pulumi:stack::project::t::c",
					NewURN: "urn:pulumi:stack::project::t::c",
					RemovedDependencies: []pkgresource.StateDependency{
						{Type: pkgresource.ResourceDependency, URN: "urn:pulumi:stack::project::t::a"},
					},
				},
			},
		},
		{
			name: "missing property dependency",
			given: []*pkgresource.State{
				{
					URN:  "urn:pulumi:stack::project::t::b",
					Type: "pulumi:pulumi:Stack",
					PropertyDependencies: map[resource.PropertyKey][]resource.URN{
						"p": {"urn:pulumi:stack::project::t::a"},
					},
				},
			},
			want: []*pkgresource.State{
				{
					URN:                  "urn:pulumi:stack::project::t::b",
					Type:                 "pulumi:pulumi:Stack",
					PropertyDependencies: map[resource.PropertyKey][]resource.URN{},
				},
			},
			results: []PruneResult{
				{
					OldURN: "urn:pulumi:stack::project::t::b",
					NewURN: "urn:pulumi:stack::project::t::b",
					RemovedDependencies: []pkgresource.StateDependency{
						{
							Type: pkgresource.ResourcePropertyDependency,
							Key:  "p",
							URN:  "urn:pulumi:stack::project::t::a",
						},
					},
				},
			},
		},
		{
			name: "some missing property dependencies",
			given: []*pkgresource.State{
				{URN: "urn:pulumi:stack::project::t::b", Type: "pulumi:pulumi:Stack"},
				{
					URN:  "urn:pulumi:stack::project::t::d",
					Type: "pulumi:pulumi:Stack",
					PropertyDependencies: map[resource.PropertyKey][]resource.URN{
						"pa":  {"urn:pulumi:stack::project::t::a"},
						"pbc": {"urn:pulumi:stack::project::t::b", "urn:pulumi:stack::project::t::c"},
					},
				},
			},
			want: []*pkgresource.State{
				{URN: "urn:pulumi:stack::project::t::b", Type: "pulumi:pulumi:Stack"},
				{
					URN:  "urn:pulumi:stack::project::t::d",
					Type: "pulumi:pulumi:Stack",
					PropertyDependencies: map[resource.PropertyKey][]resource.URN{
						"pbc": {"urn:pulumi:stack::project::t::b"},
					},
				},
			},
			results: []PruneResult{
				{
					OldURN: "urn:pulumi:stack::project::t::d",
					NewURN: "urn:pulumi:stack::project::t::d",
					RemovedDependencies: []pkgresource.StateDependency{
						{
							Type: pkgresource.ResourcePropertyDependency,
							Key:  "pa",
							URN:  "urn:pulumi:stack::project::t::a",
						},
						{
							Type: pkgresource.ResourcePropertyDependency,
							Key:  "pbc",
							URN:  "urn:pulumi:stack::project::t::c",
						},
					},
				},
			},
		},
		{
			name: "missing deleted-with",
			given: []*pkgresource.State{
				{
					URN:         "urn:pulumi:stack::project::t::b",
					DeletedWith: "urn:pulumi:stack::project::t::a",
					Type:        "pulumi:pulumi:Stack",
				},
			},
			want: []*pkgresource.State{
				{
					URN:  "urn:pulumi:stack::project::t::b",
					Type: "pulumi:pulumi:Stack",
				},
			},
			results: []PruneResult{
				{
					OldURN: "urn:pulumi:stack::project::t::b",
					NewURN: "urn:pulumi:stack::project::t::b",
					RemovedDependencies: []pkgresource.StateDependency{
						{Type: pkgresource.ResourceDeletedWith, URN: "urn:pulumi:stack::project::t::a"},
					},
				},
			},
		},
		{
			name: "transitive parent rewrites",
			given: []*pkgresource.State{
				{
					URN:    "urn:pulumi:stack::project::t$t::b",
					Parent: "urn:pulumi:stack::project::t::a",
					Type:   "pulumi:pulumi:Stack",
				},
				{
					URN:    "urn:pulumi:stack::project::t$t$u::c",
					Parent: "urn:pulumi:stack::project::t$t::b",
					Type:   "pulumi:pulumi:Stack",
				},
				{
					URN:    "urn:pulumi:stack::project::t$t$u$v::d",
					Parent: "urn:pulumi:stack::project::t$t$u::c",
					Type:   "pulumi:pulumi:Stack",
				},
			},
			want: []*pkgresource.State{
				{
					URN:  "urn:pulumi:stack::project::t::b",
					Type: "pulumi:pulumi:Stack",
				},
				{
					URN:    "urn:pulumi:stack::project::t$u::c",
					Parent: "urn:pulumi:stack::project::t::b",
					Type:   "pulumi:pulumi:Stack",
				},
				{
					URN:    "urn:pulumi:stack::project::t$u$v::d",
					Parent: "urn:pulumi:stack::project::t$u::c",
					Type:   "pulumi:pulumi:Stack",
				},
			},
			results: []PruneResult{
				{
					OldURN: "urn:pulumi:stack::project::t$t::b",
					NewURN: "urn:pulumi:stack::project::t::b",
					RemovedDependencies: []pkgresource.StateDependency{
						{Type: pkgresource.ResourceParent, URN: "urn:pulumi:stack::project::t::a"},
					},
				},
				{
					OldURN: "urn:pulumi:stack::project::t$t$u::c",
					NewURN: "urn:pulumi:stack::project::t$u::c",
				},
				{
					OldURN: "urn:pulumi:stack::project::t$t$u$v::d",
					NewURN: "urn:pulumi:stack::project::t$u$v::d",
				},
			},
		},
		{
			name: "multiple rewrites and removals",
			given: []*pkgresource.State{
				{
					URN:    "urn:pulumi:stack::project::t$t::b",
					Parent: "urn:pulumi:stack::project::t::a",
					Type:   "pulumi:pulumi:Stack",
				},
				{
					URN:    "urn:pulumi:stack::project::t$t$u::c",
					Parent: "urn:pulumi:stack::project::t$t::b",
					Type:   "pulumi:pulumi:Stack",
				},
				{
					URN:          "urn:pulumi:stack::project::t::d",
					Dependencies: []resource.URN{"urn:pulumi:stack::project::t$t::b"},
					Type:         "pulumi:pulumi:Stack",
				},
				{
					URN:  "urn:pulumi:stack::project::t::e",
					Type: "pulumi:pulumi:Stack",
					PropertyDependencies: map[resource.PropertyKey][]resource.URN{
						"p": {"urn:pulumi:stack::project::t$t$u::c"},
						"q": {"urn:pulumi:stack::project::t::q"},
					},
					DeletedWith: "urn:pulumi:stack::project::t::d",
				},
				{
					URN:    "urn:pulumi:stack::project::t$t$u$v::f",
					Type:   "pulumi:pulumi:Stack",
					Parent: "urn:pulumi:stack::project::t$t$u::c",
					Dependencies: []resource.URN{
						"urn:pulumi:stack::project::t$t::b",
						"urn:pulumi:stack::project::t::q",
					},
				},
			},
			want: []*pkgresource.State{
				{
					URN:  "urn:pulumi:stack::project::t::b",
					Type: "pulumi:pulumi:Stack",
				},
				{
					URN:    "urn:pulumi:stack::project::t$u::c",
					Parent: "urn:pulumi:stack::project::t::b",
					Type:   "pulumi:pulumi:Stack",
				},
				{
					URN:          "urn:pulumi:stack::project::t::d",
					Dependencies: []resource.URN{"urn:pulumi:stack::project::t::b"},
					Type:         "pulumi:pulumi:Stack",
				},
				{
					URN: "urn:pulumi:stack::project::t::e",
					PropertyDependencies: map[resource.PropertyKey][]resource.URN{
						"p": {"urn:pulumi:stack::project::t$u::c"},
					},
					DeletedWith: "urn:pulumi:stack::project::t::d",
					Type:        "pulumi:pulumi:Stack",
				},
				{
					URN:          "urn:pulumi:stack::project::t$u$v::f",
					Parent:       "urn:pulumi:stack::project::t$u::c",
					Dependencies: []resource.URN{"urn:pulumi:stack::project::t::b"},
					Type:         "pulumi:pulumi:Stack",
				},
			},
			results: []PruneResult{
				{
					OldURN: "urn:pulumi:stack::project::t$t::b",
					NewURN: "urn:pulumi:stack::project::t::b",
					RemovedDependencies: []pkgresource.StateDependency{
						{Type: pkgresource.ResourceParent, URN: "urn:pulumi:stack::project::t::a"},
					},
				},
				{
					OldURN: "urn:pulumi:stack::project::t$t$u::c",
					NewURN: "urn:pulumi:stack::project::t$u::c",
				},
				{
					OldURN: "urn:pulumi:stack::project::t::e",
					NewURN: "urn:pulumi:stack::project::t::e",
					RemovedDependencies: []pkgresource.StateDependency{
						{
							Type: pkgresource.ResourcePropertyDependency,
							Key:  "q",
							URN:  "urn:pulumi:stack::project::t::q",
						},
					},
				},
				{
					OldURN: "urn:pulumi:stack::project::t$t$u$v::f",
					NewURN: "urn:pulumi:stack::project::t$u$v::f",
					RemovedDependencies: []pkgresource.StateDependency{
						{Type: pkgresource.ResourceDependency, URN: "urn:pulumi:stack::project::t::q"},
					},
				},
			},
		},
		{
			name: "duplicate URNs",
			given: []*pkgresource.State{
				{
					URN:    "urn:pulumi:stack::project::t$t::b",
					Parent: "urn:pulumi:stack::project::t::a",
					Type:   "pulumi:pulumi:Stack",
				},
				{
					URN:         "urn:pulumi:stack::project::t::c",
					DeletedWith: "urn:pulumi:stack::project::t$t::b",
					Type:        "pulumi:pulumi:Stack",
				},
				{
					URN:    "urn:pulumi:stack::project::t$t::b",
					Parent: "urn:pulumi:stack::project::t::a",
					Delete: true,
					Type:   "pulumi:pulumi:Stack",
				},
				{
					URN:    "urn:pulumi:stack::project::t$t$u::c",
					Parent: "urn:pulumi:stack::project::t$t::b",
					Delete: true,
					Type:   "pulumi:pulumi:Stack",
				},
			},
			want: []*pkgresource.State{
				{
					URN:  "urn:pulumi:stack::project::t::b",
					Type: "pulumi:pulumi:Stack",
				},
				{
					URN:         "urn:pulumi:stack::project::t::c",
					DeletedWith: "urn:pulumi:stack::project::t::b",
					Type:        "pulumi:pulumi:Stack",
				},
				{
					URN:    "urn:pulumi:stack::project::t::b",
					Delete: true,
					Type:   "pulumi:pulumi:Stack",
				},
				{
					URN:    "urn:pulumi:stack::project::t$u::c",
					Parent: "urn:pulumi:stack::project::t::b",
					Delete: true,
					Type:   "pulumi:pulumi:Stack",
				},
			},
			results: []PruneResult{
				{
					OldURN: "urn:pulumi:stack::project::t$t::b",
					NewURN: "urn:pulumi:stack::project::t::b",
					RemovedDependencies: []pkgresource.StateDependency{
						{Type: pkgresource.ResourceParent, URN: "urn:pulumi:stack::project::t::a"},
					},
				},
				{
					OldURN: "urn:pulumi:stack::project::t$t::b",
					NewURN: "urn:pulumi:stack::project::t::b",
					Delete: true,
					RemovedDependencies: []pkgresource.StateDependency{
						{Type: pkgresource.ResourceParent, URN: "urn:pulumi:stack::project::t::a"},
					},
				},
				{
					OldURN: "urn:pulumi:stack::project::t$t$u::c",
					NewURN: "urn:pulumi:stack::project::t$u::c",
					Delete: true,
				},
			},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			snap := &Snapshot{Resources: c.given}
			assert.Error(t, snap.VerifyIntegrity()) //nolint:forbidigo // pre-existing

			// Act.
			actual := snap.Prune()

			// Assert.
			assert.Equal(t, c.want, snap.Resources)
			sort.Slice(actual, func(i, j int) bool {
				return actual[i].NewURN < actual[j].NewURN
			})
			sort.Slice(c.results, func(i, j int) bool {
				return c.results[i].NewURN < c.results[j].NewURN
			})
			for i, res := range c.results {
				assert.Equal(t, res.Delete, actual[i].Delete)
				assert.Equal(t, res.NewURN, actual[i].NewURN)
				assert.Equal(t, res.OldURN, actual[i].OldURN)
				assert.ElementsMatch(t, res.RemovedDependencies, actual[i].RemovedDependencies)
			}
			require.NoError(t, snap.VerifyIntegrity())
		})
	}
}

func TestSnapshotToposort_PreservesValidSnapshots(t *testing.T) {
	t.Parallel()

	// Arrange.
	cases := []struct {
		name  string
		given []*pkgresource.State
	}{
		{
			name:  "empty",
			given: []*pkgresource.State{},
		},
		{
			name: "a single resource",
			given: []*pkgresource.State{
				{URN: "urn:pulumi:stack::project::t::a", Type: "pulumi:pulumi:Stack"},
			},
		},
		{
			name: "two unrelated resources",
			given: []*pkgresource.State{
				{URN: "urn:pulumi:stack::project::t::a", Type: "pulumi:pulumi:Stack"},
				{URN: "urn:pulumi:stack::project::t::b", Type: "pulumi:pulumi:Stack"},
			},
		},
		{
			name: "two resources with a valid provider dependency",
			given: []*pkgresource.State{
				{
					Type:   "pulumi:providers:p",
					URN:    "urn:pulumi:stack::project::pulumi:providers:p::a",
					ID:     "id",
					Custom: true,
				},
				{
					URN:      "urn:pulumi:stack::project::t::b",
					Provider: "urn:pulumi:stack::project::pulumi:providers:p::a::id",
					Type:     "pulumi:pulumi:Stack",
				},
			},
		},
		{
			name: "two resources with a valid parent-child relationship",
			given: []*pkgresource.State{
				{URN: "urn:pulumi:stack::project::t::a", Type: "pulumi:pulumi:Stack"},
				{URN: "urn:pulumi:stack::project::t$t::b", Parent: "urn:pulumi:stack::project::t::a", Type: "pulumi:pulumi:Stack"},
			},
		},
		{
			name: "two resources with a valid dependency",
			given: []*pkgresource.State{
				{
					URN:    "urn:pulumi:stack::project::pulumi:providers:t::a",
					Type:   "pulumi:providers:p",
					Custom: true,
				},
				{
					URN:          "urn:pulumi:stack::project::pulumi:providers:t::b",
					Dependencies: []resource.URN{"urn:pulumi:stack::project::pulumi:providers:t::a"},
					Type:         "pulumi:providers:t",
					Custom:       true,
				},
			},
		},
		{
			name: "two resources with a valid property dependency",
			given: []*pkgresource.State{
				{URN: "urn:pulumi:stack::project::t::a", Type: "pulumi:pulumi:Stack"},
				{
					URN: "urn:pulumi:stack::project::t::b",
					PropertyDependencies: map[resource.PropertyKey][]resource.URN{
						"p": {"urn:pulumi:stack::project::t::a"},
					},
					Type: "pulumi:pulumi:Stack",
				},
			},
		},
		{
			name: "two resources with a valid deleted-with relationship",
			given: []*pkgresource.State{
				{URN: "urn:pulumi:stack::project::t::a", Type: "pulumi:pulumi:Stack"},
				{
					URN:         "urn:pulumi:stack::project::t::b",
					DeletedWith: "urn:pulumi:stack::project::t::a",
					Type:        "pulumi:pulumi:Stack",
				},
			},
		},
		{
			name: "duplicate URNs due to deleted/non-deleted",
			given: []*pkgresource.State{
				{URN: "urn:pulumi:stack::project::t::a", Type: "pulumi:pulumi:Stack"},
				{
					URN:          "urn:pulumi:stack::project::t::b",
					Dependencies: []resource.URN{"urn:pulumi:stack::project::t::a"},
					Type:         "pulumi:pulumi:Stack",
				},
				{
					URN:    "urn:pulumi:stack::project::t::a",
					Delete: true,
					Type:   "pulumi:pulumi:Stack",
				},
				{
					URN:          "urn:pulumi:stack::project::t::b",
					Delete:       true,
					Dependencies: []resource.URN{"urn:pulumi:stack::project::t::a"},
					Type:         "pulumi:pulumi:Stack",
				},
			},
		},
		{
			name: "duplicate URNs due to deleted/non-deleted (false cycle)",
			given: []*pkgresource.State{
				{URN: "urn:pulumi:stack::project::t::a", Type: "pulumi:pulumi:Stack"},
				{
					URN:          "urn:pulumi:stack::project::t::b",
					Dependencies: []resource.URN{"urn:pulumi:stack::project::t::a"},
					Type:         "pulumi:pulumi:Stack",
				},
				{
					URN:          "urn:pulumi:stack::project::t::a",
					Delete:       true,
					Dependencies: []resource.URN{"urn:pulumi:stack::project::t::b"},
					Type:         "pulumi:pulumi:Stack",
				},
			},
		},
		{
			name: "multiple duplicate URNs due to multiple deleted",
			given: []*pkgresource.State{
				{URN: "urn:pulumi:stack::project::t::a", Type: "pulumi:pulumi:Stack"},
				{
					URN:          "urn:pulumi:stack::project::t::b",
					Dependencies: []resource.URN{"urn:pulumi:stack::project::t::a"},
					Type:         "pulumi:pulumi:Stack",
				},
				{
					URN:          "urn:pulumi:stack::project::t::a",
					Delete:       true,
					Dependencies: []resource.URN{"urn:pulumi:stack::project::t::b"},
					Type:         "pulumi:pulumi:Stack",
				},
				{
					URN:          "urn:pulumi:stack::project::t::c",
					Dependencies: []resource.URN{"urn:pulumi:stack::project::t::a"},
					Delete:       true,
					Type:         "pulumi:pulumi:Stack",
				},
				{
					URN:          "urn:pulumi:stack::project::t::a",
					Delete:       true,
					Dependencies: []resource.URN{"urn:pulumi:stack::project::t::b"},
					Type:         "pulumi:pulumi:Stack",
				},
			},
		},
		{
			name: "multiple sets of dependent resources",
			given: []*pkgresource.State{
				{URN: "urn:pulumi:stack::project::t::a", Type: "pulumi:pulumi:Stack"},
				{
					URN:          "urn:pulumi:stack::project::t::b",
					Dependencies: []resource.URN{"urn:pulumi:stack::project::t::a"},
					Type:         "pulumi:pulumi:Stack",
				},
				{
					URN:          "urn:pulumi:stack::project::t::c",
					Dependencies: []resource.URN{"urn:pulumi:stack::project::t::a"},
					Type:         "pulumi:pulumi:Stack",
				},
				{
					URN: "urn:pulumi:stack::project::t::d",
					PropertyDependencies: map[resource.PropertyKey][]resource.URN{
						"pa": {"urn:pulumi:stack::project::t::a"},
						"pb": {"urn:pulumi:stack::project::t::b"},
					},
					Type: "pulumi:pulumi:Stack",
				},
				{
					URN: "urn:pulumi:stack::project::t::e",
					Dependencies: []resource.URN{
						"urn:pulumi:stack::project::t::c",
						"urn:pulumi:stack::project::t::d",
					},
					Type: "pulumi:pulumi:Stack",
				},
				{
					URN:  "urn:pulumi:stack::project::t::f",
					Type: "pulumi:pulumi:Stack",
				},
				{
					URN:         "urn:pulumi:stack::project::t::g",
					DeletedWith: "urn:pulumi:stack::project::t::f",
					Type:        "pulumi:pulumi:Stack",
				},
			},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			snap := &Snapshot{Resources: c.given}
			require.NoError(t, snap.VerifyIntegrity())

			// Act.
			err := snap.Toposort()

			// Assert.
			require.NoError(t, err)
			require.NoError(t, snap.VerifyIntegrity())
		})
	}
}

func TestSnapshotToposort_FixesOrderInvalidSnapshots(t *testing.T) {
	t.Parallel()

	// Arrange.
	cases := []struct {
		name  string
		given []*pkgresource.State
	}{
		{
			name: "two resources with an out-of-order provider dependency",
			given: []*pkgresource.State{
				{
					URN:      "urn:pulumi:stack::project::t::b",
					Type:     "pulumi:pulumi:Stack",
					Provider: "urn:pulumi:stack::project::pulumi:providers:p::a::id",
				},
				{
					Type:   "pulumi:providers:p",
					URN:    "urn:pulumi:stack::project::pulumi:providers:p::a",
					ID:     "id",
					Custom: true,
				},
			},
		},
		{
			name: "two resources with an out-of-order parent-child relationship",
			given: []*pkgresource.State{
				{URN: "urn:pulumi:stack::project::t$t::b", Parent: "urn:pulumi:stack::project::t::a", Type: "pulumi:pulumi:Stack"},
				{URN: "urn:pulumi:stack::project::t::a", Type: "pulumi:pulumi:Stack"},
			},
		},
		{
			name: "two resources with an out-of-order dependency",
			given: []*pkgresource.State{
				{
					URN:          "urn:pulumi:stack::project::t::b",
					Dependencies: []resource.URN{"urn:pulumi:stack::project::t::a"},
					Type:         "pulumi:pulumi:Stack",
				},
				{URN: "urn:pulumi:stack::project::t::a", Type: "pulumi:pulumi:Stack"},
			},
		},
		{
			name: "two resources with an out-of-order property dependency",
			given: []*pkgresource.State{
				{
					URN:  "urn:pulumi:stack::project::t::b",
					Type: "pulumi:pulumi:Stack",
					PropertyDependencies: map[resource.PropertyKey][]resource.URN{
						"p": {"urn:pulumi:stack::project::t::a"},
					},
				},
				{URN: "urn:pulumi:stack::project::t::a", Type: "pulumi:pulumi:Stack"},
			},
		},
		{
			name: "two resources with an out-of-order deleted-with relationship",
			given: []*pkgresource.State{
				{
					URN:         "urn:pulumi:stack::project::t::b",
					Type:        "pulumi:pulumi:Stack",
					DeletedWith: "urn:pulumi:stack::project::t::a",
				},
				{URN: "urn:pulumi:stack::project::t::a", Type: "pulumi:pulumi:Stack"},
			},
		},
		{
			name: "duplicate URNs due to deleted/non-deleted",
			given: []*pkgresource.State{
				{
					URN:          "urn:pulumi:stack::project::t::b",
					Type:         "pulumi:pulumi:Stack",
					Dependencies: []resource.URN{"urn:pulumi:stack::project::t::a"},
				},
				{URN: "urn:pulumi:stack::project::t::a", Type: "pulumi:pulumi:Stack"},
				{
					URN:          "urn:pulumi:stack::project::t::b",
					Type:         "pulumi:pulumi:Stack",
					Delete:       true,
					Dependencies: []resource.URN{"urn:pulumi:stack::project::t::a"},
				},
				{
					URN:    "urn:pulumi:stack::project::t::a",
					Type:   "pulumi:pulumi:Stack",
					Delete: true,
				},
			},
		},
		{
			name: "duplicate URNs due to deleted/non-deleted (false cycle)",
			given: []*pkgresource.State{
				{
					URN:          "urn:pulumi:stack::project::t::b",
					Type:         "pulumi:pulumi:Stack",
					Dependencies: []resource.URN{"urn:pulumi:stack::project::t::a"},
				},
				{URN: "urn:pulumi:stack::project::t::a", Type: "pulumi:pulumi:Stack"},
				{
					URN:          "urn:pulumi:stack::project::t::a",
					Type:         "pulumi:pulumi:Stack",
					Delete:       true,
					Dependencies: []resource.URN{"urn:pulumi:stack::project::t::b"},
				},
			},
		},
		{
			name: "multiple duplicate URNs due to multiple deleted",
			given: []*pkgresource.State{
				{
					URN:          "urn:pulumi:stack::project::t::b",
					Type:         "pulumi:pulumi:Stack",
					Dependencies: []resource.URN{"urn:pulumi:stack::project::t::a"},
				},
				{URN: "urn:pulumi:stack::project::t::a", Type: "pulumi:pulumi:Stack"},
				{
					URN:          "urn:pulumi:stack::project::t::c",
					Type:         "pulumi:pulumi:Stack",
					Dependencies: []resource.URN{"urn:pulumi:stack::project::t::a"},
					Delete:       true,
				},
				{
					URN:          "urn:pulumi:stack::project::t::a",
					Type:         "pulumi:pulumi:Stack",
					Delete:       true,
					Dependencies: []resource.URN{"urn:pulumi:stack::project::t::d"},
				},
				{
					URN:          "urn:pulumi:stack::project::t::a",
					Type:         "pulumi:pulumi:Stack",
					Delete:       true,
					Dependencies: []resource.URN{"urn:pulumi:stack::project::t::b"},
				},
				{
					URN:    "urn:pulumi:stack::project::t::d",
					Type:   "pulumi:pulumi:Stack",
					Delete: true,
				},
			},
		},
		{
			name: "multiple sets of out-of-order dependent resources",
			given: []*pkgresource.State{
				{
					URN:          "urn:pulumi:stack::project::t::c",
					Type:         "pulumi:pulumi:Stack",
					Dependencies: []resource.URN{"urn:pulumi:stack::project::t::a"},
				},
				{URN: "urn:pulumi:stack::project::t::a", Type: "pulumi:pulumi:Stack"},
				{
					URN:  "urn:pulumi:stack::project::t::e",
					Type: "pulumi:pulumi:Stack",
					Dependencies: []resource.URN{
						"urn:pulumi:stack::project::t::c",
						"urn:pulumi:stack::project::t::d",
					},
				},
				{
					URN:          "urn:pulumi:stack::project::t::b",
					Type:         "pulumi:pulumi:Stack",
					Dependencies: []resource.URN{"urn:pulumi:stack::project::t::a"},
				},
				{
					URN:  "urn:pulumi:stack::project::t::d",
					Type: "pulumi:pulumi:Stack",
					PropertyDependencies: map[resource.PropertyKey][]resource.URN{
						"pa": {"urn:pulumi:stack::project::t::a"},
						"pb": {"urn:pulumi:stack::project::t::b"},
					},
				},
				{
					URN:         "urn:pulumi:stack::project::t::g",
					Type:        "pulumi:pulumi:Stack",
					DeletedWith: "urn:pulumi:stack::project::t::f",
				},
				{
					URN:  "urn:pulumi:stack::project::t::f",
					Type: "pulumi:pulumi:Stack",
				},
			},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			snap := &Snapshot{Resources: c.given}
			assert.Error(t, snap.VerifyIntegrity()) //nolint:forbidigo // pre-existing

			// Act.
			err := snap.Toposort()

			// Assert.
			require.NoError(t, err)
			require.NoError(t, snap.VerifyIntegrity())
		})
	}
}

func TestSnapshotToposort_DetectsCycles(t *testing.T) {
	t.Parallel()

	// Arrange.
	cases := []struct {
		name  string
		given []*pkgresource.State
	}{
		{
			name: "direct cycle",
			given: []*pkgresource.State{
				{
					URN:      "urn:pulumi:stack::project::t::b",
					Provider: "urn:pulumi:stack::project::pulumi:providers:p::a::id",
					Type:     "pulumi:pulumi:Stack",
				},
				{
					Type:         "pulumi:providers:p",
					URN:          "urn:pulumi:stack::project::pulumi:providers:p::a",
					ID:           "id",
					Dependencies: []resource.URN{"urn:pulumi:stack::project::t::b"},
				},
			},
		},
		{
			name: "long-chain cycle",
			given: []*pkgresource.State{
				{
					URN:    "urn:pulumi:stack::project::t$t::b",
					Parent: "urn:pulumi:stack::project::t::a",
					Type:   "pulumi:pulumi:Stack",
				},
				{
					URN:          "urn:pulumi:stack::project::t::a",
					Dependencies: []resource.URN{"urn:pulumi:stack::project::t::c"},
					Type:         "pulumi:pulumi:Stack",
				},
				{
					URN:         "urn:pulumi:stack::project::t::c",
					DeletedWith: "urn:pulumi:stack::project::t$t::b",
					Type:        "pulumi:pulumi:Stack",
				},
			},
		},
		{
			name: "two cycles",
			given: []*pkgresource.State{
				{
					URN:          "urn:pulumi:stack::project::t::b",
					Dependencies: []resource.URN{"urn:pulumi:stack::project::t::a"},
					Type:         "pulumi:pulumi:Stack",
				},
				{
					URN:         "urn:pulumi:stack::project::t::a",
					DeletedWith: "urn:pulumi:stack::project::t::b",
					Type:        "pulumi:pulumi:Stack",
				},
				{
					URN: "urn:pulumi:stack::project::t::d",
					PropertyDependencies: map[resource.PropertyKey][]resource.URN{
						"pc": {"urn:pulumi:stack::project::t::c"},
					},
					Type: "pulumi:pulumi:Stack",
				},
				{
					URN:          "urn:pulumi:stack::project::t::c",
					Dependencies: []resource.URN{"urn:pulumi:stack::project::t::d"},
					Type:         "pulumi:pulumi:Stack",
				},
			},
		},
		{
			name: "self reference",
			given: []*pkgresource.State{
				{
					URN: "urn:pulumi:stack::project::t::a",
					PropertyDependencies: map[resource.PropertyKey][]resource.URN{
						"p": {"urn:pulumi:stack::project::t::a"},
					},
					Type: "pulumi:pulumi:Stack",
				},
			},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			snap := &Snapshot{Resources: c.given}

			// Act.
			err := snap.Toposort()

			// Assert.
			assert.ErrorContains(t, err, "snapshot has cyclic dependencies")
		})
	}
}

// TestSnapshotVerifyIntegrity_SnippetReferencesNeedNotExist checks that snippet references are not
// snapshot integrity constraints. A referenced resource may be absent after a targeted delete and
// recreated by a later update.
func TestSnapshotVerifyIntegrity_SnippetReferencesNeedNotExist(t *testing.T) {
	t.Parallel()

	missing := resource.NewURN("stack", "project", "", "pkgA:index:res", "missing")
	snap := &Snapshot{
		Snippets: []resource.Snippet{
			{
				UUID: "e970a91d-4f4c-5793-8d27-dd27a0d96cf7",
				Name: "consumer",
				Type: "pkgA:index:res",
				Code: `propA = missing.id`,
				References: map[string]string{
					"missing": string(missing),
				},
			},
		},
	}

	require.NoError(t, snap.VerifyIntegrity())
}

func TestSnapshotVerifyIntegrity_SnippetUUID(t *testing.T) {
	t.Parallel()

	t.Run("missing", func(t *testing.T) {
		t.Parallel()

		snap := &Snapshot{
			Snippets: []resource.Snippet{
				{
					Name: "consumer",
					Type: "pkgA:index:res",
					Code: `propA = true`,
				},
			},
		}

		require.ErrorContains(t, snap.VerifyIntegrity(), "snippet at index 0 missing required 'uuid' field")
	})

	t.Run("duplicate", func(t *testing.T) {
		t.Parallel()

		snap := &Snapshot{
			Snippets: []resource.Snippet{
				{
					UUID: "e970a91d-4f4c-5793-8d27-dd27a0d96cf7",
					Name: "consumer-a",
					Type: "pkgA:index:res",
					Code: `propA = true`,
				},
				{
					UUID: "e970a91d-4f4c-5793-8d27-dd27a0d96cf7",
					Name: "consumer-b",
					Type: "pkgA:index:res",
					Code: `propA = false`,
				},
			},
		}

		require.ErrorContains(t, snap.VerifyIntegrity(),
			`duplicate snippet uuid "e970a91d-4f4c-5793-8d27-dd27a0d96cf7" at indexes 0 and 1`)
	})
}

func TestSnapshotToposort_IsDeterministic(t *testing.T) {
	t.Parallel()

	for range 20 {
		snap := &Snapshot{Resources: []*pkgresource.State{
			{
				URN:  "urn:pulumi:stack::project::t::dependent",
				Type: "pulumi:pulumi:Stack",
				Dependencies: []resource.URN{
					"urn:pulumi:stack::project::t::c",
					"urn:pulumi:stack::project::t::b",
					"urn:pulumi:stack::project::t::a",
				},
			},
			{URN: "urn:pulumi:stack::project::t::a", Type: "pulumi:pulumi:Stack"},
			{URN: "urn:pulumi:stack::project::t::b", Type: "pulumi:pulumi:Stack"},
			{URN: "urn:pulumi:stack::project::t::c", Type: "pulumi:pulumi:Stack"},
		}}

		require.NoError(t, snap.Toposort())

		urns := make([]resource.URN, len(snap.Resources))
		for i, res := range snap.Resources {
			urns[i] = res.URN
		}
		require.Equal(t, []resource.URN{
			"urn:pulumi:stack::project::t::a",
			"urn:pulumi:stack::project::t::b",
			"urn:pulumi:stack::project::t::c",
			"urn:pulumi:stack::project::t::dependent",
		}, urns)
	}
}
