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

        describe("keeps inherited members of a class whose prototype has no own members", () => {
            class Parent {
                cow() {
                    return "moo";
                }
            }

            class Empty extends Parent {}

            class OnlyConstructor extends Parent {
                public x: number;
                constructor() {
                    super();
                    this.x = 1;
                }
            }

            function run(text: string): any {
                const mod: any = { exports: {} };
                new Function("exports", "module", "require", text)(mod.exports, mod, require);
                return mod.exports.handler();
            }

            it("empty derived class", async () => {
                const result = await runtime.serializeFunction(() => new Empty().cow());
                assert.strictEqual(run(result.text), "moo", result.text);
            });

            it("derived class with only a constructor", async () => {
                const result = await runtime.serializeFunction(() => {
                    const instance = new OnlyConstructor();
                    return `${instance.cow()} ${instance.x}`;
                });
                assert.strictEqual(run(result.text), "moo 1", result.text);
            });

            it("function whose prototype chain was changed", async () => {
                function Plain(this: any) {
                    this.x = 1;
                }
                Object.setPrototypeOf(Plain.prototype, Parent.prototype);
                const result = await runtime.serializeFunction(() => {
                    const instance = new (<any>Plain)();
                    return `${instance.cow()} ${instance.x}`;
                });
                assert.strictEqual(run(result.text), "moo 1", result.text);
            });
        });
    });
});
