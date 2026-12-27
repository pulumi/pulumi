// Copyright 2016, Pulumi Corporation.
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

import assert from "assert";
import * as fs from "fs";
import * as os from "os";
import * as path from "path";
import * as semver from "semver";

import { CommandResult, LocalWorkspace, PulumiCommand, Stack } from "../../automation";
import { withTestBackend } from "./util";

const versionRegex = /(\d+\.)(\d+\.)(\d+)(-.*)?/;

describe("LocalWorkspace - PulumiCommand", () => {
    it("separates workspace positionals from flags", async () => {
        const recorded: string[][] = [];
        const pulumiCommand = {
            command: "pulumi",
            version: semver.parse("3.200.0"),
            run: async (args: string[]) => {
                recorded.push(args);
                return new CommandResult("", "", 0);
            },
        };
        const ws = await LocalWorkspace.create(withTestBackend({ pulumiCommand, secretsProvider: "passphrase" }));

        await ws.createStack("-stack");
        await ws.setConfig("-stack", "-key", { value: "-value", secret: true }, true);
        await ws.setTag("-stack", "-key", "-value");

        assert.deepStrictEqual(recorded, [
            ["stack", "init", "--secrets-provider", "passphrase", "--", "-stack"],
            ["config", "set", "--path", "--stack", "-stack", "--secret", "--non-interactive", "--", "-key", "-value"],
            ["stack", "tag", "set", "--stack", "-stack", "--", "-key", "-value"],
        ]);
    });

    it("keeps stack flags before converter arguments", async () => {
        const recorded: string[][] = [];
        const pulumiCommand = {
            command: "pulumi",
            version: semver.parse("3.200.0"),
            run: async (args: string[]) => {
                recorded.push(args);
                return new CommandResult("[]", "", 0);
            },
        };
        const ws = await LocalWorkspace.create(withTestBackend({ pulumiCommand }));
        const stack = await Stack.select("dev", ws);

        await stack.import({ generateCode: false, converter: "terraform", converterArgs: ["-literal"] });

        assert.deepStrictEqual(recorded[1], [
            "import",
            "--yes",
            "--skip-preview",
            "--generate-code=false",
            "--from",
            "terraform",
            "--stack",
            "dev",
            "--",
            "-literal",
        ]);
    });

    it("passes the remote repository URL after the option separator", async () => {
        const recorded: string[][] = [];
        const pulumiCommand = {
            command: "pulumi",
            version: semver.parse("3.200.0"),
            run: async (args: string[]) => {
                recorded.push(args);
                const stdout = args[0] === "preview" ? "--remote" : args[1] === "history" ? "[]" : "{}";
                return new CommandResult(stdout, "", 0);
            },
        };
        const url = "https://example.test/repo.git";
        const ws = await LocalWorkspace.create(
            withTestBackend({
                pulumiCommand,
                remote: true,
                remoteGitProgramArgs: { url, stackName: "dev", branch: "main" },
            }),
        );
        const stack = await Stack.select("dev", ws);

        await stack.up();

        const update = recorded.find((args) => args[0] === "up");
        assert.ok(update);
        assert.deepStrictEqual(update.slice(-4), ["--stack", "dev", "--", url]);
        assert.ok(update.slice(0, -4).includes("--remote"));
    });

    for (const fails of [false, true]) {
        it(`keeps the imported state private and removes it when the import ${fails ? "fails" : "succeeds"}`, async () => {
            const state = { version: 3, deployment: { password: "hunter2" } };
            let file = "";
            let contents = "";
            let fileMode = 0;
            let dirMode = 0;
            const pulumiCommand = {
                command: "pulumi",
                version: semver.parse("3.200.0"),
                run: async (args: string[]) => {
                    if (args[1] === "import") {
                        file = args[args.indexOf("--file") + 1];
                        contents = fs.readFileSync(file, "utf8");
                        fileMode = fs.statSync(file).mode & 0o777;
                        dirMode = fs.statSync(path.dirname(file)).mode & 0o777;
                        if (fails) {
                            throw new Error("import failed");
                        }
                    }
                    return new CommandResult("", "", 0);
                },
            };
            const ws = await LocalWorkspace.create(withTestBackend({ pulumiCommand }));

            const result = ws.importStack("dev", state);
            if (fails) {
                await assert.rejects(result, /import failed/);
            } else {
                await result;
            }

            assert.deepStrictEqual(JSON.parse(contents), state);
            assert.strictEqual(fs.existsSync(file), false, "the state file is left behind");
            // Windows has no owner-only mode bits.
            if (process.platform !== "win32") {
                assert.strictEqual(fileMode, 0o600);
                assert.strictEqual(dirMode, 0o700);
            }
            assert.strictEqual(fs.existsSync(path.dirname(file)), false, "the state directory is left behind");
        });
    }

    it(`sets pulumi version`, async () => {
        const ws = await LocalWorkspace.create(withTestBackend({}));
        assert(ws.pulumiVersion);
        assert.strictEqual(versionRegex.test(ws.pulumiVersion), true);
    });

    it("sets pulumi version when using a custom CLI instance", async () => {
        const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "automation-test-"));
        try {
            const cmd = await PulumiCommand.get();
            const ws = await LocalWorkspace.create(withTestBackend({ pulumiCommand: cmd }));
            assert.strictEqual(versionRegex.test(ws.pulumiVersion), true);
        } finally {
            fs.rmSync(tmpDir, { recursive: true, force: true });
        }
    });

    it("throws when attempting to retrieve an invalid pulumi version", async () => {
        const mockWithNoVersion = {
            command: "pulumi",
            version: null,
            run: async () => new CommandResult("some output", "", 0),
        };
        const ws = await LocalWorkspace.create(
            withTestBackend({
                pulumiCommand: mockWithNoVersion,
                envVars: {
                    PULUMI_AUTOMATION_API_SKIP_VERSION_CHECK: "true",
                },
            }),
        );
        assert.throws(() => ws.pulumiVersion);
    });

    it(`runs the install command`, async () => {
        let recordedArgs: string[] = [];
        const mockCommand = {
            command: "pulumi",
            // Version high enough to support --use-language-version-tools
            version: semver.parse("3.130.0"),
            run: async (
                args: string[],
                cwd: string,
                additionalEnv: { [key: string]: string },
                onOutput?: (data: string) => void,
            ): Promise<CommandResult> => {
                recordedArgs = args;
                return new CommandResult("some output", "", 0);
            },
        };
        const ws = await LocalWorkspace.create(withTestBackend({ pulumiCommand: mockCommand }));

        await ws.install();
        assert.deepStrictEqual(recordedArgs, ["install"]);

        await ws.install({ noPlugins: true });
        assert.deepStrictEqual(recordedArgs, ["install", "--no-plugins"]);

        await ws.install({ noDependencies: true });
        assert.deepStrictEqual(recordedArgs, ["install", "--no-dependencies"]);

        await ws.install({ reinstall: true });
        assert.deepStrictEqual(recordedArgs, ["install", "--reinstall"]);

        await ws.install({ useLanguageVersionTools: true });
        assert.deepStrictEqual(recordedArgs, ["install", "--use-language-version-tools"]);

        await ws.install({
            noDependencies: true,
            noPlugins: true,
            reinstall: true,
            useLanguageVersionTools: true,
        });
        assert.deepStrictEqual(recordedArgs, [
            "install",
            "--use-language-version-tools",
            "--no-plugins",
            "--no-dependencies",
            "--reinstall",
        ]);
    });

    it(`install requires version >= 3.91`, async () => {
        const mockCommand = {
            command: "pulumi",
            version: semver.parse("3.90.0"),
            run: async (
                args: string[],
                cwd: string,
                additionalEnv: { [key: string]: string },
                onOutput?: (data: string) => void,
            ): Promise<CommandResult> => {
                return new CommandResult("some output", "", 0);
            },
        };
        const ws = await LocalWorkspace.create(withTestBackend({ pulumiCommand: mockCommand }));

        await assert.rejects(() => ws.install());
    });

    it(`install --use-language-version-tools requires version >= 3.130`, async () => {
        const mockCommand = {
            command: "pulumi",
            version: semver.parse("3.129.0"),
            _pulumiVersion: semver.parse("3.129.0"),
            run: async (
                args: string[],
                cwd: string,
                additionalEnv: { [key: string]: string },
                onOutput?: (data: string) => void,
            ): Promise<CommandResult> => {
                return new CommandResult("some output", "", 0);
            },
        };
        const ws = await LocalWorkspace.create(withTestBackend({ pulumiCommand: mockCommand }));

        await assert.rejects(() => ws.install({ useLanguageVersionTools: true }));
    });

    it("cancels a running update via the automation CLI API", async () => {
        let recordedArgs: string[] | undefined;
        const mockCommand = {
            command: "pulumi",
            version: semver.parse("3.200.0"),
            run: async (
                args: string[],
                cwd: string,
                additionalEnv: { [key: string]: string },
            ): Promise<CommandResult> => {
                recordedArgs = args;
                return new CommandResult("some output", "", 0);
            },
        };

        const ws = await LocalWorkspace.create(withTestBackend({ pulumiCommand: mockCommand }));
        const stack = await Stack.create("cancel-test", ws);

        await stack.cancel();

        assert.ok(recordedArgs, "expected cancel to invoke the CLI");
        assert.deepStrictEqual(recordedArgs, ["cancel", "--yes", "--stack", stack.name]);
    });

    it("gets the default org via the automation CLI API", async () => {
        let recordedArgs: string[] | undefined;
        const mockCommand = {
            command: "pulumi",
            version: semver.parse("3.200.0"),
            run: async (
                args: string[],
                cwd: string,
                additionalEnv: { [key: string]: string },
            ): Promise<CommandResult> => {
                recordedArgs = args;
                return new CommandResult("my-org\n", "", 0);
            },
        };

        const ws = await LocalWorkspace.create(withTestBackend({ pulumiCommand: mockCommand }));
        const stack = await Stack.create("org-get-test", ws);

        const result = await stack.orgGetDefault();

        assert.ok(recordedArgs, "expected orgGetDefault to invoke the CLI");
        assert.deepStrictEqual(recordedArgs, ["org", "get-default"]);
        assert.strictEqual(result, "my-org");
    });

    it("sets the default org via the automation CLI API", async () => {
        let recordedArgs: string[] | undefined;
        const mockCommand = {
            command: "pulumi",
            version: semver.parse("3.200.0"),
            run: async (
                args: string[],
                cwd: string,
                additionalEnv: { [key: string]: string },
            ): Promise<CommandResult> => {
                recordedArgs = args;
                return new CommandResult("", "", 0);
            },
        };

        const ws = await LocalWorkspace.create(withTestBackend({ pulumiCommand: mockCommand }));
        const stack = await Stack.create("org-set-test", ws);

        await stack.orgSetDefault("my-org");

        assert.ok(recordedArgs, "expected orgSetDefault to invoke the CLI");
        assert.deepStrictEqual(recordedArgs, ["org", "set-default", "--", "my-org"]);
    });
});
