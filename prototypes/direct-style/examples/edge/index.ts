// Exercises runtime behaviour only (not type-checked): it mixes in a legacy `.apply`, which does not type-check in direct mode.
import * as pulumi from "@pulumi/pulumi";
import * as aws from "@pulumi/aws";

// A component written in direct style.
class Website extends pulumi.ComponentResource {
    public readonly url: string;
    constructor(name: string, opts?: pulumi.ComponentResourceOptions) {
        super("demo:index:Website", name, {}, opts);
        const bucket = new aws.s3.Bucket(`${name}-bucket`, {}, { parent: this });
        this.url = `https://${bucket.bucketDomainName}`;
        this.registerOutputs({ url: this.url });
    }
}
const web = new Website("web");

// Legacy code keeps working inside a direct-style program.
const legacy = web.url.apply((u) => u.toUpperCase());

// Array methods over an eventual array: the callback runs once the array is known.
const bucket = new aws.s3.Bucket("data");
const parts = bucket.arn.split(":").filter((p) => p.length > 0).map((p) => p.toUpperCase());

// Object spread and destructuring of eventual values.
const tags = { ...{ team: "infra" }, owner: bucket.bucket };
new aws.s3.Bucket("tagged", { tags });

export const url = web.url;
export const legacyUrl = legacy;
export const partCount = parts.length;

// A loop that needs a value that only exists after deployment.
function bucketsFor(parts: string[]) {
    for (const p of parts) {
        new aws.s3.Bucket(`b-${p}`);
    }
}
if (process.env.LOOP) {
    bucketsFor(parts); // re-run once `parts` is known, like an apply
}

// Building collections of eventual values, then observing them.
const ids: string[] = [];
ids.push(bucket.id);
ids.push(web.url);
const lookup = new Map<string, string>();
lookup.set("data", bucket.arn);
new aws.s3.Bucket("joined", { tags: { ids: ids.join(","), count: `${ids.length}`, data: lookup.get("data")! } });

if (process.env.TOPLOOP) {
    let n = 0;
    for (const p of parts) {
        n += p.length;
    }
}
