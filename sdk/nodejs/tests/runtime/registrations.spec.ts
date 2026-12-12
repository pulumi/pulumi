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

import * as assert from "assert";

import { Resource } from "../../index";
import { runtime } from "../../index";
import { isGrpcError } from "../../errors";
import * as grpc from "@grpc/grpc-js";

const rt = "registrationType";

function construct(name: string, type: string, urn: string): Resource {
    throw new Error("unimplemented");
}

describe("runtime", () => {
    describe("registrations", () => {
        describe("register", () => {
            const tests = [
                { name: "wildcard version", version: undefined },
                { name: "version", version: "1.2.3" },
                { name: "alpha version", version: "1.0.0-alpha1" },
            ];
            for (const { name, version } of tests) {
                it(`ignores registration on same ${name}`, () => {
                    const source = new Map<string, runtime.ResourceModule[]>();
                    assert.strictEqual(runtime.register(source, rt, "test", { version, construct }), true);
                    assert.strictEqual(runtime.register(source, rt, "test", { version, construct }), false);
                });
            }
        });

        describe("getRegistration", () => {
            const source = new Map<string, runtime.ResourceModule[]>();
            runtime.register(source, rt, "test", { version: "1.0.1-alpha1", construct });
            runtime.register(source, rt, "test", { version: "1.0.2", construct });
            runtime.register(source, rt, "test", { version: "2.2.0", construct });
            runtime.register(source, rt, "unrelated", { version: "1.0.3", construct });
            runtime.register(source, rt, "wild", { version: undefined, construct });
            runtime.register(source, rt, "unreleased", { version: "1.0.0-alpha1", construct });
            runtime.register(source, rt, "unreleased", { version: "1.0.0-beta1", construct });
            runtime.register(source, rt, "newerminor", { version: "6.10.0", construct });

            it("throws on invalid version", () => {
                assert.throws(() => runtime.getRegistration(source, "test", "invalid"));
            });

            it("unknown not found", () => {
                assert.strictEqual(runtime.getRegistration(source, "unknown", ""), undefined);
                assert.strictEqual(runtime.getRegistration(source, "unknown", "0.0.1"), undefined);
            });

            it("different major version not found", () => {
                assert.strictEqual(runtime.getRegistration(source, "test", "0.0.1"), undefined);
                assert.strictEqual(runtime.getRegistration(source, "test", "3.0.0"), undefined);
            });

            it("newer version not found", () => {
                assert.strictEqual(runtime.getRegistration(source, "test", "1.0.3"), undefined);
                assert.strictEqual(runtime.getRegistration(source, "test", "2.3.0"), undefined);
                assert.strictEqual(runtime.getRegistration(source, "newerminor", "6.10.1"), undefined);
                assert.strictEqual(runtime.getRegistration(source, "newerminor", "6.11.0"), undefined);
            });

            const tests = [
                { name: "blank returns highest version", key: "test", version: "", expected: "2.2.0" },
                { name: "major version respected 1.0.0", key: "test", version: "1.0.0", expected: "1.0.2" },
                { name: "major version respected 2.0.0", key: "test", version: "2.0.0", expected: "2.2.0" },
                { name: "blank returns wild", key: "wild", version: "", expected: undefined },
                { name: "any returns wild", key: "wild", version: "1.2.3", expected: undefined },
                { name: "unreleased returns beta", key: "unreleased", version: "1.0.0", expected: "1.0.0-beta1" },
                { name: "same version returns exact match", key: "test", version: "1.0.2", expected: "1.0.2" },
                { name: "older minor returns newer minor", key: "test", version: "2.1.5", expected: "2.2.0" },
                {
                    name: "older minor with higher patch returns newer minor",
                    key: "newerminor",
                    version: "6.9.5",
                    expected: "6.10.0",
                },
            ];
            for (const { name, key, version, expected } of tests) {
                it(name, () => {
                    const module = runtime.getRegistration(source, key, version);
                    assert.notStrictEqual(module, undefined);
                    assert.strictEqual(module!.version, expected);
                });
            }
        });
    });
    describe("resource", () => {
        describe("transferProperties", () => {
            before(() => {
                process.on("unhandledRejection", (reason, p) => {
                    assert.fail(`Unhandled Rejection at: ${p}, reason: ${reason}`);
                });
            });
            after(() => {
                process.removeAllListeners("unhandledRejection");
            });
            it("transferProperties does not throw", () => {
                const resolver = runtime.transferProperties({} as Resource, "wew", {
                    foo: "a",
                    baz: "b",
                });
                const err: any = new Error();
                (<any>err).code = grpc.status.CANCELLED;
                assert.strictEqual(isGrpcError(err), true);

                resolver["foo"]("", true, false, [], err);
                resolver["baz"]("", true, false, [], err);
            });
        });

        describe("prepareResource", () => {
            before(() => {
                process.on("unhandledRejection", (reason, p) => {
                    assert.fail(`Unhandled Rejection at: ${p}, reason: ${reason}`);
                });
            });
            after(() => {
                process.removeAllListeners("unhandledRejection");
            });
            it("prepareResource does not throw", async () => {
                const resolver = await runtime.prepareResource(
                    "",
                    {} as Resource,
                    undefined,
                    true,
                    false,
                    {},
                    {},
                    undefined,
                    undefined,
                );

                const err: any = new Error();
                (<any>err).code = grpc.status.CANCELLED;

                if (resolver.resolveID) {
                    resolver.resolveID("", true, err);
                } else {
                    assert.fail("resolver.resolveID is undefined");
                }

                resolver.resolveURN("", err);
            });
        });
    });
});
