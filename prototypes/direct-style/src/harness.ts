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

// Runs a program against Pulumi's mock monitor and prints, as JSON, exactly what the program asked the engine
// to do: every RegisterResource request (type, name, serialized inputs including secret and unknown markers,
// resource dependencies and per-property dependencies, and when it arrived), plus the stack outputs.
//
//   node dist/harness.js <program.ts> <preview|update> <direct|classic>

process.env.PULUMI_CONFIG = JSON.stringify({ "proj:env": "prod", "proj:dbPassword": "hunter2" });
process.env.PULUMI_CONFIG_SECRET_KEYS = JSON.stringify(["proj:dbPassword"]);

/* eslint-disable @typescript-eslint/no-var-requires */
const pulumi = require("@pulumi/pulumi");
const { MockMonitor } = require("@pulumi/pulumi/runtime/mocks");
const settings = require("@pulumi/pulumi/runtime/settings");
const rpc = require("@pulumi/pulumi/runtime/rpc");
const { register } = require("./register");

const [program, mode, style] = process.argv.slice(2);
const preview = mode === "preview";
const UNKNOWN = rpc.unknownValue;
const DELAY_MS = 300; // simulated provider latency per resource

// Outputs that providers compute. During preview they are unknown, as they would be for new resources.
function computed(type: string, name: string, inputs: any): Record<string, any> {
    const v = (x: any) => (preview ? UNKNOWN : x);
    switch (type) {
        case "aws:s3/bucket:Bucket":
            return {
                bucket: v(`${name}-4f9a2c`),
                arn: v(`arn:aws:s3:::${name}-4f9a2c`),
                bucketDomainName: v(`${name}-4f9a2c.s3.amazonaws.com`),
                region: v("us-east-1"),
            };
        case "aws:sqs/queue:Queue":
            return {
                arn: v(`arn:aws:sqs:us-east-1:123456789012:${inputs.name ?? name}`),
                url: v(`https://sqs.us-east-1.amazonaws.com/123456789012/${inputs.name ?? name}`),
            };
        default:
            return { arn: v(`arn:aws:${type}:${name}`) };
    }
}

// Arrival times are measured from the first registration so that module loading does not add noise.
let start: number | undefined;
const registrations: any[] = [];
const origRegister = MockMonitor.prototype.registerResource;
MockMonitor.prototype.registerResource = function (req: any, cb: any) {
    const propertyDependencies: Record<string, string[]> = {};
    req.getPropertydependenciesMap().forEach((v: any, k: string) => {
        propertyDependencies[k] = v.getUrnsList().map(shortUrn).sort();
    });
    start ??= Date.now();
    registrations.push({
        type: req.getType(),
        name: req.getName(),
        arrivedAfterMs: Math.round((Date.now() - start) / 100) * 100,
        inputs: req.getObject().toJavaScript(),
        dependencies: req.getDependenciesList().map(shortUrn).sort(),
        propertyDependencies,
    });
    return origRegister.call(this, req, cb);
};

function shortUrn(urn: string) {
    return urn.split("::").slice(2).join("::");
}

pulumi.runtime.setMocks(
    {
        newResource: async (args: any) => {
            await new Promise((r) => setTimeout(r, DELAY_MS));
            return { id: preview ? undefined : `${args.name}-id`, state: { ...args.inputs, ...computed(args.type, args.name, args.inputs) } };
        },
        call: async (args: any) => args.inputs,
    },
    "proj",
    "dev",
    preview,
);

register(style === "direct");

(async () => {
    let error: string | undefined;
    let exportsObj: any = {};
    try {
        exportsObj = require(require("path").resolve(program));
    } catch (e: any) {
        error = e.message;
    }
    await settings.waitForRPCs();
    const outputs: Record<string, any> = {};
    for (const k of Object.keys(exportsObj).sort()) {
        outputs[k] = await rpc.serializeProperty(`export ${k}`, exportsObj[k], new Set(), { keepOutputValues: false });
    }
    await settings.waitForRPCs();
    registrations.sort((a, b) => (a.type + a.name).localeCompare(b.type + b.name));
    process.stdout.write(JSON.stringify({ error, registrations, outputs }, null, 2) + "\n");
})();
