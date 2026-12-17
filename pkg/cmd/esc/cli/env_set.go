// Copyright 2023, Pulumi Corporation.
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

package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/ccojocar/zxcvbn-go"
	"github.com/spf13/cobra"
	"golang.org/x/term"
	"gopkg.in/yaml.v3"

	"github.com/pulumi/pulumi/sdk/v3/go/common/esc/syntax/encoding"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
)

func newEnvSetCmd(env *envCommand) *cobra.Command {
	var secret bool
	var plaintext bool
	var rawString bool
	var draft string
	var reason string
	var output string
	var file string

	cmd := &cobra.Command{
		Use:   "set [<org-name>/][<project-name>/]<environment-name> <path> [value]",
		Args:  cobra.RangeArgs(1, 3),
		Short: "Set a value within an environment.",
		Long: "Set a value within an environment\n" +
			"\n" +
			"This command fetches the current definition for the named environment and modifies a\n" +
			"value within it. The path to the value to set is a Pulumi property path. The value\n" +
			"is interpreted as YAML.\n" +
			"\n" +
			"When --secret is used and no value is provided, the CLI will interactively prompt\n" +
			"for the value with masked input, keeping the secret out of shell history.\n",
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()

			format, err := parseOutputFormat(output)
			if err != nil {
				return err
			}

			if err := env.esc.getCachedClient(ctx); err != nil {
				return err
			}

			ref, args, err := env.getExistingEnvRef(ctx, args)
			if err != nil {
				return err
			}
			if ref.version != "" {
				return errors.New("the set command does not accept versions")
			}

			switch {
			case file == "" && len(args) < 2 && !secret:
				return errors.New("expected a path and a value")
			// when --secret is passed without a path
			case file == "" && len(args) < 1:
				return errors.New("expected a path and a value")
			case file != "" && len(args) < 1:
				return errors.New("expected a path")
			}

			path, err := resource.ParsePropertyPath(args[0])
			if err != nil {
				return fmt.Errorf("invalid path: %w", err)
			}
			if len(path) == 0 {
				return errors.New("path must contain at least one element")
			}

			var input string
			if file != "" {
				var content []byte
				switch file {
				case "-":
					content, err = io.ReadAll(env.esc.stdin)
					if err != nil {
						return fmt.Errorf("could not read from stdin: %w", err)
					}
				default:
					content, err = env.esc.fs.ReadFile(file)
					if err != nil {
						return fmt.Errorf("could not read file: %w", err)
					}
				}

				if !utf8.Valid(content) {
					return errors.New("file content must be valid UTF-8")
				}

				input = string(content)
			} else if len(args) < 2 && secret {
				// When --secret is used without a value argument, prompt interactively.
				input, err = readSecret(env.esc.stdin, env.esc.stderr)
				if err != nil {
					return err
				}
			} else {
				input = args[1]
			}

			var yamlValue yaml.Node
			if rawString {
				yamlValue.SetString(input)
				if mustEscape := strings.ContainsFunc(input, func(r rune) bool { return !strconv.IsPrint(r) }); mustEscape {
					yamlValue.Style = yaml.DoubleQuotedStyle
				}
			} else {
				if err := yaml.Unmarshal([]byte(input), &yamlValue); err != nil {
					return fmt.Errorf("invalid value: %w", err)
				}
				if len(yamlValue.Content) == 0 {
					// This can happen when the value is empty (e.g. when "" is present on the command line). Treat this
					// as the empty string.
					err = yaml.Unmarshal([]byte(`""`), &yamlValue)
					contract.IgnoreError(err)
				}
				yamlValue = *yamlValue.Content[0]
			}

			if looksLikeSecret(path, yamlValue) && !secret && !plaintext {
				return errors.New(
					"value looks like a secret; rerun with --secret to mark it as such, or --plaintext if you meant to leave it as plaintext", //nolint:lll
				)
			}
			if secret {
				if yamlValue.Kind == yaml.ScalarNode && yamlValue.Tag != "!!str" {
					err = yaml.Unmarshal([]byte(strconv.Quote(strings.TrimRight(input, "\r\n"))), &yamlValue)
					if err != nil {
						return fmt.Errorf(
							"internal error decoding value; try surrounding the argument in both single and double quotes (e.g. '\"foo\"') (%w)", //nolint:lll
							err,
						)
					}
					yamlValue = *yamlValue.Content[0]
				}

				bytes, err := yaml.Marshal(map[string]yaml.Node{"fn::secret": yamlValue})
				if err != nil {
					return fmt.Errorf("internal error: marshaling secret: %w", err)
				}
				if err = yaml.Unmarshal(bytes, &yamlValue); err != nil {
					return fmt.Errorf("internal error: marshaling secret: %w", err)
				}
				yamlValue = *yamlValue.Content[0]
			}

			var def []byte
			var tag string
			if draft != "" && draft != "new" {
				def, tag, err = env.esc.client.GetEnvironmentDraft(
					ctx,
					ref.orgName,
					ref.projectName,
					ref.envName,
					draft,
				)
				if err != nil {
					return fmt.Errorf("getting environment draft definition: %w", err)
				}
			} else {
				def, tag, _, err = env.esc.client.GetEnvironment(ctx, ref.orgName, ref.projectName, ref.envName, "", false)
				if err != nil {
					return fmt.Errorf("getting environment definition: %w", err)
				}
			}

			var docNode yaml.Node
			if err := yaml.Unmarshal(def, &docNode); err != nil {
				return fmt.Errorf("unmarshaling environment definition: %w", err)
			}
			if docNode.Kind != yaml.DocumentNode {
				docNode = yaml.Node{
					Kind:    yaml.DocumentNode,
					Content: []*yaml.Node{{}},
				}
			}

			if path[0] == "imports" {
				_, err = encoding.YAMLSyntax{Node: &docNode}.Set(nil, path, yamlValue)
			} else {
				valuesNode, ok := encoding.YAMLSyntax{Node: &docNode}.Get(resource.PropertyPath{"values"})
				if !ok {
					valuesNode, err = encoding.YAMLSyntax{Node: &docNode}.Set(nil, resource.PropertyPath{"values"}, yaml.Node{
						Kind: yaml.MappingNode,
					})
					if err != nil {
						return fmt.Errorf("internal error: %w", err)
					}
				}
				_, err = encoding.YAMLSyntax{Node: valuesNode}.Set(nil, path, yamlValue)
			}
			if err != nil {
				return err
			}

			newYAML, err := yaml.Marshal(docNode.Content[0])
			if err != nil {
				return fmt.Errorf("marshaling definition: %w", err)
			}

			diags, err := env.esc.updateEnvironment(ctx, ref, draft, reason, newYAML, tag, "", format)
			if err != nil {
				return err
			}

			if len(diags) != 0 {
				return env.writePropertyEnvironmentDiagnostics(env.esc.stderr, diags)
			}

			return nil
		},
	}

	cmd.Flags().BoolVar(
		&secret, "secret", false,
		"true to mark the value as secret")
	cmd.Flags().BoolVar(
		&plaintext, "plaintext", false,
		"true to leave the value in plaintext")
	cmd.Flags().BoolVar(
		&rawString, "string", false,
		"true to treat the value as a string rather than attempting to parse it as YAML")
	cmd.Flags().
		StringVarP(&file, "file", "f", "", "If set, the value is read from the specified file. Pass `-` to read from standard input.") //nolint:lll
	cmd.Flags().StringVar(
		&draft, "draft", "",
		"set flag without a value (--draft) to create a draft rather than saving changes directly. --draft=<change-request-id> to update an existing change request.") //nolint:lll
	// Allow no value to be specified with the flag and create a new change request in that case
	cmd.Flag("draft").NoOptDefVal = "new"
	cmd.Flags().StringVar(&reason, "reason", "", "the description for the change request created by --draft")
	addOutputFlag(cmd, &output)

	return cmd
}

// readSecret prompts the user for a secret value. If stdin is a terminal, it reads
// without echoing the input. Otherwise, it reads a line from stdin.
func readSecret(stdin io.Reader, stderr io.Writer) (string, error) {
	if f, ok := stdin.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		fmt.Fprint(stderr, "Enter your secret value: ")
		secret, err := term.ReadPassword(int(f.Fd()))
		fmt.Fprintln(stderr)
		if err != nil {
			return "", fmt.Errorf("reading secret: %w", err)
		}
		return string(secret), nil
	}

	// Non-interactive: read a single line from stdin.
	reader := bufio.NewReader(stdin)
	line, err := reader.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", fmt.Errorf("reading secret from stdin: %w", err)
	}
	return strings.TrimSuffix(line, "\n"), nil
}

// keyPattern is the regular expression a configuration key must match before we check (and error) if we think
// it is a password
var keyPattern = regexp.MustCompile("(?i)passwd|pass|password|pwd|secret|token")

const (
	// maxEntropyCheckLength is the maximum length of a possible secret for entropy checking.
	maxEntropyCheckLength = 16
	// entropyThreshold is the total entropy threshold a potential secret needs to pass before being flagged.
	entropyThreshold = 80.0
	// entropyCharThreshold is the per-char entropy threshold a potential secret needs to pass before being flagged.
	entropyPerCharThreshold = 3.0
)

// looksLikeSecret returns true if a configuration value "looks" like a secret. This is always going to be a heuristic
// that suffers from false positives, but is better (a) than our prior approach of unconditionally printing a warning
// for all plaintext values, and (b)  to be paranoid about such things. Inspired by the gas linter and securego project.
func looksLikeSecret(path resource.PropertyPath, n yaml.Node) bool {
	if n.Kind != yaml.ScalarNode || n.Tag != "!!str" {
		return false
	}
	v := n.Value

	key, ok := path[len(path)-1].(string)
	if !ok || !keyPattern.MatchString(key) {
		return false
	}

	if len(v) > maxEntropyCheckLength {
		v = v[:maxEntropyCheckLength]
	}

	// Compute the strength use the resulting entropy to flag whether this looks like a secret.
	info := zxcvbn.PasswordStrength(v, nil)
	entropyPerChar := info.Entropy / float64(len(v))
	return info.Entropy >= entropyThreshold ||
		(info.Entropy >= (entropyThreshold/2) && entropyPerChar >= entropyPerCharThreshold)
}
