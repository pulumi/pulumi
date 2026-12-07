// Runs the direct-style and classic programs under mocks, in preview and update, and checks that they ask
// the engine for exactly the same things.
const { execFileSync } = require("child_process");
const path = require("path");
const assert = require("assert");

const root = path.join(__dirname, "..");
const run = (style, mode) =>
    JSON.parse(
        execFileSync("node", [path.join(root, "dist/harness.js"), path.join(root, `examples/${style}/index.ts`), mode, style], {
            encoding: "utf8",
        }),
    );

let failed = false;
for (const mode of ["preview", "update"]) {
    const direct = run("direct", mode);
    const classic = run("classic", mode);
    assert.strictEqual(direct.error, undefined, direct.error);
    try {
        assert.deepStrictEqual(direct, classic);
        console.log(`${mode}: identical (${direct.registrations.length} resources, ${Object.keys(direct.outputs).length} outputs)`);
    } catch (e) {
        failed = true;
        console.log(`${mode}: DIFFERENT\n${e.message}`);
    }
    for (const r of direct.registrations) {
        console.log(`  t+${String(r.arrivedAfterMs).padStart(3)}ms  ${r.type.padEnd(34)} ${r.name.padEnd(16)} deps: ${r.dependencies.join(", ") || "-"}`);
    }
}
process.exit(failed ? 1 : 0);
