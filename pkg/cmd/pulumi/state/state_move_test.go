// Copyright 2016, Pulumi Corporation.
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

package state

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	pkgresource "github.com/pulumi/pulumi/pkg/v3/resource"

	"github.com/pulumi/pulumi/pkg/v3/backend"
	"github.com/pulumi/pulumi/pkg/v3/backend/diy"
	"github.com/pulumi/pulumi/pkg/v3/resource/deploy"
	"github.com/pulumi/pulumi/pkg/v3/resource/stack"
	"github.com/pulumi/pulumi/pkg/v3/secrets"
	"github.com/pulumi/pulumi/pkg/v3/secrets/b64"
	"github.com/pulumi/pulumi/pkg/v3/secrets/passphrase"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag/colors"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource/urn"
	"github.com/pulumi/pulumi/sdk/v3/go/common/testing/diagtest"
	"github.com/pulumi/pulumi/sdk/v3/go/common/tokens"
	"github.com/pulumi/pulumi/sdk/v3/go/property"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func createStackWithResources(
	t *testing.T, b diy.Backend, stackName string, resources []*pkgresource.State,
) backend.Stack {
	return createStackWithSecretsManager(t, b, stackName, b64.NewBase64SecretsManager(), resources)
}

func createStackWithSecretsManager(
	t *testing.T, b diy.Backend, stackName string, sm secrets.Manager, resources []*pkgresource.State,
) backend.Stack {
	snap := deploy.NewSnapshot(deploy.Manifest{}, sm, resources, nil, deploy.SnapshotMetadata{}, nil, nil)
	ctx := t.Context()

	udep, err := stack.SerializeUntypedDeployment(ctx, snap, nil /*opts*/)
	require.NoError(t, err)

	ref, err := b.ParseStackReference(stackName)
	require.NoError(t, err)

	s, err := b.CreateStack(ctx, ref, "", nil, nil)
	require.NoError(t, err)

	err = b.ImportDeployment(ctx, s, udep)
	require.NoError(t, err)

	return s
}

type MoveOptions struct {
	IncludeParents bool
	NewParent      urn.URN
	Force          bool
	Excludes       []string
}

func runMove(
	t *testing.T, sourceResources []*pkgresource.State, args []string,
) (*deploy.Snapshot, *deploy.Snapshot, bytes.Buffer) {
	return runMoveWithOptions(t, sourceResources, args, &MoveOptions{})
}

func runMoveWithOptions(
	t *testing.T, sourceResources []*pkgresource.State, args []string, options *MoveOptions,
) (*deploy.Snapshot, *deploy.Snapshot, bytes.Buffer) {
	return runMoveWithOptionsAndDestResources(t, sourceResources, []*pkgresource.State{}, args, options)
}

func runMoveWithDestResources(
	t *testing.T, sourceResources, destResources []*pkgresource.State, args []string,
) (*deploy.Snapshot, *deploy.Snapshot, bytes.Buffer) {
	return runMoveWithOptionsAndDestResources(t, sourceResources, destResources, args, &MoveOptions{})
}

func runMoveWithOptionsAndDestResources(
	t *testing.T, sourceResources, destResources []*pkgresource.State, args []string, options *MoveOptions,
) (*deploy.Snapshot, *deploy.Snapshot, bytes.Buffer) {
	ctx := t.Context()
	tmpDir := t.TempDir()

	b, err := diy.New(ctx, diagtest.LogSink(t), "file://"+filepath.ToSlash(tmpDir), nil)
	require.NoError(t, err)

	sourceStackName := "organization/test/sourceStack"
	sourceStack := createStackWithResources(t, b, sourceStackName, sourceResources)

	destStackName := "organization/test/destStack"
	destStack := createStackWithResources(t, b, destStackName, destResources)

	mp := &secrets.MockProvider{}
	mp = mp.Add("b64", func(_ json.RawMessage) (secrets.Manager, error) {
		return b64.NewBase64SecretsManager(), nil
	})

	var stdout bytes.Buffer

	stateMoveCmd := stateMoveCmd{
		Yes:            true,
		Stdout:         &stdout,
		Colorizer:      colors.Never,
		IncludeParents: options.IncludeParents,
		NewParent:      options.NewParent,
		Force:          options.Force,
		Excludes:       options.Excludes,
	}
	err = stateMoveCmd.Run(ctx, sourceStack, destStack, args, mp, mp)
	require.NoError(t, err)

	sourceSnapshot, err := sourceStack.Snapshot(ctx, mp)
	require.NoError(t, err)

	destSnapshot, err := destStack.Snapshot(ctx, mp)
	require.NoError(t, err)

	return sourceSnapshot, destSnapshot, stdout
}

func TestMoveLeafResource(t *testing.T) {
	t.Parallel()

	providerURN := resource.NewURN("sourceStack", "test", "", "pulumi:providers:a", "default_1_0_0")
	sourceResources := []*pkgresource.State{
		{
			URN:    providerURN,
			Type:   "pulumi:providers:a::default_1_0_0",
			ID:     "provider_id",
			Custom: true,
		},
		{
			URN:      resource.NewURN("sourceStack", "test", "", "a:b:c", "name"),
			Type:     "a:b:c",
			Provider: string(providerURN) + "::provider_id",
		},
	}

	sourceSnapshot, destSnapshot, stdout := runMove(t, sourceResources, []string{string(sourceResources[1].URN)})

	//nolint:lll
	expectedStdout := `Planning to move the following resources from organization/test/sourceStack to organization/test/destStack:

  - urn:pulumi:sourceStack::test::a:b:c::name

Successfully moved resources from organization/test/sourceStack to organization/test/destStack
`
	assert.Equal(t, expectedStdout, stdout.String())

	require.Len(t, sourceSnapshot.Resources, 1) // Only the provider should remain in the source stack

	require.Len(t, destSnapshot.Resources, 3) // We expect the root stack, the provider, and the moved resource
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::pulumi:pulumi:Stack::test-destStack"),
		destSnapshot.Resources[0].URN)
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::pulumi:providers:a::default_1_0_0"),
		destSnapshot.Resources[1].URN)
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::a:b:c::name"),
		destSnapshot.Resources[2].URN)
	assert.Equal(t, "urn:pulumi:destStack::test::pulumi:providers:a::default_1_0_0::provider_id",
		destSnapshot.Resources[2].Provider)
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::pulumi:pulumi:Stack::test-destStack"),
		destSnapshot.Resources[2].Parent)
}

func TestChildrenAreBeingMoved(t *testing.T) {
	t.Parallel()

	providerURN := resource.NewURN("sourceStack", "test", "", "pulumi:providers:a", "default_1_0_0")
	sourceResources := []*pkgresource.State{
		{
			URN:    providerURN,
			Type:   "pulumi:providers:a::default_1_0_0",
			ID:     "provider_id",
			Custom: true,
		},
		{
			URN:      resource.NewURN("sourceStack", "test", "", "a:b:c", "name"),
			Type:     "a:b:c",
			Provider: string(providerURN) + "::provider_id",
		},
		{
			URN:      resource.NewURN("sourceStack", "test", "a:b:c", "a:b:c", "name2"),
			Type:     "a:b:c",
			Provider: string(providerURN) + "::provider_id",
			Parent:   resource.NewURN("sourceStack", "test", "", "a:b:c", "name"),
		},
	}

	sourceSnapshot, destSnapshot, stdout := runMove(t, sourceResources, []string{string(sourceResources[1].URN)})

	assert.Contains(t, stdout.String(),
		"Planning to move the following resources from organization/test/sourceStack to organization/test/destStack:\n\n"+
			"  - urn:pulumi:sourceStack::test::a:b:c::name\n"+
			"  - urn:pulumi:sourceStack::test::a:b:c$a:b:c::name2")

	require.Len(t, sourceSnapshot.Resources, 1) // Only the provider should remain in the source stack

	require.Len(t, destSnapshot.Resources, 4) // We expect the root stack, the provider, and the moved resources
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::pulumi:pulumi:Stack::test-destStack"),
		destSnapshot.Resources[0].URN)
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::pulumi:providers:a::default_1_0_0"),
		destSnapshot.Resources[1].URN)
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::a:b:c::name"),
		destSnapshot.Resources[2].URN)
	assert.Equal(t, "urn:pulumi:destStack::test::pulumi:providers:a::default_1_0_0::provider_id",
		destSnapshot.Resources[2].Provider)
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::pulumi:pulumi:Stack::test-destStack"),
		destSnapshot.Resources[2].Parent)
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::a:b:c$a:b:c::name2"),
		destSnapshot.Resources[3].URN)
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::a:b:c::name"),
		destSnapshot.Resources[3].Parent)
}

// TestMoveChildWithoutParentIsOrphaned documents the baseline behaviour for
// https://github.com/pulumi/pulumi-service/issues/46883: moving a child
// resource without its source parent reparents the child to the destination's
// root stack. --parent lets users override this (see TestMoveWithNewParent).
func TestMoveChildWithoutParentIsOrphaned(t *testing.T) {
	t.Parallel()

	providerURN := resource.NewURN("sourceStack", "test", "", "pulumi:providers:a", "default_1_0_0")
	parentURN := resource.NewURN("sourceStack", "test", "", "a:b:c", "name")
	childURN := resource.NewURN("sourceStack", "test", "a:b:c", "a:b:c", "name2")
	sourceResources := []*pkgresource.State{
		{
			URN:    providerURN,
			Type:   "pulumi:providers:a::default_1_0_0",
			ID:     "provider_id",
			Custom: true,
		},
		{
			URN:      parentURN,
			Type:     "a:b:c",
			Provider: string(providerURN) + "::provider_id",
		},
		{
			URN:      childURN,
			Type:     "a:b:c",
			Provider: string(providerURN) + "::provider_id",
			Parent:   parentURN,
		},
	}

	sourceSnapshot, destSnapshot, _ := runMove(t, sourceResources, []string{string(childURN)})

	require.Len(t, sourceSnapshot.Resources, 2)
	assert.Equal(t, parentURN, sourceSnapshot.Resources[1].URN)

	require.Len(t, destSnapshot.Resources, 3)
	assert.Equal(t,
		urn.URN("urn:pulumi:destStack::test::pulumi:pulumi:Stack::test-destStack"),
		destSnapshot.Resources[2].Parent)
}

// TestMoveWithNewParent verifies --parent reparents a moved resource under a
// resource that already exists in the destination stack, and the moved
// resource's URN nests under the new parent's type path.
func TestMoveWithNewParent(t *testing.T) {
	t.Parallel()

	providerURN := resource.NewURN("sourceStack", "test", "", "pulumi:providers:a", "default_1_0_0")
	sourceChildURN := resource.NewURN("sourceStack", "test", "", "a:b:c", "child")
	sourceResources := []*pkgresource.State{
		{
			URN:    providerURN,
			Type:   "pulumi:providers:a::default_1_0_0",
			ID:     "provider_id",
			Custom: true,
		},
		{
			URN:      sourceChildURN,
			Type:     "a:b:c",
			Provider: string(providerURN) + "::provider_id",
		},
	}

	destParentURN := resource.NewURN("destStack", "test", "", "a:b:component", "destParent")
	destResources := []*pkgresource.State{
		{URN: destParentURN, Type: "a:b:component"},
	}

	_, destSnapshot, _ := runMoveWithOptionsAndDestResources(
		t, sourceResources, destResources,
		[]string{string(sourceChildURN)},
		&MoveOptions{NewParent: destParentURN})

	// Dest should contain: root stack, destParent, copied provider, moved child.
	require.Len(t, destSnapshot.Resources, 4)

	var moved *pkgresource.State
	for _, r := range destSnapshot.Resources {
		if r.URN.Name() == "child" {
			moved = r
		}
	}
	require.NotNil(t, moved, "moved resource not found in destination snapshot")

	assert.Equal(t, destParentURN, moved.Parent)
	assert.Equal(t,
		urn.URN("urn:pulumi:destStack::test::a:b:component$a:b:c::child"),
		moved.URN)
}

// TestMoveWithNewParentPreservesSubtree verifies that moving a parent and its
// children with --parent reparents the top of the moved subtree under the
// specified dest parent while keeping internal parent-child relationships of
// the subtree intact.
func TestMoveWithNewParentPreservesSubtree(t *testing.T) {
	t.Parallel()

	providerURN := resource.NewURN("sourceStack", "test", "", "pulumi:providers:a", "default_1_0_0")
	srcParentURN := resource.NewURN("sourceStack", "test", "", "a:b:c", "parent")
	srcChildURN := resource.NewURN("sourceStack", "test", "a:b:c", "a:b:c", "child")
	sourceResources := []*pkgresource.State{
		{
			URN:    providerURN,
			Type:   "pulumi:providers:a::default_1_0_0",
			ID:     "provider_id",
			Custom: true,
		},
		{
			URN:      srcParentURN,
			Type:     "a:b:c",
			Provider: string(providerURN) + "::provider_id",
		},
		{
			URN:      srcChildURN,
			Type:     "a:b:c",
			Provider: string(providerURN) + "::provider_id",
			Parent:   srcParentURN,
		},
	}

	destComponentURN := resource.NewURN("destStack", "test", "", "a:b:component", "host")
	destResources := []*pkgresource.State{
		{URN: destComponentURN, Type: "a:b:component"},
	}

	_, destSnapshot, _ := runMoveWithOptionsAndDestResources(
		t, sourceResources, destResources,
		[]string{string(srcParentURN)},
		&MoveOptions{NewParent: destComponentURN})

	// root stack, destComponent, copied provider, moved parent, moved child.
	require.Len(t, destSnapshot.Resources, 5)

	movedParentURN := urn.URN("urn:pulumi:destStack::test::a:b:component$a:b:c::parent")
	movedChildURN := urn.URN("urn:pulumi:destStack::test::a:b:component$a:b:c$a:b:c::child")

	var movedParent, movedChild *pkgresource.State
	for _, r := range destSnapshot.Resources {
		switch r.URN {
		case movedParentURN:
			movedParent = r
		case movedChildURN:
			movedChild = r
		}
	}
	require.NotNil(t, movedParent)
	require.NotNil(t, movedChild)

	assert.Equal(t, destComponentURN, movedParent.Parent)
	assert.Equal(t, movedParentURN, movedChild.Parent)
}

// TestMoveWithNewParentNotInDest errors when --parent names a URN not present
// in the destination stack.
func TestMoveWithNewParentNotInDest(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	tmpDir := t.TempDir()
	b, err := diy.New(ctx, diagtest.LogSink(t), "file://"+filepath.ToSlash(tmpDir), nil)
	require.NoError(t, err)

	providerURN := resource.NewURN("sourceStack", "test", "", "pulumi:providers:a", "default_1_0_0")
	childURN := resource.NewURN("sourceStack", "test", "", "a:b:c", "child")
	sourceResources := []*pkgresource.State{
		{
			URN: providerURN, Type: "pulumi:providers:a::default_1_0_0",
			ID: "provider_id", Custom: true,
		},
		{URN: childURN, Type: "a:b:c", Provider: string(providerURN) + "::provider_id"},
	}

	sourceStack := createStackWithResources(t, b, "organization/test/sourceStack", sourceResources)
	destStack := createStackWithResources(t, b, "organization/test/destStack", nil)

	mp := (&secrets.MockProvider{}).Add("b64", func(_ json.RawMessage) (secrets.Manager, error) {
		return b64.NewBase64SecretsManager(), nil
	})

	cmd := stateMoveCmd{
		Yes: true, Stdout: new(bytes.Buffer), Colorizer: colors.Never,
		NewParent: resource.NewURN("destStack", "test", "", "a:b:component", "missing"),
	}
	err = cmd.Run(ctx, sourceStack, destStack, []string{string(childURN)}, mp, mp)
	require.ErrorContains(t, err, "not found in destination stack")
}

func TestMoveResourceWithDependencies(t *testing.T) {
	t.Parallel()

	providerURN := resource.NewURN("sourceStack", "test", "", "pulumi:providers:a", "default_1_0_0")
	resToMoveURN := resource.NewURN("sourceStack", "test", "", "a:b:c", "resToMove")
	remainingDepURN := resource.NewURN("sourceStack", "test", "", "a:b:c", "remainingDep")
	depsURN := resource.NewURN("sourceStack", "test", "", "a:b:c", "deps")
	deletedWithURN := resource.NewURN("sourceStack", "test", "", "a:b:c", "deletedWith")
	propDepsURN := resource.NewURN("sourceStack", "test", "", "a:b:c", "propDeps")
	movedChildURN := resource.NewURN("sourceStack", "test", "a:b:c", "a:b:c", "movedChildURN")
	dependsOnMovedChildURN := resource.NewURN("sourceStack", "test", "a:b:c", "a:b:c", "dependsOnMovedChildURN")
	sourceResources := []*pkgresource.State{
		{
			URN:    providerURN,
			Type:   "pulumi:providers:a::default_1_0_0",
			ID:     "provider_id",
			Custom: true,
		},
		{
			URN:      remainingDepURN,
			Type:     "a:b:c",
			Provider: string(providerURN) + "::provider_id",
		},
		{
			URN:          resToMoveURN,
			Type:         "a:b:c",
			Provider:     string(providerURN) + "::provider_id",
			Dependencies: []resource.URN{remainingDepURN},
		},
		{
			URN:      movedChildURN,
			Type:     "a:b:c",
			Provider: string(providerURN) + "::provider_id",
			Parent:   resToMoveURN,
		},
		{
			URN:          dependsOnMovedChildURN,
			Type:         "a:b:c",
			Provider:     string(providerURN) + "::provider_id",
			Parent:       resToMoveURN,
			Dependencies: []resource.URN{movedChildURN},
		},
		{
			URN:          depsURN,
			Type:         "a:b:c",
			Provider:     string(providerURN) + "::provider_id",
			Dependencies: []resource.URN{resToMoveURN, remainingDepURN},
		},
		{
			URN:         deletedWithURN,
			Type:        "a:b:c",
			Provider:    string(providerURN) + "::provider_id",
			DeletedWith: resToMoveURN,
		},
		{
			URN:      propDepsURN,
			Type:     "a:b:c",
			Provider: string(providerURN) + "::provider_id",
			PropertyDependencies: map[resource.PropertyKey][]resource.URN{
				"key": {resToMoveURN, remainingDepURN},
			},
		},
	}

	sourceSnapshot, destSnapshot, stdout := runMove(t, sourceResources, []string{string(resToMoveURN)})

	//nolint:lll
	expectedStdout := `Planning to move the following resources from organization/test/sourceStack to organization/test/destStack:

  - urn:pulumi:sourceStack::test::a:b:c::resToMove
  - urn:pulumi:sourceStack::test::a:b:c$a:b:c::movedChildURN
  - urn:pulumi:sourceStack::test::a:b:c$a:b:c::dependsOnMovedChildURN

The following resources remaining in organization/test/sourceStack have dependencies on resources moved to organization/test/destStack:

  - urn:pulumi:sourceStack::test::a:b:c::deps has a dependency on urn:pulumi:sourceStack::test::a:b:c::resToMove
  - urn:pulumi:sourceStack::test::a:b:c::deletedWith is marked as deleted with urn:pulumi:sourceStack::test::a:b:c::resToMove
  - urn:pulumi:sourceStack::test::a:b:c::propDeps (key) has a property dependency on urn:pulumi:sourceStack::test::a:b:c::resToMove

The following resources being moved to organization/test/destStack have dependencies on resources in organization/test/sourceStack:

  - urn:pulumi:sourceStack::test::a:b:c::resToMove has a dependency on urn:pulumi:sourceStack::test::a:b:c::remainingDep

If you go ahead with moving these dependencies, it will be necessary to create the appropriate inputs and outputs in the program for the stack the resources are moved to.

Successfully moved resources from organization/test/sourceStack to organization/test/destStack
`
	assert.Equal(t, expectedStdout, stdout.String())

	// Only the provider and the resources that are not moved should remain in the source stack
	require.Len(t, sourceSnapshot.Resources, 5)
	assert.Equal(t, urn.URN("urn:pulumi:sourceStack::test::pulumi:providers:a::default_1_0_0"),
		sourceSnapshot.Resources[0].URN)
	assert.Equal(t, urn.URN("urn:pulumi:sourceStack::test::a:b:c::remainingDep"),
		sourceSnapshot.Resources[1].URN)
	assert.Equal(t, urn.URN("urn:pulumi:sourceStack::test::a:b:c::deps"),
		sourceSnapshot.Resources[2].URN)
	require.Len(t, sourceSnapshot.Resources[2].Dependencies, 1)
	assert.Equal(t, urn.URN("urn:pulumi:sourceStack::test::a:b:c::remainingDep"),
		sourceSnapshot.Resources[2].Dependencies[0])
	assert.Equal(t, urn.URN("urn:pulumi:sourceStack::test::a:b:c::deletedWith"),
		sourceSnapshot.Resources[3].URN)
	assert.Equal(t, urn.URN(""), sourceSnapshot.Resources[3].DeletedWith)
	assert.Equal(t, urn.URN("urn:pulumi:sourceStack::test::a:b:c::propDeps"),
		sourceSnapshot.Resources[4].URN)
	require.Len(t, sourceSnapshot.Resources[4].PropertyDependencies, 1)
	require.Len(t, sourceSnapshot.Resources[4].PropertyDependencies["key"], 1)
	assert.Equal(t, urn.URN("urn:pulumi:sourceStack::test::a:b:c::remainingDep"),
		sourceSnapshot.Resources[4].PropertyDependencies["key"][0])

	require.Len(t, destSnapshot.Resources, 5) // We expect the root stack, the provider, and the moved resources
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::pulumi:pulumi:Stack::test-destStack"),
		destSnapshot.Resources[0].URN)
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::pulumi:providers:a::default_1_0_0"),
		destSnapshot.Resources[1].URN)
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::a:b:c::resToMove"),
		destSnapshot.Resources[2].URN)
	assert.Empty(t, destSnapshot.Resources[2].Dependencies)
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::a:b:c$a:b:c::movedChildURN"),
		destSnapshot.Resources[3].URN)
	assert.Empty(t, destSnapshot.Resources[3].Dependencies)
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::a:b:c$a:b:c::dependsOnMovedChildURN"),
		destSnapshot.Resources[4].URN)
	require.Len(t, destSnapshot.Resources[4].Dependencies, 1)
}

func TestMoveWithExistingProvider(t *testing.T) {
	t.Parallel()

	providerURN := resource.NewURN("sourceStack", "test", "", "pulumi:providers:a", "default_1_0_0")
	sourceResources := []*pkgresource.State{
		{
			URN:    providerURN,
			Type:   "pulumi:providers:a::default_1_0_0",
			ID:     "provider_id",
			Custom: true,
			Inputs: property.NewMap(map[string]property.Value{
				"key": property.New("value"),
			}),
		},
		{
			URN:      resource.NewURN("destStack", "test", "", "a:b:c", "name"),
			Type:     "a:b:c",
			Provider: string(providerURN) + "::provider_id",
		},
	}

	destResources := []*pkgresource.State{
		{
			URN:    resource.NewURN("destStack", "test", "", "pulumi:providers:a", "default_1_0_0"),
			Type:   "pulumi:providers:a::default_1_0_0",
			ID:     "other_provider_id",
			Custom: true,
			Inputs: property.NewMap(map[string]property.Value{
				"key": property.New("different value"),
			}),
		},
	}

	ctx := t.Context()
	tmpDir := t.TempDir()
	b, err := diy.New(ctx, diagtest.LogSink(t), "file://"+filepath.ToSlash(tmpDir), nil)
	require.NoError(t, err)

	sourceStackName := "organization/test/sourceStack"

	sourceStack := createStackWithResources(t, b, sourceStackName, sourceResources)

	destStackName := "organization/test/destStack"
	destStack := createStackWithResources(t, b, destStackName, destResources)

	mp := &secrets.MockProvider{}
	mp = mp.Add("b64", func(_ json.RawMessage) (secrets.Manager, error) {
		return b64.NewBase64SecretsManager(), nil
	})

	var stdout bytes.Buffer

	stateMoveCmd := stateMoveCmd{
		Yes:       true,
		Stdout:    &stdout,
		Colorizer: colors.Never,
	}
	err = stateMoveCmd.Run(ctx, sourceStack, destStack, []string{string(sourceResources[1].URN)}, mp, mp)
	require.ErrorContains(t, err, "provider urn:pulumi:destStack::test::pulumi:providers:a::default_1_0_0 "+
		"already exists in destination stack with different inputs (key). "+
		"Use --force to use the destination stack's provider for the moved resources anyway")
}

func TestMoveWithExistingProviderForce(t *testing.T) {
	t.Parallel()

	providerURN := resource.NewURN("sourceStack", "test", "", "pulumi:providers:a", "default_1_0_0")
	sourceResources := []*pkgresource.State{
		{
			URN:    providerURN,
			Type:   "pulumi:providers:a::default_1_0_0",
			ID:     "provider_id",
			Custom: true,
			Inputs: property.NewMap(map[string]property.Value{
				"key":   property.New("value"),
				"other": property.New("same"),
			}),
		},
		{
			URN:      resource.NewURN("sourceStack", "test", "", "a:b:c", "name"),
			Type:     "a:b:c",
			Provider: string(providerURN) + "::provider_id",
		},
	}

	destResources := []*pkgresource.State{
		{
			URN:    resource.NewURN("destStack", "test", "", "pulumi:providers:a", "default_1_0_0"),
			Type:   "pulumi:providers:a::default_1_0_0",
			ID:     "other_provider_id",
			Custom: true,
			Inputs: property.NewMap(map[string]property.Value{
				"key":   property.New("different value"),
				"other": property.New("same"),
				"extra": property.New("extra"),
			}),
		},
	}

	sourceSnapshot, destSnapshot, stdout := runMoveWithOptionsAndDestResources(
		t, sourceResources, destResources, []string{string(sourceResources[1].URN)}, &MoveOptions{Force: true},
	)

	//nolint:lll
	expectedStdout := `Planning to move the following resources from organization/test/sourceStack to organization/test/destStack:

  - urn:pulumi:sourceStack::test::a:b:c::name

The following providers already exist in the destination stack with different inputs. Moved resources will use the destination stack's provider:

  - urn:pulumi:destStack::test::pulumi:providers:a::default_1_0_0 (extra, key)

Successfully moved resources from organization/test/sourceStack to organization/test/destStack
`
	require.Equal(t, expectedStdout, stdout.String())

	require.Len(t, sourceSnapshot.Resources, 1)
	require.Equal(t, providerURN, sourceSnapshot.Resources[0].URN)

	require.Len(t, destSnapshot.Resources, 3)
	require.Equal(t, urn.URN("urn:pulumi:destStack::test::pulumi:providers:a::default_1_0_0"),
		destSnapshot.Resources[1].URN)
	require.Equal(t, resource.ID("other_provider_id"), destSnapshot.Resources[1].ID)
	require.Equal(t, property.New("different value"), destSnapshot.Resources[1].Inputs.Get("key"))
	require.Equal(t, urn.URN("urn:pulumi:destStack::test::a:b:c::name"), destSnapshot.Resources[2].URN)
	require.Equal(t, "urn:pulumi:destStack::test::pulumi:providers:a::default_1_0_0::other_provider_id",
		destSnapshot.Resources[2].Provider)
}

func TestMoveWithExistingResource(t *testing.T) {
	t.Parallel()

	providerURN := resource.NewURN("sourceStack", "test", "", "pulumi:providers:a", "default_1_0_0")
	sourceResources := []*pkgresource.State{
		{
			URN:    providerURN,
			Type:   "pulumi:providers:a::default_1_0_0",
			ID:     "provider_id",
			Custom: true,
		},
		{
			URN:      resource.NewURN("sourceStack", "test", "", "a:b:c", "name"),
			Type:     "a:b:c",
			Provider: string(providerURN) + "::provider_id",
		},
	}

	otherProviderURN := resource.NewURN("destStack", "test", "", "pulumi:providers:a", "default_1_0_1")
	destResources := []*pkgresource.State{
		{
			URN:    otherProviderURN,
			Type:   "pulumi:providers:a::default_1_0_1",
			ID:     "other_provider_id",
			Custom: true,
		},
		{
			URN:      resource.NewURN("destStack", "test", "", "a:b:c", "name"),
			Type:     "a:b:c",
			Provider: string(otherProviderURN) + "::other_provider_id",
		},
	}

	ctx := t.Context()
	tmpDir := t.TempDir()
	b, err := diy.New(ctx, diagtest.LogSink(t), "file://"+filepath.ToSlash(tmpDir), nil)
	require.NoError(t, err)

	sourceStackName := "organization/test/sourceStack"

	sourceStack := createStackWithResources(t, b, sourceStackName, sourceResources)

	destStackName := "organization/test/destStack"
	destStack := createStackWithResources(t, b, destStackName, destResources)

	mp := &secrets.MockProvider{}
	mp = mp.Add("b64", func(_ json.RawMessage) (secrets.Manager, error) {
		return b64.NewBase64SecretsManager(), nil
	})

	var stdout bytes.Buffer

	stateMoveCmd := stateMoveCmd{
		Yes:       true,
		Stdout:    &stdout,
		Colorizer: colors.Never,
	}
	err = stateMoveCmd.Run(ctx, sourceStack, destStack, []string{string(sourceResources[1].URN)}, mp, mp)
	assert.ErrorContains(t, err, "resource urn:pulumi:destStack::test::a:b:c::name "+
		"already exists in destination stack")
}

func TestParentsAreBeingMoved(t *testing.T) {
	t.Parallel()

	providerURN := resource.NewURN("sourceStack", "test", "", "pulumi:providers:a", "default_1_0_0")
	sourceResources := []*pkgresource.State{
		{
			URN:    providerURN,
			Type:   "pulumi:providers:a::default_1_0_0",
			ID:     "provider_id",
			Custom: true,
		},
		{
			URN:      resource.NewURN("sourceStack", "test", "", "a:b:c", "name"),
			Type:     "a:b:c",
			Provider: string(providerURN) + "::provider_id",
		},
		{
			URN:      resource.NewURN("sourceStack", "test", "a:b:c", "a:b:c", "name2"),
			Type:     "a:b:c",
			Provider: string(providerURN) + "::provider_id",
			Parent:   resource.NewURN("sourceStack", "test", "", "a:b:c", "name"),
		},
	}

	sourceSnapshot, destSnapshot, _ := runMoveWithOptions(t, sourceResources, []string{string(sourceResources[2].URN)},
		&MoveOptions{IncludeParents: true})

	require.Len(t, sourceSnapshot.Resources, 1) // Only the provider should remain in the source stack

	require.Len(t, destSnapshot.Resources, 4) // We expect the root stack, the provider, and the moved resources
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::pulumi:pulumi:Stack::test-destStack"),
		destSnapshot.Resources[0].URN)
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::pulumi:providers:a::default_1_0_0"),
		destSnapshot.Resources[1].URN)
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::a:b:c::name"),
		destSnapshot.Resources[2].URN)
	assert.Equal(t, "urn:pulumi:destStack::test::pulumi:providers:a::default_1_0_0::provider_id",
		destSnapshot.Resources[2].Provider)
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::pulumi:pulumi:Stack::test-destStack"),
		destSnapshot.Resources[2].Parent)
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::a:b:c$a:b:c::name2"),
		destSnapshot.Resources[3].URN)
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::a:b:c::name"),
		destSnapshot.Resources[3].Parent)
}

func TestMoveRewritesQualifiedTypeWhenReparentingToRoot(t *testing.T) {
	t.Parallel()

	providerURN := resource.NewURN("sourceStack", "test", "", "pulumi:providers:pkgA", "default_1_0_0")
	parentURN := resource.NewURN("sourceStack", "test", "", "parentComponent", "parent")
	componentURN := resource.NewURN("sourceStack", "test", parentURN.QualifiedType(), "targetComponent", "component")
	childURN := resource.NewURN("sourceStack", "test", componentURN.QualifiedType(),
		"pkgA:index:typB", "child")

	sourceResources := []*pkgresource.State{
		{
			URN:    providerURN,
			Type:   "pulumi:providers:pkgA::default_1_0_0",
			ID:     "provider_id",
			Custom: true,
		},
		{
			URN:  parentURN,
			Type: "parentComponent",
		},
		{
			URN:    componentURN,
			Type:   "targetComponent",
			Parent: parentURN,
		},
		{
			URN:      childURN,
			Type:     "pkgA:index:typB",
			Custom:   true,
			ID:       "id2",
			Provider: string(providerURN) + "::provider_id",
			Parent:   componentURN,
		},
	}

	sourceSnapshot, destSnapshot, _ := runMove(t, sourceResources, []string{string(componentURN)})

	require.Len(t, sourceSnapshot.Resources, 2) // provider + workspace remain
	require.Len(t, destSnapshot.Resources, 4)   // root + provider + moved component + moved child

	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::targetComponent::component"),
		destSnapshot.Resources[2].URN)
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::pulumi:pulumi:Stack::test-destStack"),
		destSnapshot.Resources[2].Parent)

	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::targetComponent$pkgA:index:typB::child"),
		destSnapshot.Resources[3].URN)
	assert.Equal(t, destSnapshot.Resources[2].URN, destSnapshot.Resources[3].Parent)
}

func TestEmptySourceStack(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	tmpDir := t.TempDir()
	b, err := diy.New(ctx, diagtest.LogSink(t), "file://"+filepath.ToSlash(tmpDir), nil)
	require.NoError(t, err)

	sourceStackName := "organization/test/sourceStack"
	sourceRef, err := b.ParseStackReference(sourceStackName)
	require.NoError(t, err)

	sourceStack, err := b.CreateStack(ctx, sourceRef, "", nil, nil)
	require.NoError(t, err)

	destStackName := "organization/test/destStack"
	destRef, err := b.ParseStackReference(destStackName)
	require.NoError(t, err)

	destStack, err := b.CreateStack(ctx, destRef, "", nil, nil)
	require.NoError(t, err)

	mp := &secrets.MockProvider{}
	mp = mp.Add("b64", func(_ json.RawMessage) (secrets.Manager, error) {
		return b64.NewBase64SecretsManager(), nil
	})

	stateMoveCmd := stateMoveCmd{
		Yes:       true,
		Colorizer: colors.Never,
	}
	err = stateMoveCmd.Run(ctx, sourceStack, destStack, []string{"not-there"}, mp, mp)
	assert.ErrorContains(t, err, "source stack has no resources")
}

func TestEmptyDestStack(t *testing.T) {
	ctx := t.Context()
	tmpDir := t.TempDir()
	b, err := diy.New(ctx, diagtest.LogSink(t), "file://"+filepath.ToSlash(tmpDir), nil)
	require.NoError(t, err)

	providerURN := resource.NewURN("sourceStack", "test", "", "pulumi:providers:a", "default_1_0_0")
	sourceResources := []*pkgresource.State{
		{
			URN:    providerURN,
			Type:   "pulumi:providers:a::default_1_0_0",
			ID:     "provider_id",
			Custom: true,
		},
		{
			URN:      resource.NewURN("sourceStack", "test", "", "a:b:c", "name"),
			Type:     "a:b:c",
			Provider: string(providerURN) + "::provider_id",
		},
	}

	sourceStackName := "organization/test/sourceStack"
	sourceStack := createStackWithResources(t, b, sourceStackName, sourceResources)

	destStackName := "organization/test/destStack"
	destRef, err := b.ParseStackReference(destStackName)
	require.NoError(t, err)

	destStack, err := b.CreateStack(ctx, destRef, "", nil, nil)
	require.NoError(t, err)

	mp := &secrets.MockProvider{}
	mp = mp.Add("b64", func(_ json.RawMessage) (secrets.Manager, error) {
		return b64.NewBase64SecretsManager(), nil
	})
	mp = mp.Add("passphrase", func(state json.RawMessage) (secrets.Manager, error) {
		return passphrase.NewPromptingPassphraseSecretsManagerFromState(t.Context(), state)
	})

	t.Chdir(tmpDir)

	t.Setenv("PULUMI_CONFIG_PASSPHRASE", "test")
	// Set up dummy project in this directory
	err = os.WriteFile("Pulumi.yaml", []byte(`
name: test
runtime: mock
`), 0o600)
	require.NoError(t, err)
	stateMoveCmd := stateMoveCmd{
		Yes:       true,
		Colorizer: colors.Never,
	}
	err = stateMoveCmd.Run(ctx, sourceStack, destStack, []string{string(sourceResources[1].URN)}, mp, mp)
	require.NoError(t, err)

	sourceSnapshot, err := sourceStack.Snapshot(ctx, mp)
	require.NoError(t, err)

	destStack, err = b.GetStack(ctx, destRef)
	require.NoError(t, err)

	destSnapshot, err := destStack.Snapshot(ctx, mp)
	require.NoError(t, err)

	require.Len(t, sourceSnapshot.Resources, 1) // Only the provider should remain in the source stack

	require.Len(t, destSnapshot.Resources, 3) // We expect the root stack, the provider, and the moved resource
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::pulumi:pulumi:Stack::test-destStack"),
		destSnapshot.Resources[0].URN)
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::pulumi:providers:a::default_1_0_0"),
		destSnapshot.Resources[1].URN)
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::a:b:c::name"),
		destSnapshot.Resources[2].URN)
	assert.Equal(t, "urn:pulumi:destStack::test::pulumi:providers:a::default_1_0_0::provider_id",
		destSnapshot.Resources[2].Provider)
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::pulumi:pulumi:Stack::test-destStack"),
		destSnapshot.Resources[2].Parent)
}

func TestMovingProvidersWithSameID(t *testing.T) {
	t.Parallel()

	providerURN := resource.NewURN("sourceStack", "test", "", "pulumi:providers:a", "default_1_0_0")
	sourceResources := []*pkgresource.State{
		{
			URN:  resource.DefaultRootStackURN("sourceStack", "test"),
			Type: "pulumi:pulumi:Stack",
		},
		{
			URN:    providerURN,
			Type:   "pulumi:providers:a::default_1_0_0",
			ID:     "provider_id",
			Custom: true,
			Parent: resource.DefaultRootStackURN("sourceStack", "test"),
		},
		{
			URN:      resource.NewURN("sourceStack", "test", "", "a:b:c", "name"),
			Type:     "a:b:c",
			Provider: string(providerURN) + "::provider_id",
			Parent:   resource.DefaultRootStackURN("sourceStack", "test"),
		},
		{
			URN:      resource.NewURN("sourceStack", "test", "", "a:b:c", "name2"),
			Type:     "a:b:c",
			Provider: string(providerURN) + "::provider_id",
			Parent:   resource.DefaultRootStackURN("sourceStack", "test"),
		},
	}

	ctx := t.Context()
	tmpDir := t.TempDir()
	b, err := diy.New(ctx, diagtest.LogSink(t), "file://"+filepath.ToSlash(tmpDir), nil)
	require.NoError(t, err)

	sourceStackName := "organization/test/sourceStack"

	sourceStack := createStackWithResources(t, b, sourceStackName, sourceResources)

	destResources := []*pkgresource.State{}
	destStackName := "organization/test/destStack"
	destStack := createStackWithResources(t, b, destStackName, destResources)

	mp := &secrets.MockProvider{}
	mp = mp.Add("b64", func(_ json.RawMessage) (secrets.Manager, error) {
		return b64.NewBase64SecretsManager(), nil
	})

	var stdout bytes.Buffer

	stateMoveCmd := stateMoveCmd{
		Yes:       true,
		Stdout:    &stdout,
		Colorizer: colors.Never,
	}
	err = stateMoveCmd.Run(ctx, sourceStack, destStack, []string{string(sourceResources[2].URN)}, mp, mp)
	require.NoError(t, err)

	sourceSnapshot, err := sourceStack.Snapshot(ctx, mp)
	require.NoError(t, err)

	destSnapshot, err := destStack.Snapshot(ctx, mp)
	require.NoError(t, err)

	// The provider, rootstack and one resource remain
	require.Len(t, sourceSnapshot.Resources, 3)
	// The provider, rootstack and the moved resource are in the destination
	require.Len(t, destSnapshot.Resources, 3)

	err = stateMoveCmd.Run(ctx, sourceStack, destStack, []string{string(sourceResources[3].URN)}, mp, mp)
	require.NoError(t, err)

	sourceSnapshot, err = sourceStack.Snapshot(ctx, mp)
	require.NoError(t, err)

	destSnapshot, err = destStack.Snapshot(ctx, mp)
	require.NoError(t, err)

	// Only the provider and root stack remain
	require.Len(t, sourceSnapshot.Resources, 2)

	require.Len(t, destSnapshot.Resources, 4) // We expect the root stack, the provider, and the moved resources
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::pulumi:pulumi:Stack::test-destStack"),
		destSnapshot.Resources[0].URN)
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::pulumi:providers:a::default_1_0_0"),
		destSnapshot.Resources[1].URN)
	assert.Equal(t, resource.DefaultRootStackURN("destStack", "test"),
		destSnapshot.Resources[1].Parent)
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::a:b:c::name"),
		destSnapshot.Resources[2].URN)
	assert.Equal(t, "urn:pulumi:destStack::test::pulumi:providers:a::default_1_0_0::provider_id",
		destSnapshot.Resources[2].Provider)
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::pulumi:pulumi:Stack::test-destStack"),
		destSnapshot.Resources[2].Parent)
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::a:b:c::name2"),
		destSnapshot.Resources[3].URN)
	assert.Equal(t, "urn:pulumi:destStack::test::pulumi:providers:a::default_1_0_0::provider_id",
		destSnapshot.Resources[3].Provider)
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::pulumi:pulumi:Stack::test-destStack"),
		destSnapshot.Resources[3].Parent)
}

func TestMoveUnknownResource(t *testing.T) {
	t.Parallel()

	providerURN := resource.NewURN("sourceStack", "test", "", "pulumi:providers:a", "default_1_0_0")
	sourceResources := []*pkgresource.State{
		{
			URN:    providerURN,
			Type:   "pulumi:providers:a::default_1_0_0",
			ID:     "provider_id",
			Custom: true,
		},
		{
			URN:      resource.NewURN("sourceStack", "test", "", "a:b:c", "name"),
			Type:     "a:b:c",
			Provider: string(providerURN) + "::provider_id",
		},
		{
			URN:      resource.NewURN("sourceStack", "test", "a:b:c", "a:b:c", "name2"),
			Type:     "a:b:c",
			Provider: string(providerURN) + "::provider_id",
			Parent:   resource.NewURN("sourceStack", "test", "", "a:b:c", "name"),
		},
	}

	ctx := t.Context()
	tmpDir := t.TempDir()
	b, err := diy.New(ctx, diagtest.LogSink(t), "file://"+filepath.ToSlash(tmpDir), nil)
	require.NoError(t, err)

	sourceStackName := "organization/test/sourceStack"

	sourceStack := createStackWithResources(t, b, sourceStackName, sourceResources)

	destResources := []*pkgresource.State{}
	destStackName := "organization/test/destStack"
	destStack := createStackWithResources(t, b, destStackName, destResources)

	mp := &secrets.MockProvider{}
	mp = mp.Add("b64", func(_ json.RawMessage) (secrets.Manager, error) {
		return b64.NewBase64SecretsManager(), nil
	})

	var stdout bytes.Buffer

	stateMoveCmd := stateMoveCmd{
		Yes:       true,
		Stdout:    &stdout,
		Colorizer: colors.Never,
	}
	err = stateMoveCmd.Run(ctx, sourceStack, destStack, []string{"not-a-urn"}, mp, mp)
	assert.ErrorContains(t, err, "no resources found to move")

	sourceSnapshot, err := sourceStack.Snapshot(ctx, mp)
	require.NoError(t, err)

	assert.Contains(t, stdout.String(), "warning: Resource not-a-urn not found in source stack")
	require.Len(t, sourceSnapshot.Resources, 3) // No resources should be moved
}

func TestProviderIsReparented(t *testing.T) {
	t.Parallel()

	providerURN := resource.NewURN("sourceStack", "test", "", "pulumi:providers:a", "default_1_0_0")
	sourceResources := []*pkgresource.State{
		{
			URN:  resource.DefaultRootStackURN("sourceStack", "test"),
			Type: "pulumi:pulumi:Stack",
		},
		{
			URN:    providerURN,
			Type:   "pulumi:providers:a::default_1_0_0",
			ID:     "provider_id",
			Custom: true,
			Parent: resource.DefaultRootStackURN("sourceStack", "test"),
		},
		{
			URN:      resource.NewURN("sourceStack", "test", "", "a:b:c", "name"),
			Type:     "a:b:c",
			Provider: string(providerURN) + "::provider_id",
			Parent:   resource.DefaultRootStackURN("sourceStack", "test"),
		},
	}

	sourceSnapshot, destSnapshot, _ := runMove(t, sourceResources, []string{string(sourceResources[2].URN)})

	// Only the provider and the root stack should remain in the source stack
	require.Len(t, sourceSnapshot.Resources, 2)
	assert.Equal(t, urn.URN("urn:pulumi:sourceStack::test::pulumi:pulumi:Stack::test-sourceStack"),
		sourceSnapshot.Resources[0].URN)
	assert.Equal(t, urn.URN("urn:pulumi:sourceStack::test::pulumi:providers:a::default_1_0_0"),
		sourceSnapshot.Resources[1].URN)

	require.Len(t, destSnapshot.Resources, 3) // We expect the root stack, the provider, and the moved resource
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::pulumi:pulumi:Stack::test-destStack"),
		destSnapshot.Resources[0].URN)
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::pulumi:providers:a::default_1_0_0"),
		destSnapshot.Resources[1].URN)
	assert.Equal(t, resource.DefaultRootStackURN("destStack", "test"),
		destSnapshot.Resources[1].Parent)
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::a:b:c::name"),
		destSnapshot.Resources[2].URN)
	assert.Equal(t, "urn:pulumi:destStack::test::pulumi:providers:a::default_1_0_0::provider_id",
		destSnapshot.Resources[2].Provider)
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::pulumi:pulumi:Stack::test-destStack"),
		destSnapshot.Resources[2].Parent)
}

// componentOwningProvider returns a component whose explicit provider is configured from a sibling
// and used by another child, in the order a program would register them.
func componentOwningProvider() (urn.URN, []*pkgresource.State) {
	sourceRoot := resource.DefaultRootStackURN("sourceStack", "test")
	componentURN := resource.NewURN("sourceStack", "test", "", "my:comp:Comp", "comp")
	clusterURN := resource.NewURN("sourceStack", "test", "my:comp:Comp", "a:b:cluster", "cluster")
	providerURN := resource.NewURN("sourceStack", "test", "my:comp:Comp", "pulumi:providers:a", "prov")
	return componentURN, []*pkgresource.State{
		{URN: sourceRoot, Type: "pulumi:pulumi:Stack"},
		{URN: componentURN, Type: "my:comp:Comp", Parent: sourceRoot},
		{URN: clusterURN, Type: "a:b:cluster", Custom: true, ID: "cluster_id", Parent: componentURN},
		{
			URN:          providerURN,
			Type:         "pulumi:providers:a",
			ID:           "provider_id",
			Custom:       true,
			Parent:       componentURN,
			Dependencies: []urn.URN{clusterURN},
		},
		{
			URN:      resource.NewURN("sourceStack", "test", "my:comp:Comp", "a:b:c", "child"),
			Type:     "a:b:c",
			Custom:   true,
			ID:       "child_id",
			Provider: string(providerURN) + "::provider_id",
			Parent:   componentURN,
		},
	}
}

func TestMoveComponentOwningItsProvider(t *testing.T) {
	t.Parallel()

	componentURN, sourceResources := componentOwningProvider()
	sourceSnapshot, destSnapshot, _ := runMove(t, sourceResources, []string{string(componentURN)})

	// The provider stays in the source stack, reparented to the root stack.
	require.Len(t, sourceSnapshot.Resources, 2)
	assert.Equal(t, urn.URN("urn:pulumi:sourceStack::test::pulumi:providers:a::prov"), sourceSnapshot.Resources[1].URN)
	assert.Equal(t, resource.DefaultRootStackURN("sourceStack", "test"), sourceSnapshot.Resources[1].Parent)
	assert.Empty(t, sourceSnapshot.Resources[1].Dependencies)

	// The copied provider keeps its source position: after its parent and the resource it depends on.
	destPrefix := "urn:pulumi:destStack::test::my:comp:Comp"
	destProvider := urn.URN(destPrefix + "$pulumi:providers:a::prov")
	require.Len(t, destSnapshot.Resources, 5)
	assert.Equal(t, resource.DefaultRootStackURN("destStack", "test"), destSnapshot.Resources[0].URN)
	assert.Equal(t, urn.URN(destPrefix+"::comp"), destSnapshot.Resources[1].URN)
	assert.Equal(t, urn.URN(destPrefix+"$a:b:cluster::cluster"), destSnapshot.Resources[2].URN)
	assert.Equal(t, destProvider, destSnapshot.Resources[3].URN)
	assert.Equal(t, urn.URN(destPrefix+"::comp"), destSnapshot.Resources[3].Parent)
	assert.Equal(t, []urn.URN{destSnapshot.Resources[2].URN}, destSnapshot.Resources[3].Dependencies)
	assert.Equal(t, urn.URN(destPrefix+"$a:b:c::child"), destSnapshot.Resources[4].URN)
	assert.Equal(t, string(destProvider)+"::provider_id", destSnapshot.Resources[4].Provider)
}

func TestMoveComponentOwningProviderUsedOutside(t *testing.T) {
	t.Parallel()

	componentURN, sourceResources := componentOwningProvider()
	sourceRoot := sourceResources[0].URN
	outside := &pkgresource.State{
		URN:          resource.NewURN("sourceStack", "test", "", "a:b:c", "outside"),
		Type:         "a:b:c",
		Custom:       true,
		ID:           "outside_id",
		Provider:     sourceResources[4].Provider,
		Parent:       sourceRoot,
		Dependencies: []urn.URN{sourceResources[3].URN},
	}
	sourceResources = append(sourceResources, outside)

	sourceSnapshot, _, _ := runMove(t, sourceResources, []string{string(componentURN)})

	providerURN := urn.URN("urn:pulumi:sourceStack::test::pulumi:providers:a::prov")
	require.Len(t, sourceSnapshot.Resources, 3)
	assert.Equal(t, providerURN, sourceSnapshot.Resources[1].URN)
	assert.Equal(t, outside.URN, sourceSnapshot.Resources[2].URN)
	assert.Equal(t, string(providerURN)+"::provider_id", sourceSnapshot.Resources[2].Provider)
	assert.Equal(t, []urn.URN{providerURN}, sourceSnapshot.Resources[2].Dependencies)
}

func TestMoveComponentOwningItsProviderWithNewParent(t *testing.T) {
	t.Parallel()

	componentURN, sourceResources := componentOwningProvider()
	destParentURN := resource.NewURN("destStack", "test", "", "a:b:component", "destParent")
	destResources := []*pkgresource.State{{URN: destParentURN, Type: "a:b:component"}}

	_, destSnapshot, _ := runMoveWithOptionsAndDestResources(
		t, sourceResources, destResources, []string{string(componentURN)},
		&MoveOptions{NewParent: destParentURN})

	destPrefix := "urn:pulumi:destStack::test::a:b:component$my:comp:Comp"
	destProvider := urn.URN(destPrefix + "$pulumi:providers:a::prov")
	require.Len(t, destSnapshot.Resources, 6)
	assert.Equal(t, urn.URN(destPrefix+"::comp"), destSnapshot.Resources[2].URN)
	assert.Equal(t, destParentURN, destSnapshot.Resources[2].Parent)
	assert.Equal(t, destProvider, destSnapshot.Resources[4].URN)
	assert.Equal(t, urn.URN(destPrefix+"::comp"), destSnapshot.Resources[4].Parent)
	assert.Equal(t, string(destProvider)+"::provider_id", destSnapshot.Resources[5].Provider)
}

func TestMoveProvider(t *testing.T) {
	t.Parallel()

	providerURN := resource.NewURN("sourceStack", "test", "", "pulumi:providers:a", "default_1_0_0")
	sourceResources := []*pkgresource.State{
		{
			URN:    providerURN,
			Type:   "pulumi:providers:a::default_1_0_0",
			ID:     "provider_id",
			Custom: true,
		},
		{
			URN:      resource.NewURN("sourceStack", "test", "", "a:b:c", "name"),
			Type:     "a:b:c",
			Provider: string(providerURN) + "::provider_id",
		},
		{
			URN:      resource.NewURN("sourceStack", "test", "a:b:c", "a:b:c", "name2"),
			Type:     "a:b:c",
			Provider: string(providerURN) + "::provider_id",
			Parent:   resource.NewURN("sourceStack", "test", "", "a:b:c", "name"),
		},
	}

	ctx := t.Context()
	tmpDir := t.TempDir()
	b, err := diy.New(ctx, diagtest.LogSink(t), "file://"+filepath.ToSlash(tmpDir), nil)
	require.NoError(t, err)

	sourceStackName := "organization/test/sourceStack"

	sourceStack := createStackWithResources(t, b, sourceStackName, sourceResources)

	destResources := []*pkgresource.State{}
	destStackName := "organization/test/destStack"
	destStack := createStackWithResources(t, b, destStackName, destResources)

	mp := &secrets.MockProvider{}
	mp = mp.Add("b64", func(_ json.RawMessage) (secrets.Manager, error) {
		return b64.NewBase64SecretsManager(), nil
	})

	var stdout bytes.Buffer

	stateMoveCmd := stateMoveCmd{
		Yes:       true,
		Stdout:    &stdout,
		Colorizer: colors.Never,
	}
	err = stateMoveCmd.Run(ctx, sourceStack, destStack, []string{string(providerURN)}, mp, mp)
	assert.ErrorContains(t, err, "cannot move provider")

	sourceSnapshot, err := sourceStack.Snapshot(ctx, mp)
	require.NoError(t, err)

	require.Len(t, sourceSnapshot.Resources, 3) // No resources should be moved
}

func TestMoveRootStack(t *testing.T) {
	t.Parallel()

	providerURN := resource.NewURN("sourceStack", "test", "", "pulumi:providers:a", "default_1_0_0")
	sourceResources := []*pkgresource.State{
		{
			URN:  resource.DefaultRootStackURN("sourceStack", "test"),
			Type: "pulumi:pulumi:Stack",
		},
		{
			URN:    providerURN,
			Type:   "pulumi:providers:a::default_1_0_0",
			ID:     "provider_id",
			Custom: true,
			Parent: resource.DefaultRootStackURN("sourceStack", "test"),
		},
		{
			URN:      resource.NewURN("sourceStack", "test", "", "a:b:c", "name"),
			Type:     "a:b:c",
			Provider: string(providerURN) + "::provider_id",
			Parent:   resource.DefaultRootStackURN("sourceStack", "test"),
		},
	}

	sourceSnapshot, destSnapshot, _ := runMove(t, sourceResources, []string{string(sourceResources[0].URN)})

	// Expect the root stack and the provider to remain in the source stack
	require.Len(t, sourceSnapshot.Resources, 2)
	// All other resources are moved to the destination
	require.Len(t, destSnapshot.Resources, 3)

	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::pulumi:pulumi:Stack::test-destStack"),
		destSnapshot.Resources[0].URN)
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::pulumi:providers:a::default_1_0_0"),
		destSnapshot.Resources[1].URN)
	assert.Equal(t, resource.DefaultRootStackURN("destStack", "test"),
		destSnapshot.Resources[1].Parent)
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::a:b:c::name"),
		destSnapshot.Resources[2].URN)
	assert.Equal(t, "urn:pulumi:destStack::test::pulumi:providers:a::default_1_0_0::provider_id",
		destSnapshot.Resources[2].Provider)
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::pulumi:pulumi:Stack::test-destStack"),
		destSnapshot.Resources[2].Parent)
}

func TestMoveSecret(t *testing.T) {
	providerURN := resource.NewURN("sourceStack", "test", "", "pulumi:providers:a", "default_1_0_0")
	sourceResources := []*pkgresource.State{
		{
			URN:  resource.DefaultRootStackURN("sourceStack", "test"),
			Type: "pulumi:pulumi:Stack",
		},
		{
			URN:    providerURN,
			Type:   "pulumi:providers:a::default_1_0_0",
			ID:     "provider_id",
			Custom: true,
			Parent: resource.DefaultRootStackURN("sourceStack", "test"),
		},
		{
			URN:      resource.NewURN("sourceStack", "test", "", "a:b:c", "name"),
			Type:     "a:b:c",
			Provider: string(providerURN) + "::provider_id",
			Parent:   resource.DefaultRootStackURN("sourceStack", "test"),
			Outputs: property.NewMap(map[string]property.Value{
				"secret": property.New("secret").WithSecret(true),
			}),
		},
	}

	ctx := t.Context()
	tmpDir := t.TempDir()

	b, err := diy.New(ctx, diagtest.LogSink(t), "file://"+filepath.ToSlash(tmpDir), nil)
	require.NoError(t, err)

	sourceStackName := "organization/test/sourceStack"
	sourceStack := createStackWithResources(t, b, sourceStackName, sourceResources)

	destStackName := "organization/test/destStack"
	destRef, err := b.ParseStackReference(destStackName)
	require.NoError(t, err)

	destStack, err := b.CreateStack(ctx, destRef, "", nil, nil)
	require.NoError(t, err)

	mp := &secrets.MockProvider{}
	mp = mp.Add("b64", func(_ json.RawMessage) (secrets.Manager, error) {
		return b64.NewBase64SecretsManager(), nil
	})
	mp = mp.Add("passphrase", func(state json.RawMessage) (secrets.Manager, error) {
		return passphrase.NewPromptingPassphraseSecretsManagerFromState(t.Context(), state)
	})

	t.Chdir(tmpDir)

	t.Setenv("PULUMI_CONFIG_PASSPHRASE", "test")
	// Set up dummy project in this directory
	err = os.WriteFile("Pulumi.yaml", []byte(`
name: test
runtime: mock
`), 0o600)
	require.NoError(t, err)

	var stdout bytes.Buffer

	stateMoveCmd := stateMoveCmd{
		Yes:       true,
		Stdout:    &stdout,
		Colorizer: colors.Never,
	}
	err = stateMoveCmd.Run(ctx, sourceStack, destStack, []string{string(sourceResources[2].URN)}, mp, mp)
	require.NoError(t, err)

	sourceSnapshot, err := sourceStack.Snapshot(ctx, mp)
	require.NoError(t, err)

	destStack, err = b.GetStack(ctx, destRef)
	require.NoError(t, err)

	destSnapshot, err := destStack.Snapshot(ctx, mp)
	require.NoError(t, err)

	// Expect the root stack and the provider to remain in the source stack
	require.Len(t, sourceSnapshot.Resources, 2)
	// All other resources are moved to the destination
	require.Len(t, destSnapshot.Resources, 3)

	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::pulumi:pulumi:Stack::test-destStack"),
		destSnapshot.Resources[0].URN)
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::pulumi:providers:a::default_1_0_0"),
		destSnapshot.Resources[1].URN)
	assert.Equal(t, resource.DefaultRootStackURN("destStack", "test"),
		destSnapshot.Resources[1].Parent)
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::a:b:c::name"),
		destSnapshot.Resources[2].URN)
	assert.Equal(t, "urn:pulumi:destStack::test::pulumi:providers:a::default_1_0_0::provider_id",
		destSnapshot.Resources[2].Provider)
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::pulumi:pulumi:Stack::test-destStack"),
		destSnapshot.Resources[2].Parent)
	secretOut, ok := destSnapshot.Resources[2].Outputs.GetOk("secret")
	require.True(t, ok)
	assert.True(t, secretOut.IsSecret())
	assert.Equal(t, "secret", secretOut.AsString())
}

func TestMoveSecretOutsideOfProjectDir(t *testing.T) {
	t.Parallel()

	providerURN := resource.NewURN("sourceStack", "test", "", "pulumi:providers:a", "default_1_0_0")
	sourceResources := []*pkgresource.State{
		{
			URN:  resource.DefaultRootStackURN("sourceStack", "test"),
			Type: "pulumi:pulumi:Stack",
		},
		{
			URN:    providerURN,
			Type:   "pulumi:providers:a::default_1_0_0",
			ID:     "provider_id",
			Custom: true,
			Parent: resource.DefaultRootStackURN("sourceStack", "test"),
		},
		{
			URN:      resource.NewURN("sourceStack", "test", "", "a:b:c", "name"),
			Type:     "a:b:c",
			Provider: string(providerURN) + "::provider_id",
			Parent:   resource.DefaultRootStackURN("sourceStack", "test"),
			Outputs: property.NewMap(map[string]property.Value{
				"secret": property.New("secret").WithSecret(true),
			}),
		},
	}

	ctx := t.Context()
	tmpDir := t.TempDir()

	b, err := diy.New(ctx, diagtest.LogSink(t), "file://"+filepath.ToSlash(tmpDir), nil)
	require.NoError(t, err)

	sourceStackName := "organization/test/sourceStack"
	sourceStack := createStackWithResources(t, b, sourceStackName, sourceResources)

	destStackName := "organization/test/destStack"
	destRef, err := b.ParseStackReference(destStackName)
	require.NoError(t, err)

	destStack, err := b.CreateStack(ctx, destRef, "", nil, nil)
	require.NoError(t, err)

	mp := &secrets.MockProvider{}
	mp = mp.Add("b64", func(_ json.RawMessage) (secrets.Manager, error) {
		return b64.NewBase64SecretsManager(), nil
	})
	mp = mp.Add("passphrase", func(state json.RawMessage) (secrets.Manager, error) {
		return passphrase.NewPromptingPassphraseSecretsManagerFromState(t.Context(), state)
	})

	var stdout bytes.Buffer

	stateMoveCmd := stateMoveCmd{
		Yes:       true,
		Stdout:    &stdout,
		Colorizer: colors.Never,
	}

	err = stateMoveCmd.Run(ctx, sourceStack, destStack, []string{string(sourceResources[2].URN)}, mp, mp)
	//nolint:lll
	assert.ErrorContains(t, err, "destination stack has no secret manager. To move resources either initialize the stack with a secret manager, or run the pulumi state move command from the destination project directory")

	sourceSnapshot, err := sourceStack.Snapshot(ctx, mp)
	require.NoError(t, err)

	destStack, err = b.GetStack(ctx, destRef)
	require.NoError(t, err)

	destSnapshot, err := destStack.Snapshot(ctx, mp)
	require.NoError(t, err)

	// Expect no resources to be moved
	require.Len(t, sourceSnapshot.Resources, 3)
	assert.Nil(t, destSnapshot)
}

func TestMoveSecretNotInDestProjectDir(t *testing.T) {
	providerURN := resource.NewURN("sourceStack", "test", "", "pulumi:providers:a", "default_1_0_0")
	sourceResources := []*pkgresource.State{
		{
			URN:  resource.DefaultRootStackURN("sourceStack", "test"),
			Type: "pulumi:pulumi:Stack",
		},
		{
			URN:    providerURN,
			Type:   "pulumi:providers:a::default_1_0_0",
			ID:     "provider_id",
			Custom: true,
			Parent: resource.DefaultRootStackURN("sourceStack", "test"),
		},
		{
			URN:      resource.NewURN("sourceStack", "test", "", "a:b:c", "name"),
			Type:     "a:b:c",
			Provider: string(providerURN) + "::provider_id",
			Parent:   resource.DefaultRootStackURN("sourceStack", "test"),
			Outputs: property.NewMap(map[string]property.Value{
				"secret": property.New("secret").WithSecret(true),
			}),
		},
	}

	ctx := t.Context()
	tmpDir := t.TempDir()

	b, err := diy.New(ctx, diagtest.LogSink(t), "file://"+filepath.ToSlash(tmpDir), nil)
	require.NoError(t, err)

	sourceStackName := "organization/test/sourceStack"
	sourceStack := createStackWithResources(t, b, sourceStackName, sourceResources)

	destStackName := "organization/anotherproject/destStack"
	destRef, err := b.ParseStackReference(destStackName)
	require.NoError(t, err)

	destStack, err := b.CreateStack(ctx, destRef, "", nil, nil)
	require.NoError(t, err)

	mp := &secrets.MockProvider{}
	mp = mp.Add("b64", func(_ json.RawMessage) (secrets.Manager, error) {
		return b64.NewBase64SecretsManager(), nil
	})
	mp = mp.Add("passphrase", func(state json.RawMessage) (secrets.Manager, error) {
		return passphrase.NewPromptingPassphraseSecretsManagerFromState(t.Context(), state)
	})

	t.Chdir(tmpDir)

	t.Setenv("PULUMI_CONFIG_PASSPHRASE", "test")
	// Set up dummy project in this directory
	err = os.WriteFile("Pulumi.yaml", []byte(`
name: yetanotherproject
runtime: mock
`), 0o600)
	require.NoError(t, err)

	var stdout bytes.Buffer

	stateMoveCmd := stateMoveCmd{
		Yes:       true,
		Stdout:    &stdout,
		Colorizer: colors.Never,
	}

	err = stateMoveCmd.Run(ctx, sourceStack, destStack, []string{string(sourceResources[2].URN)}, mp, mp)
	//nolint:lll
	assert.ErrorContains(t, err, "destination stack has no secret manager. To move resources either initialize the stack with a secret manager, or run the pulumi state move command from the destination project directory")

	sourceSnapshot, err := sourceStack.Snapshot(ctx, mp)
	require.NoError(t, err)

	destStack, err = b.GetStack(ctx, destRef)
	require.NoError(t, err)

	destSnapshot, err := destStack.Snapshot(ctx, mp)
	require.NoError(t, err)

	// Expect no resources to be moved
	require.Len(t, sourceSnapshot.Resources, 3)
	assert.Nil(t, destSnapshot)
}

func TestMoveProviderWithSameInputs(t *testing.T) {
	t.Parallel()

	providerURN := resource.NewURN("sourceStack", "test", "", "pulumi:providers:a", "default_1_0_0")
	sourceResources := []*pkgresource.State{
		{
			URN:    providerURN,
			Type:   "pulumi:providers:a::default_1_0_0",
			ID:     "provider_id",
			Custom: true,
			Inputs: property.NewMap(map[string]property.Value{
				"key": property.New("value"),
			}),
		},
		{
			URN:      resource.NewURN("sourceStack", "test", "", "a:b:c", "name"),
			Type:     "a:b:c",
			Provider: string(providerURN) + "::provider_id",
		},
	}

	destProviderURN := resource.NewURN("destStack", "test", "", "pulumi:providers:a", "default_1_0_0")
	destResources := []*pkgresource.State{
		{
			URN:    destProviderURN,
			Type:   "pulumi:providers:a::default_1_0_0",
			ID:     "another_provider_id",
			Custom: true,
			Inputs: property.NewMap(map[string]property.Value{
				"key": property.New("value"),
			}),
		},
	}

	sourceSnapshot, destSnapshot, stdout := runMoveWithDestResources(
		t, sourceResources, destResources, []string{string(sourceResources[1].URN)},
	)

	//nolint:lll
	expectedStdout := `Planning to move the following resources from organization/test/sourceStack to organization/test/destStack:

  - urn:pulumi:sourceStack::test::a:b:c::name

Successfully moved resources from organization/test/sourceStack to organization/test/destStack
`
	assert.Equal(t, expectedStdout, stdout.String())

	require.Len(t, sourceSnapshot.Resources, 1) // Only the provider should remain in the source stack

	require.Len(t, destSnapshot.Resources, 3) // We expect the root stack, the provider, and the moved resource
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::pulumi:pulumi:Stack::test-destStack"),
		destSnapshot.Resources[0].URN)
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::pulumi:providers:a::default_1_0_0"),
		destSnapshot.Resources[1].URN)
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::a:b:c::name"),
		destSnapshot.Resources[2].URN)
	assert.Equal(t, "urn:pulumi:destStack::test::pulumi:providers:a::default_1_0_0::another_provider_id",
		destSnapshot.Resources[2].Provider)
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::pulumi:pulumi:Stack::test-destStack"),
		destSnapshot.Resources[2].Parent)
}

// TODO: Add a test checking the error text for when the reverting to the original destination state fails.
// See https://github.com/pulumi/pulumi/pull/17208/files#diff-cbb48e4e8470d1946c5073f9d6ece05f454b340cc66ca4d9fbf7901e0a8b5c47L1330
//
//nolint:lll // The link is too long
func TestMoveLockedBackendRevertsDestination(t *testing.T) {
	t.Parallel()

	providerURN := resource.NewURN("sourceStack", "test", "", "pulumi:providers:a", "default_1_0_0")
	sourceResources := []*pkgresource.State{
		{
			URN:  resource.DefaultRootStackURN("sourceStack", "test"),
			Type: "pulumi:pulumi:Stack",
		},
		{
			URN:    providerURN,
			Type:   "pulumi:providers:a::default_1_0_0",
			ID:     "provider_id",
			Custom: true,
			Parent: resource.DefaultRootStackURN("sourceStack", "test"),
		},
		{
			URN:      resource.NewURN("sourceStack", "test", "", "a:b:c", "name"),
			Type:     "a:b:c",
			Provider: string(providerURN) + "::provider_id",
		},
		{
			URN:      resource.NewURN("sourceStack", "test", "a:b:c", "a:b:c", "name2"),
			Type:     "a:b:c",
			Provider: string(providerURN) + "::provider_id",
			Parent:   resource.NewURN("sourceStack", "test", "", "a:b:c", "name"),
		},
	}

	ctx := t.Context()
	tmpDir := t.TempDir()

	b, err := diy.New(ctx, diagtest.LogSink(t), "file://"+filepath.ToSlash(tmpDir), nil)
	require.NoError(t, err)

	sourceStackName := "organization/test/sourceStack"
	sourceStack := createStackWithResources(t, b, sourceStackName, sourceResources)

	destStackName := "organization/anotherproject/destStack"
	destStack := createStackWithResources(t, b, destStackName, []*pkgresource.State{})

	mp := &secrets.MockProvider{}
	mp = mp.Add("b64", func(_ json.RawMessage) (secrets.Manager, error) {
		return b64.NewBase64SecretsManager(), nil
	})

	var stdout bytes.Buffer

	stateMoveCmd := stateMoveCmd{
		Yes:       true,
		Stdout:    &stdout,
		Colorizer: colors.Never,
	}

	lockingB, err := diy.New(ctx, diagtest.LogSink(t), "file://"+filepath.ToSlash(tmpDir), nil)
	require.NoError(t, err)

	err = lockingB.Lock(ctx, sourceStack.Ref())
	require.NoError(t, err)

	err = stateMoveCmd.Run(ctx, sourceStack, destStack, []string{string(sourceResources[2].URN)}, mp, mp)
	assert.ErrorContains(t, err, "None of the resources have been moved.  Please fix the error and try again")

	sourceStack, err = b.GetStack(ctx, sourceStack.Ref())
	require.NoError(t, err)
	sourceSnapshot, err := sourceStack.Snapshot(ctx, mp)
	require.NoError(t, err)

	destStack, err = b.GetStack(ctx, destStack.Ref())
	require.NoError(t, err)
	destSnapshot, err := destStack.Snapshot(ctx, mp)
	require.NoError(t, err)

	require.Len(t, destSnapshot.Resources, 0)

	require.Len(t, sourceSnapshot.Resources, 4)
	assert.Equal(t, urn.URN("urn:pulumi:sourceStack::test::pulumi:pulumi:Stack::test-sourceStack"),
		sourceSnapshot.Resources[0].URN)
	assert.Equal(t, urn.URN("urn:pulumi:sourceStack::test::pulumi:providers:a::default_1_0_0"),
		sourceSnapshot.Resources[1].URN)
	assert.Equal(t, urn.URN("urn:pulumi:sourceStack::test::a:b:c::name"),
		sourceSnapshot.Resources[2].URN)
	assert.Equal(t, urn.URN("urn:pulumi:sourceStack::test::a:b:c$a:b:c::name2"),
		sourceSnapshot.Resources[3].URN)
}

// Test that when a resource is moved and it has a provider as parent, the provider is still
// treated as a normal provider, and not as parent. This means its children are not moved by default.
func TestProviderParentsAreTreatedAsProviders(t *testing.T) {
	t.Parallel()

	providerURN := resource.NewURN("sourceStack", "test", "", "pulumi:providers:a", "default_1_0_0")
	sourceResources := []*pkgresource.State{
		{
			URN:  resource.DefaultRootStackURN("sourceStack", "test"),
			Type: "pulumi:pulumi:Stack",
		},
		{
			URN:    providerURN,
			Type:   "pulumi:providers:a::default_1_0_0",
			ID:     "provider_id",
			Parent: resource.DefaultRootStackURN("sourceStack", "test"),
			Custom: true,
		},
		{
			URN:      resource.NewURN("sourceStack", "test", "", "a:b:c", "name"),
			Type:     "a:b:c",
			Provider: string(providerURN) + "::provider_id",
			Parent:   resource.URN(string(providerURN)),
		},
		{
			URN:      resource.NewURN("sourceStack", "test", "pulumi:providers:a", "a:b:c", "name2"),
			Type:     "a:b:c",
			Provider: string(providerURN) + "::provider_id",
			Parent:   resource.URN(string(providerURN)),
		},
	}

	sourceSnapshot, destSnapshot, stdout := runMoveWithOptions(
		t, sourceResources, []string{string(sourceResources[2].URN)},
		&MoveOptions{IncludeParents: true},
	)

	assert.Contains(t, stdout.String(),
		"Planning to move the following resources from organization/test/sourceStack to organization/test/destStack:\n\n"+
			"  - urn:pulumi:sourceStack::test::a:b:c::name")

	// The root stack, provider and "name2" should remain in the source stack
	require.Len(t, sourceSnapshot.Resources, 3)

	require.Len(t, destSnapshot.Resources, 3) // We expect the root stack, the provider, and the moved resources
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::pulumi:pulumi:Stack::test-destStack"),
		destSnapshot.Resources[0].URN)
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::pulumi:providers:a::default_1_0_0"),
		destSnapshot.Resources[1].URN)
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::a:b:c::name"),
		destSnapshot.Resources[2].URN)
	assert.Equal(t, "urn:pulumi:destStack::test::pulumi:providers:a::default_1_0_0::provider_id",
		destSnapshot.Resources[2].Provider)
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::pulumi:pulumi:Stack::test-destStack"),
		destSnapshot.Resources[2].Parent)
}

// Regression test for #22093: when a provider is copied to the destination stack,
// its dependencies on resources that remain in the source stack must be removed.
func TestMoveBreaksCopiedProviderDependenciesToRemainingSourceResources(t *testing.T) {
	t.Parallel()

	sourceRootURN := resource.DefaultRootStackURN("sourceStack", "test")
	providerURN := resource.NewURN("sourceStack", "test", "", "pulumi:providers:a", "default_1_0_0")
	remainingURN := resource.NewURN("sourceStack", "test", "", "a:b:c", "remaining")
	moveURN := resource.NewURN("sourceStack", "test", "", "a:b:c", "moveMe")

	sourceResources := []*pkgresource.State{
		{
			URN:  sourceRootURN,
			Type: sourceRootURN.Type(),
		},
		{
			URN:    remainingURN,
			Type:   remainingURN.Type(),
			Parent: sourceRootURN,
		},
		{
			URN:          providerURN,
			Type:         providerURN.Type(),
			ID:           "provider_id",
			Parent:       sourceRootURN,
			Custom:       true,
			Dependencies: []resource.URN{remainingURN},
		},
		{
			URN:      moveURN,
			Type:     moveURN.Type(),
			Provider: string(providerURN) + "::provider_id",
			Parent:   sourceRootURN,
		},
	}

	sourceSnapshot, destSnapshot, stdout := runMove(t, sourceResources, []string{string(moveURN)})

	require.Len(t, sourceSnapshot.Resources, 3)
	require.Len(t, destSnapshot.Resources, 3)
	assert.Equal(t, urn.URN("urn:pulumi:destStack::test::pulumi:providers:a::default_1_0_0"),
		destSnapshot.Resources[1].URN)
	assert.Empty(t, destSnapshot.Resources[1].Dependencies)
	assert.Contains(t, stdout.String(),
		"The following resources being moved to organization/test/destStack have "+
			"dependencies on resources in organization/test/sourceStack:\n\n"+
			"  - urn:pulumi:sourceStack::test::pulumi:providers:a::default_1_0_0 has "+
			"a dependency on urn:pulumi:sourceStack::test::a:b:c::remaining")
}

func TestStateMoveExtensionBlobs(t *testing.T) {
	t.Parallel()

	providerURN := resource.NewURN("sourceStack", "test", "", "pulumi:providers:extbase", "default_1_0_0")
	provider := &pkgresource.State{
		URN: providerURN, Type: "pulumi:providers:extbase::default_1_0_0", ID: "provider_id", Custom: true,
	}
	greeting := func(name, ref string) *pkgresource.State {
		return &pkgresource.State{
			URN:          resource.NewURN("sourceStack", "test", "", "extbase:index:Greeting", name),
			Type:         "extbase:index:Greeting",
			Provider:     string(providerURN) + "::provider_id",
			ExtensionRef: pkgresource.ExtensionRef(ref),
		}
	}

	cases := []struct {
		name          string
		stayBehindRef string
		moveRef       string
		exts          map[apitype.ExtensionRef]apitype.Extension
		sourceHas     []string
		sourceLacks   []string
		destHas       []string
		destLacks     []string
	}{
		{
			name:          "shared_blob_stays_on_source_and_copies_to_dest",
			stayBehindRef: "ext-blob-1",
			moveRef:       "ext-blob-1",
			exts: map[apitype.ExtensionRef]apitype.Extension{
				"ext-blob-1": {Name: "myext", Version: "1.0.0", Value: []byte("Hello")},
			},
			sourceHas: []string{"ext-blob-1"},
			destHas:   []string{"ext-blob-1"},
		},
		{
			name:          "unreferenced_blob_is_pruned_from_source",
			stayBehindRef: "ext-kept",
			moveRef:       "ext-moved",
			exts: map[apitype.ExtensionRef]apitype.Extension{
				"ext-kept":  {Name: "keep", Version: "1.0.0", Value: []byte("Hi")},
				"ext-moved": {Name: "move", Version: "1.0.0", Value: []byte("Bye")},
			},
			sourceHas:   []string{"ext-kept"},
			sourceLacks: []string{"ext-moved"},
			destHas:     []string{"ext-moved"},
			destLacks:   []string{"ext-kept"},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			ctx := t.Context()
			sm := b64.NewBase64SecretsManager()
			b, err := diy.New(ctx, diagtest.LogSink(t), "file://"+filepath.ToSlash(t.TempDir()), nil)
			require.NoError(t, err)

			importStack := func(
				name string, resources []*pkgresource.State, exts map[apitype.ExtensionRef]apitype.Extension,
			) backend.Stack {
				snap := deploy.NewSnapshot(deploy.Manifest{}, sm, resources, nil, deploy.SnapshotMetadata{}, nil, exts)
				udep, err := stack.SerializeUntypedDeployment(ctx, snap, nil)
				require.NoError(t, err)
				ref, err := b.ParseStackReference(name)
				require.NoError(t, err)
				s, err := b.CreateStack(ctx, ref, "", nil, nil)
				require.NoError(t, err)
				require.NoError(t, b.ImportDeployment(ctx, s, udep))
				return s
			}

			moveMe := greeting("moveMe", c.moveRef)
			source := importStack("organization/test/sourceStack",
				[]*pkgresource.State{provider, greeting("stayBehind", c.stayBehindRef), moveMe}, c.exts)
			dest := importStack("organization/test/destStack", nil, nil)

			mp := &secrets.MockProvider{}
			mp = mp.Add("b64", func(_ json.RawMessage) (secrets.Manager, error) { return sm, nil })

			cmd := stateMoveCmd{Yes: true, Stdout: &bytes.Buffer{}, Colorizer: colors.Never}
			require.NoError(t, cmd.Run(ctx, source, dest, []string{string(moveMe.URN)}, mp, mp))

			sourceSnap, err := source.Snapshot(ctx, mp)
			require.NoError(t, err)
			destSnap, err := dest.Snapshot(ctx, mp)
			require.NoError(t, err)

			for _, ref := range c.sourceHas {
				assert.Contains(t, sourceSnap.Extensions, apitype.ExtensionRef(ref),
					"source must retain a referenced blob")
			}
			for _, ref := range c.sourceLacks {
				assert.NotContains(t, sourceSnap.Extensions, apitype.ExtensionRef(ref),
					"source must drop a blob no longer referenced after the move")
			}
			for _, ref := range c.destHas {
				assert.Contains(t, destSnap.Extensions, apitype.ExtensionRef(ref),
					"destination must receive the moved resource's blob")
			}
			for _, ref := range c.destLacks {
				assert.NotContains(t, destSnap.Extensions, apitype.ExtensionRef(ref),
					"destination must not receive an unrelated blob")
			}
		})
	}
}

func globTestResources() []*pkgresource.State {
	providerURN := resource.NewURN("sourceStack", "test", "", "pulumi:providers:a", "default_1_0_0")
	provider := string(providerURN) + "::provider_id"
	componentURN := resource.NewURN("sourceStack", "test", "", "a:b:component", "comp")
	return []*pkgresource.State{
		{URN: providerURN, Type: "pulumi:providers:a::default_1_0_0", ID: "provider_id", Custom: true},
		{URN: resource.NewURN("sourceStack", "test", "", "a:b:c", "one"), Type: "a:b:c", Provider: provider},
		{URN: resource.NewURN("sourceStack", "test", "", "a:b:c", "two"), Type: "a:b:c", Provider: provider},
		{URN: resource.NewURN("sourceStack", "test", "", "x:y:z", "other"), Type: "x:y:z", Provider: provider},
		{URN: componentURN, Type: "a:b:component"},
		{
			URN:      resource.NewURN("sourceStack", "test", "a:b:component", "a:b:c", "child"),
			Type:     "a:b:c",
			Provider: provider,
			Parent:   componentURN,
		},
	}
}

func runMoveError(
	t *testing.T, sourceResources []*pkgresource.State, args []string, options *MoveOptions,
) (*deploy.Snapshot, error) {
	ctx := t.Context()
	b, err := diy.New(ctx, diagtest.LogSink(t), "file://"+filepath.ToSlash(t.TempDir()), nil)
	require.NoError(t, err)

	sourceStack := createStackWithResources(t, b, "organization/test/sourceStack", sourceResources)
	destStack := createStackWithResources(t, b, "organization/test/destStack", nil)

	mp := (&secrets.MockProvider{}).Add("b64", func(_ json.RawMessage) (secrets.Manager, error) {
		return b64.NewBase64SecretsManager(), nil
	})

	cmd := stateMoveCmd{
		Yes: true, Stdout: new(bytes.Buffer), Colorizer: colors.Never,
		Excludes: options.Excludes,
	}
	runErr := cmd.Run(ctx, sourceStack, destStack, args, mp, mp)

	sourceSnapshot, err := sourceStack.Snapshot(ctx, mp)
	require.NoError(t, err)
	return sourceSnapshot, runErr
}

func TestMoveWithGlob(t *testing.T) {
	t.Parallel()

	sourceSnapshot, destSnapshot, _ := runMove(t, globTestResources(),
		[]string{"urn:pulumi:sourceStack::test::a:b:c::*"})

	require.Equal(t, []urn.URN{
		"urn:pulumi:sourceStack::test::pulumi:providers:a::default_1_0_0",
		"urn:pulumi:sourceStack::test::x:y:z::other",
		"urn:pulumi:sourceStack::test::a:b:component::comp",
		"urn:pulumi:sourceStack::test::a:b:component$a:b:c::child",
	}, snapshotURNs(sourceSnapshot))
	require.Equal(t, []urn.URN{
		"urn:pulumi:destStack::test::pulumi:pulumi:Stack::test-destStack",
		"urn:pulumi:destStack::test::pulumi:providers:a::default_1_0_0",
		"urn:pulumi:destStack::test::a:b:c::one",
		"urn:pulumi:destStack::test::a:b:c::two",
	}, snapshotURNs(destSnapshot))
}

func TestMoveWithDoubleStarGlobSkipsProviders(t *testing.T) {
	t.Parallel()

	sourceSnapshot, destSnapshot, stdout := runMove(t, globTestResources(), []string{"**"})

	require.NotContains(t, stdout.String(), "warning")
	require.Equal(t, []urn.URN{
		"urn:pulumi:sourceStack::test::pulumi:providers:a::default_1_0_0",
	}, snapshotURNs(sourceSnapshot))
	require.Len(t, destSnapshot.Resources, 7)
}

func TestMoveWithUnmatchedGlobWarns(t *testing.T) {
	t.Parallel()

	_, destSnapshot, stdout := runMove(t, globTestResources(),
		[]string{"urn:pulumi:sourceStack::test::a:b:c::one", "urn:pulumi:sourceStack::test::nope:*::*"})

	require.Contains(t, stdout.String(),
		"warning: Resource urn:pulumi:sourceStack::test::nope:*::* not found in source stack")
	require.Len(t, destSnapshot.Resources, 3)
}

func TestMoveProviderLiteralStillErrors(t *testing.T) {
	t.Parallel()

	_, err := runMoveError(t, globTestResources(),
		[]string{"urn:pulumi:sourceStack::test::pulumi:providers:a::default_1_0_0"}, &MoveOptions{})
	require.ErrorContains(t, err, "cannot move providers")
}

func TestMoveWithExclude(t *testing.T) {
	t.Parallel()

	sourceSnapshot, destSnapshot, _ := runMoveWithOptions(t, globTestResources(), []string{"**"}, &MoveOptions{
		Excludes: []string{"urn:pulumi:sourceStack::test::a:b:c::two", "**component**"},
	})

	require.Equal(t, []urn.URN{
		"urn:pulumi:sourceStack::test::pulumi:providers:a::default_1_0_0",
		"urn:pulumi:sourceStack::test::a:b:c::two",
		"urn:pulumi:sourceStack::test::a:b:component::comp",
		"urn:pulumi:sourceStack::test::a:b:component$a:b:c::child",
	}, snapshotURNs(sourceSnapshot))
	require.Equal(t, []urn.URN{
		"urn:pulumi:destStack::test::pulumi:pulumi:Stack::test-destStack",
		"urn:pulumi:destStack::test::pulumi:providers:a::default_1_0_0",
		"urn:pulumi:destStack::test::a:b:c::one",
		"urn:pulumi:destStack::test::x:y:z::other",
	}, snapshotURNs(destSnapshot))
}

func TestMoveWithExcludeDoesNotCopyUnusedProvider(t *testing.T) {
	t.Parallel()

	resources := globTestResources()
	otherProviderURN := resource.NewURN("sourceStack", "test", "", "pulumi:providers:x", "default_1_0_0")
	resources = append([]*pkgresource.State{
		{URN: otherProviderURN, Type: "pulumi:providers:x::default_1_0_0", ID: "x_id", Custom: true},
	}, resources...)
	resources[4].Provider = string(otherProviderURN) + "::x_id"

	_, destSnapshot, _ := runMoveWithOptions(t, resources,
		[]string{"urn:pulumi:sourceStack::test::*:*:*::*"}, &MoveOptions{
			Excludes: []string{"urn:pulumi:sourceStack::test::x:y:z::*"},
		})

	require.NotContains(t, snapshotURNs(destSnapshot),
		urn.URN("urn:pulumi:destStack::test::pulumi:providers:x::default_1_0_0"))
}

func TestMoveExcludeChildOfMovedParentErrors(t *testing.T) {
	t.Parallel()

	sourceSnapshot, err := runMoveError(t, globTestResources(),
		[]string{"urn:pulumi:sourceStack::test::a:b:component::comp"}, &MoveOptions{
			Excludes: []string{"urn:pulumi:sourceStack::test::a:b:component$a:b:c::child"},
		})
	require.ErrorContains(t, err, "cannot exclude urn:pulumi:sourceStack::test::a:b:component$a:b:c::child "+
		"because its parent urn:pulumi:sourceStack::test::a:b:component::comp is being moved")
	require.Len(t, sourceSnapshot.Resources, 6)
}

func TestMoveExcludeEverythingErrors(t *testing.T) {
	t.Parallel()

	sourceSnapshot, err := runMoveError(t, globTestResources(),
		[]string{"urn:pulumi:sourceStack::test::a:b:c::*"}, &MoveOptions{Excludes: []string{"**"}})
	require.ErrorContains(t, err, "no resources left to move after applying --exclude")
	require.Len(t, sourceSnapshot.Resources, 6)
}

func b64SecretsProvider() secrets.Provider {
	mp := &secrets.MockProvider{}
	return mp.Add("b64", func(_ json.RawMessage) (secrets.Manager, error) {
		return b64.NewBase64SecretsManager(), nil
	})
}

func applyTestResources(stackName string, names ...string) []*pkgresource.State {
	rootURN := resource.DefaultRootStackURN(tokens.QName(stackName), "test")
	providerURN := resource.NewURN(tokens.QName(stackName), "test", "", "pulumi:providers:a", "default_1_0_0")
	resources := make([]*pkgresource.State, 0, len(names)+2)
	resources = append(resources,
		&pkgresource.State{URN: rootURN, Type: "pulumi:pulumi:Stack"},
		&pkgresource.State{
			URN:    providerURN,
			Type:   "pulumi:providers:a::default_1_0_0",
			ID:     "provider_id",
			Custom: true,
			Parent: rootURN,
		})
	for _, name := range names {
		resources = append(resources, &pkgresource.State{
			URN:      resource.NewURN(tokens.QName(stackName), "test", "", "a:b:c", name),
			Type:     "a:b:c",
			ID:       resource.ID(name + "_id"),
			Custom:   true,
			Provider: string(providerURN) + "::provider_id",
			Parent:   rootURN,
		})
	}
	return resources
}

func stackURNs(t *testing.T, ctx context.Context, b diy.Backend, s backend.Stack, sp secrets.Provider) []urn.URN {
	s, err := b.GetStack(ctx, s.Ref())
	require.NoError(t, err)
	snap, err := s.Snapshot(ctx, sp)
	require.NoError(t, err)
	urns := make([]urn.URN, 0, len(snap.Resources))
	for _, res := range snap.Resources {
		urns = append(urns, res.URN)
	}
	return urns
}

func TestApplyMoves(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	tmpDir := t.TempDir()
	b, err := diy.New(ctx, diagtest.LogSink(t), "file://"+filepath.ToSlash(tmpDir), nil)
	require.NoError(t, err)

	source := createStackWithResources(
		t, b, "organization/test/sourceStack", applyTestResources("sourceStack", "one", "two", "three"))
	destB := createStackWithResources(t, b, "organization/test/destB", nil)
	destC := createStackWithResources(t, b, "organization/test/destC", nil)

	sp := b64SecretsProvider()
	var stdout bytes.Buffer
	cmd := stateMoveCmd{Yes: true, Stdout: &stdout, Colorizer: colors.Never}
	err = cmd.ApplyMoves(ctx, []stackMove{
		{
			Source: source, Dest: destB, SourceSecrets: sp, DestSecrets: sp,
			Resources: []string{
				"urn:pulumi:sourceStack::test::a:b:c::one",
				"urn:pulumi:sourceStack::test::a:b:c::two",
			},
		},
		{
			Source: destB, Dest: destC, SourceSecrets: sp, DestSecrets: sp,
			Resources: []string{"urn:pulumi:destB::test::a:b:c::two"},
		},
	})
	require.NoError(t, err)

	//nolint:lll
	expectedStdout := `Planning to move the following resources from organization/test/sourceStack to organization/test/destB:

  - urn:pulumi:sourceStack::test::a:b:c::one
  - urn:pulumi:sourceStack::test::a:b:c::two

Planning to move the following resources from organization/test/destB to organization/test/destC:

  - urn:pulumi:destB::test::a:b:c::two

Successfully moved resources from organization/test/sourceStack to organization/test/destB
Successfully moved resources from organization/test/destB to organization/test/destC
`
	require.Equal(t, expectedStdout, stdout.String())

	require.Equal(t, []urn.URN{
		"urn:pulumi:sourceStack::test::pulumi:pulumi:Stack::test-sourceStack",
		"urn:pulumi:sourceStack::test::pulumi:providers:a::default_1_0_0",
		"urn:pulumi:sourceStack::test::a:b:c::three",
	}, stackURNs(t, ctx, b, source, sp))
	require.Equal(t, []urn.URN{
		"urn:pulumi:destB::test::pulumi:pulumi:Stack::test-destB",
		"urn:pulumi:destB::test::pulumi:providers:a::default_1_0_0",
		"urn:pulumi:destB::test::a:b:c::one",
	}, stackURNs(t, ctx, b, destB, sp))
	require.Equal(t, []urn.URN{
		"urn:pulumi:destC::test::pulumi:pulumi:Stack::test-destC",
		"urn:pulumi:destC::test::pulumi:providers:a::default_1_0_0",
		"urn:pulumi:destC::test::a:b:c::two",
	}, stackURNs(t, ctx, b, destC, sp))
}

func TestApplyMovesConflictLeavesStacksUnchanged(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	tmpDir := t.TempDir()
	b, err := diy.New(ctx, diagtest.LogSink(t), "file://"+filepath.ToSlash(tmpDir), nil)
	require.NoError(t, err)

	source := createStackWithResources(
		t, b, "organization/test/sourceStack", applyTestResources("sourceStack", "one", "two", "three"))
	destB := createStackWithResources(t, b, "organization/test/destB", nil)
	destC := createStackWithResources(t, b, "organization/test/destC", nil)

	sp := b64SecretsProvider()
	cmd := stateMoveCmd{Yes: true, Colorizer: colors.Never}
	err = cmd.ApplyMoves(ctx, []stackMove{
		{
			Source: source, Dest: destB, SourceSecrets: sp, DestSecrets: sp,
			Resources: []string{"urn:pulumi:sourceStack::test::a:b:c::one"},
		},
		{
			Source: source, Dest: destC, SourceSecrets: sp, DestSecrets: sp,
			Resources: []string{"urn:pulumi:sourceStack::test::a:b:c::one"},
		},
	})
	require.ErrorContains(t, err, "no resources found to move")

	require.Len(t, stackURNs(t, ctx, b, source, sp), 5)
	require.Empty(t, stackURNs(t, ctx, b, destB, sp))
	require.Empty(t, stackURNs(t, ctx, b, destC, sp))
}

func TestApplyMovesRestoresWrittenStacksOnFailure(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	tmpDir := t.TempDir()
	b, err := diy.New(ctx, diagtest.LogSink(t), "file://"+filepath.ToSlash(tmpDir), nil)
	require.NoError(t, err)

	source := createStackWithResources(
		t, b, "organization/test/sourceStack", applyTestResources("sourceStack", "one", "two", "three"))
	destB := createStackWithResources(t, b, "organization/test/destB", nil)
	destC := createStackWithResources(t, b, "organization/test/destC", nil)

	lockingB, err := diy.New(ctx, diagtest.LogSink(t), "file://"+filepath.ToSlash(tmpDir), nil)
	require.NoError(t, err)
	require.NoError(t, lockingB.Lock(ctx, source.Ref()))

	sp := b64SecretsProvider()
	cmd := stateMoveCmd{Yes: true, Colorizer: colors.Never}
	err = cmd.ApplyMoves(ctx, []stackMove{
		{
			Source: source, Dest: destB, SourceSecrets: sp, DestSecrets: sp,
			Resources: []string{"urn:pulumi:sourceStack::test::a:b:c::one"},
		},
		{
			Source: source, Dest: destC, SourceSecrets: sp, DestSecrets: sp,
			Resources: []string{"urn:pulumi:sourceStack::test::a:b:c::two"},
		},
	})
	require.ErrorContains(t, err, "None of the resources have been moved.  Please fix the error and try again")

	require.Len(t, stackURNs(t, ctx, b, source, sp), 5)
	require.Empty(t, stackURNs(t, ctx, b, destB, sp))
	require.Empty(t, stackURNs(t, ctx, b, destC, sp))
}

func TestStageMoves(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	tmpDir := t.TempDir()
	b, err := diy.New(ctx, diagtest.LogSink(t), "file://"+filepath.ToSlash(tmpDir), nil)
	require.NoError(t, err)

	source := createStackWithResources(t, b, "organization/test/sourceStack", nil)
	destB := createStackWithResources(t, b, "organization/test/destB", nil)
	destC := createStackWithResources(t, b, "organization/other/destC", nil)

	path := filepath.Join(tmpDir, "moves.yaml")
	var stdout bytes.Buffer

	cmd := stateMoveCmd{Stdout: &stdout, Colorizer: colors.Never}
	require.NoError(t, cmd.Stage(path, source, destB, []string{"urn:pulumi:sourceStack::test::a:b:c::one"}))

	cmd = stateMoveCmd{
		Stdout:    &stdout,
		Colorizer: colors.Never,
		Force:     true,
		NewParent: "urn:pulumi:destC::other::a:b:c::parent",
		Excludes:  []string{"urn:pulumi:sourceStack::test::a:b:c::three"},
	}
	require.NoError(t, cmd.Stage(path, source, destC, []string{
		"urn:pulumi:sourceStack::test::a:b:c::two",
		"urn:pulumi:sourceStack::test::a:b:c::t*",
	}))

	contents, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, `operations:
    - move:
        source: organization/test/sourceStack
        dest: organization/test/destB
        resources:
            - urn:pulumi:sourceStack::test::a:b:c::one
        force: false
    - move:
        source: organization/test/sourceStack
        dest: organization/other/destC
        resources:
            - urn:pulumi:sourceStack::test::a:b:c::two
            - urn:pulumi:sourceStack::test::a:b:c::t*
        exclude:
            - urn:pulumi:sourceStack::test::a:b:c::three
        parent: urn:pulumi:destC::other::a:b:c::parent
        force: true
`, string(contents))

	//nolint:lll
	expectedStdout := `Staged moving the following resources from organization/test/sourceStack to organization/test/destB in ` + path + `:

  - urn:pulumi:sourceStack::test::a:b:c::one

Run ` + "`pulumi state apply " + path + "`" + ` to perform all staged operations
Staged moving the following resources from organization/test/sourceStack to organization/other/destC in ` + path + `:

  - urn:pulumi:sourceStack::test::a:b:c::two
  - urn:pulumi:sourceStack::test::a:b:c::t*

Excluding:

  - urn:pulumi:sourceStack::test::a:b:c::three

Run ` + "`pulumi state apply " + path + "`" + ` to perform all staged operations
`
	require.Equal(t, expectedStdout, stdout.String())

	sourceSnapshot, err := source.Snapshot(ctx, b64SecretsProvider())
	require.NoError(t, err)
	require.Empty(t, sourceSnapshot.Resources)
}

func TestStageRejectsUnknownFields(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		contents string
		err      string
	}{
		{"unknown top-level field", "version: 2\noperations: []\n", "field version not found"},
		{"unknown operation", "operations:\n  - delete:\n      stack: a\n", "field delete not found"},
		{
			"unknown move field",
			"operations:\n  - move:\n      source: a\n      dest: b\n      resources: [u]\n      newOption: true\n",
			"field newOption not found",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			ctx := t.Context()
			tmpDir := t.TempDir()
			b, err := diy.New(ctx, diagtest.LogSink(t), "file://"+filepath.ToSlash(tmpDir), nil)
			require.NoError(t, err)
			source := createStackWithResources(t, b, "organization/test/sourceStack", nil)
			dest := createStackWithResources(t, b, "organization/test/destStack", nil)

			path := filepath.Join(tmpDir, "moves.yaml")
			require.NoError(t, os.WriteFile(path, []byte(c.contents), 0o600))

			cmd := stateMoveCmd{Stdout: &bytes.Buffer{}, Colorizer: colors.Never}
			err = cmd.Stage(path, source, dest, []string{"urn:pulumi:sourceStack::test::a:b:c::one"})
			require.ErrorContains(t, err, c.err)

			contents, err := os.ReadFile(path)
			require.NoError(t, err)
			require.Equal(t, c.contents, string(contents))
		})
	}
}
