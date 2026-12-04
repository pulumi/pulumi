package main

import (
	"example.com/pulumi-componentid/sdk/go/v64/componentid"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

func main() {
	pulumi.Run(func(ctx *pulumi.Context) error {
		myComponent, err := componentid.NewComponent(ctx, "myComponent", &componentid.ComponentArgs{
			Value: pulumi.String("hello"),
		})
		if err != nil {
			return err
		}
		ctx.Export("componentId", myComponent.Id)
		return nil
	})
}
