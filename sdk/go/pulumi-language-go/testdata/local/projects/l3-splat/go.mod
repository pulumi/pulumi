module l3-splat

go 1.25

require (
	github.com/pulumi/pulumi/sdk/v3 v3.30.0
	example.com/pulumi-nestedobject/sdk/go v1.42.0
	example.com/pulumi-optional-primitive-ref/sdk/go/v40 v40.0.0
)

replace example.com/pulumi-nestedobject/sdk/go => /ROOT/projects/l3-splat/sdks/nestedobject-1.42.0

replace example.com/pulumi-optional-primitive-ref/sdk/go/v40 => /ROOT/projects/l3-splat/sdks/optional-primitive-ref-40.0.0

replace github.com/pulumi/pulumi/sdk/v3 => /ROOT/artifacts/github.com_pulumi_pulumi_sdk_v3
