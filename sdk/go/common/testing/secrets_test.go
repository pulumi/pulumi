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

package testing

import (
	"fmt"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
)

type outcome struct {
	Value   string
	Skipped string
	Failed  string
}

// recorder captures a skip or a failure instead of applying it to the real test.
type recorder struct {
	testing.TB
	outcome outcome
}

func (r *recorder) Helper() {}

func (r *recorder) Skipf(format string, args ...any) {
	r.outcome.Skipped = fmt.Sprintf(format, args...)
	runtime.Goexit()
}

func (r *recorder) Fatalf(format string, args ...any) {
	r.outcome.Failed = fmt.Sprintf(format, args...)
	runtime.Goexit()
}

func requireSecret(t *testing.T, name string) outcome {
	r := &recorder{TB: t}
	done := make(chan struct{})
	go func() {
		defer close(done)
		r.outcome.Value = RequireSecret(r, name)
	}()
	<-done
	return r.outcome
}

func TestRequireSecret(t *testing.T) {
	tests := []struct {
		name        string
		ci          string
		unavailable string
		secret      string
		expected    outcome
	}{
		{
			name:     "present",
			ci:       "true",
			secret:   "s3cr3t",
			expected: outcome{Value: "s3cr3t"},
		},
		{
			name:     "missing outside CI",
			expected: outcome{Skipped: "Skipping: TEST_SECRET is not set"},
		},
		{
			name:        "missing in CI without secrets",
			ci:          "true",
			unavailable: "true",
			expected:    outcome{Skipped: "Skipping: TEST_SECRET is not set (PULUMI_CI_SECRETS_UNAVAILABLE=true)"},
		},
		{
			name: "missing in CI",
			ci:   "true",
			expected: outcome{
				Failed: "TEST_SECRET is not set; set PULUMI_CI_SECRETS_UNAVAILABLE=true if CI cannot provide secrets",
			},
		},
		{
			name:        "missing in CI with secrets",
			ci:          "true",
			unavailable: "false",
			expected: outcome{
				Failed: "TEST_SECRET is not set; set PULUMI_CI_SECRETS_UNAVAILABLE=true if CI cannot provide secrets",
			},
		},
		{
			name:        "invalid value",
			ci:          "true",
			unavailable: "yes",
			expected:    outcome{Failed: `PULUMI_CI_SECRETS_UNAVAILABLE must be "true" or "false", got "yes"`},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("CI", tt.ci)
			t.Setenv(SecretsUnavailableEnvVar, tt.unavailable)
			t.Setenv("TEST_SECRET", tt.secret)
			assert.Equal(t, tt.expected, requireSecret(t, "TEST_SECRET"))
		})
	}
}
