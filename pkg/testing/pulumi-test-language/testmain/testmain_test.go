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

package testmain

import (
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulumi/pulumi/pkg/v3/testing/pulumi-test-language/tests"
)

func TestRegisterCatalog(t *testing.T) {
	t.Parallel()
	m := new(testing.M)
	called := false
	require.NoError(t, register(m, languageTestNames(), func(*testing.T, string) { called = true }, runtime.Version()))
	assert.False(t, called, "registration must not run a case or initialize its fixtures")
	registered, err := registeredTests(m, runtime.Version())
	require.NoError(t, err)
	names := make([]string, 0, len(*registered))
	for _, test := range *registered {
		names = append(names, test.Name)
		assert.Contains(t, tests.LanguageTests, test.Name)
	}
	for name := range tests.LanguageTests {
		if !strings.HasPrefix(name, "internal-") {
			assert.Contains(t, names, name)
		}
	}
	assert.Contains(t, names, "l2-large-string")
	assert.NotContains(t, names, "internal-bad-schema")
	assert.IsIncreasing(t, names)
	require.ErrorContains(t, registerOrError(m, noopLanguage{}), "already registered")
	require.Len(t, *registered, len(names), "duplicate registration must not change the registry")
}

func TestRegisterNames(t *testing.T) {
	t.Parallel()
	m := new(testing.M)
	run := func(t *testing.T, name string) {
		t.Helper()
		assert.Equal(t, t.Name()[len("TestRegisterNames/"):], name)
	}
	require.NoError(t, register(m, []string{"TestNormal"}, run, runtime.Version()))
	require.NoError(t, register(m, []string{"l2-large-string", "l1-empty"}, run, runtime.Version()))
	registered, err := registeredTests(m, runtime.Version())
	require.NoError(t, err)
	require.Len(t, *registered, 3)
	assert.Equal(t, "TestNormal", (*registered)[0].Name)
	assert.Equal(t, "l1-empty", (*registered)[1].Name)
	assert.Equal(t, "l2-large-string", (*registered)[2].Name)
	for _, test := range *registered {
		t.Run(test.Name, func(t *testing.T) {
			t.Parallel()
			test.F(t)
		})
	}
}

func TestRegisterRejectsInvalidNames(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"", "with/slash", "with space", "with\nnewline", "with\x00nul"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := new(testing.M)
			require.ErrorContains(t, register(m, []string{"l1-empty", name}, func(*testing.T, string) {},
				runtime.Version()), "invalid top-level test name")
			registered, err := registeredTests(m, runtime.Version())
			require.NoError(t, err)
			assert.Empty(t, *registered, "a validation error must not partially register tests")
		})
	}
}

func TestRegisterRejectsDuplicateNames(t *testing.T) {
	t.Parallel()
	m := new(testing.M)
	require.ErrorContains(t, register(m, []string{"l1-empty", "l1-empty"}, func(*testing.T, string) {},
		runtime.Version()), `test "l1-empty" is already registered`)
	registered, err := registeredTests(m, runtime.Version())
	require.NoError(t, err)
	assert.Empty(t, *registered)
}

func TestRegisterArguments(t *testing.T) {
	t.Parallel()
	require.ErrorContains(t, registerOrError(new(testing.M), nil), "language must not be nil")
	require.ErrorContains(t, registerOrError(nil, noopLanguage{}), "testing.M must not be nil")
}

type noopLanguage struct{}

func (noopLanguage) Setup() error           { return nil }
func (noopLanguage) Run(*testing.T, string) {}
func (noopLanguage) Close() error           { return nil }

func TestGoVersionGuard(t *testing.T) {
	t.Parallel()
	for _, version := range []string{"go1.25.0", "go1.28.0", "unknown"} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			_, err := registeredTests(new(testing.M), version)
			require.ErrorContains(t, err, "unsupported Go version")
		})
	}
}
