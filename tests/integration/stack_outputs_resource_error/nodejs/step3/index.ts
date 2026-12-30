// Copyright 2016, Pulumi Corporation.  All rights reserved.

import * as pulumi from "@pulumi/pulumi";

class FailsOnCreate extends pulumi.CustomResource {
    declare public readonly value: pulumi.Output<number>;
    constructor(name: string, value?: pulumi.Input<number>) {
        super("testprovider:index:FailsOnCreate", name, { value });
    }
}

export let xyz = "DEF";

new FailsOnCreate("test", pulumi.runtime.getStackResource()!.outputs.apply(() => undefined));

export let foo = 1;
