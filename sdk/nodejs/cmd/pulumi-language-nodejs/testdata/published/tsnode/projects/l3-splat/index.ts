import * as pulumi from "@pulumi/pulumi";
import * as nestedobject from "@pulumi/nestedobject";
import * as optional_primitive_ref from "@pulumi/optional-primitive-ref";

const source = new nestedobject.Container("source", {inputs: [
    "a",
    "b",
]});
const sink = new nestedobject.Container("sink", {inputs: source.details.apply(details => details.map(__item => __item.value))});
const list = new optional_primitive_ref.Resource("list", {
    data: {},
    dataList: [
        {
            string: "set",
        },
        {},
    ],
});
export const listSplat = list.dataList.apply(dataList => dataList!.map(__item => __item.string));
