// Copyright 2016, Pulumi Corporation.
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

package auth

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/pulumi/pulumi/pkg/v3/auth/credentialhelper"
	"github.com/pulumi/pulumi/pkg/v3/backend/httpstate"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/constrictor"
	pkgWorkspace "github.com/pulumi/pulumi/pkg/v3/workspace"
	"github.com/pulumi/pulumi/sdk/v3/go/common/env"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
)

func NewLogoutCmd(ws pkgWorkspace.Context) *cobra.Command {
	var cloudURL string
	var localMode bool
	var all bool
	var deleteCredentialsKey bool

	cmd := &cobra.Command{
		Use:   "logout",
		Short: "Log out of a Pulumi state backend",
		Long: "Log out of a Pulumi state backend.\n" +
			"\n" +
			"This command deletes the credentials stored on this machine for a single login. With no\n" +
			"arguments, it logs you out of the current backend:\n" +
			"\n" +
			"    $ pulumi logout\n" +
			"\n" +
			"You can be logged in to several backends at once. To choose one, pass its URL, written the\n" +
			"same way you wrote it when logging in:\n" +
			"\n" +
			"    $ pulumi logout https://api.pulumi.acmecorp.com\n" +
			"    $ pulumi logout s3://my-pulumi-state-bucket\n" +
			"\n" +
			"To log out of every backend at once, pass `--all`:\n" +
			"\n" +
			"    $ pulumi logout --all\n" +
			"\n" +
			"Stored credentials may be encrypted with a key kept in the OS credential store. That key is\n" +
			"shared by all your credentials files, so logging out keeps it. To delete it as well, add\n" +
			"`--delete-credentials-key` to `--all`:\n" +
			"\n" +
			"    $ pulumi logout --all --delete-credentials-key\n" +
			"\n" +
			"`--local` is a shortcut for `file://~`, matching `pulumi login --local`.\n",
		RunE: func(cmd *cobra.Command, args []string) error {
			logOutOfEverything := func() error {
				if err := deleteAllAccounts(cmd.Context(), false); err != nil {
					return err
				}
				fmt.Fprintln(cmd.OutOrStdout(),
					"Removed stored credentials that could no longer be decrypted; logged out of everything")
				return nil
			}
			if deleteCredentialsKey && !all {
				return errors.New("--delete-credentials-key requires --all")
			}

			// If a <cloud> was specified as an argument, use it.
			if len(args) > 0 {
				if cloudURL != "" || all {
					return errors.New("only one of --all, --cloud-url or argument URL may be specified, not both")
				}
				cloudURL = args[0]
			}

			// For local mode, store state by default in the user's home directory.
			if localMode {
				if cloudURL != "" {
					return errors.New("a URL may not be specified when --local mode is enabled")
				}
				cloudURL = "file://~"
			}

			var err error
			if all {
				err = deleteAllAccounts(cmd.Context(), deleteCredentialsKey)
				fmt.Fprintln(cmd.OutOrStdout(), "Logged out of everything")
			} else {
				if cloudURL == "" {
					if err := credentialhelper.ClearConfiguration(); err != nil && !workspace.IsUndecryptableCredentials(err) {
						return err
					}
					cwd, err := os.Getwd()
					if err != nil {
						return fmt.Errorf("getting current working directory: %w", err)
					}

					// Try to read the current project
					project, _, err := ws.ReadProject(cwd)
					if err != nil && !errors.Is(err, workspace.ErrProjectNotFound) {
						return err
					}

					cloudURL, err = pkgWorkspace.GetCurrentCloudURLWithAgentFallback(ws, env.Global(), project)
					if err != nil {
						// Removing everything does not require reading the file.
						if workspace.IsUndecryptableCredentials(err) {
							return logOutOfEverything()
						}
						return fmt.Errorf("could not determine current cloud: %w", err)
					}

					// Default to the default cloud URL. This means a `pulumi logout` will delete the
					// credentials for pulumi.com if there's no "current" user set in the credentials file.
					cloudURL = httpstate.ValueOrDefaultURL(ws, cloudURL)
				}

				err = deleteAccount(cmd.Context(), cloudURL)
				if workspace.IsUndecryptableCredentials(err) {
					return logOutOfEverything()
				}
				fmt.Fprintf(cmd.OutOrStdout(), "Logged out of %s\n", cloudURL)
			}

			return err
		},
	}

	constrictor.AttachArguments(cmd, &constrictor.Arguments{
		Arguments: []constrictor.Argument{
			{Name: "url"},
		},
		Required: 0,
	})

	cmd.PersistentFlags().BoolVar(&all, "all", false,
		"Log out of all backends")
	cmd.PersistentFlags().BoolVar(&deleteCredentialsKey, "delete-credentials-key", false,
		"Also delete the key that encrypts stored credentials from the OS credential store. "+
			"Encrypted credentials in every other PULUMI_HOME, PULUMI_CREDENTIALS_PATH and the agent "+
			"credentials file become unreadable. Requires --all")
	cmd.PersistentFlags().StringVarP(&cloudURL, "cloud-url", "c", "",
		"A cloud URL to log out of (defaults to the current backend)")
	cmd.PersistentFlags().BoolVarP(&localMode, "local", "l", false,
		"Log out of local-only mode (an alias for `file://~`)")

	return cmd
}

// deleteAllAccounts revokes the refresh tokens of and then removes user credentials and, in agent mode,
// any shared temporary agent credentials.
func deleteAllAccounts(ctx context.Context, deleteCredentialsKey bool) error {
	deleteUserAccounts := workspace.DeleteAllAccounts
	if deleteCredentialsKey {
		deleteUserAccounts = workspace.DeleteAllAccountsAndCredentialsKey
	}
	if creds, err := workspace.GetStoredCredentials(); err == nil {
		revokeRefreshTokens(ctx, creds)
	}
	if !workspace.AgentCredentialsFallbackEnabled() {
		return deleteUserAccounts()
	}
	if creds, err := workspace.GetAgentStoredCredentials(); err == nil {
		revokeRefreshTokens(ctx, creds)
	}
	if err := deleteUserAccounts(); err != nil {
		return workspace.DeleteAgentCredentials()
	}
	return workspace.DeleteAgentCredentials()
}

// deleteAccount revokes the refresh token of and then removes credentials for a cloud URL, falling back to
// shared temporary agent credentials when default credentials are unavailable.
func deleteAccount(ctx context.Context, cloudURL string) error {
	creds, err := workspace.GetStoredCredentials()
	// Tokenless backends, such as DIY backends, still belong to the default credential store.
	if !workspace.AgentCredentialsFallbackEnabled() || (err == nil && credentialsContainAccount(creds, cloudURL)) {
		if err == nil {
			httpstate.RevokeRefreshToken(ctx, cloudURL, creds.Accounts[cloudURL])
		}
		return workspace.DeleteAccount(cloudURL)
	}
	if agentCreds, err := workspace.GetAgentStoredCredentials(); err == nil {
		httpstate.RevokeRefreshToken(ctx, cloudURL, agentCreds.Accounts[cloudURL])
	}
	return workspace.DeleteAgentAccount(cloudURL)
}

// revokeRefreshTokens revokes the refresh tokens of all accounts in creds.
func revokeRefreshTokens(ctx context.Context, creds workspace.Credentials) {
	for cloudURL, account := range creds.Accounts {
		httpstate.RevokeRefreshToken(ctx, cloudURL, account)
	}
}

func credentialsContainAccount(creds workspace.Credentials, cloudURL string) bool {
	if creds.Current == cloudURL {
		return true
	}
	_, ok := creds.Accounts[cloudURL]
	return ok
}
