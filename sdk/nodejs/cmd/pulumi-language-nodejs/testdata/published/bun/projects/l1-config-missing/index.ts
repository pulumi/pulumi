import * as pulumi from "@pulumi/pulumi";

const config = new pulumi.Config();
const plain = config.require("plain");
const secret = config.requireSecret("secret");
export const plainValue = plain;
export const secretValue = secret;
