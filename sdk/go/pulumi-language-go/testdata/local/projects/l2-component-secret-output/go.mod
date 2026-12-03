module l2-component-secret-output

go 1.25

require (
	github.com/pulumi/pulumi/sdk/v3 v3.30.0
	example.com/pulumi-componentsecret/sdk/go/v65 v65.0.0
)

replace example.com/pulumi-componentsecret/sdk/go/v65 => /ROOT/projects/l2-component-secret-output/sdks/componentsecret-65.0.0

replace github.com/pulumi/pulumi/sdk/v3 => /ROOT/artifacts/github.com_pulumi_pulumi_sdk_v3
