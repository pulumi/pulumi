// The same program as ../direct/index.ts, written against today's Output<T> model.
import * as pulumi from "@pulumi/pulumi";
import * as aws from "@pulumi/aws";

const config = new pulumi.Config();
const env = config.get("env") ?? "dev";
const dbPassword = config.requireSecret("dbPassword");

const site = new aws.s3.Bucket("site", { tags: { env } });
const logs = new aws.s3.Bucket("logs");

new aws.s3.BucketPolicy("site-policy", {
    bucket: site.id,
    policy: site.arn.apply((arn) =>
        JSON.stringify({
            Version: "2012-10-17",
            Statement: [{ Effect: "Allow", Principal: "*", Action: ["s3:GetObject"], Resource: [`${arn}/*`] }],
        }),
    ),
});

function shortName(name: string, max: number): string {
    if (name.length <= max) {
        return name;
    }
    return name.slice(0, max);
}

const dlq = new aws.sqs.Queue("dlq", { visibilityTimeoutSeconds: 30 });
const jobs = new aws.sqs.Queue("jobs", {
    name: site.bucket.apply((b) => shortName(b, 8).toLowerCase() + "-jobs"),
    visibilityTimeoutSeconds: dlq.visibilityTimeoutSeconds.apply((v) => (v ?? 30) * 2),
    redrivePolicy: dlq.arn.apply((arn) => JSON.stringify({ deadLetterTargetArn: arn, maxReceiveCount: 5 })),
});

new aws.ssm.Parameter("db-url", {
    type: "SecureString",
    value: pulumi.interpolate`postgres://app:${dbPassword}@${site.bucketDomainName}:5432/app`,
});

site.region.apply((region) => {
    if (region === "us-east-1") {
        new aws.sns.Topic("east-alerts", { name: `${env}-alerts` });
    }
});

if (env === "prod") {
    new aws.s3.BucketVersioning("logs-versioning", {
        bucket: logs.id,
        versioningConfiguration: { status: "Enabled" },
    });
}

export const siteArn = site.arn;
export const siteUrl = pulumi.interpolate`https://${site.bucketDomainName}/index.html`;
export const queueUrl = jobs.url;
export const arnSegments = site.arn.apply((a) => a.split(":").length);
export const connectionHint = dbPassword.apply((p) => (p.length > 0 ? "configured" : "missing"));
