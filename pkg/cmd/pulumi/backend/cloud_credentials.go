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

package backend

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/pulumi/pulumi/pkg/v3/backend/httpstate"
	pkgWorkspace "github.com/pulumi/pulumi/pkg/v3/workspace"
	"github.com/pulumi/pulumi/sdk/v3/go/common/env"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
)

// PluginCloudCredentialEnv resolves helper, environment, or stored credentials for a new plugin context.
func PluginCloudCredentialEnv(
	ctx context.Context, ws pkgWorkspace.Context, lm LoginManager, project *workspace.Project,
) (map[string]string, error) {
	if project == nil {
		var err error
		project, _, err = ws.ReadProject("")
		if err != nil && !errors.Is(err, workspace.ErrProjectNotFound) {
			return nil, err
		}
	}
	url, err := pkgWorkspace.GetCurrentCloudURLWithAgentFallback(ws, env.Global(), project)
	if err != nil {
		return nil, fmt.Errorf("could not get cloud url: %w", err)
	}
	if url == "" && workspace.AgentCredentialsFallbackEnabled() {
		if creds, err := workspace.GetAgentStoredCredentials(); err == nil {
			url = creds.Current
		}
	}
	session := lm.CredentialHelperSession()
	url, _, err = prepareBackend(ctx, session, ws, url, false)
	if err != nil {
		return nil, err
	}
	if credentials := session.Lookup(url).PluginEnv(); credentials != nil {
		return credentials, nil
	}
	return pulumiCloudCredentialEnv(ctx, env.Global(), url), nil
}

// pulumiCloudCredentialEnv resolves the Pulumi Cloud API address and token passed to plugins.
// It returns nil for non-cloud backends and when logged out. A stored token is refreshed first, since
// plugins cannot refresh it themselves.
func pulumiCloudCredentialEnv(ctx context.Context, store env.Env, url string) map[string]string {
	if !strings.HasPrefix(url, "https://") && !strings.HasPrefix(url, "http://") {
		return nil
	}

	token := store.GetString(env.AccessToken)
	if token == "" {
		if account, _, err := workspace.GetAccountWithAgentFallback(url); err == nil {
			if fresh, err := httpstate.RefreshAccount(ctx, url, account); err != nil {
				slog.InfoContext(ctx, "could not refresh the access token passed to plugins", "url", url, "err", err)
			} else {
				account = fresh
			}
			token = account.AccessToken
		}
	}
	if token == "" {
		return nil
	}

	return map[string]string{
		env.APIURL.Var().Name():      url,
		env.AccessToken.Var().Name(): token,
	}
}
