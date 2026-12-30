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

package logging

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/structpb"

	"github.com/pulumi/pulumi/sdk/v3/go/common/resource/sig"
)

func TestInitLogging(t *testing.T) {
	t.Parallel()

	// Just ensure we can initialize logging (and reset it afterwards).
	prevLog := LogToStderr
	prevV := Verbose
	prevFlow := LogFlow
	InitLogging(true, 9, true)
	InitLogging(prevLog, prevV, prevFlow)
	assert.Equal(t, prevLog, LogToStderr)
	assert.Equal(t, prevV, Verbose)
	assert.Equal(t, prevFlow, LogFlow)
}

// TestInitLoggingIgnoresLogToStderrWithOTel verifies that --logtostderr is
// ignored when logs are exported over OTel: records already reach the engine
// through the OTLP export handler, so writing JSON to stderr would only leak
// them into the engine's display of our output.
func TestInitLoggingIgnoresLogToStderrWithOTel(t *testing.T) {
	t.Setenv("PULUMI_LOG_OTLP_ENDPOINT", "127.0.0.1:1")

	prevLog, prevV, prevFlow := LogToStderr, Verbose, LogFlow
	t.Cleanup(func() {
		shutdownExportHandler()
		handlerMu.Lock()
		primary = discardHandler{}
		rebuildLogger()
		handlerMu.Unlock()
		LogToStderr, Verbose, LogFlow = prevLog, prevV, prevFlow
	})

	InitLogging(true, 0, false)

	handlerMu.RLock()
	defer handlerMu.RUnlock()
	require.NotNil(t, exportHandler)
	assert.Equal(t, discardHandler{}, primary)
}

// TestInitLoggingSkipsLogFileWithOTel verifies that no local log file is
// created when logs are exported over OTel: the engine receives the records
// and writes them to its own log output.
func TestInitLoggingSkipsLogFileWithOTel(t *testing.T) {
	t.Setenv("PULUMI_LOG_OTLP_ENDPOINT", "127.0.0.1:1")

	prevLog, prevV, prevFlow := LogToStderr, Verbose, LogFlow
	prevPath, prevFile := logFilePath, logFile
	t.Cleanup(func() {
		shutdownExportHandler()
		handlerMu.Lock()
		primary = discardHandler{}
		logFilePath, logFile = prevPath, prevFile
		rebuildLogger()
		handlerMu.Unlock()
		LogToStderr, Verbose, LogFlow = prevLog, prevV, prevFlow
	})

	InitLogging(false, 9, false)

	handlerMu.RLock()
	defer handlerMu.RUnlock()
	require.NotNil(t, exportHandler)
	assert.Equal(t, discardHandler{}, primary)
	assert.Equal(t, prevPath, logFilePath)
}

// TestInitLoggingLogFileIsPrivate verifies that the verbose log file, which is written to the shared
// temp directory, is only readable by the current user.
func TestInitLoggingLogFileIsPrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix file permissions are not available on Windows")
	}

	t.Setenv("PULUMI_LOG_OTLP_ENDPOINT", "")
	t.Setenv("TMPDIR", t.TempDir())

	prevLog, prevV, prevFlow := LogToStderr, Verbose, LogFlow
	prevPath, prevFile := logFilePath, logFile
	t.Cleanup(func() {
		handlerMu.Lock()
		if logFile != nil && logFile != prevFile {
			require.NoError(t, logFile.Close())
		}
		primary = discardHandler{}
		logFilePath, logFile = prevPath, prevFile
		rebuildLogger()
		handlerMu.Unlock()
		LogToStderr, Verbose, LogFlow = prevLog, prevV, prevFlow
	})

	InitLogging(false, 9, false)

	path, err := GetLogfilePath()
	require.NoError(t, err)
	require.NotEqual(t, prevPath, path)
	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
}

//nolint:paralleltest // exercises the process-global secret filter state.
func TestFilterString(t *testing.T) {
	rwLock.Lock()
	prevSeen, prevPairs, prevReplacer := secretsSeen, secretsPairs, secretsReplacer
	secretsSeen, secretsPairs, secretsReplacer = nil, nil, nil
	rwLock.Unlock()
	t.Cleanup(func() {
		rwLock.Lock()
		secretsSeen, secretsPairs, secretsReplacer = prevSeen, prevPairs, prevReplacer
		rwLock.Unlock()
	})

	AddGlobalSecretFilter([]string{"secret1", "secret2"}, "[secret]")
	assert.Equal(t,
		"These are my secrets: [secret], [secret], secret3, [secret]0",
		FilterString("These are my secrets: secret1, secret2, secret3, secret10"))

	// Ensure that special characters don't screw up the search
	AddGlobalSecretFilter([]string{"secret.*", "secre[t]3"}, "[creds]")
	assert.Equal(t,
		"These are my secrets: secret3, [creds], [creds]",
		FilterString("These are my secrets: secret3, secret.*, secre[t]3"))

	// Ensure that non-UTF8 characters don't screw up the search
	AddGlobalSecretFilter([]string{"nonutf8\xa7"}, "[creds]")
	assert.Equal(t,
		"These are my secrets: [creds]",
		FilterString("These are my secrets: nonutf8\xa7"))

	// Short secrets of 1-2 characters are not masked
	AddGlobalSecretFilter([]string{"a", "my", "123"}, "[creds]")
	assert.Equal(t,
		"These are my secrets: a, my, [creds]",
		FilterString("These are my secrets: a, my, 123"))

	// Ensure that multi-line secrets are masked in output.
	AddGlobalSecretFilter([]string{"multi\nline\nsecret"}, "[secret]")
	assert.Equal(t,
		"These are my secrets: [secret]",
		FilterString(`These are my secrets: multi\nline\nsecret`))

	// Ensure that secrets with tabs are masked in output.
	AddGlobalSecretFilter([]string{"secretwith\t"}, "[secret]")
	assert.Equal(t,
		"These are my secrets: [secret]",
		FilterString(`These are my secrets: secretwith\t`))

	// Boolean strings "true" and "false" are not masked, regardless of case.
	AddGlobalSecretFilter([]string{"true", "false", "True", "FALSE", "realsecret"}, "[secret]")
	assert.Equal(t,
		"value is True and FALSE but [secret] is hidden",
		FilterString("value is True and FALSE but realsecret is hidden"))

	// Secrets serialized to JSON are masked in their escaped form as well.
	AddGlobalSecretFilter([]string{`quo"te`}, "[secret]")
	assert.Equal(t,
		`values: [secret], [secret]`,
		FilterString(`values: quo"te, quo\"te`))

	// Different replacements can be used for different secrets.
	AddGlobalSecretFilter([]string{"hunter2"}, "[credential]")
	assert.Equal(t,
		"[secret] and [credential]",
		FilterString("realsecret and hunter2"))

	// Re-registering secrets must not grow the replacement list.
	before := len(secretsPairs)
	AddGlobalSecretFilter([]string{"secret1", "realsecret"}, "[secret]")
	assert.Equal(t, before, len(secretsPairs))
}

func TestLoggingDoesNotConflictWithGlog(t *testing.T) {
	t.Parallel()

	wd, err := os.Getwd()
	require.NoError(t, err)

	// Keep the copied module at a fixed depth below this package so the fixture's
	// relative replace directive points back to the local sdk module.
	dir, err := os.MkdirTemp(wd, ".tmp-glog-flag-conflict-*") //nolint:usetesting
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = os.RemoveAll(dir)
	})

	fixture := filepath.Join(wd, "testdata", "glog-flag-conflict")
	require.NoError(t, os.CopyFS(dir, os.DirFS(fixture)))

	cmd := exec.Command("go", "run", "-mod=mod", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off")
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, string(output))
}

// TestInitLoggingFiltersVerbosity verifies that the stderr handler filters records logged directly
// through slog by the -v level: without -v only warnings and errors pass.
//
//nolint:paralleltest // mutates global logging state
func TestInitLoggingFiltersVerbosity(t *testing.T) {
	prevLog, prevV, prevFlow := LogToStderr, Verbose, LogFlow
	t.Cleanup(func() {
		handlerMu.Lock()
		primary = discardHandler{}
		rebuildLogger()
		handlerMu.Unlock()
		LogToStderr, Verbose, LogFlow = prevLog, prevV, prevFlow
	})

	enabled := func(level slog.Level) bool {
		handlerMu.RLock()
		defer handlerMu.RUnlock()
		return primary.Enabled(t.Context(), level)
	}

	InitLogging(true, 0, false)
	assert.False(t, enabled(slog.LevelInfo))
	assert.False(t, enabled(slog.LevelDebug))
	assert.True(t, enabled(slog.LevelWarn))
	assert.True(t, enabled(slog.LevelError))

	InitLogging(true, 1, false)
	assert.True(t, enabled(slog.LevelInfo))
	assert.False(t, enabled(slog.LevelDebug))

	InitLogging(true, 10, false)
	assert.True(t, enabled(slog.LevelDebug))
	assert.False(t, enabled(LevelTrace))

	InitLogging(true, 11, false)
	assert.True(t, enabled(LevelTrace))
}

// TestLogToStderrRespectsVerbosity verifies that with --logtostderr and no -v, neither V-guarded
// nor direct slog info records reach stderr — even while a sink handler (as installed for
// encrypted logs) keeps them flowing — and warnings still show.
//
//nolint:paralleltest // mutates global logging state and os.Stderr
func TestLogToStderrRespectsVerbosity(t *testing.T) {
	prevLog, prevV, prevFlow := LogToStderr, Verbose, LogFlow
	t.Cleanup(func() {
		SetSinkHandler(nil)
		handlerMu.Lock()
		primary = discardHandler{}
		rebuildLogger()
		handlerMu.Unlock()
		LogToStderr, Verbose, LogFlow = prevLog, prevV, prevFlow
	})

	r, w, err := os.Pipe()
	require.NoError(t, err)
	oldStderr := os.Stderr
	os.Stderr = w
	InitLogging(true, 0, false)
	os.Stderr = oldStderr

	sink := &recordingHandler{}
	SetSinkHandler(sink)

	V(9).Infof("guarded info %d", 42)
	Infof("unguarded info")
	slog.Info("direct info")
	Warningf("warning shows")

	require.NoError(t, w.Close())
	out, err := io.ReadAll(r)
	require.NoError(t, err)

	assert.NotContains(t, string(out), "guarded info")
	assert.NotContains(t, string(out), "unguarded info")
	assert.NotContains(t, string(out), "direct info")
	assert.Contains(t, string(out), "warning shows")
	assert.True(t, sink.saw("guarded info %d"))
}

type recordingHandler struct {
	mu   sync.Mutex
	msgs []string
}

func (h *recordingHandler) Enabled(context.Context, slog.Level) bool { return true }

func (h *recordingHandler) Handle(_ context.Context, r slog.Record) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.msgs = append(h.msgs, r.Message)
	return nil
}

func (h *recordingHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *recordingHandler) WithGroup(string) slog.Handler      { return h }

func (h *recordingHandler) saw(msg string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Contains(h.msgs, msg)
}

// TestLogToStderrFiltersHigherVerbosity reproduces `pulumi up --logtostderr -v=1` showing v=5
// records: the primary handler must drop records whose "v" attribute exceeds the requested level,
// for both the V() wrapper and direct slog calls that carry the attribute.
//
//nolint:paralleltest // mutates global logging state and os.Stderr
func TestLogToStderrFiltersHigherVerbosity(t *testing.T) {
	prevLog, prevV, prevFlow := LogToStderr, Verbose, LogFlow
	t.Cleanup(func() {
		SetSinkHandler(nil)
		handlerMu.Lock()
		primary = discardHandler{}
		rebuildLogger()
		handlerMu.Unlock()
		LogToStderr, Verbose, LogFlow = prevLog, prevV, prevFlow
	})

	r, w, err := os.Pipe()
	require.NoError(t, err)
	oldStderr := os.Stderr
	os.Stderr = w
	InitLogging(true, 1, false)
	os.Stderr = oldStderr

	sink := &recordingHandler{}
	SetSinkHandler(sink)

	V(1).Infof("v1 shows")
	V(5).Infof("v5 hidden")
	slog.Info("direct v5 hidden", "v", 5)
	slog.Info("unleveled info shows")

	require.NoError(t, w.Close())
	out, err := io.ReadAll(r)
	require.NoError(t, err)

	assert.Contains(t, string(out), "v1 shows")
	assert.NotContains(t, string(out), "v5 hidden")
	assert.NotContains(t, string(out), "direct v5 hidden")
	assert.Contains(t, string(out), "unleveled info shows")
	assert.True(t, sink.saw("v5 hidden"))
}

// TestRedactingHandlerAppliesOnlyToPrimary verifies attribute values implementing
// RedactedLogValue are redacted before the primary output, while the sink receives unredacted
// attributes.
//
//nolint:paralleltest // mutates global logging state and os.Stderr
func TestRedactingHandlerAppliesOnlyToPrimary(t *testing.T) {
	prevLog, prevV, prevFlow := LogToStderr, Verbose, LogFlow
	t.Cleanup(func() {
		SetSinkHandler(nil)
		handlerMu.Lock()
		primary = discardHandler{}
		rebuildLogger()
		handlerMu.Unlock()
		LogToStderr, Verbose, LogFlow = prevLog, prevV, prevFlow
	})

	r, w, err := os.Pipe()
	require.NoError(t, err)
	oldStderr := os.Stderr
	os.Stderr = w
	InitLogging(true, 1, false)
	os.Stderr = oldStderr

	sink := &recordingAttrHandler{}
	SetSinkHandler(sink)

	slog.Info("logging in", "password", redactableSecret("hunter2"))

	require.NoError(t, w.Close())
	out, err := io.ReadAll(r)
	require.NoError(t, err)

	assert.Contains(t, string(out), "[secret]")
	assert.NotContains(t, string(out), "hunter2")
	assert.True(t, sink.sawAttr("password", "hunter2"))
}

type redactableSecret string

func (s redactableSecret) RedactedLogValue() slog.Value { return slog.StringValue("[secret]") }

type recordingAttrHandler struct {
	mu    sync.Mutex
	attrs []slog.Attr
}

func (h *recordingAttrHandler) Enabled(context.Context, slog.Level) bool { return true }

func (h *recordingAttrHandler) Handle(_ context.Context, r slog.Record) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	r.Attrs(func(a slog.Attr) bool {
		h.attrs = append(h.attrs, a)
		return true
	})
	return nil
}

func (h *recordingAttrHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *recordingAttrHandler) WithGroup(string) slog.Handler      { return h }

func (h *recordingAttrHandler) sawAttr(key, value string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, a := range h.attrs {
		if a.Key == key && a.Value.String() == value {
			return true
		}
	}
	return false
}

//nolint:paralleltest // mutates global logging state and os.Stderr
func TestPropertyValueAttrsRedacted(t *testing.T) {
	prevLog, prevV, prevFlow := LogToStderr, Verbose, LogFlow
	t.Cleanup(func() {
		handlerMu.Lock()
		primary = discardHandler{}
		rebuildLogger()
		handlerMu.Unlock()
		LogToStderr, Verbose, LogFlow = prevLog, prevV, prevFlow
	})

	r, w, err := os.Pipe()
	require.NoError(t, err)
	oldStderr := os.Stderr
	os.Stderr = w
	InitLogging(true, 1, false)
	os.Stderr = oldStderr

	sv, err := structpb.NewValue(map[string]any{
		"name": "web",
		"password": map[string]any{
			sig.Key:     sig.Secret,
			"plaintext": "hunter2",
		},
	})
	require.NoError(t, err)
	slog.Info("checking inputs", "inputs", PropertyValue{Key: "inputs", Value: sv})

	require.NoError(t, w.Close())
	out, err := io.ReadAll(r)
	require.NoError(t, err)

	assert.Contains(t, string(out), "[secret]")
	assert.Contains(t, string(out), "web")
	assert.NotContains(t, string(out), "hunter2")
}

//nolint:paralleltest // mutates global logging state and os.Stderr
func TestSerializedSecretsRedactedBySignature(t *testing.T) {
	prevLog, prevV, prevFlow := LogToStderr, Verbose, LogFlow
	t.Cleanup(func() {
		handlerMu.Lock()
		primary = discardHandler{}
		rebuildLogger()
		handlerMu.Unlock()
		LogToStderr, Verbose, LogFlow = prevLog, prevV, prevFlow
	})

	r, w, err := os.Pipe()
	require.NoError(t, err)
	oldStderr := os.Stderr
	os.Stderr = w
	InitLogging(true, 1, false)
	os.Stderr = oldStderr

	slog.Info("registering", "props", map[string]any{
		"name": "web",
		"password": map[string]any{
			sig.Key:     sig.Secret,
			"plaintext": "hunter2",
		},
	})

	require.NoError(t, w.Close())
	out, err := io.ReadAll(r)
	require.NoError(t, err)

	assert.Contains(t, string(out), "[secret]")
	assert.Contains(t, string(out), "web")
	assert.NotContains(t, string(out), "hunter2")
}

//nolint:paralleltest // mutates global logging state and os.Stderr
func TestSerializedOutputValueSecretsRedacted(t *testing.T) {
	prevLog, prevV, prevFlow := LogToStderr, Verbose, LogFlow
	t.Cleanup(func() {
		handlerMu.Lock()
		primary = discardHandler{}
		rebuildLogger()
		handlerMu.Unlock()
		LogToStderr, Verbose, LogFlow = prevLog, prevV, prevFlow
	})

	r, w, err := os.Pipe()
	require.NoError(t, err)
	oldStderr := os.Stderr
	os.Stderr = w
	InitLogging(true, 1, false)
	os.Stderr = oldStderr

	// A secret that carries dependencies is marshalled as an output value with its secret flag
	// set, rather than as a plain secret.
	outputValue := map[string]any{
		sig.Key:        sig.OutputValue,
		"value":        "hunter2",
		"secret":       true,
		"dependencies": []any{"urn:pulumi:dev::proj::pkg:m:R::db"},
	}
	sv, err := structpb.NewValue(map[string]any{"name": "web", "password": outputValue})
	require.NoError(t, err)

	slog.Info("checking inputs", "inputs", PropertyValue{Key: "inputs", Value: sv})
	slog.Info("registering", "props", map[string]any{"name": "web", "password": outputValue})

	require.NoError(t, w.Close())
	out, err := io.ReadAll(r)
	require.NoError(t, err)

	assert.Contains(t, string(out), "[secret]")
	assert.Contains(t, string(out), "web")
	assert.NotContains(t, string(out), "hunter2")

	// An output value that is not secret keeps its contents.
	assert.False(t, isSerializedSecret(map[string]any{
		sig.Key: sig.OutputValue,
		"value": "public",
	}))
}

type secretStringer struct{}

func (secretStringer) String() string { return "token=supersecretvalue" }

//nolint:paralleltest // mutates global logging and secret filter state
func TestFormatArgsFilteredAfterRendering(t *testing.T) {
	rwLock.Lock()
	prevSeen, prevPairs, prevReplacer := secretsSeen, secretsPairs, secretsReplacer
	secretsSeen, secretsPairs, secretsReplacer = nil, nil, nil
	rwLock.Unlock()
	prevV := Verbose
	t.Cleanup(func() {
		rwLock.Lock()
		secretsSeen, secretsPairs, secretsReplacer = prevSeen, prevPairs, prevReplacer
		rwLock.Unlock()
		handlerMu.Lock()
		primary = discardHandler{}
		rebuildLogger()
		handlerMu.Unlock()
		Verbose = prevV
	})

	AddGlobalSecretFilter([]string{"supersecretvalue"}, "[secret]")

	var buf bytes.Buffer
	handlerMu.Lock()
	primary = slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})
	rebuildLogger()
	handlerMu.Unlock()
	Verbose = 1

	Errorf("failed: %v", errors.New("token=supersecretvalue"))
	Warningf("struct: %+v", struct{ Token string }{"supersecretvalue"})
	Infof("stringer: %s", secretStringer{})
	V(1).Infof("pointer: %v", &struct{ Token string }{"supersecretvalue"})

	out := buf.String()
	assert.NotContains(t, out, "supersecretvalue")
	assert.Equal(t, 4, strings.Count(out, "[secret]"))
}

//nolint:paralleltest // mutates global logging and secret filter state and os.Stderr
func TestNonStringAttrsFilteredInPrimaryOutput(t *testing.T) {
	rwLock.Lock()
	prevSeen, prevPairs, prevReplacer := secretsSeen, secretsPairs, secretsReplacer
	secretsSeen, secretsPairs, secretsReplacer = nil, nil, nil
	rwLock.Unlock()
	prevLog, prevV, prevFlow := LogToStderr, Verbose, LogFlow
	t.Cleanup(func() {
		rwLock.Lock()
		secretsSeen, secretsPairs, secretsReplacer = prevSeen, prevPairs, prevReplacer
		rwLock.Unlock()
		SetSinkHandler(nil)
		handlerMu.Lock()
		primary = discardHandler{}
		rebuildLogger()
		handlerMu.Unlock()
		LogToStderr, Verbose, LogFlow = prevLog, prevV, prevFlow
	})

	AddGlobalSecretFilter([]string{"supersecretvalue", `quo"tedsecret`}, "[secret]")

	r, w, err := os.Pipe()
	require.NoError(t, err)
	oldStderr := os.Stderr
	os.Stderr = w
	InitLogging(true, 1, false)
	os.Stderr = oldStderr

	sink := &recordingAttrHandler{}
	SetSinkHandler(sink)

	err = errors.New("token=supersecretvalue")
	slog.Error("failed", "err", err)
	slog.Info("struct", "creds", struct{ Token string }{`quo"tedsecret`})
	slog.Info("group", slog.Group("auth", "token", "supersecretvalue"))
	slog.With("err", err).Info("with")

	require.NoError(t, w.Close())
	out, err := io.ReadAll(r)
	require.NoError(t, err)

	assert.NotContains(t, string(out), "supersecretvalue")
	assert.NotContains(t, string(out), "tedsecret")
	assert.Equal(t, 4, strings.Count(string(out), "[secret]"))
	assert.True(t, sink.sawAttr("err", "token=supersecretvalue"))
}
