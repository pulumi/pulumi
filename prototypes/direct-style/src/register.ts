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

// Stand-in for the Node.js language host: it compiles the user's .ts files on load, with the direct-style
// transform when `direct` is set. The real language host would pass the transformer to ts-node, which it
// already configures in sdk/nodejs/cmd/run/run.ts.

import * as fs from "fs";
import * as path from "path";
import * as ts from "typescript";
import { compile } from "./transform";

export function register(direct: boolean) {
    const runtimeModule = path.join(__dirname, "runtime.js");
    (require as any).extensions[".ts"] = (module: any, filename: string) => {
        const source = fs.readFileSync(filename, "utf8");
        const js = direct
            ? compile(source, filename, runtimeModule)
            : ts.transpileModule(source, {
                  fileName: filename,
                  compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2020, esModuleInterop: true },
              }).outputText;
        if (process.env.DUMP_JS) {
            fs.writeFileSync(filename.replace(/\.ts$/, ".out.js"), js);
        }
        module._compile(js, filename);
    };
}
