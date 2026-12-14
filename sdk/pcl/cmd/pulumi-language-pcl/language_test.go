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
	"os"
	"strings"
	"testing"

	"github.com/pulumi/pulumi/pkg/v3/testing/pulumi-test-language/runner"
	"github.com/pulumi/pulumi/pkg/v3/testing/pulumi-test-language/testmain"
	"github.com/pulumi/pulumi/pkg/v3/testing/pulumi-test-language/tests"
	ptesting "github.com/pulumi/pulumi/sdk/v3/go/common/testing"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/rpcutil"
	pulumirpc "github.com/pulumi/pulumi/sdk/v3/proto/go"
	testingrpc "github.com/pulumi/pulumi/sdk/v3/proto/go/testing"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
)

func TestMain(m *testing.M) {
	testmain.Register(m, &languageTests{})
}

type languageTests struct {
	engine  runner.LanguageTestServer
	cancel  chan bool
	handle  rpcutil.ServeHandle
	rootDir string
	token   string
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
	s.engine, err = runner.Start(ctx, tests.LanguageTestdata, tests.LanguageTests)
	if err != nil {
		return err
	}
	s.cancel = make(chan bool)
	s.handle, err = rpcutil.ServeWithOptions(rpcutil.ServeOptions{
		Init: func(srv *grpc.Server) error {
			host := newLanguageHost(s.engine.Address(), "", "")
			pulumirpc.RegisterLanguageRuntimeServer(srv, host)
			converter := newConverterHost(s.engine.Address())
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
	if s.engine != nil {
		s.engine.Cancel()
		err = errors.Join(err, s.engine.Done())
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
	})
	require.NoError(t, err)
	for _, msg := range result.Messages {
		t.Log(msg)
	}
	ptesting.LogIfVerbose(t, "stdout", result.Stdout)
	ptesting.LogIfVerbose(t, "stderr", result.Stderr)
	assert.True(t, result.Success)
}
