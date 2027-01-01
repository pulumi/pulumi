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

// Package testmain registers language conformance cases as top-level Go tests.
// Registration uses the compiled-in catalog without starting a language host or
// conformance server. Register runs the original Go test runner and manages the
// language's shared setup and teardown.
//
// This package relies on the private layout of testing.M. It supports Go 1.26
// and Go 1.27, and rejects other versions rather than silently dropping tests.
package testmain

import (
	"errors"
	"fmt"
	"go/version"
	"os"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"unicode"

	"github.com/pulumi/pulumi/pkg/v3/testing/pulumi-test-language/tests"
)

// Language supplies the shared fixtures and per-case execution of a conformance suite.
// Register manages its lifetime, including when tests run in parallel or repeat.
type Language interface {
	// Setup is called once, before the first selected language test. An error fails
	// each selected language test without calling Run; ordinary tests are unaffected.
	Setup() error

	// Run executes one case after Setup has succeeded. It may use t.Parallel,
	// t.Skip, and t.Cleanup normally, and may be called repeatedly with the same name.
	Run(t *testing.T, name string)

	// Close is called once after all tests finish if Setup was called, even if
	// Setup failed. It must handle partially initialized fixtures. An error fails
	// the process without changing the individual results of completed tests.
	Close() error
}

// Register adds the public conformance cases to m, runs m.Run once, and closes
// language if setup was attempted. Call it from TestMain instead of m.Run.
// Ordinary tests, benchmarks, examples, and fuzz targets remain registered.
//
// Setup is lazy: listing tests or selecting only ordinary tests calls neither
// Setup nor Close. Shared fixtures remain alive through all tests and repetitions.
// Forced process termination, including Go test timeouts and unrecovered panics,
// prevents cleanup just as it does for other TestMain teardown.
//
// Register returns on success. Registration errors, failing tests, and Close
// errors are printed to stderr and terminate the process with exit code 1.
func Register(m *testing.M, language Language) {
	if err := registerOrError(m, language); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1) //nolint:noosexit // Register is the TestMain entry point and owns its failure exit.
	}
}

func registerOrError(m *testing.M, language Language) (err error) {
	if language == nil {
		return errors.New("testmain: language must not be nil")
	}
	suite := languageSuite{language: language}
	if err := register(m, languageTestNames(), suite.run, runtime.Version()); err != nil {
		return err
	}
	defer func() {
		if suite.setupCalled {
			if closeErr := language.Close(); closeErr != nil {
				err = errors.Join(err, fmt.Errorf("testmain: close language: %w", closeErr))
			}
		}
	}()
	if code := m.Run(); code != 0 {
		return fmt.Errorf("testmain: tests failed with exit code %d", code)
	}
	return nil
}

type languageSuite struct {
	language    Language
	setupOnce   sync.Once
	setupCalled bool
	setupErr    error
}

func (suite *languageSuite) run(t *testing.T, name string) {
	t.Helper()
	suite.setupOnce.Do(func() {
		suite.setupCalled = true
		suite.setupErr = suite.language.Setup()
	})
	if suite.setupErr != nil {
		t.Errorf("language setup failed: %v", suite.setupErr)
		return
	}
	suite.language.Run(t, name)
}

func languageTestNames() []string {
	names := make([]string, 0, len(tests.LanguageTests))
	for name := range tests.LanguageTests {
		if !strings.HasPrefix(name, "internal-") {
			names = append(names, name)
		}
	}
	return names
}

func register(m *testing.M, names []string, run func(*testing.T, string), goVersion string) error {
	if run == nil {
		return errors.New("testmain: run callback must not be nil")
	}
	registered, err := registeredTests(m, goVersion)
	if err != nil {
		return err
	}

	seen := make(map[string]bool, len(*registered)+len(names))
	for _, test := range *registered {
		seen[test.Name] = true
	}
	added := make([]testing.InternalTest, 0, len(names))
	for _, name := range names {
		if name == "" || strings.ContainsRune(name, '/') || strings.ContainsFunc(name, func(r rune) bool {
			return unicode.IsSpace(r) || !unicode.IsPrint(r)
		}) {
			return fmt.Errorf("testmain: invalid top-level test name %q", name)
		}
		if seen[name] {
			return fmt.Errorf("testmain: test %q is already registered", name)
		}
		seen[name] = true
		added = append(added, testing.InternalTest{
			Name: name,
			F:    func(t *testing.T) { run(t, name) },
		})
	}
	slices.SortFunc(added, func(a, b testing.InternalTest) int { return strings.Compare(a.Name, b.Name) })
	*registered = append(*registered, added...)
	return nil
}

// registeredTests is the only access to testing.M internals. Keep the version
// allowlist and subprocess compatibility tests in sync when upgrading Go.
func registeredTests(m *testing.M, goVersion string) (*[]testing.InternalTest, error) {
	switch version.Lang(goVersion) {
	case "go1.26", "go1.27":
	default:
		return nil, fmt.Errorf("testmain: unsupported Go version %q; supported versions are Go 1.26 and Go 1.27",
			goVersion)
	}
	if m == nil {
		return nil, errors.New("testmain: testing.M must not be nil")
	}
	value := reflect.ValueOf(m).Elem()
	field := value.FieldByName("tests")
	numRun := value.FieldByName("numRun")
	if !field.IsValid() || field.Type() != reflect.TypeFor[[]testing.InternalTest]() || !field.CanAddr() ||
		!numRun.IsValid() || numRun.Kind() != reflect.Int {
		return nil, fmt.Errorf("testmain: unsupported testing.M layout in %s", goVersion)
	}
	if numRun.Int() != 0 {
		return nil, errors.New("testmain: register tests before calling testing.M.Run")
	}
	// Use the checked field's address, not a copied struct layout or hard-coded offset.
	return (*[]testing.InternalTest)(field.Addr().UnsafePointer()), nil
}
