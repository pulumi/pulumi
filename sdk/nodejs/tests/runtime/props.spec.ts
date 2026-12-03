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
import {
    ComponentResource,
    CustomResource,
    DependencyResource,
    Inputs,
    Output,
    Resource,
    ResourceOptions,
    runtime,
    secret,
} from "../../index";
import * as log from "../../log";
import * as state from "../../runtime/state";
import { getStackTrace } from "../../runtime/stackTrace";

import * as gstruct from "google-protobuf/google/protobuf/struct_pb";

class TestComponentResource extends ComponentResource {
    constructor(name: string, opts?: ResourceOptions) {
        super("test:index:component", name, {}, opts);

        super.registerOutputs({});
    }
}

class TestCustomResource extends CustomResource {
    constructor(name: string, type?: string, opts?: ResourceOptions) {
        super(type || "test:index:custom", name, {}, opts);
    }
}

class TestErrorResource extends CustomResource {
    constructor(name: string) {
        super("error", name, {});
    }
}

class TestResourceModule implements runtime.ResourceModule {
    construct(name: string, type: string, urn: string): Resource {
        switch (type) {
            case "test:index:component":
                return new TestComponentResource(name, { urn });
            case "test:index:custom":
                return new TestCustomResource(name, type, { urn });
            default:
                throw new Error(`unknown resource type ${type}`);
        }
    }
}

class TestMocks implements runtime.Mocks {
    call(args: runtime.MockCallArgs): Record<string, any> {
        throw new Error(`unknown function ${args.token}`);
    }

    newResource(args: runtime.MockResourceArgs): { id: string | undefined; state: Record<string, any> } {
        switch (args.type) {
            case "test:index:component":
                return { id: undefined, state: {} };
            case "test:index:custom":
            case "test2:index:custom":
                return {
                    id: runtime.isDryRun() ? undefined : "test-id",
                    state: {},
                };
            case "error":
                throw new Error("this is an intentional error");
            default:
                throw new Error(`unknown resource type ${args.type}`);
        }
    }
}

// eslint-disable-next-line @typescript-eslint/naming-convention,no-underscore-dangle,id-blacklist,id-match
const TestStrEnum = {
    Foo: "foo",
    Bar: "bar",
} as const;

// eslint-disable-next-line @typescript-eslint/no-redeclare
type TestStrEnum = (typeof TestStrEnum)[keyof typeof TestStrEnum];

// eslint-disable-next-line @typescript-eslint/naming-convention,no-underscore-dangle,id-blacklist,id-match
const TestIntEnum = {
    One: 1,
    Zero: 0,
} as const;

// eslint-disable-next-line @typescript-eslint/no-redeclare
type TestIntEnum = (typeof TestIntEnum)[keyof typeof TestIntEnum];

// eslint-disable-next-line @typescript-eslint/naming-convention,no-underscore-dangle,id-blacklist,id-match
const TestNumEnum = {
    One: 1.0,
    ZeroPointOne: 0.1,
} as const;

// eslint-disable-next-line @typescript-eslint/no-redeclare
type TestNumEnum = (typeof TestNumEnum)[keyof typeof TestNumEnum];

// eslint-disable-next-line @typescript-eslint/naming-convention,no-underscore-dangle,id-blacklist,id-match
const TestBoolEnum = {
    One: true,
    Zero: false,
} as const;

// eslint-disable-next-line @typescript-eslint/no-redeclare
type TestBoolEnum = (typeof TestBoolEnum)[keyof typeof TestBoolEnum];

interface TestInputs {
    aNum: number;
    bStr: string;
    cUnd: undefined;
    dArr: Promise<Array<any>>;
    id: string;
    urn: string;
    strEnum: TestStrEnum;
    intEnum: TestIntEnum;
    numEnum: TestNumEnum;
    boolEnum: TestBoolEnum;
}

describe("runtime", () => {
    beforeEach(() => {
        runtime._reset();
        runtime._resetResourcePackages();
        runtime._resetResourceModules();
    });

    describe("transferProperties", () => {
        describe("output values", () => {
            function* generateTests() {
                const testValues = [
                    { value: undefined, expected: null },
                    { value: null, expected: null },
                    { value: 0, expected: 0 },
                    { value: 1, expected: 1 },
                    { value: "", expected: "" },
                    { value: "hi", expected: "hi" },
                    { value: {}, expected: {} },
                    { value: [], expected: [] },
                ];
                for (const tv of testValues) {
                    for (const deps of [[], ["fakeURN1", "fakeURN2"]]) {
                        for (const isKnown of [true, false]) {
                            for (const isSecret of [true, false]) {
                                const resources = deps.map((dep) => new DependencyResource(dep));
                                yield {
                                    name:
                                        `Output(${JSON.stringify(deps)}, ${JSON.stringify(tv.value)}, ` +
                                        `isKnown=${isKnown}, isSecret=${isSecret})`,
                                    input: new Output(
                                        resources,
                                        Promise.resolve(tv.value),
                                        Promise.resolve(isKnown),
                                        Promise.resolve(isSecret),
                                        Promise.resolve([]),
                                    ),
                                    expected: {
                                        [runtime.specialSigKey]: runtime.specialOutputValueSig,
                                        ...(isKnown && { value: tv.expected }),
                                        ...(isSecret && { secret: isSecret }),
                                        ...(deps.length > 0 && { dependencies: deps }),
                                    },
                                    expectedRoundTrip: new Output(
                                        resources,
                                        Promise.resolve(isKnown ? tv.expected : undefined),
                                        Promise.resolve(isKnown),
                                        Promise.resolve(isSecret),
                                        Promise.resolve([]),
                                    ),
                                };
                            }
                        }
                    }
                }
            }

            async function assertOutputsEqual<T>(a: Output<T>, e: Output<T>) {
                async function urns(res: Set<Resource>): Promise<Set<string>> {
                    const result = new Set<string>();
                    for (const r of res) {
                        result.add(await r.urn.promise());
                    }
                    return result;
                }

                assert.deepStrictEqual(await urns(a.resources()), await urns(e.resources()));
                assert.deepStrictEqual(await a.isKnown, await e.isKnown);
                assert.deepStrictEqual(await a.promise(), await e.promise());
                assert.deepStrictEqual(await a.isSecret, await e.isSecret);
                assert.deepStrictEqual(await urns(await a.allResources!()), await urns(await e.allResources!()));
            }

            for (const test of generateTests()) {
                it(`marshals ${test.name} correctly`, async () => {
                    state.getStore().supportsOutputValues = true;

                    const inputs = { value: test.input };
                    const expected = { value: test.expected };

                    const actual = await runtime.serializeProperties("test", inputs, { keepOutputValues: true });
                    assert.deepStrictEqual(actual, expected);

                    // Roundtrip.
                    const back = runtime.deserializeProperties(gstruct.Struct.fromJavaScript(actual));
                    await assertOutputsEqual(back.value, test.expectedRoundTrip);
                });
            }
        });

        it("marshals basic properties correctly", async () => {
            const inputs: TestInputs = {
                aNum: 42,
                bStr: "a string",
                cUnd: undefined,
                dArr: Promise.resolve(["x", 42, Promise.resolve(true), Promise.resolve(undefined)]),
                id: "foo",
                urn: "bar",
                strEnum: TestStrEnum.Foo,
                intEnum: TestIntEnum.One,
                numEnum: TestNumEnum.One,
                boolEnum: TestBoolEnum.One,
            };
            // Serialize and then deserialize all the properties, checking that they round-trip as expected.
            const transfer = gstruct.Struct.fromJavaScript(await runtime.serializeProperties("test", inputs));
            const result = runtime.deserializeProperties(transfer);
            assert.strictEqual(result.aNum, 42);
            assert.strictEqual(result.bStr, "a string");
            assert.strictEqual(result.cUnd, undefined);
            assert.deepStrictEqual(result.dArr, ["x", 42, true, null]);
            assert.strictEqual(result.id, "foo");
            assert.strictEqual(result.urn, "bar");
            assert.strictEqual(result.strEnum, TestStrEnum.Foo);
            assert.strictEqual(result.intEnum, TestIntEnum.One);
            assert.strictEqual(result.numEnum, TestNumEnum.One);
            assert.strictEqual(result.boolEnum, TestBoolEnum.One);
        });
        it("marshals secrets correctly", async () => {
            const inputs: Inputs = {
                secret1: secret(1),
                secret2: secret(undefined),
            };

            // Serialize and then deserialize all the properties, checking that they round-trip as expected.
            state.getStore().supportsSecrets = true;
            let transfer = gstruct.Struct.fromJavaScript(await runtime.serializeProperties("test", inputs));
            let result = runtime.deserializeProperties(transfer);
            assert.ok(runtime.isRpcSecret(result.secret1));
            assert.ok(runtime.isRpcSecret(result.secret2));
            assert.strictEqual(runtime.unwrapRpcSecret(result.secret1), 1);
            assert.strictEqual(runtime.unwrapRpcSecret(result.secret2), null);

            // Serialize and then deserialize all the properties, checking that they round-trip as expected.
            state.getStore().supportsSecrets = false;
            transfer = gstruct.Struct.fromJavaScript(await runtime.serializeProperties("test", inputs));
            result = runtime.deserializeProperties(transfer);
            assert.ok(!runtime.isRpcSecret(result.secret1));
            assert.ok(!runtime.isRpcSecret(result.secret2));
            assert.strictEqual(result.secret1, 1);
            assert.strictEqual(result.secret2, undefined);
        });
        it("canonicalizes nested secrets to a single envelope", async () => {
            state.getStore().supportsSecrets = true;

            // A value that arrives shaped as Secret(Secret("...")), e.g. from state written
            // by an engine or provider that nested secret envelopes, must round-trip as a
            // canonical single envelope rather than gaining or keeping extra layers.
            const nested = {
                [runtime.specialSigKey]: runtime.specialSecretSig,
                value: {
                    [runtime.specialSigKey]: runtime.specialSecretSig,
                    value: "shh",
                },
            };

            // Deserialization collapses the envelopes.
            const deserialized = runtime.deserializeProperties(gstruct.Struct.fromJavaScript({ prop: nested }));
            assert.ok(runtime.isRpcSecret(deserialized.prop));
            assert.strictEqual(deserialized.prop.value, "shh");

            // unwrapRpcSecret removes all consecutive envelopes.
            assert.strictEqual(runtime.unwrapRpcSecret(nested), "shh");

            // Serializing an already-serialized secret envelope must not wrap it again.
            const inputs: Inputs = {
                secret: secret(deserialized.prop),
            };
            const serialized = await runtime.serializeProperties("test", inputs);
            assert.ok(runtime.isRpcSecret(serialized.secret));
            assert.strictEqual(serialized.secret.value, "shh");

            // Objects and arrays with secret descendants still hoist a single envelope.
            const roundTripped = runtime.deserializeProperties(
                gstruct.Struct.fromJavaScript({
                    map: { plain: "a value", nested: nested },
                    list: ["a value", nested],
                }),
            );
            assert.ok(runtime.isRpcSecret(roundTripped.map));
            assert.ok(!runtime.isRpcSecret(roundTripped.map.value.nested));
            assert.strictEqual(roundTripped.map.value.nested, "shh");
            assert.ok(runtime.isRpcSecret(roundTripped.list));
            assert.strictEqual(roundTripped.list.value[1], "shh");
        });
        it("marshals resource references correctly during preview", async () => {
            runtime._setIsDryRun(true);
            runtime.setMocks(new TestMocks());

            const component = new TestComponentResource("test");
            const custom = new TestCustomResource("test");

            const componentURN = await component.urn.promise();
            const customURN = await custom.urn.promise();
            const customID = await custom.id.promise();

            const inputs: Inputs = {
                component: component,
                custom: custom,
            };

            state.getStore().supportsResourceReferences = true;

            let serialized = await runtime.serializeProperties("test", inputs);
            assert.deepEqual(serialized, {
                component: {
                    [runtime.specialSigKey]: runtime.specialResourceSig,
                    urn: componentURN,
                },
                custom: {
                    [runtime.specialSigKey]: runtime.specialResourceSig,
                    urn: customURN,
                    id: customID,
                },
            });

            state.getStore().supportsResourceReferences = false;
            serialized = await runtime.serializeProperties("test", inputs);
            assert.deepEqual(serialized, {
                component: componentURN,
                custom: customID ? customID : runtime.unknownValue,
            });
        });

        it("marshals resource references correctly during update", async () => {
            runtime.setMocks(new TestMocks());

            const component = new TestComponentResource("test");
            const custom = new TestCustomResource("test");

            const componentURN = await component.urn.promise();
            const customURN = await custom.urn.promise();
            const customID = await custom.id.promise();

            const inputs: Inputs = {
                component: component,
                custom: custom,
            };

            state.getStore().supportsResourceReferences = true;

            let serialized = await runtime.serializeProperties("test", inputs);
            assert.deepEqual(serialized, {
                component: {
                    [runtime.specialSigKey]: runtime.specialResourceSig,
                    urn: componentURN,
                },
                custom: {
                    [runtime.specialSigKey]: runtime.specialResourceSig,
                    urn: customURN,
                    id: customID,
                },
            });

            state.getStore().supportsResourceReferences = false;
            serialized = await runtime.serializeProperties("test", inputs);
            assert.deepEqual(serialized, {
                component: componentURN,
                custom: customID,
            });
        });

        describe("determines resource reference dependencies correctly", async () => {
            runtime.setMocks(new TestMocks());

            const custom1 = new TestCustomResource("custom1");
            const custom2 = new TestCustomResource("custom1");

            const inputs: Inputs = {
                resources: [custom1, custom2],
            };

            const tests = [
                {
                    supports: true,
                    exclude: true,
                    expected: [],
                },
                {
                    supports: true,
                    exclude: false,
                    expected: [custom1, custom2],
                },
                {
                    supports: false,
                    exclude: true,
                    expected: [custom1, custom2],
                },
                {
                    supports: false,
                    exclude: false,
                    expected: [custom1, custom2],
                },
            ];

            for (const test of tests) {
                it(`supportsResourceRefs=${test.supports}, excludeResourceRefsFromDeps=${test.exclude}`, async () => {
                    state.getStore().supportsResourceReferences = test.supports;
                    const [_, deps] = await runtime.serializePropertiesReturnDeps("test", inputs, {
                        excludeResourceReferencesFromDependencies: test.exclude,
                    });
                    assert.deepEqual(deps, new Map().set("resources", new Set(test.expected)));
                });
            }
        });
    });

    describe("deserializeProperty", () => {
        it("fails on unsupported secret values", () => {
            assert.throws(() =>
                runtime.deserializeProperty({
                    [runtime.specialSigKey]: runtime.specialSecretSig,
                }),
            );
        });
        it("fails on unknown signature keys", () => {
            assert.throws(() =>
                runtime.deserializeProperty({
                    [runtime.specialSigKey]: "foobar",
                }),
            );
        });
        it("pushed secretness up correctly", () => {
            const secretValue = {
                [runtime.specialSigKey]: runtime.specialSecretSig,
                value: "a secret value",
            };

            const props = gstruct.Struct.fromJavaScript({
                regular: "a normal value",
                list: ["a normal value", "another value", secretValue],
                map: { regular: "a normal value", secret: secretValue },
                mapWithList: {
                    regular: "a normal value",
                    list: ["a normal value", secretValue],
                },
                listWithMap: [
                    {
                        regular: "a normal value",
                        secret: secretValue,
                    },
                ],
            });

            const result = runtime.deserializeProperties(props);

            // Regular had no secrets in it, so it is returned as is.
            assert.strictEqual(result.regular, "a normal value");

            // One of the elements in the list was a secret, so the secretness is promoted to top level.
            assert.strictEqual(result.list[runtime.specialSigKey], runtime.specialSecretSig);
            assert.strictEqual(result.list.value[0], "a normal value");
            assert.strictEqual(result.list.value[1], "another value");
            assert.strictEqual(result.list.value[2], "a secret value");

            // One of the values of the map was a secret, so the secretness is promoted to top level.
            assert.strictEqual(result.map[runtime.specialSigKey], runtime.specialSecretSig);
            assert.strictEqual(result.map.value.regular, "a normal value");
            assert.strictEqual(result.map.value.secret, "a secret value");

            // The nested map had a secret in one of the values, so the entire thing becomes a secret.
            assert.strictEqual(result.mapWithList[runtime.specialSigKey], runtime.specialSecretSig);
            assert.strictEqual(result.mapWithList.value.regular, "a normal value");
            assert.strictEqual(result.mapWithList.value.list[0], "a normal value");
            assert.strictEqual(result.mapWithList.value.list[1], "a secret value");

            // An array element contained a secret (via a nested map), so the entrie array becomes a secret.
            assert.strictEqual(result.listWithMap[runtime.specialSigKey], runtime.specialSecretSig);
            assert.strictEqual(result.listWithMap.value[0].regular, "a normal value");
            assert.strictEqual(result.listWithMap.value[0].secret, "a secret value");
        });
        it("deserializes resource references properly during preview", async () => {
            runtime.setMocks(new TestMocks());
            state.getStore().supportsResourceReferences = true;
            runtime.registerResourceModule("test", "index", new TestResourceModule());

            const component = new TestComponentResource("test");
            const custom = new TestCustomResource("test");
            const unregistered = new TestCustomResource("test", "test2:index:custom");

            const componentURN = await component.urn.promise();
            const customURN = await custom.urn.promise();
            const customID = await custom.id.promise();
            const unregisteredURN = await unregistered.urn.promise();
            const unregisteredID = await unregistered.id.promise();

            const outputs = {
                component: {
                    [runtime.specialSigKey]: runtime.specialResourceSig,
                    urn: componentURN,
                },
                custom: {
                    [runtime.specialSigKey]: runtime.specialResourceSig,
                    urn: customURN,
                    id: customID,
                },
                unregistered: {
                    [runtime.specialSigKey]: runtime.specialResourceSig,
                    urn: unregisteredURN,
                    id: unregisteredID,
                },
            };

            const deserialized = runtime.deserializeProperty(outputs);
            assert.ok((<ComponentResource>deserialized["component"]).__pulumiComponentResource);
            assert.ok((<CustomResource>deserialized["custom"]).__pulumiCustomResource);
            assert.deepEqual(deserialized["unregistered"], unregisteredID);
        });
        it("deserializes resource references using explicit name and type", async () => {
            runtime.setMocks(new TestMocks());
            state.getStore().supportsResourceReferences = true;
            runtime.registerResourceModule("test", "index", new TestResourceModule());

            const custom = new TestCustomResource("test");
            const customURN = await custom.urn.promise();
            const customID = await custom.id.promise();

            const outputs = {
                custom: {
                    [runtime.specialSigKey]: runtime.specialResourceSig,
                    urn: customURN,
                    id: customID,
                    name: "name::from::field",
                    type: "test:index:custom",
                },
            };

            const deserialized = runtime.deserializeProperty(outputs);
            const customRef = <CustomResource>deserialized["custom"];

            assert.ok(customRef.__pulumiCustomResource);
            assert.strictEqual(customRef.__name, "name::from::field");
            assert.strictEqual(customRef.__pulumiType, "test:index:custom");
            assert.strictEqual(await customRef.urn.promise(), customURN);
        });
    });

    describe("serialization errors", () => {
        it("augments the original error in place with the failing property name", async () => {
            const original = new Error("inner boom");
            const rejected = Promise.reject(original);

            await assert.rejects(
                runtime.serializeProperties("test", { badProp: rejected }),
                (err: Error) => err === original && err.message.includes('"badProp"'),
            );
        });

        it("names the property even when nested under other accepted keys", async () => {
            const ok = Promise.resolve("fine");
            const rejected = Promise.reject(new Error("inner boom"));

            await assert.rejects(runtime.serializeProperties("test", { good: ok, badProp: rejected }), (err: Error) =>
                err.message.includes('"badProp"'),
            );
        });

        it("names the property for a circular reference", async () => {
            const circular: any = {};
            circular.self = circular;

            await assert.rejects(runtime.serializeProperties("test", { badProp: circular }), (err: Error) =>
                err.message.includes('"badProp"'),
            );
        });
    });

    describe("invoke and call serialization errors", () => {
        it("logs an error and rejects the output when invoke arguments fail to serialize", async () => {
            runtime.setMocks(new TestMocks());

            const errors: string[] = [];
            const original = log.error;
            (log as any).error = (msg: string) => {
                errors.push(msg);
            };

            try {
                const rejected = Promise.reject(new Error("invoke arg boom"));
                const result = runtime.invokeOutput("test:index:fn", { badArg: rejected });

                await assert.rejects(result.promise(), (err: Error) => err.message.includes('"badArg"'));
                // Observe the other rejected facets so they aren't reported as unhandled.
                await result.isKnown.catch(() => undefined);
                await result.isSecret.catch(() => undefined);
            } finally {
                (log as any).error = original;
            }

            assert.ok(
                errors.some((m) => m.includes("serializing arguments for invoke") && m.includes('"badArg"')),
                `expected a serialization error log, got: ${JSON.stringify(errors)}`,
            );
        });

        it("logs an error and rejects the output when call arguments fail to serialize", async () => {
            runtime.setMocks(new TestMocks());

            const errors: string[] = [];
            const original = log.error;
            (log as any).error = (msg: string) => {
                errors.push(msg);
            };

            try {
                const rejected = Promise.reject(new Error("call arg boom"));
                const result = runtime.call("test:index:fn", { badArg: rejected });

                await assert.rejects(result.promise(), (err: Error) => err.message.includes('"badArg"'));
                // Observe the other rejected facets so they aren't reported as unhandled.
                await result.isKnown.catch(() => undefined);
                await result.isSecret.catch(() => undefined);
            } finally {
                (log as any).error = original;
            }

            assert.ok(
                errors.some((m) => m.includes("serializing arguments for call") && m.includes('"badArg"')),
                `expected a serialization error log, got: ${JSON.stringify(errors)}`,
            );
        });
    });

    describe("resource error handling", () => {
        it("registerResource errors propagate appropriately", async () => {
            runtime.setMocks(new TestMocks());

            await assert.rejects(
                async () => {
                    const errResource = new TestErrorResource("test");
                    const customURN = await errResource.urn.promise();
                    const customID = await errResource.id.promise();
                },
                (err: Error) => {
                    const containsMessage = err.stack!.indexOf("this is an intentional error") >= 0;
                    const containsRegisterResource = err.stack!.indexOf("registerResource") >= 0;
                    return containsMessage && containsRegisterResource;
                },
            );
        });
    });
});

describe("invoke source context", () => {
    for (const variant of ["invoke", "invokeSingle", "invokeOutput", "invokeSingleOutput"] as const) {
        for (const parentHandle of ["", "caller-stack"]) {
            it(`${variant} preserves its initiation context with parent ${JSON.stringify(parentHandle)}`, async () => {
                await state.withLocalStorage(async function program() {
                    runtime.setMocks(new TestMocks());
                    state.setParentStackTraceHandle(parentHandle);
                    const requests: any[] = [];
                    const monitor = state.getStore().settings.monitor!;
                    monitor.invoke = ((request: any, callback: any) => {
                        requests.push(request);
                        callback(null, {
                            getFailuresList: () => [],
                            getReturn: () => gstruct.Struct.fromJavaScript({ value: "ok" }),
                        });
                    }) as any;
                    const invoke: (tok: string, props: Inputs) => Promise<any> | Output<any> = runtime[variant];
                    function sdkWrapper() {
                        return invoke("test:index:lookup", {});
                    }
                    const callSite = getStackTrace(0)[0]!;
                    const result = sdkWrapper();
                    state.setParentStackTraceHandle("later-context");
                    if (Output.isInstance(result)) {
                        await result.promise();
                    } else {
                        await result;
                    }
                    assert.strictEqual(requests.length, 1);
                    const req = requests[0];
                    const source = req.getSourceposition();
                    assert.ok(source.getUri().endsWith("/props.spec.ts"), source.getUri());
                    assert.strictEqual(source.getLine(), callSite.line + 1);
                    const frames = req.getStacktrace().getFramesList();
                    assert.ok(frames[0].getPc().getUri().endsWith("/runtime/invoke.ts"));
                    assert.strictEqual(frames[0].getModule(), "@pulumi/pulumi");
                    assert.strictEqual(frames[0].getOrigin(), "pulumi");
                    assert.ok(
                        frames.some(
                            (frame: any) =>
                                frame.getPc()?.getUri() === source.getUri() &&
                                frame.getPc()?.getLine() === source.getLine(),
                        ),
                    );
                    assert.strictEqual(req.getParentstacktracehandle(), parentHandle);
                });
            });
        }
    }
});
