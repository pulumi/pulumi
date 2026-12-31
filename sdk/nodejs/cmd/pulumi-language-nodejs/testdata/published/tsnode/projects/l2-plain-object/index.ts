import * as pulumi from "@pulumi/pulumi";
import * as plainobject from "@pulumi/plainobject";

const res = new plainobject.Resource("res", {
    nonPlainData: {
        optional: {
            value: "non-plain optional",
        },
        required: {
            value: "non-plain required",
        },
    },
    optionalData: {
        optional: {
            value: "optional optional",
        },
        required: {
            value: "optional required",
        },
    },
    requiredData: {
        optional: {
            value: "required optional",
        },
        required: {
            value: "required required",
        },
    },
    dataList: [{
        optional: {
            value: "list optional",
        },
        required: {
            value: "list required",
        },
    }],
    dataMap: {
        key: {
            optional: {
                value: "map optional",
            },
            required: {
                value: "map required",
            },
        },
    },
});
