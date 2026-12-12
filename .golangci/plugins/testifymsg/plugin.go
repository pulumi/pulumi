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

// Package testifymsg provides a golangci-lint module plugin that reports testify
// assertions whose message is a lone "%v" or "%s" format with one argument, such
// as require.FailNowf(t, "unexpected resource", "%v", urn). testify formats a
// single message argument with "%+v", so passing the argument alone, as in
// require.FailNow(t, "unexpected resource", urn), prints the same text. See
// .custom-gcl.yml for how the plugin is wired into the custom golangci-lint
// binary.
package testifymsg

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"strings"

	"github.com/golangci/plugin-module-register/register"
	"golang.org/x/tools/go/analysis"
)

func init() {
	register.Plugin("testifymsg", New)
}

func New(any) (register.LinterPlugin, error) {
	return &plugin{}, nil
}

type plugin struct{}

func (p *plugin) BuildAnalyzers() ([]*analysis.Analyzer, error) {
	return []*analysis.Analyzer{Analyzer}, nil
}

func (p *plugin) GetLoadMode() string {
	return register.LoadModeTypesInfo
}

// testifyPackages are the import paths whose functions and methods take a
// trailing testify message.
var testifyPackages = map[string]bool{
	"github.com/stretchr/testify/assert":  true,
	"github.com/stretchr/testify/require": true,
}

// Analyzer reports testify calls whose message is a lone "%v" or "%s" format
// with one argument that prints the same under "%+v".
var Analyzer = &analysis.Analyzer{
	Name: "testifymsg",
	Doc:  `reports testify messages that are a lone "%v" or "%s" format with one argument`,
	Run:  run,
}

func run(pass *analysis.Pass) (any, error) {
	for _, file := range pass.Files {
		ast.Inspect(file, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok {
				check(pass, call)
			}
			return true
		})
	}
	return nil, nil
}

func check(pass *analysis.Pass, call *ast.CallExpr) {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || call.Ellipsis.IsValid() {
		return
	}
	fn, ok := pass.TypesInfo.Uses[sel.Sel].(*types.Func)
	if !ok || fn.Pkg() == nil || !testifyPackages[fn.Pkg().Path()] {
		return
	}
	sig := fn.Type().(*types.Signature)
	msgIndex, formatted := messageIndex(sig)
	if msgIndex < 0 || len(call.Args) != msgIndex+2 {
		return
	}
	format, arg := call.Args[msgIndex], call.Args[msgIndex+1]
	if !isLoneVerb(pass, format) || !printsSameUnderPlusV(pass.TypesInfo.TypeOf(arg)) {
		return
	}

	name := fn.Name()
	edits := []analysis.TextEdit{{Pos: format.Pos(), End: arg.Pos()}}
	if formatted {
		name = strings.TrimSuffix(name, "f")
		if !hasPlainForm(fn, sig, name) {
			return
		}
		edits = append(edits, analysis.TextEdit{Pos: sel.Sel.Pos(), End: sel.Sel.End(), NewText: []byte(name)})
	}
	pass.Report(analysis.Diagnostic{
		Pos:     call.Pos(),
		End:     call.End(),
		Message: "a lone " + exprString(format) + " message is redundant; use " + name + " and pass the argument directly",
		SuggestedFixes: []analysis.SuggestedFix{{
			Message:   "Drop the format",
			TextEdits: edits,
		}},
	})
}

// messageIndex returns the index of the first message argument of a testify
// function and whether the function takes a format string (msg string, args
// ...any) rather than msgAndArgs ...any. It returns -1 if sig has no message.
func messageIndex(sig *types.Signature) (int, bool) {
	params := sig.Params()
	if !sig.Variadic() {
		return -1, false
	}
	last := params.At(params.Len() - 1).Name()
	switch {
	case last == "msgAndArgs":
		return params.Len() - 1, false
	case last == "args" && params.Len() >= 2 && params.At(params.Len()-2).Name() == "msg":
		return params.Len() - 2, true
	default:
		return -1, false
	}
}

// isLoneVerb reports whether expr is the constant string "%v" or "%s".
func isLoneVerb(pass *analysis.Pass, expr ast.Expr) bool {
	tv, ok := pass.TypesInfo.Types[expr]
	if !ok || tv.Value == nil || tv.Value.Kind() != constant.String {
		return false
	}
	s := constant.StringVal(tv.Value)
	return s == "%v" || s == "%s"
}

// printsSameUnderPlusV reports whether a value of type t prints the same text
// under "%v", "%s" and "%+v". fmt prints a value that is not a fmt.Formatter
// through its Error or String method under all three verbs, and a string kind
// as the string. A fmt.Formatter, such as an error from github.com/pkg/errors,
// can print more under "%+v". An interface-typed value can hold a Formatter, so
// interface types never qualify.
func printsSameUnderPlusV(t types.Type) bool {
	if t == nil || types.IsInterface(t) || isFormatter(t) {
		return false
	}
	if basic, ok := t.Underlying().(*types.Basic); ok && basic.Info()&types.IsString != 0 {
		return true
	}
	return types.Implements(t, errorType) || types.Implements(t, stringerType)
}

var (
	errorType    = types.Universe.Lookup("error").Type().Underlying().(*types.Interface)
	stringerType = types.NewInterfaceType([]*types.Func{
		types.NewFunc(token.NoPos, nil, "String", types.NewSignatureType(nil, nil, nil, nil,
			types.NewTuple(types.NewParam(token.NoPos, nil, "", types.Typ[types.String])), false)),
	}, nil).Complete()
)

// isFormatter reports whether the method set of t has the fmt.Formatter method
// Format(fmt.State, rune).
func isFormatter(t types.Type) bool {
	sel := types.NewMethodSet(t).Lookup(nil, "Format")
	if sel == nil {
		return false
	}
	sig := sel.Obj().Type().(*types.Signature)
	if sig.Params().Len() != 2 || sig.Results().Len() != 0 {
		return false
	}
	state, ok := sig.Params().At(0).Type().(*types.Named)
	return ok && state.Obj().Pkg() != nil && state.Obj().Pkg().Path() == "fmt" && state.Obj().Name() == "State" &&
		types.Identical(sig.Params().At(1).Type(), types.Typ[types.Rune])
}

// hasPlainForm reports whether the f-suffixed testify function fn has a
// counterpart called name that takes msgAndArgs in place of msg and args.
func hasPlainForm(fn *types.Func, sig *types.Signature, name string) bool {
	var plain types.Object
	if recv := sig.Recv(); recv != nil {
		plain, _, _ = types.LookupFieldOrMethod(recv.Type(), true, fn.Pkg(), name)
	} else {
		plain = fn.Pkg().Scope().Lookup(name)
	}
	plainFn, ok := plain.(*types.Func)
	if !ok {
		return false
	}
	index, formatted := messageIndex(plainFn.Type().(*types.Signature))
	msgIndex, _ := messageIndex(sig)
	return !formatted && index == msgIndex
}

func exprString(expr ast.Expr) string {
	if lit, ok := expr.(*ast.BasicLit); ok {
		return lit.Value
	}
	return "format"
}
