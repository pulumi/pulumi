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

package stack

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"go.opentelemetry.io/otel"

	pkgresource "github.com/pulumi/pulumi/pkg/v3/resource"
	"github.com/pulumi/pulumi/pkg/v3/resource/deploy"
	"github.com/pulumi/pulumi/pkg/v3/resource/stack/migrate"
	"github.com/pulumi/pulumi/pkg/v3/secrets"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/encoding"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource/archive"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource/asset"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource/config"
	"github.com/pulumi/pulumi/sdk/v3/go/common/slice"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/cmdutil"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
	"github.com/pulumi/pulumi/sdk/v3/go/property"
	"github.com/santhosh-tekuri/jsonschema/v5"
)

const (
	// DeploymentSchemaVersionOldestSupported is the oldest deployment schema that we
	// still support, i.e. we can produce a `deploy.Snapshot` from. This will generally
	// need to be at least one less than the current schema version so that old deployments can
	// be migrated to the current schema.
	DeploymentSchemaVersionOldestSupported = 1

	// DeploymentSchemaVersionLatest is the latest version of the `Deployment` schema.
	// Any deployments newer than this version will be rejected.
	DeploymentSchemaVersionLatest = 4

	// computedValue is a magic number we emit for a value of a resource.Property value
	// whenever we need to serialize a resource.Computed. (Since the real/actual value
	// is not known.) This allows us to persist engine events and resource states that
	// indicate a value will changed... but is unknown what it will change to.
	computedValuePlaceholder = "04da6b54-80e4-46f7-96ec-b56ff0331ba9"

	// floatSignature is the signature used to identify serialized float values. This isn't used in the grpc wire
	// protocol (it supports full float values natively) but is needed for JSON serialization.
	floatSignature = "8ad145fe-0d11-4827-bfd7-1abcbf086f5c"

	// Feature names for deployment features.
	refreshBeforeUpdateFeature       = "refreshBeforeUpdate"
	viewsFeature                     = "views"
	hooksFeature                     = "hooks"
	taintFeature                     = "taint"
	replaceWithFeature               = "replaceWith"
	snippetsFeature                  = "snippets-prototype"
	extensionParameterizationFeature = "extensionParameterization"
	byteStringFeature                = "byteString"
)

var (
	// ErrDeploymentSchemaVersionTooOld is returned from `DeserializeDeployment` if the
	// untyped deployment being deserialized is too old to understand.
	ErrDeploymentSchemaVersionTooOld = errors.New("this stack's deployment is too old")

	// ErrDeploymentSchemaVersionTooNew is returned from `DeserializeDeployment` if the
	// untyped deployment being deserialized is too new to understand.
	ErrDeploymentSchemaVersionTooNew = errors.New("this stack's deployment version is too new")
)

// ErrDeploymentUnsupportedFeatures is returned from `DeserializeDeployment` if the
// untyped deployment being deserialized uses one or more features that are not supported.
type ErrDeploymentUnsupportedFeatures struct {
	// The unsupported features.
	Features []string
}

func (e *ErrDeploymentUnsupportedFeatures) Error() string {
	return "this stack's deployment needs support for the following features: " + strings.Join(e.Features, ", ")
}

var (
	deploymentSchema    *jsonschema.Schema
	propertyValueSchema *jsonschema.Schema
)

func init() {
	compiler := jsonschema.NewCompiler()
	compiler.LoadURL = func(s string) (io.ReadCloser, error) {
		var schema string
		switch s {
		case apitype.DeploymentSchemaID:
			schema = apitype.DeploymentSchema()
		case apitype.ResourceSchemaID:
			schema = apitype.ResourceSchema()
		case apitype.PropertyValueSchemaID:
			schema = apitype.PropertyValueSchema()
		default:
			return jsonschema.LoadURL(s)
		}
		return io.NopCloser(strings.NewReader(schema)), nil
	}
	deploymentSchema = compiler.MustCompile(apitype.DeploymentSchemaID)
	propertyValueSchema = compiler.MustCompile(apitype.PropertyValueSchemaID)
}

// supportedFeatures is a map of features that are currently supported.
// Any features not in this map will be rejected.
var supportedFeatures = map[string]bool{
	refreshBeforeUpdateFeature:       true,
	viewsFeature:                     true,
	hooksFeature:                     true,
	taintFeature:                     true,
	replaceWithFeature:               true,
	snippetsFeature:                  true,
	extensionParameterizationFeature: true,
	byteStringFeature:                true,
}

// validateSupportedFeatures validates that the features used in a deployment are supported.
func validateSupportedFeatures(features []string) error {
	var unsupported []string
	for _, feature := range features {
		if !supportedFeatures[feature] {
			unsupported = append(unsupported, feature)
		}
	}
	if len(unsupported) > 0 {
		return &ErrDeploymentUnsupportedFeatures{Features: unsupported}
	}
	return nil
}

// ApplyFeatures applies the features used by a resource to the feature map.
//
// Byte string inside secrets are encrypted away by serialization, so they cannot be detected from
// the serialized resource; callers must pass encodedByteString as reported by SerializeResource.
func ApplyFeatures(res apitype.ResourceV3, encodedByteString bool, features map[string]bool) {
	if encodedByteString {
		features[byteStringFeature] = true
	}
	if res.RefreshBeforeUpdate {
		features[refreshBeforeUpdateFeature] = true
	}
	if res.ViewOf != "" {
		features[viewsFeature] = true
	}
	if len(res.ResourceHooks) > 0 {
		features[hooksFeature] = true
	}
	if res.Taint {
		features[taintFeature] = true
	}
	if len(res.ReplaceWith) > 0 {
		features[replaceWithFeature] = true
	}
	if res.ExtensionRef != "" {
		features[extensionParameterizationFeature] = true
	}
	if res.SnippetID != "" {
		features[snippetsFeature] = true
	}
}

// propertyValueNeedsByteString reports whether the value contains a string with bytes that are not
// valid UTF-8. Such strings serialize with the byte string signature, which requires the
// byteString feature so that older engines refuse to read state they would corrupt.
func propertyValueNeedsByteString(v property.Value) bool {
	switch {
	case v.IsString():
		return !utf8.ValidString(v.AsString())
	case v.IsArray():
		return slices.ContainsFunc(v.AsArray().AsSlice(), propertyValueNeedsByteString)
	case v.IsMap():
		return propertyMapNeedsByteString(v.AsMap())
	}
	return false
}

func propertyMapNeedsByteString(m property.Map) bool {
	for _, v := range m.AsMap() {
		if propertyValueNeedsByteString(v) {
			return true
		}
	}
	return false
}

// ValidateUntypedDeployment validates a deployment against the Deployment JSON schema.
func ValidateUntypedDeployment(deployment *apitype.UntypedDeployment) error {
	bytes, err := json.Marshal(deployment)
	if err != nil {
		return err
	}

	var raw any
	if err := json.Unmarshal(bytes, &raw); err != nil {
		return err
	}

	return deploymentSchema.Validate(raw)
}

// SerializeDeployment serializes an entire snapshot as a deploy record.
func SerializeDeployment(ctx context.Context, snap *deploy.Snapshot, showSecrets bool) (*apitype.DeploymentV3, error) {
	serializedDeployment, _, _, err := SerializeDeploymentWithMetadata(ctx, snap, showSecrets)
	return serializedDeployment, err
}

// SerializeDeploymentWithMetadata serializes an entire snapshot as a deploy record returning the deployment, version,
// and features used by the deployment.
func SerializeDeploymentWithMetadata(
	ctx context.Context,
	snap *deploy.Snapshot,
	showSecrets bool,
) (*apitype.DeploymentV3, int, []string, error) {
	contract.Requiref(snap != nil, "snap", "must not be nil")

	// Capture the version information into a manifest.
	manifest := snap.Manifest.Serialize()

	sm := snap.SecretsManager
	var enc config.Encrypter
	var completeBatch CompleteCrypterBatch
	if sm != nil {
		// If the secrets manager supports batching, start the batch operation.
		if batchingSecretsManager, ok := sm.(BatchingSecretsManager); ok {
			enc, completeBatch = batchingSecretsManager.BeginBatchEncryption()
		} else {
			enc = sm.Encrypter()
		}
	} else {
		enc = config.NewPanicCrypter()
	}

	featureMap := map[string]bool{}

	// Serialize all vertices and only include a vertex section if non-empty.
	resources := slice.Prealloc[apitype.ResourceV3](len(snap.Resources))
	for _, res := range snap.Resources {
		sres, encodedByteString, err := SerializeResource(ctx, res, enc, showSecrets)
		if err != nil {
			return nil, 0, nil, fmt.Errorf("serializing resources: %w", err)
		}
		ApplyFeatures(sres, encodedByteString, featureMap)
		resources = append(resources, sres)
	}

	operations := slice.Prealloc[apitype.OperationV2](len(snap.PendingOperations))
	for _, op := range snap.PendingOperations {
		sop, encodedByteString, err := SerializeOperation(ctx, op, enc, showSecrets)
		if err != nil {
			return nil, 0, nil, err
		}
		if encodedByteString {
			featureMap[byteStringFeature] = true
		}
		operations = append(operations, sop)
	}

	var secretsProvider *apitype.SecretsProvidersV1
	if sm != nil {
		secretsProvider = &apitype.SecretsProvidersV1{
			Type:  sm.Type(),
			State: sm.State(),
		}
	}

	metadata := apitype.SnapshotMetadataV1{}
	if snap.Metadata.IntegrityErrorMetadata != nil {
		metadata.IntegrityErrorMetadata = &apitype.SnapshotIntegrityErrorMetadataV1{
			Version: snap.Metadata.IntegrityErrorMetadata.Version,
			Command: snap.Metadata.IntegrityErrorMetadata.Command,
			Error:   snap.Metadata.IntegrityErrorMetadata.Error,
		}
	}
	if snap.Metadata.ManualEditMetadata != nil {
		metadata.ManualEditMetadata = &apitype.SnapshotManualEditMetadataV1{
			Command: snap.Metadata.ManualEditMetadata.Command,
			Flags:   snap.Metadata.ManualEditMetadata.Flags,
		}
	}

	var snippets []apitype.SnippetV1
	if len(snap.Snippets) > 0 {
		snippets = make([]apitype.SnippetV1, len(snap.Snippets))
		for i, s := range snap.Snippets {
			snippets[i] = SerializeSnippet(s)
		}
		featureMap[snippetsFeature] = true
	}

	if completeBatch != nil { // If we started a batch operation, complete it.
		if err := completeBatch(ctx); err != nil {
			return nil, 0, nil, err
		}
	}

	features := slices.Sorted(maps.Keys(featureMap))
	if len(features) == 0 {
		features = nil
	}

	version := apitype.DeploymentSchemaVersionCurrent
	if len(features) > 0 {
		version = DeploymentSchemaVersionLatest
	}

	return &apitype.DeploymentV3{
		Manifest:          manifest,
		Resources:         resources,
		SecretsProviders:  secretsProvider,
		PendingOperations: operations,
		Metadata:          metadata,
		Snippets:          snippets,
		Extensions:        snap.Extensions,
	}, version, features, nil
}

// SerializeSnippet converts a resource.Snippet into its apitype representation.
func SerializeSnippet(s resource.Snippet) apitype.SnippetV1 {
	var refs map[string]string
	if len(s.References) > 0 {
		refs = make(map[string]string, len(s.References))
		maps.Copy(refs, s.References)
	}
	return apitype.SnippetV1{
		UUID:       s.UUID,
		Name:       s.Name,
		Type:       s.Type,
		Code:       s.Code,
		Descriptor: serializePackageDescriptor(s.Descriptor),
		References: refs,
	}
}

func serializePackageDescriptor(d resource.PackageDescriptor) apitype.PackageDescriptorV1 {
	out := apitype.PackageDescriptorV1{
		Name:        d.Name,
		Version:     d.Version,
		DownloadURL: d.DownloadURL,
	}
	if d.Parameterization != nil {
		out.Parameterization = &apitype.ParameterizationDescriptorV1{
			Name:    d.Parameterization.Name,
			Version: d.Parameterization.Version,
			Value:   d.Parameterization.Value,
		}
	}
	return out
}

// DeserializeSnippet converts an apitype.SnippetV1 back into a resource.Snippet.
func DeserializeSnippet(s apitype.SnippetV1) resource.Snippet {
	var refs map[string]string
	if len(s.References) > 0 {
		refs = make(map[string]string, len(s.References))
		maps.Copy(refs, s.References)
	}
	return resource.Snippet{
		UUID:       s.UUID,
		Name:       s.Name,
		Type:       s.Type,
		Code:       s.Code,
		Descriptor: deserializePackageDescriptor(s.Descriptor),
		References: refs,
	}
}

func deserializePackageDescriptor(d apitype.PackageDescriptorV1) resource.PackageDescriptor {
	out := resource.PackageDescriptor{
		Name:        d.Name,
		Version:     d.Version,
		DownloadURL: d.DownloadURL,
	}
	if d.Parameterization != nil {
		out.Parameterization = &resource.ParameterizationDescriptor{
			Name:    d.Parameterization.Name,
			Version: d.Parameterization.Version,
			Value:   d.Parameterization.Value,
		}
	}
	return out
}

// SerializeOptions controls how a deployment is serialized to JSON.
type SerializeOptions struct {
	// ShowSecrets indicates that secrets should be shown in the serialized deployment.
	ShowSecrets bool
	// Pretty indicates that the serialized deployment should be indented and formatted for display to users.
	Pretty bool
}

// SerializeUntypedDeployment serializes a snapshot into an untyped deployment.
func SerializeUntypedDeployment(
	ctx context.Context,
	snap *deploy.Snapshot,
	opts *SerializeOptions,
) (*apitype.UntypedDeployment, error) {
	showSecrets := opts != nil && opts.ShowSecrets
	serializedDeployment, version, features, err := SerializeDeploymentWithMetadata(ctx, snap, showSecrets)
	if err != nil {
		return nil, err
	}

	var jsonDeployment []byte
	if opts != nil && opts.Pretty {
		jsonDeployment, err = encoding.JSON.Marshal(serializedDeployment)
	} else {
		jsonDeployment, err = json.Marshal(serializedDeployment)
	}
	if err != nil {
		return nil, err
	}

	return &apitype.UntypedDeployment{
		Version:    version,
		Features:   features,
		Deployment: jsonDeployment,
	}, nil
}

// UnmarshalUntypedDeployment unmarshals a raw untyped deployment into an up to date deployment object.
func UnmarshalUntypedDeployment(
	ctx context.Context,
	deployment *apitype.UntypedDeployment,
) (*apitype.DeploymentV3, error) {
	tracer := otel.Tracer("pulumi-cli")
	_, span := cmdutil.StartSpan(ctx, tracer, "stack.UnmarshalUntypedDeployment")
	defer span.End()

	contract.Requiref(deployment != nil, "deployment", "must not be nil")
	switch {
	case deployment.Version > DeploymentSchemaVersionLatest:
		return nil, ErrDeploymentSchemaVersionTooNew
	case deployment.Version < DeploymentSchemaVersionOldestSupported:
		return nil, ErrDeploymentSchemaVersionTooOld
	}

	// Check for unsupported features in deployments with version 4 and above.
	if deployment.Version >= 4 {
		if err := validateSupportedFeatures(deployment.Features); err != nil {
			return nil, err
		}
	}

	var v3deployment apitype.DeploymentV3
	switch deployment.Version {
	case 1:
		var v1deployment apitype.DeploymentV1
		if err := json.Unmarshal([]byte(deployment.Deployment), &v1deployment); err != nil {
			return nil, err
		}
		v2deployment := migrate.UpToDeploymentV2(v1deployment)
		v3deployment = migrate.UpToDeploymentV3(v2deployment)
	case 2:
		var v2deployment apitype.DeploymentV2
		if err := json.Unmarshal([]byte(deployment.Deployment), &v2deployment); err != nil {
			return nil, err
		}
		v3deployment = migrate.UpToDeploymentV3(v2deployment)
	case 3, 4:
		// Both version 3 and 4 can be unmarshaled into `DeploymentV3`.
		if err := json.Unmarshal([]byte(deployment.Deployment), &v3deployment); err != nil {
			return nil, err
		}
	default:
		contract.Failf("unrecognized version: %d", deployment.Version)
	}

	return &v3deployment, nil
}

// DeserializeUntypedDeployment deserializes an untyped deployment and produces a `deploy.Snapshot`
// from it. DeserializeDeployment will return an error if the untyped deployment's version is
// not within the range `DeploymentSchemaVersionCurrent` and `DeploymentSchemaVersionOldestSupported`.
func DeserializeUntypedDeployment(
	ctx context.Context,
	deployment *apitype.UntypedDeployment,
	secretsProv secrets.Provider,
) (*deploy.Snapshot, error) {
	tracer := otel.Tracer("pulumi-cli")
	ctx, span := cmdutil.StartSpan(ctx, tracer, "stack.DeserializeUntypedDeployment")
	defer span.End()

	v3deployment, err := UnmarshalUntypedDeployment(ctx, deployment)
	if err != nil {
		return nil, err
	}
	return DeserializeDeploymentV3(ctx, *v3deployment, secretsProv)
}

// DeserializeStackOutputs deserializes the stack outputs from a deployment.
// It returns nil if the root stack resource was not found.
func DeserializeStackOutputs(
	ctx context.Context,
	deployment apitype.DeploymentV3,
	secretsProv secrets.Provider,
) (property.Map, error) {
	tracer := otel.Tracer("pulumi-cli")
	ctx, span := cmdutil.StartSpan(ctx, tracer, "stack.DeserializeStackOutputs")
	defer span.End()

	// Find the root stack resource in the deployment.
	var stackResource *apitype.ResourceV3
	for i := range deployment.Resources {
		res := &deployment.Resources[i]
		if res.Type == resource.RootStackType && res.Parent == "" {
			stackResource = res
			break
		}
	}
	if stackResource == nil {
		return property.Map{}, nil
	}

	return DecryptStackOutputs(ctx, stackResource.Outputs, deployment.SecretsProviders, secretsProv)
}

// DecryptStackOutputs deserializes the serialized outputs of a root stack resource. It resolves
// secret values with the secrets manager that secretsProviders describes.
func DecryptStackOutputs(
	ctx context.Context,
	outputs map[string]any,
	secretsProviders *apitype.SecretsProvidersV1,
	secretsProv secrets.Provider,
) (property.Map, error) {
	secretsManager, err := initializeSecretsManager(ctx, secretsProviders, secretsProv)
	if err != nil {
		return property.Map{}, err
	}

	dec, err := primeDecrypter(ctx, secretsManager, func(ctx context.Context, dec BatchDecrypter) error {
		for _, prop := range outputs {
			if err := enqueueCiphertexts(ctx, dec, prop); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return property.Map{}, err
	}
	return DeserializeProperties(outputs, dec)
}

// DeserializeDeploymentV3 deserializes a typed DeploymentV3 into a `deploy.Snapshot`.
func DeserializeDeploymentV3(
	ctx context.Context,
	deployment apitype.DeploymentV3,
	secretsProv secrets.Provider,
) (*deploy.Snapshot, error) {
	tracer := otel.Tracer("pulumi-cli")
	ctx, span := cmdutil.StartSpan(ctx, tracer, "stack.DeserializeDeploymentV3")
	defer span.End()

	// Unpack the versions.
	manifest, err := deploy.DeserializeManifest(deployment.Manifest)
	if err != nil {
		return nil, err
	}

	secretsManager, err := initializeSecretsManager(ctx, deployment.SecretsProviders, secretsProv)
	if err != nil {
		return nil, err
	}

	// Pre-pass: walk the serialised deployment and prime the batch decrypter with every encrypted
	// ciphertext in one round-trip. The subsequent per-value DecryptValue calls inside the normal
	// deserialize walk are then served from the batch's local cache for free.
	enqueueResource := func(ctx context.Context, dec BatchDecrypter, res apitype.ResourceV3) error {
		for _, prop := range res.Inputs {
			if err := enqueueCiphertexts(ctx, dec, prop); err != nil {
				return err
			}
		}
		for _, prop := range res.Outputs {
			if err := enqueueCiphertexts(ctx, dec, prop); err != nil {
				return err
			}
		}
		return enqueueCiphertexts(ctx, dec, res.ReplacementTrigger)
	}
	dec, err := primeDecrypter(ctx, secretsManager, func(ctx context.Context, dec BatchDecrypter) error {
		for _, res := range deployment.Resources {
			if err := enqueueResource(ctx, dec, res); err != nil {
				return err
			}
		}
		for _, op := range deployment.PendingOperations {
			if err := enqueueResource(ctx, dec, op.Resource); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	resources := slice.Prealloc[*pkgresource.State](len(deployment.Resources))
	for _, res := range deployment.Resources {
		desres, err := DeserializeResource(res, dec)
		if err != nil {
			return nil, err
		}
		resources = append(resources, desres)
	}

	ops := slice.Prealloc[pkgresource.Operation](len(deployment.PendingOperations))
	for _, op := range deployment.PendingOperations {
		desop, err := DeserializeOperation(op, dec)
		if err != nil {
			return nil, err
		}
		ops = append(ops, desop)
	}

	metadata := deploy.SnapshotMetadata{}
	if deployment.Metadata.IntegrityErrorMetadata != nil {
		metadata.IntegrityErrorMetadata = &deploy.SnapshotIntegrityErrorMetadata{
			Version: deployment.Metadata.IntegrityErrorMetadata.Version,
			Command: deployment.Metadata.IntegrityErrorMetadata.Command,
			Error:   deployment.Metadata.IntegrityErrorMetadata.Error,
		}
	}
	if deployment.Metadata.ManualEditMetadata != nil {
		metadata.ManualEditMetadata = &deploy.SnapshotManualEditMetadata{
			Command: deployment.Metadata.ManualEditMetadata.Command,
			Flags:   deployment.Metadata.ManualEditMetadata.Flags,
		}
	}

	var snippets []resource.Snippet
	if len(deployment.Snippets) > 0 {
		snippets = make([]resource.Snippet, len(deployment.Snippets))
		for i, s := range deployment.Snippets {
			snippets[i] = DeserializeSnippet(s)
		}
	}
	return deploy.NewSnapshot(
		*manifest, secretsManager, resources, ops, metadata, snippets, deployment.Extensions,
	), nil
}

// initializeSecretsManager initializes the secrets manager for a deployment.
func initializeSecretsManager(
	ctx context.Context,
	secretsProviders *apitype.SecretsProvidersV1,
	secretsProv secrets.Provider,
) (secrets.Manager, error) {
	var secretsManager secrets.Manager
	if secretsProviders != nil && secretsProviders.Type != "" {
		if secretsProv == nil {
			return nil, errors.New("deployment uses a SecretsProvider but no SecretsProvider was provided")
		}

		sm, err := secretsProv.OfType(ctx, secretsProviders.Type, secretsProviders.State)
		if err != nil {
			return nil, err
		}
		secretsManager = sm
	}

	return secretsManager, nil
}

// SerializeResource turns a resource into a structure suitable for serialization. The returned bool
// reports whether serialization encoded strings containing non-UTF8 bytes: encoding inside secrets is
// invisible once they are encrypted, so this must be reported here, while the plaintext is still visible.
func SerializeResource(
	ctx context.Context, res *pkgresource.State, enc config.Encrypter, showSecrets bool,
) (apitype.ResourceV3, bool, error) {
	contract.Requiref(res != nil, "res", "must not be nil")
	contract.Requiref(res.URN != "", "res", "must have a URN")

	res.Lock.Lock()
	defer res.Lock.Unlock()

	encodedByteString := propertyMapNeedsByteString(res.Inputs) ||
		propertyMapNeedsByteString(res.Outputs) ||
		propertyValueNeedsByteString(res.ReplacementTrigger)

	// Serialize all input and output properties recursively, and add them if non-empty.
	var inputs map[string]any
	if res.Inputs.Len() > 0 {
		sinp, err := SerializeProperties(ctx, res.Inputs, enc, showSecrets)
		if err != nil {
			return apitype.ResourceV3{}, false, err
		}
		inputs = sinp
	}
	var outputs map[string]any
	if res.Outputs.Len() > 0 {
		soutp, err := SerializeProperties(ctx, res.Outputs, enc, showSecrets)
		if err != nil {
			return apitype.ResourceV3{}, false, err
		}
		outputs = soutp
	}

	trigger, err := SerializePropertyValue(ctx, res.ReplacementTrigger, enc, showSecrets)
	if err != nil {
		return apitype.ResourceV3{}, false, err
	}

	v3Resource := apitype.ResourceV3{
		URN:                     res.URN,
		Custom:                  res.Custom,
		Delete:                  res.Delete,
		ID:                      res.ID,
		Type:                    res.Type,
		Parent:                  res.Parent,
		Inputs:                  inputs,
		Outputs:                 outputs,
		Protect:                 res.Protect,
		Taint:                   res.Taint,
		External:                res.External,
		Dependencies:            res.Dependencies,
		InitErrors:              res.InitErrors,
		Provider:                res.Provider,
		ExtensionRef:            res.ExtensionRef,
		PropertyDependencies:    res.PropertyDependencies,
		PendingReplacement:      res.PendingReplacement,
		AdditionalSecretOutputs: res.AdditionalSecretOutputs,
		Aliases:                 res.Aliases,
		ImportID:                res.ImportID,
		RetainOnDelete:          res.RetainOnDelete,
		DeletedWith:             res.DeletedWith,
		ReplaceWith:             res.ReplaceWith,
		ReplacementTrigger:      trigger,
		Created:                 res.Created,
		Modified:                res.Modified,
		SourcePosition:          res.SourcePosition,
		StackTrace:              append([]apitype.StackFrameV1(nil), res.StackTrace...),
		HideDiff:                res.HideDiff,
		IgnoreChanges:           res.IgnoreChanges,
		ReplaceOnChanges:        res.ReplaceOnChanges,
		RefreshBeforeUpdate:     res.RefreshBeforeUpdate,
		ViewOf:                  res.ViewOf,
		ResourceHooks:           res.ResourceHooks,
		SnippetID:               res.SnippetID,
	}

	if res.CustomTimeouts.IsNotEmpty() {
		v3Resource.CustomTimeouts = &res.CustomTimeouts
	}

	return v3Resource, encodedByteString, nil
}

// SerializeOperation serializes a resource in a pending state.
func SerializeOperation(
	ctx context.Context, op pkgresource.Operation, enc config.Encrypter, showSecrets bool,
) (apitype.OperationV2, bool, error) {
	res, encodedByteString, err := SerializeResource(ctx, op.Resource, enc, showSecrets)
	if err != nil {
		return apitype.OperationV2{}, false, fmt.Errorf("serializing resource: %w", err)
	}
	return apitype.OperationV2{
		Resource: res,
		Type:     apitype.OperationType(op.Type),
	}, encodedByteString, nil
}

// SerializeProperties serializes a resource property bag so that it's suitable for serialization.
func SerializeProperties(ctx context.Context, props property.Map, enc config.Encrypter,
	showSecrets bool,
) (map[string]any, error) {
	dst := make(map[string]any, props.Len())
	var retErr error
	for k, v := range props.AllStable() {
		sv, err := SerializePropertyValue(ctx, v, enc, showSecrets)
		if err != nil {
			retErr = err
			break
		}
		dst[k] = sv
	}
	if retErr != nil {
		return nil, retErr
	}
	return dst, nil
}

// SerializePropertyValue serializes a resource property value so that it's suitable for serialization.
func SerializePropertyValue(ctx context.Context, prop property.Value, enc config.Encrypter,
	showSecrets bool,
) (any, error) {
	// Secrets are a flag on the Value: produce a SecretV1 wrapping the plaintext serialization of the
	// same value with the secret flag stripped. Nested secrets inside the plaintext are preserved as
	// their own SecretV1 wrappers but need no further encryption.
	if prop.IsSecret() {
		inner := prop.WithSecret(false)
		innerEnc := enc
		if enc != config.NopEncrypter {
			innerEnc = config.NopEncrypter
		}
		value, err := SerializePropertyValue(ctx, inner, innerEnc, showSecrets)
		if err != nil {
			return nil, err
		}
		bytes, err := json.Marshal(value)
		if err != nil {
			return nil, fmt.Errorf("encoding serialized property value: %w", err)
		}
		plaintext := string(bytes)

		secret := apitype.SecretV1{
			Sig: resource.SecretSig,
		}

		if showSecrets {
			secret.Plaintext = plaintext
		} else {
			// If the encrypter is a batchEncrypter, use the Enqueue method to asynchronously encrypt the secret value.
			if batchEncrypter, ok := enc.(BatchEncrypter); ok {
				id := SecretID(prop.SecretID())
				if err := batchEncrypter.Enqueue(ctx, id, plaintext, &secret); err != nil {
					return nil, fmt.Errorf("enqueuing secret value for encryption: %w", err)
				}
			} else {
				ciphertext, err := enc.EncryptValue(ctx, plaintext)
				if err != nil {
					return nil, fmt.Errorf("failed to encrypt secret value: %w", err)
				}
				secret.Ciphertext = ciphertext
			}
		}

		return &secret, nil
	}

	switch {
	case prop.IsNull():
		return nil, nil
	case prop.IsComputed():
		return computedValuePlaceholder, nil
	case prop.IsBool():
		return prop.AsBool(), nil
	case prop.IsNumber():
		n := prop.AsNumber()
		if math.IsNaN(n) || math.IsInf(n, 0) {
			// Floats need special handling for Inf and NaN. Save as hexadecimal to preserve precision.
			bits := math.Float64bits(n)
			return map[string]any{
				resource.SigKey: floatSignature,
				"value":         fmt.Sprintf("%016x", bits),
			}, nil
		}
		return n, nil
	case prop.IsString():
		s := prop.AsString()
		if !utf8.ValidString(s) {
			// Strings containing bytes that are not valid UTF-8 would be corrupted by JSON encoding,
			// so they are serialized with a signature carrying the base64 encoding of their bytes.
			return map[string]any{
				resource.SigKey: resource.ByteStringSig,
				"value":         base64.StdEncoding.EncodeToString([]byte(s)),
			}, nil
		}
		return s, nil
	case prop.IsArray():
		src := prop.AsArray()
		dst := make([]any, src.Len())
		var retErr error
		for i, elem := range src.All() {
			selem, err := SerializePropertyValue(ctx, elem, enc, showSecrets)
			if err != nil {
				retErr = err
				break
			}
			dst[i] = selem
		}
		if retErr != nil {
			return nil, retErr
		}
		return dst, nil
	case prop.IsMap():
		return SerializeProperties(ctx, prop.AsMap(), enc, showSecrets)
	case prop.IsAsset():
		return prop.AsAsset().Serialize(), nil
	case prop.IsArchive():
		return prop.AsArchive().Serialize(), nil
	case prop.IsResourceReference():
		ref := prop.AsResourceReference()
		serialized := map[string]any{
			resource.SigKey:  resource.ResourceReferenceSig,
			"urn":            string(ref.URN),
			"packageVersion": ref.PackageVersion,
		}
		if id, hasID := ref.IDString(); hasID {
			serialized["id"] = id
		}
		return serialized, nil
	}

	return nil, fmt.Errorf("unrecognized property value: %v", prop.GoString())
}

// DeserializeResource turns a serialized resource back into its usual form.
func DeserializeResource(res apitype.ResourceV3, dec config.Decrypter) (*pkgresource.State, error) {
	// Deserialize the resource properties, if they exist.
	inputs, err := DeserializeProperties(res.Inputs, dec)
	if err != nil {
		return nil, err
	}
	outputs, err := DeserializeProperties(res.Outputs, dec)
	if err != nil {
		return nil, err
	}

	trigger, err := DeserializePropertyValue(res.ReplacementTrigger, dec)
	if err != nil {
		return nil, err
	}

	if res.URN == "" {
		return nil, errors.New("resource missing required 'urn' field")
	}

	if res.Type == "" {
		return nil, fmt.Errorf("resource '%s' missing required 'type' field", res.URN)
	}

	if !res.Custom && res.ID != "" {
		return nil, fmt.Errorf("resource '%s' has 'custom' false but non-empty ID", res.URN)
	}

	return pkgresource.NewState{
			Type:                    res.Type,
			URN:                     res.URN,
			Custom:                  res.Custom,
			Delete:                  res.Delete,
			ID:                      res.ID,
			Inputs:                  inputs,
			Outputs:                 outputs,
			Parent:                  res.Parent,
			Protect:                 res.Protect,
			Taint:                   res.Taint,
			External:                res.External,
			Dependencies:            res.Dependencies,
			InitErrors:              res.InitErrors,
			Provider:                res.Provider,
			ExtensionRef:            res.ExtensionRef,
			PropertyDependencies:    res.PropertyDependencies,
			PendingReplacement:      res.PendingReplacement,
			AdditionalSecretOutputs: res.AdditionalSecretOutputs,
			Aliases:                 res.Aliases,
			CustomTimeouts:          res.CustomTimeouts,
			ImportID:                res.ImportID,
			RetainOnDelete:          res.RetainOnDelete,
			DeletedWith:             res.DeletedWith,
			ReplaceWith:             res.ReplaceWith,
			Created:                 res.Created,
			Modified:                res.Modified,
			SourcePosition:          res.SourcePosition,
			StackTrace:              append([]pkgresource.StackFrame(nil), res.StackTrace...),
			IgnoreChanges:           res.IgnoreChanges,
			HideDiff:                res.HideDiff,
			ReplaceOnChanges:        res.ReplaceOnChanges,
			ReplacementTrigger:      trigger,
			RefreshBeforeUpdate:     res.RefreshBeforeUpdate,
			ViewOf:                  res.ViewOf,
			ResourceHooks:           res.ResourceHooks,
			SnippetID:               res.SnippetID,
		}.Make(),
		nil
}

// DeserializeOperation hydrates a pending resource/operation pair.
func DeserializeOperation(op apitype.OperationV2, dec config.Decrypter,
) (pkgresource.Operation, error) {
	res, err := DeserializeResource(op.Resource, dec)
	if err != nil {
		return pkgresource.Operation{}, err
	}
	return pkgresource.NewOperation(res, pkgresource.OperationType(op.Type)), nil
}

// DeserializeProperties deserializes an entire map of deploy properties into a resource property map.
func DeserializeProperties(props map[string]any, dec config.Decrypter,
) (property.Map, error) {
	result := make(map[string]property.Value, len(props))
	for k, prop := range props {
		desprop, err := DeserializePropertyValue(prop, dec)
		if err != nil {
			return property.Map{}, err
		}
		result[k] = desprop
	}
	return property.NewMap(result), nil
}

// deserializeAsset is a property.Map-based variant of asset.Deserialize. It assumes the signature
// has already been checked by the caller.
func deserializeAsset(obj property.Map) (*asset.Asset, error) {
	readString := func(key string) (string, error) {
		v, has := obj.GetOk(key)
		if !has {
			return "", nil
		}
		if !v.IsString() {
			return "", fmt.Errorf("unexpected asset %s of type %v", key, v.GoString())
		}
		return v.AsString(), nil
	}
	hash, err := readString(asset.AssetHashProperty)
	if err != nil {
		return nil, err
	}
	text, err := readString(asset.AssetTextProperty)
	if err != nil {
		return nil, err
	}
	path, err := readString(asset.AssetPathProperty)
	if err != nil {
		return nil, err
	}
	uri, err := readString(asset.AssetURIProperty)
	if err != nil {
		return nil, err
	}
	return &asset.Asset{Sig: asset.AssetSig, Hash: hash, Text: text, Path: path, URI: uri}, nil
}

// deserializeArchive is a property.Map-based variant of archive.Deserialize. It assumes the
// signature has already been checked by the caller, and that any nested assets/archives have
// already been recursively deserialized into property.Values holding *asset.Asset or *archive.Archive.
func deserializeArchive(obj property.Map) (*archive.Archive, error) {
	var hash string
	if v, has := obj.GetOk(archive.ArchiveHashProperty); has {
		if !v.IsString() {
			return nil, fmt.Errorf("unexpected archive hash of type %v", v.GoString())
		}
		hash = v.AsString()
	}

	if v, has := obj.GetOk(archive.ArchivePathProperty); has {
		if !v.IsString() {
			return nil, fmt.Errorf("unexpected archive path of type %v", v.GoString())
		}
		if path := v.AsString(); path != "" {
			return &archive.Archive{Sig: archive.ArchiveSig, Path: path, Hash: hash}, nil
		}
	}

	if v, has := obj.GetOk(archive.ArchiveURIProperty); has {
		if !v.IsString() {
			return nil, fmt.Errorf("unexpected archive URI of type %v", v.GoString())
		}
		if uri := v.AsString(); uri != "" {
			return &archive.Archive{Sig: archive.ArchiveSig, URI: uri, Hash: hash}, nil
		}
	}

	if v, has := obj.GetOk(archive.ArchiveAssetsProperty); has {
		if !v.IsMap() {
			return nil, fmt.Errorf("unexpected archive contents of type %v", v.GoString())
		}
		assets := make(map[string]any)
		for k, elem := range v.AsMap().AsMap() {
			switch {
			case elem.IsAsset():
				assets[k] = elem.AsAsset()
			case elem.IsArchive():
				assets[k] = elem.AsArchive()
			default:
				return nil, fmt.Errorf("archive member '%v' is not an asset or archive", k)
			}
		}
		return &archive.Archive{Sig: archive.ArchiveSig, Assets: assets, Hash: hash}, nil
	}

	return &archive.Archive{Sig: archive.ArchiveSig, Assets: make(map[string]any), Hash: hash}, nil
}

// enqueueCiphertexts walks the untyped serialised property tree v and enqueues every encrypted
// SecretV1 ciphertext it finds on dec. Shaped to mirror the secret-recognition logic in
// deserializePropertyValue (which must stay in sync).
func enqueueCiphertexts(ctx context.Context, dec BatchDecrypter, v any) error {
	switch w := v.(type) {
	case []any:
		for _, elem := range w {
			if err := enqueueCiphertexts(ctx, dec, elem); err != nil {
				return err
			}
		}
	case map[string]any:
		if sig, hasSig := w[resource.SigKey]; hasSig {
			if sig == resource.SecretSig {
				if ct, ok := w["ciphertext"].(string); ok && ct != "" {
					return dec.Enqueue(ctx, ct)
				}
			}
			// Other signed shapes (assets, archives, resource references, byte strings, floats)
			// don't carry nested secrets, so there's no need to recurse into them.
			return nil
		}
		for _, elem := range w {
			if err := enqueueCiphertexts(ctx, dec, elem); err != nil {
				return err
			}
		}
	case *apitype.SecretV1:
		if w != nil && w.Ciphertext != "" {
			return dec.Enqueue(ctx, w.Ciphertext)
		}
	}
	return nil
}

// primeDecrypter prepares a config.Decrypter for a batched deserialize. When secretsManager
// supports batching it begins a batch, invokes enqueue to register every ciphertext in the
// serialised deployment, flushes the batch, and returns the batch decrypter - subsequent calls to
// decrypter.DecryptValue serve those ciphertexts from the batch's local cache without issuing
// another decrypt. If secretsManager is nil or does not support batching the enqueue callback is
// skipped and the plain Decrypter is returned.
func primeDecrypter(
	ctx context.Context,
	secretsManager secrets.Manager,
	enqueue func(ctx context.Context, dec BatchDecrypter) error,
) (config.Decrypter, error) {
	if secretsManager == nil {
		return config.NewErrorCrypter(
			"snapshot contains encrypted secrets but no secrets manager could be found"), nil
	}
	bsm, ok := secretsManager.(BatchingSecretsManager)
	if !ok {
		return secretsManager.Decrypter(), nil
	}
	dec, completeBatch := bsm.BeginBatchDecryption()
	if err := enqueue(ctx, dec); err != nil {
		return nil, errors.Join(fmt.Errorf("enqueuing secret for decryption: %w", err), completeBatch(ctx))
	}
	if err := completeBatch(ctx); err != nil {
		return nil, err
	}
	return dec, nil
}

// deserializeSecret deserializes a secret value from its SecretV1 representation.
func deserializeSecret(
	ctx context.Context, secret *apitype.SecretV1, dec config.Decrypter,
) (property.Value, error) {
	if (secret.Plaintext == "" && secret.Ciphertext == "") ||
		(secret.Plaintext != "" && secret.Ciphertext != "") {
		return property.Value{}, errors.New(
			"malformed secret value: exactly one of `ciphertext` or `plaintext` must be supplied",
		)
	}

	plaintext := secret.Plaintext
	if plaintext == "" {
		// Decrypt eagerly. When dec is a BatchDecrypter whose batch has been primed by a prior pass
		// over the serialised deployment (see collectCiphertexts / primeBatchDecrypter), this call
		// is served from the batch's local cache without issuing another decrypt.
		pt, err := dec.DecryptValue(ctx, secret.Ciphertext)
		if err != nil {
			return property.Value{}, fmt.Errorf("decrypting secret value: %w", err)
		}
		plaintext = pt
	}

	propertyValue, err := secretPropertyValueFromPlaintext(plaintext)
	if err != nil {
		return property.Value{}, err
	}
	return propertyValue.WithSecret(true), nil
}

// DeserializePropertyValue deserializes a single deploy property into a resource property value.
func DeserializePropertyValue(v any, dec config.Decrypter,
) (property.Value, error) {
	ctx := context.TODO()
	if v != nil {
		switch w := v.(type) {
		case bool:
			return property.New(w), nil
		case float64:
			return property.New(w), nil
		case string:
			if w == computedValuePlaceholder {
				return property.New(property.Computed), nil
			}
			return property.New(w), nil
		case []any:
			arr := make([]property.Value, len(w))
			for i, elem := range w {
				ev, err := DeserializePropertyValue(elem, dec)
				if err != nil {
					return property.Value{}, err
				}
				arr[i] = ev
			}
			return property.New(arr), nil
		case map[string]any:
			obj, err := DeserializeProperties(w, dec)
			if err != nil {
				return property.Value{}, err
			}

			// This could be an asset or archive; if so, recover its type.
			if sig, hasSig := obj.GetOk(resource.SigKey); hasSig && sig.IsString() {
				switch sig.AsString() {
				case asset.AssetSig:
					a, err := deserializeAsset(obj)
					if err != nil {
						return property.Value{}, err
					}
					return property.New(a), nil
				case archive.ArchiveSig:
					a, err := deserializeArchive(obj)
					if err != nil {
						return property.Value{}, err
					}
					return property.New(a), nil
				case resource.SecretSig:
					ctV, cipherOk := obj.GetOk("ciphertext")
					ptV, plainOk := obj.GetOk("plaintext")
					if cipherOk && !ctV.IsString() {
						return property.Value{}, errors.New("malformed secret value: ciphertext must be a string")
					}
					if plainOk && !ptV.IsString() {
						return property.Value{}, errors.New("malformed secret value: plaintext must be a string")
					}
					if (!cipherOk && !plainOk) || (plainOk && cipherOk) {
						return property.Value{}, errors.New(
							"malformed secret value: exactly one of `ciphertext` or `plaintext` must be supplied",
						)
					}
					secret := &apitype.SecretV1{Sig: resource.SecretSig}
					if plainOk {
						secret.Plaintext = ptV.AsString()
					} else {
						secret.Ciphertext = ctV.AsString()
					}
					return deserializeSecret(ctx, secret, dec)
				case resource.ResourceReferenceSig:
					var packageVersion string
					if pvV, ok := obj.GetOk("packageVersion"); ok {
						if !pvV.IsString() {
							return property.Value{},
								errors.New("malformed resource reference: packageVersion must be a string")
						}
						packageVersion = pvV.AsString()
					}

					urnV, ok := obj.GetOk("urn")
					if !ok || !urnV.IsString() {
						return property.Value{}, errors.New("malformed resource reference: missing urn")
					}
					urn := resource.URN(urnV.AsString())

					ref := property.ResourceReference{
						URN:            urn,
						PackageVersion: packageVersion,
					}
					if urn.IsValid() {
						ref.Name = urn.Name()
						ref.Type = string(urn.Type())
					}
					// deserializeID handles two cases, one of which arose from a bug in a refactoring of
					// resource.ResourceReference that caused the raw ID PropertyValue to be serialized as a
					// map[string]any. In the normal case, the ID is serialized as a string.
					if idV, ok := obj.GetOk("id"); ok {
						switch {
						case idV.IsNull():
							// Component resource reference: no ID.
						case idV.IsString():
							// Custom resource reference. An empty string ID denotes an unknown ID.
							if idV.AsString() == "" {
								ref.ID = property.New(property.Computed)
							} else {
								ref.ID = idV
							}
						case idV.IsComputed():
							ref.ID = idV
						case idV.IsMap():
							legacy := idV.AsMap()
							v, has := legacy.GetOk("V")
							switch {
							case !has || v.IsNull():
								// Component resource reference: no ID.
							case v.IsString():
								if v.AsString() == "" {
									ref.ID = property.New(property.Computed)
								} else {
									ref.ID = v
								}
							case v.IsMap():
								// Custom resource reference with an unknown ID.
								ref.ID = property.New(property.Computed)
							default:
								return property.Value{}, errors.New("malformed resource reference: id must be a string")
							}
						default:
							return property.Value{}, errors.New("malformed resource reference: id must be a string")
						}
					}
					return property.New(ref), nil
				case resource.ByteStringSig:
					encodedV, ok := obj.GetOk("value")
					if !ok || !encodedV.IsString() {
						return property.Value{},
							errors.New("malformed byte string: missing or non-string 'value' field")
					}
					decoded, err := base64.StdEncoding.DecodeString(encodedV.AsString())
					if err != nil {
						return property.Value{},
							fmt.Errorf("malformed byte string: unable to parse 'value' field: %w", err)
					}
					return property.New(string(decoded)), nil
				case floatSignature:
					hexV, ok := obj.GetOk("value")
					if !ok || !hexV.IsString() {
						return property.Value{},
							errors.New("malformed float value: missing or non-string 'value' field")
					}
					bits, err := strconv.ParseUint(hexV.AsString(), 16, 64)
					if err != nil {
						return property.Value{},
							fmt.Errorf("malformed float value: unable to parse 'value' field: %w", err)
					}
					return property.New(math.Float64frombits(bits)), nil
				default:
					return property.Value{}, fmt.Errorf("unrecognized signature '%v' in property map", sig.GoString())
				}
			}

			// Otherwise, it's just a weakly typed object map.
			return property.New(obj), nil
		case *apitype.SecretV1:
			return deserializeSecret(ctx, w, dec)
		default:
			contract.Failf("Unrecognized property type %T: %v", v, reflect.ValueOf(v))
		}
	}

	return property.New(property.Null), nil
}

func secretPropertyValueFromPlaintext(plaintext string) (property.Value, error) {
	var elem any
	if err := json.Unmarshal([]byte(plaintext), &elem); err != nil {
		return property.Value{}, err
	}
	return DeserializePropertyValue(elem, config.NopDecrypter)
}

// FormatDeploymentDeserializationError formats deployment-related errors into user-friendly messages.
// It handles version compatibility errors and unsupported feature errors.
func FormatDeploymentDeserializationError(err error, stackName string) error {
	if unsupportedErr, ok := errors.AsType[*ErrDeploymentUnsupportedFeatures](err); ok {
		return fmt.Errorf(
			"the stack '%s' uses features that are not supported by this version of the Pulumi CLI: %s. "+
				"Please update your version of the Pulumi CLI",
			stackName, strings.Join(unsupportedErr.Features, ", "),
		)
	}

	switch {
	case errors.Is(err, ErrDeploymentSchemaVersionTooOld):
		return fmt.Errorf("the stack '%s' is too old to be used by this version of the Pulumi CLI",
			stackName)
	case errors.Is(err, ErrDeploymentSchemaVersionTooNew):
		return fmt.Errorf("the stack '%s' is newer than what this version of the Pulumi CLI understands. "+
			"Please update your version of the Pulumi CLI", stackName)
	}
	return fmt.Errorf("could not deserialize deployment: %w", err)
}
