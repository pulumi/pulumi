// Opting a project into direct-style types. In the real SDK this would ship as
// `@pulumi/pulumi/direct` and be enabled by `"types": ["@pulumi/pulumi/direct"]` in tsconfig.json.
import "@pulumi/pulumi/output";

declare module "@pulumi/pulumi/output" {
    interface TypeConfig {
        outputs: "direct";
    }
}
