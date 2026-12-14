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
import * as childProcess from "child_process";
import * as fs from "fs";
import * as os from "os";
import * as path from "path";

describe("run-plugin", () => {
    it("compiles a TypeScript plugin with the plugin's tsconfig.json, not the one in the working directory", () => {
        const projectDir = fs.mkdtempSync(path.join(os.tmpdir(), "run-plugin-"));
        try {
            // The consuming project enables strict mode.
            fs.writeFileSync(
                path.join(projectDir, "tsconfig.json"),
                JSON.stringify({ compilerOptions: { strict: true } }),
            );
            // The plugin disables it and has code that only compiles without strict mode.
            const pluginDir = path.join(projectDir, "plugin");
            fs.mkdirSync(pluginDir);
            fs.writeFileSync(
                path.join(pluginDir, "tsconfig.json"),
                JSON.stringify({ compilerOptions: { strict: false, module: "commonjs", moduleResolution: "node" } }),
            );
            fs.writeFileSync(
                path.join(pluginDir, "package.json"),
                JSON.stringify({ name: "plugin", main: "index.ts" }),
            );
            fs.writeFileSync(
                path.join(pluginDir, "index.ts"),
                'function greet(name) { return "Hello, " + name; }\nconsole.log(greet("plugin"));\n',
            );

            const runModule = require.resolve("../../../cmd/run-plugin/run");
            const script =
                `require(${JSON.stringify(runModule)}).run({` +
                `argv: { _: [${JSON.stringify(pluginDir)}], pwd: ${JSON.stringify(projectDir)} }, typeScript: true,` +
                "programStarted: () => {}, reportLoggedError: () => {} });";
            // `pwd` makes the runner switch to the project directory, like the language host does.
            const result = childProcess.spawnSync(process.execPath, [...process.execArgv, "-e", script], {
                encoding: "utf8",
            });

            const output = result.stdout + result.stderr;
            assert.ok(!output.includes("TS7006"), output);
            assert.strictEqual(result.status, 0, output);
            assert.ok(result.stdout.includes("Hello, plugin"), output);
        } finally {
            fs.rmSync(projectDir, { recursive: true, force: true });
        }
    });
});
