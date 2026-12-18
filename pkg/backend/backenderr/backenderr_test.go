// Copyright 2019, Pulumi Corporation.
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

package backenderr

import (
	"testing"

	"github.com/pulumi/pulumi/pkg/v3/registry"
	"github.com/stretchr/testify/assert"
)

func TestNotFoundErrorIs(t *testing.T) {
	t.Parallel()
	assert.ErrorIs(t, ErrNotFound, registry.ErrNotFound)
}

func TestAccountLockedErrorMessage(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		err  AccountLockedError
		want string
	}{
		{
			name: "server message",
			err:  AccountLockedError{Message: "Your account is locked. Please contact support."},
			want: "Your account is locked. Please contact support.",
		},
		{
			name: "server message with support link",
			err: AccountLockedError{
				Message:    "Your account is locked. Please contact support.",
				SupportURL: "https://www.pulumi.com/support/",
			},
			want: "Your account is locked. Please contact support https://www.pulumi.com/support/",
		},
		{
			name: "no server message",
			err:  AccountLockedError{},
			want: "your account is locked; please contact support",
		},
		{
			name: "no server message with support link",
			err:  AccountLockedError{SupportURL: "https://www.pulumi.com/support/"},
			want: "your account is locked; please contact support https://www.pulumi.com/support/",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, tt.err.Error())
		})
	}
}
