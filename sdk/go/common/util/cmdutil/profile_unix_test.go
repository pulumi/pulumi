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

//go:build !windows && !js

package cmdutil

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestPprofHandlerHost(t *testing.T) {
	t.Parallel()

	handler := pprofHandler(&net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 12345})
	for _, tt := range []struct {
		host string
		want int
	}{
		{"localhost:12345", http.StatusOK},
		{"127.0.0.1:12345", http.StatusOK},
		{"example.org:12345", http.StatusForbidden},
		{"localhost.example.org:12345", http.StatusForbidden},
		{"localhost:12346", http.StatusForbidden},
		{"127.0.0.1", http.StatusForbidden},
	} {
		req := httptest.NewRequest(http.MethodGet, "/debug/pprof/", nil)
		req.Host = tt.host
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		assert.Equal(t, tt.want, rec.Code, "Host: %s", tt.host)
	}
}
