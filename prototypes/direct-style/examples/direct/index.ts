// A Pulumi program written in direct style: resource outputs are ordinary strings and numbers. There is no
// apply, interpolate, or Output<T> anywhere. Compare with ../classic/index.ts, which is the same program
// written against today's model.
import * as pulumi from "@pulumi/pulumi";
import * as aws from "@pulumi/aws";

const config = new pulumi.Config();
const env = config.get("env") ?? "dev";
const dbPassword = config.requireSecret("dbPassword");

const site = new aws.s3.Bucket("site", { tags: { env } });
const logs = new aws.s3.Bucket("logs"); // independent of `site`: must not wait for it

// Template literals and JSON.stringify over eventual values.
new aws.s3.BucketPolicy("site-policy", {
    bucket: site.id,
    policy: JSON.stringify({
        Version: "2012-10-17",
        Statement: [{ Effect: "Allow", Principal: "*", Action: ["s3:GetObject"], Resource: [`${site.arn}/*`] }],
    }),
});

// Ordinary helper functions over plain types, including early returns.
function shortName(name: string, max: number): string {
    if (name.length <= max) {
        return name;
    }
    return name.slice(0, max);
}

// Arithmetic, ??, string methods and concatenation.
const dlq = new aws.sqs.Queue("dlq", { visibilityTimeoutSeconds: 30 });
const jobs = new aws.sqs.Queue("jobs", {
    name: shortName(site.bucket, 8).toLowerCase() + "-jobs",
    visibilityTimeoutSeconds: (dlq.visibilityTimeoutSeconds ?? 30) * 2,
    redrivePolicy: JSON.stringify({ deadLetterTargetArn: dlq.arn, maxReceiveCount: 5 }),
});

// Secrets flow through ordinary code and stay secret.
new aws.ssm.Parameter("db-url", {
    type: "SecureString",
    value: `postgres://app:${dbPassword}@${site.bucketDomainName}:5432/app`,
});

// Branching on an eventual value.
if (site.region === "us-east-1") {
    new aws.sns.Topic("east-alerts", { name: `${env}-alerts` });
}

// Branching on a known value costs nothing extra and is as eager as plain JavaScript.
if (env === "prod") {
    new aws.s3.BucketVersioning("logs-versioning", {
        bucket: logs.id,
        versioningConfiguration: { status: "Enabled" },
    });
}

export const siteArn = site.arn;
export const siteUrl = `https://${site.bucketDomainName}/index.html`;
export const queueUrl = jobs.url;
export const arnSegments = site.arn.split(":").length;
export const connectionHint = dbPassword.length > 0 ? "configured" : "missing";
