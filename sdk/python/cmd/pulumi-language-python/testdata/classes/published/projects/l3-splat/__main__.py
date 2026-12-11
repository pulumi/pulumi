import pulumi
import pulumi_nestedobject as nestedobject
import pulumi_optional_primitive_ref as optional_primitive_ref
import typing

source = nestedobject.Container("source", inputs=[
    "a",
    "b",
])
sink = nestedobject.Container("sink", inputs=source.details.apply(lambda details: [__item.value for __item in details]))
list = optional_primitive_ref.Resource("list",
    data=optional_primitive_ref.DataArgs(),
    data_list=[
        optional_primitive_ref.DataArgs(
            string="set",
        ),
        optional_primitive_ref.DataArgs(),
    ])
pulumi.export("listSplat", list.data_list.apply(lambda data_list: [__item.string for __item in typing.cast(typing.Iterable, data_list)]))
