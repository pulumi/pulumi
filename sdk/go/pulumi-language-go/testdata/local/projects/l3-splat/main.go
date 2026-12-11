package main

import (
	"example.com/pulumi-nestedobject/sdk/go/nestedobject"
	"example.com/pulumi-optional-primitive-ref/sdk/go/v40/optionalprimitiveref"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

func main() {
	pulumi.Run(func(ctx *pulumi.Context) error {
		source, err := nestedobject.NewContainer(ctx, "source", &nestedobject.ContainerArgs{
			Inputs: pulumi.StringArray{
				pulumi.String("a"),
				pulumi.String("b"),
			},
		})
		if err != nil {
			return err
		}
		_, err = nestedobject.NewContainer(ctx, "sink", &nestedobject.ContainerArgs{
			Inputs: source.Details.ApplyT(func(details []nestedobject.Detail) ([]string, error) {
				var splat0 []string
				for _, val0 := range details {
					splat0 = append(splat0, val0.Value)
				}
				return splat0, nil
			}).(pulumi.StringArrayOutput),
		})
		if err != nil {
			return err
		}
		list, err := optionalprimitiveref.NewResource(ctx, "list", &optionalprimitiveref.ResourceArgs{
			Data: &optionalprimitiveref.DataArgs{},
			DataList: optionalprimitiveref.DataArray{
				&optionalprimitiveref.DataArgs{
					String: pulumi.String("set"),
				},
				&optionalprimitiveref.DataArgs{},
			},
		})
		if err != nil {
			return err
		}
		ctx.Export("listSplat", list.DataList.ApplyT(func(dataList []optionalprimitiveref.Data) ([]interface{}, error) {
			var splat1 []interface{}
			for _, val0 := range dataList {
				splat1 = append(splat1, val0.String)
			}
			return splat1, nil
		}).(pulumi.ArrayOutput))
		return nil
	})
}
