package main

import (
	"example.com/pulumi-discriminated-union/sdk/go/v31/discriminatedunion"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

func main() {
	pulumi.Run(func(ctx *pulumi.Context) error {
		_, err := discriminatedunion.NewExample(ctx, "example1", &discriminatedunion.ExampleArgs{
			UnionOf: &discriminatedunion.VariantOneArgs{
				DiscriminantKind: pulumi.String("variant1"),
				Field1:           pulumi.String("v1 union"),
			},
			ArrayOfUnionOf: pulumi.Array{
				&discriminatedunion.VariantOneArgs{
					DiscriminantKind: pulumi.String("variant1"),
					Field1:           pulumi.String("v1 array(union)"),
				},
			},
		})
		if err != nil {
			return err
		}
		_, err = discriminatedunion.NewExample(ctx, "example2", &discriminatedunion.ExampleArgs{
			UnionOf: &discriminatedunion.VariantTwoArgs{
				DiscriminantKind: pulumi.String("variant2"),
				Field2:           pulumi.String("v2 union"),
			},
			ArrayOfUnionOf: pulumi.Array{
				&discriminatedunion.VariantTwoArgs{
					DiscriminantKind: pulumi.String("variant2"),
					Field2:           pulumi.String("v2 array(union)"),
				},
				&discriminatedunion.VariantOneArgs{
					DiscriminantKind: pulumi.String("variant1"),
					Field1:           pulumi.String("v1 array(union)"),
				},
			},
		})
		if err != nil {
			return err
		}
		_, err = discriminatedunion.NewExample(ctx, "example3", &discriminatedunion.ExampleArgs{
			BoolUnionOf: &discriminatedunion.BoolVariantOneArgs{
				Kind:   pulumi.Bool(true),
				Field1: pulumi.String("v1 bool"),
			},
			IntUnionOf: &discriminatedunion.IntVariantOneArgs{
				Kind:   pulumi.Int(1),
				Field1: pulumi.String("v1 int"),
			},
			UnmappedUnionOf: &discriminatedunion.UnmappedVariantOneArgs{
				Kind:   pulumi.String("variant1"),
				Field1: pulumi.String("v1 unmapped"),
			},
		})
		if err != nil {
			return err
		}
		_, err = discriminatedunion.NewExample(ctx, "example4", &discriminatedunion.ExampleArgs{
			BoolUnionOf: &discriminatedunion.BoolVariantTwoArgs{
				Kind:   pulumi.Bool(false),
				Field2: pulumi.String("v2 bool"),
			},
			IntUnionOf: &discriminatedunion.IntVariantTwoArgs{
				Kind:   pulumi.Int(2),
				Field2: pulumi.String("v2 int"),
			},
			UnmappedUnionOf: &discriminatedunion.UnmappedVariantTwoArgs{
				Kind:   pulumi.String("variant2"),
				Field2: pulumi.String("v2 unmapped"),
			},
		})
		if err != nil {
			return err
		}
		return nil
	})
}
