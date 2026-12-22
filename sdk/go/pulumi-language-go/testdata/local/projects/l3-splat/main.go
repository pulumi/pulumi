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
				splat0 := []string{}
				for _, val0 := range details {
					splat0 = append(splat0, val0.Value)
				}
				return splat0, nil
			}).(pulumi.StringArrayOutput),
		})
		if err != nil {
			return err
		}
		setOptional, err := optionalprimitiveref.NewResource(ctx, "setOptional", &optionalprimitiveref.ResourceArgs{
			Data: &optionalprimitiveref.DataArgs{},
			OptionalData: &optionalprimitiveref.DataArgs{
				String: pulumi.String("set"),
			},
		})
		if err != nil {
			return err
		}
		unsetOptional, err := optionalprimitiveref.NewResource(ctx, "unsetOptional", &optionalprimitiveref.ResourceArgs{
			Data: &optionalprimitiveref.DataArgs{},
		})
		if err != nil {
			return err
		}
		ctx.Export("setOptionalSplat", setOptional.OptionalData.ApplyT(func(optionalData *optionalprimitiveref.Data) ([]interface{}, error) {
			splat1 := []interface{}{}
			if val0 := optionalData; val0 != nil {
				splat1 = append(splat1, val0.String)
			}
			return splat1, nil
		}).(pulumi.ArrayOutput))
		ctx.Export("unsetOptionalSplat", unsetOptional.OptionalData.ApplyT(func(optionalData *optionalprimitiveref.Data) ([]interface{}, error) {
			splat2 := []interface{}{}
			if val0 := optionalData; val0 != nil {
				splat2 = append(splat2, val0.String)
			}
			return splat2, nil
		}).(pulumi.ArrayOutput))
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
			splat3 := []interface{}{}
			for _, val0 := range dataList {
				splat3 = append(splat3, val0.String)
			}
			return splat3, nil
		}).(pulumi.ArrayOutput))
		emptyList, err := optionalprimitiveref.NewResource(ctx, "emptyList", &optionalprimitiveref.ResourceArgs{
			Data:     &optionalprimitiveref.DataArgs{},
			DataList: optionalprimitiveref.DataArray{},
		})
		if err != nil {
			return err
		}
		ctx.Export("emptyListSplat", emptyList.DataList.ApplyT(func(dataList []optionalprimitiveref.Data) ([]interface{}, error) {
			splat4 := []interface{}{}
			for _, val0 := range dataList {
				splat4 = append(splat4, val0.String)
			}
			return splat4, nil
		}).(pulumi.ArrayOutput))
		return nil
	})
}
