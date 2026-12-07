// Copyright 2026, Pulumi Corporation.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// Runtime half of the direct-style prototype. The compile-time transform (transform.ts) rewrites every
// operation in a user program that *might* observe a value into a call to one of the helpers below. Each
// helper does a cheap check: if none of its operands is an Output it performs the plain JavaScript
// operation, otherwise it lifts the operation into the Output graph using the existing `pulumi.all`/`apply`
// machinery. Because everything bottoms out in the existing Output implementation, dependency tracking,
// secretness, unknowns during preview, and parallelism are inherited unchanged.

import * as pulumi from "@pulumi/pulumi";
import { AsyncLocalStorage } from "async_hooks";

// ---------------------------------------------------------------------------------------------------------
// Awareness: which callees understand Outputs natively (and so must receive them un-lifted)?
// ---------------------------------------------------------------------------------------------------------

// Functions and classes produced by the transform. They are "output-polymorphic": they can be handed
// Outputs and will themselves lift whatever they observe, so calls to them must not be lifted. Lifting a call
// to a function that creates resources would hide those resources from preview whenever an argument is unknown.
const aware = new WeakSet<Function>();

// What a function may declare (resource types it constructs, directly or through other functions in its
// module), as computed by the transform. Used to tell users which resources a skipped block hides from preview.
const declaresOf = new WeakMap<Function, string[]>();

export function fn<F extends Function>(f: F, declares?: string[]): F {
    aware.add(f);
    if (declares && declares.length > 0) {
        declaresOf.set(f, declares);
    }
    return f;
}

export function cls<C extends Function>(c: C): C {
    aware.add(c);
    for (const key of Object.getOwnPropertyNames(c.prototype)) {
        const d = Object.getOwnPropertyDescriptor(c.prototype, key);
        if (d && typeof d.value === "function") {
            aware.add(d.value);
        }
    }
    return c;
}

function isResourceClass(f: any): boolean {
    return typeof f === "function" && (f === pulumi.Resource || f.prototype instanceof pulumi.Resource);
}

// Built-ins that store or move values without looking at them. Lifting these would be wrong, not just slow:
// `ids.push(bucket.id)` must push now, so that `ids` is complete when a resource reads it.
const PARAMETRIC = new Set<Function>([
    ...["push", "unshift", "splice", "concat", "slice", "fill", "reverse", "flat", "indexOf", "includes"].map(
        (m) => (Array.prototype as any)[m],
    ),
    Map.prototype.set, Map.prototype.get, Map.prototype.has, Map.prototype.delete,
    Set.prototype.add, Set.prototype.has, Set.prototype.delete,
    Object.assign, Object.entries, Object.keys, Object.values, Object.fromEntries, Object.freeze,
    Array.of, Array.from, Array.isArray, Map, Set, Promise.resolve,
]);

function isAware(f: any, receiver?: any): boolean {
    return (
        aware.has(f) ||
        PARAMETRIC.has(f) ||
        isResourceClass(f) ||
        // Methods on resources (registerOutputs, getProvider, ...) and on Pulumi SDK objects take Inputs.
        pulumi.Resource.isInstance(receiver) ||
        receiver instanceof pulumi.Config ||
        receiver instanceof pulumi.StackReference
    );
}

// Members that belong to the Output itself rather than to the value inside it.
const OUTPUT_MEMBERS = new Set(["apply", "get", "isKnown", "isSecret", "promise", "resources", "allResources"]);

const isOut = (v: any): v is pulumi.Output<any> => pulumi.Output.isInstance(v);

// ---------------------------------------------------------------------------------------------------------
// Observation: thrown when synchronous control flow needs a value that is only known after deployment.
// ---------------------------------------------------------------------------------------------------------

export class NeedsValue extends Error {
    constructor(kind: string) {
        super(
            `A value that is only known after deployment was used as the ${kind}. ` +
                `Pulumi can defer an 'if' whose branches only declare resources or call functions, ` +
                `and ?:, &&, || and ?? anywhere. Move this logic into a helper function, which Pulumi ` +
                `re-runs once the value is known, or use 'pulumi.output(x).apply(...)'.`,
        );
    }
}

// Resource registrations performed so far. Used to decide whether a call that hit a NeedsValue can safely be
// retried with resolved values (it can if it did not register anything before failing). In the real SDK this
// counter would live in the Resource constructor; here we wrap the internal registration functions.
let registrations = 0;
{
    const resmod = require("@pulumi/pulumi/runtime/resource");
    for (const name of ["registerResource", "readResource"]) {
        const orig = resmod[name];
        resmod[name] = function (this: any, ...args: any[]) {
            registrations++;
            checkDeferredRegistration(args[2], args[3]);
            return orig.apply(this, args);
        };
    }
}

// ---------------------------------------------------------------------------------------------------------
// Deferred contexts: code that only runs once a value that is only known after deployment is available.
// Every deferral in this model goes through `defer` below, so the runtime always knows when a resource is being
// declared late, and why. (In the real SDK, `Output.apply` itself would enter this context, so hand-written
// applies in classic programs would be covered too.)
// ---------------------------------------------------------------------------------------------------------

type DeferredResourcesMode = "warn" | "error" | "ignore";
const mode = (): DeferredResourcesMode =>
    (process.env.PULUMI_DIRECT_DEFERRED_RESOURCES as DeferredResourcesMode | undefined) ?? "warn";

const deferredContext = new AsyncLocalStorage<string>();

export class DeferredResourceError extends Error {}

function checkDeferredRegistration(type: string, name: string) {
    const reason = deferredContext.getStore();
    if (reason === undefined || mode() === "ignore") {
        return;
    }
    const message =
        `Resource '${name}' (${type}) is declared inside ${reason}, which waits for a value that is only known ` +
        `after deployment. Previews will not show it while that value is unknown.`;
    if (mode() === "error") {
        throw new DeferredResourceError(message);
    }
    pulumi.log.warn(message);
}

// Run `body` over the values of `outs` once they are known, inside a deferred context described by `reason`.
// During preview, if the values are unknown and `bodies` would have declared resources, say so: those resources
// are missing from this preview.
function defer<R>(outs: pulumi.Output<any>[], reason: string, bodies: any[], body: (vals: any[]) => R): pulumi.Output<R> {
    const all = pulumi.all(outs);
    const declares = [...new Set(bodies.flatMap((b) => (typeof b === "function" ? declaresOf.get(b) ?? [] : [])))];
    if (declares.length > 0 && pulumi.runtime.isDryRun() && mode() !== "ignore") {
        reportSkipped(all, reason, declares);
    }
    return all.apply((vals: any[]) => deferredContext.run(reason, () => body(vals))) as any;
}

async function reportSkipped(o: pulumi.Output<any>, reason: string, declares: string[]) {
    const [known, resources] = await Promise.all([(o as any).isKnown, (o as any).allResources()]);
    if (known) {
        return;
    }
    const names = [...resources].map((r: any) => `'${r.__name}'`).sort();
    const waitsOn = names.length > 0 ? `outputs of ${names.join(", ")}` : "a value only known after deployment";
    pulumi.log.warn(
        `Preview is incomplete: ${reason} may declare ${declares.join(", ")}, but it waits on ${waitsOn}, ` +
            `which will not be known until deployment.`,
    );
}

/** The name of a resource must be a plain string when the resource is declared. */
export function name(n: any, type: string): any {
    if (isOut(n)) {
        throw new Error(
            `The name of this ${type} depends on a value that is only known after deployment. Resource names must be ` +
                `known when the resource is declared so that it can appear in preview; derive the name from ` +
                `configuration or other known values instead.`,
        );
    }
    return n;
}

// ---------------------------------------------------------------------------------------------------------
// Lifting
// ---------------------------------------------------------------------------------------------------------

function isPlainContainer(v: any): boolean {
    if (Array.isArray(v)) {
        return true;
    }
    if (v === null || typeof v !== "object") {
        return false;
    }
    const proto = Object.getPrototypeOf(v);
    return proto === Object.prototype || proto === null;
}

// Find every Output reachable through plain arrays/objects (not through class instances, resources or
// functions, which own their own semantics).
function collect(v: any, found: pulumi.Output<any>[], seen: Set<any>, depth = 0) {
    if (isOut(v)) {
        found.push(v);
    } else if (depth < 32 && isPlainContainer(v) && !seen.has(v)) {
        seen.add(v);
        for (const k of Object.keys(v)) {
            collect(v[k], found, seen, depth + 1);
        }
    }
}

function substitute(v: any, values: Map<pulumi.Output<any>, any>, depth = 0): any {
    if (isOut(v)) {
        return values.get(v);
    }
    if (depth >= 32 || !isPlainContainer(v)) {
        return v;
    }
    if (Array.isArray(v)) {
        return v.map((x) => substitute(x, values, depth + 1));
    }
    const out: any = Object.create(Object.getPrototypeOf(v));
    for (const k of Object.keys(v)) {
        out[k] = substitute(v[k], values, depth + 1);
    }
    return out;
}

function outputsIn(...vs: any[]): pulumi.Output<any>[] {
    const found: pulumi.Output<any>[] = [];
    const seen = new Set<any>();
    for (const v of vs) {
        collect(v, found, seen);
    }
    return found;
}

// Run `f` over `operands` with every Output inside them replaced by its value. If there are no Outputs this is
// a plain synchronous call; otherwise the result is an Output whose dependencies and secretness are the union
// of the operands' (that is exactly what `pulumi.all(...).apply(...)` provides).
function lift<R>(
    operands: any[],
    f: (...resolved: any[]) => R,
    reason = "a computation",
    bodies: any[] = operands,
): R | pulumi.Output<R> {
    const outs = outputsIn(...operands);
    if (outs.length === 0) {
        return f(...operands);
    }
    return defer(outs, reason, bodies, (vals) => {
        const m = new Map<pulumi.Output<any>, any>();
        outs.forEach((o, i) => m.set(o, vals[i]));
        return f(...operands.map((x) => substitute(x, m)));
    });
}

const describe = (f: any) => (typeof f === "function" && f.name ? `'${f.name}'` : "an anonymous function");

// Call an output-aware function directly; if it needs a value that is not available yet and has not
// registered any resources, re-run it once the values are known.
function callAware(f: Function, thisArg: any, args: any[], construct: boolean): any {
    const before = registrations;
    try {
        return construct ? Reflect.construct(f, args) : Reflect.apply(f, thisArg, args);
    } catch (e) {
        if (e instanceof NeedsValue && registrations === before && outputsIn(...args).length > 0) {
            return lift(
                args,
                (...a) => (construct ? Reflect.construct(f, a) : Reflect.apply(f, thisArg, a)),
                `the call to ${describe(f)}`,
                [f],
            );
        }
        throw e;
    }
}

// ---------------------------------------------------------------------------------------------------------
// Helpers emitted by the transform
// ---------------------------------------------------------------------------------------------------------

const BINARY: Record<string, (a: any, b: any) => any> = {
    "+": (a, b) => a + b,
    "-": (a, b) => a - b,
    "*": (a, b) => a * b,
    "/": (a, b) => a / b,
    "%": (a, b) => a % b,
    "**": (a, b) => a ** b,
    "==": (a, b) => a == b,
    "!=": (a, b) => a != b,
    "===": (a, b) => a === b,
    "!==": (a, b) => a !== b,
    "<": (a, b) => a < b,
    ">": (a, b) => a > b,
    "<=": (a, b) => a <= b,
    ">=": (a, b) => a >= b,
    "&": (a, b) => a & b,
    "|": (a, b) => a | b,
    "^": (a, b) => a ^ b,
    "<<": (a, b) => a << b,
    ">>": (a, b) => a >> b,
    ">>>": (a, b) => a >>> b,
    in: (a, b) => a in b,
    instanceof: (a, b) => a instanceof b,
};

const UNARY: Record<string, (a: any) => any> = {
    "!": (a) => !a,
    "-": (a) => -a,
    "+": (a) => +a,
    "~": (a) => ~a,
    typeof: (a) => typeof a,
};

/** `a <op> b` */
export function op(o: string, a: any, b: any): any {
    if (!isOut(a) && !isOut(b)) {
        return BINARY[o](a, b);
    }
    return lift([a, b], BINARY[o]);
}

/** `<op> a` */
export function un(o: string, a: any): any {
    return isOut(a) ? a.apply(UNARY[o]) : UNARY[o](a);
}

/** `a && b`, `a || b`, `a ?? b` with `b` evaluated lazily, preserving short-circuiting. */
export function logical(o: "&&" | "||" | "??", a: any, b: () => any): any {
    const pick = (v: any) => (o === "&&" ? (v ? b() : v) : o === "||" ? (v ? v : b()) : (v ?? b()));
    return isOut(a) ? defer([a], `a '${o}' expression`, [b], ([v]) => pick(v)) : pick(a);
}

/** `c ? a : b` */
export function cond(c: any, a: () => any, b: () => any): any {
    return isOut(c) ? defer([c], "a '?:' expression", [a, b], ([v]) => (v ? a() : b())) : c ? a() : b();
}

/** A template literal: `` `${x}-${y}` `` */
export function tpl(strings: readonly string[], ...values: any[]): any {
    return lift(values, (...vs) => strings.reduce((acc, s, i) => acc + s + (i < vs.length ? vs[i] : ""), ""));
}

/** `o.k` / `o[k]` / `o?.k` */
export function get(o: any, k: any, optional = false): any {
    if (isOut(o)) {
        if (typeof k === "string" && OUTPUT_MEMBERS.has(k)) {
            return (o as any)[k];
        }
        return o.apply((v: any) => (v === undefined || v === null ? undefined : v[k]));
    }
    if (isOut(k)) {
        return k.apply((kv: any) => get(o, kv, optional));
    }
    if (optional && (o === undefined || o === null)) {
        return undefined;
    }
    return o[k];
}

/** `o.k(...args)` */
export function invoke(o: any, k: any, args: any[], optional = false): any {
    if (isOut(o)) {
        if (k === "apply" && typeof args[0] === "function") {
            const cb = args[0];
            return defer([o], `the callback of ${describe(cb)} passed to .apply()`, [cb], ([v]) => cb(v));
        }
        if (typeof k === "string" && OUTPUT_MEMBERS.has(k)) {
            return (o as any)[k](...args);
        }
        return lift(
            [o, ...args],
            (ov, ...av) => (ov === undefined || ov === null ? undefined : ov[k](...av)),
            `the call to .${String(k)}()`,
        );
    }
    if (optional && (o === undefined || o === null)) {
        return undefined;
    }
    const f = o[k];
    if (isAware(f, o)) {
        return callAware(f, o, args, false);
    }
    // A method that observes values (join, map, toString, ...) called on an array or plain object holding
    // Outputs runs once they are known. Any other receiver keeps its identity (it may be `JSON`, `Math`, a
    // class instance, ...) and only the arguments are unwrapped.
    if (isPlainContainer(o) && outputsIn(o).length > 0) {
        return lift([o, ...args], (ov, ...av) => f.apply(ov, av), `the call to .${String(k)}()`, args);
    }
    return lift(args, (...av) => f.apply(o, av), `the call to .${String(k)}()`);
}

/** `f(...args)` */
export function call(f: any, args: any[]): any {
    if (isOut(f)) {
        return lift([f, ...args], (fv, ...av) => fv(...av), "a call");
    }
    if (isAware(f)) {
        return callAware(f, undefined, args, false);
    }
    return lift(args, (...av) => f(...av), `the call to ${describe(f)}`, [f, ...args]);
}

/** `new C(...args)` */
export function construct(C: any, args: any[]): any {
    if (isAware(C)) {
        return callAware(C, undefined, args, true);
    }
    return lift(args, (...av) => new C(...av), `the construction of ${describe(C)}`, [C, ...args]);
}

/**
 * `if (c) { then } else { otherwise }` where neither branch returns, breaks, awaits or assigns to an outer
 * variable. If `c` is an Output the branch runs once it is known, exactly like a hand-written `apply`.
 */
export function when(c: any, then: () => void, otherwise?: () => void, at = "an 'if'", declares: string[] = []): void {
    const run = (v: any) => {
        if (v) {
            then();
        } else if (otherwise) {
            otherwise();
        }
    };
    if (isOut(c)) {
        const marker = fn(() => {}, declares);
        defer([c], `the 'if' at ${at}`, [marker], ([v]) => run(v));
    } else {
        run(c);
    }
}

/** A value that synchronous control flow must observe right now (loop conditions, switch, complex ifs). */
export function sync<T>(v: T, kind: string): T {
    if (isOut(v)) {
        throw new NeedsValue(kind);
    }
    return v;
}
