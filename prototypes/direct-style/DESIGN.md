# Direct-style Pulumi: dropping `Output<T>` from the programming model

**Status:** proposal with a working prototype (TypeScript/JavaScript first). No SDK or engine changes have
been made. The prototype is in this directory, and `npm test` reproduces every claim in the
[Evidence](#evidence) section.

## TL;DR

Users write Pulumi programs as if every resource output were already a plain value:

```ts
const site = new aws.s3.Bucket("site");

new aws.s3.BucketPolicy("site-policy", {
    bucket: site.id,
    policy: JSON.stringify({
        Statement: [{ Effect: "Allow", Principal: "*", Action: ["s3:GetObject"], Resource: [`${site.arn}/*`] }],
    }),
});

if (site.region === "us-east-1") {
    new aws.sns.Topic("east-alerts");
}

export const url = `https://${site.bucketDomainName}/index.html`;
```

There is no `apply`, no `interpolate`, no `pulumi.all`, and `site.arn` has type `string`. The program still
behaves exactly like today's `Output` version. It sends the engine **byte-identical `RegisterResource`
requests**, with the same dependencies, property dependencies, secret markers and preview unknowns, at the
same times. The prototype checks this mechanically.

Two parts make this work:

1. **A type switch.** When a project opts in, `pulumi.Output<T>` is defined as `T`. Every provider SDK is
   typed in terms of `pulumi.Output<T>`, so all existing SDKs switch over without being regenerated.
2. **Implicit lifting.** A purely syntactic compile step sends every operation that could *observe* a value
   (`+`, `===`, template literals, `.length`, method and function calls, `?:`, `&&`, `if`) through a small
   runtime helper. If none of the operands is an `Output`, the helper runs the plain JavaScript operation.
   Otherwise it builds the same `pulumi.all(...).apply(...)` a person would have written.

`Output<T>` is no longer part of the programming model. It stays the engine-facing representation, and all
of Pulumi's guarantees come from it. Pulumi already ships this idea: the PCL/YAML-to-language converters
insert `apply` automatically (`pkg/codegen/pcl/rewrite_apply.go`). This proposal moves that rewrite from
codegen time to compile time, for hand-written code.

---

## 1. What `Output<T>` buys us, and what must not regress

| # | Property | How `Output<T>` provides it today |
|---|----------|-----------------------------------|
| P1 | **Dependency graph**: create/update/delete ordering, replacement cascades, `propertyDependencies` | Every Output carries the set of resources it came from; `apply` unions them. |
| P2 | **Parallelism**: independent resources register and deploy concurrently | Nothing blocks. Registrations are issued as soon as their inputs resolve. |
| P3 | **Preview**: the whole program runs with no side effects, and unknown values show as `[unknown]` | Outputs carry `isKnown`, and `apply` skips its callback when an input is unknown. |
| P4 | **Secrets**: anything computed from a secret is secret | Outputs carry `isSecret`, and `apply` propagates it. |
| P5 | **Streaming**: the engine starts work while the program is still running | The program runs once, without waiting for values. |
| P6 | **General-purpose code**: functions, loops, classes, components, libraries | Partly. Every computation on an eventual value has to go through `apply`. |
| P7 | **Plans, stack outputs, stack references, multi-language components** | All of these exchange Outputs or their serialized form. |

The friction is real and well documented: `apply` everywhere, `pulumi.interpolate` versus template literals,
`pulumi.jsonStringify`, the "Calling [toString] on an [Output\<T\>] is not supported" warning, helper
functions that take `Input<string>` and return `Output<string>`, and types that infect every signature. All of
it comes from P6: ordinary code cannot touch eventual values.

Any replacement must keep P1–P5 and P7 *exactly* and improve P6.

## 2. Options considered

| Approach | Plain types? | P1 deps | P2 parallel | P3 preview | P4 secrets | Verdict |
|---|---|---|---|---|---|---|
| **`await` everything** (`const b = await new Bucket()`) | yes | conservative | **lost**: each `await` blocks independent code after it | **lost**: an unknown value can never resolve | conservative | no |
| **Durable-execution replay** (Temporal/React Suspense style: throw on an unavailable value, replay the program when it arrives) | yes | approximate (program order, not data flow) | **lost** past the first suspension | partial | approximate | no; O(n²) replays and needs strict determinism |
| **Tokens** (AWS CDK style: `arn` is the string `"${Token[12]}"`, substituted at serialization) | yes | yes, for strings | yes | yes | yes | no; `.toUpperCase()`, `.length`, `===` and `JSON.parse` on tokens are *silently wrong*, and numbers and booleans need sentinel encodings |
| **More Proxy lifting** (extend today's `Output` Proxy) | no | yes | yes | yes | yes | not enough; a Proxy cannot intercept `+`, template literals, `===`, or being passed to `JSON.stringify` |
| **Implicit lifting (this proposal)** | **yes** | **identical** | **identical** | **identical** | **identical** | **recommended** |

The deciding argument is that implicit lifting compiles to the Output program a careful person would have
written. P1–P5 and P7 therefore hold *by construction*, not by a new mechanism that would need its own
proof.

## 3. The design (TypeScript/JavaScript)

### 3.1 The rule users have to know

> Write code as if outputs were already values. Pulumi runs each computation as soon as its inputs are known.
> Branches and loops that need an unknown value run once it is known, which is exactly what `apply` does
> today.

### 3.2 Types: `Output<T>` = `T`, opt-in per project

In `sdk/nodejs/output.ts`:

```ts
/** Projects opt into direct-style types by augmenting this interface with `outputs: "direct"`. */
export interface TypeConfig {}

export type Output<T> = TypeConfig extends { outputs: "direct" } ? T : OutputInstance<T> & Lifted<T>;
```

and a new `@pulumi/pulumi/direct` type entry point that a project enables in `tsconfig.json`:

```ts
declare module "@pulumi/pulumi/output" {
    interface TypeConfig { outputs: "direct" }
}
```

This is the same pattern TanStack Router and i18next use to register types globally. Because `aws.s3.Bucket`
declares `readonly arn: pulumi.Output<string>`, flipping the alias makes `bucket.arn` a `string` in **every
existing provider SDK**, with nothing regenerated. `Input<T>` already includes `T`, so plain values are
accepted everywhere they already were. The prototype type-checks a strict-mode program against the real
`@pulumi/aws` 7.x typings this way.

`pulumi.output(x)` and `pulumi.all(...)` should keep returning `OutputInstance<T>` in direct mode. That way
explicit `apply` remains available as an escape hatch and existing snippets keep working.

### 3.3 Compile step: route every *observation* through a helper

The transform is **syntactic**. It needs no type checker, so it works with `transpileOnly`/`noCheck`, with
swc-style pipelines and with plain JavaScript. The rules:

| Source | Emitted |
|---|---|
| `a + b`, `a === b`, `a < b`, ... | `__pd.op("+", a, b)` |
| `!a`, `-a`, `typeof a` | `__pd.un("!", a)` |
| `a && b`, `a \|\| b`, `a ?? b` | `__pd.logical("&&", a, () => b)` (keeps short-circuiting) |
| `c ? a : b` | `__pd.cond(c, () => a, () => b)` |
| `` `x${a}y` `` | `__pd.tpl(["x", "y"], a)` |
| `o.k`, `o[k]` | `__pd.get(o, "k")` |
| `o.m(args)`, `f(args)`, `new C(args)` | `__pd.invoke(o, "m", [args])`, `__pd.call(f, [args])`, `__pd.construct(C, [args])` |
| `if (c) {...} else {...}` with *deferrable* branches | `__pd.when(c, () => {...}, () => {...})` |
| other `if`, loops, `switch` | the condition is wrapped in `__pd.sync(c, "...")` |
| function and class declarations/expressions | registered as *output-aware* (see 3.4) |
| anything rooted in an `@pulumi/*` import (`new aws.s3.Bucket`, `pulumi.interpolate`, invokes) | **unchanged**, because these already accept Inputs |
| types, imports, assignment targets, `super`, tagged templates | unchanged, except that the holes of a tagged template are still visited |

Real output from the prototype:

```js
policy: __pd.invoke(JSON, "stringify", [{ ... Resource: [__pd.tpl(["", "/*"], __pd.get(site, "arn"))] }]),
```

### 3.4 Runtime helpers: plain fast path, lift slow path

Each helper first checks whether any operand is an `Output`.

- **No Outputs:** run the plain JavaScript operation synchronously. Code over known values behaves exactly as
  it does in JavaScript today, including eager `if`s and side effects.
- **Some Outputs:** gather every Output reachable through the operands' plain arrays and objects, then
  `pulumi.all(outputs).apply(values => op(...substituted))`. That one line is where P1, P3 and P4 come from.

The helpers have to decide which callees should receive Outputs *unchanged* instead of lifting the call:

- **Output-aware callees** are called directly: functions and classes produced by the transform, `Resource`
  subclasses, and methods on resources, `Config` and `StackReference`. A user function that creates resources
  must run *now* so that its resources appear in preview. Inside it, every observation is lifted again,
  because its body was transformed too.
- **Parametric built-ins** are called directly: `push`, `splice`, `concat`, `Map.set`, `Set.add`,
  `Object.assign`, `Object.entries`, `Array.from` and the like. They store values without looking at them.
  Lifting them would be *wrong*, not just slow: `ids.push(bucket.id)` has to push now. The prototype first
  hit this as a bug, and a test now covers it.
- **Everything else observes**, so it is lifted: `JSON.stringify`, `console.log`, string methods, `path.join`
  and third-party libraries. A method that observes values (`join`, `map`) called on an array that *holds*
  Outputs is lifted as well.

**Re-running helpers.** A user function such as

```ts
function shortName(name: string, max: number) {
    if (name.length <= max) return name;   // an `if` with `return` cannot be deferred
    return name.slice(0, max);
}
```

runs directly first. When control flow inside it needs an unknown value, `__pd.sync` throws `NeedsValue`. If
the call has registered no resources so far, the helper transparently re-runs it inside `apply` with the
resolved arguments. As a result, ordinary pure helpers just work, early returns included. A function that
registered resources before it hit an unknown cannot be re-run safely, because the resources would be
registered twice, so that case surfaces the error.

### 3.5 Control flow

- **Expressions** (`?:`, `&&`, `||`, `??`) are always fine. They lift into an Output.
- **`if` statements** are deferred with `__pd.when` when both branches are *deferrable*: no
  `return`/`break`/`continue`/`await`/`yield`, no `var`, and no assignment to a variable declared outside the
  branch. Deferring such a branch cannot change what the code after the `if` sees. When the condition is
  known (the common case: config, stack name, literals), the branch runs synchronously. When it is unknown,
  the branch runs once the condition is known, exactly like a hand-written `apply`.
- **Loops, `switch`, and non-deferrable `if`s** on an unknown value throw an actionable error (or re-run the
  enclosing helper, as described in 3.4):

  > A value that is only known after deployment was used as the collection of a loop. Pulumi can defer an
  > 'if' whose branches only declare resources or call functions, and ?:, &&, || and ?? anywhere. Move this
  > logic into a helper function, which Pulumi re-runs once the value is known, or use
  > 'pulumi.output(x).apply(...)'.

  Today the same mistake fails silently. `for (const s of vpc.privateSubnetIds)` is a type error, and
  `if (bucket.arn)` is always true.

### 3.6 How each property is preserved

| Property | Why it holds |
|---|---|
| P1 deps | Lifting uses `pulumi.all`, which unions resources. The prototype's dependency and property-dependency lists are identical to the hand-written version. |
| P2 parallelism | Nothing blocks. Known values take the synchronous path, and unknown ones become Outputs. Independent resources register at t+0 in both versions. |
| P3 preview | `apply` already skips callbacks over unknowns. Preview unknowns match exactly, including which conditional resources are omitted. |
| P4 secrets | `pulumi.all` propagates `isSecret`. A secret interpolated into a template literal stays secret, and so do values derived from it (`dbPassword.length > 0 ? ... : ...` is secret). |
| P5 streaming | The program still runs once, top to bottom. |
| P6 general-purpose code | Plain types, template literals, `JSON.stringify`, helper functions, components and collections all work. Control flow is covered in 3.5. |
| P7 plans, stack outputs, stack references, MLCs | Nothing on the wire changes. Exports are still Outputs at runtime. |

### 3.7 Detecting resources that would be missing from preview

Declaring resources inside an `apply` is poor form, because those resources are missing from preview whenever
the value is unknown. Direct style makes that pattern easy to write by accident, so the runtime detects it.
Unlike today, it can: every deferral (deferred `if`s, `?:`/`&&`/`||`/`??`, lifted calls and callbacks, re-run
helpers, and explicit `.apply` calls) goes through one function. That function runs the deferred code inside
an `AsyncLocalStorage` context that records why the code was deferred.

- **During update,** registering a resource inside that context reports it:

  > Resource 'alerts' (aws:sns/topic:Topic) is declared inside the 'if' at index.ts:11, which waits for a value
  > that is only known after deployment. Previews will not show it while that value is unknown.

- **During preview,** the deferred code never runs, so nothing registers. Instead the transform records, for
  each deferred `if`, `?:` and function, which constructors it may run: `new X(...)` inside it, plus
  constructors reached through functions it calls by name in the same module, transitively. If such a block
  is skipped because its value is unknown, preview says what is missing and what it waits on:

  > Preview is incomplete: the 'if' at index.ts:11 may declare aws.sns.Topic, but it waits on outputs of
  > 'site', which will not be known until deployment.

- **Modes:** `warn` (the default), `error` (the program fails), or `ignore`. The prototype reads
  `PULUMI_DIRECT_DEFERRED_RESOURCES`; the real setting would be a runtime option in `Pulumi.yaml`.
- **Resource names derived from outputs** (`` new aws.s3.Bucket(`copy-${site.bucket}`) ``) are rejected when
  the resource is declared. Today's types already forbid them, and in direct mode the types would otherwise
  allow them.
- Code under a *known* condition stays eager and silent, and so does a deferred block that declares nothing.

The update-time check is exact. The preview-time check is approximate in one direction: it can miss
resources created through functions imported from other modules or libraries. The update-time check still
catches those. In the real SDK, `Output.apply` itself would enter the deferred context, so the update check
would cover hand-written applies in classic programs too.

### 3.8 Language host integration

- `sdk/nodejs/cmd/run/run.ts` already builds the ts-node options. In direct mode it adds the transform
  through ts-node's `transformers` option. Because the transform is syntactic, it does not need ts-node's
  type-checking mode. Older ts-node versions, ESM, and `.js` programs get the same transform through the
  host's own `require` and loader hooks; `src/register.ts` is a minimal version of that hook.
- Opt-in: `runtime: { name: nodejs, options: { outputs: direct } }` in `Pulumi.yaml`, plus the
  `@pulumi/pulumi/direct` types entry. New templates would turn both on.
- Users who bundle or compile the program themselves (tsc, esbuild, Vite) get a published plugin wrapping
  the same transform. Untransformed code keeps working in classic mode, so adoption can be per project.
- Only the user's own source is transformed, never `node_modules`. Provider SDKs and component libraries
  keep running as they do today: they accept `Input<T>` and return Outputs.

## 4. Evidence

The prototype (`npm test` in this directory) uses the published `@pulumi/pulumi` 3.279 and `@pulumi/aws` 7.55,
running under Pulumi's own mock monitor. It intercepts the raw `RegisterResourceRequest`s.

1. **Equivalence.** `examples/direct/index.ts` (no Output APIs) and `examples/classic/index.ts` (the same
   program using `apply`/`interpolate`) produce **identical** requests and stack outputs in both **preview**
   (with provider-computed values unknown) and **update**. The comparison covers type, name, serialized
   inputs (including the secret signature and the unknown sentinel), dependency lists, property-dependency
   maps and arrival times. The program covers JSON policies, template literals, string methods, arithmetic
   with `??`, a helper with early returns, secrets, and branches on both known and unknown values.
2. **Parallelism.** With 300 ms of simulated provider latency, independent resources arrive at t+0 and
   dependent ones at t+300 ms, in both styles.
3. **Types.** The direct program type-checks under `strict` against the real AWS typings once the one-line
   alias change is applied. Without the change it fails with the familiar errors (`Output<string>` is not
   assignable to `string`, operator `>` cannot be applied to `OutputInstance<number>`, and so on).
4. **Preview gaps detected** (`examples/deferred`): resources declared under a deferred `if` (through a
   helper), a `?:`, a `.map` callback over an eventual array, and a hand-written `.apply` are each reported in
   preview as missing, and in update as declared late. A resource under a known condition is not reported.
   Error mode fails the program, and an output-derived resource name is rejected.
5. **Edge cases** (`examples/edge`): a component written in direct style; legacy `.apply` inside a direct
   program; object spread; `push` and `Map.set` of eventual values followed by `join`; a helper that loops
   over an eventual array (re-run once known, absent from preview just as with `apply`); and the error for a
   top-level loop over an eventual array.
6. **Overhead.** In a micro-benchmark of a tight loop of about 1M iterations with roughly 6 operations each,
   the transformed loop took 1.0 s against 23 ms untransformed, or about 150 ns per operation. A typical
   program performs thousands of operations, not billions, so the cost is milliseconds against minutes of
   cloud API calls. A later optimization pass can use type information, when it is available, to leave
   provably plain expressions untouched.

## 5. Limitations and open questions

- **Conditional resources in preview.** A resource declared under an unknown condition is still not shown in
  preview, as with `apply` today. It is now reported, though (see 3.7). A further step is for the engine and
  CLI to render those blocks in the preview tree ("1 resource pending on `site`") instead of as warnings.
  That needs a protocol change, and it would help every language. Only the `if` diagnostics carry a source
  line so far; the real SDK would reuse the source positions it already records for resources.
- **Dependencies of resources created in deferred blocks.** As with `apply` today, a resource created inside a
  deferred branch does not depend on the resources behind the condition. The runtime knows that context
  and could add it as an implicit `dependsOn`. That fixes a long-standing gap, but it changes the engine's
  graph, so it needs its own review.
- **Mutation via calls inside deferred branches** (`arr.sort()` or `obj.setX()` inside an `if` on an unknown
  value) happens late, just as inside an `apply`. The deferrable rule blocks direct assignments but cannot
  see through calls. A lint rule could flag it.
- **Library `.d.ts` files.** In direct mode an *inferred* exported type is emitted as `string`, which would
  mislead classic consumers. Direct mode should target programs and in-project components first. Published
  libraries would need explicit `pulumi.Output<T>` annotations on exports (declaration emit keeps the alias),
  enforced by a lint rule or by refusing `declaration: true` in direct mode.
- **`await`** of an eventual value is not given a meaning. It should be a lint error in direct mode.
- **Fidelity details.** These are approximated in the prototype and would need finishing: optional chains are
  treated leniently (`a?.b.c` does not throw if `a` is nullish); methods on object literals are not yet
  marked output-aware; getters and setters on user classes run without lifting; `typeof x` on a bare
  identifier is guarded against undeclared globals.
- **Errors** from lifted operations surface asynchronously, as `apply` errors do today. Source maps point at
  the original line, but stack traces pass through the helper frames.
- **Determinism.** No new requirement. The program still runs exactly once.

## 6. Other languages

The model carries over directly: plain types, observations lifted onto the existing Output, deferred
branches, and re-running helpers. The *mechanism* depends on what each language can intercept.

| Language | Interceptable at runtime | Needs a compile/load-time rewrite for | Suggested route |
|---|---|---|---|
| **Python** | `+`, `==`, `<`, `[]`, `.attr`, calls (dunder methods can return Outputs) | f-strings and `str()` (`__format__`/`__str__` must return `str`), `if`/`bool()`, `len()`, `in`, `json.dumps` | The Python host already controls how the program is loaded, so an **import hook** can rewrite the project's own modules (not site-packages) with the same rules. For types, `Output[T]` would alias to `T` for type checkers through a typing switch analogous to `TypeConfig`. |
| **C#/F#** | operators, implicit conversions; C# 10 interpolated-string handlers could make `$"{bucket.Arn}/*"` produce an `Output<string>` | `if`, method calls on values | Use language-native sugar rather than a rewrite: interpolated-string handlers for C#, and F#'s computation expressions (`output { let! arn = bucket.Arn ... }`). |
| **Java/Kotlin** | little in Java | almost everything | Kotlin: `suspend`-based direct style. Java: keep Output, and add generated fluent helpers. |
| **Go** | nothing (no operator overloading, no rewrite hook) | everything | Keep Output, because explicit is idiomatic in Go. Continue investing in the generic `pulumix` helpers. |
| **YAML/PCL** | n/a | n/a | Already direct style; PCL's `rewrite_apply.go` is this design's precedent. |

Two pieces are shared and would benefit every language: engine and CLI display of conditional resources
pending in preview, and implicit dependencies for resources created in deferred contexts.

## 7. Rollout

1. **Experimental flag (Node.js).** Ship `TypeConfig` in `output.ts`, the runtime helpers as
   `@pulumi/pulumi/direct`, and the transform in the language host behind `options.outputs: direct`. Run the
   language conformance tests in both modes. Because the transform only changes how user code is evaluated,
   conformance in direct mode is a strong correctness signal.
2. **Templates and docs.** Add `typescript-direct` templates, a lint rule for the cases in section 5, and a
   bundler plugin.
3. **Libraries and performance.** Rules for publishing direct-style libraries, and the type-directed
   optimization pass.
4. **Python**, using the import-hook route.

Per the repo's escalation rules, phase 1 touches the public Node.js SDK surface (`Output<T>`, a new entry
point) and the language host, so it needs explicit sign-off before implementation.
