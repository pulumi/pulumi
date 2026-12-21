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

package policy

import (
	"bytes"
	"io"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	cloudapitype "github.com/pulumi/pulumi-cloud-sdk/go/apitype"
	esc_client "github.com/pulumi/pulumi/pkg/v3/cmd/esc/cli/client"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag/colors"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/cmdutil"
)

const approvalCRID = "fa8258ae-1124-4cdc-98c8-6a6a2f6a2fc5"

func sampleExceptionRequest() cloudapitype.CreatePolicyExceptionRequest {
	return cloudapitype.CreatePolicyExceptionRequest{
		PolicyPack: "aws-security",
		Reason:     "Logs are public by design",
		Match: []apitype.PolicyExceptionMatch{
			{Policies: []string{"s3-no-public-read"}, Targets: []string{logsURN}},
		},
		ExpiresInSeconds: new(int64(7 * 24 * 3600)),
	}
}

// gateWith returns a gate that needs two approvals and has the given approvers.
func gateWith(approvers ...string) esc_client.ChangeRequestGateEvaluation {
	users := make([]esc_client.ChangeRequestUser, len(approvers))
	for i, a := range approvers {
		users[i] = esc_client.ChangeRequestUser{GithubLogin: a}
	}
	return esc_client.ChangeRequestGateEvaluation{
		Satisfied: len(approvers) >= 2,
		ApplicableGates: []esc_client.ChangeGateEvaluation{{
			Name:      "Exceptions",
			Satisfied: len(approvers) >= 2,
			RuleDetails: esc_client.ChangeGateRuleEvaluation{
				RuleType: "approval_required", RequiredApprovals: 2, Approvers: users,
			},
		}},
	}
}

// runApprovalCmd runs a `policy exception approval` subcommand against the mock.
func runApprovalCmd(
	t *testing.T, newCmd func(policyExceptionClientFactory) *cobra.Command, c *mockPolicyExceptionClient,
	args ...string,
) (string, string, error) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	cmd := newCmd(stubPolicyExceptionFactory(c, "acme"))
	cmd.SetArgs(args)
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	cmd.SilenceUsage, cmd.SilenceErrors = true, true
	err := cmd.ExecuteContext(t.Context())
	return stdout.String(), stderr.String(), err
}

// None of the commands act on a change request for something else.
func TestPolicyExceptionApprovalOtherEntityTypes(t *testing.T) {
	t.Parallel()

	c := &mockPolicyExceptionClient{crEntityType: "environment"}
	for _, tc := range []struct {
		newCmd func(policyExceptionClientFactory) *cobra.Command
		args   []string
	}{
		{newPolicyExceptionApprovalGetCmd, nil},
		{newPolicyExceptionApprovalApproveCmd, []string{"--yes"}},
		{newPolicyExceptionApprovalCloseCmd, []string{"--yes"}},
		{newPolicyExceptionApprovalUnapproveCmd, nil},
		{newPolicyExceptionApprovalCommentCmd, []string{"-m", "x"}},
		{newPolicyExceptionApprovalLogCmd, nil},
	} {
		_, _, err := runApprovalCmd(t, tc.newCmd, c, append([]string{approvalCRID}, tc.args...)...)
		assert.EqualError(t, err, "change request "+approvalCRID+" isn't a policy exception request; "+
			"use `pulumi env approval` for environment change requests")
	}
	assert.Empty(t, c.gotReviews)
}

func TestPolicyExceptionTextEscapesControlCharacters(t *testing.T) {
	t.Parallel()

	user := esc_client.ChangeRequestUser{GithubLogin: evil}
	match := []apitype.PolicyExceptionMatch{{Policies: []string{evil}, Targets: []string{evil}}}
	request := esc_client.ChangeRequest{ID: evil, Status: evil, CreatedBy: user}
	exception := cloudapitype.CreatePolicyExceptionRequest{PolicyPack: evil, Reason: evil, Match: match}
	gate := gateWith(evil)
	gate.ApplicableGates[0].Name = evil
	full := &policyExceptionRequest{
		GetChangeRequestResponse: &esc_client.GetChangeRequestResponse{ChangeRequest: request, GateEvaluation: gate},
		Exception:                exception,
		ExceptionID:              evil,
		URL:                      evil,
	}
	created := cloudapitype.PolicyException{
		ID: evil, PolicyPack: evil, Reason: evil, Match: match, Status: evil,
		ChangeRequestID: new(evil), CreatedBy: &apitype.UserInfo{GitHubLogin: evil},
	}

	violation := policyExceptionViolation{
		Stack: evil, PolicyPack: evil, Policy: evil, Level: evil, Severity: evil, URN: evil, Exceptions: []string{evil},
	}
	for name, render := range map[string]func(w io.Writer) error{
		"approval log": func(w io.Writer) error {
			fprintChangeRequestEvent(w, esc_client.ChangeRequestEvent{EventType: evil, CreatedBy: user, Comment: evil})
			fprintChangeRequestEvent(w, esc_client.ChangeRequestEvent{
				EventType: "status_changed", PreviousStatus: evil, NewStatus: evil, Reason: evil, CreatedBy: user,
			})
			return nil
		},
		"approval get": func(w io.Writer) error { return renderPolicyExceptionRequest(w, full) },
		"approval confirmation": func(w io.Writer) error {
			_, err := confirmPolicyExceptionDecision(
				w, full, "approve", "Approve "+evil, policyExceptionApprovalDecisionArgs{dryRun: true})
			return err
		},
		"approval list": func(w io.Writer) error {
			return renderPolicyExceptionApprovalListTable(
				w, io.Discard, []policyExceptionRequestSummary{{request, exception}}, "all")
		},
		"get": func(w io.Writer) error { return renderPolicyExceptionGetText(w, created, evil) },
		"list": func(w io.Writer) error {
			return renderPolicyExceptionListTable(w, io.Discard, []cloudapitype.PolicyException{created})
		},
		"new dry run": func(w io.Writer) error {
			return renderPolicyExceptionNewText(w, w, policyExceptionNewResult{
				Runs:       []policyExceptionRun{{Stack: evil, Kind: evil, ID: evil}, {Stack: evil}},
				Violations: []policyExceptionViolation{violation},
				Exception:  cloudapitype.CreatePolicyExceptionRequest{PolicyPack: evil, Reason: evil, Match: match},
				DryRun:     true,
			})
		},
		"new result": func(w io.Writer) error {
			return renderPolicyExceptionNewText(w, w, policyExceptionNewResult{
				ID: evil, URL: evil, Exception: cloudapitype.CreatePolicyExceptionRequest{Match: match},
			})
		},
		"new request": func(w io.Writer) error {
			return renderPolicyExceptionNewText(w, w, policyExceptionNewResult{
				ChangeRequestID: evil, Updated: true, Exception: cloudapitype.CreatePolicyExceptionRequest{Match: match},
			})
		},
		"new picker": func(w io.Writer) error {
			_, err := io.WriteString(w, strings.Join(policyExceptionPickerLabels(
				[]policyExceptionViolation{violation}, true, 0, colors.Never), "\n"))
			return err
		},
		"new several packs": func(w io.Writer) error {
			c := twoBuckets()
			c.events["update/12"] = append(c.events["update/12"], policyViolation(evil, evil, "mandatory", logsURN))
			_, _, err := runNew(t, c, "", policyExceptionNewArgs{reason: "x"})
			_, werr := io.WriteString(w, err.Error())
			return werr
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			require.NoError(t, render(&out))
			assertNoControlCharacters(t, out.String())
			assert.NotContains(t, out.String(), "\nFAKE")
			assert.NotContains(t, out.String(), "\n│ FAKE")
		})
	}
}

func TestPolicyExceptionNewPickerEscapes(t *testing.T) {
	t.Parallel()

	v := policyExceptionViolation{Level: "<{%fg 1%}>", Policy: strings.Repeat("\x1b", 100), URN: logsURN}
	assert.Contains(t, policyExceptionViolationTags(v, colors.Always), `[\u003c{%fg 1%}>]`)
	plain := v
	plain.Policy = strings.Repeat("x", 100)
	labels := policyExceptionPickerLabels([]policyExceptionViolation{v, plain}, false, 80, colors.Never)
	assert.Equal(t, cmdutil.MeasureText(labels[1]), cmdutil.MeasureText(labels[0]),
		"the escapes count towards the row's width: %s", labels[0])
}
