// Copyright 2025, Pulumi Corporation.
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
	"context"
	"fmt"
	"net"
	"net/http"
	netpprof "net/http/pprof"
	"os"
	"os/signal"
	"syscall"

	"github.com/pulumi/pulumi/sdk/v3/go/common/util/logging"
)

func InitPprofServer(ctx context.Context) {
	sigusr := make(chan os.Signal, 1)
	go func() {
		defer logging.Flush()

		<-sigusr

		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			logging.Errorf("could not start listener for pprof server: %s", err)
			return
		}
		addr := listener.Addr().(*net.TCPAddr)
		serverErr := make(chan error, 1)
		go func() {
			serverErr <- http.Serve(listener, pprofHandler(addr)) //nolint:gosec // G114
		}()

		u := fmt.Sprintf("http://localhost:%d/debug/pprof/", addr.Port)
		// Don't use logging.V here, we always want to create & write a log file here.
		logging.Infof("pprof server running on %s", u)
		logging.Flush() // Immediately flush after logging the URL so we don't have to wait for the periodic flush.

		select {
		case <-ctx.Done():
		case err := <-serverErr:
			logging.Errorf("pprof server error: %s", err)
		}
		if err := listener.Close(); err != nil {
			logging.Errorf("failed to close pprof listener: %s", err)
		}
	}()
	signal.Notify(sigusr, syscall.SIGUSR1)
}

func pprofHandler(addr *net.TCPAddr) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/debug/pprof/", netpprof.Index)
	mux.HandleFunc("/debug/pprof/cmdline", netpprof.Cmdline)
	mux.HandleFunc("/debug/pprof/profile", netpprof.Profile)
	mux.HandleFunc("/debug/pprof/symbol", netpprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", netpprof.Trace)

	loopback := addr.String()
	localhost := fmt.Sprintf("localhost:%d", addr.Port)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != loopback && r.Host != localhost {
			http.Error(w, "invalid Host", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	})
}
