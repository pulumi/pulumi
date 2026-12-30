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
import { runtime } from "../../index";

describe("closure", () => {
    describe("serializeFunction", () => {
        it("throws when running under bun", async () => {
            // Simulate bun runtime by setting process.versions.bun.
            (process.versions as any).bun = "1.0.0";
            try {
                await assert.rejects(
                    async () => {
                        await runtime.serializeFunction(() => "hello");
                    },
                    (err: Error) => {
                        assert.strictEqual(
                            err.message,
                            "Function serialization is not supported when using bun as a runtime.",
                        );
                        assert.ok(
                            err.stack?.includes("serializeFunction"),
                            `Expected stack trace to include serializeFunction, got:\n${err.stack}`,
                        );
                        return true;
                    },
                );
            } finally {
                (process.versions as any).bun = undefined;
            }
        });

        it("does not replace captured primitives with globals holding the same value", async () => {
            const g = global as any;
            g.__PULUMI_TEST_BOOL_GLOBAL__ = true;
            g.__PULUMI_TEST_STRING_GLOBAL__ = "some-label";
            try {
                const options = { ssl: true, label: "some-label" };
                const result = await runtime.serializeFunction(() => options);
                assert.ok(
                    !result.text.includes("__PULUMI_TEST_"),
                    `Expected captured primitives to be serialized as literals, got:\n${result.text}`,
                );
                assert.ok(result.text.includes(`{ssl: true, label: "some-label"}`), result.text);
            } finally {
                Reflect.deleteProperty(g, "__PULUMI_TEST_BOOL_GLOBAL__");
                Reflect.deleteProperty(g, "__PULUMI_TEST_STRING_GLOBAL__");
            }
        });

        it("captures a local variable that shadows a global", async () => {
            const Request = { data: "my_data" };
            const result = await runtime.serializeFunction(() => Request.data);
            assert.ok(result.text.includes(`{data: "my_data"}`), result.text);
        });

        it("does not capture globals that are not shadowed", async () => {
            const result = await runtime.serializeFunction(() => new URL("https://pulumi.com").host);
            assert.ok(result.text.includes("with({ this: undefined, arguments: undefined })"), result.text);
        });

        it("serializes bound functions that use a global", async () => {
            const bound = function (url: string) {
                return new URL(url).host;
            }.bind(undefined, "https://pulumi.com");
            const result = await runtime.serializeFunction(bound);
            assert.ok(result.text.includes(`__pulumi_bound_arg_0: "https://pulumi.com"`), result.text);
        });
    });
});
