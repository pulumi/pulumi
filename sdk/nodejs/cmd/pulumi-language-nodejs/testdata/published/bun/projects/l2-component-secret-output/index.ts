import * as pulumi from "@pulumi/pulumi";
import * as componentsecret from "@pulumi/componentsecret";

const res = new componentsecret.Component("res", {value: "hello"});
export const secretOutput = res.secretOutput;
