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
import * as enginerpc from "../../proto/engine_grpc_pb";
import * as engineproto from "../../proto/engine_pb";
import { CallbackServer } from "../../runtime/callbacks";
import { createRunTokenInterceptor, processRunToken, runTokenServerInterceptors } from "../../runtime/grpcAuth";

describe("grpcAuth", () => {
    const savedToken = process.env.PULUMI_RPC_TOKEN;
    const savedMode = process.env.PULUMI_GRPC_AUTH;
    const servers: grpc.Server[] = [];

    function setEnv(name: string, value: string | undefined) {
        if (value === undefined) {
            delete process.env[name];
        } else {
            process.env[name] = value;
        }
    }

    afterEach(() => {
        setEnv("PULUMI_RPC_TOKEN", savedToken);
        setEnv("PULUMI_GRPC_AUTH", savedMode);
        servers.splice(0).forEach((s) => s.forceShutdown());
    });

    async function startServer(): Promise<number> {
        const server = new grpc.Server({ interceptors: runTokenServerInterceptors() });
        server.addService(enginerpc.EngineService, {
            getRootResource: (_call: any, callback: any) => callback(null, new engineproto.GetRootResourceResponse()),
        });
        servers.push(server);
        return new Promise<number>((resolve, reject) => {
            server.bindAsync("127.0.0.1:0", grpc.ServerCredentials.createInsecure(), (err, p) => {
                if (err) {
                    reject(err);
                } else {
                    resolve(p);
                }
            });
        });
    }

    async function call(port: number, token: string | undefined): Promise<grpc.status | undefined> {
        setEnv("PULUMI_RPC_TOKEN", token);
        const client = new enginerpc.EngineClient(`127.0.0.1:${port}`, grpc.credentials.createInsecure(), {
            interceptors: [createRunTokenInterceptor()],
        });
        try {
            await new Promise((resolve, reject) =>
                client.getRootResource(new engineproto.GetRootResourceRequest(), (err, resp) =>
                    err ? reject(err) : resolve(resp),
                ),
            );
            return undefined;
        } catch (err) {
            return (err as grpc.ServiceError).code;
        } finally {
            client.close();
        }
    }

    it("rejects calls without the run token in require mode", async () => {
        setEnv("PULUMI_RPC_TOKEN", "run-token");
        setEnv("PULUMI_GRPC_AUTH", "require");
        const port = await startServer();

        assert.strictEqual(await call(port, "run-token"), undefined);
        assert.strictEqual(await call(port, undefined), grpc.status.UNAUTHENTICATED);
        assert.strictEqual(await call(port, "wrong"), grpc.status.UNAUTHENTICATED);
    });

    it("accepts calls without the run token in warn mode", async () => {
        setEnv("PULUMI_RPC_TOKEN", "run-token");
        setEnv("PULUMI_GRPC_AUTH", "warn");
        const port = await startServer();

        const warnings: string[] = [];
        const warn = console.warn;
        console.warn = (message: string) => warnings.push(message);
        try {
            assert.strictEqual(await call(port, undefined), undefined);
            assert.strictEqual(await call(port, "wrong"), undefined);
        } finally {
            console.warn = warn;
        }
        assert.deepStrictEqual(warnings, [
            "accepting gRPC request with missing run token for /pulumirpc.Engine/GetRootResource",
        ]);
    });

    it("starts the callback server in require mode", async () => {
        setEnv("PULUMI_RPC_TOKEN", "run-token");
        setEnv("PULUMI_GRPC_AUTH", "require");
        const server = new CallbackServer(<any>{});
        try {
            const callback = await server.registerTransform(() => undefined);
            assert.match(callback.getTarget(), /^127\.0\.0\.1:\d+$/);
        } finally {
            server.shutdown();
        }
    });

    it("mints a process run token once and exports it", () => {
        setEnv("PULUMI_RPC_TOKEN", undefined);
        const token = processRunToken();
        assert.match(token, /^[A-Za-z0-9_-]{43}$/);
        assert.strictEqual(process.env.PULUMI_RPC_TOKEN, token);
        assert.strictEqual(processRunToken(), token);

        setEnv("PULUMI_RPC_TOKEN", "inherited-token");
        assert.strictEqual(processRunToken(), "inherited-token");
    });

    it("does not authenticate without a run token", () => {
        setEnv("PULUMI_RPC_TOKEN", undefined);
        setEnv("PULUMI_GRPC_AUTH", "require");
        assert.deepStrictEqual(runTokenServerInterceptors(), []);
    });

    it("rejects an invalid mode", () => {
        setEnv("PULUMI_RPC_TOKEN", "run-token");
        setEnv("PULUMI_GRPC_AUTH", "required");
        assert.throws(() => runTokenServerInterceptors(), /invalid gRPC auth mode "required"/);
    });
});
