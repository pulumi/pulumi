module l2-parameterized-large

go 1.25

require (
	github.com/pulumi/pulumi/sdk/v3 v3.30.0
	example.com/pulumi-largeparam/sdk/go v1.0.0
)

replace example.com/pulumi-largeparam/sdk/go => /ROOT/projects/l2-parameterized-large/sdks/largeparam-1.0.0

replace github.com/pulumi/pulumi/sdk/v3 => /ROOT/artifacts/github.com_pulumi_pulumi_sdk_v3
