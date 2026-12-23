module l2-quoted-names

go 1.25

require (
	github.com/pulumi/pulumi/sdk/v3 v3.30.0
	example.com/pulumi-quoted-names/sdk/go/v65 v65.0.0
)

replace github.com/pulumi/pulumi/sdk/v3 => /ROOT/artifacts/github.com_pulumi_pulumi_sdk_v3

replace example.com/pulumi-quoted-names/sdk/go/v65 => /ROOT/artifacts/example.com_pulumi-quoted-names_sdk_go_v65
