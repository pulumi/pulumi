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

package python

import (
	"fmt"
	"io"
	"strings"

	"github.com/pulumi/pulumi/pkg/v3/codegen"
	"github.com/pulumi/pulumi/pkg/v3/codegen/schema"
)

func (mod *modContext) hasInvokeInput(t *schema.ObjectType) bool {
	return t.InputShape != nil && !t.IsOverlay && codegen.PkgEquals(t.PackageReference, mod.pkg) &&
		mod.details(t).outputInvokeInput
}

// invokeInputRef qualifies a private input alias through its defining _inputs module.
func (mod *modContext) invokeInputRef(t *schema.ObjectType, dict bool) string {
	name := "_" + mod.unqualifiedObjectTypeName(t, true) + "Input"
	if dict {
		name += "Dict"
	}
	module := mod.tokenToModule(t.Token)
	switch module {
	case mod.mod:
		if !mod.typesFile {
			name = "_inputs." + name
		}
	case "":
		name = "_root_inputs." + name
	default:
		name = "_" + strings.ReplaceAll(module, "/", ".") + "._inputs." + name
	}
	return "'" + name + "'"
}

func (mod *modContext) genInitParams(w io.Writer, props []*schema.Property, opts typeStringOpts) {
	if len(props) > 0 {
		fmt.Fprint(w, ", *")
	}
	for _, prop := range props {
		t := prop.Type
		if prop.DefaultValue != nil {
			t = codegen.OptionalType(prop)
		}
		fmt.Fprintf(w, ",\n                 %s: %s", PyName(prop.Name), mod.propertyTypeString(prop, t, opts))
		if !prop.IsRequired() || prop.DefaultValue != nil {
			fmt.Fprint(w, " = None")
		}
	}
}

// genInvokeInput emits the two constructor signatures seen by type checkers and
// keeps the runtime class and its Pulumi property metadata unchanged.
func (mod *modContext) genInvokeInput(w io.Writer, obj *schema.ObjectType, name string) error {
	plain := typeStringOpts{input: true}
	wide := typeStringOpts{input: true, outputInvoke: true}
	alias := "_" + name + "Input"
	var declarations strings.Builder
	params := make([]string, 0, len(obj.Properties))
	original := make([]string, 0, len(obj.Properties))
	expanded := make([]string, 0, len(obj.Properties))
	fields := make([]string, len(obj.Properties))
	for i, prop := range obj.Properties {
		input, ok := obj.InputShape.Property(prop.Name)
		if !ok {
			return fmt.Errorf("missing input property %s.%s", obj.Token, prop.Name)
		}
		field := mod.propertyTypeString(prop, prop.Type, plain)
		inputField := mod.propertyTypeString(input, input.Type, wide)
		fields[i] = field
		if field == inputField {
			continue
		}
		v := "_" + name + "_" + PyName(prop.Name)
		fmt.Fprintf(&declarations, "    %s = TypeVar(%q, default=%q)\n", v, v, field)
		params = append(params, v)
		original = append(original, field)
		expanded = append(expanded, inputField)
		fields[i] = v
	}

	var runtime strings.Builder
	if err := mod.genType(&runtime, name, obj.Comment, obj.Properties, true, false); err != nil {
		return err
	}
	aliases := func(indent string) {
		fmt.Fprintf(w, "%s%s = %s\n", indent, alias, name)
		if typedDictEnabled(mod.inputTypes) {
			fmt.Fprintf(w, "%s%sDict = %sDict\n", indent, alias, name)
		}
		fmt.Fprintln(w)
	}
	if len(params) == 0 {
		fmt.Fprint(w, runtime.String())
		aliases("")
		return nil
	}

	fmt.Fprintln(w, "if TYPE_CHECKING:")
	fmt.Fprint(w, declarations.String())
	if typedDictEnabled(mod.inputTypes) {
		fmt.Fprintf(w, "\n    class %sDict(TypedDict):\n", alias)
		for _, prop := range obj.InputShape.Properties {
			ty := mod.propertyTypeString(prop, prop.Type, typeStringOpts{input: true, forDict: true, outputInvoke: true})
			fmt.Fprintf(w, "        %s: %s\n", PyName(prop.Name), ty)
		}
	}

	fmt.Fprintf(w, "\n    class %s(Generic[%s]):\n", name, strings.Join(params, ", "))
	for i, prop := range obj.Properties {
		fmt.Fprintf(w, "        %s: %s\n", PyName(prop.Name), fields[i])
	}
	emit := func(args []string, props []*schema.Property, opts typeStringOpts) {
		fmt.Fprintln(w, "\n        @overload")
		fmt.Fprintf(w, "        def __init__(__self__: %q", name+"["+strings.Join(args, ", ")+"]")
		mod.genInitParams(w, props, opts)
		fmt.Fprintln(w, ") -> None: ...")
	}
	emit(original, obj.Properties, plain)
	emit(expanded, obj.InputShape.Properties, wide)
	fmt.Fprintln(w, "\n        def __init__(__self__, **kwargs: _builtins.object) -> None: ...")
	fmt.Fprintf(w, "\n    %s = %s[%s]\n", alias, name, strings.Join(expanded, ", "))

	fmt.Fprintln(w, "else:")
	for line := range strings.Lines(runtime.String()) {
		if line != "\n" {
			fmt.Fprint(w, "    ")
		}
		fmt.Fprint(w, line)
	}
	aliases("    ")
	return nil
}
