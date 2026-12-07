# Direct-style Pulumi prototype (TypeScript)

This directory is a prototype for [DESIGN.md](./DESIGN.md), which proposes writing Pulumi programs without a
visible `Output<T>`. It is standalone: the root build does not include it, and it changes nothing in the SDK.

```sh
npm install
npm test   # build, simulate the SDK type change, type-check, run the equivalence and edge-case checks
```

| File | What it is |
|---|---|
| `src/transform.ts` | The syntactic TypeScript transformer, which routes observations through runtime helpers |
| `src/runtime.ts` | The helpers. Plain operations take a fast path; operations on Outputs lift with `pulumi.all(...).apply(...)` |
| `src/register.ts` | A stand-in for the Node.js language host: compiles `.ts` files with or without the transform |
| `src/harness.ts` | Runs a program under Pulumi's mock monitor and dumps the raw `RegisterResource` requests |
| `scripts/patch-pulumi-types.js` | Simulates the proposed one-line change to `Output<T>` in `@pulumi/pulumi` |
| `types/direct-mode.d.ts` | The per-project opt-in to direct-style types |
| `examples/direct` / `examples/classic` | The same program in direct style and in today's style |
| `examples/edge` | Components, legacy `apply`, collections of eventual values, control flow |
| `scripts/compare.js` | Asserts that the direct and classic programs send identical requests in preview and update |
| `scripts/edge.js` | Assertions for the edge cases |
| `examples/deferred` / `scripts/deferred.js` | Resources declared after waiting for an unknown value: reported in preview and update |

To see what the transform emits, run `DUMP_JS=1 node dist/harness.js examples/direct/index.ts update direct`
and open `examples/direct/index.out.js`.
