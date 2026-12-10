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

package convert

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	cmdBackend "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/backend"
	pkgWorkspace "github.com/pulumi/pulumi/pkg/v3/workspace"
	"github.com/pulumi/pulumi/sdk/v3/go/common/env"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestYamlConvert is an entrypoint for debugging `pulumi convert`. To use this with an editor such as
// VS Code, drop a Pulumi.yaml in the testdata folder and with the VS Code Go extension, the
// code lens (grayed out text above TestConvert) should display an option to "debug test".
//
// This is ideal for debugging panics in the convert command, as the debugger will break on the
// panic.
//
// See: https://github.com/golang/vscode-go/wiki/debugging
//
// Your mileage may vary with other tooling.
func TestYamlConvert(t *testing.T) {
	t.Parallel()

	if info, err := os.Stat("testdata/Pulumi.yaml"); err != nil && os.IsNotExist(err) {
		t.Skip("skipping test, no Pulumi.yaml found")
	} else {
		require.NoError(t, err, "failed to stat Pulumi.yaml")
		require.False(t, info.IsDir(), "Pulumi.yaml is a directory, not a file")
	}

	cwd, err := filepath.Abs("testdata")
	require.NoError(t, err)

	result := runConvert(
		t.Context(), io.Discard, io.Discard, &cmdBackend.MockLoginManager{}, pkgWorkspace.Instance,
		env.Global(), []string{}, cwd, []string{},
		"yaml", "go", "testdata/go", true, true, "")
	require.Nil(t, result, "convert failed: %v", result)
}

func TestPclConvert(t *testing.T) {
	t.Parallel()

	// Check that we can run convert from PCL to PCL
	tmp := t.TempDir()

	cwd, err := filepath.Abs("pcl_testdata")
	require.NoError(t, err)

	result := runConvert(
		t.Context(), io.Discard, io.Discard, &cmdBackend.MockLoginManager{}, pkgWorkspace.Instance,
		env.Global(), []string{}, cwd,
		[]string{}, "pcl", "pcl", tmp, true, true, "")
	assert.Nil(t, result)

	// Check that we made one file
	pclBytes, err := os.ReadFile(filepath.Join(tmp, "main.pp"))
	require.NoError(t, err)
	// On Windows, we need to replace \r\n with \n to match the expected string below
	pclCode := string(pclBytes)
	if runtime.GOOS == "windows" {
		pclCode = strings.ReplaceAll(pclCode, "\r\n", "\n")
	}
	expectedPclCode := `key = readFile("key.pub")

output result {
    __logicalName = "result"
    value = key
}`
	assert.Equal(t, expectedPclCode, pclCode)
}

// Tests that converting a Terraform program to the "hcl" language is rejected,
// since pulumi-hcl runs Terraform directly and converting would re-home every
// resource onto a different provider.
func TestConvertTerraformToHclErrors(t *testing.T) {
	t.Parallel()

	cwd, err := filepath.Abs("testdata")
	require.NoError(t, err)

	result := runConvert(
		t.Context(), io.Discard, io.Discard, &cmdBackend.MockLoginManager{}, pkgWorkspace.Instance,
		env.Global(), []string{}, cwd, []string{},
		"terraform", "hcl", t.TempDir(), true, true, "")
	require.Error(t, result) //nolint:forbidigo // pre-existing
	assert.Contains(t, result.Error(), "pulumi-hcl runs Terraform directly")
}

// Tests that project names default to the directory of the source project.
func TestProjectNameDefaults(t *testing.T) {
	t.Setenv(env.DisableAutomaticPluginAcquisition.Var().Name(), "false")

	// Arrange.
	outDir := t.TempDir()

	cwd, err := filepath.Abs("pcl_testdata")
	require.NoError(t, err)

	// Act.
	err = runConvert(
		t.Context(),
		io.Discard,
		io.Discard,
		&cmdBackend.MockLoginManager{},
		pkgWorkspace.Instance,
		env.Global(),
		[]string{}, /*args*/
		cwd,        /*cwd*/
		[]string{}, /*mappings*/
		"pcl",      /*from*/
		"yaml",     /*language*/
		outDir,
		true, /*generateOnly*/
		true, /*strict*/
		"",   /*name*/
	)
	require.NoError(t, err)

	// Assert.
	yamlBytes, err := os.ReadFile(filepath.Join(outDir, "Pulumi.yaml"))
	require.NoError(t, err)
	assert.Contains(t, string(yamlBytes), "name: pcl_testdata")
}

// Tests that converting from an empty directory with --strict returns an error.
func TestConvertEmptyDirectoryStrict(t *testing.T) {
	t.Parallel()

	emptyDir := t.TempDir()
	outDir := t.TempDir()

	err := runConvert(
		context.Background(),
		pkgWorkspace.Instance,
		env.Global(),
		[]string{}, /*args*/
		emptyDir,   /*cwd*/
		[]string{}, /*mappings*/
		"pcl",      /*from*/
		"pcl",      /*language*/
		outDir,
		true, /*generateOnly*/
		true, /*strict*/
		"",   /*name*/
	)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no pcl source files found")
}

// Tests that converting from an empty directory without --strict produces a warning but no error.
func TestConvertEmptyDirectoryNonStrict(t *testing.T) {
	t.Parallel()

	emptyDir := t.TempDir()
	outDir := t.TempDir()

	err := runConvert(
		context.Background(),
		pkgWorkspace.Instance,
		env.Global(),
		[]string{}, /*args*/
		emptyDir,   /*cwd*/
		[]string{}, /*mappings*/
		"pcl",      /*from*/
		"pcl",      /*language*/
		outDir,
		true,  /*generateOnly*/
		false, /*strict*/
		"",    /*name*/
	)
	// Should not error in non-strict mode
	assert.NoError(t, err)
}

// Tests that project names can be overridden by the user.
func TestProjectNameOverrides(t *testing.T) {
	t.Setenv(env.DisableAutomaticPluginAcquisition.Var().Name(), "false")

	// Arrange.
	outDir := t.TempDir()
	name := "test-project-name"

	cwd, err := filepath.Abs("pcl_testdata")
	require.NoError(t, err)

	// Act.
	err = runConvert(
		t.Context(),
		io.Discard,
		io.Discard,
		&cmdBackend.MockLoginManager{},
		pkgWorkspace.Instance,
		env.Global(),
		[]string{}, /*args*/
		cwd,        /*cwd*/
		[]string{}, /*mappings*/
		"pcl",      /*from*/
		"yaml",     /*language*/
		outDir,
		true, /*generateOnly*/
		true, /*strict*/
		name,
	)
	require.NoError(t, err)

	// Assert.
	yamlBytes, err := os.ReadFile(filepath.Join(outDir, "Pulumi.yaml"))
	require.NoError(t, err)
	assert.Contains(t, string(yamlBytes), "name: "+name)
}
