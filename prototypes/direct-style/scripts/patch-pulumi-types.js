// Simulates the proposed one-line SDK change to sdk/nodejs/output.ts by patching the installed
// @pulumi/pulumi declaration file: `Output<T>` becomes plain `T` when a project opts in through the
// `TypeConfig` interface (see ../types/direct-mode.d.ts). Every provider SDK is typed in terms of
// `pulumi.Output<T>`, so none of them needs to be regenerated.
const fs = require("fs");
const path = require("path");
const file = path.join(__dirname, "..", "node_modules", "@pulumi", "pulumi", "output.d.ts");
const before = "export declare type Output<T> = OutputInstance<T> & Lifted<T>;";
const after = `/** Projects opt into direct-style types by augmenting this interface with \`outputs: "direct"\`. */
export interface TypeConfig {
}
export declare type Output<T> = TypeConfig extends {
    outputs: "direct";
} ? T : OutputInstance<T> & Lifted<T>;`;
const src = fs.readFileSync(file, "utf8");
if (src.includes("interface TypeConfig")) {
    console.log("already patched");
} else if (!src.includes(before)) {
    throw new Error("unexpected output.d.ts; cannot patch");
} else {
    fs.writeFileSync(file, src.replace(before, after));
    console.log("patched", file);
}
