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

package schema

import (
	"context"
	"fmt"
	"maps"
	"reflect"
	"sort"
	"sync"

	"github.com/blang/semver"
	"github.com/hashicorp/hcl/v2"
	"github.com/pulumi/pulumi/sdk/v3/go/common/slice"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
	"github.com/segmentio/encoding/json"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

var schemaTracer = otel.Tracer("github.com/pulumi/pulumi/pkg/v3/codegen/schema")

func (p *PartialPackage) traceCtx() context.Context {
	if p.ctx != nil {
		return p.ctx
	}
	return context.Background()
}

// A PackageReference represents a references Pulumi Package. Applications that do not need access to the entire
// definition of a Pulumi Package should use PackageReference rather than Package, as the former uses memory more
// efficiently than the latter by binding package members on-demand.
type PackageReference interface {
	// Name returns the package name.
	Name() string
	// Version returns the package version.
	Version() *semver.Version

	// The pluginDownloadURL of the schema.
	PluginDownloadURL() string

	Identity() string

	// Description returns the packages description.
	Description() string

	// Publisher returns the package publisher.
	Publisher() string
	// Namespace returns the package namespace.
	Namespace() string
	// Repository returns the package repository.
	Repository() string

	// SupportPack specifies the package definition can be packed by language plugins, this is always true for
	// parameterized packages.
	SupportPack() bool

	// Types returns the package's types.
	Types() PackageTypes
	// Config returns the package's configuration variables, if any.
	Config() ([]*Property, error)
	// Provider returns the package's provider.
	Provider() (*Resource, error)
	// Resources returns the package's resources.
	Resources() PackageResources
	// Functions returns the package's functions.
	Functions() PackageFunctions

	// The language specific metadata for a given language.
	//
	// The package must have been originally bound with a matching [Language]
	// importer.
	Language(string) (any, error)

	// TokenToModule extracts a package member's module name from its token.
	TokenToModule(token string) string

	// Definition fully loads the referenced package and returns the result.
	Definition() (*Package, error)

	// CanonicalizeToken returns the canonical form of a token. This takes into account moduleFormat and index elision.
	CanonicalizeToken(token string) string

	// InterpretPulumiRefs returns the result of interpreting any references in the given string.
	//
	// Deprecated: use InterpretPulumiRefsWithDiagnostics, which returns the rendered text alongside
	// the diagnostics instead of failing the whole string on one bad reference.
	InterpretPulumiRefs(string, PulumiRefResolver) (string, error)

	// InterpretPulumiRefsWithDiagnostics interprets the refs in the given string and returns the rendered text
	// alongside any diagnostics. The resolver is also called for refs that failed to bind, with Type and Function nil;
	// returning false falls back to the default rendering, and returning true substitutes the resolver's own name.
	InterpretPulumiRefsWithDiagnostics(string, PulumiRefResolver) (string, hcl.Diagnostics)
}

// PackageTypes provides random and sequential access to a package's types.
type PackageTypes interface {
	// Range returns a range iterator for the package's types. Call Next to
	// advance the iterator, and Token/Type to access each entry. Type definitions
	// are loaded on demand. Iteration order is undefined.
	//
	// Example:
	//
	//     for it := pkg.Types().Range(); it.Next(); {
	//         token := it.Token()
	//         typ, err := it.Type()
	//         ...
	//     }
	//
	Range() TypesIter

	// Get finds and loads the type with the given token. If the type is not found,
	// this function returns (nil, false, nil).
	Get(token string) (Type, bool, error)
}

// TypesIter is an iterator for ranging over a package's types. See PackageTypes.Range.
type TypesIter interface {
	Token() string
	Type() (Type, error)
	Next() bool
}

// PackageResources provides random and sequential access to a package's resources.
type PackageResources interface {
	// Range returns a range iterator for the package's resources. Call Next to
	// advance the iterator, and Token/Resource to access each entry. Resource definitions
	// are loaded on demand. Iteration order is undefined.
	//
	// Example:
	//
	//     for it := pkg.Resources().Range(); it.Next(); {
	//         token := it.Token()
	//         res, err := it.Resource()
	//         ...
	//     }
	//
	Range() ResourcesIter

	// Get finds and loads the resource with the given token. If the resource is not found,
	// this function returns (nil, false, nil).
	Get(token string) (*Resource, bool, error)

	// GetType loads the *ResourceType that corresponds to a given resource definition.
	GetType(token string) (*ResourceType, bool, error)
}

// ResourcesIter is an iterator for ranging over a package's resources. See PackageResources.Range.
type ResourcesIter interface {
	Token() string
	Resource() (*Resource, error)
	Next() bool
}

// PackageFunctions provides random and sequential access to a package's functions.
type PackageFunctions interface {
	// Range returns a range iterator for the package's functions. Call Next to
	// advance the iterator, and Token/Function to access each entry. Function definitions
	// are loaded on demand. Iteration order is undefined.
	//
	// Example:
	//
	//     for it := pkg.Functions().Range(); it.Next(); {
	//         token := it.Token()
	//         fn, err := it.Function()
	//         ...
	//     }
	//
	Range() FunctionsIter

	// Get finds and loads the function with the given token. If the function is not found,
	// this function returns (nil, false, nil).
	Get(token string) (*Function, bool, error)
}

// FunctionsIter is an iterator for ranging over a package's functions. See PackageFunctions.Range.
type FunctionsIter interface {
	Token() string
	Function() (*Function, error)
	IsMethod() bool
	Next() bool
}

// packageDefRef is an implementation of PackageReference backed by a *Package.
type packageDefRef struct {
	pkg *Package
}

func (p packageDefRef) Name() string {
	return p.pkg.Name
}

func (p packageDefRef) Version() *semver.Version {
	return p.pkg.Version
}

func (p packageDefRef) PluginDownloadURL() string {
	return p.pkg.PluginDownloadURL
}

func (p packageDefRef) Identity() string {
	return packageIdentity(p.Name(), p.Version())
}

func (p packageDefRef) Description() string {
	return p.pkg.Description
}

func (p packageDefRef) Publisher() string {
	return p.pkg.Publisher
}

func (p packageDefRef) Namespace() string {
	return p.pkg.Namespace
}

func (p packageDefRef) Repository() string {
	return p.pkg.Repository
}

func (p packageDefRef) SupportPack() bool {
	return p.pkg.SupportPack
}

func (p packageDefRef) Types() PackageTypes {
	return packageDefTypes{p.pkg}
}

func (p packageDefRef) Config() ([]*Property, error) {
	return p.pkg.Config, nil
}

func (p packageDefRef) Provider() (*Resource, error) {
	return p.pkg.Provider, nil
}

func (p packageDefRef) Resources() PackageResources {
	return packageDefResources{p.pkg}
}

func (p packageDefRef) Functions() PackageFunctions {
	return packageDefFunctions{p.pkg}
}

func (p packageDefRef) Language(language string) (any, error) {
	return p.pkg.Language[language], nil
}

func (p packageDefRef) CanonicalizeToken(token string) string {
	return p.pkg.CanonicalizeToken(token)
}

func (p packageDefRef) TokenToModule(token string) string {
	return p.pkg.TokenToModule(token)
}

func (p packageDefRef) Definition() (*Package, error) {
	return p.pkg, nil
}

func (p packageDefRef) InterpretPulumiRefs(description string, resolver PulumiRefResolver) (string, error) {
	return interpretPulumiRefsViaDiagnostics(p, description, resolver)
}

func (p packageDefRef) InterpretPulumiRefsWithDiagnostics(
	description string, resolver PulumiRefResolver,
) (string, hcl.Diagnostics) {
	return p.pkg.InterpretPulumiRefsWithDiagnostics(description, resolver)
}

type packageDefTypes struct {
	*Package
}

func (p packageDefTypes) Range() TypesIter {
	return &packageDefTypesIter{types: p.Types}
}

func (p packageDefTypes) Get(token string) (Type, bool, error) {
	def, ok := lookupToken(p.typeTable, token, p.typeAliases)
	return def, ok, nil
}

type packageDefTypesIter struct {
	types []Type
	t     Type
}

func (i *packageDefTypesIter) Token() string {
	if obj, ok := i.t.(*ObjectType); ok {
		return obj.Token
	}
	return i.t.(*EnumType).Token
}

func (i *packageDefTypesIter) Type() (Type, error) {
	return i.t, nil
}

func (i *packageDefTypesIter) Next() bool {
	if len(i.types) == 0 {
		return false
	}
	i.t, i.types = i.types[0], i.types[1:]
	return true
}

type packageDefResources struct {
	*Package
}

func (p packageDefResources) Range() ResourcesIter {
	return &packageDefResourcesIter{resources: p.Resources}
}

func (p packageDefResources) Get(token string) (*Resource, bool, error) {
	// Extension parameterizations have no provider of their own, so Provider is nil.
	if p.Provider != nil && token == p.Provider.Token {
		return p.Provider, true, nil
	}

	def, ok := lookupToken(p.resourceTable, token, p.resourceAliases)
	return def, ok, nil
}

func (p packageDefResources) GetType(token string) (*ResourceType, bool, error) {
	typ, ok := p.GetResourceType(token)
	return typ, ok, nil
}

type packageDefResourcesIter struct {
	resources []*Resource
	r         *Resource
}

func (i *packageDefResourcesIter) Token() string {
	return i.r.Token
}

func (i *packageDefResourcesIter) Resource() (*Resource, error) {
	return i.r, nil
}

func (i *packageDefResourcesIter) Next() bool {
	if len(i.resources) == 0 {
		return false
	}
	i.r, i.resources = i.resources[0], i.resources[1:]
	return true
}

type packageDefFunctions struct {
	*Package
}

func (p packageDefFunctions) Range() FunctionsIter {
	return &packageDefFunctionsIter{functions: p.Functions}
}

func (p packageDefFunctions) Get(token string) (*Function, bool, error) {
	def, ok := lookupToken(p.functionTable, token, p.functionAliases)
	return def, ok, nil
}

type packageDefFunctionsIter struct {
	functions []*Function
	f         *Function
}

func (i *packageDefFunctionsIter) Token() string {
	return i.f.Token
}

func (i *packageDefFunctionsIter) Function() (*Function, error) {
	return i.f, nil
}

func (i *packageDefFunctionsIter) IsMethod() bool {
	return i.f.IsMethod
}

func (i *packageDefFunctionsIter) Next() bool {
	if len(i.functions) == 0 {
		return false
	}
	i.f, i.functions = i.functions[0], i.functions[1:]
	return true
}

// PartialPackage is an implementation of PackageReference that loads and binds package members on demand. A
// PartialPackage is backed by a PartialPackageSpec, which leaves package members in their JSON-encoded form until
// they are required. PartialPackages are created using ImportPartialSpec.
type PartialPackage struct {
	// This mutex guards two operations:
	// - access to PartialPackage.def
	// - package binding operations
	m sync.Mutex

	spec      *PartialPackageSpec
	languages map[string]Language
	types     *types

	ctx context.Context

	config []*Property

	def *Package

	// specAliases maps PCL-normalized tokens to their source-form keys in spec.Types,
	// spec.Resources, and spec.Functions. Built lazily on first miss in a Get* call.
	specAliases struct {
		once      sync.Once
		types     map[string]string
		resources map[string]string
		functions map[string]string
	}

	// methodTokens is the set of function tokens that implement resource methods, read straight
	// out of the spec's `methods` maps. Built lazily on first use of FunctionsIter.IsMethod.
	methodTokens struct {
		once   sync.Once
		tokens map[string]struct{}
	}
}

func (p *PartialPackage) Name() string {
	p.m.Lock()
	defer p.m.Unlock()

	if p.def != nil {
		return p.def.Name
	}
	return p.types.pkg.Name
}

func (p *PartialPackage) Version() *semver.Version {
	p.m.Lock()
	defer p.m.Unlock()

	if p.def != nil {
		return p.def.Version
	}
	return p.types.pkg.Version
}

func (p *PartialPackage) PluginDownloadURL() string {
	p.m.Lock()
	defer p.m.Unlock()

	if p.def != nil {
		return p.def.PluginDownloadURL
	}
	return p.types.pkg.PluginDownloadURL
}

func (p *PartialPackage) Identity() string {
	return packageIdentity(p.Name(), p.Version())
}

func (p *PartialPackage) Description() string {
	p.m.Lock()
	defer p.m.Unlock()

	if p.def != nil {
		return p.def.Description
	}
	return p.types.pkg.Description
}

func (p *PartialPackage) Publisher() string {
	p.m.Lock()
	defer p.m.Unlock()

	if p.def != nil {
		return p.def.Publisher
	}
	return p.types.pkg.Publisher
}

func (p *PartialPackage) Namespace() string {
	p.m.Lock()
	defer p.m.Unlock()

	if p.def != nil {
		return p.def.Namespace
	}
	return p.types.pkg.Namespace
}

func (p *PartialPackage) Repository() string {
	p.m.Lock()
	defer p.m.Unlock()

	if p.def != nil {
		return p.def.Repository
	}
	return p.types.pkg.Repository
}

func (p *PartialPackage) SupportPack() bool {
	p.m.Lock()
	defer p.m.Unlock()

	if p.def != nil {
		return p.def.SupportPack
	}
	return p.types.pkg.SupportPack
}

func (p *PartialPackage) Types() PackageTypes {
	p.m.Lock()
	defer p.m.Unlock()

	if p.def != nil {
		return packageDefTypes{p.def}
	}
	return partialPackageTypes{p}
}

func (p *PartialPackage) Config() ([]*Property, error) {
	p.m.Lock()
	defer p.m.Unlock()

	if p.def != nil {
		return p.def.Config, nil
	}

	if p.config != nil {
		return p.config, nil
	}

	return p.bindConfig()
}

func (p *PartialPackage) bindConfig() ([]*Property, error) {
	var spec ConfigSpec
	if err := parseJSONPropertyValue(p.spec.Config, &spec); err != nil {
		return nil, fmt.Errorf("unmarshaling config: %w", err)
	}

	config, diags, err := bindConfig(spec, p.types, ValidationOptions{
		AllowDanglingReferences: true,
	})
	if err != nil {
		return nil, err
	}
	if diags.HasErrors() {
		return nil, diags
	}
	p.config = config

	return p.config, nil
}

func (p *PartialPackage) Provider() (*Resource, error) {
	p.m.Lock()
	defer p.m.Unlock()

	if p.def != nil {
		return p.def.Provider, nil
	}

	_, span := schemaTracer.Start(p.traceCtx(), "schema.bindProvider")
	defer span.End()

	provider, diags, err := p.types.bindResourceDef("pulumi:providers:"+p.spec.Name, ValidationOptions{
		AllowDanglingReferences: true,
	})
	if err != nil {
		return nil, err
	}
	if diags.HasErrors() {
		return nil, diags
	}
	return provider, nil
}

func (p *PartialPackage) Resources() PackageResources {
	p.m.Lock()
	defer p.m.Unlock()

	if p.def != nil {
		return packageDefResources{p.def}
	}
	return partialPackageResources{p}
}

func (p *PartialPackage) Functions() PackageFunctions {
	p.m.Lock()
	defer p.m.Unlock()

	if p.def != nil {
		return packageDefFunctions{p.def}
	}
	return partialPackageFunctions{p}
}

func (p *PartialPackage) Language(language string) (any, error) {
	p.m.Lock()
	defer p.m.Unlock()

	if p.def != nil {
		if l, ok := p.def.Language[language]; ok {
			return l, nil
		}
	}

	if p.spec == nil {
		return nil, nil
	}

	val, ok := p.spec.Language[language]
	if !ok {
		return nil, nil
	}
	importer, ok := p.languages[language]
	if !ok {
		return nil, nil
	}
	imported, err := importer.ImportPackageSpec(json.RawMessage(val))
	if err != nil {
		return nil, err
	}
	if p.def == nil {
		p.def = new(Package)
	}
	if p.def.Language == nil {
		p.def.Language = map[string]any{}
	}
	p.def.Language[language] = imported

	return imported, nil
}

func (p *PartialPackage) CanonicalizeToken(token string) string {
	p.m.Lock()
	defer p.m.Unlock()

	if p.def != nil {
		return p.def.CanonicalizeToken(token)
	}

	return p.types.pkg.CanonicalizeToken(token)
}

func (p *PartialPackage) TokenToModule(token string) string {
	p.m.Lock()
	defer p.m.Unlock()

	if p.def != nil {
		return p.def.TokenToModule(token)
	}
	return p.types.pkg.TokenToModule(token)
}

// resolveSpecToken returns the source-form key in m matching token. If token is already
// a direct key of m it is returned unchanged without forcing the alias build; otherwise
// the (lazy) alias map is consulted. Returns the input token unchanged if neither hits.
//
// The caller must hold p.m.
func resolveSpecToken[V any](m map[string]V, token string, aliases func() map[string]string) string {
	if _, ok := m[token]; ok {
		return token
	}
	if src, ok := aliases()[token]; ok {
		return src
	}
	return token
}

func (p *PartialPackage) typeAliases() map[string]string {
	p.specAliases.once.Do(p.buildSpecAliases)
	return p.specAliases.types
}

func (p *PartialPackage) resourceAliases() map[string]string {
	p.specAliases.once.Do(p.buildSpecAliases)
	return p.specAliases.resources
}

func (p *PartialPackage) functionAliases() map[string]string {
	p.specAliases.once.Do(p.buildSpecAliases)
	return p.specAliases.functions
}

// methodTokenSet returns the set of function tokens that implement resource methods, without
// binding any package members. Malformed member specs are skipped; they fail with a proper error
// when the member is bound.
func (p *PartialPackage) methodTokenSet() map[string]struct{} {
	p.methodTokens.once.Do(func() {
		tokens := map[string]struct{}{}
		collect := func(raw json.RawMessage) {
			var res struct {
				Methods map[string]string `json:"methods"`
			}
			if err := parseJSONPropertyValue(raw, &res); err != nil {
				return
			}
			for _, tok := range res.Methods {
				tokens[tok] = struct{}{}
			}
		}
		collect(p.spec.Provider)
		for _, raw := range p.spec.Resources {
			collect(raw)
		}
		p.methodTokens.tokens = tokens
	})
	return p.methodTokens.tokens
}

// buildSpecAliases builds normalized→source-form alias maps over the spec's token keys.
// Called via specAliases.once; must not access fields guarded by p.m.
func (p *PartialPackage) buildSpecAliases() {
	tokenToModule := p.types.pkg.TokenToModule
	p.specAliases.types = buildTokenAliases(p.spec.Types, tokenToModule)
	p.specAliases.resources = buildTokenAliases(p.spec.Resources, tokenToModule)
	p.specAliases.functions = buildTokenAliases(p.spec.Functions, tokenToModule)
}

func (p *PartialPackage) Definition() (*Package, error) {
	p.m.Lock()
	defer p.m.Unlock()

	if p.def != nil {
		return p.def, nil
	}

	_, span := schemaTracer.Start(p.traceCtx(), "schema.bindDefinition")
	defer span.End()

	config, err := p.bindConfig()
	if err != nil {
		return nil, err
	}

	var diags hcl.Diagnostics
	provider, resources, resourceDiags, err := p.types.finishResources(sortedKeys(p.spec.Resources), ValidationOptions{
		AllowDanglingReferences: true,
	})
	if err != nil {
		return nil, err
	}
	diags = diags.Extend(resourceDiags)

	functions, functionDiags, err := p.types.finishFunctions(sortedKeys(p.spec.Functions), ValidationOptions{
		AllowDanglingReferences: true,
	})
	if err != nil {
		return nil, err
	}
	diags = diags.Extend(functionDiags)

	typeList, typeDiags, err := p.types.finishTypes(sortedKeys(p.spec.Types), ValidationOptions{
		AllowDanglingReferences: true,
	})
	if err != nil {
		return nil, err
	}
	diags = diags.Extend(typeDiags)

	pkg := p.types.pkg
	pkg.Config = config
	pkg.Types = typeList
	pkg.Provider = provider
	pkg.Resources = resources
	pkg.Functions = functions
	pkg.resourceTable = p.types.resourceDefs
	pkg.functionTable = p.types.functionDefs
	pkg.typeTable = p.types.typeDefs
	pkg.resourceTypeTable = p.types.resources
	if p.spec.Parameterization != nil {
		pkg.Parameterization = &Parameterization{
			BasePlugin: BasePlugin{
				Name:    p.spec.Parameterization.BaseProvider.Name,
				Version: semver.MustParse(p.spec.Parameterization.BaseProvider.Version),
			},
			Parameter: p.spec.Parameterization.Parameter,
		}
	}
	if p.spec.ExtensionParameterization != nil {
		base := p.spec.ExtensionParameterization.BaseProvider
		ref := BaseProvider{
			Name:    base.Name,
			Version: semver.MustParse(base.Version),
		}
		if pp := base.Parameterization; pp != nil {
			ref.Parameterization = &Parameterization{
				BasePlugin: BasePlugin{
					Name:    pp.BasePlugin.Name,
					Version: semver.MustParse(pp.BasePlugin.Version),
				},
				Parameter: pp.Parameter,
			}
		}
		pkg.ExtensionParameterization = &ExtensionParameterization{
			BaseProvider: ref,
			Parameter:    p.spec.ExtensionParameterization.Parameter,
		}
	}
	if err := pkg.ImportLanguages(p.languages); err != nil {
		return nil, err
	}
	if diags.HasErrors() {
		return nil, diags
	}

	p.spec = nil
	p.types = nil
	p.languages = nil
	p.config = nil
	p.def = pkg

	return pkg, nil
}

// Snapshot returns a definition for the package that contains only the members that have been accessed thus far. If
// Definition has been called, the returned definition will include all of the package's members. It is safe to call
// Snapshot multiple times.
func (p *PartialPackage) Snapshot() (*Package, error) {
	p.m.Lock()
	defer p.m.Unlock()

	if p.def != nil {
		return p.def, nil
	}

	config := p.config
	provider := p.types.resourceDefs["pulumi:providers:"+p.spec.Name]

	resources := slice.Prealloc[*Resource](len(p.types.resourceDefs))
	resourceDefs := make(map[string]*Resource, len(p.types.resourceDefs))
	for token, res := range p.types.resourceDefs {
		resources, resourceDefs[token] = append(resources, res), res
	}
	sort.Slice(resources, func(i, j int) bool {
		return resources[i].Token < resources[j].Token
	})

	functions := slice.Prealloc[*Function](len(p.types.functionDefs))
	functionDefs := make(map[string]*Function, len(p.types.functionDefs))
	for token, fn := range p.types.functionDefs {
		functions, functionDefs[token] = append(functions, fn), fn
	}
	sort.Slice(functions, func(i, j int) bool {
		return functions[i].Token < functions[j].Token
	})

	typeList, diags, err := p.types.finishTypes(nil, ValidationOptions{
		AllowDanglingReferences: true,
	})
	contract.AssertNoErrorf(err, "error snapshotting types")
	contract.Assertf(len(diags) == 0, "unexpected diagnostics: %v", diags)

	typeDefs := make(map[string]Type, len(p.types.typeDefs))
	maps.Copy(typeDefs, p.types.typeDefs)
	resourceTypes := make(map[string]*ResourceType, len(p.types.resources))
	maps.Copy(resourceTypes, p.types.resources)

	// NOTE: these writes are very much not concurrency-safe. There is a data race on each write to a slice-typed field
	// because slices are multi-word values. Unfortunately, fixing this is rather involved. The simplest solution--
	// returning a copy of p.types.pkg--breaks package membership tests that use pointer equality (e.g. if the result
	// of Snapshot() is in a variable named `pkg`, `pkg.Resources[0].Package == pkg` will evaluate to `false`). It is
	// likely that we will need to make a breaking change in order to fix this.
	//
	// There is also a race between the call to ImportLanguages and readers of the Language property on the various
	// types.
	pkg := p.types.pkg
	pkg.Config = config
	pkg.Types = typeList
	pkg.Provider = provider
	pkg.Resources = resources
	pkg.Functions = functions
	pkg.resourceTable = resourceDefs
	pkg.functionTable = functionDefs
	pkg.typeTable = typeDefs
	pkg.resourceTypeTable = resourceTypes
	if err := pkg.ImportLanguages(p.languages); err != nil {
		return nil, err
	}

	return pkg, nil
}

// Deprecated: use [PartialPackage.InterpretPulumiRefsWithDiagnostics].
func (p *PartialPackage) InterpretPulumiRefs(description string, resolver PulumiRefResolver) (string, error) {
	return interpretPulumiRefsViaDiagnostics(p, description, resolver)
}

func (p *PartialPackage) InterpretPulumiRefsWithDiagnostics(
	description string, resolver PulumiRefResolver,
) (string, hcl.Diagnostics) {
	p.m.Lock()
	pkg := p.def
	if pkg == nil {
		pkg = p.types.pkg
	}
	p.m.Unlock()

	return pkg.InterpretPulumiRefsWithDiagnostics(description, resolver)
}

type partialPackageTypes struct {
	*PartialPackage
}

func (p partialPackageTypes) Range() TypesIter {
	return &partialPackageTypesIter{
		types: p,
		iter:  reflect.ValueOf(p.spec.Types).MapRange(),
	}
}

func (p partialPackageTypes) Get(token string) (Type, bool, error) {
	p.m.Lock()
	defer p.m.Unlock()

	token = resolveSpecToken(p.spec.Types, token, p.typeAliases)
	typ, diags, err := p.types.bindTypeDef(token, ValidationOptions{
		AllowDanglingReferences: true,
	})
	if err != nil {
		return nil, false, err
	}
	if diags.HasErrors() {
		return nil, false, diags
	}
	return typ, typ != nil, nil
}

type partialPackageTypesIter struct {
	types partialPackageTypes
	iter  *reflect.MapIter
}

func (i *partialPackageTypesIter) Token() string {
	return i.iter.Key().String()
}

func (i *partialPackageTypesIter) Type() (Type, error) {
	typ, _, err := i.types.Get(i.Token())
	return typ, err
}

func (i *partialPackageTypesIter) Next() bool {
	return i.iter.Next()
}

type partialPackageResources struct {
	*PartialPackage
}

func (p partialPackageResources) Range() ResourcesIter {
	return &partialPackageResourcesIter{
		resources: p,
		iter:      reflect.ValueOf(p.spec.Resources).MapRange(),
	}
}

func (p partialPackageResources) Get(token string) (*Resource, bool, error) {
	p.m.Lock()
	defer p.m.Unlock()

	if token != "pulumi:providers:"+p.spec.Name {
		token = resolveSpecToken(p.spec.Resources, token, p.resourceAliases)
	}
	_, span := schemaTracer.Start(p.traceCtx(), "schema.bindResource",
		trace.WithAttributes(attribute.String("schema.token", token)))
	defer span.End()
	res, diags, err := p.types.bindResourceDef(token, ValidationOptions{
		AllowDanglingReferences: true,
	})
	if err != nil {
		return nil, false, err
	}
	if diags.HasErrors() {
		return nil, false, diags
	}
	return res, res != nil, nil
}

func (p partialPackageResources) GetType(token string) (*ResourceType, bool, error) {
	p.m.Lock()
	defer p.m.Unlock()

	if token != "pulumi:providers:"+p.spec.Name {
		token = resolveSpecToken(p.spec.Resources, token, p.resourceAliases)
	}
	typ, diags, err := p.types.bindResourceTypeDef(token, ValidationOptions{
		AllowDanglingReferences: true,
	})
	if err != nil {
		return nil, false, err
	}
	if diags.HasErrors() {
		return nil, false, diags
	}
	return typ, typ != nil, nil
}

type partialPackageResourcesIter struct {
	resources partialPackageResources
	iter      *reflect.MapIter
}

func (i *partialPackageResourcesIter) Token() string {
	return i.iter.Key().String()
}

func (i *partialPackageResourcesIter) Resource() (*Resource, error) {
	res, _, err := i.resources.Get(i.Token())
	return res, err
}

func (i *partialPackageResourcesIter) Next() bool {
	return i.iter.Next()
}

type partialPackageFunctions struct {
	*PartialPackage
}

func (p partialPackageFunctions) Range() FunctionsIter {
	return &partialPackageFunctionsIter{
		functions: p,
		iter:      reflect.ValueOf(p.spec.Functions).MapRange(),
	}
}

func (p partialPackageFunctions) Get(token string) (*Function, bool, error) {
	p.m.Lock()
	defer p.m.Unlock()

	token = resolveSpecToken(p.spec.Functions, token, p.functionAliases)
	_, span := schemaTracer.Start(p.traceCtx(), "schema.bindFunction",
		trace.WithAttributes(attribute.String("schema.token", token)))
	defer span.End()
	fn, diags, err := p.types.bindFunctionDef(token, ValidationOptions{
		AllowDanglingReferences: true,
	})
	if err != nil {
		return nil, false, err
	}
	if diags.HasErrors() {
		return nil, false, diags
	}
	return fn, fn != nil, nil
}

type partialPackageFunctionsIter struct {
	functions partialPackageFunctions
	iter      *reflect.MapIter
}

func (i *partialPackageFunctionsIter) Token() string {
	return i.iter.Key().String()
}

func (i *partialPackageFunctionsIter) Function() (*Function, error) {
	fn, _, err := i.functions.Get(i.Token())
	return fn, err
}

func (i *partialPackageFunctionsIter) IsMethod() bool {
	_, ok := i.functions.methodTokenSet()[i.Token()]
	return ok
}

func (i *partialPackageFunctionsIter) Next() bool {
	return i.iter.Next()
}

// parseJSONPropertyValue parses a JSON value from the given RawMessage. If the RawMessage is empty, parsing is skipped
// and the function returns nil.
func parseJSONPropertyValue(raw json.RawMessage, dest any) error {
	if len(raw) == 0 {
		return nil
	}
	_, err := json.Parse([]byte(raw), dest, json.ZeroCopy)
	return err
}

func interpretPulumiRefsViaDiagnostics(
	pkg interface {
		InterpretPulumiRefsWithDiagnostics(string, PulumiRefResolver) (string, hcl.Diagnostics)
	}, description string, resolver PulumiRefResolver,
) (string, error) {
	boundOnly := func(ref DocRef) (string, bool) {
		if ref.Type == nil && ref.Function == nil {
			return "", false
		}
		return resolver(ref)
	}
	rendered, diags := pkg.InterpretPulumiRefsWithDiagnostics(description, boundOnly)
	if len(diags) > 0 {
		return rendered, diags
	}
	return rendered, nil
}
