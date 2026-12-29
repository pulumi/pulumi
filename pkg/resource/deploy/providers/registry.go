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

package providers

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"

	"github.com/blang/semver"
	uuid "github.com/gofrs/uuid"

	"github.com/pulumi/pulumi/pkg/v3/codegen/schema"
	pkgresource "github.com/pulumi/pulumi/pkg/v3/resource"
	"github.com/pulumi/pulumi/pkg/v3/resource/plugin"
	pkgWorkspace "github.com/pulumi/pulumi/pkg/v3/workspace"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag"
	"github.com/pulumi/pulumi/sdk/v3/go/common/env"
	"github.com/pulumi/pulumi/sdk/v3/go/common/providers"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/common/tokens"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
	envutil "github.com/pulumi/pulumi/sdk/v3/go/common/util/env"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/logging"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
	"github.com/pulumi/pulumi/sdk/v3/go/property"
)

const (
	// These are all internal settings that we use to store information about the provider in the Pulumi state, but
	// should not clash with existing provider keys. They're all nested under "__internal" to avoid this.
	internalKey string = "__internal"

	parameterizationKey string = "parameterization"
	nameKey             string = "name"
	pluginDownloadKey   string = "pluginDownloadURL"
	pluginChecksumsKey  string = "pluginChecksums"
	envVarMappingsKey   string = "envVarMappings"

	// versionKey is the key used to store the version of the provider in the Pulumi state. This is _not_ treated as an
	// internal key. As such a provider can't define it's own configuration key "version". However the "version" that is
	// put in the root of the property map is the package version, not the plugin version. This means for parameterized
	// providers we also need the plugin version saved in "__internal".
	versionKey string = "version"
)

func mustNewReference(urn resource.URN, id resource.ID) providers.Reference {
	ref, err := providers.NewReference(urn, id)
	contract.AssertNoErrorf(err, "could not create reference with URN '%v' and ID '%v'", urn, id)
	return ref
}

// UnknownID is a distinguished token used to indicate that a provider's ID is not known (e.g. because we are
// performing a preview).
const UnknownID = plugin.UnknownStringValue

// UnconfiguredID is a distinguished token used to indicate that a provider doesn't yet have an ID because it hasn't
// been configured yet. This should never be returned back to SDKs by the engine but is used for internal tracking so we
// maximally reuse provider instances but only configure them once.
const UnconfiguredID = "unconfigured"

func getInternal(inputs property.Map) (property.Map, error) {
	internalInputs := inputs.Get(internalKey)
	if internalInputs.IsNull() {
		// __internal is missing, this is probably state from an old engine just fallback to looking in the base
		// properties.
		return inputs, nil
	}
	if internalInputs.IsMap() {
		return internalInputs.AsMap(), nil
	}
	return property.Map{}, fmt.Errorf("'%s' must be an object", internalKey)
}

// setInternal sets a value in the "__internal" section of the property map. If the "__internal" section does not exist,
// it is created.
func setInternal(inputs property.Map, key string, value property.Value) property.Map {
	internalInputs := inputs.Get(internalKey)
	var internalMap property.Map
	if internalInputs.IsMap() {
		internalMap = internalInputs.AsMap()
	}
	internalMap = internalMap.Set(key, value)
	return inputs.Set(internalKey, property.New(internalMap))
}

// SetProviderChecksums sets the provider plugin checksums in the given property map.
func SetProviderChecksums(inputs property.Map, value map[string][]byte) property.Map {
	propMap := make(map[string]property.Value)
	for key, checksum := range value {
		hex := hex.EncodeToString(checksum)
		propMap[key] = property.New(hex)
	}
	return setInternal(inputs, pluginChecksumsKey, property.New(propMap))
}

// GetProviderChecksums fetches a provider plugin checksums from the given property map.
// If the checksums is not set, this function returns nil.
func GetProviderChecksums(inputs property.Map) (map[string][]byte, error) {
	if inputs.Get(internalKey).IsNull() {
		return nil, nil
	}
	internalInputs, err := getInternal(inputs)
	if err != nil {
		return nil, err
	}
	checksums, ok := internalInputs.GetOk(pluginChecksumsKey)
	if !ok {
		return nil, nil
	}
	if !checksums.IsMap() {
		return nil, fmt.Errorf("'%s' must be an object", pluginChecksumsKey)
	}
	result := make(map[string][]byte)
	for key, value := range checksums.AsMap().All() {
		if !value.IsString() {
			return nil, fmt.Errorf("'%s[%s]' must be a string", pluginChecksumsKey, key)
		}

		bytes, err := hex.DecodeString(value.AsString())
		if err != nil {
			return nil, fmt.Errorf("'%s[%s]' must be a hexadecimal string", pluginChecksumsKey, key)
		}

		result[key] = bytes
	}

	return result, nil
}

// SetProviderURL sets the provider plugin download server URL in the given property map.
func SetProviderURL(inputs property.Map, value string) property.Map {
	return setInternal(inputs, pluginDownloadKey, property.New(value))
}

// GetProviderDownloadURL fetches a provider plugin download server URL from the given property map.
// If the server URL is not set, this function returns "".
func GetProviderDownloadURL(inputs property.Map) (string, error) {
	internalInputs, err := getInternal(inputs)
	if err != nil {
		return "", err
	}

	url, ok := internalInputs.GetOk(pluginDownloadKey)
	if !ok {
		return "", nil
	}
	if !url.IsString() {
		return "", fmt.Errorf("'%s' must be a string", pluginDownloadKey)
	}
	return url.AsString(), nil
}

// Sets the provider version in the given property map.
func SetProviderVersion(inputs property.Map, value *semver.Version) property.Map {
	// We add the __internal key here even though we're not going to use it, this is so later checks for "name" etc see
	// __internal, and don't try and look up the key from the root config where a provider may just have a config key
	// itself of the same text.
	internalInputs := inputs.Get(internalKey)
	var internalMap property.Value
	if internalInputs.IsMap() {
		internalMap = internalInputs
	} else {
		internalMap = property.New(property.Map{})
	}
	inputs = inputs.Set(internalKey, internalMap)
	inputs = inputs.Set(versionKey, property.New(value.String()))
	return inputs
}

// GetProviderVersion fetches and parses a provider version from the given property map. If the
// version property is not present, this function returns nil.
func GetProviderVersion(inputs property.Map) (*semver.Version, error) {
	internalInputs, err := getInternal(inputs)
	if err != nil {
		return nil, err
	}

	// If this is a parameterized provider, the version is stored in the internal section.
	// Else it's on the base properties.
	if _, has := internalInputs.GetOk(parameterizationKey); has {
		inputs = internalInputs
	}

	version, ok := inputs.GetOk(versionKey)
	if !ok {
		return nil, nil
	}

	if !version.IsString() {
		return nil, fmt.Errorf("'%s' must be a string", versionKey)
	}

	sv, err := semver.ParseTolerant(version.AsString())
	if err != nil {
		return nil, fmt.Errorf("could not parse provider version: %w", err)
	}
	return &sv, nil
}

// Sets the provider name in the given property map.
func SetProviderName(inputs property.Map, name tokens.Package) property.Map {
	return setInternal(inputs, nameKey, property.New(name.String()))
}

// GetProviderName fetches and parses a provider name from the given property map. If the
// name property is not present, this function returns the passed in name.
func GetProviderName(name tokens.Package, inputs property.Map) (tokens.Package, error) {
	internalInputs, err := getInternal(inputs)
	if err != nil {
		return "", err
	}

	nameProperty, ok := internalInputs.GetOk(nameKey)
	if !ok {
		return name, nil
	}

	if !nameProperty.IsString() {
		return "", fmt.Errorf("'%s' must be a string", nameKey)
	}

	nameString := nameProperty.AsString()
	if nameString == "" {
		return "", fmt.Errorf("'%s' must not be empty", nameKey)
	}

	return tokens.Package(nameString), nil
}

// Sets the provider parameterization in the given property map, this should be called _after_ SetVersion.
func SetProviderParameterization(inputs property.Map, value *workspace.Parameterization) property.Map {
	// SetVersion will have written the base plugin version to inputs["version"], if we're parameterized we need to move
	// it, and replace it with our package version.

	inputs = setInternal(inputs, versionKey, inputs.Get(versionKey))
	inputs = inputs.Set(versionKey, property.New(value.Version.String()))
	// We don't write name here because we can reconstruct that from the providers type token
	inputs = setInternal(inputs, parameterizationKey, property.New(
		base64.StdEncoding.EncodeToString(value.Value)))
	return inputs
}

// GetEnvironmentVariableMappings fetches environment variable remappings.
// Returns a map of NEW_KEY -> OLD_KEY mappings.
// If NEW_KEY exists in the environment, the provider will see OLD_KEY=value(NEW_KEY).
func GetEnvironmentVariableMappings(
	inputs property.Map,
) (map[string]string, error) {
	internalInputs, err := getInternal(inputs)
	if err != nil {
		return nil, err
	}
	mappings, ok := internalInputs.GetOk(envVarMappingsKey)
	if !ok {
		return nil, nil
	}
	if !mappings.IsMap() {
		return nil, fmt.Errorf("'%s' must be an object", envVarMappingsKey)
	}
	result := make(map[string]string)
	for k, v := range mappings.AsMap().All() {
		if !v.IsString() {
			return nil, fmt.Errorf("'%s[%s]' must be a string", envVarMappingsKey, k)
		}
		// NEW_KEY -> OLD_KEY: take value from NEW_KEY, apply to OLD_KEY
		result[k] = v.AsString()
	}
	return result, nil
}

// SetEnvironmentVariableMappings sets environment variable remappings in the given property map.
// The mappings map should be NEW_KEY -> OLD_KEY (if NEW_KEY exists, provider sees OLD_KEY=value(NEW_KEY)).
func SetEnvironmentVariableMappings(inputs property.Map, mappings map[string]string) property.Map {
	propMap := make(map[string]property.Value)
	for newKey, oldKey := range mappings {
		propMap[newKey] = property.New(oldKey)
	}
	inputs = setInternal(inputs, envVarMappingsKey, property.New(propMap))
	return inputs
}

// buildEnvWithMappings creates an env.Env with the given mappings applied.
// Mappings are NEW_KEY -> OLD_KEY: if NEW_KEY exists in the environment, the
// returned env will have OLD_KEY set to the value of NEW_KEY.
func buildEnvWithMappings(mappings map[string]string) env.Env {
	baseStore := env.Global().GetStore()
	if len(mappings) > 0 {
		mappedStore := make(env.MapStore)
		for newKey, oldKey := range mappings {
			if value, ok := baseStore.Raw(newKey); ok {
				mappedStore[oldKey] = value
			}
		}
		if len(mappedStore) > 0 {
			baseStore = envutil.JoinStore(mappedStore, baseStore)
		}
	}
	return envutil.NewEnv(baseStore)
}

// GetProviderParameterization fetches and parses a provider parameterization from the given property map. If the
// parameterization property is not present, this function returns nil.
func GetProviderParameterization(
	name tokens.Package, inputs property.Map,
) (*workspace.Parameterization, error) {
	internalInputs, err := getInternal(inputs)
	if err != nil {
		return nil, err
	}

	parameter, ok := internalInputs.GetOk(parameterizationKey)
	if !ok {
		return nil, nil
	}

	if !parameter.IsString() {
		return nil, fmt.Errorf("'%s' must be of type string", parameterizationKey)
	}
	bytes, err := base64.StdEncoding.DecodeString(parameter.AsString())
	if err != nil {
		return nil, fmt.Errorf("could not decode base64 parameter value: %w", err)
	}

	version, ok := inputs.GetOk(versionKey)
	if !ok {
		return nil, errors.New("must have a 'version' field")
	}
	if !version.IsString() {
		return nil, errors.New("must have a 'version' field of type string")
	}
	sv, err := semver.Parse(version.AsString())
	if err != nil {
		return nil, fmt.Errorf("could not parse provider version: %w", err)
	}

	return &workspace.Parameterization{
		Name:    string(name),
		Version: sv,
		Value:   bytes,
	}, nil
}

// Registry manages the lifecylce of provider resources and their plugins and handles the resolution of provider
// references to loaded plugins.
//
// When a registry is created, it is handed the set of old provider resources that it will manage. Each provider
// resource in this set is loaded and configured as per its recorded inputs and registered under the provider
// reference that corresponds to its URN and ID, both of which must be known. At this point, the created registry is
// prepared to be used to manage the lifecycle of these providers as well as any new provider resources requested by
// invoking the registry's CRUD operations.
//
// In order to fit neatly in to the existing infrastructure for managing resources using Pulumi, a provider regidstry
// itself implements the plugin.Provider interface.
type Registry struct {
	plugin.NotForwardCompatibleProvider

	qualifiedStackName string
	pctx               *plugin.Context
	isPreview          bool
	providers          map[providers.Reference]plugin.Provider
	builtins           plugin.Provider
	aliases            map[resource.URN]resource.URN
	m                  sync.RWMutex
}

var _ plugin.Provider = (*Registry)(nil)

func loadProvider(ctx context.Context, pkg tokens.Package, version *semver.Version, downloadURL string,
	checksums map[string][]byte, pctx *plugin.Context, builtins plugin.Provider, e env.Env,
) (plugin.Provider, error) {
	if builtins != nil && pkg == "pulumi" {
		return builtins, nil
	}

	descriptor := workspace.PluginDescriptor{
		Kind:              apitype.ResourcePlugin,
		Name:              string(pkg),
		Version:           version,
		PluginDownloadURL: downloadURL,
		Checksums:         checksums,
	}
	descriptor, attach, err := pctx.ResolvePluginForExecution(descriptor)
	if err != nil {
		return nil, err
	}

	provider, err := pctx.Host.Provider(pctx, descriptor, e)
	if err == nil || attach {
		return provider, err
	}

	// host.Provider _might_ return MissingError,  this could be due to the fact that a transitive
	// version of a plugin is required which are not picked up by initial pass of required plugin
	// installations or because of bugs in GetRequiredPlugins. Instead of reporting an error, we first try to
	// install the plugin now, and only error if we can't do that.
	_, ok := errors.AsType[*workspace.MissingError](err)
	if !ok {
		// Not a MissingError, return the original error.
		return nil, err
	}

	// Try to install the plugin, unless auto plugin installs are turned off, we have all the specific information we
	// need to do so here while once we call into `host.Provider` we no longer have the download URL or checksums.
	if env.DisableAutomaticPluginAcquisition.Value() {
		return nil, err
	}

	descriptor, err = pctx.ProviderLock.ForDownload(descriptor)
	if err != nil {
		return nil, err
	}

	log := func(sev diag.Severity, msg string) {
		pctx.Host.Log(sev, "", msg, 0)
	}

	_, err = pkgWorkspace.InstallPlugin(ctx, descriptor, log, schema.NewLoaderServerFromContext, pctx.CloudCredentialEnv)
	if err != nil {
		return nil, err
	}

	// Try to load the provider again, this time it should succeed.
	return pctx.Host.Provider(pctx, descriptor, e)
}

// loadParameterizedProvider wraps loadProvider to also support loading parameterized providers.
func loadParameterizedProvider(
	ctx context.Context,
	name tokens.Package, version *semver.Version, downloadURL string, checksums map[string][]byte,
	parameter *workspace.Parameterization,
	pctx *plugin.Context, builtins plugin.Provider,
	e env.Env,
) (plugin.Provider, error) {
	provider, err := loadProvider(ctx, name, version, downloadURL, checksums, pctx, builtins, e)
	if err != nil {
		return nil, err
	}

	if parameter != nil {
		resp, err := provider.Parameterize(context.TODO(), plugin.ParameterizeRequest{
			Parameters: &plugin.ParameterizeValue{
				Name:    parameter.Name,
				Version: parameter.Version,
				Value:   parameter.Value,
			},
		})
		if err != nil {
			return nil, err
		}
		if resp.Name != parameter.Name {
			return nil, fmt.Errorf("parameterize response name %q does not match expected package %q", resp.Name, parameter.Name)
		}
	}
	return provider, nil
}

// FilterProviderConfig filters out the __internal key from provider state so the resulting map can be passed to
// provider plugins.
func FilterProviderConfig(inputs property.Map) property.Map {
	results := make(map[string]property.Value)
	for k, v := range inputs.All() {
		if k == internalKey {
			continue
		}
		results[k] = v
	}
	return property.NewMap(results)
}

// NewRegistry creates a new provider registry using the given plugin context.
func NewRegistry(
	pctx *plugin.Context, qualifiedStackName string, isPreview bool, builtins plugin.Provider,
) *Registry {
	return &Registry{
		pctx:               pctx,
		qualifiedStackName: qualifiedStackName,
		isPreview:          isPreview,
		providers:          make(map[providers.Reference]plugin.Provider),
		builtins:           builtins,
		aliases:            make(map[resource.URN]resource.URN),
	}
}

func (r *Registry) configureProvider(ctx context.Context, provider plugin.Provider, req plugin.ConfigureRequest) error {
	_, err := provider.Configure(ctx, req)
	return plugin.ConfigureError(err, r.qualifiedStackName)
}

// GetProvider returns the provider plugin that is currently registered under the given reference, if any.
func (r *Registry) GetProvider(ref providers.Reference) (plugin.Provider, bool) {
	r.m.RLock()
	defer r.m.RUnlock()

	logging.V(7).Infof("GetProvider(%v)", ref)

	provider, ok := r.providers[ref]
	return provider, ok
}

func (r *Registry) setProvider(ref providers.Reference, provider plugin.Provider) {
	r.m.Lock()
	defer r.m.Unlock()

	r.setProviderLocked(ref, provider)
}

// setProviderLocked sets the provider at ref. Must be called with r.m held.
func (r *Registry) setProviderLocked(ref providers.Reference, provider plugin.Provider) {
	logging.V(7).Infof("setProvider(%v)", ref)

	r.providers[ref] = provider

	if alias, ok := r.aliases[ref.URN()]; ok {
		r.providers[mustNewReference(alias, ref.ID())] = provider
	}
}

// setProviderAndCloseOld sets the provider at ref and closes any previously registered provider at that ref.
// This should be used when overwriting is expected (e.g., Update) to avoid leaking the old provider instance.
func (r *Registry) setProviderAndCloseOld(ref providers.Reference, provider plugin.Provider) {
	r.m.Lock()
	oldProvider, hadOld := r.providers[ref]
	r.setProviderLocked(ref, provider)
	r.m.Unlock()

	if hadOld && oldProvider != provider {
		logging.V(7).Infof("setProviderAndCloseOld(%v): closing old provider", ref)
		contract.IgnoreClose(oldProvider)
	}
}

// setProviderIfNotExists atomically sets the provider at ref only if no provider is currently registered there.
// Returns true if the provider was set, false if a provider already existed (in which case the caller should
// close their provider instance to avoid leaks).
func (r *Registry) setProviderIfNotExists(ref providers.Reference, provider plugin.Provider) bool {
	r.m.Lock()
	defer r.m.Unlock()

	if _, ok := r.providers[ref]; ok {
		logging.V(7).Infof("setProviderIfNotExists(%v): already exists", ref)
		return false
	}

	logging.V(7).Infof("setProviderIfNotExists(%v): set", ref)
	r.providers[ref] = provider

	if alias, ok := r.aliases[ref.URN()]; ok {
		r.providers[mustNewReference(alias, ref.ID())] = provider
	}
	return true
}

func (r *Registry) deleteProvider(ref providers.Reference) (plugin.Provider, bool) {
	r.m.Lock()
	defer r.m.Unlock()

	provider, ok := r.providers[ref]
	if !ok {
		logging.V(7).Infof("deleteProvider(%v): false", ref)
		return nil, false
	}
	delete(r.providers, ref)
	logging.V(7).Infof("deleteProvider(%v): true", ref)
	return provider, true
}

// The rest of the methods below are the implementation of the plugin.Provider interface methods.

func (r *Registry) Close() error {
	return nil
}

func (r *Registry) label() string {
	return "ProviderRegistry"
}

func (r *Registry) Handshake(
	context.Context, plugin.ProviderHandshakeRequest,
) (*plugin.ProviderHandshakeResponse, error) {
	contract.Failf("Handshake must not be called on the provider registry")

	return nil, errors.New("the provider registry does not support handshake")
}

func (r *Registry) Parameterize(context.Context, plugin.ParameterizeRequest) (plugin.ParameterizeResponse, error) {
	contract.Failf("Parameterize must not be called on the provider registry")

	return plugin.ParameterizeResponse{}, errors.New("the provider registry has no parameters")
}

// GetSchema returns the JSON-serialized schema for the provider.
func (r *Registry) GetSchema(context.Context, plugin.GetSchemaRequest) (plugin.GetSchemaResponse, error) {
	contract.Failf("GetSchema must not be called on the provider registry")

	return plugin.GetSchemaResponse{}, errors.New("the provider registry has no schema")
}

func (r *Registry) GetMapping(context.Context, plugin.GetMappingRequest) (plugin.GetMappingResponse, error) {
	contract.Failf("GetMapping must not be called on the provider registry")

	return plugin.GetMappingResponse{}, errors.New("the provider registry has no mappings")
}

func (r *Registry) GetMappings(context.Context, plugin.GetMappingsRequest) (plugin.GetMappingsResponse, error) {
	contract.Failf("GetMappings must not be called on the provider registry")

	return plugin.GetMappingsResponse{}, errors.New("the provider registry has no mappings")
}

// CheckConfig validates the configuration for this resource provider.
func (r *Registry) CheckConfig(context.Context, plugin.CheckConfigRequest) (plugin.CheckConfigResponse, error) {
	contract.Failf("CheckConfig must not be called on the provider registry")
	return plugin.CheckConfigResponse{}, errors.New("the provider registry is not configurable")
}

// DiffConfig checks what impacts a hypothetical change to this provider's configuration will have on the provider.
func (r *Registry) DiffConfig(context.Context, plugin.DiffConfigRequest) (plugin.DiffConfigResponse, error) {
	contract.Failf("DiffConfig must not be called on the provider registry")
	return plugin.DiffResult{}, errors.New("the provider registry is not configurable")
}

func (r *Registry) Configure(context.Context, plugin.ConfigureRequest) (plugin.ConfigureResponse, error) {
	contract.Failf("Configure must not be called on the provider registry")
	return plugin.ConfigureResponse{}, errors.New("the provider registry is not configurable")
}

// Check validates the configuration for a particular provider resource.
//
// The particulars of Check are a bit subtle for a few reasons:
//   - we need to load the provider for the package indicated by the type name portion provider resource's URN in order
//     to check its config
//   - we need to keep the newly-loaded provider around in case we need to diff its config
//   - if we are running a preview, we need to configure the provider, as its corresponding CRUD operations will not run
//     (we would normally configure the provider in Create or Update).
func (r *Registry) Check(ctx context.Context, req plugin.CheckRequest) (plugin.CheckResponse, error) {
	contract.Requiref(providers.IsProviderType(req.URN.Type()), "urn", "must be a provider type, got %v", req.URN.Type())

	label := fmt.Sprintf("%s.Check(%s)", r.label(), req.URN)
	logging.V(7).Infof("%s executing (#oldInputs=%d,#newInputs=%d)",
		label, req.OldInputs.Len(), req.NewInputs.Len())

	// Parse the version from the provider properties and load the provider.
	providerPkg := providers.GetProviderPackage(req.URN.Type())
	name, err := GetProviderName(providerPkg, req.NewInputs)
	if err != nil {
		return plugin.CheckResponse{Failures: []plugin.CheckFailure{{
			Property: "name", Reason: err.Error(),
		}}}, nil
	}
	version, err := GetProviderVersion(req.NewInputs)
	if err != nil {
		return plugin.CheckResponse{Failures: []plugin.CheckFailure{{
			Property: "version", Reason: err.Error(),
		}}}, nil
	}
	downloadURL, err := GetProviderDownloadURL(req.NewInputs)
	if err != nil {
		return plugin.CheckResponse{Failures: []plugin.CheckFailure{{
			Property: "pluginDownloadURL", Reason: err.Error(),
		}}}, nil
	}
	parameter, err := GetProviderParameterization(providerPkg, req.NewInputs)
	if err != nil {
		return plugin.CheckResponse{Failures: []plugin.CheckFailure{{
			Property: "parameter", Reason: err.Error(),
		}}}, nil
	}

	envVarMappings, err := GetEnvironmentVariableMappings(req.NewInputs)
	if err != nil {
		return plugin.CheckResponse{Failures: []plugin.CheckFailure{{
			Property: "envVarMappings", Reason: err.Error(),
		}}}, nil
	}

	checksums, err := GetProviderChecksums(req.NewInputs)
	if err != nil {
		return plugin.CheckResponse{Failures: []plugin.CheckFailure{{
			Property: resource.PropertyKey(pluginChecksumsKey), Reason: err.Error(),
		}}}, nil
	}
	provider, err := loadParameterizedProvider(
		ctx, name, version, downloadURL, checksums, parameter, r.pctx, r.builtins, buildEnvWithMappings(envVarMappings))
	if err != nil {
		return plugin.CheckResponse{}, err
	}
	if provider == nil {
		return plugin.CheckResponse{}, errors.New("could not find plugin")
	}

	// Check the provider's config. If the check fails, unload the provider.
	resp, err := provider.CheckConfig(ctx, plugin.CheckConfigRequest{
		URN:           req.URN,
		Olds:          FilterProviderConfig(req.OldInputs),
		News:          FilterProviderConfig(req.NewInputs),
		AllowUnknowns: true,
	})
	if len(resp.Failures) != 0 || err != nil {
		contract.IgnoreClose(provider)
		var failures []plugin.CheckFailure
		for _, f := range resp.Failures {
			failures = append(failures, plugin.CheckFailure{Property: f.Property, Reason: f.Reason})
		}
		return plugin.CheckResponse{Failures: failures}, err
	}

	// Create a provider reference using the URN and the unconfigured ID and register the provider.
	r.setProvider(mustNewReference(req.URN, UnconfiguredID), provider)

	// If the provider tries to drop the versions field reset it back to the original value.
	if _, ok := resp.Properties.GetOk(versionKey); !ok {
		// Only set it if we had it originally
		if _, ok := req.NewInputs.GetOk(versionKey); ok {
			resp.Properties = resp.Properties.Set(versionKey, req.NewInputs.Get(versionKey))
		}
	}
	// If the provider tries to change the version field return an error
	if newV, ok := resp.Properties.GetOk(versionKey); ok {
		if oldV, ok := req.NewInputs.GetOk(versionKey); ok {
			if !oldV.Equals(newV) {
				return plugin.CheckResponse{}, fmt.Errorf("provider %q attempted to change version from %q to %q",
					req.URN, oldV.AsString(), newV.AsString())
			}
		}
	}

	// We stripped __internal off of "News" when we passed it to CheckConfig, we need to readd it the checked
	// properties returned from the plugin. Only add __internal back if it was originally in the inputs.
	if _, has := req.NewInputs.GetOk(internalKey); has {
		// Before we reset it warn the user that the providers data is being discarded
		if _, has := resp.Properties.GetOk(internalKey); has {
			r.pctx.Host.Log(diag.Warning, req.URN, "provider attempted to use __internal key that is reserved by the engine", 0)
		}
		resp.Properties = resp.Properties.Set(internalKey, req.NewInputs.Get(internalKey))
	}

	return plugin.CheckResponse{Properties: resp.Properties}, nil
}

// RegisterAliases informs the registry that the new provider object with the given URN is aliased to the given list
// of URNs.
func (r *Registry) RegisterAlias(providerURN, alias resource.URN) {
	r.m.Lock()
	defer r.m.Unlock()

	if providerURN != alias {
		r.aliases[providerURN] = alias
	}
}

// Diff diffs the configuration of the indicated provider. The provider corresponding to the given URN must have
// previously been loaded by a call to Check.
func (r *Registry) Diff(ctx context.Context, req plugin.DiffRequest) (plugin.DiffResponse, error) {
	contract.Requiref(req.ID != "", "id", "must not be empty")

	label := fmt.Sprintf("%s.Diff(%s,%s)", r.label(), req.URN, req.ID)
	logging.V(7).Infof("%s: executing (#oldInputs=%d#oldOutputs=%d,#newInputs=%d)",
		label, req.OldInputs.Len(), req.OldOutputs.Len(), req.NewInputs.Len())

	// Create a reference using the URN and the unconfigured ID and fetch the provider.
	provider, ok := r.GetProvider(mustNewReference(req.URN, UnconfiguredID))
	if !ok {
		// If the provider was not found in the registry under its URN and the unconfigured ID, then it must have not have
		// been subject to a call to `Check`. This can happen when we are diffing a provider's inputs as part of
		// evaluating the fanout of a delete-before-replace operation. In this case, we can just use the old provider
		// (which we should have loaded during diff search), and we will not unload it.
		provider, ok = r.GetProvider(mustNewReference(req.URN, req.ID))
		contract.Assertf(ok, "Provider must have been registered at some point for DBR Diff (%v::%v)", req.URN, req.ID)
	}

	// Diff the properties.
	filteredNewInputs := FilterProviderConfig(req.NewInputs)
	diff, err := provider.DiffConfig(context.Background(), plugin.DiffConfigRequest{
		URN:           req.URN,
		OldInputs:     FilterProviderConfig(req.OldInputs),
		OldOutputs:    req.OldOutputs, // OldOutputs is already filtered
		NewInputs:     filteredNewInputs,
		AllowUnknowns: req.AllowUnknowns,
		IgnoreChanges: req.IgnoreChanges,
	})
	if err != nil {
		return plugin.DiffResult{Changes: plugin.DiffUnknown}, err
	}
	if diff.Changes == plugin.DiffUnknown {
		if req.OldOutputs.Equals(filteredNewInputs) {
			diff.Changes = plugin.DiffNone
		} else {
			diff.Changes = plugin.DiffSome
		}
	}

	// If the diff requires replacement, unload the provider: the engine will reload it during its replacememnt Check.
	if diff.Replace() {
		contract.IgnoreClose(provider)
	}

	logging.V(7).Infof("%s: executed (%#v, %#v)", label, diff.Changes, diff.ReplaceKeys)

	return diff, nil
}

// Same executes as part of the "Same" step for a provider that has not changed. It configures the provider
// instance with the given state and fixes up aliases.
//
// If fromCheck is true, we attempt to reuse a provider registered during Check/Diff. This should be true
// when called from SameStep.Apply after the Check→Diff flow determined the provider hasn't changed.
// If fromCheck is false (e.g., called from EnsureProvider for dependency diffing), we always load fresh
// and do not touch the UnconfiguredID entry, which may be in use by a concurrent provider update.
func (r *Registry) Same(ctx context.Context, res *pkgresource.State, fromCheck bool) error {
	urn := res.URN
	if !providers.IsProviderType(urn.Type()) {
		return fmt.Errorf("urn %v is not a provider type", urn)
	}

	// Ensure that this provider has a known ID.
	if res.ID == "" || res.ID == UnknownID {
		return fmt.Errorf("provider '%v' has an unknown ID", urn)
	}

	ref := mustNewReference(urn, res.ID)
	logging.V(7).Infof("Same(%v, fromCheck=%v)", ref, fromCheck)

	// If this provider is already configured, then we're done.
	_, ok := r.GetProvider(ref)
	if ok {
		return nil
	}

	inputs := resource.FromResourcePropertyMap(res.Inputs)

	// We may have started this provider up for Check/Diff, but then decided to Same it, if so we can just
	// reuse that instance, but as we're now configuring it remove the unconfigured ID from the provider map
	// so nothing else tries to use it.
	//
	// IMPORTANT: We only do this when fromCheck is true (i.e., we're coming from SameStep.Apply after Check/Diff).
	// When fromCheck is false (e.g., called from EnsureProvider for dependency diffing), we must NOT touch
	// the UnconfiguredID entry, as it may belong to a concurrent provider update operation (Check→Diff→Update).
	// See https://github.com/pulumi/pulumi/issues/20529
	var provider plugin.Provider
	if fromCheck {
		provider, ok = r.deleteProvider(mustNewReference(urn, UnconfiguredID))
	}
	if !ok {
		// Else we need to load it fresh
		providerPkg := providers.GetProviderPackage(urn.Type())

		// Parse the provider version, then load, configure, and register the provider.
		name, err := GetProviderName(providerPkg, inputs)
		if err != nil {
			return fmt.Errorf("parse name for %v provider '%v': %w", providerPkg, urn, err)
		}
		version, err := GetProviderVersion(inputs)
		if err != nil {
			return fmt.Errorf("parse version for %v provider '%v': %w", providerPkg, urn, err)
		}
		downloadURL, err := GetProviderDownloadURL(inputs)
		if err != nil {
			return fmt.Errorf("parse download URL for %v provider '%v': %w", providerPkg, urn, err)
		}
		parameter, err := GetProviderParameterization(providerPkg, inputs)
		if err != nil {
			return fmt.Errorf("parse parameter for %v provider '%v': %w", providerPkg, urn, err)
		}
		envVarMappings, err := GetEnvironmentVariableMappings(inputs)
		if err != nil {
			return fmt.Errorf("get environment variable mappings for %v provider '%v': %w", providerPkg, urn, err)
		}

		checksums, err := GetProviderChecksums(inputs)
		if err != nil {
			return fmt.Errorf("parse checksums for %v provider '%v': %w", providerPkg, urn, err)
		}
		provider, err = loadParameterizedProvider(
			ctx, name, version, downloadURL, checksums, parameter, r.pctx, r.builtins, buildEnvWithMappings(envVarMappings))
		if err != nil {
			return fmt.Errorf("load plugin for %v provider '%v': %w", providerPkg, urn, err)
		}
		if provider == nil {
			return fmt.Errorf("find plugin for %v provider '%v' at version %v", providerPkg, urn, version)
		}
	}
	contract.Assertf(provider != nil, "provider must not be nil")

	name := urn.Name()
	typ := urn.Type()

	filteredInputs := FilterProviderConfig(inputs)
	if err := r.configureProvider(context.Background(), provider, plugin.ConfigureRequest{
		URN:    &urn,
		Name:   &name,
		Type:   &typ,
		ID:     &res.ID,
		Inputs: filteredInputs,
	}); err != nil {
		contract.IgnoreClose(provider)
		return fmt.Errorf("configure provider '%v': %w", urn, err)
	}

	logging.V(7).Infof("loaded provider %v", ref)

	// When fromCheck is false, we're loading from state for dependency diffing. Another thread may have
	// registered the provider (via Update) while we were loading/configuring. Use setProviderIfNotExists
	// to avoid overwriting and leaking our instance if that happened.
	if fromCheck {
		r.setProvider(ref, provider)
	} else {
		if !r.setProviderIfNotExists(ref, provider) {
			// A provider was already registered (likely by a concurrent Update). Close ours to avoid leaks.
			contract.IgnoreClose(provider)
		}
	}

	return nil
}

// Create configures the provider with the given URN using the indicated configuration, assigns it an ID, and
// registers it under the assigned (URN, ID).
//
// The provider must have been loaded by a prior call to Check.
func (r *Registry) Create(ctx context.Context, req plugin.CreateRequest) (plugin.CreateResponse, error) {
	label := fmt.Sprintf("%s.Create(%s)", r.label(), req.URN)
	logging.V(7).Infof("%s executing (#news=%v)", label, req.Properties.Len())

	// Fetch the unconfigured provider, configure it, and register it under a new ID. We remove the
	// unconfigured ID from the provider map so nothing else tries to use and re-configure this instance.
	provider, ok := r.deleteProvider(mustNewReference(req.URN, UnconfiguredID))
	if !ok {
		// The unconfigured provider may have been Same'd after Check and this provider could be a replacement create.
		// In which case we need to start up a fresh copy.

		providerPkg := providers.GetProviderPackage(req.URN.Type())

		// Parse the provider version, then load, configure, and register the provider.
		name, err := GetProviderName(providerPkg, req.Properties)
		if err != nil {
			return plugin.CreateResponse{Status: resource.StatusUnknown},
				fmt.Errorf("parse name for %v provider '%v': %w", providerPkg, req.URN, err)
		}
		version, err := GetProviderVersion(req.Properties)
		if err != nil {
			return plugin.CreateResponse{Status: resource.StatusUnknown},
				fmt.Errorf("parse version for %v provider '%v': %w", providerPkg, req.URN, err)
		}
		downloadURL, err := GetProviderDownloadURL(req.Properties)
		if err != nil {
			return plugin.CreateResponse{Status: resource.StatusUnknown},
				fmt.Errorf("parse download URL for %v provider '%v': %w", providerPkg, req.URN, err)
		}
		parameter, err := GetProviderParameterization(providerPkg, req.Properties)
		if err != nil {
			return plugin.CreateResponse{Status: resource.StatusUnknown},
				fmt.Errorf("parse parameter for %v provider '%v': %w", providerPkg, req.URN, err)
		}

		envVarMappings, err := GetEnvironmentVariableMappings(req.Properties)
		if err != nil {
			return plugin.CreateResponse{Status: resource.StatusUnknown},
				fmt.Errorf("get environment variable mappings for %v provider '%v': %w", providerPkg, req.URN, err)
		}

		checksums, err := GetProviderChecksums(req.Properties)
		if err != nil {
			return plugin.CreateResponse{Status: resource.StatusUnknown},
				fmt.Errorf("parse checksums for %v provider '%v': %w", providerPkg, req.URN, err)
		}
		provider, err = loadParameterizedProvider(
			ctx, name, version, downloadURL, checksums, parameter, r.pctx, r.builtins, buildEnvWithMappings(envVarMappings))
		if err != nil {
			return plugin.CreateResponse{Status: resource.StatusUnknown},
				fmt.Errorf("load plugin for %v provider '%v': %w", providerPkg, req.URN, err)
		}
		if provider == nil {
			return plugin.CreateResponse{Status: resource.StatusUnknown},
				fmt.Errorf("find plugin for %v provider '%v' at version %v", providerPkg, req.URN, version)
		}
	}

	id := resource.ID(UnknownID)
	if !req.Preview {
		// generate a new uuid
		uuid, err := uuid.NewV4()
		if err != nil {
			return plugin.CreateResponse{Status: resource.StatusOK}, err
		}
		id = resource.ID(uuid.String())
		contract.Assertf(id != UnknownID, "resource ID must not be unknown")
	}

	name := req.URN.Name()
	typ := req.URN.Type()

	filteredProperties := FilterProviderConfig(req.Properties)
	if err := r.configureProvider(context.Background(), provider, plugin.ConfigureRequest{
		URN:    &req.URN,
		Name:   &name,
		Type:   &typ,
		ID:     &id,
		Inputs: filteredProperties,
	}); err != nil {
		return plugin.CreateResponse{Status: resource.StatusOK}, err
	}

	r.setProvider(mustNewReference(req.URN, id), provider)
	return plugin.CreateResponse{
		ID:         id,
		Properties: filteredProperties,
		Status:     resource.StatusOK,
	}, nil
}

// Update configures the provider with the given URN and ID using the indicated configuration and registers it at the
// reference indicated by the (URN, ID) pair.
//
// The provider must have been loaded by a prior call to Check.
func (r *Registry) Update(ctx context.Context, req plugin.UpdateRequest) (plugin.UpdateResponse, error) {
	label := fmt.Sprintf("%s.Update(%s,%s)", r.label(), req.ID, req.URN)
	logging.V(7).Infof("%s: executing (#oldInputs=%d#oldOutputs=%d,#newInputs=%d)",
		label, req.OldInputs.Len(), req.OldOutputs.Len(), req.NewInputs.Len())

	// Fetch the unconfigured provider, configure it, and register it under a new ID. We remove the
	// unconfigured ID from the provider map so nothing else tries to use and re-configure this instance.
	provider, ok := r.deleteProvider(mustNewReference(req.URN, UnconfiguredID))
	contract.Assertf(ok, "'Check' and 'Diff' must be called before 'Update' (%v)", req.URN)

	name := req.URN.Name()
	typ := req.URN.Type()

	filteredProperties := FilterProviderConfig(req.NewInputs)
	err := r.configureProvider(ctx, provider, plugin.ConfigureRequest{
		URN:    &req.URN,
		Name:   &name,
		Type:   &typ,
		ID:     &req.ID,
		Inputs: filteredProperties,
	})
	if err != nil {
		return plugin.UpdateResponse{Status: resource.StatusUnknown}, err
	}

	// Publish the configured provider. Use setProviderAndCloseOld because a concurrent Same (from
	// EnsureProvider for dependency diffing) may have registered an old provider at this ref.
	// See https://github.com/pulumi/pulumi/issues/20529
	r.setProviderAndCloseOld(mustNewReference(req.URN, req.ID), provider)
	return plugin.UpdateResponse{
		Properties: filteredProperties,
		Status:     resource.StatusOK,
	}, nil
}

// Delete unregisters and unloads the provider with the given URN and ID. If the provider was never loaded
// this is a no-op.
func (r *Registry) Delete(_ context.Context, req plugin.DeleteRequest) (plugin.DeleteResponse, error) {
	contract.Assertf(!r.isPreview, "Delete must not be called during preview")

	ref := mustNewReference(req.URN, req.ID)
	provider, has := r.deleteProvider(ref)
	if !has {
		return plugin.DeleteResponse{}, nil
	}

	contract.IgnoreClose(provider)
	return plugin.DeleteResponse{}, nil
}

func (r *Registry) Read(context.Context, plugin.ReadRequest) (plugin.ReadResponse, error) {
	return plugin.ReadResponse{}, errors.New("provider resources may not be read")
}

func (r *Registry) List(context.Context, plugin.ListRequest) (*plugin.ListStream, error) {
	return nil, errors.New("provider resources may not be listed")
}

func (r *Registry) Construct(context.Context, plugin.ConstructRequest) (plugin.ConstructResponse, error) {
	return plugin.ConstructResult{}, errors.New("provider resources may not be constructed")
}

func (r *Registry) Invoke(context.Context, plugin.InvokeRequest) (plugin.InvokeResponse, error) {
	// It is the responsibility of the eval source to ensure that we never attempt an invoke using the provider
	// registry.
	contract.Failf("Invoke must not be called on the provider registry")
	return plugin.InvokeResponse{}, errors.New("the provider registry is not invokable")
}

func (r *Registry) Call(context.Context, plugin.CallRequest) (plugin.CallResponse, error) {
	// It is the responsibility of the eval source to ensure that we never attempt an call using the provider
	// registry.
	contract.Failf("Call must not be called on the provider registry")
	return plugin.CallResult{}, errors.New("the provider registry is not callable")
}

func (r *Registry) GetPluginInfo(context.Context) (plugin.PluginInfo, error) {
	// return an error: this should not be called for the provider registry
	return plugin.PluginInfo{}, errors.New("the provider registry does not report plugin info")
}

func (r *Registry) SignalCancellation(context.Context) error {
	// At the moment there isn't anything reasonable we can do here. In the future, it might be nice to plumb
	// cancellation through the plugin loader and cancel any outstanding load requests here.
	return nil
}
