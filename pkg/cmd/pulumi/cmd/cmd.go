// Copyright 2018, Pulumi Corporation.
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

package cmd

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/pkg/browser"

	"github.com/pulumi/pulumi/pkg/v3/backend/backenderr"
	"github.com/pulumi/pulumi/pkg/v3/backend/httpstate"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/agentauth"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/cloud"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/ui"
	"github.com/pulumi/pulumi/pkg/v3/engine"
	"github.com/pulumi/pulumi/pkg/v3/resource/stack/snapshot"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag/colors"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/cmdutil"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/env"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/result"
	"github.com/pulumi/pulumi/sdk/v3/go/common/version"
)

// Display an error to the user.
//
// DisplayErrorMessage respects [result.IsBail].
//
// DisplayErrorMessage adds additional error handling specific to the Pulumi CLI. This
// includes e.g. specific and more helpful messages in the case of decryption or snapshot
// integrity errors.
func DisplayErrorMessage(ctx context.Context, err error, stderr io.Writer) {
	err = processCmdErrors(ctx, err, stderr)
	cmdutil.DisplayErrorMessage(err)
}

// Processes errors that may be returned from commands, providing a central
// location to insert more human-friendly messages when certain errors occur, or
// to perform other type-specific handling.
func processCmdErrors(ctx context.Context, err error, stderr io.Writer) error {
	// If no error occurred, we have nothing to do.
	if err == nil {
		return nil
	}

	// If the error is a "bail" (that is, some expected error flow), then a
	// diagnostic or message will already have been reported. We can thus return
	// it in order to effect the exit code without printing the error message
	// again.
	if result.IsBail(err) {
		return err
	}

	// `pulumi api` errors have already had their structured envelope
	// written to stderr by runWithEnvelope, so suppress the generic
	// message print. ExitCodeFor still recovers the semantic exit code via
	// errors.AsType.
	if apiErr, ok := errors.AsType[*cloud.APIError](err); ok && apiErr.Silent {
		return result.BailError(err)
	}

	if isAuthRequiredError(err) {
		if message := agentauth.AuthRequiredMessage(ctx, time.Now()); message != "" {
			_, printErr := fmt.Fprint(stderr, message)
			contract.IgnoreError(printErr)
			return result.BailError(err)
		}
	} else {
		agentauth.MaybePrintClaimWarning(ctx, stderr)
	}

	// Other type-specific error handling.
	if de, ok := engine.AsDecryptError(err); ok {
		printDecryptError(*de)
		return nil
	} else if sie, ok := snapshot.AsSnapshotIntegrityError(err); ok {
		printSnapshotIntegrityError(err, *sie)

		// Having printed out a specific error, we don't want RunFunc to print out
		// the underlying message again. We do however want it to exit with a
		// non-zero exit code, so we return a BailError to satisfy both these needs.
		return result.BailError(err)
	} else if capErr, ok := errors.AsType[backenderr.WorkflowMinutesCapError](err); ok &&
		capErr.BillingURL != "" && cmdutil.Interactive() {
		cmdutil.DisplayErrorMessage(err)
		offerBillingPage(os.Stdin, stderr, capErr.BillingURL, browser.OpenURL)
		return result.BailError(err)
	}

	// In all other cases, return the unexpected error as-is for generic handling.
	return err
}

// offerBillingPage offers to open the billing page of an organization that has used its plan's workflow minutes, where
// it can start a trial or upgrade.
func offerBillingPage(stdin io.Reader, stderr io.Writer, billingURL string, open func(string) error) {
	prompt := colors.Highlight("Press <ENTER> to open the billing page in your browser, or Ctrl+C to exit",
		"<ENTER>", colors.SpecPrompt)
	_, printErr := fmt.Fprint(stderr, cmdutil.GetGlobalColorization().Colorize(prompt)+" ")
	contract.IgnoreError(printErr)
	if _, err := bufio.NewReader(stdin).ReadString('\n'); err != nil {
		return
	}
	if err := open(billingURL); err != nil {
		_, printErr = fmt.Fprintf(stderr, "Could not open a browser; visit %s\n", billingURL)
		contract.IgnoreError(printErr)
	}
}

func isAuthRequiredError(err error) bool {
	apiErr, ok := errors.AsType[*apitype.ErrorResponse](err)
	return errors.Is(err, backenderr.LoginRequiredError{}) ||
		errors.Is(err, httpstate.ErrUnauthorized) ||
		ok && apiErr.Code == http.StatusUnauthorized
}

// A type-specific handler for engine.DecryptErrors that prints out help text
// containing common causes of and possible resolutions for decryption errors.
func printDecryptError(e engine.DecryptError) {
	var buf bytes.Buffer
	writer := bufio.NewWriter(&buf)
	ui.Fprintf(writer, "failed to decrypt encrypted configuration value '%s': %s\n", e.Key, e.Err)
	ui.Fprintf(writer, ""+
		"This can occur when a secret is copied from one stack to another. Encryption of secrets is done per-stack and "+
		"it is not possible to share an encrypted configuration value across stacks.\n"+
		"\n"+
		"You can re-encrypt your configuration by running `pulumi config set %s [value] --secret` with your "+
		"new stack selected.\n"+
		"\n"+
		"refusing to proceed", e.Key)
	contract.IgnoreError(writer.Flush())
	cmdutil.Diag().Errorf(diag.RawMessage("" /*urn*/, buf.String()))
}

// Snapshot integrity errors are generally indicative of a serious bug in the
// Pulumi engine. This function is a type-specific handler for these errors that
// prints out a panic-like banner with information about the error and how to
// report it.
func printSnapshotIntegrityError(err error, sie snapshot.SnapshotIntegrityError) {
	var message strings.Builder
	message.WriteString(`The Pulumi CLI encountered a snapshot integrity error. This is a bug!

`)

	if sie.AutoRepairErr != nil {
		fmt.Fprintf(&message, "The Pulumi CLI attempted to automatically repair this error but was unable to\n"+
			"do so (%v). You can try to repair the snapshot by passing the `--disable-integrity-checking` flag."+
			"This will disable integrity checking on many Pulumi commands. This will allow you to execute "+
			"fine-grained repairs using e.g. `pulumi state remove`",
			sie.AutoRepairErr)
	} else {
		message.WriteString(`You can try to repair your snapshot as follows:

` + "* Using the `pulumi state repair` command." + ` This is the recommended approach.
  Run ` + "`pulumi state repair --help`" + ` for more information.
` + "* Passing the `--disable-integrity-checking` flag." + ` This will disable integrity
  checking on many Pulumi commands. This is riskier, but may allow you to
  execute fine-grained repairs using e.g. ` + "`pulumi state remove`" + `.
`)
	}

	message.WriteString(`
================================================================================
We would appreciate a report: https://github.com/pulumi/pulumi/issues/
`)

	if sie.Op == snapshot.SnapshotIntegrityRead && sie.Metadata == nil {
		message.WriteString(`
NOTE: This error occurred while reading a snapshot. This error was introduced by
a previous operation when it wrote the snapshot. If you have details about that
operation, please include them in your report as well.
`)
	}

	fmt.Fprintf(&message, `
Please provide all of the text below in your report.
================================================================================
Go Version:        %s
Go Compiler:       %s
Architecture:      %s
Operating System:  %s`,
		runtime.Version(),
		runtime.Compiler,
		runtime.GOARCH,
		runtime.GOOS)

	if sie.Op == snapshot.SnapshotIntegrityRead && sie.Metadata != nil {
		fmt.Fprintf(&message, `

Write Version:     %s
Write Command:     %s
Write Env Vars:    %s
Write Error:       %s

Read Version:      %s
Read Command:      %s
Read Env Vars:     %s
Read Error:        %s`,
			sie.Metadata.Version,
			sie.Metadata.Command,
			formatEnvVars(sie.Metadata.EnvVars),
			sie.Metadata.Error,
			version.Version,
			strings.Join(os.Args, " "),
			formatEnvVars(env.ConfiguredVariables()),
			err)
	} else {
		fmt.Fprintf(&message, `

Pulumi Version:    %s
Command:           %s
Env Vars:          %s
Error:             %s`,
			version.Version,
			strings.Join(os.Args, " "),
			formatEnvVars(env.ConfiguredVariables()),
			err)
	}

	fmt.Fprintf(&message, `

Stack Trace:

%s
`,
		string(sie.Stack))

	cmdutil.Diag().Errorf(diag.RawMessage("" /*urn*/, message.String()))
}

func formatEnvVars(envVars map[string]string) string {
	if len(envVars) == 0 {
		return "(none)"
	}
	parts := make([]string, 0, len(envVars))
	for k, v := range envVars {
		parts = append(parts, fmt.Sprintf("%s=%s", k, v))
	}
	return strings.Join(parts, ", ")
}
