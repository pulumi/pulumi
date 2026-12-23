import * as pulumi from "@pulumi/pulumi";
import * as simple_invoke from "@pulumi/simple-invoke";

export const result = simple_invoke.invokeWithDefaultOutput({}).result;
export const explicitResult = simple_invoke.invokeWithDefaultOutput({
    value: "explicit",
}).result;
const res = new simple_invoke.StringResource("res", {text: "dependent"});
export const dependentResult = simple_invoke.invokeWithDefaultOutput({
    value: res.text,
}).result;
