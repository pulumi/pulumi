// Assertions over examples/edge: components, legacy apply, collections of eventual values, and control flow
// that needs a value that only exists after deployment.
const { execFileSync } = require("child_process");
const path = require("path");
const assert = require("assert");

const root = path.join(__dirname, "..");
const run = (mode, env = {}) =>
    JSON.parse(
        execFileSync("node", [path.join(root, "dist/harness.js"), path.join(root, "examples/edge/index.ts"), mode, "direct"], {
            encoding: "utf8",
            env: { ...process.env, ...env },
        }),
    );
const byName = (d) => Object.fromEntries(d.registrations.map((r) => [r.name, r]));

const up = run("update");
assert.strictEqual(up.error, undefined);
assert.deepStrictEqual(up.outputs, {
    legacyUrl: "HTTPS://WEB-BUCKET-4F9A2C.S3.AMAZONAWS.COM",
    partCount: 4,
    url: "https://web-bucket-4f9a2c.s3.amazonaws.com",
});
const r = byName(up);
assert.deepStrictEqual(r.tagged.inputs.tags, { owner: "data-4f9a2c", team: "infra" });
assert.deepStrictEqual(r.joined.inputs.tags, {
    ids: "data-id,https://web-bucket-4f9a2c.s3.amazonaws.com",
    count: "2",
    data: "arn:aws:s3:::data-4f9a2c",
});
assert.deepStrictEqual(r.joined.dependencies, ["aws:s3/bucket:Bucket::data", "demo:index:Website$aws:s3/bucket:Bucket::web-bucket"]);
console.log("update: component, legacy apply, spread, push/Map.set + join all correct");

// A loop over an eventual array inside a helper: the helper is re-run once the array is known.
const loop = byName(run("update", { LOOP: "1" }));
assert.deepStrictEqual(Object.keys(loop).filter((n) => n.startsWith("b-")).sort(), ["b-ARN", "b-AWS", "b-DATA-4F9A2C", "b-S3"]);
const loopPreview = byName(run("preview", { LOOP: "1" }));
assert.strictEqual(Object.keys(loopPreview).filter((n) => n.startsWith("b-")).length, 0);
console.log("update: helper with a loop over an eventual array re-runs once known (and, like apply, is not in preview)");

// The same loop at the top level is a clear error rather than a silent misbehavior.
const top = run("update", { TOPLOOP: "1" });
assert.match(top.error, /only known after deployment was used as the collection of a loop/);
console.log("update: top-level loop over an eventual array reports:", JSON.stringify(top.error.slice(0, 90) + "..."));
