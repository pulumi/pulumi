package main

import (
	"example.com/pulumi-componentsecret/sdk/go/v65/componentsecret"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

func main() {
	pulumi.Run(func(ctx *pulumi.Context) error {
		res, err := componentsecret.NewComponent(ctx, "res", &componentsecret.ComponentArgs{
			Value: pulumi.String("hello"),
		})
		if err != nil {
			return err
		}
		ctx.Export("secretOutput", res.SecretOutput)
		return nil
	})
}
