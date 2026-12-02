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
	"os"
	"testing"
)

// SecretsUnavailableEnvVar names the environment variable that CI sets to "true" when it cannot give secrets to
// tests, for example on pull requests from forks.
const SecretsUnavailableEnvVar = "PULUMI_CI_SECRETS_UNAVAILABLE" //nolint:gosec // An env var name, not a credential.

// SecretUnavailablef stops t because a secret or credential that the test needs is missing.
//
// Outside of CI (CI is not "true"), it skips t. In CI, it skips t only when PULUMI_CI_SECRETS_UNAVAILABLE is
// "true", and fails t otherwise, so that a missing secret cannot silently disable a test.
func SecretUnavailablef(t testing.TB, format string, args ...any) {
	t.Helper()

	msg := fmt.Sprintf(format, args...)
	if os.Getenv("CI") != "true" {
		t.Skipf("Skipping: %s", msg)
	}
	switch v := os.Getenv(SecretsUnavailableEnvVar); v {
	case "true":
		t.Skipf("Skipping: %s (%s=true)", msg, SecretsUnavailableEnvVar)
	case "", "false":
		t.Fatalf("%s; set %s=true if CI cannot provide secrets", msg, SecretsUnavailableEnvVar)
	default:
		t.Fatalf("%s must be \"true\" or \"false\", got %q", SecretsUnavailableEnvVar, v)
	}
}

// RequireSecret returns the value of the environment variable name. If the variable is empty, RequireSecret calls
// SecretUnavailablef.
func RequireSecret(t testing.TB, name string) string {
	t.Helper()

	v := os.Getenv(name)
	if v == "" {
		SecretUnavailablef(t, "%s is not set", name)
	}
	return v
}
