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

package stack

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/pulumi/pulumi/pkg/v3/backend/display"
	cmdBackend "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/backend"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/constrictor"
	"github.com/pulumi/pulumi/pkg/v3/resource/deploy"
	"github.com/pulumi/pulumi/pkg/v3/resource/stack"
	"github.com/pulumi/pulumi/pkg/v3/secrets"
	"github.com/pulumi/pulumi/pkg/v3/secrets/service"
	pkgWorkspace "github.com/pulumi/pulumi/pkg/v3/workspace"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/cmdutil"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/deepcopy"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
)

func newStackImportCmd(ws pkgWorkspace.Context, lm cmdBackend.LoginManager, sp secrets.Provider) *cobra.Command {
	var force bool
	var stripSecrets bool
	var file string
	var stackName string
	cmd := &cobra.Command{
		Use:   "import",
		Short: "Import a deployment from standard in into an existing stack",
		Long: "Import a deployment from standard in into an existing stack.\n" +
			"\n" +
			"A deployment that was exported from a stack using `pulumi stack export` and\n" +
			"hand-edited to correct inconsistencies due to failed updates, manual changes\n" +
			"to cloud resources, etc. can be reimported to the stack using this command.\n" +
			"The updated deployment will be read from standard in.\n" +
			"\n" +
			"Checkpoint files written by the DIY backend (e.g. stack history or backup files)\n" +
			"can also be imported directly.",
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			opts := display.Options{
				Color: cmdutil.GetGlobalColorization(),
			}
			diag := cmdutil.Diag()

			// Fetch the current stack and import a deployment.
			s, err := RequireStack(
				ctx,
				diag,
				ws,
				lm,
				stackName,
				LoadOnly,
				opts,
				"",
			)
			if err != nil {
				return err
			}

			// Read from stdin or a specified file
			reader := cmd.InOrStdin()
			if file != "" {
				reader, err = os.Open(file)
				if err != nil {
					return fmt.Errorf("could not open file: %w", err)
				}
			}

			// Read the checkpoint from stdin.  We decode this into a json.RawMessage so as not to lose any fields
			// sent by the server that the client CLI does not recognize (enabling round-tripping).
			deployment, err := readDeployment(reader)
			if err != nil {
				return err
			}

			// We do, however, now want to unmarshal the json.RawMessage into a real, typed deployment.  We do this so
			// we can check that the deployment doesn't contain resources from a stack other than the selected one. This
			// catches errors wherein someone imports the wrong stack's deployment (which can seriously hork things).
			snapshot, strippedSecrets, err := deserializeDeployment(ctx, deployment, sp, stripSecrets)
			if err != nil {
				err = stack.FormatDeploymentDeserializationError(err, s.Ref().Name().String())
				if stripSecrets {
					return err
				}
				if _, n, stripErr := deserializeDeployment(ctx, deployment, sp, true); stripErr == nil && n > 0 {
					return fmt.Errorf("%w\n\nThe secrets in this deployment could not be decrypted. "+
						"Export the source stack again with `pulumi stack export --show-secrets`, "+
						"or pass --strip-secrets to import the deployment without its encrypted secret values", err)
				}
				return err
			}

			// If this snapshot is using the service secret manager but for a _different_ stack, we need to
			// reconfigure it for the target stack we're importing into.
			if stripSecrets || (snapshot.SecretsManager != nil && snapshot.SecretsManager.Type() == service.Type) {
				var loadErr error
				project, _, loadErr := ws.ReadProject("")
				var ps *workspace.ProjectStack
				if loadErr == nil {
					ps, loadErr = LoadProjectStack(ctx, diag, project, s, "")
				}
				if loadErr != nil {
					// Default to an empty ProjectStack if we fail to load the existing one
					ps = &workspace.ProjectStack{}
				}
				oldConfig := deepcopy.Copy(ps).(*workspace.ProjectStack)

				sm, err := s.DefaultSecretManager(ctx, ps)
				if err != nil {
					return fmt.Errorf("could not create service secrets manager for stack %q: %w",
						s.Ref().String(), err)
				}
				snapshot.SecretsManager = sm

				// Handle if the configuration changed any of EncryptedKey, etc
				if needsSaveProjectStackAfterSecretManger(oldConfig, ps) {
					if loadErr != nil {
						return fmt.Errorf("could not load existing project stack to update secrets manager configuration: %w", loadErr)
					}
					if err = SaveProjectStack(ctx, s, ps, ""); err != nil {
						return fmt.Errorf("saving stack config: %w", err)
					}
				}
			}

			if err := SaveSnapshot(ctx, s, snapshot, force); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), "Import complete.")
			if strippedSecrets > 0 {
				fmt.Fprintf(cmd.ErrOrStderr(),
					"Removed %d encrypted secret value(s). Run `pulumi refresh` followed by `pulumi up` to restore them.\n",
					strippedSecrets)
			}
			return nil
		},
	}

	constrictor.AttachArguments(cmd, constrictor.NoArgs)

	cmd.PersistentFlags().StringVarP(
		&stackName, "stack", "s", "", "The name of the stack to operate on. Defaults to the current stack")
	cmd.PersistentFlags().BoolVarP(
		&force, "force", "f", false,
		"Force the import to occur, even if apparent errors are discovered beforehand (not recommended)")
	cmd.PersistentFlags().StringVarP(
		&file, "file", "", "", "A filename to read stack input from")
	cmd.PersistentFlags().BoolVar(
		&stripSecrets, "strip-secrets", false,
		"Replace encrypted secret values with null instead of decrypting them. Use this only when the "+
			"deployment's secrets can no longer be decrypted. Secret outputs that `pulumi refresh` cannot read "+
			"back from the provider are lost, and resources with secret inputs may be updated or replaced on the next "+
			"`pulumi up`",
	)

	return cmd
}

func readDeployment(reader io.Reader) (*apitype.UntypedDeployment, error) {
	var input struct {
		apitype.UntypedDeployment
		Checkpoint json.RawMessage `json:"checkpoint,omitempty"`
	}
	if err := json.NewDecoder(reader).Decode(&input); err != nil {
		return nil, err
	}

	deployment := input.UntypedDeployment
	if len(deployment.Deployment) == 0 && len(input.Checkpoint) > 0 {
		var checkpoint struct {
			Latest json.RawMessage `json:"latest,omitempty"`
		}
		if err := json.Unmarshal(input.Checkpoint, &checkpoint); err != nil {
			return nil, fmt.Errorf("could not read checkpoint: %w", err)
		}
		if len(checkpoint.Latest) == 0 {
			return nil, errors.New("checkpoint does not contain a deployment")
		}
		deployment.Deployment = checkpoint.Latest
	}
	return &deployment, nil
}

func deserializeDeployment(
	ctx context.Context, deployment *apitype.UntypedDeployment, sp secrets.Provider, stripSecrets bool,
) (*deploy.Snapshot, int, error) {
	stripped := 0
	if stripSecrets {
		raw, n, err := stripEncryptedSecrets(deployment.Deployment)
		if err != nil {
			return nil, 0, err
		}
		copied := *deployment
		copied.Deployment = raw
		deployment, stripped = &copied, n
	}
	v3deployment, err := stack.UnmarshalUntypedDeployment(ctx, deployment)
	if err != nil {
		return nil, 0, err
	}
	if stripSecrets {
		v3deployment.SecretsProviders = nil
	}
	snapshot, err := stack.DeserializeDeploymentV3(ctx, *v3deployment, sp)
	return snapshot, stripped, err
}

func stripEncryptedSecrets(raw json.RawMessage) (json.RawMessage, int, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, 0, err
	}

	count := 0
	value = stripEncryptedSecretsFromValue(value, &count)

	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, 0, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), count, nil
}

func stripEncryptedSecretsFromValue(value any, count *int) any {
	switch value := value.(type) {
	case []any:
		for i, elem := range value {
			value[i] = stripEncryptedSecretsFromValue(elem, count)
		}
	case map[string]any:
		if value[resource.SigKey] == resource.SecretSig {
			if ciphertext, ok := value["ciphertext"].(string); ok && ciphertext != "" {
				*count++
				return nil
			}
			return value
		}
		for key, elem := range value {
			value[key] = stripEncryptedSecretsFromValue(elem, count)
		}
	}
	return value
}
