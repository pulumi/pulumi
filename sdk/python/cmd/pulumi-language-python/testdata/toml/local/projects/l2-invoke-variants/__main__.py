import pulumi
import pulumi_simple_invoke as simple_invoke

res = simple_invoke.StringResource("res", text="hello")
pulumi.export("outputInput", simple_invoke.my_invoke_output(value=res.text).result)
pulumi.export("nestedOutputInput", simple_invoke.echo_map_output(string_map={
    "text": res.text,
}).string_map["text"])
pulumi.export("unit", simple_invoke.unit_output().result)
