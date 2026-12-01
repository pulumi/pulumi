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

package org

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/spf13/cobra"

	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/cloud"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/constrictor"
	"github.com/pulumi/pulumi/pkg/v3/util/outputflag"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
)

// orgStartTrialClient is the subset of cloud-API operations the start-trial
// command needs.
type orgStartTrialClient interface {
	StartOrgTrial(ctx context.Context, org string) (apitype.OrgSubscription, error)
}

// orgStartTrialClientFactory resolves the cloud client and the effective org
// for the call. orgOverride wins when non-empty.
type orgStartTrialClientFactory func(
	ctx context.Context, orgOverride string,
) (orgStartTrialClient, string, error)

type startTrialRender func(w io.Writer, org string, sub apitype.OrgSubscription) error

// newOrgStartTrialCmd builds `pulumi org start-trial`. Pass a nil factory to
// use the production one backed by [cloud.ResolveContext].
func newOrgStartTrialCmd(factory orgStartTrialClientFactory) *cobra.Command {
	if factory == nil {
		factory = defaultStartTrialClientFactory
	}

	var org string
	output := outputflag.OutputFlag[startTrialRender]{
		RenderForTerminal: renderStartTrialText,
		RenderJSON:        renderStartTrialJSON,
	}

	cmd := &cobra.Command{
		Use:   "start-trial",
		Short: "[EXPERIMENTAL] Start a Pulumi Cloud trial for an organization",
		Long: "[EXPERIMENTAL] Start a Pulumi Cloud trial for an organization.\n" +
			"\n" +
			"Starts a free trial of Pulumi Business Enterprise for an organization on\n" +
			"the Free plan. No payment method is required. You must be an organization\n" +
			"admin or billing manager.",
		Example: "  # Start a trial for the default org.\n" +
			"  pulumi org start-trial\n\n" +
			"  # Start a trial for a specific org.\n" +
			"  pulumi org start-trial --org acme",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runOrgStartTrial(cmd.Context(), cmd.OutOrStdout(), factory, org, output.Get())
		},
	}

	constrictor.AttachArguments(cmd, constrictor.NoArgs)

	cmd.Flags().StringVar(&org, "org", "",
		"Organization to start the trial for (defaults to the current default org)")
	outputflag.Var(cmd.Flags(), &output)

	return cmd
}

func runOrgStartTrial(
	ctx context.Context, w io.Writer, factory orgStartTrialClientFactory, orgOverride string,
	render startTrialRender,
) error {
	c, org, err := factory(ctx, orgOverride)
	if err != nil {
		return err
	}

	sub, err := c.StartOrgTrial(ctx, org)
	if err != nil {
		return fmt.Errorf("starting trial for organization %q: %w", org, err)
	}

	return render(w, org, sub)
}

func defaultStartTrialClientFactory(
	ctx context.Context, orgOverride string,
) (orgStartTrialClient, string, error) {
	resolved, err := cloud.ResolveContext(ctx)
	if err != nil {
		return nil, "", fmt.Errorf("resolving cloud context: %w", err)
	}
	if !resolved.LoggedIn {
		return nil, "", errors.New("not logged in to Pulumi Cloud; run `pulumi login` first")
	}

	org := orgOverride
	if org == "" {
		org = resolved.OrgName
	}
	if org == "" {
		return nil, "", errors.New(
			"no organization available; pass --org or set a default with `pulumi org set-default`")
	}

	return resolved.Client, org, nil
}

func renderStartTrialText(w io.Writer, org string, sub apitype.OrgSubscription) error {
	fmt.Fprintf(w, "Started a %s trial for organization %q.\n", sub.Product, org)
	if sub.TrialEnd != 0 {
		fmt.Fprintf(w, "The trial ends on %s.\n", time.Unix(sub.TrialEnd, 0).UTC().Format("2006-01-02"))
	}
	return nil
}

func renderStartTrialJSON(w io.Writer, _ string, sub apitype.OrgSubscription) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(sub)
}
