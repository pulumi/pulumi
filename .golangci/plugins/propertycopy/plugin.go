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

// Package propertycopy detects property collection copies used only for iteration or length.
package propertycopy

import (
	"go/ast"
	"go/types"

	"github.com/golangci/plugin-module-register/register"
	"golang.org/x/tools/go/analysis"
)

func init() {
	register.Plugin("propertycopy", New)
}

func New(any) (register.LinterPlugin, error) {
	return &plugin{}, nil
}

type plugin struct{}

func (*plugin) BuildAnalyzers() ([]*analysis.Analyzer, error) {
	return []*analysis.Analyzer{Analyzer}, nil
}

func (*plugin) GetLoadMode() string {
	return register.LoadModeTypesInfo
}

// Analyzer reports avoidable copies of immutable property arrays and maps.
var Analyzer = &analysis.Analyzer{
	Name: "propertycopy",
	Doc:  "reports property.Array.AsSlice and property.Map.AsMap copies used only for iteration or length",
	Run:  run,
}

func run(pass *analysis.Pass) (any, error) {
	parents := map[ast.Node]ast.Node{}
	for _, file := range pass.Files {
		var stack []ast.Node
		ast.Inspect(file, func(n ast.Node) bool {
			if n == nil {
				stack = stack[:len(stack)-1]
				return false
			}
			if len(stack) > 0 {
				parents[n] = stack[len(stack)-1]
			}
			stack = append(stack, n)
			return true
		})
	}
	uses := map[types.Object][]*ast.Ident{}
	for id, obj := range pass.TypesInfo.Uses {
		uses[obj] = append(uses[obj], id)
	}
	for node := range parents {
		call, ok := node.(*ast.CallExpr)
		if !ok || !isCollectionCopy(pass, call) {
			continue
		}
		if readOnlyUse(pass, parents, call) {
			report(pass, call)
			continue
		}
		var id *ast.Ident
		switch parent := parents[call].(type) {
		case *ast.AssignStmt:
			if len(parent.Lhs) == 1 && len(parent.Rhs) == 1 {
				id, _ = parent.Lhs[0].(*ast.Ident)
			}
		case *ast.ValueSpec:
			if len(parent.Names) == 1 && len(parent.Values) == 1 {
				id = parent.Names[0]
			}
		}
		if id == nil {
			continue
		}
		// Only consider newly defined locals whose every use is a range or len.
		// Mutations, escapes, and reassignments may require the independent copy.
		obj := pass.TypesInfo.Defs[id]
		if obj == nil || obj.Parent() == pass.Pkg.Scope() || len(uses[obj]) == 0 {
			continue
		}
		onlyRead := true
		for _, use := range uses[obj] {
			if !readOnlyUse(pass, parents, use) {
				onlyRead = false
				break
			}
		}
		if onlyRead {
			report(pass, call)
		}
	}
	return nil, nil
}

func isCollectionCopy(pass *analysis.Pass, call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || len(call.Args) != 0 || (sel.Sel.Name != "AsSlice" && sel.Sel.Name != "AsMap") {
		return false
	}
	selection := pass.TypesInfo.Selections[sel]
	if selection == nil || selection.Kind() != types.MethodVal {
		return false
	}
	fn := selection.Obj().(*types.Func)
	if fn.Pkg() == nil || fn.Pkg().Path() != "github.com/pulumi/pulumi/sdk/v3/go/property" {
		return false
	}
	recv := fn.Type().(*types.Signature).Recv().Type()
	named, ok := recv.(*types.Named)
	return ok && ((named.Obj().Name() == "Array" && fn.Name() == "AsSlice") ||
		(named.Obj().Name() == "Map" && fn.Name() == "AsMap"))
}

func readOnlyUse(pass *analysis.Pass, parents map[ast.Node]ast.Node, node ast.Node) bool {
	for {
		parent, ok := parents[node].(*ast.ParenExpr)
		if !ok {
			break
		}
		node = parent
	}
	switch parent := parents[node].(type) {
	case *ast.RangeStmt:
		return parent.X == node
	case *ast.CallExpr:
		if len(parent.Args) != 1 || parent.Args[0] != node {
			return false
		}
		id, ok := parent.Fun.(*ast.Ident)
		return ok && pass.TypesInfo.Uses[id] == types.Universe.Lookup("len")
	default:
		return false
	}
}

func report(pass *analysis.Pass, call *ast.CallExpr) {
	method := call.Fun.(*ast.SelectorExpr).Sel.Name
	collection := "Array"
	if method == "AsMap" {
		collection = "Map"
	}
	pass.ReportRangef(call,
		"%s makes an unnecessary copy; keep the property.%s and use All() for iteration and Len() for length",
		method, collection)
}
