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

package postgres

import (
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTableNameValidation(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"pulumi_state", "_state2", "my_schema.my_state"} {
		assert.True(t, tableNameRegexp.MatchString(name), name)
	}

	for _, name := range []string{
		"pulumi_state; DROP TABLE users",
		"pulumi_state WHERE true --",
		`"quoted"`,
		"a.b.c",
		"1state",
		"my-state",
	} {
		u := &url.URL{Scheme: "postgres", Host: "localhost", RawQuery: url.Values{"table": {name}}.Encode()}
		_, err := NewPostgresBucket(t.Context(), u)
		require.ErrorContains(t, err, "invalid table name", name)
	}
}
