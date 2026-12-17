package main

import (
	"example.com/pulumi-plainobject/sdk/go/v66/plainobject"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

func main() {
	pulumi.Run(func(ctx *pulumi.Context) error {
		_, err := plainobject.NewResource(ctx, "res", &plainobject.ResourceArgs{
			NonPlainData: &plainobject.DataArgs{
				Optional: &plainobject.InnerArgs{
					Value: pulumi.String("non-plain optional"),
				},
				Required: plainobject.InnerArgs{
					Value: pulumi.String("non-plain required"),
				},
			},
			OptionalData: &plainobject.DataArgs{
				Optional: &plainobject.InnerArgs{
					Value: pulumi.String("optional optional"),
				},
				Required: plainobject.InnerArgs{
					Value: pulumi.String("optional required"),
				},
			},
			RequiredData: plainobject.DataArgs{
				Optional: &plainobject.InnerArgs{
					Value: pulumi.String("required optional"),
				},
				Required: plainobject.InnerArgs{
					Value: pulumi.String("required required"),
				},
			},
			DataList: []plainobject.DataArgs{
				{
					Optional: &plainobject.InnerArgs{
						Value: pulumi.String("list optional"),
					},
					Required: plainobject.InnerArgs{
						Value: pulumi.String("list required"),
					},
				},
			},
			DataMap: map[string]plainobject.DataArgs{
				"key": plainobject.DataArgs{
					Optional: &plainobject.InnerArgs{
						Value: pulumi.String("map optional"),
					},
					Required: plainobject.InnerArgs{
						Value: pulumi.String("map required"),
					},
				},
			},
		})
		if err != nil {
			return err
		}
		return nil
	})
}
