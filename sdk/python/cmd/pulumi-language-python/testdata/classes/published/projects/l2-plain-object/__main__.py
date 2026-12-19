import pulumi
import pulumi_plainobject as plainobject

res = plainobject.Resource("res",
    non_plain_data=plainobject.DataArgs(
        optional=plainobject.InnerArgs(
            value="non-plain optional",
        ),
        required=plainobject.InnerArgs(
            value="non-plain required",
        ),
    ),
    optional_data=plainobject.DataArgs(
        optional=plainobject.InnerArgs(
            value="optional optional",
        ),
        required=plainobject.InnerArgs(
            value="optional required",
        ),
    ),
    required_data=plainobject.DataArgs(
        optional=plainobject.InnerArgs(
            value="required optional",
        ),
        required=plainobject.InnerArgs(
            value="required required",
        ),
    ),
    data_list=[plainobject.DataArgs(
        optional=plainobject.InnerArgs(
            value="list optional",
        ),
        required=plainobject.InnerArgs(
            value="list required",
        ),
    )],
    data_map={
        "key": plainobject.DataArgs(
            optional=plainobject.InnerArgs(
                value="map optional",
            ),
            required=plainobject.InnerArgs(
                value="map required",
            ),
        ),
    })
