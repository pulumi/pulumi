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

package rpcutil

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync"

	"github.com/pulumi/pulumi/sdk/v3/go/common/env"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/logging"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// AuthMode controls how a gRPC server treats requests that do not carry the expected run token.
type AuthMode int

const (
	// AuthModeDisable accepts all requests and logs unauthenticated ones at debug verbosity.
	AuthModeDisable AuthMode = iota
	// AuthModeWarn accepts all requests and warns once per server about unauthenticated ones.
	AuthModeWarn
	// AuthModeRequire rejects unauthenticated requests with codes.Unauthenticated.
	AuthModeRequire
)

func (m AuthMode) String() string {
	switch m {
	case AuthModeDisable:
		return "disable"
	case AuthModeWarn:
		return "warn"
	case AuthModeRequire:
		return "require"
	default:
		return fmt.Sprintf("AuthMode(%d)", int(m))
	}
}

// ParseAuthMode parses one of "disable", "warn" or "require" into an AuthMode.
func ParseAuthMode(s string) (AuthMode, error) {
	switch s {
	case "disable":
		return AuthModeDisable, nil
	case "warn":
		return AuthModeWarn, nil
	case "require":
		return AuthModeRequire, nil
	default:
		return AuthModeDisable, fmt.Errorf(
			"invalid gRPC auth mode %q: must be one of \"disable\", \"warn\" or \"require\"", s,
		)
	}
}

// AuthModeFromEnv returns the AuthMode configured via PULUMI_GRPC_AUTH, defaulting to AuthModeDisable.
func AuthModeFromEnv() (AuthMode, error) {
	v := env.GRPCAuth.Value()
	if v == "" {
		return AuthModeDisable, nil
	}
	return ParseAuthMode(v)
}

// NewRunToken returns a fresh random token suitable for authenticating gRPC traffic for a single run.
func NewRunToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// ProcessRunToken returns the run token shared by everything in this process. It reuses PULUMI_RPC_TOKEN if it is set,
// and otherwise mints a token and sets PULUMI_RPC_TOKEN so that child processes and in-process clients pick it up.
func ProcessRunToken() string {
	return processRunToken()
}

var processRunToken = sync.OnceValue(inheritedOrNewRunToken)

func inheritedOrNewRunToken() string {
	if token := env.RPCToken.Value(); token != "" {
		return token
	}
	token := NewRunToken()
	contract.IgnoreError(os.Setenv("PULUMI_RPC_TOKEN", token))
	return token
}

const (
	authMetadataKey = "authorization"
	bearerPrefix    = "Bearer "
)

type runTokenCredentials string

func (t runTokenCredentials) GetRequestMetadata(context.Context, ...string) (map[string]string, error) {
	if t == "" {
		return nil, nil
	}
	return map[string]string{authMetadataKey: bearerPrefix + string(t)}, nil
}

func (runTokenCredentials) RequireTransportSecurity() bool {
	return false
}

// AuthDialOptions returns dial options that attach token as a bearer token to every RPC. If token is empty, no token
// is sent and servers treat the RPCs as unauthenticated.
func AuthDialOptions(token string) []grpc.DialOption {
	return []grpc.DialOption{grpc.WithPerRPCCredentials(runTokenCredentials(token))}
}

// AuthServerInterceptors returns server options that validate the bearer token of every RPC against expected,
// handling unauthenticated requests according to mode. If expected is empty, no request can authenticate.
func AuthServerInterceptors(expected string, mode AuthMode) []grpc.ServerOption {
	a := &authenticator{expected: []byte(expected), mode: mode}
	return []grpc.ServerOption{
		grpc.ChainUnaryInterceptor(a.unary),
		grpc.ChainStreamInterceptor(a.stream),
	}
}

// AuthServerInterceptorsFromEnv returns AuthServerInterceptors for the token in PULUMI_RPC_TOKEN and the mode in
// PULUMI_GRPC_AUTH.
func AuthServerInterceptorsFromEnv() ([]grpc.ServerOption, error) {
	mode, err := AuthModeFromEnv()
	if err != nil {
		return nil, err
	}
	return AuthServerInterceptors(env.RPCToken.Value(), mode), nil
}

type authenticator struct {
	expected []byte
	mode     AuthMode
	warnOnce sync.Once
}

func (a *authenticator) unary(
	ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler,
) (any, error) {
	if err := a.authenticate(ctx, info.FullMethod); err != nil {
		return nil, err
	}
	return handler(ctx, req)
}

func (a *authenticator) stream(
	srv any, ss grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler,
) error {
	if err := a.authenticate(ss.Context(), info.FullMethod); err != nil {
		return err
	}
	return handler(srv, ss)
}

func (a *authenticator) authenticate(ctx context.Context, method string) error {
	problem := a.check(ctx)
	if problem == "" {
		return nil
	}

	switch a.mode {
	case AuthModeRequire:
		return status.Errorf(codes.Unauthenticated, "%s run token", problem)
	case AuthModeWarn:
		a.warnOnce.Do(func() {
			logging.Warningf("accepting gRPC request with %s run token for %s", problem, method)
		})
	case AuthModeDisable:
		slog.Info("accepting unauthenticated gRPC request", "problem", problem, "method", method)
	}
	return nil
}

func (a *authenticator) check(ctx context.Context) string {
	md, _ := metadata.FromIncomingContext(ctx)
	values := md.Get(authMetadataKey)
	if len(values) == 0 {
		return "missing"
	}
	token, ok := strings.CutPrefix(values[0], bearerPrefix)
	if len(values) != 1 || !ok || len(a.expected) == 0 || subtle.ConstantTimeCompare([]byte(token), a.expected) != 1 {
		return "invalid"
	}
	return ""
}
