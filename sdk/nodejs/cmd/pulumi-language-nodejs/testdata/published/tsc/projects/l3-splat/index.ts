import * as pulumi from "@pulumi/pulumi";
import * as nestedobject from "@pulumi/nestedobject";
import * as optional_primitive_ref from "@pulumi/optional-primitive-ref";

const source = new nestedobject.Container("source", {inputs: [
    "a",
    "b",
]});
const sink = new nestedobject.Container("sink", {inputs: source.details.apply(details => details.map(__item => __item.value))});
const setOptional = new optional_primitive_ref.Resource("setOptional", {
    data: {},
    optionalData: {
        string: "set",
    },
});
const unsetOptional = new optional_primitive_ref.Resource("unsetOptional", {data: {}});
export const setOptionalSplat = setOptional.optionalData.apply(optionalData => [optionalData].flatMap(__item => __item == null ? [] : [__item.string]));
export const unsetOptionalSplat = unsetOptional.optionalData.apply(optionalData => [optionalData].flatMap(__item => __item == null ? [] : [__item.string]));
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
const emptyList = new optional_primitive_ref.Resource("emptyList", {
    data: {},
    dataList: [],
});
export const emptyListSplat = emptyList.dataList.apply(dataList => dataList!.map(__item => __item.string));
