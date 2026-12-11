package main

import (
	"example.com/pulumi-largeparam/sdk/go/largeparam"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

func main() {
	pulumi.Run(func(ctx *pulumi.Context) error {
		example, err := largeparam.NewResource(ctx, "example", &largeparam.ResourceArgs{
			Value: pulumi.String("hello"),
		})
		if err != nil {
			return err
		}
		ctx.Export("hash", example.Hash)
		return nil
	})
}
