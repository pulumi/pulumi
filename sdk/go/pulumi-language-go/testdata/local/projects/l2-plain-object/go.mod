module l2-plain-object

go 1.25

require (
	github.com/pulumi/pulumi/sdk/v3 v3.30.0
	example.com/pulumi-plainobject/sdk/go/v66 v66.0.0
)

replace example.com/pulumi-plainobject/sdk/go/v66 => /ROOT/projects/l2-plain-object/sdks/plainobject-66.0.0

replace github.com/pulumi/pulumi/sdk/v3 => /ROOT/artifacts/github.com_pulumi_pulumi_sdk_v3
