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

package python

import (
	"bytes"
	"fmt"
	"io"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	mapset "github.com/deckarep/golang-set/v2"

	"github.com/zclconf/go-cty/cty"

	"github.com/hashicorp/hcl/v2"
	"github.com/pulumi/pulumi/pkg/v3/codegen"
	"github.com/pulumi/pulumi/pkg/v3/codegen/cgstrings"
	"github.com/pulumi/pulumi/pkg/v3/codegen/hcl2/model"
	"github.com/pulumi/pulumi/pkg/v3/codegen/hcl2/model/format"
	"github.com/pulumi/pulumi/pkg/v3/codegen/hcl2/syntax"
	"github.com/pulumi/pulumi/pkg/v3/codegen/pcl"
	"github.com/pulumi/pulumi/pkg/v3/codegen/schema"
	"github.com/pulumi/pulumi/sdk/v3/go/common/encoding"
	"github.com/pulumi/pulumi/sdk/v3/go/common/slice"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
)

const stackRefQualifiedName = "pulumi.StackReference"

type generator struct {
	// The formatter to use when generating code.
	*format.Formatter

	program     *pcl.Program
	diagnostics hcl.Diagnostics
	// Maps package tokens (e.g. "aws") to the import alias selected for this
	// generated program (e.g. "aws_1" when "aws" is already declared).
	packageImportAliases map[string]string
	// Maps top-level PCL node names to unique Python identifiers.
	nodeIdentifiers map[string]string

	configCreated           bool
	quotes                  map[model.Expression]string
	isComponent             bool
	deferredOutputVariables []*pcl.DeferredOutputVariable

	// rangeVariable is the Python loop variable bound for the resource currently
	// being range-generated, replacing the PCL `range` scope name. It is unique
	// per range statement so that distinct ranges in one program never share a
	// loop variable — which would otherwise type-lock its element type across
	// loops and reject, for example, a map range's string key after a numeric
	// range. Empty outside a ranged resource, where references keep the `range`
	// name.
	rangeVariable string

	// resourceInputObjectTokens memoizes, per package name, the tokens of object
	// types reachable from resource input properties. sdk-gen exports an "<Name>Args"
	// input class for exactly these; object types used only by function inputs are
	// exported under their plain name.
	resourceInputObjectTokens map[string]codegen.StringSet

	// insideApplyLambda is set while generating the body of an __apply callback.
	insideApplyLambda bool
	// insideInvokeArgs is set while generating the arguments of an invoke.
	insideInvokeArgs bool
	// applyLambdaType holds the destination type for the current resource input.
	// It is set at the resource input level (outside apply) and read inside
	// genObjectConsExpression when insideApplyLambda is true, allowing it to
	// resolve schema type information and generate Args class form instead of
	// dict literals (which pyright cannot infer as TypedDicts inside lambda
	// return expressions).
	applyLambdaType model.Type
}

func GenerateProgram(program *pcl.Program) (map[string][]byte, hcl.Diagnostics, error) {
	pcl.MapProvidersAsResources(program)
	g, err := newGenerator(program)
	if err != nil {
		return nil, nil, err
	}

	// Linearize the nodes into an order appropriate for procedural code generation.
	nodes := pcl.Linearize(program)

	// Creating a list to store and later print helper methods if they turn out to be needed
	preambleHelperMethods := mapset.NewSet[string]()

	var main bytes.Buffer
	g.genPreamble(&main, program, preambleHelperMethods)
	g.assignRootNodeIdentifiers(program, g.importAliasIdentifiers())
	for _, n := range nodes {
		g.genNode(&main, n)
	}

	files := map[string][]byte{
		"__main__.py": main.Bytes(),
	}

	for componentDir, component := range program.CollectComponents() {
		componentFilename := strings.ReplaceAll(filepath.Base(componentDir), "-", "_")
		componentName := component.DeclarationName()
		pcl.MapProvidersAsResources(component.Program)
		componentGenerator, err := newGenerator(component.Program)
		if err != nil {
			return files, componentGenerator.diagnostics, err
		}

		// mark the generator to target components
		componentGenerator.isComponent = true

		componentPreambleMethods := mapset.NewSet[string]()
		var componentBuffer bytes.Buffer
		// generate imports for the component
		componentGenerator.genPreamble(&componentBuffer, component.Program, componentPreambleMethods)
		componentGenerator.assignRootNodeIdentifiers(component.Program, componentGenerator.importAliasIdentifiers())
		componentGenerator.genComponentDefinition(&componentBuffer, component, componentName)
		files[componentFilename+".py"] = componentBuffer.Bytes()
	}
	return files, g.diagnostics, nil
}

// For Python 3.13 and earlier, Pyright treats TypedDict keys as class-scoped variables, so a key named "float" shadows
// the builtin in later annotations. Qualify with `builtins` to avoid the ambiguity.
func componentInputElementType(pclType model.Type) string {
	switch pclType {
	case model.BoolType:
		return "_builtins.bool"
	case model.IntType:
		return "_builtins.int"
	case model.NumberType:
		return "_builtins.float"
	case model.StringType:
		return "_builtins.str"
	default:
		switch pclType := pclType.(type) {
		case *model.ListType:
			elementType := componentInputElementType(pclType.ElementType)
			return fmt.Sprintf("list[%s]", elementType)
		case *model.MapType:
			elementType := componentInputElementType(pclType.ElementType)
			return fmt.Sprintf("Dict[_builtins.str, %s]", elementType)
		// Reduce option(T) to just T. TypedDict key optionality is emitted separately.
		case *model.UnionType:
			if len(pclType.ElementTypes) == 2 && pclType.ElementTypes[0] == model.NoneType {
				return componentInputElementType(pclType.ElementTypes[1])
			} else if len(pclType.ElementTypes) == 2 && pclType.ElementTypes[1] == model.NoneType {
				return componentInputElementType(pclType.ElementTypes[0])
			}
			return "Any"
		default:
			return "Any"
		}
	}
}

type componentTypedDictProperty struct {
	name     string
	typ      string
	optional bool
}

func (g *generator) genComponentTypedDict(
	w io.Writer,
	name string,
	properties []componentTypedDictProperty,
) {
	g.Fgenf(w, "class %s(TypedDict):\n", name)
	g.Indented(func() {
		if len(properties) == 0 {
			g.Fgenf(w, "%spass\n", g.Indent)
			return
		}
		for _, property := range properties {
			propertyType := property.typ
			if property.optional {
				propertyType = fmt.Sprintf("NotRequired[%s]", propertyType)
			}
			g.Fgenf(w, "%s%s: %s\n", g.Indent, property.name, propertyType)
		}
	})
}

// collectObjectTypedConfigVariables returns the object types in config variables need to be emitted
// as classes.
func collectObjectTypedConfigVariables(component *pcl.Component) map[string]*model.ObjectType {
	objectTypes := map[string]*model.ObjectType{}
	for _, config := range component.Program.ConfigVariables() {
		switch configType := config.Type().(type) {
		case *model.ObjectType:
			objectTypes[config.Name()] = configType
		case *model.ListType:
			switch elementType := configType.ElementType.(type) {
			case *model.ObjectType:
				objectTypes[config.Name()] = elementType
			}
		case *model.MapType:
			switch elementType := configType.ElementType.(type) {
			case *model.ObjectType:
				objectTypes[config.Name()] = elementType
			}
		}
	}

	return objectTypes
}

func componentProgramNeedsNotRequired(program *pcl.Program) bool {
	for _, configVar := range program.ConfigVariables() {
		if configVar.DefaultValue != nil || configVar.Nullable {
			return true
		}

		var objectType *model.ObjectType
		switch configType := configVar.Type().(type) {
		case *model.ObjectType:
			objectType = configType
		case *model.ListType:
			objectType, _ = configType.ElementType.(*model.ObjectType)
		case *model.MapType:
			objectType, _ = configType.ElementType.(*model.ObjectType)
		}
		if objectType != nil {
			for _, propertyType := range objectType.Properties {
				if model.IsOptionalType(propertyType) {
					return true
				}
			}
		}
	}

	return false
}

func (g *generator) genComponentDefinition(w io.Writer, component *pcl.Component, componentName string) {
	configVars := component.Program.ConfigVariables()
	hasAnyInputVariables := len(configVars) > 0
	if hasAnyInputVariables {
		objectTypedConfigs := collectObjectTypedConfigVariables(component)
		variableNames := slices.Sorted(maps.Keys(objectTypedConfigs))
		// generate resource args for this component
		for _, variableName := range variableNames {
			objectType := objectTypedConfigs[variableName]
			objectTypeName := cgstrings.UppercaseFirst(variableName)
			propertyNames := slices.Sorted(maps.Keys(objectType.Properties))
			properties := slice.Prealloc[componentTypedDictProperty](len(propertyNames))
			for _, propertyName := range propertyNames {
				propertyType := objectType.Properties[propertyName]
				properties = append(properties, componentTypedDictProperty{
					name:     propertyName,
					typ:      fmt.Sprintf("Input[%s]", componentInputElementType(propertyType)),
					optional: model.IsOptionalType(propertyType),
				})
			}
			g.genComponentTypedDict(w, objectTypeName, properties)
			g.Fgen(w, "\n")
		}

		// emit args class
		properties := slice.Prealloc[componentTypedDictProperty](len(configVars))
		for _, configVar := range configVars {
			argName := configVar.Name()
			argType := componentInputElementType(configVar.Type())
			switch configType := configVar.Type().(type) {
			case *model.ObjectType:
				// for objects of type T, generate T as is
				argType = cgstrings.UppercaseFirst(configVar.Name())
			case *model.ListType:
				// for list(T) where T is an object type, generate List[T]
				switch configType.ElementType.(type) {
				case *model.ObjectType:
					objectTypeName := cgstrings.UppercaseFirst(configVar.Name())
					argType = fmt.Sprintf("list(%s)", objectTypeName)
				}
			case *model.MapType:
				// for map(T) where T is an object type, generate Dict[str, T]
				switch configType.ElementType.(type) {
				case *model.ObjectType:
					objectTypeName := cgstrings.UppercaseFirst(configVar.Name())
					argType = fmt.Sprintf("Dict[str, %s]", objectTypeName)
				}
			}

			properties = append(properties, componentTypedDictProperty{
				name:     argName,
				typ:      fmt.Sprintf("Input[%s]", argType),
				optional: configVar.DefaultValue != nil || configVar.Nullable,
			})
		}
		g.genComponentTypedDict(w, componentName+"Args", properties)

		g.Fgen(w, "\n")
	}

	componentToken := "components:index:" + componentName
	g.Fgenf(w, "class %s(pulumi.ComponentResource):\n", componentName)
	g.Indented(func() {
		if hasAnyInputVariables {
			g.Fgenf(w, "%sdef __init__(self, name: str, args: %s, opts:Optional[pulumi.ResourceOptions] = None):\n",
				g.Indent,
				componentName+"Args")

			g.Fgenf(w, "%s%ssuper().__init__(\"%s\", name, args, opts)\n",
				g.Indent,
				g.Indent,
				componentToken)
		} else {
			g.Fgenf(w, "%sdef __init__(self, name: str, opts: Optional[pulumi.ResourceOptions] = None):\n", g.Indent)
			g.Fgenf(w, "%s%ssuper().__init__(\"%s\", name, {}, opts)\n",
				g.Indent,
				g.Indent,
				componentToken)
		}

		g.Fgen(w, "\n")

		g.Indented(func() {
			for _, node := range pcl.Linearize(component.Program) {
				switch node := node.(type) {
				case *pcl.LocalVariable:
					g.genLocalVariable(w, node)
					g.Fgen(w, "\n")
				case *pcl.Component:
					// set options { parent = self } for the component resource
					// where "self" is a reference to the component resource itself
					if node.Options == nil {
						node.Options = &pcl.ResourceOptions{}
					}

					if node.Options.Parent == nil {
						node.Options.Parent = model.ConstantReference(&model.Constant{
							Name: "self",
						})
					}
					g.genComponent(w, node)
					g.Fgen(w, "\n")
				case *pcl.Resource:
					// set options { parent = self } for the component resource
					// where "self" is a reference to the component resource itself
					if node.Options == nil {
						node.Options = &pcl.ResourceOptions{}
					}

					if node.Options.Parent == nil {
						node.Options.Parent = model.ConstantReference(&model.Constant{
							Name: "self",
						})
					}
					g.genResource(w, node)
					g.Fgen(w, "\n")
				case *pcl.ReadResource:
					if node.Options == nil {
						node.Options = &pcl.ResourceOptions{}
					}
					if node.Options.Parent == nil {
						node.Options.Parent = model.ConstantReference(&model.Constant{
							Name: "self",
						})
					}
					g.genReadResource(w, node)
					g.Fgen(w, "\n")
				case *pcl.PulumiBlock:
					g.genPulumi(w, node)
				}
			}

			outputVars := component.Program.OutputVariables()
			for _, output := range outputVars {
				g.Fgenf(w, "%sself.%s = %v\n", g.Indent, PyName(output.Name()), output.Value)
			}

			if len(outputVars) == 0 {
				g.Fgenf(w, "%sself.register_outputs({})\n", g.Indent)
			} else {
				g.Fgenf(w, "%sself.register_outputs({\n", g.Indent)
				g.Indented(func() {
					for index, output := range outputVars {
						g.Fgenf(w, "%s'%s': %v", g.Indent, output.Name(), output.Value)
						if index != len(outputVars)-1 {
							g.Fgen(w, ", ")
						}
						g.Fgen(w, "\n")
					}
				})
				g.Fgenf(w, "%s})", g.Indent)
			}
		})
	})
}

func GenerateProject(
	directory string, project workspace.Project,
	program *pcl.Program, localDependencies map[string]string,
	typechecker, toolchain string,
) error {
	files, diagnostics, err := GenerateProgram(program)
	if err != nil {
		return err
	}
	if diagnostics.HasErrors() {
		return diagnostics
	}

	// Check the project for "main" as that changes where we write out files and some relative paths.
	rootDirectory := directory
	if project.Main != "" {
		directory = filepath.Join(rootDirectory, project.Main)
		// mkdir -p the subdirectory
		err = os.MkdirAll(directory, 0o700)
		if err != nil {
			return fmt.Errorf("create main directory: %w", err)
		}
	}

	var options map[string]any
	if _, ok := localDependencies["pulumi"]; ok {
		options = map[string]any{
			"virtualenv": "venv",
		}
	}

	if typechecker != "" {
		if options == nil {
			options = map[string]any{}
		}
		options["typechecker"] = typechecker
	}

	if toolchain != "" {
		if options == nil {
			options = map[string]any{}
		}
		options["toolchain"] = toolchain
	}

	// Set the runtime to "python" then marshal to Pulumi.yaml
	project.Runtime = workspace.NewProjectRuntimeInfo("python", options)
	projectBytes, err := encoding.YAML.Marshal(project)
	if err != nil {
		return err
	}

	// Build a requirements.txt based on the packages used by program
	requirementsTxtLines := []string{}
	if path, ok := localDependencies["pulumi"]; ok {
		requirementsTxtLines = append(requirementsTxtLines, path)
	} else {
		requirementsTxtLines = append(requirementsTxtLines, "pulumi>=3.0.0,<4.0.0")
	}

	// For each package add a PackageReference line
	// find references from the main/entry program and programs of components
	packages, err := program.CollectNestedPackageSnapshots()
	if err != nil {
		return err
	}

	for _, p := range packages {
		if p.Name == "pulumi" {
			continue
		}
		if path, ok := localDependencies[p.Name]; ok {
			requirementsTxtLines = append(requirementsTxtLines, path)
		} else {
			if err := p.ImportLanguages(map[string]schema.Language{"python": Importer}); err != nil {
				return err
			}
			packageName := "pulumi-" + p.Name
			if langInfo, found := p.Language["python"]; found {
				pyInfo, ok := langInfo.(PackageInfo)
				if ok && pyInfo.PackageName != "" {
					packageName = pyInfo.PackageName
				}
			}
			if p.Version != nil {
				requirementsTxtLines = append(requirementsTxtLines, fmt.Sprintf("%s==%s", packageName, p.Version.String()))
			} else {
				requirementsTxtLines = append(requirementsTxtLines, packageName)
			}
		}
	}

	// If a typechecker is given we need to list that in the requirements.txt as well
	if typechecker != "" {
		requirementsTxtLines = append(requirementsTxtLines, typechecker)
	}

	// We want the requirements.txt files we generate to be stable, so we sort the
	// lines before obtaining the bytes.
	slices.Sort(requirementsTxtLines)
	files["requirements.txt"] = []byte(strings.Join(requirementsTxtLines, "\n") + "\n")

	// Add the language specific .gitignore
	files[".gitignore"] = []byte(`*.pyc
venv/`)

	for filename, data := range files {
		outPath := path.Join(directory, filename)
		err := os.WriteFile(outPath, data, 0o600)
		if err != nil {
			return fmt.Errorf("could not write output program: %w", err)
		}
	}

	// Write out the Pulumi.yaml
	err = os.WriteFile(path.Join(rootDirectory, "Pulumi.yaml"), projectBytes, 0o600)
	if err != nil {
		return fmt.Errorf("write Pulumi.yaml: %w", err)
	}

	return nil
}

func newGenerator(program *pcl.Program) (*generator, error) {
	// Import Python-specific schema info.
	packages, err := program.PackageSnapshots()
	if err != nil {
		return nil, err
	}
	for _, p := range packages {
		if err := p.ImportLanguages(map[string]schema.Language{"python": Importer}); err != nil {
			return nil, err
		}
	}

	g := &generator{
		program: program,
		quotes:  map[model.Expression]string{},
	}
	g.Formatter = format.NewFormatter(g)

	return g, nil
}

func makeUniqueName(base string, used mapset.Set[string]) string {
	name := EnsureKeywordSafe(PyName(base))
	if !used.Contains(name) {
		used.Add(name)
		return name
	}

	for i := 1; ; i++ {
		candidate := fmt.Sprintf("%s_%d", name, i)
		if !used.Contains(candidate) {
			used.Add(candidate)
			return candidate
		}
	}
}

func (g *generator) ensurePackageImportAlias(pkg string, used mapset.Set[string]) string {
	pkgKey := makeValidIdentifier(pkg)
	if alias, ok := g.packageImportAliases[pkgKey]; ok {
		return alias
	}

	alias := makeUniqueName(pkgKey, used)
	g.packageImportAliases[pkgKey] = alias
	return alias
}

func (g *generator) packageAlias(pkg string) string {
	pkgKey := makeValidIdentifier(pkg)
	if alias, ok := g.packageImportAliases[pkgKey]; ok {
		return alias
	}
	return EnsureKeywordSafe(PyName(pkgKey))
}

func (g *generator) assignRootNodeIdentifiers(program *pcl.Program, reserved mapset.Set[string]) {
	g.nodeIdentifiers = map[string]string{}
	used := reserved.Clone()
	for _, node := range program.Nodes {
		var name string
		switch n := node.(type) {
		case *pcl.Resource:
			name = n.Name()
		case *pcl.ReadResource:
			name = n.Name()
		case *pcl.ConfigVariable:
			name = n.Name()
		case *pcl.LocalVariable:
			name = n.Name()
		case *pcl.Component:
			name = n.Name()
		default:
			continue
		}
		g.nodeIdentifiers[name] = makeUniqueName(name, used)
	}
}

func (g *generator) importAliasIdentifiers() mapset.Set[string] {
	used := mapset.NewSet("pulumi")
	for _, alias := range g.packageImportAliases {
		used.Add(alias)
	}
	return used
}

func (g *generator) nodeName(name string) string {
	if identifier, ok := g.nodeIdentifiers[name]; ok {
		return identifier
	}
	return EnsureKeywordSafe(PyName(name))
}

// genLeadingTrivia generates the list of leading trivia associated with a given token.
func (g *generator) genLeadingTrivia(w io.Writer, token syntax.Token) {
	// TODO(pdg): whitespace
	for _, t := range token.LeadingTrivia {
		if c, ok := t.(syntax.Comment); ok {
			g.genComment(w, c)
		}
	}
}

// genTrailingTrivia generates the list of trailing trivia associated with a given token.
func (g *generator) genTrailingTrivia(w io.Writer, token syntax.Token) {
	// TODO(pdg): whitespace
	for _, t := range token.TrailingTrivia {
		if c, ok := t.(syntax.Comment); ok {
			g.genComment(w, c)
		}
	}
}

// genTrivia generates the list of trivia associated with a given token.
func (g *generator) genTrivia(w io.Writer, token syntax.Token) {
	g.genLeadingTrivia(w, token)
	g.genTrailingTrivia(w, token)
}

// genComment generates a comment into the output.
func (g *generator) genComment(w io.Writer, comment syntax.Comment) {
	for _, l := range comment.Lines {
		g.Fgenf(w, "%s#%s\n", g.Indent, l)
	}
}

// rewriteApplyLambdaBody adapts a lambda body to a single resolved argument named argsParamName.
// It rewrites value.results to argsParamName.results for one parameter, or argsParamName["value"].results
// for multiple parameters combined by Output.all, matching parameter bindings rather than names.
func rewriteApplyLambdaBody(applyLambda *model.AnonymousFunctionExpression, argsParamName string) model.Expression {
	rewriter := func(expr model.Expression) (model.Expression, hcl.Diagnostics) {
		traversal, ok := expr.(*model.ScopeTraversalExpression)
		if !ok || len(traversal.Parts) == 0 {
			return expr, nil
		}
		for _, param := range applyLambda.Parameters {
			if traversal.Parts[0] != param {
				continue
			}
			var source model.Expression = model.VariableReference(&model.Variable{
				Name:         argsParamName,
				VariableType: param.Type(),
			})
			if len(applyLambda.Parameters) > 1 {
				source = &model.IndexExpression{
					Collection: source,
					Key: &model.LiteralValueExpression{
						Value: cty.StringVal(fmt.Sprintf("'%s'", param.Name)),
					},
				}
			}
			if len(traversal.Traversal) == 1 {
				return source, nil
			}
			return &model.RelativeTraversalExpression{
				Source:    source,
				Parts:     traversal.Parts,
				Traversal: traversal.Traversal[1:],
			}, nil
		}
		return expr, nil
	}

	rewrittenBody, _ := model.VisitExpression(applyLambda.Body, model.IdentityVisitor, rewriter)
	return rewrittenBody
}

func (g *generator) genPreamble(w io.Writer, program *pcl.Program, preambleHelperMethods mapset.Set[string]) {
	// Print the pulumi import at the top.
	g.Fprintln(w, "import pulumi")
	g.packageImportAliases = map[string]string{}
	usedImportAliases := mapset.NewSet("pulumi")

	// Accumulate other imports for the various providers. Don't emit them yet, as we need to sort them later on.
	type Import struct {
		// Use an "import ${KEY} as ${.Pkg}"
		ImportAs bool
		// Only relevant for when ImportAs=true
		Pkg string
	}
	importSet := map[string]Import{}
	// Add subprocess import if the program contains hook blocks.
	needsTypingAny := false
	for _, n := range program.Nodes {
		switch r := n.(type) {
		case *pcl.Hook:
			importSet["subprocess"] = Import{ImportAs: false}
		case *pcl.ConfigVariable:
			if configVariableNeedsInputAnnotation(r) && configVariableInputElementType(r.Type()) == "Any" {
				needsTypingAny = true
			}
		case *pcl.Resource:
			if r.Options != nil && r.Options.Range != nil {
				needsTypingAny = true
			}
		case *pcl.ReadResource:
			if r.Options != nil && r.Options.Range != nil {
				needsTypingAny = true
			}
		case *pcl.Component:
			if r.Options != nil && r.Options.Range != nil {
				needsTypingAny = true
			}
		}
	}

	for _, n := range program.Nodes {
		var pkg string
		var schemaRes *schema.Resource
		switch r := n.(type) {
		case *pcl.Resource:
			pkg, _, _, _ = pcl.DecomposeToken(r.GetToken())
			schemaRes = r.Schema
		case *pcl.ReadResource:
			pkg, _, _, _ = pcl.DecomposeToken(r.GetToken())
			schemaRes = r.Schema
		default:
			pkg = ""
		}
		if pkg != "" {
			if pkg == "pulumi" {
				continue
			}
			var packageName string
			if schemaRes != nil && schemaRes.PackageReference != nil {
				pkgDef, err := schemaRes.PackageReference.Definition()
				if err == nil {
					if pkgInfo, ok := pkgDef.Language["python"].(PackageInfo); ok && pkgInfo.PackageName != "" {
						packageName = pkgInfo.PackageName
					}
				}
				if packageName == "" {
					packageName = PyPack(pkgDef.Namespace, pkgDef.Name)
				}
			} else {
				packageName = "pulumi_" + makeValidIdentifier(pkg)
			}
			importSet[packageName] = Import{
				ImportAs: true,
				Pkg:      g.ensurePackageImportAlias(pkg, usedImportAliases),
			}
		}
		diags := n.VisitExpressions(nil, func(n model.Expression) (model.Expression, hcl.Diagnostics) {
			if splat, ok := n.(*model.SplatExpression); ok && splatsOptionalCollection(splat) {
				importSet["typing"] = Import{ImportAs: false}
			}
			if call, ok := n.(*model.FunctionCallExpression); ok {
				if call.Name == pcl.Invoke || call.Name == "resourceExists" {
					pkg, _, _, invokeDiags := functionName(call.Args[0])
					contract.Assertf(len(invokeDiags) == 0, "unexpected diagnostics reported: %v", invokeDiags)
					importSet["pulumi_"+makeValidIdentifier(pkg)] = Import{
						ImportAs: true,
						Pkg:      g.ensurePackageImportAlias(pkg, usedImportAliases),
					}
				}
				if i := g.getFunctionImports(call); len(i) > 0 && i[0] != "" {
					for _, importPackage := range i {
						importAs := strings.HasPrefix(importPackage, "pulumi_")
						importSet[importPackage] = Import{
							ImportAs: importAs,
						}
					}
				}
				if helperMethodBody, ok := getHelperMethodIfNeeded(call.Name, g.Indent); ok {
					preambleHelperMethods.Add(helperMethodBody)
				}
				if call.Name == "length" && len(call.Args) > 0 {
					argType := pcl.UnwrapOption(model.ResolveOutputs(call.Args[0].Type()))
					if model.StringType.AssignableFrom(argType) {
						importSet["unicodedata"] = Import{ImportAs: false}
						preambleHelperMethods.Add(graphemeLengthHelper(g.Indent))
					}
				}
			}
			return n, nil
		})
		contract.Assertf(len(diags) == 0, "unexpected diagnostics reported: %v", diags)
	}

	var imports []string
	importSetNames := mapset.NewSet[string]()
	for k := range importSet {
		importSetNames.Add(k)
	}
	for _, pkg := range mapset.Sorted(importSetNames) {
		if pkg == "pulumi" {
			continue
		}
		control := importSet[pkg]
		if control.ImportAs {
			imports = append(imports, fmt.Sprintf("import %s as %s", pkg, control.Pkg))
		} else {
			imports = append(imports, "import "+pkg)
		}
	}

	if g.isComponent {
		// add typing information
		if len(program.ConfigVariables()) > 0 {
			imports = append(imports, "import builtins as _builtins")
		}
		imports = append(imports, "from typing import Optional, Dict, TypedDict, Any")
		if componentProgramNeedsNotRequired(program) {
			imports = append(imports, "from typing_extensions import NotRequired")
		}
		imports = append(imports, "from pulumi import Input")
	} else if needsTypingAny {
		imports = append(imports, "from typing import Any")
	}

	seenComponentImports := map[string]bool{}
	for _, node := range program.Nodes {
		if component, ok := node.(*pcl.Component); ok {
			// A component declared without a source has no module to import from.
			if component.Program == nil {
				continue
			}
			componentPath := strings.ReplaceAll(filepath.Base(component.DirPath()), "-", "_")
			componentName := component.DeclarationName()
			pathAndName := componentPath + "-" + componentName
			if _, ok := seenComponentImports[pathAndName]; !ok {
				imports = append(imports, fmt.Sprintf("from %s import %s", componentPath, componentName))
				seenComponentImports[pathAndName] = true
			}
		}
	}

	// Now sort the imports and emit them.
	sort.Strings(imports)
	for _, i := range imports {
		g.Fprintln(w, i)
	}
	g.Fprint(w, "\n")

	// If we collected any helper methods that should be added, write them just before the main func
	for _, preambleHelperMethodBody := range mapset.Sorted(preambleHelperMethods) {
		g.Fprintf(w, "%s\n\n", preambleHelperMethodBody)
	}
}

func (g *generator) genNode(w io.Writer, n pcl.Node) {
	switch n := n.(type) {
	case *pcl.Resource:
		g.genResource(w, n)
	case *pcl.ReadResource:
		g.genReadResource(w, n)
	case *pcl.ConfigVariable:
		g.genConfigVariable(w, n)
	case *pcl.LocalVariable:
		g.genLocalVariable(w, n)
	case *pcl.OutputVariable:
		g.genOutputVariable(w, n)
	case *pcl.Component:
		g.genComponent(w, n)
	case *pcl.PulumiBlock:
		g.genPulumi(w, n)
	case *pcl.Hook:
		g.genHookNode(w, n)
	}
}

func tokenToQualifiedName(pkgAlias, module, member string) string {
	if module == "index" {
		module = ""
	}
	components := strings.Split(strings.ToLower(module), "/")
	for i, component := range components {
		components[i] = PyName(component)
	}
	module = strings.Join(components, ".")
	if module != "" {
		module = "." + module
	}

	return fmt.Sprintf("%s%s.%s", pkgAlias, module, memberToName(member))
}

// resourceTypeName computes the qualified name of a python resource.
func (g *generator) resourceTypeName(r *pcl.Resource) (string, hcl.Diagnostics) {
	// Compute the resource type from the Pulumi type token.
	token, tokenRange := r.GetToken()
	pkg, module, member, diagnostics := pcl.DecomposeToken(token, tokenRange)

	// Normalize module.
	if r.Schema != nil {
		// pulumi:pulumi:* resources (e.g. StackReference) belong to the root of the
		// package, not a "pulumi" submodule.
		if r.Schema.PackageReference.Name() == "pulumi" && module == "pulumi" {
			module = ""
		}
		pkg, err := r.Schema.PackageReference.Definition()
		if err != nil {
			diagnostics = append(diagnostics, &hcl.Diagnostic{
				Severity: hcl.DiagError,
				Summary:  "unable to bind schema for resource",
				Detail:   err.Error(),
				Subject:  r.Definition.Syntax.DefRange().Ptr(),
			})
		} else {
			err = pkg.ImportLanguages(map[string]schema.Language{"python": Importer})
			contract.AssertNoErrorf(err, "failed to import python language plugin for package %s", pkg.Name)
			if lang, ok := pkg.Language["python"]; ok {
				if pkgInfo, ok := lang.(PackageInfo); ok {
					if m, ok := pkgInfo.ModuleNameOverrides[module]; ok {
						module = m
					}
				}
			}
		}
	}

	return tokenToQualifiedName(g.packageAlias(pkg), module, member), diagnostics
}

func (g *generator) readResourceTypeName(r *pcl.ReadResource) (string, hcl.Diagnostics) {
	token, tokenRange := r.GetToken()
	pkg, module, member, diagnostics := pcl.DecomposeToken(token, tokenRange)

	if r.Schema != nil {
		pkgDef, err := r.Schema.PackageReference.Definition()
		if err != nil {
			diagnostics = append(diagnostics, &hcl.Diagnostic{
				Severity: hcl.DiagError,
				Summary:  "unable to bind schema for resource",
				Detail:   err.Error(),
				Subject:  r.Definition.Syntax.DefRange().Ptr(),
			})
		} else {
			err = pkgDef.ImportLanguages(map[string]schema.Language{"python": Importer})
			contract.AssertNoErrorf(err, "failed to import python language plugin for package %s", pkgDef.Name)
			if lang, ok := pkgDef.Language["python"]; ok {
				if pkgInfo, ok := lang.(PackageInfo); ok {
					if m, ok := pkgInfo.ModuleNameOverrides[module]; ok {
						module = m
					}
				}
			}
		}
	}

	return tokenToQualifiedName(g.packageAlias(pkg), module, member), diagnostics
}

func (g *generator) typedDictEnabled(expr model.Expression, typ model.Type) bool {
	schemaType, ok := pcl.GetSchemaForType(typ)
	if !ok {
		return false
	}

	schemaType = codegen.UnwrapType(schemaType)

	objType, ok := schemaType.(*schema.ObjectType)
	if !ok {
		return false
	}

	pkg, err := objType.PackageReference.Definition()
	contract.AssertNoErrorf(err, "error loading definition for package %q", objType.PackageReference.Name())
	if lang, ok := pkg.Language["python"]; ok {
		if pkgInfo, ok := lang.(PackageInfo); ok {
			return typedDictEnabled(pkgInfo.InputTypes)
		}
	}

	return true
}

// argumentTypeName computes the Python argument class name for the given expression and model type.
func (g *generator) argumentTypeName(expr model.Expression, destType model.Type) string {
	schemaType, ok := pcl.GetSchemaForType(destType)
	if !ok {
		return ""
	}

	schemaType = codegen.UnwrapType(schemaType)

	objType, ok := schemaType.(*schema.ObjectType)
	if !ok {
		return ""
	}

	token := objType.Token
	tokenRange := expr.SyntaxNode().Range()

	// Example: aws, s3/BucketLogging, BucketLogging, []Diagnostics
	pkgName, module, member, diagnostics := pcl.DecomposeToken(token, tokenRange)
	contract.Assertf(len(diagnostics) == 0, "unexpected diagnostics reported: %v", diagnostics)

	modName := objType.PackageReference.TokenToModule(token)

	// Normalize module.
	pkg, err := objType.PackageReference.Definition()
	contract.AssertNoErrorf(err, "error loading definition for package %q", objType.PackageReference.Name())
	compatibility := ""
	if lang, ok := pkg.Language["python"]; ok {
		if pkgInfo, ok := lang.(PackageInfo); ok {
			if m, ok := pkgInfo.ModuleNameOverrides[module]; ok {
				modName = m
			}
			compatibility = pkgInfo.Compatibility
		}
	}
	name := tokenToQualifiedName(g.packageAlias(pkgName), modName, member)
	// Match sdk-gen's naming: input-shape object types (and everything under the tfbridge20 and
	// kubernetes20 compatibility modes) get an "Args" suffix. A plain-shape object type is named
	// "<Name>Args" only when the SDK also exports that input class, which it does for types
	// reachable from resource inputs; types used only by function inputs keep their plain name. An
	// invoke takes the plain class, even if resource inputs use the same type.
	if compatibility == tfbridge20 || compatibility == kubernetes20 ||
		!g.insideInvokeArgs && (objType.IsInputShape() || g.usedByResourceInputs(objType, pkg)) {
		name += "Args"
	}
	return name
}

// usedByResourceInputs reports whether obj is reachable from the input properties of any
// resource in pkg, which is when python sdk-gen generates an "<Name>Args" input class for it.
func (g *generator) usedByResourceInputs(obj *schema.ObjectType, pkg *schema.Package) bool {
	if g.resourceInputObjectTokens == nil {
		g.resourceInputObjectTokens = map[string]codegen.StringSet{}
	}
	tokens, ok := g.resourceInputObjectTokens[pkg.Name]
	if !ok {
		tokens = codegen.StringSet{}
		scan := func(r *schema.Resource) {
			if r == nil {
				return
			}
			properties := r.InputProperties
			if r.StateInputs != nil {
				properties = append(slices.Clip(properties), r.StateInputs.Properties...)
			}
			visitObjectTypes(properties, func(t schema.Type) {
				if T, ok := t.(*schema.ObjectType); ok {
					tokens.Add(T.Token)
				}
			})
		}
		scan(pkg.Provider)
		for _, r := range pkg.Resources {
			scan(r)
		}
		g.resourceInputObjectTokens[pkg.Name] = tokens
	}
	return tokens.Has(obj.Token)
}

// makeResourceName returns the expression that should be emitted for a resource's "name" parameter given its base name
// and the count variable name, if any.
func (g *generator) makeResourceName(baseName, count string) string {
	if count == "" {
		if g.isComponent {
			return fmt.Sprintf(`f"{name}-%s"`, baseName)
		}
		return fmt.Sprintf(`"%s"`, baseName)
	}

	if g.isComponent {
		return fmt.Sprintf(`f"{name}-%s-{%s}"`, baseName, count)
	}
	return fmt.Sprintf(`f"%s-{%s}"`, baseName, count)
}

func (g *generator) lowerResourceOptions(
	opts *pcl.ResourceOptions, schema *schema.Resource,
) (*model.Block, []*quoteTemp) {
	if opts == nil {
		return nil, nil
	}

	var block *model.Block
	var temps []*quoteTemp
	appendOption := func(name string, value model.Expression) {
		if block == nil {
			block = &model.Block{
				Type: "options",
				Body: &model.Body{},
			}
		}

		value, valueTemps := g.lowerExpression(value, value.Type())
		temps = append(temps, valueTemps...)

		block.Body.Items = append(block.Body.Items, &model.Attribute{
			Tokens: syntax.NewAttributeTokens(name),
			Name:   name,
			Value:  value,
		})
	}

	// Reference: https://www.pulumi.com/docs/iac/concepts/options/
	if opts.Aliases != nil {
		appendOption("aliases", opts.Aliases)
	}
	if opts.Parent != nil {
		appendOption("parent", opts.Parent)
	}
	if opts.Provider != nil {
		appendOption("provider", opts.Provider)
	}
	if opts.Providers != nil {
		appendOption("providers", opts.Providers)
	}
	if opts.DependsOn != nil {
		appendOption("depends_on", opts.DependsOn)
	}
	if opts.Protect != nil {
		appendOption("protect", opts.Protect)
	}
	if opts.RetainOnDelete != nil {
		appendOption("retain_on_delete", opts.RetainOnDelete)
	}
	if opts.IgnoreChanges != nil {
		appendOption("ignore_changes", opts.IgnoreChanges)
	}
	if opts.DeletedWith != nil {
		appendOption("deleted_with", opts.DeletedWith)
	}
	if opts.ReplaceWith != nil {
		appendOption("replace_with", opts.ReplaceWith)
	}
	if opts.ReplacementTrigger != nil {
		appendOption("replacement_trigger", opts.ReplacementTrigger)
	}
	if opts.ImportID != nil {
		appendOption("import_", opts.ImportID)
	}
	if opts.HideDiffs != nil {
		appendOption("hide_diffs", opts.HideDiffs)
	}
	if opts.ReplaceOnChanges != nil {
		appendOption("replace_on_changes", opts.ReplaceOnChanges)
	}
	if opts.DeleteBeforeReplace != nil {
		appendOption("delete_before_replace", opts.DeleteBeforeReplace)
	}
	if opts.AdditionalSecretOutputs != nil {
		appendOption("additional_secret_outputs", opts.AdditionalSecretOutputs)
	}
	if opts.CustomTimeouts != nil {
		appendOption("custom_timeouts", opts.CustomTimeouts)
	}
	if opts.Version != nil && pcl.NeedsVersionResourceOption(opts.Version, schema) {
		appendOption("version", opts.Version)
	}
	if opts.PluginDownloadURL != nil && pcl.NeedsPluginDownloadURLResourceOption(opts.PluginDownloadURL, schema) {
		appendOption("plugin_download_url", opts.PluginDownloadURL)
	}
	if opts.EnvVarMappings != nil {
		appendOption("env_var_mappings", opts.EnvVarMappings)
	}

	return block, temps
}

func (g *generator) genResourceOptions(
	w io.Writer, block *model.Block, hasInputs bool, hookVars map[string][]string,
) {
	hasHooks := len(hookVars) > 0
	if block == nil && !hasHooks {
		return
	}

	prefix := " "
	if hasInputs {
		prefix = "\n" + g.Indent
	}
	g.Fprintf(w, ",%sopts = pulumi.ResourceOptions(", prefix)
	g.Indented(func() {
		itemCount := 0
		if block != nil {
			for i, item := range block.Body.Items {
				if i > 0 {
					g.Fprintf(w, ",\n%s", g.Indent)
				}
				attr := item.(*model.Attribute)

				if attr.Name == "aliases" {
					// aliases might be a list of strings or Alias objects
					g.Fprintf(w, "aliases=[")
					for i, expr := range attr.Value.(*model.TupleConsExpression).Expressions {
						if i > 0 {
							g.Fprintf(w, ", ")
						}
						// If the expression is a string literal, we can inline it directly.
						if model.StringType.AssignableFrom(expr.Type()) {
							g.Fprintf(w, "%v", expr)
							continue
						}
						// Otherwise pull off the fields dynamically.
						obj := expr.(*model.ObjectConsExpression)
						g.Fprintf(w, "pulumi.Alias(")
						for j, item := range obj.Items {
							if j > 0 {
								g.Fprintf(w, ", ")
							}
							// We need a literal key here.
							key, diags := item.Key.Evaluate(&hcl.EvalContext{})
							contract.Assertf(len(diags) == 0, "Expected no diagnostics, got %d", len(diags))

							switch key.AsString() {
							case "name":
								g.Fgenf(w, "name=%v", item.Value)
							case "type":
								g.Fgenf(w, "type_=%v", item.Value)
							case "noParent":
								g.Fgenf(w, "parent=(None if %v else ...)", item.Value)
							case "parent":
								g.Fgenf(w, "parent=%v", item.Value)
							}
						}
						g.Fprintf(w, ")")
					}
					g.Fprintf(w, "]")
				} else if attr.Name == "custom_timeouts" {
					obj := attr.Value.(*model.ObjectConsExpression)
					g.Fprintf(w, "custom_timeouts=pulumi.CustomTimeouts(")
					for j, item := range obj.Items {
						if j > 0 {
							g.Fprintf(w, ", ")
						}
						key, diags := item.Key.Evaluate(&hcl.EvalContext{})
						contract.Assertf(len(diags) == 0, "Expected no diagnostics, got %d", len(diags))

						g.Fgenf(w, "%s=%v", key.AsString(), item.Value)
					}
					g.Fprintf(w, ")")
				} else {
					g.Fgenf(w, "%s=%v", attr.Name, attr.Value)
				}
				itemCount++
			}
		}
		if hasHooks {
			if itemCount > 0 {
				g.Fprintf(w, ",\n%s", g.Indent)
			}
			g.Fprintf(w, "hooks=pulumi.ResourceHookBinding(")
			hookTypes := slices.Collect(maps.Keys(hookVars))
			sort.Strings(hookTypes)
			for j, hookType := range hookTypes {
				if j > 0 {
					g.Fprintf(w, ", ")
				}
				pyField := PyName(hookType)
				vars := hookVars[hookType]
				g.Fprintf(w, "%s=[%s]", pyField, strings.Join(vars, ", "))
			}
			g.Fprintf(w, ")")
		}
	})
	g.Fprint(w, ")")
}

// genPyStringArg writes a command argument expression as a Python string literal or expression.
func (g *generator) genPyStringArg(w io.Writer, arg model.Expression) {
	switch a := arg.(type) {
	case *model.LiteralValueExpression:
		if model.StringType.AssignableFrom(a.Type()) {
			g.Fgenf(w, "%q", a.Value.AsString())
		} else {
			g.Fgenf(w, "%v", a)
		}
	case *model.TemplateExpression:
		if len(a.Parts) == 1 {
			if lit, ok := a.Parts[0].(*model.LiteralValueExpression); ok && model.StringType.AssignableFrom(lit.Type()) {
				g.Fgenf(w, "%q", lit.Value.AsString())
				return
			}
		}
		// Multi-part template: emit as a Python f-string.
		g.Fgen(w, `f"`)
		for _, part := range a.Parts {
			if lit, ok := part.(*model.LiteralValueExpression); ok && model.StringType.AssignableFrom(lit.Type()) {
				s := strings.ReplaceAll(lit.Value.AsString(), "{", "{{")
				s = strings.ReplaceAll(s, "}", "}}")
				g.Fgen(w, s)
			} else {
				g.Fgenf(w, "{%v}", part)
			}
		}
		g.Fgen(w, `"`)
	default:
		g.Fgenf(w, "%v", arg)
	}
}

// genHookNode generates a ResourceHook declaration for a named hook block.
func (g *generator) genHookNode(w io.Writer, h *pcl.Hook) {
	pyName := PyName(h.Name())
	fnName := "_" + pyName
	hookName := h.LogicalName()

	var cmdExprs []model.Expression
	var cmdTemps []*quoteTemp
	if tuple, ok := h.Command.(*model.TupleConsExpression); ok {
		for _, expr := range tuple.Expressions {
			expr, temps := g.lowerHookCommandExpression(expr)
			cmdExprs = append(cmdExprs, expr)
			cmdTemps = append(cmdTemps, temps...)
		}
	}

	if h.Kind == pcl.HookKindError {
		// Error hooks return whether the failed operation should be retried: retry if and
		// only if the command exits successfully.
		g.Fgenf(w, "%sdef %s(args):\n", g.Indent, fnName)
		g.Indented(func() {
			g.genTemps(w, cmdTemps)
			g.Fgenf(w, "%sresult = subprocess.run([", g.Indent)
			for i, arg := range cmdExprs {
				if i > 0 {
					g.Fgenf(w, ", ")
				}
				g.genPyStringArg(w, arg)
			}
			g.Fgenf(w, "], check=False)\n")
			g.Fgenf(w, "%sreturn result.returncode == 0\n", g.Indent)
		})
		g.Fgenf(w, "%s%s = pulumi.ErrorHook(%q, %s)\n", g.Indent, pyName, hookName, fnName)
		return
	}

	g.Fgenf(w, "%sdef %s(args):\n", g.Indent, fnName)
	g.Indented(func() {
		g.genTemps(w, cmdTemps)
		g.Fgenf(w, "%ssubprocess.run([", g.Indent)
		for i, arg := range cmdExprs {
			if i > 0 {
				g.Fgenf(w, ", ")
			}
			g.genPyStringArg(w, arg)
		}
		g.Fgenf(w, "], check=True)\n")
	})

	if h.OnDryRun != nil || h.IgnoreErrors != nil {
		g.Fgenf(w, "%s%s = pulumi.ResourceHook(%q, %s, opts=pulumi.ResourceHookOptions(",
			g.Indent, pyName, hookName, fnName)
		first := true
		if h.OnDryRun != nil {
			g.Fgenf(w, "on_dry_run=%v", h.OnDryRun)
			first = false
		}
		if h.IgnoreErrors != nil {
			if !first {
				g.Fgenf(w, ", ")
			}
			g.Fgenf(w, "ignore_errors=%v", h.IgnoreErrors)
		}
		g.Fgenf(w, "))\n")
	} else {
		g.Fgenf(w, "%s%s = pulumi.ResourceHook(%q, %s)\n", g.Indent, pyName, hookName, fnName)
	}
}

// genHookDeclarations collects per-resource hook bindings keyed by hook type.
func (g *generator) genHookDeclarations(r *pcl.Resource) map[string][]string {
	hookVars := make(map[string][]string)
	obj, ok := r.Options.Hooks.(*model.ObjectConsExpression)
	if !ok {
		return hookVars
	}
	for _, item := range obj.Items {
		key, diags := item.Key.Evaluate(&hcl.EvalContext{})
		contract.Assertf(len(diags) == 0, "Expected no diagnostics evaluating hook type key, got %d", len(diags))
		hookType := key.AsString()
		cmdLists, ok := item.Value.(*model.TupleConsExpression)
		if !ok {
			continue
		}
		for _, cmdListExpr := range cmdLists.Expressions {
			// Hooks must be references to named hook blocks.
			if trav, ok := cmdListExpr.(*model.ScopeTraversalExpression); ok {
				hookVars[hookType] = append(hookVars[hookType], PyName(trav.RootName))
			}
		}
	}
	return hookVars
}

// genMapRangedCollection emits a dict-typed collection, keyed by the map key and
// strongly typed by valueType, for a resource or component that ranges over a
// map. Indexing such a collection by key (e.g. `r["k"]`) is then well-typed,
// unlike the list used for numeric and list ranges. preInstantiate, when
// non-nil, runs inside the loop before each resource is instantiated.
func (g *generator) genMapRangedCollection(
	w io.Writer, nameVar, valueType, name string, rangeExpr model.Expression,
	needsDefinition bool, preInstantiate func(), instantiate func(string),
) {
	if needsDefinition {
		g.Fgenf(w, "%s%s: dict[str, %s] = {}\n", g.Indent, nameVar, valueType)
	}
	g.Fgenf(w,
		"%sfor %s in [{\"key\": k, \"value\": v} for [k, v] in sorted((%.v).items())]:\n",
		g.Indent, g.rangeVariable, rangeExpr)
	resName := g.makeResourceName(name, g.rangeVariable+"['key']")
	g.Indented(func() {
		if preInstantiate != nil {
			preInstantiate()
		}
		g.Fgenf(w, "%s%s[%s['key']] = ", g.Indent, nameVar, g.rangeVariable)
		instantiate(resName)
		g.Fprint(w, "\n")
	})
}

// genResourceDeclaration handles the generation of instantiations resources.
func (g *generator) genResourceDeclaration(w io.Writer, r *pcl.Resource, needsDefinition bool) {
	qualifiedMemberName, diagnostics := g.resourceTypeName(r)
	g.diagnostics = append(g.diagnostics, diagnostics...)

	var hookVars map[string][]string
	if r.Options != nil && r.Options.Hooks != nil {
		hookVars = g.genHookDeclarations(r)
	}

	optionsBag, temps := g.lowerResourceOptions(r.Options, r.Schema)
	name := r.LogicalName()
	nameVar := g.nodeName(r.Name())

	if needsDefinition {
		g.genTrivia(w, r.Definition.Tokens.GetType(""))
		for _, l := range r.Definition.Tokens.Labels {
			g.genTrivia(w, l)
		}
		g.genTrivia(w, r.Definition.Tokens.GetOpenBrace())
	}

	inputDestTypes := map[string]model.Type{}
	if r.Schema != nil {
		for _, input := range r.Inputs {
			destType, diagnostics := r.InputType.Traverse(hcl.TraverseAttr{Name: input.Name})
			g.diagnostics = append(g.diagnostics, diagnostics...)
			dt := destType.(model.Type)
			inputDestTypes[input.Name] = dt
			value, valueTemps := g.lowerExpression(input.Value, dt)
			temps = append(temps, valueTemps...)
			input.Value = value
		}
	}

	g.genTemps(w, temps)

	instantiate := func(resName string) {
		g.Fgenf(w, "%s(%s", qualifiedMemberName, resName)
		indenter := func(f func()) { f() }
		if len(r.Inputs) > 1 {
			indenter = g.Indented
		}
		indenter(func() {
			for _, attr := range r.Inputs {
				propertyName := InitParamName(attr.Name)
				// special case: pulumi.StackReference requires `stack_name` instead of `name`
				if qualifiedMemberName == stackRefQualifiedName && propertyName == "name" {
					propertyName = "stack_name"
				}

				prev := g.applyLambdaType
				if dt, ok := inputDestTypes[attr.Name]; ok {
					g.applyLambdaType = dt
				}

				if len(r.Inputs) == 1 {
					g.Fgenf(w, ", %s=%.v", propertyName, attr.Value)
				} else {
					g.Fgenf(w, ",\n%s%s=%.v", g.Indent, propertyName, attr.Value)
				}

				g.applyLambdaType = prev
			}
			g.genResourceOptions(w, optionsBag, len(r.Inputs) != 0, hookVars)
		})
		g.Fprint(w, ")")
	}

	if r.Options != nil && r.Options.Range != nil {
		rangeExpr := r.Options.Range
		prevRangeVariable := g.rangeVariable
		g.rangeVariable = nameVar + "_range"
		defer func() { g.rangeVariable = prevRangeVariable }()
		rangeType := r.Options.Range.Type()

		if model.ContainsOutputs(rangeType) {
			loweredRangeExpr, rangeExprTemps := g.lowerExpression(rangeExpr, rangeType)
			if model.InputType(model.BoolType).ConversionFrom(r.Options.Range.Type()) == model.SafeConversion {
				g.Fgenf(w, "%s%s = None\n", g.Indent, nameVar)
			} else if _, isMap := pcl.UnwrapOption(model.ResolveOutputs(rangeType)).(*model.MapType); isMap {
				g.Fgenf(w, "%s%s: dict[str, %s] = {}\n", g.Indent, nameVar, qualifiedMemberName)
			} else {
				g.Fgenf(w, "%s%s: list[%s] = []\n", g.Indent, nameVar, qualifiedMemberName)
			}
			localFuncName := "create_" + PyName(r.LogicalName())

			// Generate a local definition which actually creates the resources
			g.Fgenf(w, "def %s(range_body):\n", localFuncName)
			g.Indented(func() {
				r.Options.Range = model.VariableReference(&model.Variable{
					Name:         "range_body",
					VariableType: model.ResolveOutputs(rangeExpr.Type()),
				})
				g.genResourceDeclaration(w, r, false)
				g.Fgen(w, "\n")
			})

			g.genTemps(w, rangeExprTemps)

			switch expr := loweredRangeExpr.(type) {
			case *model.FunctionCallExpression:
				if expr.Name == pcl.IntrinsicApply {
					applyArgs, applyLambda := pcl.ParseApplyCall(expr)

					// Step 1: generate the apply function call:
					if len(applyArgs) == 1 {
						// If we only have a single output, just generate a normal `.apply`
						g.Fgenf(w, "%v.apply(", applyArgs[0])
					} else {
						// Otherwise, generate a call to `pulumi.Output.all([]).apply()`.
						g.Fgen(w, "pulumi.Output.all(\n")
						g.Indented(func() {
							for i, arg := range applyArgs {
								argName := applyLambda.Signature.Parameters[i].Name
								g.Fgenf(w, "%s%s=%v", g.Indent, argName, arg)
								if i < len(applyArgs)-1 {
									g.Fgen(w, ",")
								}
								g.Fgen(w, "\n")
							}
						})
						g.Fgen(w, ").apply(")
					}

					// Step 2: apply lambda function arguments
					g.Fgen(w, "lambda resolved_outputs:")
					// Step 3: The function body is where the resources are generated:
					// The function body is also a non-output value so we rewrite the range of
					// the resource declaration to this non-output value
					rewrittenLambdaBody := rewriteApplyLambdaBody(applyLambda, "resolved_outputs")
					g.Fgenf(w, " %s(%.v))\n", localFuncName, rewrittenLambdaBody)
					return
				}

				// If we have anything else that returns output, just generate a normal `.apply`
				g.Fgenf(w, "%.20v.apply(%s)\n", loweredRangeExpr, localFuncName)
				return
			case *model.ForExpression:
				// A list generator that contains outputs looks like list(output(T))
				// when we pass that list into `Output.all` it returns a list with a single element,
				// that element is another list of all resolved items
				// that is why we index the resolved outputs at 0
				g.Fgenf(w, "pulumi.Output.all(%v).apply(lambda resolved_outputs: %s(resolved_outputs[0]))\n",
					rangeExpr,
					localFuncName)
				return
			case *model.TupleConsExpression:
				// A list that contains outputs looks like list(output(T))
				// ideally we want this to be output(list(T)) and then call apply:
				// so we call pulumi.all to lift the elements of the list, then call apply
				g.Fgen(w, "pulumi.Output.all(\n")
				g.Indented(func() {
					for i, item := range expr.Expressions {
						g.Fgenf(w, "%s%v", g.Indent, item)
						if i < len(expr.Expressions)-1 {
							g.Fgenf(w, ",")
						}

						g.Fgen(w, "\n")
					}
				})

				g.Fgenf(w, ").apply(%s)\n", localFuncName)
				return

			default:
				// If we have anything else that returns output, just generate a normal `.apply`
				g.Fgenf(w, "%v.apply(%s)\n", rangeExpr, localFuncName)
				return
			}
		}

		if model.InputType(model.BoolType).ConversionFrom(r.Options.Range.Type()) == model.SafeConversion {
			if needsDefinition {
				g.Fgenf(w, "%s%s = None\n", g.Indent, nameVar)
			}

			g.Fgenf(w, "%sif %.v:\n", g.Indent, rangeExpr)
			g.Indented(func() {
				g.Fprintf(w, "%s%s = ", g.Indent, nameVar)
				instantiate(g.makeResourceName(name, ""))
				g.Fprint(w, "\n")
			})
		} else if _, isMap := pcl.UnwrapOption(rangeExpr.Type()).(*model.MapType); isMap {
			g.genMapRangedCollection(w, nameVar, qualifiedMemberName, name, rangeExpr, needsDefinition, nil, instantiate)
		} else {
			if needsDefinition {
				g.Fgenf(w, "%s%s: list[%s] = []\n", g.Indent, nameVar, qualifiedMemberName)
			}

			resKey := "key"
			if model.InputType(model.NumberType).ConversionFrom(rangeExpr.Type()) != model.NoConversion {
				g.Fgenf(w, "%sfor %s in [{\"value\": i} for i in range(0, %.v)]:\n", g.Indent, g.rangeVariable, rangeExpr)
				resKey = "value"
			} else {
				g.Fgenf(w, "%sfor %s in [{\"key\": k, \"value\": v} for [k, v] in enumerate(%.v)]:\n",
					g.Indent, g.rangeVariable, rangeExpr)
			}

			resName := g.makeResourceName(name, fmt.Sprintf("%s['%s']", g.rangeVariable, resKey))
			g.Indented(func() {
				g.Fgenf(w, "%s%s.append(", g.Indent, nameVar)
				instantiate(resName)
				g.Fprint(w, ")\n")
			})
		}
	} else {
		g.Fgenf(w, "%s%s = ", g.Indent, nameVar)
		instantiate(g.makeResourceName(name, ""))
		g.Fprint(w, "\n")
	}

	g.genTrivia(w, r.Definition.Tokens.GetCloseBrace())
}

// genResource handles the generation of instantiations of resources.
func (g *generator) genResource(w io.Writer, r *pcl.Resource) {
	g.genResourceDeclaration(w, r, true)
}

func (g *generator) genReadResourceDeclaration(w io.Writer, r *pcl.ReadResource, needsDefinition bool) {
	qualifiedMemberName, diagnostics := g.readResourceTypeName(r)
	g.diagnostics = append(g.diagnostics, diagnostics...)

	optionsBag, temps := g.lowerResourceOptions(r.Options, r.Schema)
	name := r.LogicalName()
	nameVar := g.nodeName(r.Name())

	var idInput model.Expression
	stateInputs := slice.Prealloc[*model.Attribute](len(r.Inputs))
	for _, attr := range r.Inputs {
		if attr.Name == "id" {
			idInput = attr.Value
			continue
		}
		stateInputs = append(stateInputs, attr)
	}
	if idInput == nil {
		g.genNYI(w, "read resource missing id input")
		return
	}

	idValue, idTemps := g.lowerExpression(idInput, model.StringType)
	idInput = idValue
	temps = append(temps, idTemps...)

	if needsDefinition {
		g.genTrivia(w, r.Definition.Tokens.GetType(""))
		for _, l := range r.Definition.Tokens.Labels {
			g.genTrivia(w, l)
		}
		g.genTrivia(w, r.Definition.Tokens.GetOpenBrace())
	}

	inputDestTypes := map[string]model.Type{}
	if r.Schema != nil {
		for _, input := range stateInputs {
			destType, diagnostics := r.InputType.Traverse(hcl.TraverseAttr{Name: input.Name})
			g.diagnostics = append(g.diagnostics, diagnostics...)
			dt := destType.(model.Type)
			inputDestTypes[input.Name] = dt
			value, valueTemps := g.lowerExpression(input.Value, dt)
			temps = append(temps, valueTemps...)
			input.Value = value
		}
	}
	g.genTemps(w, temps)

	instantiate := func(resName string) {
		g.Fgenf(w, "%s.get(%s, %.v", qualifiedMemberName, resName, idInput)
		indenter := func(f func()) { f() }
		if len(stateInputs) > 1 {
			indenter = g.Indented
		}
		indenter(func() {
			for _, attr := range stateInputs {
				propertyName := InitParamName(attr.Name)
				prev := g.applyLambdaType
				if dt, ok := inputDestTypes[attr.Name]; ok {
					g.applyLambdaType = dt
				}
				if len(stateInputs) == 1 {
					g.Fgenf(w, ", %s=%.v", propertyName, attr.Value)
				} else {
					g.Fgenf(w, ",\n%s%s=%.v", g.Indent, propertyName, attr.Value)
				}
				g.applyLambdaType = prev
			}
			g.genResourceOptions(w, optionsBag, len(stateInputs) != 0, nil)
		})
		g.Fprint(w, ")")
	}

	if r.Options != nil && r.Options.Range != nil {
		rangeExpr := r.Options.Range
		prevRangeVariable := g.rangeVariable
		g.rangeVariable = nameVar + "_range"
		defer func() { g.rangeVariable = prevRangeVariable }()
		rangeType := r.Options.Range.Type()
		if model.ContainsOutputs(rangeType) {
			loweredRangeExpr, rangeExprTemps := g.lowerExpression(rangeExpr, rangeType)
			if model.InputType(model.BoolType).ConversionFrom(r.Options.Range.Type()) == model.SafeConversion {
				g.Fgenf(w, "%s%s = None\n", g.Indent, nameVar)
			} else {
				g.Fgenf(w, "%s%s: list[%s] = []\n", g.Indent, nameVar, qualifiedMemberName)
			}
			localFuncName := "read_" + PyName(r.LogicalName())
			g.Fgenf(w, "def %s(range_body):\n", localFuncName)
			g.Indented(func() {
				r.Options.Range = model.VariableReference(&model.Variable{
					Name:         "range_body",
					VariableType: model.ResolveOutputs(rangeExpr.Type()),
				})
				g.genReadResourceDeclaration(w, r, false)
				g.Fgen(w, "\n")
			})

			g.genTemps(w, rangeExprTemps)
			switch expr := loweredRangeExpr.(type) {
			case *model.FunctionCallExpression:
				if expr.Name == pcl.IntrinsicApply {
					applyArgs, applyLambda := pcl.ParseApplyCall(expr)
					if len(applyArgs) == 1 {
						g.Fgenf(w, "%v.apply(", applyArgs[0])
					} else {
						g.Fgen(w, "pulumi.Output.all(\n")
						g.Indented(func() {
							for i, arg := range applyArgs {
								argName := applyLambda.Signature.Parameters[i].Name
								g.Fgenf(w, "%s%s=%v", g.Indent, argName, arg)
								if i < len(applyArgs)-1 {
									g.Fgen(w, ",")
								}
								g.Fgen(w, "\n")
							}
						})
						g.Fgen(w, ").apply(")
					}
					rewrittenLambdaBody := rewriteApplyLambdaBody(applyLambda, "resolved_outputs")
					g.Fgenf(w, "lambda resolved_outputs: %s(%.v))\n", localFuncName, rewrittenLambdaBody)
					return
				}
				g.Fgenf(w, "%.20v.apply(%s)\n", loweredRangeExpr, localFuncName)
				return
			case *model.ForExpression:
				g.Fgenf(w, "pulumi.Output.all(%v).apply(lambda resolved_outputs: %s(resolved_outputs[0]))\n",
					rangeExpr, localFuncName)
				return
			case *model.TupleConsExpression:
				g.Fgen(w, "pulumi.Output.all(\n")
				g.Indented(func() {
					for i, item := range expr.Expressions {
						g.Fgenf(w, "%s%v", g.Indent, item)
						if i < len(expr.Expressions)-1 {
							g.Fgenf(w, ",")
						}
						g.Fgen(w, "\n")
					}
				})
				g.Fgenf(w, ").apply(%s)\n", localFuncName)
				return
			default:
				g.Fgenf(w, "%v.apply(%s)\n", rangeExpr, localFuncName)
				return
			}
		}

		if model.InputType(model.BoolType).ConversionFrom(r.Options.Range.Type()) == model.SafeConversion {
			if needsDefinition {
				g.Fgenf(w, "%s%s = None\n", g.Indent, nameVar)
			}
			g.Fgenf(w, "%sif %.v:\n", g.Indent, rangeExpr)
			g.Indented(func() {
				g.Fprintf(w, "%s%s = ", g.Indent, nameVar)
				instantiate(g.makeResourceName(name, ""))
				g.Fprint(w, "\n")
			})
		} else if _, isMap := pcl.UnwrapOption(rangeExpr.Type()).(*model.MapType); isMap {
			g.genMapRangedCollection(w, nameVar, qualifiedMemberName, name, rangeExpr, needsDefinition, nil, instantiate)
		} else {
			if needsDefinition {
				g.Fgenf(w, "%s%s: list[%s] = []\n", g.Indent, nameVar, qualifiedMemberName)
			}
			resKey := "key"
			if model.InputType(model.NumberType).ConversionFrom(rangeExpr.Type()) != model.NoConversion {
				g.Fgenf(w, "%sfor %s in [{\"value\": i} for i in range(0, %.v)]:\n", g.Indent, g.rangeVariable, rangeExpr)
				resKey = "value"
			} else {
				g.Fgenf(w, "%sfor %s in [{\"key\": k, \"value\": v} for [k, v] in enumerate(%.v)]:\n",
					g.Indent, g.rangeVariable, rangeExpr)
			}

			resName := g.makeResourceName(name, fmt.Sprintf("%s['%s']", g.rangeVariable, resKey))
			g.Indented(func() {
				g.Fgenf(w, "%s%s.append(", g.Indent, nameVar)
				instantiate(resName)
				g.Fprint(w, ")\n")
			})
		}
	} else {
		g.Fgenf(w, "%s%s = ", g.Indent, nameVar)
		instantiate(g.makeResourceName(name, ""))
		g.Fprint(w, "\n")
	}

	g.genTrivia(w, r.Definition.Tokens.GetCloseBrace())
}

func (g *generator) genReadResource(w io.Writer, r *pcl.ReadResource) {
	g.genReadResourceDeclaration(w, r, true)
}

// genComponent handles the generation of instantiations of non-builtin resources.
func (g *generator) genComponent(w io.Writer, r *pcl.Component) {
	// A component declared without a source has no class to instantiate; construct the SDK's base
	// ComponentResource with the type token that names it.
	if r.Program == nil {
		optionsBag, temps := g.lowerResourceOptions(r.Options, nil)
		// Lowering an input can introduce temporaries, which are statements in their own right; collect them all
		// so that they are emitted before the assignment that uses them rather than inside it.
		inputs := make([]*model.Attribute, len(r.Inputs))
		for i, attr := range r.Inputs {
			value, valueTemps := g.lowerExpression(attr.Value, attr.Value.Type())
			temps = append(temps, valueTemps...)
			inputs[i] = &model.Attribute{Name: attr.Name, Value: value}
		}
		g.genTemps(w, temps)

		g.Fgenf(w, "%s%s = pulumi.ComponentResource(%q, %s", g.Indent, g.nodeName(r.Name()), r.Token,
			g.makeResourceName(r.LogicalName(), ""))
		if len(inputs) > 0 {
			g.Fgen(w, ", {")
			for i, attr := range inputs {
				if i > 0 {
					g.Fgen(w, ", ")
				}
				g.Fgenf(w, "%q: %.v", attr.Name, attr.Value)
			}
			g.Fgen(w, "}")
		}
		g.genResourceOptions(w, optionsBag, len(inputs) != 0, nil)
		g.Fgen(w, ")\n")
		return
	}

	componentName := r.DeclarationName()
	optionsBag, temps := g.lowerResourceOptions(r.Options, nil)
	name := r.LogicalName()
	nameVar := g.nodeName(r.Name())

	g.genTrivia(w, r.Definition.Tokens.GetType(""))
	for _, l := range r.Definition.Tokens.Labels {
		g.genTrivia(w, l)
	}
	g.genTrivia(w, r.Definition.Tokens.GetOpenBrace())

	// collect here all the deferred output variables
	// these must be declared before the component instantiation
	componentInputs := slice.Prealloc[*model.Attribute](len(r.Inputs))
	componentDeferredOutputVariables := slice.Prealloc[*pcl.DeferredOutputVariable](len(r.Inputs))
	for _, attr := range r.Inputs {
		expr, deferredOutputs := pcl.ExtractDeferredOutputVariables(g.program, r, attr.Value)
		componentInputs = append(componentInputs, &model.Attribute{
			Name:  attr.Name,
			Value: expr,
		})

		// add the deferred outputs local to this component
		componentDeferredOutputVariables = append(componentDeferredOutputVariables, deferredOutputs...)
		// add the deferred outputs to the global list of the program
		// such that we can emit the resolution statement at the end
		// of the component declaration (from which the output is resolved)
		g.deferredOutputVariables = append(g.deferredOutputVariables, deferredOutputs...)
	}

	for _, input := range componentInputs {
		destType, diagnostics := r.InputType.Traverse(hcl.TraverseAttr{Name: input.Name})
		g.diagnostics = append(g.diagnostics, diagnostics...)
		value, valueTemps := g.lowerExpression(input.Value, destType.(model.Type))
		temps = append(temps, valueTemps...)
		input.Value = value
	}
	g.genTemps(w, temps)

	declareDeferredOutputVariables := func() {
		for _, output := range componentDeferredOutputVariables {
			g.Fgenf(w, "%s", g.Indent)
			g.Fgenf(w, "%s, resolve_%s = pulumi.deferred_output()\n",
				PyName(output.Name),
				PyName(output.Name))
		}
	}

	hasInputVariables := len(r.Program.ConfigVariables()) > 0
	instantiate := func(resName string) {
		if hasInputVariables {
			g.Fgenf(w, "%s(%s, {\n", componentName, resName)
		} else {
			g.Fgenf(w, "%s(%s", componentName, resName)
		}
		g.Indented(func() {
			for index, attr := range componentInputs {
				propertyName := attr.Name
				g.Fgenf(w, "%s'%s': %.v", g.Indent, propertyName, attr.Value)

				if index != len(r.Inputs)-1 {
					// add comma after each input when that property is not the last
					g.Fgen(w, ", ")
					if len(r.Inputs) > 1 {
						g.Fgen(w, "\n")
					}
				}
			}
			if hasInputVariables {
				g.Fgen(w, "}")
			}
			g.genResourceOptions(w, optionsBag, len(r.Inputs) != 0, nil)
		})

		g.Fgen(w, ")")
	}

	if r.Options != nil && r.Options.Range != nil {
		rangeExpr := r.Options.Range
		prevRangeVariable := g.rangeVariable
		g.rangeVariable = nameVar + "_range"
		defer func() { g.rangeVariable = prevRangeVariable }()
		if model.InputType(model.BoolType).ConversionFrom(r.Options.Range.Type()) == model.SafeConversion {
			g.Fgenf(w, "%s%s = None\n", g.Indent, nameVar)
			g.Fgenf(w, "%sif %.v:\n", g.Indent, rangeExpr)
			g.Indented(func() {
				declareDeferredOutputVariables()
				g.Fprintf(w, "%s%s = ", g.Indent, nameVar)
				instantiate(g.makeResourceName(name, ""))
				g.Fprint(w, "\n")
			})
		} else if _, isMap := pcl.UnwrapOption(rangeExpr.Type()).(*model.MapType); isMap {
			g.genMapRangedCollection(w, nameVar, componentName, name, rangeExpr, true,
				declareDeferredOutputVariables, instantiate)
		} else {
			g.Fgenf(w, "%s%s: list[%s] = []\n", g.Indent, nameVar, componentName)

			resKey := "key"
			if model.InputType(model.NumberType).ConversionFrom(rangeExpr.Type()) != model.NoConversion {
				g.Fgenf(w, "%sfor %s in [{\"value\": i} for i in range(0, %.v)]:\n", g.Indent, g.rangeVariable, rangeExpr)
				resKey = "value"
			} else {
				g.Fgenf(w, "%sfor %s in [{\"key\": k, \"value\": v} for [k, v] in enumerate(%.v)]:\n",
					g.Indent, g.rangeVariable, rangeExpr)
			}

			resName := g.makeResourceName(name, fmt.Sprintf("%s['%s']", g.rangeVariable, resKey))
			g.Indented(func() {
				declareDeferredOutputVariables()
				g.Fgenf(w, "%s%s.append(", g.Indent, nameVar)
				instantiate(resName)
				g.Fprint(w, ")\n")
			})
		}
	} else {
		declareDeferredOutputVariables()
		g.Fgenf(w, "%s%s = ", g.Indent, nameVar)
		instantiate(g.makeResourceName(name, ""))
		g.Fprint(w, "\n")
	}

	// resolve the deferred output variables from this component
	for _, output := range g.deferredOutputVariables {
		if output.SourceComponent.Name() == r.Name() {
			g.Fgenf(w, "%s", g.Indent)
			expr, temps := g.lowerExpression(output.Expr, output.Expr.Type())
			g.genTemps(w, temps)
			if _, ok := output.Expr.(*model.ScopeTraversalExpression); ok {
				g.Fgenf(w, "resolve_%s(%v)\n", PyName(output.Name), expr)
			} else {
				g.Fgenf(w, "resolve_%s(pulumi.Output.from_input(%v))\n", PyName(output.Name), expr)
			}
		}
	}

	g.genTrivia(w, r.Definition.Tokens.GetCloseBrace())
}

func (g *generator) genTemps(w io.Writer, temps []*quoteTemp) {
	for _, t := range temps {
		// TODO(pdg): trivia
		g.Fgenf(w, "%s%s = %.v\n", g.Indent, t.Name, t.Value)
	}
}

func configVariableNeedsInputAnnotation(v *pcl.ConfigVariable) bool {
	if v.DefaultValue == nil {
		return false
	}

	return model.ContainsOutputs(v.Type()) || model.ContainsPromises(v.Type()) ||
		model.ContainsOutputs(v.DefaultValue.Type()) || model.ContainsPromises(v.DefaultValue.Type())
}

func configVariableInputElementType(t model.Type) string {
	switch pcl.UnwrapOption(model.ResolveOutputs(t)) {
	case model.BoolType:
		return "bool"
	case model.IntType:
		return "int"
	case model.NumberType:
		return "float"
	case model.StringType:
		return "str"
	default:
		return "Any"
	}
}

func (g *generator) genConfigVariable(w io.Writer, v *pcl.ConfigVariable) {
	// TODO(pdg): trivia

	if !g.configCreated {
		g.Fprintf(w, "%sconfig = pulumi.Config()\n", g.Indent)
		g.configCreated = true
	}

	configType := model.ResolveOutputs(v.Type())

	getType := "_object"
	switch configType {
	case model.StringType:
		getType = ""
	case model.NumberType:
		getType = "_float"
	case model.IntType:
		getType = "_int"
	case model.BoolType:
		getType = "_bool"
	}

	getOrRequire := "get"
	if v.DefaultValue == nil {
		getOrRequire = "require"
	}
	if v.Secret {
		getOrRequire += "_secret"
	}

	var defaultValue model.Expression
	var temps []*quoteTemp
	if v.DefaultValue != nil {
		defaultValue, temps = g.lowerExpression(v.DefaultValue, v.DefaultValue.Type())
	}
	g.genTemps(w, temps)

	if v.Description != "" {
		for line := range strings.SplitSeq(v.Description, "\n") {
			g.Fgenf(w, "%s# %s\n", g.Indent, line)
		}
	}
	name := g.nodeName(v.Name())
	typeAnnotation := ""
	if configVariableNeedsInputAnnotation(v) {
		typeAnnotation = fmt.Sprintf(": pulumi.Input[%s] | None", configVariableInputElementType(v.Type()))
	}
	g.Fgenf(w, "%s%s%s = config.%s%s(\"%s\")\n",
		g.Indent, name, typeAnnotation, getOrRequire, getType, v.LogicalName())
	if defaultValue != nil {
		g.Fgenf(w, "%sif %s is None:\n", g.Indent, name)
		g.Indented(func() {
			g.Fgenf(w, "%s%s = %.v\n", g.Indent, name, defaultValue)
		})
	}
}

func (g *generator) genLocalVariable(w io.Writer, v *pcl.LocalVariable) {
	value, temps := g.lowerExpression(v.Definition.Value, v.Type())
	g.genTemps(w, temps)

	g.genTrivia(w, v.Definition.Tokens.Name)
	g.Fgenf(w, "%s%s = %.v\n", g.Indent, g.nodeName(v.Name()), value)
}

func (g *generator) genOutputVariable(w io.Writer, v *pcl.OutputVariable) {
	value, temps := g.lowerExpression(v.Value, v.Type())
	g.genTemps(w, temps)

	// TODO(pdg): trivia
	g.Fgenf(w, "%spulumi.export(\"%s\", %.v)\n", g.Indent, v.LogicalName(), value)
}

func (g *generator) genPulumi(w io.Writer, v *pcl.PulumiBlock) {
	if v.RequiredVersion != nil {
		value, temps := g.lowerExpression(v.RequiredVersion, v.Type())
		g.genTemps(w, temps)
		g.Fgenf(w, "%spulumi.require_pulumi_version(%v)\n", g.Indent, value)
	}
}

func (g *generator) genNYI(w io.Writer, reason string, vs ...any) {
	message := "not yet implemented: " + fmt.Sprintf(reason, vs...)
	g.diagnostics = append(g.diagnostics, &hcl.Diagnostic{
		Severity: hcl.DiagError,
		Summary:  message,
		Detail:   message,
	})
	g.Fgenf(w, "(lambda: raise Exception(%q))()", fmt.Sprintf(reason, vs...))
}
