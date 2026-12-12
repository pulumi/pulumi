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
            (global as any).__PULUMI_TEST_BOOLEAN__ = true;
            (global as any).__PULUMI_TEST_STRING__ = "label";
            try {
                const options = { ssl: true, label: "label" };
                const serialized = await runtime.serializeFunction(() => options);
                assert.ok(
                    serialized.text.includes(`{ssl: true, label: "label"}`),
                    `Expected the captured values to be serialized as literals, got:\n${serialized.text}`,
                );
            } finally {
                (global as any).__PULUMI_TEST_BOOLEAN__ = undefined;
                (global as any).__PULUMI_TEST_STRING__ = undefined;
            }
        });
    });
});
