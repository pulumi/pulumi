import pulumi
import pulumi_discriminated_union as discriminated_union

example1 = discriminated_union.Example("example1",
    union_of={
        "discriminant_kind": "variant1",
        "field1": "v1 union",
    },
    array_of_union_of=[{
        "discriminant_kind": "variant1",
        "field1": "v1 array(union)",
    }])
example2 = discriminated_union.Example("example2",
    union_of={
        "discriminant_kind": "variant2",
        "field2": "v2 union",
    },
    array_of_union_of=[
        {
            "discriminant_kind": "variant2",
            "field2": "v2 array(union)",
        },
        {
            "discriminant_kind": "variant1",
            "field1": "v1 array(union)",
        },
    ])
example3 = discriminated_union.Example("example3",
    bool_union_of={
        "kind": True,
        "field1": "v1 bool",
    },
    int_union_of={
        "kind": 1,
        "field1": "v1 int",
    },
    unmapped_union_of={
        "kind": "variant1",
        "field1": "v1 unmapped",
    })
example4 = discriminated_union.Example("example4",
    bool_union_of={
        "kind": False,
        "field2": "v2 bool",
    },
    int_union_of={
        "kind": 2,
        "field2": "v2 int",
    },
    unmapped_union_of={
        "kind": "variant2",
        "field2": "v2 unmapped",
    })
