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

import { randomUUID } from "crypto";
import * as fs from "fs";
import * as os from "os";
import * as path from "path";

import { LocalWorkspaceOptions, ProjectRuntime, Stack } from "../../automation";

/** @internal */
export function getTestSuffix() {
    return randomUUID();
}

/** @internal */
export function getTestOrg() {
    // Without an access token, the tests use a file backend, which only accepts this organization.
    if (!process.env.PULUMI_ACCESS_TOKEN) {
        return "organization";
    }
    return process.env.PULUMI_TEST_ORG || "pulumi-test";
}

/**
 * Returns the value of the environment variable `name`, which holds a secret that CI provides.
 *
 * If the variable is empty, outside of CI (`CI` is not "true") the test is skipped. In CI, the test is skipped only
 * when PULUMI_CI_SECRETS_UNAVAILABLE is "true", and fails otherwise, so that a missing secret cannot silently disable
 * a test.
 *
 * @internal
 */
export function requireSecret(ctx: Mocha.Context, name: string): string {
    const value = process.env[name];
    if (value) {
        return value;
    }
    if (process.env.CI !== "true") {
        return ctx.skip();
    }
    const unavailable = process.env.PULUMI_CI_SECRETS_UNAVAILABLE;
    switch (unavailable) {
        case "true":
            return ctx.skip();
        case undefined:
        case "":
        case "false":
            throw new Error(`${name} is not set; set PULUMI_CI_SECRETS_UNAVAILABLE=true if CI cannot provide secrets`);
        default:
            throw new Error(`PULUMI_CI_SECRETS_UNAVAILABLE must be "true" or "false", got "${unavailable}"`);
    }
}

/**
 * Augments the provided {@link LocalWorkspaceOptions} so that they reference a
 * either a file backend or a cloud backend, depending on whether PULUMI_ACCESS_TOKEN
 * is set in the environment.
 *
 * @internal
 */
export function withTestBackend(
    opts?: LocalWorkspaceOptions,
    name?: string,
    description?: string,
    runtime?: string,
): LocalWorkspaceOptions {
    if (process.env.PULUMI_ACCESS_TOKEN) {
        return withCloudBackend(opts, name, description, runtime);
    }
    return withTemporaryFileBackend(opts, name, description, runtime);
}

function withCloudBackend(
    opts?: LocalWorkspaceOptions,
    name?: string,
    description?: string,
    runtime?: string,
): LocalWorkspaceOptions {
    let url = "https://api.pulumi.com";
    if (process.env.PULUMI_BACKEND_URL) {
        url = process.env.PULUMI_BACKEND_URL;
    }
    const backend = {
        url: url,
    };
    if (name === undefined) {
        name = "node_test";
    }
    if (runtime === undefined) {
        runtime = "nodejs";
    }
    return {
        ...opts,
        projectSettings: {
            // We are obliged to provide a name and runtime if we provide project
            // settings, so we do so, but we spread in the provided project settings
            // afterwards so that the caller can override them if need be.
            name: name,
            runtime: runtime as ProjectRuntime,
            description: description,

            ...opts?.projectSettings,
            backend,
        },
    };
}

function withTemporaryFileBackend(
    opts?: LocalWorkspaceOptions,
    name?: string,
    description?: string,
    runtime?: string,
): LocalWorkspaceOptions {
    const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "nodejs-tests-automation-"));

    const backend = { url: `file://${tmpDir}` };

    if (name === undefined) {
        name = "node_test";
    }
    if (runtime === undefined) {
        runtime = "nodejs";
    }

    return withTestConfigPassphrase({
        ...opts,
        pulumiHome: tmpDir,
        projectSettings: {
            // We are obliged to provide a name and runtime if we provide project
            // settings, so we do so, but we spread in the provided project settings
            // afterwards so that the caller can override them if need be.
            name: name,
            runtime: runtime as ProjectRuntime,
            description: description,

            ...opts?.projectSettings,
            backend,
        },
    });
}

/**
 * Augments the provided {@link LocalWorkspaceOptions} so that they set up an
 * environment containing a test `PULUMI_CONFIG_PASSPHRASE` variable suitable
 * for use with a local file backend.
 */
function withTestConfigPassphrase(opts?: LocalWorkspaceOptions): LocalWorkspaceOptions {
    return {
        ...opts,
        envVars: {
            ...opts?.envVars,
            PULUMI_CONFIG_PASSPHRASE: "test",
        },
    };
}

/**
 * Runs a test function with a stack, ensuring the stack is destroyed and
 * removed after the test completes, even if the test fails.
 *
 * Set destroy to false to skip the destroy step.
 *
 * @internal
 */
export async function withStack<T>(
    stack: Stack,
    fn: (stack: Stack) => Promise<T>,
    { destroy = true }: { destroy?: boolean } = {},
): Promise<T> {
    try {
        return await fn(stack);
    } finally {
        try {
            if (destroy) {
                await stack.destroy();
            }
        } finally {
            await stack.workspace.removeStack(stack.name, { force: true });
        }
    }
}
