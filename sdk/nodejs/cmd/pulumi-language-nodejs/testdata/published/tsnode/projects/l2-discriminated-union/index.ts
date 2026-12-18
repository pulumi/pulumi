import * as pulumi from "@pulumi/pulumi";
import * as discriminated_union from "@pulumi/discriminated-union";

const example1 = new discriminated_union.Example("example1", {
    unionOf: {
        discriminantKind: "variant1",
        field1: "v1 union",
    },
    arrayOfUnionOf: [{
        discriminantKind: "variant1",
        field1: "v1 array(union)",
    }],
});
const example2 = new discriminated_union.Example("example2", {
    unionOf: {
        discriminantKind: "variant2",
        field2: "v2 union",
    },
    arrayOfUnionOf: [
        {
            discriminantKind: "variant2",
            field2: "v2 array(union)",
        },
        {
            discriminantKind: "variant1",
            field1: "v1 array(union)",
        },
    ],
});
const example3 = new discriminated_union.Example("example3", {
    boolUnionOf: {
        kind: true,
        field1: "v1 bool",
    },
    intUnionOf: {
        kind: 1,
        field1: "v1 int",
    },
    unmappedUnionOf: {
        kind: "variant1",
        field1: "v1 unmapped",
    },
});
const example4 = new discriminated_union.Example("example4", {
    boolUnionOf: {
        kind: false,
        field2: "v2 bool",
    },
    intUnionOf: {
        kind: 2,
        field2: "v2 int",
    },
    unmappedUnionOf: {
        kind: "variant2",
        field2: "v2 unmapped",
    },
});
