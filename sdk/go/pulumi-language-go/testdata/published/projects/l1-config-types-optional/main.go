package main

import (
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi/config"
)

func main() {
	pulumi.Run(func(ctx *pulumi.Context) error {
		cfg := config.New(ctx, "")
		names := []interface{}{
			nil,
			"hello",
			nil,
		}
		if err := cfg.GetObject("names", &names); err != nil {
			return err
		}
		ctx.Export("namesLength", pulumi.Int(len(names)))
		return nil
	})
}
