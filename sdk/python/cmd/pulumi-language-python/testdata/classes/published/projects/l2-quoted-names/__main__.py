import pulumi
import pulumi_quoted_names as quoted_names

prov = quoted_names.Provider("prov", re_gion_x="east")
# The resource names, the resource token and the property names are not identifiers. Property names are quoted.
# At the top level of a resource body, they go under `_`.
first = quoted_names._my_module_v2.sub_3.Resource_v1_x_thing2("first res.v1/a",
    plain="plain",
    _top_=quoted_names._my_module_v2.sub_3.Inner_v1_x_thing2Args(
        _in_ner_x="inner",
        _de_fault_x="set",
    ),
    a_b_c="top",
    e_num_x=quoted_names._my_module_v2.sub_3.Enum_v1_x_thing2.O_NE_X,
    opts = pulumi.ResourceOptions(provider=prov))
# A second resource reads the quoted outputs of the first. A property path names a quoted property as `_["..."]`.
second = quoted_names._my_module_v2.sub_3.Resource_v1_x_thing2("second res.v1/b",
    plain=first.plain,
    _top_=quoted_names._my_module_v2.sub_3.Inner_v1_x_thing2Args(
        _in_ner_x=first._top_.apply(lambda _top_: _top_._in_ner_x),
        _de_fault_x="set",
    ),
    a_b_c=first.a_b_c,
    e_num_x=first.e_num_x.apply(lambda x: quoted_names._my_module_v2.sub_3.Enum_v1_x_thing2(x)),
    opts = pulumi.ResourceOptions(ignore_changes=[
            "[\"a.b/c\"]",
            "[\"@top!\"][\"@in.ner/x\"]",
        ]))
# Function arguments are an object literal, so their names are quoted at every level.
invoked = quoted_names._my_module_v2.sub_3.invoke_v1_x_thing2_output(plain=first.plain,
    _top_=first._top_.apply(lambda _top_: quoted_names._my_module_v2.sub_3.Inner_v1_x_thing2(
        _in_ner_x=_top_._in_ner_x,
        _de_fault_x="set",
    )),
    a_b_c=first.a_b_c,
    e_num_x=first.e_num_x.apply(lambda x: quoted_names._my_module_v2.sub_3.Enum_v1_x_thing2(x)))
pulumi.export("invoked", invoked)
pulumi.export("invokedInner", invoked.apply(lambda invoked: invoked._top_._in_ner_x))
pulumi.export("positional", quoted_names._my_module_v2.sub_3.positional_v1_x_thing2_output(first.plain, "second").res_ult_x)
pulumi.export("called", first.call(in_put_x="input").out_put_x)
