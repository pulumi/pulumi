package main

import (
	"example.com/pulumi-fail_on_create/sdk/go/v4/fail_on_create"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

func main() {
	pulumi.Run(func(ctx *pulumi.Context) error {
		_, err := fail_on_create.NewResource(ctx, "failing", &fail_on_create.ResourceArgs{
			Value: pulumi.Bool(false),
		})
		if err != nil {
			return err
		}
		return nil
	})
}
