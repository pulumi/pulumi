// Copyright 2020, Pulumi Corporation.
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

package pcl_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/blang/semver"
	"github.com/pulumi/pulumi/pkg/v3/codegen/hcl2/model"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"

	"github.com/spf13/afero"

	"github.com/hashicorp/hcl/v2"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulumi/pulumi/pkg/v3/codegen/hcl2/syntax"
	"github.com/pulumi/pulumi/pkg/v3/codegen/pcl"
	"github.com/pulumi/pulumi/pkg/v3/codegen/schema"
	"github.com/pulumi/pulumi/pkg/v3/codegen/testing/test"
	"github.com/pulumi/pulumi/pkg/v3/codegen/testing/utils"
)

var testdataPath = filepath.Join("..", "testing", "test", "testdata")

func TestBindProgram(t *testing.T) {
	t.Parallel()

	testdata, err := os.ReadDir(testdataPath)
	require.NoError(t, err)

	bindOptions := map[string][]pcl.BindOption{}
	for _, r := range test.PulumiPulumiProgramTests {
		bindOptions[r.Directory+"-pp"] = r.BindOptions
	}

	for _, v := range testdata {
		if !v.IsDir() {
			continue
		}

		if v.Name() == "self-referencing-components-pp" {
			// skip this test as it is handled separately and is known to error out
			continue
		}

		folderPath := filepath.Join(testdataPath, v.Name())
		files, err := os.ReadDir(folderPath)
		require.NoError(t, err)
		for _, fileName := range files {
			fileName := fileName.Name()
			if filepath.Ext(fileName) != ".pp" {
				continue
			}

			t.Run(fileName, func(t *testing.T) {
				t.Parallel()

				path := filepath.Join(folderPath, fileName)
				contents, err := os.ReadFile(path)
				require.NoErrorf(t, err, "could not read %v", path)

				parser := syntax.NewParser()
				err = parser.ParseFile(bytes.NewReader(contents), fileName)
				require.NoErrorf(t, err, "could not read %v", path)
				require.False(t, parser.Diagnostics.HasErrors(), "failed to parse files")

				var bindError error
				var diags hcl.Diagnostics
				loader := schema.NewPluginLoader(utils.NewContext(testdataPath))
				absoluteFolderPath, err := filepath.Abs(folderPath)
				require.NoError(t, err)
				options := append(
					bindOptions[v.Name()],
					pcl.DirPath(absoluteFolderPath),
					pcl.ComponentBinder(pcl.ComponentProgramBinderFromFileSystem()))
				// PCL binder options are taken from program_driver.go
				program, diags, bindError := pcl.BindProgram(parser.Files, loader, options...)

				require.NoError(t, bindError)
				require.False(t, diags.HasErrors(), "failed to bind program %s: %v", v.Name(), diags)
				require.NotNil(t, program)
			})
		}
	}
}

func TestWritingProgramSource(t *testing.T) {
	t.Parallel()
	// STEP 1: Bind the program from {test-data}/components
	componentsDir := "components-pp"
	folderPath := filepath.Join(testdataPath, componentsDir)
	files, err := os.ReadDir(folderPath)
	require.NoError(t, err)
	parser := syntax.NewParser()
	for _, fileName := range files {
		fileName := fileName.Name()
		if filepath.Ext(fileName) != ".pp" {
			continue
		}

		path := filepath.Join(folderPath, fileName)
		contents, err := os.ReadFile(path)
		require.NoErrorf(t, err, "could not read %v", path)

		err = parser.ParseFile(bytes.NewReader(contents), fileName)
		require.NoErrorf(t, err, "could not read %v", path)
		require.False(t, parser.Diagnostics.HasErrors(), "failed to parse files")
	}

	var bindError error
	var diags hcl.Diagnostics
	absoluteProgramPath, err := filepath.Abs(folderPath)
	require.NoError(t, err)

	program, diags, bindError := pcl.BindProgram(parser.Files,
		schema.NewPluginLoader(utils.NewContext(testdataPath)),
		pcl.DirPath(absoluteProgramPath),
		pcl.ComponentBinder(pcl.ComponentProgramBinderFromFileSystem()))

	require.NoError(t, bindError)
	require.False(t, diags.HasErrors(), "failed to bind program: %v", diags)
	require.NotNil(t, program)

	// STEP 2: assert the resulting files
	fs := afero.NewMemMapFs()
	writingFilesError := program.WriteSource(fs)
	require.NoError(t, writingFilesError, "failed to write source files")

	// Assert main file exists
	mainFileExists, err := afero.Exists(fs, "/components.pp")
	require.NoError(t, err, "failed to get the main file")
	assert.True(t, mainFileExists, "main program file should exist at the root")

	// Assert directories "simpleComponent" and "exampleComponent" are present
	simpleComponentDirExists, err := afero.DirExists(fs, "/simpleComponent")
	require.NoError(t, err, "failed to get the simple component dir")
	assert.True(t, simpleComponentDirExists, "simple component dir exists")

	exampleComponentDirExists, err := afero.DirExists(fs, "/exampleComponent")
	require.NoError(t, err, "failed to get the example component dir")
	assert.True(t, exampleComponentDirExists, "example component dir exists")

	// Assert simpleComponent/main.pp and exampleComponent/main.pp exist
	simpleMainExists, err := afero.Exists(fs, "/simpleComponent/main.pp")
	require.NoError(t, err, "failed to get the main file of simple component")
	assert.True(t, simpleMainExists, "main program file of simple component should exist")

	exampleMainExists, err := afero.Exists(fs, "/exampleComponent/main.pp")
	require.NoError(t, err, "failed to get the main file of example component")
	assert.True(t, exampleMainExists, "main program file of example component should exist")
}

func TestConfigNodeTypedString(t *testing.T) {
	t.Parallel()
	source := "config cidrBlock string { }"
	program, diags, err := ParseAndBindProgram(t, source, "config.pp")
	require.NoError(t, err)
	contract.Ignore(diags)
	require.NotNil(t, program, "failed to parse and bind program")
	assert.Equal(t, len(program.Nodes), 1, "there is one node")
	config, ok := program.Nodes[0].(*pcl.ConfigVariable)
	assert.True(t, ok, "first node is a config variable")
	assert.Equal(t, config.Name(), "cidrBlock")
	assert.Equal(t, config.Type(), model.StringType, "the type is a string")
}

func TestConfigNodeTypedOptionalString(t *testing.T) {
	t.Parallel()
	source := "config cidrBlock string { default = null }"
	program, diags, err := ParseAndBindProgram(t, source, "config.pp")
	require.NoError(t, err)
	contract.Ignore(diags)
	require.NotNil(t, program, "failed to parse and bind program")
	assert.Equal(t, len(program.Nodes), 1, "there is one node")
	config, ok := program.Nodes[0].(*pcl.ConfigVariable)
	assert.True(t, ok, "first node is a config variable")
	assert.Equal(t, config.Name(), "cidrBlock")
	assert.True(t, model.IsOptionalType(config.Type()), "the type is optional")
	elementType := pcl.UnwrapOption(config.Type())
	assert.Equal(t, elementType, model.StringType, "element type is a string")
	assert.True(t, config.Nullable, "The config variable is nullable")
}

func TestConfigNodeTypedInt(t *testing.T) {
	t.Parallel()
	source := "config count int { }"
	program, diags, err := ParseAndBindProgram(t, source, "config.pp")
	require.NoError(t, err)
	contract.Ignore(diags)
	require.NotNil(t, program, "failed to parse and bind program")
	assert.Equal(t, len(program.Nodes), 1, "there is one node")
	config, ok := program.Nodes[0].(*pcl.ConfigVariable)
	assert.True(t, ok, "first node is a config variable")
	assert.Equal(t, config.Name(), "count")
	assert.Equal(t, config.Type(), model.IntType, "the type is a string")
}

func TestConfigNodeTypedStringList(t *testing.T) {
	t.Parallel()
	source := "config names \"list(string)\" { }"
	program, diags, err := ParseAndBindProgram(t, source, "config.pp")
	require.NoError(t, err)
	contract.Ignore(diags)
	require.NotNil(t, program, "failed to parse and bind program")
	assert.Equal(t, len(program.Nodes), 1, "there is one node")
	config, ok := program.Nodes[0].(*pcl.ConfigVariable)
	assert.True(t, ok, "first node is a config variable")
	assert.Equal(t, config.Name(), "names")
	listType, ok := config.Type().(*model.ListType)
	assert.True(t, ok, "the type of config is a list type")
	assert.Equal(t, listType.ElementType, model.StringType, "the element type is a string")
}

func TestConfigNodeTypedOptionalStringList(t *testing.T) {
	t.Parallel()
	source := `config names "list(optional(string))" { default = [null] }`
	program, diags, err := ParseAndBindProgram(t, source, "config.pp")
	require.NoError(t, err)
	assert.Empty(t, diags)
	require.NotNil(t, program, "failed to parse and bind program")
	assert.Equal(t, 1, len(program.Nodes), "there is one node")
	config, ok := program.Nodes[0].(*pcl.ConfigVariable)
	assert.True(t, ok, "first node is a config variable")
	assert.Equal(t, "names", config.Name())
	listType, ok := config.Type().(*model.ListType)
	assert.True(t, ok, "the type of config is a list type")
	assert.True(t, model.IsOptionalType(listType.ElementType), "the element type is optional")
}

func TestConfigNodeTypedIntList(t *testing.T) {
	t.Parallel()
	source := "config names \"list(int)\" { }"
	program, diags, err := ParseAndBindProgram(t, source, "config.pp")
	require.NoError(t, err)
	contract.Ignore(diags)
	require.NotNil(t, program, "failed to parse and bind program")
	assert.Equal(t, len(program.Nodes), 1, "there is one node")
	config, ok := program.Nodes[0].(*pcl.ConfigVariable)
	assert.True(t, ok, "first node is a config variable")
	assert.Equal(t, config.Name(), "names")
	listType, ok := config.Type().(*model.ListType)
	assert.True(t, ok, "the type of config is a list type")
	assert.Equal(t, listType.ElementType, model.IntType, "the element type is an int")
}

func TestConfigNodeTypedStringMap(t *testing.T) {
	t.Parallel()
	source := "config names \"map(string)\" { }"
	program, diags, err := ParseAndBindProgram(t, source, "config.pp")
	require.NoError(t, err)
	contract.Ignore(diags)
	require.NotNil(t, program, "failed to parse and bind program")
	assert.Equal(t, len(program.Nodes), 1, "there is one node")
	config, ok := program.Nodes[0].(*pcl.ConfigVariable)
	assert.True(t, ok, "first node is a config variable")
	assert.Equal(t, config.Name(), "names")
	mapType, ok := config.Type().(*model.MapType)
	assert.True(t, ok, "the type of config is a map type")
	assert.Equal(t, mapType.ElementType, model.StringType, "the element type is a string")
}

func TestConfigNodeTypedIntMap(t *testing.T) {
	t.Parallel()
	source := "config names \"map(int)\" { }"
	program, diags, err := ParseAndBindProgram(t, source, "config.pp")
	require.NoError(t, err)
	contract.Ignore(diags)
	require.NotNil(t, program, "failed to parse and bind program")
	assert.Equal(t, len(program.Nodes), 1, "there is one node")
	config, ok := program.Nodes[0].(*pcl.ConfigVariable)
	assert.True(t, ok, "first node is a config variable")
	assert.Equal(t, config.Name(), "names")
	mapType, ok := config.Type().(*model.MapType)
	assert.True(t, ok, "the type of config is a map type")
	assert.Equal(t, mapType.ElementType, model.IntType, "the element type is an int")
}

func TestConfigNodeTypedAnyMap(t *testing.T) {
	t.Parallel()
	source := "config names \"map(any)\" { }"
	program, diags, err := ParseAndBindProgram(t, source, "config.pp")
	require.NoError(t, err)
	contract.Ignore(diags)
	require.NotNil(t, program, "failed to parse and bind program")
	assert.Equal(t, len(program.Nodes), 1, "there is one node")
	config, ok := program.Nodes[0].(*pcl.ConfigVariable)
	assert.True(t, ok, "first node is a config variable")
	assert.Equal(t, config.Name(), "names")
	mapType, ok := config.Type().(*model.MapType)
	assert.True(t, ok, "the type of config is a map type")
	assert.Equal(t, mapType.ElementType, model.DynamicType, "the element type is a dynamic")
}

func TestConfigNodeSecret(t *testing.T) {
	t.Parallel()
	source := "config count int { secret = true }"
	program, diags, err := ParseAndBindProgram(t, source, "config.pp")
	require.NoError(t, err)
	contract.Ignore(diags)
	require.NotNil(t, program, "failed to parse and bind program")
	require.Len(t, program.Nodes, 1, "there is one node")
	config, ok := program.Nodes[0].(*pcl.ConfigVariable)
	require.True(t, ok, "first node is a config variable")
	assert.True(t, config.Secret, "the config variable is marked as secret")
	assert.Equal(t, model.NewOutputType(model.IntType), config.Type(), "the type is a secret output int")
}

func TestOutputsCanHaveSameNameAsOtherNodes(t *testing.T) {
	t.Parallel()
	// here we have an output with the same name as a config variable
	// this should bind and type-check just fine
	source := `
config cidrBlock string { }
output cidrBlock {
  value = cidrBlock
}
`
	program, diags, err := ParseAndBindProgram(t, source, "config.pp")
	require.NoError(t, err)
	assert.Empty(t, diags, "There are no diagnostics")
	require.NotNil(t, program)
}

func TestUsingDynamicConfigAsRange(t *testing.T) {
	t.Parallel()
	source := `
	config "endpointsServiceNames" {
	  description = "Information about the VPC endpoints to create."
	}

	config "vpcId" "int" {
		description = "The ID of the VPC"
	}

	resource "endpoint" "infra:index:Endpoint" {
	  options {
		range = endpointsServiceNames
	  }
	  vpcId             = vpcId
	  serviceName       = range.value.name
	  vpcEndpointType   = range.value.type
	  privateDnsEnabled = range.value.privateDns
	}
`

	program, diags, err := ParseAndBindProgram(t, source, "config.pp")
	require.NoError(t, err)
	assert.Empty(t, diags, "There are no diagnostics")
	require.NotNil(t, program)
}

func TestLengthFunctionCanBeUsedWithDynamic(t *testing.T) {
	t.Parallel()
	source := `
	config "data" "object({ lambda=object({ subnetIds=list(string) }) })" {
	}
    output "numberOfEndpoints" {
        value = length(data.lambda.subnetIds)
    }
`
	program, diags, err := ParseAndBindProgram(t, source, "config.pp")
	require.NoError(t, err)
	assert.Empty(t, diags, "There are no diagnostics")
	require.NotNil(t, program)
}

func TestBindingUnknownResourceWhenSkippingResourceTypeChecking(t *testing.T) {
	t.Parallel()
	source := `
resource provider "pulumi:providers:unknown" { }

resource main "unknown:index:main" {
    first = "hello"
    second = {
        foo = "bar"
    }
}

resource fromModule "unknown:eks:example" {
   options { range = 10 }
   associatedMain = main.id
   anotherValue = main.unknown
}

output "mainId" {
    value = main.id
}

output "values" {
    value = fromModule.values.first
}`

	lenientProgram, lenientDiags, lenientError := ParseAndBindProgram(t, source, "prog.pp", pcl.SkipResourceTypechecking)
	require.NoError(t, lenientError)
	assert.False(t, lenientDiags.HasErrors(), "There are no errors")
	require.NotNil(t, lenientProgram)

	strictProgram, _, strictError := ParseAndBindProgram(t, source, "program.pp")
	require.NotNil(t, strictError, "Binding fails in strict mode")
	assert.Nil(t, strictProgram)
}

func TestBindingReadProviderResourceFails(t *testing.T) {
	t.Parallel()

	source := `
read provider "pulumi:providers:random" {
	id = "provider-id"
}
`

	program, diags, err := ParseAndBindProgram(t, source, "program.pp")
	require.Nil(t, program)
	require.Error(t, err) //nolint:forbidigo // pre-existing
	require.True(t, diags.HasErrors())
	assert.Equal(t, "provider resources cannot be read: 'pulumi:providers:random'", diags[0].Summary)
}

func TestBindingUnknownResourceFromKnownSchemaWhenSkippingResourceTypeChecking(t *testing.T) {
	t.Parallel()
	// here the random package is available, but it doesn't have a resource called "Unknown"
	source := `
resource main "random:index:unknown" {
    first = "hello"
    second = {
        foo = "bar"
    }
}

output "mainId" {
    value = main.id
}`

	lenientProgram, lenientDiags, lenientError := ParseAndBindProgram(t, source, "prog.pp", pcl.SkipResourceTypechecking)
	require.NoError(t, lenientError)
	assert.False(t, lenientDiags.HasErrors(), "There are no errors")
	require.NotNil(t, lenientProgram)

	strictProgram, _, strictError := ParseAndBindProgram(t, source, "program.pp")
	require.NotNil(t, strictError, "Binding fails in strict mode")
	assert.Nil(t, strictProgram)
}

func TestBindingUnknownPropertyFromKnownResourceWhenSkippingResourceTypeChecking(t *testing.T) {
	t.Parallel()
	// here the resource declaration is correctly typed but the output `unknownId` references an unknown property
	// this program binds without errors
	source := `
resource randomPet "random:index/randomPet:RandomPet" {
  prefix = "doggo"
}

output "unknownId" {
    value = randomPet.unknownProperty
}

output "knownId" {
    value = randomPet.id
}
`

	lenientProgram, lenientDiags, lenientError := ParseAndBindProgram(t, source, "prog.pp", pcl.SkipResourceTypechecking)
	require.NoError(t, lenientError)
	assert.False(t, lenientDiags.HasErrors(), "There are no errors")
	require.NotNil(t, lenientProgram)

	for _, output := range lenientProgram.OutputVariables() {
		outputType := model.ResolveOutputs(output.Value.Type())
		if output.Name() == "unknownId" {
			assert.Equal(t, model.DynamicType, outputType)
		}

		if output.Name() == "knownId" {
			assert.Equal(t, model.IDType, outputType)
		}
	}

	strictProgram, _, strictError := ParseAndBindProgram(t, source, "program.pp")
	require.NotNil(t, strictError, "Binding fails in strict mode")
	assert.Nil(t, strictProgram)
}

func TestAssigningWrongTypeToResourcePropertyWhenSkippingResourceTypeChecking(t *testing.T) {
	t.Parallel()

	// here the RandomPet resource expects the prefix property to be of type string
	// but we assigned to a boolean. It should still bind when using pcl.SkipResourceTypechecking
	source := `
config data "list(string)" {}
resource randomPet "random:index/randomPet:RandomPet" {
  prefix = data
}`

	lenientProgram, lenientDiags, lenientError := ParseAndBindProgram(t, source, "prog.pp", pcl.SkipResourceTypechecking)
	require.NoError(t, lenientError)
	assert.False(t, lenientDiags.HasErrors(), "There are no errors")
	require.NotNil(t, lenientProgram)

	strictProgram, _, strictError := ParseAndBindProgram(t, source, "program.pp")
	require.NotNil(t, strictError, "Binding fails in strict mode")
	assert.Nil(t, strictProgram)
}

func TestAssigningUnknownPropertyFromKnownResourceWhenSkippingResourceTypeChecking(t *testing.T) {
	t.Parallel()
	// here the resource declaration is assigning an unknown property "unknown" which is not part
	// of the RandomPet inputs.
	source := `
resource randomPet "random:index/randomPet:RandomPet" {
  unknown = "doggo"
}

output "mainId" {
    value = randomPet.unknownProperty
}`

	lenientProgram, lenientDiags, lenientError := ParseAndBindProgram(t, source, "prog.pp", pcl.SkipResourceTypechecking)
	require.NoError(t, lenientError)
	assert.False(t, lenientDiags.HasErrors(), "There are no errors")
	require.NotNil(t, lenientProgram)

	strictProgram, _, strictError := ParseAndBindProgram(t, source, "program.pp")
	require.NotNil(t, strictError, "Binding fails in strict mode")
	assert.Nil(t, strictProgram)
}

func TestTraversalOfOptionalObject(t *testing.T) {
	t.Parallel()
	// foo : Option<{ bar: string }>
	// assert that foo.bar : Option<string>
	source := `
	config "foo" "object({ bar=string })" {
      default = null
      description = "Foo is an optional object because the default is null"
	}

    output "fooBar" {
        value = foo.bar
    }
`

	// first assert that binding the program works
	program, diags, err := ParseAndBindProgram(t, source, "program.pp")
	require.NoError(t, err)
	assert.Empty(t, diags, "There are no diagnostics")
	require.NotNil(t, program)

	// get the output variable
	outputVars := program.OutputVariables()
	require.Len(t, outputVars, 1, "There is only one output variable")
	fooBar := outputVars[0]
	fooBarType := fooBar.Value.Type()
	assert.True(t, model.IsOptionalType(fooBarType))
	unwrappedType := pcl.UnwrapOption(fooBarType)
	assert.Equal(t, model.StringType, unwrappedType)
}

func TestBindingInvalidRangeTypeWhenSkippingRangeTypechecking(t *testing.T) {
	t.Parallel()
	// here the range function expects a number but we pass a boolean
	source := `
config "inputRange" "string" { }

data = [for x in inputRange : x]

resource randomPet "random:index/randomPet:RandomPet" {
	options { range = inputRange }
}
`
	// usually a string is not a valid range type
	// but when skipping range typechecking it should still bind
	lenientProgram, lenientDiags, lenientError := ParseAndBindProgram(t, source, "prog.pp", pcl.SkipRangeTypechecking)
	require.NoError(t, lenientError)
	assert.False(t, lenientDiags.HasErrors(), "There are no errors")
	require.NotNil(t, lenientProgram)

	strictProgram, diags, strictError := ParseAndBindProgram(t, source, "program.pp")
	require.NotNil(t, strictError, "Binding fails in strict mode")
	require.Len(t, diags, 2, "There are two diagnostics")
	assert.Nil(t, strictProgram)
}

func TestTransitivePackageReferencesAreLoadedFromTopLevelResourceDefinition(t *testing.T) {
	t.Parallel()
	// when binding a resource from a package that has a transitive dependency
	// then that transitive dependency is part of the program package references.
	// for example when binding a resource from the remoteref package and that resource uses types
	// from the goalias package then both packages are part of the program package references
	source := `resource "example" "remoteref:index:Root" { }`

	program, diags, err := ParseAndBindProgram(t, source, "program.pp", pcl.NonStrictBindOptions()...)
	require.NoError(t, err)
	assert.False(t, diags.HasErrors(), "There are no error diagnostics")
	require.NotNil(t, program)
	require.Len(t, program.PackageReferences(), 2, "There are two package references")

	packageRefExists := func(pkg string) bool {
		for _, ref := range program.PackageReferences() {
			if ref.Name() == pkg {
				return true
			}
		}

		return false
	}

	assert.True(t, packageRefExists("remoteref"), "The program has a reference to the remoteref package")
	assert.True(t, packageRefExists("goalias"), "The program has a reference to the goalias package")
}

func TestAllowMissingVariablesShouldNotErrorOnUnboundVariableReferences(t *testing.T) {
	t.Parallel()
	source := `
resource randomPet "random:index/randomPet:RandomPet" {
	options { parent = parentComponentVariable }
}`

	program, diags, err := ParseAndBindProgram(t, source, "program.pp", pcl.AllowMissingVariables)
	require.NoError(t, err)
	assert.False(t, diags.HasErrors(), "There are no error diagnostics")
	require.NotNil(t, program)
}

func TestBindingComponentFailsWhenReferencingParentAsSource(t *testing.T) {
	t.Parallel()
	source := `component example "." {}`
	program, diags, err := ParseAndBindProgram(t, source, "program.pp",
		pcl.DirPath("."),
		pcl.AllowMissingVariables,
		pcl.ComponentBinder(pcl.ComponentProgramBinderFromFileSystem()))

	require.Nil(t, program)
	require.NotNil(t, err)
	require.True(t, diags.HasErrors(), "There are error diagnostics")
	require.Contains(t, diags.Error(), "cannot bind component example from the same directory as the parent program")
}

func TestBindDirectoryComponentSources(t *testing.T) {
	t.Parallel()

	const cycle = "component source forms a cycle: "

	tests := []struct {
		name     string
		files    map[string]string
		symlinks map[string]string // link path to target, both relative to the program directory
		// The directories in the expected cycle, relative to the program directory. Empty if binding succeeds.
		cycle []string
	}{
		{
			name: "two directory cycle",
			files: map[string]string{
				"main.pp":     `component x "./sub" {}`,
				"sub/main.pp": `component y ".." {}`,
			},
			cycle: []string{".", "sub", "."},
		},
		{
			name: "reference to a component in a cycle",
			files: map[string]string{
				"main.pp": `component x "./sub" {}`,
				"sub/main.pp": `component y ".." {}
output o { value = y.missing }`,
			},
			cycle: []string{".", "sub", "."},
		},
		{
			name: "cycle that excludes the root",
			files: map[string]string{
				"main.pp":   `component x "./a" {}`,
				"a/main.pp": `component y "../b" {}`,
				"b/main.pp": `component z "../a" {}`,
			},
			cycle: []string{"a", "b", "a"},
		},
		{
			name:     "cycle through a symlink",
			files:    map[string]string{"main.pp": `component x "./loop" {}`},
			symlinks: map[string]string{"loop": "."},
			cycle:    []string{".", "."},
		},
		{
			name: "diamond",
			files: map[string]string{
				"main.pp": `component x "./a" {}
component y "./b" {}`,
				"a/main.pp":      `component s "../shared" {}`,
				"b/main.pp":      `component s "../shared" {}`,
				"shared/main.pp": `output o { value = "hi" }`,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir, err := filepath.EvalSymlinks(t.TempDir())
			require.NoError(t, err)
			for name, content := range tt.files {
				path := filepath.Join(dir, name)
				require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
				require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
			}
			for link, target := range tt.symlinks {
				require.NoError(t, os.Symlink(filepath.Join(dir, target), filepath.Join(dir, link)))
			}

			program, diags, err := pcl.BindDirectory(dir, schema.NewPluginLoader(utils.NewContext(testdataPath)))
			require.NoError(t, err)

			if len(tt.cycle) == 0 {
				require.Empty(t, diags)
				require.NotNil(t, program)
				return
			}
			require.Nil(t, program)
			dirs := make([]string, len(tt.cycle))
			for i, d := range tt.cycle {
				dirs[i] = filepath.Join(dir, d)
			}
			require.ErrorContains(t, diags, cycle+strings.Join(dirs, " -> "))
		})
	}
}

// A ComponentProgramBinder does not have to read from disk, so the binder must not require that directories exist.
func TestBindComponentInMemory(t *testing.T) {
	t.Parallel()

	component, diags, err := ParseAndBindProgram(t, `output o { value = "hi" }`, "main.pp")
	require.NoError(t, err)
	require.Empty(t, diags)

	program, diags, err := ParseAndBindProgram(t, `component x "./does-not-exist" {}`, "main.pp",
		pcl.DirPath("/also-does-not-exist"),
		pcl.ComponentBinder(func(pcl.ComponentProgramBinderArgs) (*pcl.Program, hcl.Diagnostics, error) {
			return component, nil, nil
		}))
	require.NoError(t, err)
	require.Empty(t, diags)
	require.NotNil(t, program)
}

func TestParsingPackageDescriptorsWorks(t *testing.T) {
	t.Parallel()
	source := `
// basic package
package "aws" { }

// package with version
package "azure" { baseProviderVersion = "1.2.3" }

// parameterized package
package "random" {
	baseProviderName = "terraform-provider"
	baseProviderVersion = "0.1.0"
    baseProviderDownloadUrl = "https://example.com/terraform-provider.zip"
    parameterization {
 		name = "random"
        version = "4.5.6"
        value = "SGVsbG8=" // base64 encoded "Hello"
    }
}

// Unlabeled package with all fields specified
package {
	baseProviderName = "gcp"
	baseProviderVersion = "2.3.4"
}
`
	parser := syntax.NewParser()
	err := parser.ParseFile(bytes.NewReader([]byte(source)), "program.pp")
	require.NoError(t, err)
	packageDescriptors, diags := pcl.ReadPackageDescriptors(parser.Files[0])
	require.False(t, diags.HasErrors(), "There are no error diagnostics")
	require.Len(t, diags, 3, "There are three warning diagnostics")
	for _, diag := range diags {
		require.Equal(t, hcl.DiagWarning, diag.Severity)
		require.Equal(t, "package block label is deprecated", diag.Summary)
	}

	require.Len(t, packageDescriptors, 4, "There are four package descriptors")

	require.Equal(t, "aws", packageDescriptors["aws"].Name)
	require.Nil(t, packageDescriptors["aws"].Version)
	require.Equal(t, "", packageDescriptors["aws"].DownloadURL)
	require.Nil(t, packageDescriptors["aws"].Parameterization)

	require.Equal(t, "azure", packageDescriptors["azure"].Name)
	require.Equal(t, "1.2.3", packageDescriptors["azure"].Version.String())

	assert.Equal(t, "terraform-provider", packageDescriptors["random"].Name)
	assert.Equal(t, "0.1.0", packageDescriptors["random"].Version.String())
	assert.Equal(t, "https://example.com/terraform-provider.zip", packageDescriptors["random"].DownloadURL)
	require.NotNil(t, packageDescriptors["random"].Parameterization)
	assert.Equal(t, "random", packageDescriptors["random"].Parameterization.Name)
	assert.Equal(t, "4.5.6", packageDescriptors["random"].Parameterization.Version.String())
	base64Value := base64.StdEncoding.EncodeToString(packageDescriptors["random"].Parameterization.Value)
	assert.Equal(t, "SGVsbG8=", base64Value)

	require.Equal(t, "gcp", packageDescriptors["gcp"].Name)
	require.Equal(t, "2.3.4", packageDescriptors["gcp"].Version.String())
}

func TestReadAllPackageDescriptorsAllowsIdenticalDuplicates(t *testing.T) {
	t.Parallel()

	// The same package block in two files (e.g. main.pp and a per-package .pp file) should be
	// silently deduplicated rather than causing an error.
	sharedPackage := `
package {
	baseProviderName = "parameterized"
	baseProviderVersion = "1.2.3"
	parameterization {
		name = "subpackage"
		version = "2.0.0"
		value = "SGVsbG8=" // base64 encoded "Hello"
	}
}
`
	parser := syntax.NewParser()
	require.NoError(t, parser.ParseFile(bytes.NewReader(
		[]byte(sharedPackage+`resource r "subpackage:index:Foo" {}`)), "main.pp"))
	require.NoError(t, parser.ParseFile(bytes.NewReader(
		[]byte(sharedPackage)), "subpackage.pp"))

	descriptors, diags := pcl.ReadAllPackageDescriptors(parser.Files)
	assert.False(t, diags.HasErrors(), "identical duplicate package blocks should not produce errors: %v", diags)
	require.Len(t, descriptors, 1)
	require.NotNil(t, descriptors["subpackage"])
}

func TestReadAllPackageDescriptorsErrorsOnConflictingDuplicates(t *testing.T) {
	t.Parallel()

	pkg1 := `
package {
	baseProviderName = "parameterized"
	baseProviderVersion = "1.2.3"
	parameterization {
		name = "subpackage"
		version = "2.0.0"
		value = "SGVsbG8=" // base64 encoded "Hello"
	}
}
`
	pkg2 := `
package {
	baseProviderName = "parameterized"
	baseProviderVersion = "1.2.3"
	parameterization {
		name = "subpackage"
		version = "3.0.0"
		value = "SGVsbG8="
	}
}
`
	parser := syntax.NewParser()
	require.NoError(t, parser.ParseFile(bytes.NewReader([]byte(pkg1)), "main.pp"))
	require.NoError(t, parser.ParseFile(bytes.NewReader([]byte(pkg2)), "subpackage.pp"))

	_, diags := pcl.ReadAllPackageDescriptors(parser.Files)
	assert.True(t, diags.HasErrors(), "conflicting package blocks should produce an error")
	hasConflictError := false
	for _, d := range diags {
		if d.Severity == hcl.DiagError && d.Summary == `package "subpackage" was already defined with different parameters` {
			hasConflictError = true
			break
		}
	}
	assert.True(t, hasConflictError, "expected a conflict error diagnostic")
}

func TestBindingConditionalResourcesDoesNotProduceDiagnostics(t *testing.T) {
	t.Parallel()
	source := `
config "createVpc" "bool" { default = false }
config "subnets" "list(string)" { default = [] }
config "prefixes" "list(string)" { default = [] }

lenPublicSubnets = invoke("std:index:max", {
  input = [
    length(subnets),
    length(prefixes)
  ]
})

resource "defaultVpc" "infra:index:Vpc" {
  options { range = createVpc ? lenPublicSubnets.result : 0 }
  cidrBlock = "10.0.0.1/16"
}
`
	program, diags, err := ParseAndBindProgram(t, source, "program.pp", pcl.NonStrictBindOptions()...)
	require.NoError(t, err)
	assert.Empty(t, diags, "There are no error or warning diagnostics")
	require.NotNil(t, program)
}

func TestBindingElementFunctionWithSplatExpression(t *testing.T) {
	t.Parallel()
	source := `
config "randomPrefixes" "list(object({ prefix: string }))" {
	default = []
}

resource "randomPet" "random:index/randomPet:RandomPet" {
	options { range = length(randomPrefixes) }
	prefix = element(randomPrefixes[*].prefix, range.value)
}
`
	// binding in strict mode
	program, diags, err := ParseAndBindProgram(t, source, "program.pp")
	require.NoError(t, err)
	assert.Empty(t, diags, "There are no error or warning diagnostics")
	require.NotNil(t, program)

	// binding in non-strict mode
	program, diags, err = ParseAndBindProgram(t, source, "program.pp", pcl.NonStrictBindOptions()...)
	require.NoError(t, err)
	assert.Empty(t, diags, "There are no error or warning diagnostics")
	require.NotNil(t, program)
}

func TestBindingElementFunctionWithOutputSplatExpression(t *testing.T) {
	t.Parallel()
	source := `
azs = invoke("infra:index:getZones", {})

resource "randomPet" "random:index/randomPet:RandomPet" {
	options { range = length(azs.filters) }
	prefix = element(azs.filters[*].name, range.value)
}
`
	program, diags, err := ParseAndBindProgram(t, source, "program.pp", pcl.PreferOutputVersionedInvokes)
	require.NoError(t, err)
	assert.Empty(t, diags, "There are no error or warning diagnostics")
	require.NotNil(t, program)
}

// Tests that valid applications of the `call` intrinsic with simple receivers bind with no errors or diagnostics.
func TestCallValidSimpleReceiver(t *testing.T) {
	t.Parallel()

	// Arrange.
	source := `
resource "c" "component:index:Callable" {
	value = "bar"
}

cRes1 = call(c, "identity", {})
cRes2 = call(c, "prefixed", { prefix = "foo-" })
`

	// Act.
	program, diags, err := ParseAndBindProgram(t, source, "program.pp")

	// Assert.
	require.NoError(t, err)
	require.Empty(t, diags, "There are no error or warning diagnostics")
	require.NotNil(t, program)
}

// Tests that valid applications of the `call` intrinsic with complex receivers (e.g. compound expressions that
// eventually result in resources) bind with no errors or diagnostics.
func TestCallValidComplexReceiver(t *testing.T) {
	t.Parallel()

	// Arrange.
	source := `
resource "c" "component:index:Callable" {
	value = "bar"
}

x = { c = c }

cRes1 = call(x.c, "identity", {})
cRes2 = call(x.c, "prefixed", { prefix = "foo-" })

resource "cs" "component:index:Callable" {
	options { range = 2 }
	value = "quux"
}

csRes1 = call(cs[0], "identity", {})
csRes2 = call(cs[1], "prefixed", { prefix = "baz-" })
`

	// Act.
	program, diags, err := ParseAndBindProgram(t, source, "program.pp")

	// Assert.
	require.NoError(t, err)
	require.Empty(t, diags, "There are no error or warning diagnostics")
	require.NotNil(t, program)
}

// Tests that applications of the `call` intrinsic with no arguments fail to bind with appropriate diagnostics.
func TestCallNoArguments(t *testing.T) {
	t.Parallel()

	// Arrange.
	source := `
resource "c" "component:index:Callable" {
	value = "bar"
}

cRes1 = call()
`

	// Act.
	program, diags, err := ParseAndBindProgram(t, source, "program.pp")

	// Assert.
	require.ErrorContains(t, err, "call must be passed a receiver, method name, and arguments")
	require.Len(t, diags, 4)
	require.Contains(t, diags[0].Summary, "call must be passed a receiver")
	require.Contains(t, diags[1].Summary, "missing required parameter 'self'")
	require.Contains(t, diags[2].Summary, "missing required parameter 'method'")
	require.Contains(t, diags[3].Summary, "missing required parameter 'args'")
	require.Nil(t, program)
}

// Tests that applications of the `call` intrinsic with a receiver but no method name or arguments fail to bind with
// appropriate diagnostics.
func TestCallNoMethodNameOrMethodArguments(t *testing.T) {
	t.Parallel()

	// Arrange.
	source := `
resource "c" "component:index:Callable" {
	value = "bar"
}

cRes1 = call(c)
`

	// Act.
	program, diags, err := ParseAndBindProgram(t, source, "program.pp")

	// Assert.
	require.ErrorContains(t, err, "call must be passed a receiver, method name, and arguments")
	require.Len(t, diags, 3)
	require.Contains(t, diags[0].Summary, "call must be passed a receiver")
	require.Contains(t, diags[1].Summary, "missing required parameter 'method'")
	require.Contains(t, diags[2].Summary, "missing required parameter 'args'")
	require.Nil(t, program)
}

// Tests that applications of the `call` intrinsic with a receiver and method name but no arguments fail to bind with
// appropriate diagnostics.
func TestCallNoMethodArguments(t *testing.T) {
	t.Parallel()

	// Arrange.
	source := `
resource "c" "component:index:Callable" {
	value = "bar"
}

cRes1 = call(c, "identity")
`

	// Act.
	program, diags, err := ParseAndBindProgram(t, source, "program.pp")

	// Assert.
	require.ErrorContains(t, err, "call must be passed a receiver, method name, and arguments")
	require.Len(t, diags, 2)
	require.Contains(t, diags[0].Summary, "call must be passed a receiver")
	require.Contains(t, diags[1].Summary, "missing required parameter 'args'")
	require.Nil(t, program)
}

// Tests that applications of the `call` intrinsic with an invalid receiver fail to bind with appropriate diagnostics.
func TestCallInvalidReceiver(t *testing.T) {
	t.Parallel()

	// Arrange.
	source := `
resource "cs" "component:index:Callable" {
	options { range = 2 }
	value = "bar"
}

cRes1 = call(cs[*], "identity", {})
`

	// Act.
	program, diags, err := ParseAndBindProgram(t, source, "program.pp")

	// Assert.
	require.ErrorContains(t, err, "call's receiver must be a single resource")
	require.Len(t, diags, 1)
	require.Contains(t, diags[0].Summary, "call's receiver must be a single resource")
	require.Nil(t, program)
}

// Tests that applications of the `call` intrinsic with an invalid method name fail to bind with appropriate
// diagnostics.
func TestCallInvalidMethod(t *testing.T) {
	t.Parallel()

	// Arrange.
	source := `
m = "identity"

resource "c" "component:index:Callable" {
	value = "bar"
}

cRes1 = call(c, "${m}", {})
`

	// Act.
	program, diags, err := ParseAndBindProgram(t, source, "program.pp")

	// Assert.
	require.ErrorContains(t, err, "call's method name must be a string literal")
	require.Len(t, diags, 1)
	require.Contains(t, diags[0].Summary, "call's method name must be a string literal")
	require.Nil(t, program)
}

func TestBindingElementFunctionWithDynamicInput(t *testing.T) {
	t.Parallel()
	source := `
config "data" "any" {}
value = element(data, 0)
`
	// strict mode produces an error: the first argument to 'element' must be a list or tuple
	program, diags, err := ParseAndBindProgram(t, source, "program.pp")
	require.NotNil(t, err)
	require.True(t, diags.HasErrors(), "There are error diagnostics")
	require.Contains(t, diags.Error(), "the first argument to 'element' must be a list or tuple")
	require.Nil(t, program)

	// non-strict mode should bind without errors
	program, diags, err = ParseAndBindProgram(t, source, "program.pp", pcl.NonStrictBindOptions()...)
	require.NoError(t, err)
	assert.Empty(t, diags, "There are no error or warning diagnostics")
	require.NotNil(t, program)
}

func TestBindingSelfReferencingResourceFailWithCircularReferenceError(t *testing.T) {
	t.Parallel()
	source := `
resource "randomPet" "random:index/randomPet:RandomPet" {
	prefix = randomPet.prefix
}`
	program, diags, err := ParseAndBindProgram(t, source, "program.pp")
	require.Nil(t, program)
	require.NotNil(t, err)
	require.True(t, diags.HasErrors(), "There are error diagnostics")
	require.Contains(t, diags.Error(), "circular reference")
}

func TestBindingMutuallyDependantResourcesFailsWithCircularReferenceError(t *testing.T) {
	t.Parallel()
	source := `
resource "randomPetA" "random:index/randomPet:RandomPet" {
	prefix = randomPetB.prefix
}

resource "randomPetB" "random:index/randomPet:RandomPet" {
	prefix = randomPetA.prefix
}`

	program, diags, err := ParseAndBindProgram(t, source, "program.pp")
	require.Nil(t, program)
	require.NotNil(t, err)
	require.True(t, diags.HasErrors(), "There are error diagnostics")
	require.Contains(t, diags.Error(), "circular reference")
}

// Binding a component block that references itself in the same block should fail with a circular reference error
func TestBindingSelfReferencingComponentFailsWithCircularReferenceError(t *testing.T) {
	t.Parallel()
	componentDir := filepath.Join(testdataPath, "self-referencing-components-pp")
	files, err := os.ReadDir(componentDir)
	require.NoError(t, err)
	parser := syntax.NewParser()
	for _, fileName := range files {
		fileName := fileName.Name()
		if filepath.Ext(fileName) != ".pp" {
			continue
		}

		path := filepath.Join(componentDir, fileName)
		contents, err := os.ReadFile(path)
		require.NoErrorf(t, err, "could not read %v", path)

		err = parser.ParseFile(bytes.NewReader(contents), fileName)
		require.NoErrorf(t, err, "could not read %v", path)
		require.False(t, parser.Diagnostics.HasErrors(), "failed to parse files")
	}

	var bindError error
	var diags hcl.Diagnostics
	absoluteProgramPath, err := filepath.Abs(componentDir)
	require.NoError(t, err)

	program, diags, bindError := pcl.BindProgram(parser.Files,
		schema.NewPluginLoader(utils.NewContext(testdataPath)),
		pcl.DirPath(absoluteProgramPath),
		pcl.ComponentBinder(pcl.ComponentProgramBinderFromFileSystem()))

	assert.Nil(t, program)
	require.NotNil(t, bindError)
	assert.True(t, diags.HasErrors(), "There are error diagnostics")
	assert.Contains(t, diags.Error(), "circular reference")
}

func TestBindingMutuallyDependantComponentsSucceeds(t *testing.T) {
	t.Parallel()
	componentDir := filepath.Join(testdataPath, "mutually-dependant-components-pp")
	files, err := os.ReadDir(componentDir)
	require.NoError(t, err)
	parser := syntax.NewParser()
	for _, fileName := range files {
		fileName := fileName.Name()
		if filepath.Ext(fileName) != ".pp" {
			continue
		}

		path := filepath.Join(componentDir, fileName)
		contents, err := os.ReadFile(path)
		require.NoErrorf(t, err, "could not read %v", path)

		err = parser.ParseFile(bytes.NewReader(contents), fileName)
		require.NoErrorf(t, err, "could not read %v", path)
		require.False(t, parser.Diagnostics.HasErrors(), "failed to parse files")
	}

	var bindError error
	var diags hcl.Diagnostics
	absoluteProgramPath, err := filepath.Abs(componentDir)
	require.NoError(t, err)

	program, diags, bindError := pcl.BindProgram(parser.Files,
		schema.NewPluginLoader(utils.NewContext(testdataPath)),
		pcl.DirPath(absoluteProgramPath),
		pcl.ComponentBinder(pcl.ComponentProgramBinderFromFileSystem()))

	require.NotNil(t, program)
	assert.Nil(t, bindError)
	assert.False(t, diags.HasErrors(), "There are no error diagnostics")
}

func TestInferVariableNameForDeferredOutputVariables(t *testing.T) {
	t.Parallel()
	source := "localVariable = component.firstValue"
	program, diags, err := ParseAndBindProgram(t, source, "program.pp", pcl.NonStrictBindOptions()...)
	require.NoError(t, err)
	assert.False(t, diags.HasErrors(), "There are no error or warning diagnostics")
	require.NotNil(t, program)
	var localVariable *pcl.LocalVariable
	for _, v := range program.Nodes {
		switch v := v.(type) {
		case *pcl.LocalVariable:
			localVariable = v
		}
	}

	require.NotNil(t, localVariable, "There is a local variable")
	assert.Equal(t, "localVariable", localVariable.Name())
	traversal, ok := localVariable.Definition.Value.(*model.ScopeTraversalExpression)
	assert.True(t, ok, "The value is a scope traversal expression")
	variableName := pcl.InferVariableName(traversal)
	assert.Equal(t, "componentFirstValue", variableName)
}

func TestTraversingNoneTypeEmitsWarning(t *testing.T) {
	t.Parallel()
	source := `data = {}

resource "name" "random:index/randomString:RandomString" {
  options {
    range = data
  }
  length = range.value.something
}`

	program, diags, err := ParseAndBindProgram(t, source, "program.pp", pcl.NonStrictBindOptions()...)
	require.False(t, diags.HasErrors(), "There are no error diagnostics")
	require.NoError(t, err, "no error")
	require.NotNil(t, program)
	require.Len(t, diags, 1, "There is one node")
	require.Equal(t, hcl.DiagWarning, diags[0].Severity, "The diagnostic is a warning")
}

type nameInfo int

func (nameInfo) Format(name string) string {
	return name
}

func TestRewriteAppliesDoesNotPanicInNonStrictMode(t *testing.T) {
	t.Parallel()

	source := `
config "vpcId" "string" {
  description = "The ID of the VPC"
}

resource "ptfeService" "infra:index:Endpoint" {
  __logicalName     = "ptfe_service"
  vpcId             = vpcId
  vpcEndpointType   = "Interface"
  privateDnsEnabled = false
}

resource "ptfeServiceRecord" "infra:index:Record" {
  __logicalName = "ptfe_service"
  zoneId        = "example_zone_id"
  name          = "example"
  type          = "CNAME"
  ttl           = "300"
  records       = [ptfeService.dnsEntries[0]["dns_name"]]
}
	`

	program, diags, err := ParseAndBindProgram(t, source, "program.pp", pcl.NonStrictBindOptions()...)
	require.NoError(t, err)
	require.False(t, diags.HasErrors(), "There are no error diagnostics")
	require.NotNil(t, program)

	var resource *pcl.Resource
	for _, n := range program.Nodes {
		if r, ok := n.(*pcl.Resource); ok && r.Name() == "ptfeServiceRecord" {
			resource = r
			break
		}
	}
	require.NotNil(t, resource, "there is a resource named ptfeServiceRecord")

	for _, attr := range resource.Inputs {
		value := attr.Value
		expr, diags := pcl.RewriteApplies(value, nameInfo(0), false)
		require.False(t, diags.HasErrors(), "there are no diagnostics")
		require.NotNil(t, expr, "the expression is not nil")
	}
}

func TestComponentInputTypeMismatchGivesError(t *testing.T) {
	t.Parallel()

	// Create a temp dir with a component that declares a number input, and a main
	// program that passes a list (NoConversion from list to number).
	dir := t.TempDir()
	componentDir := filepath.Join(dir, "myComponent")
	require.NoError(t, os.MkdirAll(componentDir, 0o755))
	require.NoError(t, os.WriteFile(
		filepath.Join(componentDir, "main.pp"),
		[]byte("config myInput number { }"),
		0o600))

	mainSource := `
component myComp "./myComponent" {
    myInput = [1, 2, 3]
}
`
	parser := syntax.NewParser()
	err := parser.ParseFile(strings.NewReader(mainSource), "main.pp")
	require.NoError(t, err)
	require.False(t, parser.Diagnostics.HasErrors())

	absDir, err := filepath.Abs(dir)
	require.NoError(t, err)

	_, diags, _ := pcl.BindProgram(parser.Files,
		schema.NewPluginLoader(utils.NewContext(testdataPath)),
		pcl.DirPath(absDir),
		pcl.ComponentBinder(pcl.ComponentProgramBinderFromFileSystem()))

	require.True(t, diags.HasErrors(), "expected a type error for mismatched component input type")
}

func TestRewriteConversionsOnComponentInputs(t *testing.T) {
	t.Parallel()

	// Create a component that declares a number input, and a main program that passes a string for it — an
	// valid conversion. RewriteConversions should rewrite the literal when given the correct target type,
	// which is obtained via Component.InputType.
	dir := t.TempDir()
	componentDir := filepath.Join(dir, "myComponent")
	require.NoError(t, os.MkdirAll(componentDir, 0o755))
	require.NoError(t, os.WriteFile(
		filepath.Join(componentDir, "main.pp"),
		[]byte(`config myInput number { }`),
		0o600))

	mainSource := `
component myComp "./myComponent" {
    myInput = "42.5"
}
`
	parser := syntax.NewParser()
	err := parser.ParseFile(strings.NewReader(mainSource), "main.pp")
	require.NoError(t, err)
	require.False(t, parser.Diagnostics.HasErrors())

	absDir, err := filepath.Abs(dir)
	require.NoError(t, err)

	program, diags, bindErr := pcl.BindProgram(parser.Files,
		schema.NewPluginLoader(utils.NewContext(testdataPath)),
		pcl.DirPath(absDir),
		pcl.ComponentBinder(pcl.ComponentProgramBinderFromFileSystem()))
	require.NoError(t, bindErr)
	require.False(t, diags.HasErrors())
	require.NotNil(t, program)

	var component *pcl.Component
	for _, node := range program.Nodes {
		if c, ok := node.(*pcl.Component); ok && c.Name() == "myComp" {
			component = c
			break
		}
	}
	require.NotNil(t, component, "expected a component named myComp")

	for _, attr := range component.Inputs {
		targetType := component.InputType.(*model.ObjectType).Properties[attr.Name]
		require.NotNil(t, targetType, "expected a target type for input %q", attr.Name)

		expr, convertDiags := pcl.RewriteConversions(attr.Value, model.InputType(targetType))
		require.False(t, convertDiags.HasErrors())
		require.Equal(t, " 42.5\n", fmt.Sprintf("%v", expr))
	}
}

func TestMaxAcceptsMixedIntAndNumber(t *testing.T) {
	t.Parallel()
	source := `
config "a" "int" {}
config "b" "number" {}

output "result" {
  value = max(a, b)
}
`
	program, diags, err := ParseAndBindProgram(t, source, "program.pp")
	require.NoError(t, err)
	assert.Empty(t, diags)
	require.NotNil(t, program)
}

func TestMaxAcceptsStringArgument(t *testing.T) {
	t.Parallel()
	source := `
config "a" "int" {}
config "b" "string" {}

output "result" {
  value = max(a, b)
}
`
	program, diags, err := ParseAndBindProgram(t, source, "program.pp")
	require.NoError(t, err)
	assert.Empty(t, diags)
	require.NotNil(t, program)
}

func TestMinAcceptsMixedIntAndNumber(t *testing.T) {
	t.Parallel()
	source := `
config "a" "number" {}
config "b" "int" {}

output "result" {
  value = min(a, b)
}
`
	program, diags, err := ParseAndBindProgram(t, source, "program.pp")
	require.NoError(t, err)
	assert.Empty(t, diags)
	require.NotNil(t, program)
}

func TestMaxAcceptsOutputInt(t *testing.T) {
	t.Parallel()
	source := `
config "b" "int" {}

resource "ri" "random:index/randomInteger:RandomInteger" {
  min = 0
  max = 10
}

output "result" {
  value = max(ri.result, b)
}
`
	program, diags, err := ParseAndBindProgram(t, source, "program.pp")
	require.NoError(t, err)
	assert.Empty(t, diags)
	require.NotNil(t, program)
}

func TestMaxRejectsListArgument(t *testing.T) {
	t.Parallel()
	source := `
config "a" "int" {}
config "b" "list(string)" {}

output "result" {
  value = max(a, b)
}
`
	program, diags, err := ParseAndBindProgram(t, source, "program.pp")
	require.Error(t, err) //nolint:forbidigo // pre-existing
	require.Equal(t, hcl.Diagnostics{{
		Severity: hcl.DiagError,
		Summary:  "cannot assign expression of type list(string) to location of type int | output(int): ",
		Subject: &hcl.Range{
			Filename: "program.pp",
			Start:    hcl.Pos{Line: 5, Column: 18, Byte: 86},
			End:      hcl.Pos{Line: 5, Column: 19, Byte: 87},
		},
	}}, diags)
	require.Nil(t, program)
}

func TestBindInvokePicksOutputForm(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		source string
	}{
		{
			name: "resource output at property",
			source: `
resource "rng" "random:index/randomInteger:RandomInteger" {
	min = 0
	max = 100
}
result = invoke("std:index:Abs", {a = rng.result, b = 1})
`,
		},
		{
			name: "resource output mixed with dynamic",
			source: `
config "y" "any" {}
resource "rng" "random:index/randomInteger:RandomInteger" {
	min = 0
	max = 100
}
result = invoke("std:index:Abs", {a = rng.result, b = y})
`,
		},
		{
			name: "whole-output args",
			source: `
args = secret({a = 1, b = 2})
result = invoke("std:index:Abs", args)
`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			program, diags, err := ParseAndBindProgram(t, tc.source, "program.pp")
			require.NoError(t, err)
			require.False(t, diags.HasErrors(), "binding should not error: %v", diags)
			require.NotNil(t, program)

			var call *model.FunctionCallExpression
			for _, n := range program.Nodes {
				lv, ok := n.(*pcl.LocalVariable)
				if !ok || lv.Name() != "result" {
					continue
				}
				call, _ = lv.Definition.Value.(*model.FunctionCallExpression)
			}
			require.NotNil(t, call, "expected 'result' bound to an invoke call")
			require.GreaterOrEqual(t, len(call.Signature.Parameters), 2)
			assert.True(t, model.ContainsOutputs(call.Signature.Parameters[1].Type),
				"args param type should be the Input<T>-shaped output form; got %v",
				call.Signature.Parameters[1].Type)
		})
	}
}

// Test binding a conditional whose branches mix a promise-typed value (from an
// invoke().result) with a try() expression.
func TestBindConditionalMixingPromiseWithTry(t *testing.T) {
	t.Parallel()
	source := `
config "x" "any" {}
isOne = invoke("std:index:Abs", {a = 1, b = 1}).result == 1
a = isOne ? x : null
b = true ? a : try(x, null)
`
	program, diags, err := ParseAndBindProgram(t, source, "program.pp")
	require.NoError(t, err)
	assert.False(t, diags.HasErrors(), "binding should not panic or error: %v", diags)
	require.NotNil(t, program)
}

func TestStackReferenceGetToken(t *testing.T) {
	t.Parallel()
	source := `
resource stackRef "pulumi:pulumi:StackReference" {
    name = "org/project/stack"
}
`
	program, diags, err := ParseAndBindProgram(t, source, "program.pp")
	require.NoError(t, err)
	assert.Empty(t, diags)
	require.NotNil(t, program)

	var resource *pcl.Resource
	for _, node := range program.Nodes {
		if r, ok := node.(*pcl.Resource); ok && r.Name() == "stackRef" {
			resource = r
			break
		}
	}
	require.NotNil(t, resource, "expected a resource named stackRef")

	token, _ := resource.GetToken()
	assert.Equal(t, "pulumi:pulumi:StackReference", token)
}

type mockLoader struct{ spec schema.PackageSpec }

func (m mockLoader) LoadPackage(pkg string, version *semver.Version) (*schema.Package, error) {
	return m.LoadPackageV2(context.Background(), &schema.PackageDescriptor{Name: pkg, Version: version})
}

func (m mockLoader) LoadPackageV2(_ context.Context, d *schema.PackageDescriptor) (*schema.Package, error) {
	if d.Name != m.spec.Name || (d.Version != nil && m.spec.Version != d.Version.String()) {
		return nil, fmt.Errorf("%s does not match expected descriptor %s@%s", d, m.spec.Name, m.spec.Version)
	}

	pkg, diags, err := schema.BindSpec(m.spec, schema.NewNullLoader(), schema.ValidationOptions{})
	if err != nil {
		return nil, err
	}
	if diags.HasErrors() {
		return nil, diags
	}
	return pkg, nil
}
