module l2-resource-failure-source-context

go 1.25

require (
	github.com/pulumi/pulumi/sdk/v3 v3.30.0
	example.com/pulumi-fail_on_create/sdk/go/v4 v4.0.0
)

replace example.com/pulumi-fail_on_create/sdk/go/v4 => /ROOT/projects/l2-resource-failure-source-context/sdks/fail_on_create-4.0.0

replace github.com/pulumi/pulumi/sdk/v3 => /ROOT/artifacts/github.com_pulumi_pulumi_sdk_v3
