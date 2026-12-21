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

package pcl

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	mapset "github.com/deckarep/golang-set/v2"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/pulumi/pulumi/pkg/v3/codegen/hcl2/model"
	syntax "github.com/pulumi/pulumi/pkg/v3/codegen/hcl2/syntax"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
)

// componentVariableType returns the type of the variable of which the value is a component.
// The type is derived from the outputs of the sub-program of the component into an ObjectType
func componentVariableType(program *Program) model.Type {
	properties := map[string]model.Type{}
	for _, node := range program.Nodes {
		switch node := node.(type) {
		case *OutputVariable:
			if node.Value == nil {
				continue
			}

			switch nodeType := node.Value.Type().(type) {
			case *model.OutputType:
				// if the output variable is already an Output<T>, keep it as is
				properties[node.LogicalName()] = nodeType
			default:
				// otherwise, wrap it as an output
				properties[node.LogicalName()] = model.NewOutputType(nodeType)
			}
		}
	}

	return model.NewObjectType(properties)
}

type componentScopes struct {
	root      *model.Scope
	withRange *model.Scope
	component *Component
}

func newComponentScopes(
	root *model.Scope,
	component *Component,
	rangeKeyType model.Type,
	rangeValueType model.Type,
) model.Scopes {
	scopes := &componentScopes{
		root:      root,
		withRange: root,
		component: component,
	}

	if rangeValueType != nil {
		properties := map[string]model.Type{
			"value": rangeValueType,
		}
		if rangeKeyType != nil {
			properties["key"] = rangeKeyType
		}

		scopes.withRange = root.Push(syntax.None)
		scopes.withRange.Define("range", &model.Variable{
			Name:         "range",
			VariableType: model.NewObjectType(properties),
		})
	}
	return scopes
}

func (s *componentScopes) GetScopesForBlock(block *hclsyntax.Block) (model.Scopes, hcl.Diagnostics) {
	return model.StaticScope(s.withRange), nil
}

func (s *componentScopes) GetScopeForAttribute(attr *hclsyntax.Attribute) (*model.Scope, hcl.Diagnostics) {
	return s.withRange, nil
}

type componentInput struct {
	key      string
	required bool
}

func componentInputs(program *Program) map[string]componentInput {
	inputs := map[string]componentInput{}
	for _, node := range program.ConfigVariables() {
		inputs[node.LogicalName()] = componentInput{
			required: node.DefaultValue == nil && !node.Nullable,
			key:      node.LogicalName(),
		}
	}
	return inputs
}

func contains(slice []string, item string) bool {
	set := make(map[string]struct{}, len(slice))
	for _, s := range slice {
		set[s] = struct{}{}
	}

	_, ok := set[item]
	return ok
}

// resolveDir returns the absolute path of dir with symlinks resolved, so that one directory reached by different paths
// compares equal.
func resolveDir(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}

// ComponentProgramBinderFromFileSystem returns the default component program binder which uses the file system
// to parse and bind PCL files into a program.
func ComponentProgramBinderFromFileSystem() ComponentProgramBinder {
	return func(args ComponentProgramBinderArgs) (*Program, hcl.Diagnostics, error) {
		var diagnostics hcl.Diagnostics
		binderDirPath := args.BinderDirPath
		componentSource := args.ComponentSource
		nodeRange := args.ComponentNodeRange
		loader := args.BinderLoader
		// bind the component here as if it was a new program
		// this becomes the DirPath for the new binder
		componentSourceDir := filepath.Join(binderDirPath, componentSource)

		resolvedBinderDir, err := resolveDir(binderDirPath)
		if err != nil {
			diagnostics = diagnostics.Append(errorf(nodeRange,
				"failed to resolve binder directory %s: %s", binderDirPath, err.Error()))
			return nil, diagnostics, nil
		}
		resolvedSourceDir, err := resolveDir(componentSourceDir)
		if err != nil {
			diagnostics = diagnostics.Append(errorf(nodeRange,
				"failed to resolve component directory %s: %s", componentSourceDir, err.Error()))
			return nil, diagnostics, nil
		}

		activeDirs := append(slices.Clone(args.activeDirs), resolvedBinderDir)
		if start := slices.Index(activeDirs, resolvedSourceDir); start != -1 {
			cycle := append(slices.Clone(activeDirs[start:]), resolvedSourceDir)
			diagnostics = diagnostics.Append(errorf(nodeRange,
				"component source forms a cycle: %s", strings.Join(cycle, " -> ")))
			return nil, diagnostics, nil
		}

		parser := syntax.NewParser()
		// Load all .pp files in the components' directory
		files, err := os.ReadDir(componentSourceDir)
		if err != nil {
			diagnostics = diagnostics.Append(errorf(nodeRange, "%s", err.Error()))
			return nil, diagnostics, nil
		}

		if len(files) == 0 {
			diagnostics = diagnostics.Append(errorf(nodeRange, "no files found"))
			return nil, diagnostics, nil
		}

		for _, file := range files {
			if file.IsDir() {
				continue
			}
			fileName := file.Name()
			path := filepath.Join(componentSourceDir, fileName)

			if filepath.Ext(fileName) == ".pp" {
				file, err := os.Open(path)
				if err != nil {
					diagnostics = diagnostics.Append(errorf(nodeRange, "%s", err.Error()))
					return nil, diagnostics, err
				}

				err = parser.ParseFile(file, fileName)
				contract.IgnoreClose(file)
				if err != nil {
					diagnostics = diagnostics.Append(errorf(nodeRange, "%s", err.Error()))
					return nil, diagnostics, err
				}

				diags := parser.Diagnostics
				if diags.HasErrors() {
					return nil, diagnostics, err
				}
			}
		}

		opts := []BindOption{
			DirPath(componentSourceDir),
			ComponentBinder(ComponentProgramBinderFromFileSystem()),
			Cache(args.PackageCache),
			func(options *bindOptions) { options.activeDirs = activeDirs },
		}

		if args.AllowMissingVariables {
			opts = append(opts, AllowMissingVariables)
		}
		if args.AllowMissingProperties {
			opts = append(opts, AllowMissingProperties)
		}
		if args.SkipResourceTypecheck {
			opts = append(opts, SkipResourceTypechecking)
		}
		if args.PreferOutputVersionedInvokes {
			opts = append(opts, PreferOutputVersionedInvokes)
		}
		if args.SkipInvokeTypecheck {
			opts = append(opts, SkipInvokeTypechecking)
		}
		if args.SkipRangeTypecheck {
			opts = append(opts, SkipRangeTypechecking)
		}

		componentProgram, programDiags, err := BindProgram(parser.Files, loader, opts...)

		includeSourceDirectoryInDiagnostics(programDiags, componentSourceDir)

		return componentProgram, programDiags, err
	}
}

// Replaces the Subject of the input diagnostics from just a file name to the full path of the component directory.
func includeSourceDirectoryInDiagnostics(diags hcl.Diagnostics, componentSourceDir string) {
	for _, diag := range diags {
		start := hcl.Pos{}
		end := hcl.Pos{}

		if diag.Subject != nil {
			start = diag.Subject.Start
			end = diag.Subject.End
			componentSourceDir = filepath.Join(componentSourceDir, diag.Subject.Filename)
		}

		diag.Subject = &hcl.Range{
			Filename: componentSourceDir,
			Start:    start,
			End:      end,
		}
	}
}

// bindSourcelessComponent binds a component declared without a source. Such a component has no inner program, so there
// is no schema to shape its inputs: every attribute other than the type token is taken as an input of its own type.
func (b *binder) bindSourcelessComponent(node *Component, block *model.Block) hcl.Diagnostics {
	var diagnostics hcl.Diagnostics

	node.VariableType = model.DynamicType

	inputProperties := map[string]model.Type{}
	var options *model.Block
	for _, item := range block.Body.Items {
		switch item := item.(type) {
		case *model.Attribute:
			switch item.Name {
			case LogicalNamePropertyKey:
				logicalName, lDiags := getStringAttrValue(item)
				if lDiags != nil {
					diagnostics = diagnostics.Append(lDiags)
				} else {
					node.logicalName = logicalName
				}
			case "token":
				token, tDiags := getStringAttrValue(item)
				if tDiags != nil {
					diagnostics = diagnostics.Append(tDiags)
				} else {
					node.Token = token
				}
			default:
				node.Inputs = append(node.Inputs, item)
			}
		case *model.Block:
			if item.Type != "options" {
				diagnostics = append(diagnostics, unsupportedBlock(item.Type, item.Syntax.TypeRange))
				continue
			}
			if options != nil {
				diagnostics = append(diagnostics, duplicateBlock(item.Type, item.Syntax.TypeRange))
				continue
			}
			options = item
		}
	}

	inputs, expandDiags := expandQuotedProperties(node.Inputs)
	diagnostics = append(diagnostics, expandDiags...)
	node.Inputs = inputs
	for _, input := range node.Inputs {
		inputProperties[input.Name] = input.Value.Type()
	}
	node.InputType = model.NewObjectType(inputProperties)

	if node.Token == "" {
		diagnostics = append(diagnostics, errorf(node.SyntaxNode().Range(),
			"a component declared without a source must set 'token' to the component's type token"))
	}

	if options != nil {
		resourceOptions, optionsDiags := bindResourceOptions(options)
		diagnostics = append(diagnostics, optionsDiags...)
		node.Options = resourceOptions
	}

	return diagnostics
}

func (b *binder) bindComponent(node *Component) hcl.Diagnostics {
	// When options { range = <expr> } is present
	// We create a new scope for binding the component.
	// This range expression is potentially a key/value object
	// So here we compute the types for the key and value property of that object
	var rangeKeyType, rangeValueType model.Type

	transformComponentType := func(variableType model.Type) model.Type {
		return variableType
	}

	for _, block := range node.syntax.Body.Blocks {
		if block.Type == "options" {
			if rng, hasRange := block.Body.Attributes["range"]; hasRange {
				expr, _ := model.BindExpression(rng.Expr, b.root, b.tokens, b.options.modelOptions()...)
				typ := model.ResolveOutputs(expr.Type())

				switch {
				case model.InputType(model.BoolType).ConversionFrom(typ) == model.SafeConversion:
					// if range expression has a boolean type
					// then variable type T of the component becomes Option<T>
					transformComponentType = func(variableType model.Type) model.Type {
						return model.NewOptionalType(variableType)
					}
				case model.InputType(model.NumberType).ConversionFrom(typ) == model.SafeConversion:
					// if the range expression has a numeric type
					// then value of the iteration is a number
					// and the variable type T of the component becomes List<T>
					rangeValueType = model.IntType
					transformComponentType = func(variableType model.Type) model.Type {
						return model.NewListType(variableType)
					}
				default:
					// for any other generic type iterations
					// we compute the range key and range value types
					strict := !b.options.skipRangeTypecheck
					rangeKeyType, rangeValueType, _ = model.GetCollectionTypes(typ, rng.Range(), strict)
					if rangeKeyType == model.StringType {
						// When iterating over a map or object, the variable type
						// becomes Map<T> indexed by string key.
						transformComponentType = func(variableType model.Type) model.Type {
							return model.NewMapType(variableType)
						}
					} else {
						// Otherwise the variable type T of the component becomes List<T>
						transformComponentType = func(variableType model.Type) model.Type {
							return model.NewListType(variableType)
						}
					}
				}
			}
		}
	}

	scopes := newComponentScopes(b.root, node, rangeKeyType, rangeValueType)

	block, diagnostics := model.BindBlock(node.syntax, scopes, b.tokens, b.options.modelOptions()...)
	node.Definition = block

	// A component declared without a source has no body to bind. It names an existing component resource by its
	// type token, so there is no inner program, no inputs and no directory on disk.
	if node.source == "" {
		return append(diagnostics, b.bindSourcelessComponent(node, block)...)
	}

	// check we can use components and load the program
	if b.options.dirPath == "" {
		diagnostics = diagnostics.Append(errorf(node.SyntaxNode().Range(),
			"components require the binder to have set a directory path"))
		return diagnostics
	}

	if b.options.componentProgramBinder == nil {
		diagnostics = diagnostics.Append(errorf(node.SyntaxNode().Range(),
			"components require the binder to have set the component program binder"))
		return diagnostics
	}

	componentDirPath := filepath.Join(b.options.dirPath, node.source)
	absoluteBinderPath, err := filepath.Abs(b.options.dirPath)
	if err != nil {
		diagnostics = diagnostics.Append(errorf(node.SyntaxNode().Range(),
			"failed to get absolute path for binder directory %s: %s", b.options.dirPath, err.Error()))
		return diagnostics
	}

	absoluteComponentPath, err := filepath.Abs(componentDirPath)
	if err != nil {
		diagnostics = diagnostics.Append(errorf(node.SyntaxNode().Range(),
			"failed to get absolute path for component directory %s: %s", componentDirPath, err.Error()))
		return diagnostics
	}

	if absoluteBinderPath == absoluteComponentPath {
		diagnostics = diagnostics.Append(errorf(node.SyntaxNode().Range(),
			"cannot bind component %s from the same directory as the parent program", node.Name()))
		return diagnostics
	}

	componentProgram, programDiags, err := b.options.componentProgramBinder(ComponentProgramBinderArgs{
		AllowMissingVariables:        b.options.allowMissingVariables,
		AllowMissingProperties:       b.options.allowMissingProperties,
		SkipResourceTypecheck:        b.options.skipResourceTypecheck,
		SkipInvokeTypecheck:          b.options.skipInvokeTypecheck,
		SkipRangeTypecheck:           b.options.skipRangeTypecheck,
		PreferOutputVersionedInvokes: b.options.preferOutputVersionedInvokes,
		BinderLoader:                 b.options.loader,
		BinderDirPath:                b.options.dirPath,
		PackageCache:                 b.options.packageCache,
		ComponentSource:              node.source,
		ComponentNodeRange:           node.SyntaxNode().Range(),
		activeDirs:                   b.options.activeDirs,
	})
	if err != nil {
		diagnostics = diagnostics.Append(errorf(node.SyntaxNode().Range(), "%s", err.Error()))
		node.VariableType = model.DynamicType
		return diagnostics
	}

	if programDiags.HasErrors() || componentProgram == nil {
		diagnostics = diagnostics.Append(errorf(node.SyntaxNode().Range(), "%s", programDiags.Error()))
		node.VariableType = model.DynamicType
		return diagnostics
	}

	node.Program = componentProgram

	inputProperties := map[string]model.Type{}
	for _, cv := range componentProgram.ConfigVariables() {
		inputProperties[cv.LogicalName()] = model.InputType(cv.Type())
	}
	node.InputType = model.NewObjectType(inputProperties)

	programVariableType := componentVariableType(componentProgram)
	node.VariableType = transformComponentType(programVariableType)
	node.dirPath = componentDirPath

	componentInputs := componentInputs(componentProgram)
	providedInputs := []string{}

	var options *model.Block
	for _, item := range block.Body.Items {
		switch item := item.(type) {
		case *model.Attribute:
			// logical name is a special attribute
			if item.Name == LogicalNamePropertyKey {
				logicalName, lDiags := getStringAttrValue(item)
				if lDiags != nil {
					diagnostics = diagnostics.Append(lDiags)
				} else {
					node.logicalName = logicalName
				}
				continue
			}
			// 'token' only names an existing component resource, which is what a component without a source
			// does; a component with a source declares one, so the two are mutually exclusive.
			if item.Name == "token" {
				diagnostics = append(diagnostics, errorf(item.Syntax.NameRange,
					"'token' may only be set on a component declared without a source"))
				continue
			}
			// all other attributes are part of the inputs
			node.Inputs = append(node.Inputs, item)
		case *model.Block:
			switch item.Type {
			case "options":
				if options != nil {
					diagnostics = append(diagnostics, duplicateBlock(item.Type, item.Syntax.TypeRange))
				} else {
					options = item
				}
			default:
				diagnostics = append(diagnostics, unsupportedBlock(item.Type, item.Syntax.TypeRange))
			}
		}
	}

	inputs, expandDiags := expandQuotedProperties(node.Inputs)
	diagnostics = append(diagnostics, expandDiags...)
	node.Inputs = inputs
	for _, input := range node.Inputs {
		if _, knownInput := componentInputs[input.Name]; !knownInput {
			diagnostics = append(diagnostics, unsupportedAttribute(input.Name, input.Syntax.NameRange))
			return diagnostics
		}
		providedInputs = append(providedInputs, input.Name)
	}

	if objectType, ok := node.InputType.(*model.ObjectType); ok {
		diag := func(d *hcl.Diagnostic) {
			if b.options.skipResourceTypecheck && d.Severity == hcl.DiagError {
				d.Severity = hcl.DiagWarning
			}
			diagnostics = append(diagnostics, d)
		}
		attrNames := mapset.NewSet[string]()
		for _, attr := range node.Inputs {
			attrNames.Add(attr.Name)

			if typ, ok := objectType.Properties[attr.Name]; ok {
				conversion := typ.ConversionFrom(attr.Value.Type())
				if !conversion.Exists() {
					attributeRange := attr.Value.SyntaxNode().Range()
					diag(&hcl.Diagnostic{
						Severity: hcl.DiagError,
						Subject:  &attributeRange,
						Detail: fmt.Sprintf("Cannot assign value %s to attribute of type %q for component %q",
							attr.Value.Type().Pretty().String(),
							typ.Pretty(),
							node.name),
					})
				}
			} else {
				diag(unsupportedAttribute(attr.Name, attr.Syntax.NameRange))
			}
		}
	}

	// check that all required inputs are actually set
	for inputKey, componentInput := range componentInputs {
		if componentInput.required && !contains(providedInputs, inputKey) {
			diagnostics = append(diagnostics, missingRequiredAttribute(inputKey, node.SyntaxNode().Range()))
		}
	}

	if options != nil {
		resourceOptions, optionsDiags := bindResourceOptions(options)
		diagnostics = append(diagnostics, optionsDiags...)
		node.Options = resourceOptions
	}

	return diagnostics
}
