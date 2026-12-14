import * as pulumi from "@pulumi/pulumi";
import * as fail_on_create from "@pulumi/fail_on_create";

const failing = new fail_on_create.Resource("failing", {value: false});
