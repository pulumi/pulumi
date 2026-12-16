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

// Package apitype contains the full set of "exchange types" that are serialized and sent across separately versionable
// boundaries, including service APIs, plugins, and file formats.  As a result, we must consider the versioning impacts
// for each change we make to types within this package.  In general, this means the following:
//
//  1. DO NOT take anything away
//  2. DO NOT change processing rules
//  3. DO NOT make optional things required
//  4. DO make anything new be optional
//
// In the event that this is not possible, a breaking change is implied.  The preferred approach is to never make
// breaking changes.  If that isn't possible, the next best approach is to support both the old and new formats
// side-by-side (for instance, by using a union type for the property in question).
//
// New Pulumi Cloud API types do not belong in this package.  Use the generated types from
// github.com/pulumi/pulumi-cloud-sdk/go/apitype instead.
//
//nolint:lll
package apitype

import (
	"crypto/sha256"
	_ "embed" // for embedded schemas
	"encoding/json"
	"fmt"
	"time"

	"github.com/blang/semver"
	"github.com/pulumi/pulumi/sdk/v3/go/common/providers"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource/config"
	"github.com/pulumi/pulumi/sdk/v3/go/common/tokens"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
)

//go:embed deployments.json
var deploymentSchema string

// DeploymentSchemaID is the $id for the deployment schema.
const DeploymentSchemaID = "https://github.com/pulumi/pulumi/blob/master/sdk/go/common/apitype/deployments.json"

// DeploymentSchema returns a JSON schema that can be used to validate serialized deployments (i.e. `UntypedDeployment`
// objects).
func DeploymentSchema() string {
	return deploymentSchema
}

//go:embed resources.json
var resourceSchema string

// ResourceSchemaID is the $id for the deployment schema.
const ResourceSchemaID = "https://github.com/pulumi/pulumi/blob/master/sdk/go/common/apitype/resources.json"

// ResourceSchema returns a JSON schema that can be used to validate serialized resource values (e.g. `ResourceV3`).
func ResourceSchema() string {
	return resourceSchema
}

//go:embed property-values.json
var propertyValueSchema string

// PropertyValueSchemaID is the $id for the property value schema.
const PropertyValueSchemaID = "https://github.com/pulumi/pulumi/blob/master/sdk/go/common/apitype/property-values.json"

// PropertyValueSchema returns a JSON schema that can be used to validate serialized property values.
func PropertyValueSchema() string {
	return propertyValueSchema
}

const (
	// DeploymentSchemaVersionCurrent is the current version of the `Deployment` schema
	// when not using features that require v4.
	DeploymentSchemaVersionCurrent = 3

	// DeploymentSchemaVersionLatest is the latest version of the `Deployment` schema, when
	// using features that require v4.
	DeploymentSchemaVersionLatest = 4
)

// VersionedCheckpoint is a version number plus a json document. The version number describes what
// version of the Checkpoint structure the Checkpoint member's json document can decode into.
type VersionedCheckpoint struct {
	Version int `json:"version"`
	// Features contains an optional list of features used by this Checkpoint. The CLI will error when reading a
	// Checkpoint that uses a feature that is not supported by that version of the CLI. This is only looked at
	// when `Version` is 4 or greater.
	Features   []string        `json:"features,omitempty"`
	Checkpoint json.RawMessage `json:"checkpoint"`
}

// CheckpointV1 is a serialized deployment target plus a record of the latest deployment.
type CheckpointV1 struct {
	// Stack is the stack to update.
	Stack tokens.QName `json:"stack" yaml:"stack"`
	// Config contains a bag of optional configuration keys/values.
	Config config.Map `json:"config,omitempty" yaml:"config,omitempty"`
	// Latest is the latest/current deployment (if an update has occurred).
	Latest *DeploymentV1 `json:"latest,omitempty" yaml:"latest,omitempty"`
}

// CheckpointV2 is the second version of the Checkpoint. It contains a newer version of
// the latest deployment.
type CheckpointV2 struct {
	// Stack is the stack to update.
	Stack tokens.QName `json:"stack" yaml:"stack"`
	// Config contains a bag of optional configuration keys/values.
	Config config.Map `json:"config,omitempty" yaml:"config,omitempty"`
	// Latest is the latest/current deployment (if an update has occurred).
	Latest *DeploymentV2 `json:"latest,omitempty" yaml:"latest,omitempty"`
}

// CheckpointV3 is the third version of the Checkpoint. It contains a newer version of
// the latest deployment.
type CheckpointV3 struct {
	// Stack is the stack to update.
	Stack tokens.QName `json:"stack" yaml:"stack"`
	// Config contains a bag of optional configuration keys/values.
	Config config.Map `json:"config,omitempty" yaml:"config,omitempty"`
	// Latest is the latest/current deployment (if an update has occurred).
	Latest *DeploymentV3 `json:"latest,omitempty" yaml:"latest,omitempty"`
}

// DeploymentV1 represents a deployment that has actually occurred. It is similar to the engine's snapshot structure,
// except that it flattens and rearranges a few data structures for serializability.
type DeploymentV1 struct {
	// Manifest contains metadata about this deployment.
	Manifest ManifestV1 `json:"manifest" yaml:"manifest"`
	// Resources contains all resources that are currently part of this stack after this deployment has finished.
	Resources []ResourceV1 `json:"resources,omitempty" yaml:"resources,omitempty"`
}

// DeploymentV2 is the second version of the Deployment. It contains newer versions of the
// Resource API type.
type DeploymentV2 struct {
	// Manifest contains metadata about this deployment.
	Manifest ManifestV1 `json:"manifest" yaml:"manifest"`
	// Resources contains all resources that are currently part of this stack after this deployment has finished.
	Resources []ResourceV2 `json:"resources,omitempty" yaml:"resources,omitempty"`
	// PendingOperations are all operations that were known by the engine to be currently executing.
	PendingOperations []OperationV1 `json:"pending_operations,omitempty" yaml:"pending_operations,omitempty"`
}

// DeploymentV3 is the third version of the Deployment. It contains newer versions of the
// Resource and Operation API types and a placeholder for a stack's secrets configuration.
// Note that both deployment schema versions 3 and 4 can be unmarshaled into DeploymentV3.
type DeploymentV3 struct {
	// Manifest contains metadata about this deployment.
	Manifest ManifestV1 `json:"manifest" yaml:"manifest"`
	// SecretsProviders is a placeholder for secret provider configuration.
	SecretsProviders *SecretsProvidersV1 `json:"secrets_providers,omitempty" yaml:"secrets_providers,omitempty"`
	// Resources contains all resources that are currently part of this stack after this deployment has finished.
	Resources []ResourceV3 `json:"resources,omitempty" yaml:"resources,omitempty"`
	// PendingOperations are all operations that were known by the engine to be currently executing.
	PendingOperations []OperationV2 `json:"pending_operations,omitempty" yaml:"pending_operations,omitempty"`
	// Metadata associated with the snapshot.
	Metadata SnapshotMetadataV1 `json:"metadata,omitempty" yaml:"metadata,omitempty"`
	// Snippets are any PCL snippets associated with the snapshot. The engine reruns these on every update to
	// produce additional resources alongside the program's. Deployments that include snippets must declare the
	// "snippets" feature so older CLIs that cannot evaluate them refuse the snapshot rather than silently
	// dropping the resources they would produce.
	Snippets []SnippetV1 `json:"snippets,omitempty" yaml:"snippets,omitempty"`
	// Extensions is a map of extension blobs
	Extensions map[ExtensionRef]Extension `json:"extensions,omitempty" yaml:"extensions,omitempty"`
}

func (snap *DeploymentV3) ToUntypedDeployment(version int, features []string) (*UntypedDeployment, error) {
	if snap == nil {
		return &UntypedDeployment{}, nil
	}
	jsonDeployment, err := json.Marshal(snap)
	if err != nil {
		return &UntypedDeployment{}, err
	}
	return &UntypedDeployment{
		Version:    version,
		Features:   features,
		Deployment: jsonDeployment,
	}, nil
}

// NormalizeURNReferences fixes up all URN references in a snapshot to use the new URNs instead of potentially-aliased
// URNs.  This will affect resources that are "old", and which would be expected to be updated to refer to the new names
// later in the deployment.  But until they are, we still want to ensure that any serialization of the snapshot uses URN
// references which do not need to be indirected through any alias lookups, and which instead refer directly to the URN
// of a resource in the resources map.
func (snap *DeploymentV3) NormalizeURNReferences() (*DeploymentV3, error) {
	if snap == nil {
		return nil, nil
	}
	aliased := make(map[resource.URN]resource.URN)
	for _, res := range snap.Resources {
		for _, alias := range res.Aliases {
			// For ease of implementation, some SDKs may end up creating the same alias to the
			// same resource multiple times.  That's fine, only error if we see the same alias,
			// but it maps to *different* resources.
			if otherURN, has := aliased[alias]; has && otherURN != res.URN {
				return nil, fmt.Errorf("two resources ('%s' and '%s') have the same alias: '%s'", otherURN, res.URN, alias)
			}
			aliased[alias] = res.URN
		}
		// If our parent has changed URN, then we need to update our URN as well.
		if parent, has := aliased[res.Parent]; has {
			if parent != "" && parent.QualifiedType() != resource.RootStackType {
				aliased[res.URN] = resource.NewURN(
					res.URN.Stack(), res.URN.Project(),
					parent.QualifiedType(), res.URN.Type(),
					res.URN.Name())
			}
		}
	}

	fixURN := func(urn resource.URN) resource.URN {
		if newURN, has := aliased[urn]; has {
			// TODO: should this recur to see if newUrn is similarly aliased?
			return newURN
		}
		return urn
	}

	fixProvider := func(provider string) string {
		if provider == "" {
			return provider
		}
		ref, err := providers.ParseReference(provider)
		contract.AssertNoErrorf(err, "malformed provider reference: %s", provider)
		newURN := fixURN(ref.URN())
		ref, err = providers.NewReference(newURN, ref.ID())
		contract.AssertNoErrorf(err, "could not create provider reference with URN %s and ID %s", newURN, ref.ID())
		return ref.String()
	}

	for i := range snap.Resources {
		res := &snap.Resources[i]

		res.URN = fixURN(res.URN)
		res.Parent = fixURN(res.Parent)
		res.Provider = fixProvider(res.Provider)

		// Rewrite the resource's dependencies.
		for j, dep := range res.Dependencies {
			res.Dependencies[j] = fixURN(dep)
		}

		// Rewrite the resource's property dependencies.
		for key, deps := range res.PropertyDependencies {
			for j, dep := range deps {
				res.PropertyDependencies[key][j] = fixURN(dep)
			}
		}

		res.DeletedWith = fixURN(res.DeletedWith)
		res.ViewOf = fixURN(res.ViewOf)
		// Remove all "Aliases" from the state. Once URN normalisation is done we don't want to write aliases out.
		if len(res.Aliases) > 0 {
			snap.Resources[i].Aliases = nil
		}
	}

	// Rewrite References on every snippet. Each value is a URN that may have been an alias for a resource that
	// is now stored under its canonical URN; updating in place keeps future updates resolving cleanly through
	// the registration observer.
	for i := range snap.Snippets {
		for k, v := range snap.Snippets[i].References {
			snap.Snippets[i].References[k] = string(fixURN(resource.URN(v)))
		}
	}

	return snap, nil
}

type SecretsProvidersV1 struct {
	Type  string          `json:"type"`
	State json.RawMessage `json:"state,omitempty"`
}

// SnapshotMetadataV1 contains metadata about a deployment snapshot.
type SnapshotMetadataV1 struct {
	// Metadata associated with any integrity error affecting the snapshot.
	IntegrityErrorMetadata *SnapshotIntegrityErrorMetadataV1 `json:"integrity_error,omitempty" yaml:"integrity_error,omitempty"`
	// Metadata about the command that last edited the snapshot outside of a deployment, if any.
	ManualEditMetadata *SnapshotManualEditMetadataV1 `json:"manual_edit,omitempty" yaml:"manual_edit,omitempty"`
}

// SnippetV1 is the serialized form of a PCL snippet stored alongside a snapshot. Snippets are evaluated by the
// engine on every update to produce additional resource registrations.
type SnippetV1 struct {
	// UUID is the stable identity of this snippet within the snapshot.
	UUID string `json:"uuid" yaml:"uuid"`
	// Name is the logical name of the resource this snippet registers.
	Name string `json:"name" yaml:"name"`
	// Type is the type token of the resource this snippet registers.
	Type string `json:"type" yaml:"type"`
	// Code is the PCL source for the body of the resource.
	Code string `json:"code" yaml:"code"`
	// Descriptor identifies the package that owns the resource type.
	Descriptor PackageDescriptorV1 `json:"descriptor" yaml:"descriptor"`
	// References declares external resources that the snippet's Code may refer to by HCL identifier. The map
	// key is the identifier used inside Code; the value is the URN of the target resource. Subject to URN
	// normalisation (aliases) on each snapshot write.
	References map[string]string `json:"references,omitempty" yaml:"references,omitempty"`
}

// PackageDescriptorV1 is the serialized form of a package descriptor for a snippet.
type PackageDescriptorV1 struct {
	// Name is the simple name of the plugin.
	Name string `json:"name" yaml:"name"`
	// Version is the optional version of the plugin.
	Version *semver.Version `json:"version,omitempty" yaml:"version,omitempty"`
	// DownloadURL is the optional URL to use when downloading the provider plugin binary.
	DownloadURL string `json:"downloadURL,omitempty" yaml:"downloadURL,omitempty"`
	// Parameterization is the optional parameterization of the package.
	Parameterization *ParameterizationDescriptorV1 `json:"parameterization,omitempty" yaml:"parameterization,omitempty"`
}

// ParameterizationDescriptorV1 is the serialized form of a parameterization for a packaged plugin.
type ParameterizationDescriptorV1 struct {
	// Name is the name of the parameterized package.
	Name string `json:"name" yaml:"name"`
	// Version is the version of the parameterized package.
	Version semver.Version `json:"version" yaml:"version"`
	// Value is the parameter value of the package.
	Value []byte `json:"value" yaml:"value"`
}

// SnapshotIntegrityErrorMetadataV1 contains metadata about a snapshot integrity error, such as the version
// and invocation of the Pulumi engine that caused it.
type SnapshotIntegrityErrorMetadataV1 struct {
	// The version of the Pulumi engine that caused the integrity error.
	Version string `json:"version,omitempty" yaml:"version,omitempty"`
	// The command/invocation of the Pulumi engine that caused the integrity error.
	Command string `json:"command,omitempty" yaml:"command,omitempty"`
	// The error message associated with the integrity error.
	Error string `json:"error,omitempty" yaml:"error,omitempty"`
	// EnvVars contains the Pulumi environment variables that were set when the integrity error occurred.
	EnvVars map[string]string `json:"env_vars,omitempty" yaml:"env_vars,omitempty"`
}

// SnapshotManualEditMetadataV1 contains metadata about a manual edit of a snapshot, such as `pulumi state delete`,
// recording the command that made it.
type SnapshotManualEditMetadataV1 struct {
	// The CLI command that edited the snapshot, e.g. "pulumi state remove".
	Command string `json:"command,omitempty" yaml:"command,omitempty"`
	// The names of the flags passed to the command, without their values.
	Flags []string `json:"flags,omitempty" yaml:"flags,omitempty"`
}

// OperationType is the type of an operation initiated by the engine. Its value indicates the type of operation
// that the engine initiated.
type OperationType string

const (
	// OperationTypeCreating is the state of resources that are being created.
	OperationTypeCreating OperationType = "creating"
	// OperationTypeUpdating is the state of resources that are being updated.
	OperationTypeUpdating OperationType = "updating"
	// OperationTypeDeleting is the state of resources that are being deleted.
	OperationTypeDeleting OperationType = "deleting"
	// OperationTypeReading is the state of resources that are being read.
	OperationTypeReading OperationType = "reading"
)

// OperationV1 represents an operation that the engine is performing. It consists of a Resource, which is the state
// that the engine used to initiate the operation, and a Status, which is a string representation of the operation
// that the engine initiated.
type OperationV1 struct {
	// Resource is the state that the engine used to initiate this operation.
	Resource ResourceV2 `json:"resource" yaml:"resource"`
	// Status is a string representation of the operation that the engine is performing.
	Type OperationType `json:"type" yaml:"type"`
}

// OperationV2 represents an operation that the engine is performing. It consists of a Resource, which is the state
// that the engine used to initiate the operation, and a Status, which is a string representation of the operation
// that the engine initiated.
type OperationV2 struct {
	// Resource is the state that the engine used to initiate this operation.
	Resource ResourceV3 `json:"resource" yaml:"resource"`
	// Status is a string representation of the operation that the engine is performing.
	Type OperationType `json:"type" yaml:"type"`
}

// UntypedDeployment contains an inner, untyped deployment structure.
type UntypedDeployment struct {
	// Version indicates the schema of the encoded deployment.
	Version int `json:"version,omitempty"`
	// Features contains an optional list of features used by this deployment. The CLI will error when reading a
	// Deployment that uses a feature that is not supported by that version of the CLI. This is only looked at
	// when `Version` is 4 or greater.
	Features []string `json:"features,omitempty"`
	// The opaque Pulumi deployment. This is conceptually of type `Deployment`, but we use `json.Message` to
	// permit round-tripping of stack contents when an older client is talking to a newer server.  If we unmarshaled
	// the contents, and then remarshaled them, we could end up losing important information.
	Deployment json.RawMessage `json:"deployment,omitempty"`
}

// TypedDeployment contains an inner, typed deployment structure.
type TypedDeployment struct {
	// Version indicates the schema of the encoded deployment.
	Version int `json:"version,omitempty"`
	// Features contains an optional list of features used by this deployment. The CLI will error when reading a
	// Deployment that uses a feature that is not supported by that version of the CLI. This is only looked at
	// when `Version` is 4 or greater.
	Features []string `json:"features,omitempty"`
	// The typed Pulumi deployment.
	Deployment *DeploymentV3 `json:"deployment,omitempty"`
}

// ResourceV1 describes a Cloud resource constructed by Pulumi.
type ResourceV1 struct {
	// URN uniquely identifying this resource.
	URN resource.URN `json:"urn" yaml:"urn"`
	// Custom is true when it is managed by a plugin.
	Custom bool `json:"custom" yaml:"custom"`
	// Delete is true when the resource should be deleted during the next update.
	Delete bool `json:"delete,omitempty" yaml:"delete,omitempty"`
	// ID is the provider-assigned resource, if any, for custom resources.
	ID resource.ID `json:"id,omitempty" yaml:"id,omitempty"`
	// Type is the resource's full type token.
	Type tokens.Type `json:"type" yaml:"type"`
	// Inputs are the input properties supplied to the provider.
	Inputs map[string]any `json:"inputs,omitempty" yaml:"inputs,omitempty"`
	// Defaults contains the default values supplied by the provider (DEPRECATED, see #637).
	Defaults map[string]any `json:"defaults,omitempty" yaml:"defaults,omitempty"`
	// Outputs are the output properties returned by the provider after provisioning.
	Outputs map[string]any `json:"outputs,omitempty" yaml:"outputs,omitempty"`
	// Parent is an optional parent URN if this resource is a child of it.
	Parent resource.URN `json:"parent,omitempty" yaml:"parent,omitempty"`
	// Protect is set to true when this resource is "protected" and may not be deleted.
	Protect bool `json:"protect,omitempty" yaml:"protect,omitempty"`
	// Dependencies contains the dependency edges to other resources that this depends on.
	Dependencies []resource.URN `json:"dependencies" yaml:"dependencies,omitempty"`
	// InitErrors is the set of errors encountered in the process of initializing resource (i.e.,
	// during create or update).
	InitErrors []string `json:"initErrors" yaml:"initErrors,omitempty"`
}

// ResourceV2 is the second version of the Resource API type. It absorbs a few breaking changes:
//  1. The deprecated `Defaults` field is removed because it is not used anywhere,
//  2. It adds an additional bool field, "External", which reflects whether or not this resource
//     exists because of a call to `ReadResource`. This is motivated by a need to store
//     resources that Pulumi does not own in the deployment.
//  3. It adds an additional string field, "Provider", that is a reference to a first-class provider
//     associated with this resource.
//
// Migrating from ResourceV1 to ResourceV2 involves:
//  1. Dropping the `Defaults` field (it should be empty anyway)
//  2. Setting the `External` field to "false", since a ResourceV1 existing for a resource
//     implies that it is owned by Pulumi. Note that since this is the default value for
//     booleans in Go, no explicit assignment needs to be made.
//  3. Setting the "Provider" field to the empty string, because V1 deployments don't have first-class providers.
type ResourceV2 struct {
	// URN uniquely identifying this resource.
	URN resource.URN `json:"urn" yaml:"urn"`
	// Custom is true when it is managed by a plugin.
	Custom bool `json:"custom" yaml:"custom"`
	// Delete is true when the resource should be deleted during the next update.
	Delete bool `json:"delete,omitempty" yaml:"delete,omitempty"`
	// ID is the provider-assigned resource, if any, for custom resources.
	ID resource.ID `json:"id,omitempty" yaml:"id,omitempty"`
	// Type is the resource's full type token.
	Type tokens.Type `json:"type" yaml:"type"`
	// Inputs are the input properties supplied to the provider.
	Inputs map[string]any `json:"inputs,omitempty" yaml:"inputs,omitempty"`
	// Outputs are the output properties returned by the provider after provisioning.
	Outputs map[string]any `json:"outputs,omitempty" yaml:"outputs,omitempty"`
	// Parent is an optional parent URN if this resource is a child of it.
	Parent resource.URN `json:"parent,omitempty" yaml:"parent,omitempty"`
	// Protect is set to true when this resource is "protected" and may not be deleted.
	Protect bool `json:"protect,omitempty" yaml:"protect,omitempty"`
	// External is set to true when the lifecycle of this resource is not managed by Pulumi.
	External bool `json:"external,omitempty" yaml:"external,omitempty"`
	// Dependencies contains the dependency edges to other resources that this depends on.
	Dependencies []resource.URN `json:"dependencies,omitempty" yaml:"dependencies,omitempty"`
	// InitErrors is the set of errors encountered in the process of initializing resource (i.e.,
	// during create or update).
	InitErrors []string `json:"initErrors,omitempty" yaml:"initErrors,omitempty"`
	// Provider is a reference to the provider that is associated with this resource.
	Provider string `json:"provider,omitempty" yaml:"provider,omitempty"`
}

// ResourceV3 is the third version of the Resource API type. It absorbs a few breaking changes:
//  1. It adds a map from input property names to the dependencies that affect that input property. This is used to
//     improve the precision of delete-before-create operations.
//  2. It adds a new boolean field, `PendingReplacement`, that marks resources that have been deleted as part of a
//     delete-before-create operation but have not yet been recreated.
//
// Migrating from ResourceV2 to ResourceV3 involves:
//  1. Populating the map from input property names to dependencies by assuming that every dependency listed in
//     `Dependencies` affects every input property.
type ResourceV3 struct {
	// URN uniquely identifying this resource.
	URN resource.URN `json:"urn" yaml:"urn"`
	// Custom is true when it is managed by a plugin.
	Custom bool `json:"custom" yaml:"custom"`
	// Delete is true when the resource should be deleted during the next update.
	Delete bool `json:"delete,omitempty" yaml:"delete,omitempty"`
	// ID is the provider-assigned resource, if any, for custom resources.
	ID resource.ID `json:"id,omitempty" yaml:"id,omitempty"`
	// Type is the resource's full type token.
	Type tokens.Type `json:"type" yaml:"type"`
	// Inputs are the input properties supplied to the provider.
	Inputs map[string]any `json:"inputs,omitempty" yaml:"inputs,omitempty"`
	// Outputs are the output properties returned by the provider after provisioning.
	Outputs map[string]any `json:"outputs,omitempty" yaml:"outputs,omitempty"`
	// Parent is an optional parent URN if this resource is a child of it.
	Parent resource.URN `json:"parent,omitempty" yaml:"parent,omitempty"`
	// Protect is set to true when this resource is "protected" and may not be deleted.
	Protect bool `json:"protect,omitempty" yaml:"protect,omitempty"`
	// Taint is set to true when we wish to force it to be replaced upon the next update.
	Taint bool `json:"taint,omitempty" yaml:"taint,omitempty"`
	// External is set to true when the lifecycle of this resource is not managed by Pulumi.
	External bool `json:"external,omitempty" yaml:"external,omitempty"`
	// Dependencies contains the dependency edges to other resources that this depends on.
	Dependencies []resource.URN `json:"dependencies,omitempty" yaml:"dependencies,omitempty"`
	// InitErrors is the set of errors encountered in the process of initializing resource (i.e.,
	// during create or update).
	InitErrors []string `json:"initErrors,omitempty" yaml:"initErrors,omitempty"`
	// Provider is a reference to the provider that is associated with this resource.
	Provider string `json:"provider,omitempty" yaml:"provider,omitempty"`
	// PropertyDependencies maps from an input property name to the set of resources that property depends on.
	PropertyDependencies map[resource.PropertyKey][]resource.URN `json:"propertyDependencies,omitempty" yaml:"property_dependencies,omitempty"`
	// PendingReplacement is used to track delete-before-replace resources that have been deleted but not yet
	// recreated.
	PendingReplacement bool `json:"pendingReplacement,omitempty" yaml:"pendingReplacement,omitempty"`
	// AdditionalSecretOutputs is a list of outputs that were explicitly marked as secret when the resource was created.
	AdditionalSecretOutputs []resource.PropertyKey `json:"additionalSecretOutputs,omitempty" yaml:"additionalSecretOutputs,omitempty"`
	// Aliases is a list of previous URNs that this resource may have had in previous deployments.
	Aliases []resource.URN `json:"aliases,omitempty" yaml:"aliases,omitempty"`
	// CustomTimeouts is a configuration block that can be used to control timeouts of CRUD operations.
	CustomTimeouts *resource.CustomTimeouts `json:"customTimeouts,omitempty" yaml:"customTimeouts,omitempty"`
	// ImportID is the import input used for imported resources.
	ImportID resource.ID `json:"importID,omitempty" yaml:"importID,omitempty"`
	// If set to True, the providers Delete method will not be called for this resource. Pulumi simply stops tracking the deleted resource.
	RetainOnDelete bool `json:"retainOnDelete,omitempty" yaml:"retainOnDelete,omitempty"`
	// If set, the providers Delete method will not be called for this resource
	// if specified resource is being deleted as well.
	DeletedWith resource.URN `json:"deletedWith,omitempty" yaml:"deletedWith,omitempty"`
	// ReplaceWith is a list of resources whose replaces will also trigger this resource's replace.
	ReplaceWith []resource.URN `json:"replaceWith,omitempty" yaml:"replaceWith,omitempty"`
	// Created tracks when the remote resource was first added to state by pulumi. Checkpoints prior to early 2023 do not include this.
	Created *time.Time `json:"created,omitempty" yaml:"created,omitempty"`
	// Modified tracks when the resource state was last altered. Checkpoints prior to early 2023 do not include this.
	Modified *time.Time `json:"modified,omitempty" yaml:"modified,omitempty"`
	// SourcePosition tracks the source location of this resource's registration
	SourcePosition string `json:"sourcePosition,omitempty" yaml:"sourcePosition,omitempty"`
	// StackTrace records the stack at the time this resource was registered
	StackTrace []StackFrameV1 `json:"stackTrace,omitempty" yaml:"stackTrace,omitempty"`
	// IgnoreChanges is a list of properties to ignore changes for.
	IgnoreChanges []string `json:"ignoreChanges,omitempty" yaml:"ignoreChanges,omitempty"`
	// HideDiff is a list of properties to hide the diff for.
	HideDiff []resource.PropertyPath `json:"hideDiff,omitempty" yaml:"hideDiff,omitempty"`
	// ReplaceOnChanges is a list of properties that if changed trigger a replace.
	ReplaceOnChanges []string `json:"replaceOnChanges,omitempty" yaml:"replaceOnChanges,omitempty"`
	// If set, the engine will diff this with the last recorded value, and trigger a replace if they are not equal.
	ReplacementTrigger any `json:"replacementTrigger,omitempty" yaml:"replacementTrigger,omitempty"`
	// RefreshBeforeUpdate indicates that this resource should always be refreshed prior to updates.
	RefreshBeforeUpdate bool `json:"refreshBeforeUpdate,omitempty" yaml:"refreshBeforeUpdate,omitempty"`
	// ViewOf is a reference to the resource that this resource is a view of.
	ViewOf resource.URN `json:"viewOf,omitempty" yaml:"viewOf,omitempty"`
	// ResourceHooks is a map of hook types to lists of hook names for the given type.
	ResourceHooks map[resource.HookType][]string `json:"resourceHooks,omitempty" yaml:"resourceHooks,omitempty"`
	// ExtensionRef is a pointer into the extensions map if any.
	ExtensionRef ExtensionRef `json:"extensionRef,omitempty" yaml:"extensionRef,omitempty"`
	// SnippetID is the UUID of the snippet that most recently registered this resource, if any.
	SnippetID string `json:"snippetID,omitempty" yaml:"snippetID,omitempty"`
}

// StackFrameOrigin classifies the code that produced a stack frame.
type StackFrameOrigin string

const (
	// StackFrameOriginUnclassified means the SDK did not classify the frame.
	StackFrameOriginUnclassified StackFrameOrigin = ""
	// StackFrameOriginPulumi identifies code in the core Pulumi SDK or its program launcher.
	StackFrameOriginPulumi StackFrameOrigin = "pulumi"
	// StackFrameOriginRuntime identifies code in the language runtime or its standard library.
	StackFrameOriginRuntime StackFrameOrigin = "runtime"
)

// StackFrameV1 captures information about a stack frame.
type StackFrameV1 struct {
	// SourcePosition contains the source position associated with the stack frame.
	SourcePosition string `json:"sourcePosition,omitempty" yaml:"sourcePosition,omitempty"`
	// Module identifies a language-level module, such as a Python or Go module or a Node.js package.
	Module string `json:"module,omitempty" yaml:"module,omitempty"`
	// Origin identifies a frame from Pulumi or the language runtime. An empty value means it is unclassified.
	Origin StackFrameOrigin `json:"origin,omitempty" yaml:"origin,omitempty"`
	// Boundary marks the start of a separately captured stack within the combined trace.
	Boundary *StackTraceBoundaryV1 `json:"boundary,omitempty" yaml:"boundary,omitempty"`
}

// StackTraceBoundaryKind describes the execution context of a stack capture.
type StackTraceBoundaryKind string

const (
	// StackTraceBoundaryKindProgram identifies a capture from the original Pulumi program.
	StackTraceBoundaryKindProgram StackTraceBoundaryKind = "program"
	// StackTraceBoundaryKindConstruct identifies a capture from inside a provider's Construct.
	StackTraceBoundaryKindConstruct StackTraceBoundaryKind = "construct"
	// StackTraceBoundaryKindCall identifies a capture from inside a provider's Call.
	StackTraceBoundaryKindCall StackTraceBoundaryKind = "call"
)

// StackTraceBoundaryV1 identifies the operation whose execution produced a captured stack section.
type StackTraceBoundaryV1 struct {
	// CallSite is the source location in this capture where the request originated.
	CallSite string `json:"callSite,omitempty" yaml:"callSite,omitempty"`
	// Kind identifies the execution context of the capture.
	Kind StackTraceBoundaryKind `json:"kind" yaml:"kind"`
	// ResourceType identifies the type of the component whose Construct was executing.
	ResourceType string `json:"resourceType,omitempty" yaml:"resourceType,omitempty"`
	// ResourceName is the name of that component. ResourceType and ResourceName are omitted for other capture kinds.
	ResourceName string `json:"resourceName,omitempty" yaml:"resourceName,omitempty"`
}

// ManifestV1 captures meta-information about this checkpoint file, such as versions of binaries, etc.
type ManifestV1 struct {
	// Time of the update.
	Time time.Time `json:"time" yaml:"time"`
	// Magic number, used to identify integrity of the checkpoint.
	Magic string `json:"magic" yaml:"magic"`
	// Version of the Pulumi engine used to render the checkpoint.
	Version string `json:"version" yaml:"version"`
	// Plugins contains the binary version info of plug-ins used.
	Plugins []PluginInfoV1 `json:"plugins,omitempty" yaml:"plugins,omitempty"`
}

func (m ManifestV1) NewMagic() string {
	if m.Version == "" {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(m.Version)))
}

// PluginInfoV1 captures the version and information about a plugin.
type PluginInfoV1 struct {
	Name    string     `json:"name" yaml:"name"`
	Path    string     `json:"path" yaml:"path"`
	Type    PluginKind `json:"type" yaml:"type"`
	Version string     `json:"version" yaml:"version"`
}

// SecretV1 captures the information that a particular value is secret and must be decrypted before use.
//
// NOTE: nothing produces these values yet. This type is merely a placeholder for future use.
type SecretV1 struct {
	Sig        string `json:"4dabf18193072939515e22adb298388d" yaml:"4dabf18193072939515e22adb298388d"`
	Ciphertext string `json:"ciphertext,omitempty" yaml:"ciphertext,omitempty"`
	Plaintext  string `json:"plaintext,omitempty" yaml:"plaintext,omitempty"`
}

// ConfigValue describes a single (possibly secret) configuration value.
type ConfigValue struct {
	// When Object is false: String is either the plaintext value (for non-secrets) or the base64-encoded ciphertext
	// (for secrets). When Object is true: String is a JSON encoded object. If both Object and Secret are true, then the
	// object contains at least one secure value. Secure values in an object are encoded as `{"secure":"ciphertext"}`
	// where ciphertext is the base64-encoded ciphertext.
	String string `json:"string"`
	// Secret is true if this value is a secret and false otherwise.
	Secret bool `json:"secret"`
	// Object is true if this value is a JSON encoded object.
	Object bool `json:"object"`
}

// StackTagName is the key for the tags bag in stack. This is just a string, but we use a type alias to provide a richer
// description of how the string is used in our apitype definitions.
type StackTagName = string

const (
	// ProjectNameTag is a tag that represents the name of a project (coresponds to the `name` property of Pulumi.yaml).
	ProjectNameTag StackTagName = "pulumi:project"
	// ProjectRuntimeTag is a tag that represents the runtime of a project (the `runtime` property of Pulumi.yaml).
	ProjectRuntimeTag StackTagName = "pulumi:runtime"
	// ProjectDescriptionTag is a tag that represents the description of a project (Pulumi.yaml's `description`).
	ProjectDescriptionTag StackTagName = "pulumi:description"
	// ProjectTemplateTag is a tag that represents the template that was used to create a project.
	ProjectTemplateTag StackTagName = "pulumi:template"
	// VCSOwnerNameTag is a tag that represents the name of the owner on the cloud VCS that this stack
	// may be associated with (inferred by the CLI based on git remote info).
	VCSOwnerNameTag StackTagName = "vcs:owner"
	// VCSRepositoryNameTag is a tag that represents the name of a repository on the cloud VCS that this stack
	// may be associated with (inferred by the CLI based on git remote info).
	VCSRepositoryNameTag StackTagName = "vcs:repo"
	// VCSRepositoryKindTag is a tag that represents the kind of the cloud VCS that this stack
	// may be associated with (inferred by the CLI based on the git remote info).
	VCSRepositoryKindTag StackTagName = "vcs:kind"
	// VCSRepositoryRootTag is a tag that represents the root directory of the repository on the cloud VCS that
	// this stack may be associated with (pulled from git by the CLI)
	VCSRepositoryRootTag StackTagName = "vcs:root"
)

const (
	// PulumiTagsConfigKey sets additional tags for a stack on a deployment. This is additive to any
	// tags that are already set on the stack.
	PulumiTagsConfigKey string = "pulumi:tags"
)

// Stack describes a Stack running on a Pulumi Cloud.
type Stack struct {
	// ID is the logical ID of the stack.
	//
	// For maintainers of the Pulumi service:
	// ID corresponds to the Program ID, not the Stack ID inside the Pulumi service.
	ID          string       `json:"id"`
	OrgName     string       `json:"orgName"`
	ProjectName string       `json:"projectName"`
	StackName   tokens.QName `json:"stackName"`
	// CurrentOperation provides information about a stack operation in-progress, as applicable.
	CurrentOperation *OperationStatus        `json:"currentOperation,omitempty"`
	ActiveUpdate     string                  `json:"activeUpdate"`
	Tags             map[StackTagName]string `json:"tags,omitempty"`

	// Optional cloud-persisted stack configuration.
	// If set, then the stack's configuration is loaded from the cloud and not a file on disk.
	Config *StackConfig `json:"config,omitempty"`

	// ManagedEnvironment is "<project>/<name>" of the ESC environment the stack publishes its config to.
	// Nil means the stack is not managed. The service keeps returning the name after the environment is deleted.
	ManagedEnvironment *string `json:"managedEnvironment,omitempty"`

	Version int `json:"version"`
}

// StackConfig describes the configuration of a stack from Pulumi Cloud.
type StackConfig struct {
	// Reference to ESC environment to use as stack configuration.
	Environment string `json:"environment"`
	// SecretsProvider is this stack's secrets provider.
	SecretsProvider string `json:"secretsProvider,omitempty"`
	// EncryptedKey is the KMS-encrypted ciphertext for the data key used for secrets encryption.
	// Only used for cloud-based secrets providers.
	EncryptedKey string `json:"encryptedKey,omitempty"`
	// EncryptionSalt is this stack's base64 encoded encryption salt. Only used for
	// passphrase-based secrets providers.
	EncryptionSalt string `json:"encryptionSalt,omitempty"`
	// PreserveEnvironmentOnDelete, when true, leaves the linked ESC environment in
	// place when the stack is deleted. Defaults to false (best-effort cleanup).
	//
	// No omitempty: the server stores this as a policy, so false must serialize
	// explicitly instead of collapsing to "unset" — that keeps a true->false flip
	// expressible over the wire.
	PreserveEnvironmentOnDelete bool `json:"preserveEnvironmentOnDelete"`
}

// OperationStatus describes the state of an operation being performed on a Pulumi stack.
type OperationStatus struct {
	Kind    UpdateKind `json:"kind"`
	Author  string     `json:"author"`
	Started int64      `json:"started"`
}

type ExtensionRef string

type Extension struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Value   []byte `json:"value"`
}
