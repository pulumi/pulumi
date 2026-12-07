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

// Compile-time half of the direct-style prototype: a purely syntactic TypeScript transformer (it needs no type
// checker, so it works with `transpileOnly`, swc-style pipelines and plain JavaScript). Every operation that
// could observe a value is routed through a helper in runtime.ts, which performs the plain operation when no
// Output is involved and lifts it into the Output graph otherwise.
//
// What is rewritten:
//   a + b, a === b, ...            -> __pd.op("+", a, b)
//   !a, -a, typeof a               -> __pd.un("!", a)
//   a && b, a || b, a ?? b         -> __pd.logical("&&", a, () => b)
//   c ? a : b                      -> __pd.cond(c, () => a, () => b)
//   `x${a}y`                       -> __pd.tpl(["x", "y"], a)
//   o.k, o[k]                      -> __pd.get(o, "k")
//   o.k(args), f(args), new C(args)-> __pd.invoke(o, "k", [args]) / __pd.call(f, [args]) / __pd.construct(C, [args])
//   if (c) { ... }                 -> __pd.when(c, () => { ... })        when the branches can be deferred
//   if/while/for/switch otherwise  -> __pd.sync(c, ...)                   which reports a clear error for Outputs
//   functions and classes          -> registered as output-aware so calls to them pass Outputs through
//
// What is left alone: anything rooted in an import from "@pulumi/*" (resource constructors, invokes,
// pulumi.interpolate, ...) because those already accept Inputs, plus types, imports, and assignment targets.

import * as ts from "typescript";

const RT = "__pd";

export function directStyle(runtimeModule: string): ts.TransformerFactory<ts.SourceFile> {
    return (context) => (sourceFile) => {
        const f = context.factory;
        const awareRoots = collectPulumiImports(sourceFile);
        const declares = declaresAnalysis(sourceFile);
        const file = sourceFile.fileName.split(/[\\/]/).pop();
        const at = (n: ts.Node) =>
            `${file}:${sourceFile.getLineAndCharacterOfPosition(n.getStart(sourceFile)).line + 1}`;
        const strs = (xs: string[]) => f.createArrayLiteralExpression(xs.map(str));
        // Mark a generated function as output-aware and record what it may declare.
        const marked = (fnExpr: ts.Expression, original: ts.Node) => {
            const d = declares(original);
            return rtCall("fn", d.length > 0 ? [fnExpr, strs(d)] : [fnExpr]);
        };

        const rt = (name: string) => f.createPropertyAccessExpression(f.createIdentifier(RT), name);
        const rtCall = (name: string, args: ts.Expression[]) => f.createCallExpression(rt(name), undefined, args);
        const str = (s: string) => f.createStringLiteral(s);
        const thunk = (e: ts.Expression, original?: ts.Node) => {
            const t = f.createArrowFunction(undefined, undefined, [], undefined, f.createToken(ts.SyntaxKind.EqualsGreaterThanToken), e);
            return original && declares(original).length > 0 ? marked(t, original) : t;
        };
        const blockThunk = (s: ts.Statement) =>
            f.createArrowFunction(
                undefined,
                undefined,
                [],
                undefined,
                f.createToken(ts.SyntaxKind.EqualsGreaterThanToken),
                ts.isBlock(s) ? s : f.createBlock([s], true),
            );

        // Is this expression a (possibly dotted) reference rooted in an import from @pulumi/*?
        const rootedInPulumi = (e: ts.Expression): boolean => {
            while (ts.isPropertyAccessExpression(e) || ts.isParenthesizedExpression(e)) {
                e = e.expression;
            }
            return ts.isIdentifier(e) && awareRoots.has(e.text);
        };

        const visitExpr = (e: ts.Expression): ts.Expression => ts.visitNode(e, visit) as ts.Expression;
        const visitArgs = (args: ts.NodeArray<ts.Expression> | undefined) =>
            f.createArrayLiteralExpression((args ?? []).map(visitExpr));

        // Visit an assignment target: the outermost access is a write, so it must stay a real property access,
        // but the object it is applied to is an ordinary read.
        const visitTarget = (e: ts.Expression): ts.Expression => {
            if (ts.isParenthesizedExpression(e)) {
                return f.updateParenthesizedExpression(e, visitTarget(e.expression));
            }
            if (ts.isPropertyAccessExpression(e)) {
                return f.updatePropertyAccessExpression(e, visitExpr(e.expression), e.name);
            }
            if (ts.isElementAccessExpression(e)) {
                return f.updateElementAccessExpression(e, visitExpr(e.expression), visitExpr(e.argumentExpression));
            }
            return e; // identifiers and destructuring patterns
        };

        const visitStatements = (stmts: ts.NodeArray<ts.Statement>): ts.Statement[] => {
            const marks: ts.Statement[] = [];
            const out: ts.Statement[] = [];
            for (const s of stmts) {
                if (ts.isFunctionDeclaration(s) && s.name && s.body) {
                    // Function declarations are hoisted, so mark them before anything can call them.
                    marks.push(f.createExpressionStatement(marked(f.createIdentifier(s.name.text), s)));
                }
                out.push(...visitStatement(s));
                if (ts.isClassDeclaration(s) && s.name && !isAmbient(s)) {
                    out.push(f.createExpressionStatement(rtCall("cls", [f.createIdentifier(s.name.text)])));
                }
            }
            return [...marks, ...out];
        };

        const visitStatement = (s: ts.Statement): ts.Statement[] => {
            const r = ts.visitNode(s, visit);
            return r === undefined ? [] : [r as ts.Statement];
        };

        const visit = (node: ts.Node): ts.Node | undefined => {
            // Never touch types, imports or ambient declarations.
            if (
                ts.isTypeNode(node) ||
                ts.isImportDeclaration(node) ||
                ts.isImportEqualsDeclaration(node) ||
                ts.isExportDeclaration(node) ||
                ts.isInterfaceDeclaration(node) ||
                ts.isTypeAliasDeclaration(node) ||
                ts.isHeritageClause(node) ||
                ts.isDecorator(node) ||
                ts.isEnumDeclaration(node) ||
                ts.isModuleDeclaration(node) ||
                isAmbient(node)
            ) {
                return node;
            }

            if (ts.isBlock(node)) {
                return f.updateBlock(node, visitStatements(node.statements));
            }
            if (ts.isCaseClause(node)) {
                return f.updateCaseClause(node, visitExpr(node.expression), visitStatements(node.statements));
            }
            if (ts.isDefaultClause(node)) {
                return f.updateDefaultClause(node, visitStatements(node.statements));
            }

            // Functions and classes become output-aware.
            if (ts.isArrowFunction(node) || ts.isFunctionExpression(node)) {
                return marked(ts.visitEachChild(node, visit, context) as ts.Expression, node);
            }
            if (ts.isClassExpression(node)) {
                return rtCall("cls", [ts.visitEachChild(node, visit, context)]);
            }

            // Control flow.
            if (ts.isIfStatement(node)) {
                const cond = visitExpr(node.expression);
                const then = ts.visitNode(node.thenStatement, visit) as ts.Statement;
                const otherwise = node.elseStatement && (ts.visitNode(node.elseStatement, visit) as ts.Statement);
                if (isDeferrable(node.thenStatement) && (!node.elseStatement || isDeferrable(node.elseStatement))) {
                    const d = [...new Set([...declares(node.thenStatement), ...(node.elseStatement ? declares(node.elseStatement) : [])])];
                    const args = [
                        cond,
                        blockThunk(then),
                        otherwise ? blockThunk(otherwise) : f.createIdentifier("undefined"),
                        str(at(node)),
                        strs(d),
                    ];
                    return f.createExpressionStatement(rtCall("when", args));
                }
                return f.updateIfStatement(node, rtCall("sync", [cond, str("condition of an 'if'")]), then, otherwise);
            }
            if (ts.isWhileStatement(node)) {
                return f.updateWhileStatement(
                    node,
                    rtCall("sync", [visitExpr(node.expression), str("condition of a loop")]),
                    ts.visitNode(node.statement, visit) as ts.Statement,
                );
            }
            if (ts.isDoStatement(node)) {
                return f.updateDoStatement(
                    node,
                    ts.visitNode(node.statement, visit) as ts.Statement,
                    rtCall("sync", [visitExpr(node.expression), str("condition of a loop")]),
                );
            }
            if (ts.isForStatement(node)) {
                return f.updateForStatement(
                    node,
                    node.initializer && (ts.visitNode(node.initializer, visit) as ts.ForInitializer),
                    node.condition && rtCall("sync", [visitExpr(node.condition), str("condition of a loop")]),
                    node.incrementor && visitExpr(node.incrementor),
                    ts.visitNode(node.statement, visit) as ts.Statement,
                );
            }
            if (ts.isForOfStatement(node) || ts.isForInStatement(node)) {
                const iterated = rtCall("sync", [visitExpr(node.expression), str("collection of a loop")]);
                const body = ts.visitNode(node.statement, visit) as ts.Statement;
                return ts.isForOfStatement(node)
                    ? f.updateForOfStatement(node, node.awaitModifier, node.initializer, iterated, body)
                    : f.updateForInStatement(node, node.initializer, iterated, body);
            }
            if (ts.isSwitchStatement(node)) {
                return f.updateSwitchStatement(
                    node,
                    rtCall("sync", [visitExpr(node.expression), str("subject of a 'switch'")]),
                    ts.visitNode(node.caseBlock, visit) as ts.CaseBlock,
                );
            }

            // Expressions.
            if (ts.isBinaryExpression(node)) {
                const k = node.operatorToken.kind;
                if (k === ts.SyntaxKind.EqualsToken) {
                    return f.updateBinaryExpression(node, visitTarget(node.left), node.operatorToken, visitExpr(node.right));
                }
                const compound = COMPOUND.get(k);
                if (compound) {
                    if (ts.isIdentifier(node.left)) {
                        return f.createAssignment(
                            node.left,
                            rtCall("op", [str(compound), node.left, visitExpr(node.right)]),
                        );
                    }
                    return f.updateBinaryExpression(node, visitTarget(node.left), node.operatorToken, visitExpr(node.right));
                }
                if (
                    k === ts.SyntaxKind.AmpersandAmpersandToken ||
                    k === ts.SyntaxKind.BarBarToken ||
                    k === ts.SyntaxKind.QuestionQuestionToken
                ) {
                    return rtCall("logical", [str(ts.tokenToString(k)!), visitExpr(node.left), thunk(visitExpr(node.right), node.right)]);
                }
                const name = ts.tokenToString(k);
                if (name && BINARY.has(name)) {
                    return rtCall("op", [str(name), visitExpr(node.left), visitExpr(node.right)]);
                }
                return ts.visitEachChild(node, visit, context);
            }
            if (ts.isPrefixUnaryExpression(node)) {
                const name = ts.tokenToString(node.operator)!;
                if (UNARY.has(name)) {
                    return rtCall("un", [str(name), visitExpr(node.operand)]);
                }
                return f.updatePrefixUnaryExpression(node, visitTarget(node.operand) as ts.UnaryExpression);
            }
            if (ts.isPostfixUnaryExpression(node)) {
                return f.updatePostfixUnaryExpression(node, visitTarget(node.operand) as ts.LeftHandSideExpression);
            }
            if (ts.isDeleteExpression(node)) {
                return f.updateDeleteExpression(node, visitTarget(node.expression) as ts.UnaryExpression);
            }
            if (ts.isTypeOfExpression(node)) {
                if (ts.isIdentifier(node.expression)) {
                    // `typeof undeclaredGlobal` must not throw.
                    return f.createConditionalExpression(
                        f.createStrictEquality(node, str("undefined")),
                        undefined,
                        str("undefined"),
                        undefined,
                        rtCall("un", [str("typeof"), node.expression]),
                    );
                }
                return rtCall("un", [str("typeof"), visitExpr(node.expression)]);
            }
            if (ts.isConditionalExpression(node)) {
                return rtCall("cond", [
                    visitExpr(node.condition),
                    thunk(visitExpr(node.whenTrue), node.whenTrue),
                    thunk(visitExpr(node.whenFalse), node.whenFalse),
                ]);
            }
            if (ts.isTemplateExpression(node)) {
                const strings = [node.head.text, ...node.templateSpans.map((s) => s.literal.text)];
                return rtCall("tpl", [
                    f.createArrayLiteralExpression(strings.map(str)),
                    ...node.templateSpans.map((s) => visitExpr(s.expression)),
                ]);
            }
            if (ts.isTaggedTemplateExpression(node)) {
                // The tag decides what interpolation means (e.g. pulumi.interpolate), so only visit the holes.
                const tpl = node.template;
                const template = ts.isTemplateExpression(tpl)
                    ? f.updateTemplateExpression(
                          tpl,
                          tpl.head,
                          tpl.templateSpans.map((s) => f.updateTemplateSpan(s, visitExpr(s.expression), s.literal)),
                      )
                    : tpl;
                return f.updateTaggedTemplateExpression(node, visitExpr(node.tag), node.typeArguments, template);
            }
            if (ts.isPropertyAccessExpression(node)) {
                if (
                    rootedInPulumi(node) ||
                    node.expression.kind === ts.SyntaxKind.SuperKeyword ||
                    ts.isPrivateIdentifier(node.name)
                ) {
                    return node;
                }
                return rtCall("get", [visitExpr(node.expression), str(node.name.text), optional(node)]);
            }
            if (ts.isElementAccessExpression(node)) {
                if (node.expression.kind === ts.SyntaxKind.SuperKeyword) {
                    return node;
                }
                return rtCall("get", [visitExpr(node.expression), visitExpr(node.argumentExpression), optional(node)]);
            }
            if (ts.isCallExpression(node)) {
                const callee = node.expression;
                if (
                    callee.kind === ts.SyntaxKind.SuperKeyword ||
                    callee.kind === ts.SyntaxKind.ImportKeyword ||
                    (ts.isIdentifier(callee) && callee.text === "require") ||
                    node.questionDotToken ||
                    rootedInPulumi(callee)
                ) {
                    return f.updateCallExpression(node, callee, node.typeArguments, node.arguments.map(visitExpr));
                }
                if (ts.isPropertyAccessExpression(callee) && !ts.isPrivateIdentifier(callee.name)) {
                    if (callee.expression.kind === ts.SyntaxKind.SuperKeyword) {
                        return ts.visitEachChild(node, visit, context);
                    }
                    return rtCall("invoke", [
                        visitExpr(callee.expression),
                        str(callee.name.text),
                        visitArgs(node.arguments),
                        optional(callee),
                    ]);
                }
                if (ts.isElementAccessExpression(callee)) {
                    return rtCall("invoke", [
                        visitExpr(callee.expression),
                        visitExpr(callee.argumentExpression),
                        visitArgs(node.arguments),
                        optional(callee),
                    ]);
                }
                return rtCall("call", [visitExpr(callee), visitArgs(node.arguments)]);
            }
            if (ts.isNewExpression(node)) {
                if (rootedInPulumi(node.expression)) {
                    // Resource names must be known when the resource is declared.
                    const args = (node.arguments ?? []).map(visitExpr);
                    const first = node.arguments?.[0];
                    if (first && !ts.isStringLiteralLike(first)) {
                        args[0] = rtCall("name", [args[0], str(node.expression.getText(sourceFile))]);
                    }
                    return f.updateNewExpression(node, node.expression, node.typeArguments, args);
                }
                return rtCall("construct", [visitExpr(node.expression), visitArgs(node.arguments)]);
            }

            return ts.visitEachChild(node, visit, context);
        };

        const optional = (n: ts.Node) => (ts.isOptionalChain(n) ? f.createTrue() : f.createFalse());

        const prelude = f.createVariableStatement(
            undefined,
            f.createVariableDeclarationList(
                [
                    f.createVariableDeclaration(
                        RT,
                        undefined,
                        undefined,
                        f.createCallExpression(f.createIdentifier("require"), undefined, [str(runtimeModule)]),
                    ),
                ],
                ts.NodeFlags.Const,
            ),
        );
        return f.updateSourceFile(sourceFile, [prelude, ...visitStatements(sourceFile.statements)]);
    };
}

const BINARY = new Set([
    "+", "-", "*", "/", "%", "**", "==", "!=", "===", "!==", "<", ">", "<=", ">=",
    "&", "|", "^", "<<", ">>", ">>>", "in", "instanceof",
]);
const UNARY = new Set(["!", "-", "+", "~"]);
const COMPOUND = new Map<ts.SyntaxKind, string>([
    [ts.SyntaxKind.PlusEqualsToken, "+"],
    [ts.SyntaxKind.MinusEqualsToken, "-"],
    [ts.SyntaxKind.AsteriskEqualsToken, "*"],
    [ts.SyntaxKind.SlashEqualsToken, "/"],
    [ts.SyntaxKind.PercentEqualsToken, "%"],
]);

// For any node, the constructors it may run: `new X(...)` inside it, plus everything declared by functions
// of this module that it calls by name (transitively). Used only for diagnostics, so approximate is fine.
function declaresAnalysis(sf: ts.SourceFile): (n: ts.Node) => string[] {
    const text = (e: ts.Node) => e.getText(sf);
    const direct = (n: ts.Node) => {
        const news = new Set<string>();
        const calls = new Set<string>();
        const walk = (x: ts.Node) => {
            if (ts.isNewExpression(x)) {
                news.add(text(x.expression));
            } else if (ts.isCallExpression(x) && ts.isIdentifier(x.expression)) {
                calls.add(x.expression.text);
            }
            ts.forEachChild(x, walk);
        };
        walk(n);
        return { news, calls };
    };
    const fns = new Map<string, { news: Set<string>; calls: Set<string> }>();
    const findFns = (x: ts.Node) => {
        if (ts.isFunctionDeclaration(x) && x.name && x.body) {
            fns.set(x.name.text, direct(x.body));
        } else if (
            ts.isVariableDeclaration(x) &&
            ts.isIdentifier(x.name) &&
            x.initializer &&
            (ts.isArrowFunction(x.initializer) || ts.isFunctionExpression(x.initializer))
        ) {
            fns.set(x.name.text, direct(x.initializer.body));
        }
        ts.forEachChild(x, findFns);
    };
    findFns(sf);
    return (n) => {
        const { news, calls } = direct(n);
        const out = new Set(news);
        const seen = new Set<string>();
        const queue = [...calls];
        while (queue.length > 0) {
            const c = queue.pop()!;
            const info = fns.get(c);
            if (!info || seen.has(c)) {
                continue;
            }
            seen.add(c);
            info.news.forEach((x) => out.add(x));
            queue.push(...info.calls);
        }
        return [...out].sort();
    };
}

function isAmbient(n: ts.Node): boolean {
    return (
        ts.canHaveModifiers(n) && (ts.getModifiers(n) ?? []).some((m) => m.kind === ts.SyntaxKind.DeclareKeyword)
    );
}

// Identifiers bound to modules from the Pulumi ecosystem. Everything reached through them already speaks Inputs
// and Outputs, so calls and member accesses on them are emitted unchanged.
function collectPulumiImports(sf: ts.SourceFile): Set<string> {
    const names = new Set<string>();
    const isPulumi = (spec: ts.Expression) => ts.isStringLiteral(spec) && spec.text.startsWith("@pulumi/");
    for (const s of sf.statements) {
        if (ts.isImportDeclaration(s) && isPulumi(s.moduleSpecifier) && s.importClause) {
            const c = s.importClause;
            if (c.name) {
                names.add(c.name.text);
            }
            if (c.namedBindings && ts.isNamespaceImport(c.namedBindings)) {
                names.add(c.namedBindings.name.text);
            } else if (c.namedBindings) {
                for (const e of c.namedBindings.elements) {
                    names.add(e.name.text);
                }
            }
        } else if (
            ts.isImportEqualsDeclaration(s) &&
            ts.isExternalModuleReference(s.moduleReference) &&
            isPulumi(s.moduleReference.expression)
        ) {
            names.add(s.name.text);
        }
    }
    return names;
}

// A branch of an `if` can run later (once its condition is known) if doing so cannot change what the code after
// the `if` observes: it must not leave the enclosing function or loop, suspend, or write to state declared
// outside the branch. Calls inside the branch may of course still have effects; like a hand-written `apply`,
// they simply happen once the condition is known.
function isDeferrable(branch: ts.Statement): boolean {
    const declared = new Set<string>();
    let ok = true;
    const collectDecls = (n: ts.Node) => {
        if (ts.isVariableDeclarationList(n)) {
            if (!(n.flags & (ts.NodeFlags.Let | ts.NodeFlags.Const))) {
                ok = false; // `var` would escape the branch
            }
            for (const d of n.declarations) {
                bindingNames(d.name, declared);
            }
        } else if ((ts.isFunctionDeclaration(n) || ts.isClassDeclaration(n)) && n.name) {
            declared.add(n.name.text);
        }
        if (!ts.isFunctionLike(n)) {
            ts.forEachChild(n, collectDecls);
        }
    };
    collectDecls(branch);

    const check = (n: ts.Node) => {
        if (!ok) {
            return;
        }
        if (
            ts.isReturnStatement(n) ||
            ts.isBreakStatement(n) ||
            ts.isContinueStatement(n) ||
            ts.isAwaitExpression(n) ||
            ts.isYieldExpression(n)
        ) {
            ok = false;
            return;
        }
        const target = assignmentTarget(n);
        if (target && !(ts.isIdentifier(target) && declared.has(target.text))) {
            ok = false;
            return;
        }
        if (!ts.isFunctionLike(n) && !ts.isClassLike(n)) {
            ts.forEachChild(n, check);
        }
    };
    check(branch);
    return ok;
}

function assignmentTarget(n: ts.Node): ts.Expression | undefined {
    if (
        ts.isBinaryExpression(n) &&
        n.operatorToken.kind >= ts.SyntaxKind.FirstAssignment &&
        n.operatorToken.kind <= ts.SyntaxKind.LastAssignment
    ) {
        return n.left;
    }
    if (
        (ts.isPrefixUnaryExpression(n) || ts.isPostfixUnaryExpression(n)) &&
        (n.operator === ts.SyntaxKind.PlusPlusToken || n.operator === ts.SyntaxKind.MinusMinusToken)
    ) {
        return n.operand;
    }
    return undefined;
}

function bindingNames(name: ts.BindingName, into: Set<string>) {
    if (ts.isIdentifier(name)) {
        into.add(name.text);
    } else {
        for (const e of name.elements) {
            if (!ts.isOmittedExpression(e)) {
                bindingNames(e.name, into);
            }
        }
    }
}

/** Compile one module with the direct-style transform. */
export function compile(source: string, fileName: string, runtimeModule: string): string {
    return ts.transpileModule(source, {
        fileName,
        compilerOptions: {
            module: ts.ModuleKind.CommonJS,
            target: ts.ScriptTarget.ES2020,
            esModuleInterop: true,
            sourceMap: false,
            inlineSourceMap: true,
        },
        transformers: { before: [directStyle(runtimeModule)] },
    }).outputText;
}
