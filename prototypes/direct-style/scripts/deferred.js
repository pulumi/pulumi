// Assertions over examples/deferred: resources declared after waiting for an unknown value are reported in
// preview (as missing) and in update (as declared late), and output-derived resource names are rejected.
const { spawnSync } = require("child_process");
const path = require("path");
const assert = require("assert");

const root = path.join(__dirname, "..");
const run = (mode, env = {}) => {
    const r = spawnSync("node", [path.join(root, "dist/harness.js"), path.join(root, "examples/deferred/index.ts"), mode, "direct"], {
        encoding: "utf8",
        env: { ...process.env, ...env },
    });
    return { ...JSON.parse(r.stdout || "{}"), stderr: r.stderr, status: r.status };
};
const lines = (s, re) => s.split("\n").filter((l) => re.test(l));

const preview = run("preview");
const skipped = lines(preview.stderr, /Preview is incomplete/);
assert.strictEqual(skipped.length, 4, preview.stderr);
for (const want of ["the 'if' at index.ts:11 may declare aws.sns.Topic", "'?:' expression may declare aws.sqs.Queue",
    "the call to .map() may declare aws.s3.Bucket", "passed to .apply() may declare aws.s3.Bucket"]) {
    assert.ok(skipped.some((l) => l.includes(want)), `missing preview warning: ${want}`);
}
assert.deepStrictEqual(preview.registrations.map((r) => r.name).sort(), ["eager", "site"]);
console.log("preview: 4 skipped blocks reported, each naming what it would declare and what it waits on");

const update = run("update");
const late = lines(update.stderr, /is declared inside/).map((l) => l.match(/Resource '([^']+)'/)[1]).sort();
assert.deepStrictEqual(late, ["alerts", "copy-of-site-4f9a2c", "east-queue", "per-s3"]);
assert.ok(!update.stderr.includes("'eager'"), "eager resources must not be reported");
console.log("update: the 4 late resources are reported; the resource under a known condition is not");

const strict = run("update", { PULUMI_DIRECT_DEFERRED_RESOURCES: "error" });
assert.notStrictEqual(strict.status, 0);
assert.match(strict.stderr, /DeferredResourceError: Resource '[^']+' .* is declared inside/);
console.log("update (error mode): declaring a resource late fails the program");

const named = run("update", { DEFERRED_NAME: "1" });
assert.match(named.error, /The name of this aws\.s3\.Bucket depends on a value that is only known after deployment/);
console.log("update: a resource name derived from an output is rejected when declared");
