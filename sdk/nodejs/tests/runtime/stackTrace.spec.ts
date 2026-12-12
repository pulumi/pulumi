// Copyright 2026, Pulumi Corporation.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

import * as assert from "assert";
import * as fs from "fs";
import * as os from "os";
import * as path from "path";
import * as url from "url";
import { getStackTrace, marshalStackTrace } from "../../runtime/stackTrace";

describe("getStackTrace", () => {
    it("omits the capture helpers and skips additional caller frames", () => {
        function capture(skip: number) {
            return getStackTrace(skip);
        }
        function middle(skip: number) {
            return capture(skip);
        }
        function outer(skip: number) {
            return middle(skip);
        }

        const noSkip = outer(0);
        const skipOne = outer(1);
        const skipTwo = outer(2);

        assert.ok(noSkip.length >= 3);
        assert.ok(noSkip[0]?.uri.endsWith("/stackTrace.spec.ts"));
        assert.ok(noSkip[1]?.uri.endsWith("/stackTrace.spec.ts"));
        assert.ok(noSkip[2]?.uri.endsWith("/stackTrace.spec.ts"));
        assert.deepStrictEqual(skipOne.slice(0, 2), noSkip.slice(1, 3));
        assert.deepStrictEqual(skipTwo[0], noSkip[2]);
    });

    it("returns an empty trace when skipping beyond the stack", () => {
        assert.deepStrictEqual(getStackTrace(1000), []);
    });

    it("captures anonymous paths and file URLs", () => {
        const filename = path.join(__dirname, "program.ts");
        const uri = url.pathToFileURL(filename).href;
        const prepare = Error.prepareStackTrace;
        try {
            Error.prepareStackTrace = () =>
                [
                    "Error",
                    `    at callsites (${filename}:1:1)`,
                    `    at getStackTrace (${filename}:2:1)`,
                    `    at ${filename}:10:2`,
                    `    at run (${uri}:20:3)`,
                ].join("\n");
            const frames = marshalStackTrace(getStackTrace(0))!.getFramesList();
            assert.deepStrictEqual(
                frames.map((frame) => {
                    const pc = frame.getPc();
                    return [pc?.getUri(), pc?.getLine(), pc?.getColumn()];
                }),
                [
                    [uri, 10, 2],
                    [uri, 20, 3],
                ],
            );
        } finally {
            Error.prepareStackTrace = prepare;
        }
    });

    it("classifies SDK, provider, and runtime frames", () => {
        const root = fs.mkdtempSync(path.join(os.tmpdir(), "pulumi-stack-trace-"));
        const prepare = Error.prepareStackTrace;
        try {
            const cases = [
                ["@pulumi/pulumi", "pulumi"],
                ["@pulumi/aws", ""],
                ["ts-node", "runtime"],
            ];
            const frames = cases.map(([module]) => {
                const directory = path.join(root, "node_modules", module);
                fs.mkdirSync(directory, { recursive: true });
                fs.writeFileSync(path.join(directory, "package.json"), JSON.stringify({ name: module }));
                return `    at f (${path.join(directory, "src", "index.js")}:10:2)`;
            });
            const runtime = "node:internal/process/task_queues";
            Error.prepareStackTrace = () =>
                [
                    "Error",
                    "    at callsites (/capture.js:1:1)",
                    "    at getStackTrace (/capture.js:2:1)",
                    ...frames,
                    `    at processTicksAndRejections (${runtime}:105:5)`,
                ].join("\n");
            const trace = marshalStackTrace(getStackTrace(0))!.getFramesList();
            assert.deepStrictEqual(
                trace.map((frame) => [frame.getModule(), frame.getOrigin()]),
                [...cases, [runtime, "runtime"]],
            );
            assert.strictEqual(trace[3].getPc(), undefined);
        } finally {
            Error.prepareStackTrace = prepare;
            fs.rmSync(root, { recursive: true, force: true });
        }
    });

    it("uses the original module when a source map points outside its package", () => {
        const root = fs.mkdtempSync(path.join(os.tmpdir(), "pulumi-stack-trace-"));
        const prepare = Error.prepareStackTrace;
        try {
            fs.writeFileSync(path.join(root, "package.json"), JSON.stringify({ name: "example-app" }));
            const mapped = path.join(root, "resource.ts");
            Error.prepareStackTrace = (_, sites) =>
                ["Error", ...sites.map(() => `    at mapped (${mapped}:10:2)`)].join("\n");
            const frame = marshalStackTrace(getStackTrace(0))!.getFramesList()[0];
            assert.strictEqual(frame.getPc()!.getUri(), url.pathToFileURL(mapped).toString());
            assert.strictEqual(frame.getModule(), "@pulumi/pulumi");
            assert.strictEqual(frame.getOrigin(), "pulumi");
        } finally {
            Error.prepareStackTrace = prepare;
            fs.rmSync(root, { recursive: true, force: true });
        }
    });
});
