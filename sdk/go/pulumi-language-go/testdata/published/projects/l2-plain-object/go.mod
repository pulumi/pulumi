module l2-plain-object

go 1.25

require (
	github.com/pulumi/pulumi/sdk/v3 v3.30.0
	example.com/pulumi-plainobject/sdk/go/v66 v66.0.0
)

replace example.com/pulumi-plainobject/sdk/go/v66 => /ROOT/artifacts/example.com_pulumi-plainobject_sdk_go_v66

replace github.com/pulumi/pulumi/sdk/v3 => /ROOT/artifacts/github.com_pulumi_pulumi_sdk_v3
