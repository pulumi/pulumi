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

import * as fs from "fs";
import * as path from "path";
import * as url from "url";
import * as sourceproto from "../proto/source_pb";
import type { SourcePosition } from "./resource";

interface CallSite {
    file?: string;
    moduleFile?: string;
    line?: number;
    column?: number;
}

interface StackFrame extends SourcePosition {
    module?: string;
    origin?: "pulumi" | "runtime";
}

const packageNames = new Map<string, string | undefined>();

function getPackageName(directory: string): string | undefined {
    if (packageNames.has(directory)) {
        return packageNames.get(directory);
    }
    let name: string | undefined;
    try {
        const manifest = JSON.parse(fs.readFileSync(path.join(directory, "package.json"), "utf8"));
        name = typeof manifest?.name === "string" ? manifest.name : undefined;
    } catch (error) {
        const parent = path.dirname(directory);
        if ((error as NodeJS.ErrnoException).code === "ENOENT" && parent !== directory) {
            name = getPackageName(parent);
        }
    }
    packageNames.set(directory, name);
    return name;
}

function getFrameModule(file: string): string | undefined {
    try {
        const filename = file.startsWith("file:") ? url.fileURLToPath(file) : file;
        if (path.isAbsolute(filename)) {
            return getPackageName(path.dirname(filename));
        }
    } catch {
        // Some frame URLs cannot be mapped to a package on disk.
    }
    return undefined;
}

function getPackageOrigin(module: string | undefined): StackFrame["origin"] {
    switch (module) {
        case "@pulumi/pulumi":
            return "pulumi";
        case "ts-node":
            return "runtime";
        default:
            return undefined;
    }
}

const framePositionRegExp = /^\s*at .* \((?<file>.*):(?<line>[0-9]+):(?<column>[0-9]+)\)$/;
const anonymousFramePositionRegExp = /^\s*at (?:async )?(?<file>.*):(?<line>[0-9]+):(?<column>[0-9]+)$/;

/**
 * Returns the list of callsites for the current stack. The top of the stack is at index 0.
 *
 * Some callsites may not contain position information. It is up to the caller to detect this situation.
 */
function callsites(): CallSite[] {
    // We parse the formatted stack trace from `new Error().stack` instead of using the V8 frames, because the V8 source
    // locations are not mapped from transpiled locations to user locations, and ts-node may inject hooks that perform
    // this mapping as part of prepareStackTrace. The stack trace will look like:
    //
    //     Error
    //         at foo (file:line:column)
    //         at bar (file:line:column)
    //         at baz (file:line:column)
    //
    // We process this by splitting it into lines and parsing the position information out of each line.
    const stackTraceLimit = Error.stackTraceLimit;
    try {
        Error.stackTraceLimit = Number.POSITIVE_INFINITY;

        const stackTrace = new Error().stack;
        const lines = typeof stackTrace === "string" ? stackTrace.split("\n").slice(1) : [];
        const prepare = Error.prepareStackTrace;
        let sites: NodeJS.CallSite[] = [];
        try {
            // Override prepareStackTrace to get the raw stack trace, unmodified by ts-node or other tools.
            Error.prepareStackTrace = (_, frames) => frames;
            const rawStack = new Error().stack as unknown;
            if (Array.isArray(rawStack)) {
                sites = rawStack;
            }
        } finally {
            Error.prepareStackTrace = prepare;
        }

        // A formatter may omit frames. Only pair captures when their frame counts agree.
        const aligned = sites.length === lines.length;
        return lines.map((frame, i) => {
            const { file, line, column } =
                (framePositionRegExp.exec(frame) || anonymousFramePositionRegExp.exec(frame))?.groups || {};
            const moduleFile = aligned ? sites[i].getFileName() ?? undefined : undefined;
            return {
                file,
                moduleFile,
                line: line ? Number(line) : undefined,
                column: column ? Number(column) : undefined,
            };
        });
    } finally {
        Error.stackTraceLimit = stackTraceLimit;
    }
}

/**
 * Captures its caller's stack, omitting skip additional caller frames.
 * The callsites and getStackTrace helpers are always omitted.
 *
 * @internal
 */
export function getStackTrace(skip: number): (StackFrame | undefined)[] {
    skip += 2;
    let stack = callsites();
    if (stack.length < skip) {
        return [];
    }
    stack = stack.slice(skip);

    return stack.map((frame) => {
        const { file, moduleFile, line, column } = frame;
        const identityFile = moduleFile ?? file;
        if (identityFile?.startsWith("node:")) {
            return { uri: identityFile, line: line ?? 0, column: column ?? 0, module: identityFile, origin: "runtime" };
        }
        if (!file || !line || !column || file.startsWith("node:")) {
            return undefined;
        }

        try {
            const filename = file.startsWith("file:") ? url.fileURLToPath(file) : file;
            if (!path.isAbsolute(filename)) {
                return undefined;
            }
            const module = getFrameModule(moduleFile ?? file);
            return {
                uri: url.pathToFileURL(filename).href,
                line,
                column,
                module,
                origin: getPackageOrigin(module),
            };
        } catch {
            return undefined;
        }
    });
}

/** @internal */
export function marshalSourcePosition(sourcePosition?: SourcePosition) {
    if (sourcePosition === undefined || sourcePosition.uri.startsWith("node:")) {
        return undefined;
    }
    const pos = new sourceproto.SourcePosition();
    pos.setUri(sourcePosition.uri);
    pos.setLine(sourcePosition.line);
    pos.setColumn(sourcePosition.column);
    return pos;
}

/** @internal */
export function marshalStackTrace(stackTrace?: (StackFrame | undefined)[]) {
    if (stackTrace === undefined) {
        return undefined;
    }
    const trace = new sourceproto.StackTrace();
    trace.setFramesList(
        stackTrace.map((pos) => {
            const frame = new sourceproto.StackFrame();
            frame.setPc(marshalSourcePosition(pos));
            if (pos?.module) {
                frame.setModule(pos.module);
            }
            if (pos?.origin) {
                frame.setOrigin(pos.origin);
            }
            return frame;
        }),
    );
    return trace;
}
