import * as pulumi from "@pulumi/pulumi";
import * as quoted_names from "@pulumi/quoted-names";

export default async () => {
    const prov = new quoted_names.Provider("prov", {"re.gion/x": "east"});
    // The resource names, the resource token and the property names are not identifiers. Property names are quoted.
    // At the top level of a resource body, they go under `_`.
    const first = new quoted_names._my_module_v2.sub_3.Resource_v1_x_thing2("first res.v1/a", {
        plain: "plain",
        "@top!": {
            "@in.ner/x": "inner",
            "@de.fault/x": "set",
        },
        "a.b/c": "top",
        "e.num/x": quoted_names._my_module_v2.sub_3.Enum_v1_x_thing2.O_ne_x,
    }, {
        provider: prov,
    });
    // A second resource reads the quoted outputs of the first. A property path names a quoted property as `_["..."]`.
    const second = new quoted_names._my_module_v2.sub_3.Resource_v1_x_thing2("second res.v1/b", {
        plain: first.plain,
        "@top!": {
            "@in.ner/x": first["@top!"]["@in.ner/x"],
            "@de.fault/x": "set",
        },
        "a.b/c": first["a.b/c"],
        "e.num/x": first["e.num/x"],
    }, {
        ignoreChanges: [
            "[\"a.b/c\"]",
            "[\"@top!\"][\"@in.ner/x\"]",
        ],
    });
    // Function arguments are an object literal, so their names are quoted at every level.
    const invoked = quoted_names._my_module_v2.sub_3.invoke_v1_x_thing2Output({
        plain: first.plain,
        "@top!": {
            "@in.ner/x": first["@top!"]["@in.ner/x"],
            "@de.fault/x": "set",
        },
        "a.b/c": first["a.b/c"],
        "e.num/x": first["e.num/x"],
    });
    return {
        invoked: invoked,
        invokedInner: invoked["@top!"]["@in.ner/x"],
        positional: quoted_names._my_module_v2.sub_3.positional_v1_x_thing2Output(first.plain, "second")["res.ult/x"],
        called: first.call(({
            "in.put/x": "input",
        }))["out.put/x"],
    };
}
