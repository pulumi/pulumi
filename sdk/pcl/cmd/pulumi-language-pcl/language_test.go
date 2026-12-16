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

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pulumi/pulumi/pkg/v3/testing/pulumi-test-language/testmain"
	ptesting "github.com/pulumi/pulumi/sdk/v3/go/common/testing"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/rpcutil"
	pulumirpc "github.com/pulumi/pulumi/sdk/v3/proto/go"
	testingrpc "github.com/pulumi/pulumi/sdk/v3/proto/go/testing"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

func TestMain(m *testing.M) {
	testmain.Register(m, &languageTests{})
}

// runTestingHost keeps the engine outside the host test binary's race and coverage
// instrumentation. A non-nil cleanup must be called even when startup fails.
func runTestingHost(rootDir string) (string, testingrpc.LanguageTestClient, func() error, error) {
	if err := os.MkdirAll(rootDir, 0o700); err != nil {
		return "", nil, nil, err
	}
	binary := filepath.Join(rootDir, "pulumi-test-language")
	cmd := exec.Command("go", "build", "-C", "../../../../pkg", "-o", binary, "./testing/pulumi-test-language")
	if output, err := cmd.CombinedOutput(); err != nil {
		return "", nil, nil, fmt.Errorf("build language test server: %w\n%s", err, output)
	}

	cmd = exec.Command(binary)
	cmd.Stderr = os.Stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", nil, nil, err
	}
	if err := cmd.Start(); err != nil {
		return "", nil, nil, err
	}
	closeProcess := func() error {
		killErr := cmd.Process.Kill()
		waitErr := cmd.Wait()
		if killErr == nil {
			if _, ok := errors.AsType[*exec.ExitError](waitErr); ok {
				waitErr = nil
			}
		}
		return errors.Join(killErr, waitErr)
	}
	output, err := io.ReadAll(stdout)
	if err != nil {
		return "", nil, closeProcess, err
	}
	address := string(output)
	if address == "" {
		return "", nil, closeProcess, errors.New("language test server exited without an address")
	}
	conn, err := grpc.NewClient(
		address,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithUnaryInterceptor(rpcutil.OpenTracingClientInterceptor()),
		grpc.WithStreamInterceptor(rpcutil.OpenTracingStreamClientInterceptor()),
		rpcutil.GrpcChannelOptions(),
	)
	if err != nil {
		return "", nil, closeProcess, err
	}
	return address, testingrpc.NewLanguageTestClient(conn), func() error {
		return errors.Join(conn.Close(), closeProcess())
	}, nil
}

type languageTests struct {
	engine        testingrpc.LanguageTestClient
	engineAddress string
	closeEngine   func() error
	cancel        chan bool
	handle        rpcutil.ServeHandle
	rootDir       string
	token         string
}

func (s *languageTests) Setup() error {
	if testing.Short() {
		return nil
	}
	var err error
	s.rootDir, err = os.MkdirTemp("", "pulumi-pcl-conformance-*")
	if err != nil {
		return err
	}
	ctx := context.Background()
	s.engineAddress, s.engine, s.closeEngine, err = runTestingHost(s.rootDir)
	if err != nil {
		return err
	}
	s.cancel = make(chan bool)
	s.handle, err = rpcutil.ServeWithOptions(rpcutil.ServeOptions{
		Init: func(srv *grpc.Server) error {
			host := newLanguageHost(s.engineAddress, "", "")
			pulumirpc.RegisterLanguageRuntimeServer(srv, host)
			converter := newConverterHost(s.engineAddress)
			pulumirpc.RegisterConverterServer(srv, converter)
			return nil
		},
		Cancel: s.cancel,
	})
	if err != nil {
		return err
	}
	prepare, err := s.engine.PrepareLanguageTests(ctx, &testingrpc.PrepareLanguageTestsRequest{
		LanguagePluginName:    "pcl",
		LanguagePluginTarget:  fmt.Sprintf("127.0.0.1:%d", s.handle.Port),
		TemporaryDirectory:    s.rootDir,
		SnapshotDirectory:     "./testdata",
		ConverterPluginTarget: fmt.Sprintf("127.0.0.1:%d", s.handle.Port),
	})
	if err != nil {
		return err
	}
	s.token = prepare.Token
	return nil
}

func (s *languageTests) Close() error {
	var err error
	if s.handle.Done != nil {
		close(s.cancel)
		err = errors.Join(err, <-s.handle.Done)
	}
	if s.closeEngine != nil {
		err = errors.Join(err, s.closeEngine())
	}
	if s.rootDir != "" {
		err = errors.Join(err, os.RemoveAll(s.rootDir))
	}
	return err
}

// Add test names here that are expected to fail and the reason why they are failing
var expectedFailures = map[string]string{
	"l1-config-missing":                  "PCL does not provide missing-configuration recovery commands",
	"l3-deferred-outputs":                "incorrectly detects cycle",
	"l2-resource-failure-source-context": "PCL does not capture resource stack traces",
}

func (s *languageTests) Run(t *testing.T, name string) {
	if testing.Short() {
		t.Skip("skipping language conformance tests in short mode")
	}
	t.Parallel()

	// Skip provider and policy tests, there are no plans to support these in PCL.
	if strings.HasPrefix(name, "provider-") {
		t.Skip("Skipping provider tests")
	}
	if strings.HasPrefix(name, "policy-") {
		t.Skip("Skipping policy tests")
	}
	if expected, ok := expectedFailures[name]; ok {
		t.Skipf("Skipping known failure: %s", expected)
	}

	result, err := s.engine.RunLanguageTest(t.Context(), &testingrpc.RunLanguageTestRequest{
		Token: s.token,
		Test:  name,
	}, grpc.MaxCallRecvMsgSize(1024*1024*1024))
	require.NoError(t, err)
	for _, msg := range result.Messages {
		t.Log(msg)
	}
	ptesting.LogIfVerbose(t, "stdout", result.Stdout)
	ptesting.LogIfVerbose(t, "stderr", result.Stderr)
	assert.True(t, result.Success)
}
