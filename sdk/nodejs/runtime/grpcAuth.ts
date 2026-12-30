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

import * as grpc from "@grpc/grpc-js";
import * as crypto from "crypto";

const authMetadataKey = "authorization";
const bearerPrefix = "Bearer ";
const authModes = ["disable", "warn", "require"];

function runToken(): string | undefined {
    return process.env.PULUMI_RPC_TOKEN || undefined;
}

/**
 * Returns the run token shared by everything in this process. Reuses PULUMI_RPC_TOKEN if it is set, and otherwise
 * mints a token and sets PULUMI_RPC_TOKEN so that child processes and in-process clients pick it up.
 *
 * @internal
 */
export function processRunToken(): string {
    let token = runToken();
    if (!token) {
        token = crypto.randomBytes(32).toString("base64url");
        process.env.PULUMI_RPC_TOKEN = token;
    }
    return token;
}

function authMode(): string {
    const mode = process.env.PULUMI_GRPC_AUTH || "disable";
    if (!authModes.includes(mode)) {
        throw new Error(`invalid gRPC auth mode "${mode}": must be one of "disable", "warn" or "require"`);
    }
    return mode;
}

/**
 * Creates a gRPC client interceptor that attaches the run token in PULUMI_RPC_TOKEN as a bearer token to every call.
 *
 * @internal
 */
export function createRunTokenInterceptor(): grpc.Interceptor {
    return (opts, nextCall) => {
        return new grpc.InterceptingCall(nextCall(opts), {
            start: (metadata, listener, next) => {
                const token = runToken();
                if (token) {
                    metadata.set(authMetadataKey, bearerPrefix + token);
                }
                next(metadata, listener);
            },
        });
    };
}

/**
 * Returns gRPC metadata that carries the run token in PULUMI_RPC_TOKEN as a bearer token, for clients that take
 * metadata instead of interceptors.
 *
 * @internal
 */
export function runTokenMetadata(): grpc.Metadata {
    const metadata = new grpc.Metadata();
    const token = runToken();
    if (token) {
        metadata.set(authMetadataKey, bearerPrefix + token);
    }
    return metadata;
}

function problem(metadata: grpc.Metadata, expected: Buffer): string | undefined {
    const values = metadata.get(authMetadataKey);
    if (values.length === 0) {
        return "missing";
    }
    const value = values[0];
    if (values.length !== 1 || typeof value !== "string" || !value.startsWith(bearerPrefix)) {
        return "invalid";
    }
    const token = Buffer.from(value.slice(bearerPrefix.length));
    if (token.length !== expected.length || !crypto.timingSafeEqual(token, expected)) {
        return "invalid";
    }
    return undefined;
}

/**
 * Returns gRPC server interceptors that authenticate requests against PULUMI_RPC_TOKEN in the mode set by
 * PULUMI_GRPC_AUTH.
 *
 * @internal
 */
export function runTokenServerInterceptors(): grpc.ServerInterceptor[] {
    const mode = authMode();
    const token = runToken();
    if (!token) {
        return [];
    }
    const expected = Buffer.from(token);
    let warned = false;
    return [
        (methodDescriptor, call) =>
            new grpc.ServerInterceptingCall(call, {
                start: (next) => {
                    next({
                        onReceiveMetadata: (metadata, mdNext) => {
                            const p = problem(metadata, expected);
                            if (p === undefined) {
                                mdNext(metadata);
                            } else if (mode === "require") {
                                call.sendStatus({ code: grpc.status.UNAUTHENTICATED, details: `${p} run token` });
                            } else {
                                if (mode === "warn" && !warned) {
                                    warned = true;
                                    console.warn(
                                        `accepting gRPC request with ${p} run token for ${methodDescriptor.path}`,
                                    );
                                }
                                mdNext(metadata);
                            }
                        },
                    });
                },
            }),
    ];
}
