// Copyright 2026, Pulumi Corporation.  All rights reserved.

package main

import (
	"context"

	"github.com/pulumi/pulumi/sdk/v3/go/common/util/cmdutil"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi/policyx"

	"github.com/blang/semver"
)

func main() {
	if err := policyx.Main(func(pctx *pulumi.Context) (policyx.PolicyPack, error) {
		version := semver.MustParse("1.0.0")
		return policyx.NewPolicyPack(
			"info", version, policyx.EnforcementLevelAdvisory,
			[]policyx.Policy{
				policyx.NewResourceValidationPolicy("validate", policyx.ResourceValidationPolicyArgs{
					ID:          "validate-id",
					Description: "A resource policy with an ID",
					ValidateResource: func(ctx context.Context, args policyx.ResourceValidationArgs) error {
						return nil
					},
				}),
				policyx.NewStackValidationPolicy("stack", policyx.StackValidationPolicyArgs{
					ID:          "stack-id",
					Description: "A stack policy with an ID",
					ValidateStack: func(ctx context.Context, args policyx.StackValidationArgs) error {
						return nil
					},
				}),
				policyx.NewResourceValidationPolicy("no-id", policyx.ResourceValidationPolicyArgs{
					Description: "A resource policy without an ID",
					ValidateResource: func(ctx context.Context, args policyx.ResourceValidationArgs) error {
						return nil
					},
				}),
			})
	}); err != nil {
		cmdutil.ExitError(err.Error())
	}
}
