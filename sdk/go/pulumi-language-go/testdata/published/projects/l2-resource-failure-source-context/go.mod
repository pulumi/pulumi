module l2-resource-failure-source-context

go 1.25

require (
	github.com/pulumi/pulumi/sdk/v3 v3.30.0
	example.com/pulumi-fail_on_create/sdk/go/v4 v4.0.0
)

replace example.com/pulumi-fail_on_create/sdk/go/v4 => /ROOT/artifacts/example.com_pulumi-fail_on_create_sdk_go_v4

replace github.com/pulumi/pulumi/sdk/v3 => /ROOT/artifacts/github.com_pulumi_pulumi_sdk_v3
