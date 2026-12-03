# Copyright 2026, Pulumi Corporation.  All rights reserved.

from pulumi_policy import (
    PolicyPack,
    ResourceValidationPolicy,
    StackValidationPolicy,
)


def validate_resource(args, report_violation):
    pass


def validate_stack(args, report_violation):
    pass


PolicyPack(
    name="info",
    policies=[
        ResourceValidationPolicy(
            name="validate",
            id="validate-id",
            description="A resource policy with an ID",
            validate=validate_resource,
        ),
        StackValidationPolicy(
            name="stack",
            id="stack-id",
            description="A stack policy with an ID",
            validate=validate_stack,
        ),
        ResourceValidationPolicy(
            name="no-id",
            description="A resource policy without an ID",
            validate=validate_resource,
        ),
    ],
)
