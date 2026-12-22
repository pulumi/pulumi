package main

import (
	"example.com/pulumi-quoted-names/sdk/go/v65/quotednames"
	"example.com/pulumi-quoted-names/sdk/go/v65/quotednames/_my-module.v2/sub_3"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

func main() {
	pulumi.Run(func(ctx *pulumi.Context) error {
		prov, err := quotednames.NewProvider(ctx, "prov", &quotednames.ProviderArgs{
			Re_gionX: pulumi.String("east"),
		})
		if err != nil {
			return err
		}
		// The resource names, the resource token and the property names are not identifiers. Property names are quoted.
		// At the top level of a resource body, they go under `_`.
		first, err := sub_3.NewResource_v1_xThing2(ctx, "first res.v1/a", &sub_3.Resource_v1_xThing2Args{
			Plain: pulumi.String("plain"),
			Top_: &sub_3.Inner_v1_xThing2Args{
				In_nerX:   pulumi.String("inner"),
				De_faultX: pulumi.String("set"),
			},
			A_bC:   pulumi.String("top"),
			E_numX: sub_3.Enum_v1_xThing2_O_ne_x,
		}, pulumi.Provider(prov))
		if err != nil {
			return err
		}
		// A second resource reads the quoted outputs of the first. A property path names a quoted property as `_["..."]`.
		_, err = sub_3.NewResource_v1_xThing2(ctx, "second res.v1/b", &sub_3.Resource_v1_xThing2Args{
			Plain: first.Plain,
			Top_: &sub_3.Inner_v1_xThing2Args{
				In_nerX: first.Top_.ApplyT(func(_top_ sub_3.Inner_v1_xThing2) (string, error) {
					return _top_.In_nerX, nil
				}).(pulumi.StringOutput),
				De_faultX: pulumi.String("set"),
			},
			A_bC:   first.A_bC,
			E_numX: first.E_numX,
		}, pulumi.IgnoreChanges([]string{
			"[\"a.b/c\"]",
			"[\"@top!\"][\"@in.ner/x\"]",
		}))
		if err != nil {
			return err
		}
		// Function arguments are an object literal, so their names are quoted at every level.
		invoked := sub_3.Invoke_v1_xThing2Output(ctx, sub_3.Invoke_v1_xThing2OutputArgs{
			Plain: first.Plain,
			Top_: &sub_3.Inner_v1_xThing2Args{
				In_nerX: first.Top_.ApplyT(func(_top_ sub_3.Inner_v1_xThing2) (string, error) {
					return _top_.In_nerX, nil
				}).(pulumi.StringOutput),
				De_faultX: pulumi.String("set"),
			},
			A_bC:   first.A_bC,
			E_numX: first.E_numX,
		}, nil)
		ctx.Export("invoked", invoked)
		ctx.Export("invokedInner", invoked.ApplyT(func(invoked sub_3.Invoke_v1_xThing2Result) (string, error) {
			return invoked.Top_.In_nerX, nil
		}).(pulumi.StringOutput))
		ctx.Export("positional", sub_3.Positional_v1_xThing2Output(ctx, first.Plain, pulumi.String("second")).ApplyT(func(invoke sub_3.Positional_v1_xThing2Result) (string, error) {
			return invoke.Res_ultX, nil
		}).(pulumi.StringOutput))
		callCall, err := first.Call(ctx, &sub_3.Resource_v1_xThing2CallArgs{
			In_putX: pulumi.String("input"),
		})
		if err != nil {
			return err
		}
		ctx.Export("called", callCall.ApplyT(func(call sub_3.Resource_v1_xThing2CallResult) (string, error) {
			return call.Out_putX, nil
		}).(pulumi.StringOutput))
		return nil
	})
}
