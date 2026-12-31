// Copyright 2026, Pulumi Corporation.  All rights reserved.

import { PolicyPack } from "@pulumi/policy";

new PolicyPack("info", {
    enforcementLevel: "advisory",
    policies: [
        {
            name: "validate",
            id: "validate-id",
            description: "A resource policy with an ID",
            validateResource: (args, reportViolation) => {},
        },
        {
            name: "stack",
            id: "stack-id",
            description: "A stack policy with an ID",
            validateStack: (args, reportViolation) => {},
        },
        {
            name: "no-id",
            description: "A resource policy without an ID",
            validateResource: (args, reportViolation) => {},
        },
    ],
});
