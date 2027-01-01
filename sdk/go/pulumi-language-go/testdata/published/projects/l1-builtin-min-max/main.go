package main

import (
	"slices"

	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi/config"
)

func main() {
	pulumi.Run(func(ctx *pulumi.Context) error {
		cfg := config.New(ctx, "")
		a := cfg.RequireFloat64("a")
		b := cfg.RequireFloat64("b")
		c := cfg.RequireInt("c")
		d := cfg.RequireInt("d")
		e := cfg.RequireFloat64("e")
		rest := []float64{
			b,
			e,
		}
		ctx.Export("maxResult", pulumi.Float64(max(a, b)))
		ctx.Export("minResult", pulumi.Float64(min(a, b)))
		ctx.Export("intMaxResult", pulumi.Int(max(c, d)))
		ctx.Export("intMinResult", pulumi.Int(min(c, d)))
		ctx.Export("multiMaxResult", pulumi.Float64(max(a, b, e)))
		ctx.Export("multiMinResult", pulumi.Float64(min(a, b, e)))
		ctx.Export("expandedMaxResult", pulumi.Float64(max(a, slices.Max(rest))))
		ctx.Export("expandedMinResult", pulumi.Float64(min(a, slices.Min(rest))))
		return nil
	})
}
