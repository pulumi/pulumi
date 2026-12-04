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
import * as grpc from "@grpc/grpc-js";
import * as gstruct from "google-protobuf/google/protobuf/struct_pb";

import * as runtime from "../../runtime";
import { CallbackServer } from "../../runtime/callbacks";
import { specialOutputValueSig, specialResourceSig, specialSigKey } from "../../runtime/rpc";
import * as state from "../../runtime/state";
import * as callrpc from "../../proto/callback_grpc_pb";
import { Callback, CallbackInvokeRequest } from "../../proto/callback_pb";
import * as resproto from "../../proto/resource_pb";

function invokeTransform(callback: Callback, request: resproto.TransformRequest) {
    const client = new callrpc.CallbacksClient(callback.getTarget(), grpc.credentials.createInsecure());
    const invokeRequest = new CallbackInvokeRequest();
    invokeRequest.setToken(callback.getToken());
    invokeRequest.setRequest(request.serializeBinary());

    return new Promise<resproto.TransformResponse>((resolve, reject) => {
        client.invoke(invokeRequest, (err, response) => {
            client.close();
            if (err) {
                reject(err);
                return;
            }
            resolve(resproto.TransformResponse.deserializeBinary(response.getResponse_asU8()));
        });
    });
}

describe("transforms", () => {
    beforeEach(() => {
        runtime._reset();
        state.getStore().supportsOutputValues = true;
    });

    afterEach(() => {
        runtime._reset();
    });

    // TODO[pulumi/pulumi#25934]: Replace this test with a conformance test when PCL supports transforms.
    it("keeps the dependencies of output values", async () => {
        const dep = "urn:pulumi:stack::project::test:index:Resource::dep";
        const props = {
            unknown: { [specialSigKey]: specialOutputValueSig, dependencies: [dep] },
            known: { [specialSigKey]: specialOutputValueSig, value: "value", dependencies: [dep] },
        };

        const request = new resproto.TransformRequest();
        request.setType("test:index:Component");
        request.setName("component");
        request.setProperties(gstruct.Struct.fromJavaScript(props));
        request.setOptions(new resproto.TransformResourceOptions());

        const server = new CallbackServer({} as any);
        try {
            const callback = await server.registerTransform(async (args) => ({ props: args.props, opts: args.opts }));
            const response = await invokeTransform(callback, request);
            assert.deepStrictEqual(response.getProperties()?.toJavaScript(), props);
        } finally {
            server.shutdown();
        }
    });

    // TODO[pulumi/pulumi#25934]: Replace this test with a conformance test when PCL supports transforms.
    it("keeps unregistered resource references", async () => {
        state.getStore().supportsResourceReferences = true;

        const componentURN = "urn:pulumi:stack::project::my:index:Component::comp";
        const customURN = "urn:pulumi:stack::project::my:index:Custom::res";
        const props = {
            component: { [specialSigKey]: specialResourceSig, urn: componentURN },
            custom: { [specialSigKey]: specialResourceSig, urn: customURN, id: "res-id" },
        };

        const request = new resproto.TransformRequest();
        request.setType("test:index:Component");
        request.setName("component");
        request.setProperties(gstruct.Struct.fromJavaScript(props));
        request.setOptions(new resproto.TransformResourceOptions());

        const server = new CallbackServer({} as any);
        try {
            const callback = await server.registerTransform(async (args) => ({ props: args.props, opts: args.opts }));
            const response = await invokeTransform(callback, request);
            assert.deepStrictEqual(response.getProperties()?.toJavaScript(), props);
        } finally {
            server.shutdown();
        }
    });

    // TODO[pulumi/pulumi#25934]: Replace this test with a conformance test when PCL supports transforms.
    it("keeps hideDiffs", async () => {
        const options = new resproto.TransformResourceOptions();
        options.setHideDiffList(["foo", "bar"]);

        const request = new resproto.TransformRequest();
        request.setType("test:index:Resource");
        request.setName("resource");
        request.setCustom(true);
        request.setProperties(new gstruct.Struct());
        request.setOptions(options);

        const server = new CallbackServer({} as any);
        try {
            const callback = await server.registerTransform(async (args) => ({ props: args.props, opts: args.opts }));
            const response = await invokeTransform(callback, request);
            assert.deepStrictEqual(response.getOptions()?.getHideDiffList(), ["foo", "bar"]);
        } finally {
            server.shutdown();
        }
    });
});
