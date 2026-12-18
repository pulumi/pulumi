import * as pulumi from "@pulumi/pulumi";
import * as largeparam from "@pulumi/largeparam";

const example = new largeparam.Resource("example", {value: "hello"});
export const hash = example.hash;
