import pulumi
import pulumi_nestedobject as nestedobject
import pulumi_optional_primitive_ref as optional_primitive_ref
import typing

source = nestedobject.Container("source", inputs=[
    "a",
    "b",
])
sink = nestedobject.Container("sink", inputs=source.details.apply(lambda details: [__item.value for __item in details]))
set_optional = optional_primitive_ref.Resource("setOptional",
    data=optional_primitive_ref.DataArgs(),
    optional_data=optional_primitive_ref.DataArgs(
        string="set",
    ))
unset_optional = optional_primitive_ref.Resource("unsetOptional", data=optional_primitive_ref.DataArgs())
pulumi.export("setOptionalSplat", set_optional.optional_data.apply(lambda optional_data: [__item.string for __item in [optional_data] if __item is not None]))
pulumi.export("unsetOptionalSplat", unset_optional.optional_data.apply(lambda optional_data: [__item.string for __item in [optional_data] if __item is not None]))
list = optional_primitive_ref.Resource("list",
    data=optional_primitive_ref.DataArgs(),
    data_list=[
        optional_primitive_ref.DataArgs(
            string="set",
        ),
        optional_primitive_ref.DataArgs(),
    ])
pulumi.export("listSplat", list.data_list.apply(lambda data_list: [__item.string for __item in typing.cast(typing.Iterable, data_list)]))
empty_list = optional_primitive_ref.Resource("emptyList",
    data=optional_primitive_ref.DataArgs(),
    data_list=[])
pulumi.export("emptyListSplat", empty_list.data_list.apply(lambda data_list: [__item.string for __item in typing.cast(typing.Iterable, data_list)]))
