// Compile-time assertions about direct-style types (checked by `tsc -p examples/direct`).
import * as aws from "@pulumi/aws";

declare const bucket: aws.s3.Bucket;
declare const queue: aws.sqs.Queue;

const arn: string = bucket.arn; // outputs are plain values
const n: number = bucket.arn.length + (queue.visibilityTimeoutSeconds ?? 0);
const upper: string = bucket.bucket.toUpperCase();
const tags: Record<string, string> | undefined = bucket.tags;
// Plain values are still accepted wherever Inputs are.
new aws.s3.BucketPolicy("p", { bucket: bucket.id, policy: `{"arn": "${arn}"}` });
// Invoke results are plain too.
async function lookup() {
    const ami = aws.ec2.getAmiOutput({ owners: ["amazon"], mostRecent: true });
    const id: string = ami.id;
    return id;
}
export { n, upper, tags, lookup };
