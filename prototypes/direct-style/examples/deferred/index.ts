// Every way a resource can end up being declared after waiting for a value that is only known after
// deployment. Run with DEFERRED_NAME=1 to see the resource-name check. Exercises runtime behaviour only.
import * as aws from "@pulumi/aws";

const site = new aws.s3.Bucket("site");

// 1. An `if` that calls a helper which declares resources (found transitively).
function createAlerts() {
    new aws.sns.Topic("alerts");
}
if (site.region === "us-east-1") {
    createAlerts();
}

// 2. A conditional expression.
const queue = site.region === "us-east-1" ? new aws.sqs.Queue("east-queue") : undefined;

// 3. A callback over an eventual array.
site.arn.split(":").filter((p) => p === "s3").map((p) => new aws.s3.Bucket(`per-${p}`));

// 4. A hand-written apply.
site.bucket.apply((b) => new aws.s3.Bucket(`copy-of-${b}`));

// 5. A resource name derived from an output: rejected outright.
if (process.env.DEFERRED_NAME) {
    new aws.s3.Bucket(`named-${site.bucket}`);
}

// Known conditions stay eager and silent.
if (process.env.HOME !== undefined) {
    new aws.s3.Bucket("eager");
}
