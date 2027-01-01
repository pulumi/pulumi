import * as pulumi from "@pulumi/pulumi";

const config = new pulumi.Config();
const a = config.requireNumber("a");
const b = config.requireNumber("b");
const c = config.requireNumber("c");
const d = config.requireNumber("d");
const e = config.requireNumber("e");
const rest = config.requireObject<Array<number>>("rest");
export const maxResult = Math.max(a, b);
export const minResult = Math.min(a, b);
export const intMaxResult = Math.max(c, d);
export const intMinResult = Math.min(c, d);
export const multiMaxResult = Math.max(a, b, e);
export const multiMinResult = Math.min(a, b, e);
export const expandedMaxResult = Math.max(a, ...rest);
export const expandedMinResult = Math.min(a, ...rest);
