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

package auto

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/pulumi/pulumi/sdk/v3/go/auto/events"
	"github.com/pulumi/pulumi/sdk/v3/go/auto/optdestroy"
	"github.com/pulumi/pulumi/sdk/v3/go/auto/optimport"
	"github.com/pulumi/pulumi/sdk/v3/go/auto/optpreview"
	"github.com/pulumi/pulumi/sdk/v3/go/auto/optrefresh"
	"github.com/pulumi/pulumi/sdk/v3/go/auto/optremove"
	"github.com/pulumi/pulumi/sdk/v3/go/auto/optrename"
	"github.com/pulumi/pulumi/sdk/v3/go/auto/optup"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	ptesting "github.com/pulumi/pulumi/sdk/v3/go/common/testing"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/fsutil"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testPermalink = "Permalink: https://gotest"

func TestGetPermalink(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		testee string
		want   string
		err    error
	}{
		"successful parsing": {testee: testPermalink + "\n", want: "https://gotest"},
		"failed parsing":     {testee: testPermalink, err: ErrParsePermalinkFailed},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, err := GetPermalink(test.testee)
			if err != nil {
				if test.err == nil || test.err != err {
					t.Errorf("got '%v', want '%v'", err, test.err)
				}
			}

			if got != test.want {
				t.Errorf("got '%s', want '%s'", got, test.want)
			}
		})
	}
}

func TestUpdatePlans(t *testing.T) {
	t.Parallel()

	// TODO[pulumi/pulumi#18459]: This test should be reenabled on windows once we fix the flakyness
	if runtime.GOOS == "windows" {
		t.Skip("Skipping test on Windows due to flakiness")
	}

	ctx := t.Context()
	sName := ptesting.RandomStackName()
	stackName := FullyQualifiedStackName(localOrg, pName, sName)

	opts := []LocalWorkspaceOption{
		SecretsProvider("passphrase"),
		EnvVars(map[string]string{
			"PULUMI_BACKEND_URL":       localBackendURL(t),
			"PULUMI_CONFIG_PASSPHRASE": "password",
		}),
	}

	// initialize
	s, err := NewStackInlineSource(ctx, stackName, pName, func(ctx *pulumi.Context) error {
		ctx.Export("exp_static", pulumi.String("foo"))
		return nil
	}, opts...)
	require.NoError(t, err, "failed to initialize stack, err: %v", err)

	defer func() {
		// -- pulumi stack rm --
		err = s.Workspace().RemoveStack(ctx, s.Name())
		assert.Nil(t, err, "failed to remove stack. Resources have leaked.")
	}()

	// first load settings for created stack
	stackConfig, err := s.Workspace().StackSettings(ctx, stackName)
	require.NoError(t, err)
	stackConfig.SecretsProvider = "passphrase"
	require.NoError(t, s.Workspace().SaveStackSettings(ctx, stackName, stackConfig))

	// -- pulumi preview --
	tempFile, err := os.CreateTemp(t.TempDir(), "update_plan.json")
	defer os.Remove(tempFile.Name())

	_, err = s.Preview(ctx, optpreview.Plan(tempFile.Name()))
	if err != nil {
		t.Errorf("preview failed, err: %v", err)
		t.FailNow()
	}

	stat, err := tempFile.Stat()
	if err != nil {
		t.Errorf("state failed, err: %v", err)
		t.FailNow()
	}

	if stat.Size() == 0 {
		t.Errorf("expected update plan size to be non-zero")
		t.FailNow()
	}

	// -- pulumi up --

	upResult, err := s.Up(ctx, optup.Plan(tempFile.Name()))
	if err != nil {
		t.Errorf("up failed, err: %v", err)
		t.FailNow()
	}
	assert.Equal(t, "update", upResult.Summary.Kind)
	assert.Equal(t, "succeeded", upResult.Summary.Result)

	// -- pulumi destroy --

	dRes, err := s.Destroy(ctx)
	if err != nil {
		t.Errorf("destroy failed, err: %v", err)
		t.FailNow()
	}
	assert.Equal(t, "destroy", dRes.Summary.Kind)
	assert.Equal(t, "succeeded", dRes.Summary.Result)
}

func TestAlwaysReadsCompleteLine(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	tmpFile := tmpDir + "/test.txt"
	go func() {
		f, err := os.Create(tmpFile)
		require.NoError(t, err)
		defer f.Close()
		parts := []string{
			`{"stdoutEvent": `,
			` {"message": "hello", "color": "blue"}}` + "\n",
			`{"stdoutEvent": {"message":`,
			` "world", "color": "red"}}` + "\n",
		}
		for _, part := range parts {
			_, err = f.WriteString(part)
			require.NoError(t, err)
			time.Sleep(200 * time.Millisecond)
		}
	}()
	engineEvents := make(chan events.EngineEvent, 20)
	watcher, err := watchFile(tmpFile, []chan<- events.EngineEvent{engineEvents})
	require.NoError(t, err)
	defer watcher.Close()
	event1 := <-engineEvents
	require.NoError(t, event1.Error)
	assert.Equal(t, "hello", event1.StdoutEvent.Message)
	assert.Equal(t, "blue", event1.StdoutEvent.Color)
	event2 := <-engineEvents
	require.NoError(t, event2.Error)
	assert.Equal(t, "world", event2.StdoutEvent.Message)
	assert.Equal(t, "red", event2.StdoutEvent.Color)
}

func TestUpOptsConfigFileNestedSecretLocalBackend(t *testing.T) {
	t.Parallel()

	// Copy the test project to a temp directory.
	pDir := t.TempDir()
	err := fsutil.CopyFile(pDir, filepath.Join(".", "test", "testproj"), nil)
	require.NoError(t, err)

	ctx := t.Context()
	sName := ptesting.RandomStackName()
	stackName := FullyQualifiedStackName("organization", pName, sName)

	// Config with a nested secret.
	cfg := ConfigMap{
		"foo.bar": ConfigValue{
			Value:  "triggers-failure",
			Secret: true,
		},
	}

	// Use the DYI local backend at a temp directory.
	opts := []LocalWorkspaceOption{
		SecretsProvider("passphrase"),
		EnvVars(map[string]string{
			"PULUMI_CONFIG_PASSPHRASE": "password",
			"PULUMI_BACKEND_URL":       "file://" + filepath.ToSlash(t.TempDir()),
		}),
	}

	stack, err := UpsertStackLocalSource(ctx, stackName, pDir, opts...)
	require.NoError(t, err)

	defer func() {
		err = stack.Workspace().RemoveStack(ctx, stack.Name(), optremove.Force())
		require.NoError(t, err, "failed to remove stack.")
	}()

	configFile := filepath.Join(stack.Workspace().WorkDir(), "test.yaml")

	err = stack.SetAllConfigWithOptions(ctx, cfg, &ConfigOptions{
		ConfigFile: configFile,
		Path:       true,
	})
	if err != nil {
		t.Errorf("failed to set config, err: %v", err)
		t.FailNow()
	}

	res, err := stack.Up(ctx, optup.ConfigFile(configFile), optup.Diff())
	if err != nil {
		t.Errorf("up failed, err: %v", err)
		t.FailNow()
	}
	assert.Equal(t, "update", res.Summary.Kind)
	assert.Equal(t, "succeeded", res.Summary.Result)

	dRes, err := stack.Destroy(ctx, optdestroy.ConfigFile(configFile))
	if err != nil {
		t.Errorf("destroy failed, err: %v", err)
		t.FailNow()
	}
	assert.Equal(t, "destroy", dRes.Summary.Kind)
	assert.Equal(t, "succeeded", dRes.Summary.Result)
}

func TestDestroyOptsConfigFile(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	sName := ptesting.RandomStackName()
	stackName := FullyQualifiedStackName(localOrg, pName, sName)
	// Copy the test project to a temp directory.
	pDir := t.TempDir()
	err := fsutil.CopyFile(pDir, filepath.Join(".", "test", "testproj"), nil)
	require.NoError(t, err)

	backend := localBackend(t)
	stack, err := NewStackLocalSource(ctx, stackName, pDir, backend)
	require.NoError(t, err)

	defer func() {
		err = stack.Workspace().RemoveStack(ctx, stack.Name(), optremove.Force())
		require.NoError(t, err, "failed to remove stack.")
	}()

	args, _, err := destroyOptsToCmd(
		&optdestroy.Options{
			ConfigFile: filepath.Join(stack.workspace.WorkDir(), "test.yaml"),
		},
		&stack,
	)
	require.NoError(t, err)

	assert.Contains(t, args, "destroy")

	configFilePath := filepath.Join(stack.workspace.WorkDir(), "test.yaml")
	assert.Contains(t, args, "--config-file="+configFilePath)
}

func TestRefreshOptsConfigFile(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	sName := ptesting.RandomStackName()
	stackName := FullyQualifiedStackName(localOrg, pName, sName)
	// Copy the test project to a temp directory.
	pDir := t.TempDir()
	err := fsutil.CopyFile(pDir, filepath.Join(".", "test", "testproj"), nil)
	require.NoError(t, err)

	backend := localBackend(t)
	stack, err := NewStackLocalSource(ctx, stackName, pDir, backend)
	require.NoError(t, err)

	defer func() {
		err = stack.Workspace().RemoveStack(ctx, stack.Name(), optremove.Force())
		require.NoError(t, err, "failed to remove stack.")
	}()

	args, _, err := refreshOptsToCmd(
		&optrefresh.Options{
			ConfigFile: filepath.Join(stack.workspace.WorkDir(), "test.yaml"),
		},
		&stack,
		true,
	)
	require.NoError(t, err)

	assert.Contains(t, args, "refresh")

	configFilePath := filepath.Join(stack.workspace.WorkDir(), "test.yaml")
	assert.Contains(t, args, "--config-file="+configFilePath)
}

func TestRefreshOptsDiff(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	sName := ptesting.RandomStackName()
	stackName := FullyQualifiedStackName(localOrg, pName, sName)
	// Copy the test project to a temp directory.
	pDir := t.TempDir()
	err := fsutil.CopyFile(pDir, filepath.Join(".", "test", "testproj"), nil)
	require.NoError(t, err)

	backend := localBackend(t)
	stack, err := NewStackLocalSource(ctx, stackName, pDir, backend)
	require.NoError(t, err)

	defer func() {
		err = stack.Workspace().RemoveStack(ctx, stack.Name(), optremove.Force())
		require.NoError(t, err, "failed to remove stack.")
	}()

	argsUp, _, err := refreshOptsToCmd(&optrefresh.Options{Diff: true}, &stack, true)
	require.NoError(t, err)
	assert.Contains(t, argsUp, "--diff", argsUp)

	argsPreview, _, err := refreshOptsToCmd(&optrefresh.Options{Diff: true}, &stack, false)
	require.NoError(t, err)
	assert.Contains(t, argsPreview, "--diff", argsUp)
}

func TestRefreshOptsClearPendingCreates(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	sName := ptesting.RandomStackName()
	stackName := FullyQualifiedStackName(localOrg, pName, sName)
	// Copy the test project to a temp directory.
	pDir := t.TempDir()
	err := fsutil.CopyFile(pDir, filepath.Join(".", "test", "testproj"), nil)
	require.NoError(t, err)

	backend := localBackend(t)
	stack, err := NewStackLocalSource(ctx, stackName, pDir, backend)
	require.NoError(t, err)

	defer func() {
		err = stack.Workspace().RemoveStack(ctx, stack.Name(), optremove.Force())
		require.NoError(t, err, "failed to remove stack.")
	}()

	args, _, err := refreshOptsToCmd(
		&optrefresh.Options{
			ClearPendingCreates: true,
		},
		&stack,
		true,
	)
	require.NoError(t, err)

	assert.Contains(t, args, "--clear-pending-creates")
}

func TestRefreshOptsImportPendingCreates(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	sName := ptesting.RandomStackName()
	stackName := FullyQualifiedStackName(localOrg, pName, sName)
	// Copy the test project to a temp directory.
	pDir := t.TempDir()
	err := fsutil.CopyFile(pDir, filepath.Join(".", "test", "testproj"), nil)
	require.NoError(t, err)

	backend := localBackend(t)
	stack, err := NewStackLocalSource(ctx, stackName, pDir, backend)
	require.NoError(t, err)

	defer func() {
		err = stack.Workspace().RemoveStack(ctx, stack.Name(), optremove.Force())
		require.NoError(t, err, "failed to remove stack.")
	}()

	args, _, err := refreshOptsToCmd(
		&optrefresh.Options{
			ImportPendingCreates: []optrefresh.PendingCreate{
				{URN: "urn:pulumi:dev::proj::aws:s3/bucket:Bucket::bucket1", ID: "bucket1-id"},
				{URN: "urn:pulumi:dev::proj::aws:s3/bucket:Bucket::bucket2", ID: "bucket2-id"},
			},
		},
		&stack,
		true,
	)
	require.NoError(t, err)

	// The URN must be immediately followed by its ID, so assert the exact contiguous sequence.
	want := []string{
		"--import-pending-creates=urn:pulumi:dev::proj::aws:s3/bucket:Bucket::bucket1",
		"--import-pending-creates=bucket1-id",
		"--import-pending-creates=urn:pulumi:dev::proj::aws:s3/bucket:Bucket::bucket2",
		"--import-pending-creates=bucket2-id",
	}
	found := false
	for i := 0; i+len(want) <= len(args); i++ {
		if slices.Equal(args[i:i+len(want)], want) {
			found = true
			break
		}
	}
	assert.True(t, found, "expected contiguous import-pending-creates args, got %v", args)
}

func TestRename(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	sName := ptesting.RandomStackName()
	stackName := FullyQualifiedStackName(localOrg, pName, sName)
	// Copy the test project to a temp directory.
	pDir := t.TempDir()
	err := fsutil.CopyFile(pDir, filepath.Join(".", "test", "testproj"), nil)
	require.NoError(t, err)

	backend := localBackend(t)
	stack, err := NewStackLocalSource(ctx, stackName, pDir, backend)
	require.NoError(t, err)

	defer func() {
		err = stack.Workspace().RemoveStack(ctx, stack.Name(), optremove.Force())
		require.NoError(t, err, "failed to remove stack.")
	}()

	args, positionals := renameOptsToCmd(
		&optrename.Options{
			StackName: "test-rename",
		},
	)

	assert.Equal(t, []string{"stack", "rename"}, args)
	assert.Equal(t, []string{"test-rename"}, positionals)
}

func TestPreviewImportResources(t *testing.T) {
	t.Parallel()

	// Arrange
	ctx := t.Context()
	sName := ptesting.RandomStackName()
	stackName := FullyQualifiedStackName(localOrg, pName, sName)

	backend := localBackend(t)
	s, err := NewStackInlineSource(ctx, stackName, pName, func(ctx *pulumi.Context) error {
		ctx.Export("exp_static", pulumi.String("foo"))
		return nil
	}, backend)
	require.NoError(t, err, "failed to initialize stack")

	defer func() {
		err = s.Workspace().RemoveStack(ctx, s.Name())
		require.NoError(t, err, "failed to remove stack. Resources have leaked.")
	}()

	tempDir := t.TempDir()
	importFilePath := filepath.Join(tempDir, "import.json")
	resources := []byte(`{"resoures": [{"type":"my:module:MyResource","name":"imported-resource","id":"preview-bar"}]}`)
	err = os.WriteFile(importFilePath, resources, 0o600)
	require.NoError(t, err, "error writing file")

	// Act
	result, err := s.ImportResources(ctx,
		optimport.Protect(false),
		optimport.GenerateCode(true),
		optimport.PreviewOnly(true),
		optimport.ImportFile(importFilePath),
	)

	// Assert
	require.NoError(t, err, "import failed")
	assert.Contains(t, result.StdOut, "Previewing")
	assert.NotContains(t, result.StdOut, "Importing")
}

func TestRunPulumiCmdSyncStackFlagBeforeSeparator(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	m := mockPulumiCommand{}
	ws, err := NewLocalWorkspace(ctx, WorkDir(filepath.Join(".", "test", "testproj")), Pulumi(&m))
	require.NoError(t, err)
	s, err := NewStack(ctx, "organization/testproj/teststack", ws)
	require.NoError(t, err)

	args := []string{"import", "--message", "--", "--from", "converter"}
	_, _, _, err = s.runPulumiCmdSync(ctx, nil, nil, args, "state.json")
	require.NoError(t, err)
	assert.Equal(t, []string{
		"import", "--message", "--", "--from", "converter",
		"--stack", "organization/testproj/teststack",
		"--", "state.json",
	}, m.capturedArgs)
}

func TestRemotePreviewWithoutSummaryEvent(t *testing.T) {
	t.Parallel()

	// Remote operations do not stream engine events, so no summary event is emitted.
	ctx := t.Context()
	// The mock output also advertises `--remote` so the CLI version check passes.
	m := mockPulumiCommand{stdout: "--remote\nPreviewing update (dev)\n"}
	ws, err := NewLocalWorkspace(ctx, WorkDir(filepath.Join(".", "test", "testproj")), Pulumi(&m), remote(true))
	require.NoError(t, err)
	s, err := NewStack(ctx, "organization/testproj/teststack", ws)
	require.NoError(t, err)

	res, err := s.Preview(ctx)
	require.NoError(t, err)
	assert.Contains(t, res.StdOut, "Previewing update (dev)")
	assert.Empty(t, res.ChangeSummary)
}

// summaryEventMockPulumiCommand writes a summary event to the --event-log file the
// way the Pulumi CLI does, then behaves like mockPulumiCommand.
type summaryEventMockPulumiCommand struct {
	mockPulumiCommand
	summaryLine string
}

func (m *summaryEventMockPulumiCommand) Run(ctx context.Context,
	workdir string,
	stdin io.Reader,
	additionalOutput []io.Writer,
	additionalErrorOutput []io.Writer,
	additionalEnv []string,
	args ...string,
) (string, string, int, error) {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "--event-log" {
			if err := os.WriteFile(args[i+1], []byte(m.summaryLine+"\n"), 0o600); err != nil {
				return "", "", 1, err
			}
		}
	}
	return m.mockPulumiCommand.Run(ctx, workdir, stdin, additionalOutput, additionalErrorOutput, additionalEnv, args...)
}

func TestRemotePreviewWithSummaryEventPopulatesChangeSummary(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	m := &summaryEventMockPulumiCommand{
		mockPulumiCommand: mockPulumiCommand{stdout: "--remote\nPreviewing update (dev)\n"},
		summaryLine:       `{"sequence":1,"summaryEvent":{"maybeCorrupt":false,"durationSeconds":1,"resourceChanges":{"same":1,"create":2}}}`,
	}
	ws, err := NewLocalWorkspace(ctx, WorkDir(filepath.Join(".", "test", "testproj")), Pulumi(m), remote(true))
	require.NoError(t, err)
	s, err := NewStack(ctx, "organization/testproj/teststack", ws)
	require.NoError(t, err)

	res, err := s.Preview(ctx)
	require.NoError(t, err)
	assert.Contains(t, res.StdOut, "Previewing update (dev)")
	assert.Equal(t, map[apitype.OpType]int{apitype.OpSame: 1, apitype.OpCreate: 2}, res.ChangeSummary)
}
