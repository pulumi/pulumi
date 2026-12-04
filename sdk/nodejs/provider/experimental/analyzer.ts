// Copyright 2025, Pulumi Corporation.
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

// The typescript import is used for type-checking only. Do not reference it in the emitted code.
// Use `ts` instead to access typescript library functions.
import typescript from "typescript";
import * as path from "path";

// Use the TypeScript shim which allows us to fallback to a vendored version of
// TypeScript if the user has not installed it.
// TODO: we should consider requiring the user to install TypeScript and not
// rely on the shim. In any case, we should add tests for providers with
// different versions of TypeScript in their dependencies, to ensure the
// analyzer code is compatible with all of them.
const ts: typeof typescript = require("../../typescript-shim");

export type PropertyType = "string" | "integer" | "number" | "boolean" | "array" | "object";

export type PropertyDefinition = ({ type: PropertyType } | { $ref: string }) & {
    description?: string;
    optional?: boolean;
    plain?: boolean;
    additionalProperties?: PropertyDefinition;
    items?: PropertyDefinition;
};

export type ComponentDefinition = {
    name: string;
    description?: string;
    inputs: Record<string, PropertyDefinition>;
    outputs: Record<string, PropertyDefinition>;
};

export type TypeDefinition = {
    name: string;
    type: PropertyType;
    properties?: Record<string, PropertyDefinition>;
    enum?: Array<{ name: string; value: string | number; description?: string }>;
    description?: string;
};

export type Dependency = {
    name: string;
    version?: string;
    downloadURL?: string;
    parameterization?: {
        name: string;
        version: string;
        value: string;
    };
};

export type AnalyzeResult = {
    components: Record<string, ComponentDefinition>;
    typeDefinitions: Record<string, TypeDefinition>;
    dependencies: Dependency[];
};

interface docNode {
    jsDoc?: typescript.JSDoc[];
}

export enum InputOutput {
    Neither = 0,
    Input = 1,
    Output = 2,
}

export class Analyzer {
    private dir: string;
    private packageJSON: Record<string, any>;
    private providerName: string;
    private checker: typescript.TypeChecker;
    private program: typescript.Program;
    private components: Record<string, ComponentDefinition> = {};
    private typeDefinitions: Record<string, TypeDefinition> = {};
    private dependencies: Dependency[] = [];
    private docStrings: Record<string, string> = {};
    private componentNames: Set<string>;
    private programFiles: Set<string>;

    constructor(dir: string, name: string, packageJSON: Record<string, any>, componentNames: Set<string>) {
        if (componentNames.size === 0) {
            throw new Error("componentNames cannot be empty - at least one component name must be provided");
        }
        this.dir = dir;
        this.packageJSON = packageJSON;
        this.providerName = name;
        const configPath = `${dir}/tsconfig.json`;
        const config = ts.readConfigFile(configPath, ts.sys.readFile);
        const parsedConfig = ts.parseJsonConfigFileContent(config.config, ts.sys, path.dirname(configPath));
        parsedConfig.options["strictNullChecks"] = true;
        const entryPoint = this.findProgramEntryPoint();
        const additionalRootNames = parsedConfig.fileNames.filter(
            (fileName) => fileName !== entryPoint && (parsedConfig.options.noResolve || fileName.endsWith(".d.ts")),
        );
        this.program = ts.createProgram({
            rootNames: entryPoint ? [entryPoint, ...additionalRootNames] : [],
            options: parsedConfig.options,
        });
        this.checker = this.program.getTypeChecker();
        this.componentNames = componentNames;
        this.programFiles = new Set(this.program.getSourceFiles().map((f) => f.fileName));
    }

    public analyze(): AnalyzeResult {
        // Find the entry point file
        const entryPointPath = this.program.getRootFileNames()[0];
        const entryPoint = entryPointPath ? this.program.getSourceFile(entryPointPath) : undefined;
        if (!entryPoint) {
            throw new Error(
                `No entry points found in ${this.dir}. Expected either 'exports' or 'main' in package.json, or an index.ts file in root or src directory.`,
            );
        }
        // Track remaining files we need to process
        const filesToProcess: typescript.SourceFile[] = [entryPoint];
        // Track which files we've already processed
        const processedFiles = new Set<string>();
        // Keep track of remaining component names we're looking for
        const componentNames = new Set(this.componentNames);

        // Process files until we've found all components or run out of files
        while (filesToProcess.length > 0 && componentNames.size > 0) {
            const sourceFile = filesToProcess.shift()!;

            // Skip if already processed
            if (processedFiles.has(sourceFile.fileName)) {
                continue;
            }
            processedFiles.add(sourceFile.fileName);

            // Look for component declarations in this file
            sourceFile.forEachChild((node) => {
                if (ts.isClassDeclaration(node) && node.name && componentNames.has(node.name.text)) {
                    if (this.isPulumiComponent(node)) {
                        const component = this.analyzeComponent(node);
                        if (component) {
                            this.components[component.name] = component;
                            componentNames.delete(component.name);
                        }
                    }
                } else if (
                    (ts.isClassDeclaration(node) || ts.isInterfaceDeclaration(node) || ts.isEnumDeclaration(node)) &&
                    node.name
                ) {
                    // Collect documentation for types
                    const dNode = node as docNode;
                    if (dNode?.jsDoc && dNode.jsDoc.length > 0) {
                        const typeDocString = dNode.jsDoc.map((doc: typescript.JSDoc) => doc.comment).join("\n");
                        if (typeDocString) {
                            this.docStrings[node.name.text] = typeDocString;
                        }
                    }
                }
            });

            // If we still have components to find, follow imports from this file
            if (componentNames.size > 0) {
                filesToProcess.push(...this.collectImportedFiles(sourceFile));
            }
        }

        // Check if all components were found
        if (componentNames.size > 0) {
            throw new Error(`Failed to find the following components: ${Array.from(componentNames).join(", ")}.
Please ensure these components are properly imported to your package's entry point.`);
        }

        return {
            components: this.components,
            typeDefinitions: this.typeDefinitions,
            dependencies: this.dependencies,
        };
    }

    private findProgramEntryPoint(): string | undefined {
        // Helper to convert JS paths to TS paths and resolve them
        const tryResolveSourcePath = (jsPath: string): string | undefined => {
            let tsPath = jsPath.replace(/\.js$/, ".ts");
            if (!path.isAbsolute(tsPath)) {
                tsPath = path.join(this.dir, tsPath);
            }
            return ts.sys.fileExists(tsPath) ? tsPath : undefined;
        };

        // 1. Check package.json for exports field
        if (this.packageJSON.exports) {
            let entryPath: string | undefined;

            if (typeof this.packageJSON.exports === "string") {
                entryPath = this.packageJSON.exports;
            } else if (typeof this.packageJSON.exports === "object") {
                const mainExport = this.packageJSON.exports["."];
                if (typeof mainExport === "string") {
                    entryPath = mainExport;
                } else if (typeof mainExport === "object") {
                    entryPath = mainExport.default || mainExport.require || mainExport.import;
                }
            }

            if (entryPath) {
                const sourcePath = tryResolveSourcePath(entryPath);
                if (sourcePath) {
                    return sourcePath;
                }
            }
        }

        // 2. Check package.json for main field
        if (this.packageJSON.main) {
            const sourcePath = tryResolveSourcePath(this.packageJSON.main);
            if (sourcePath) {
                return sourcePath;
            }
        }

        // 3. Default to index.ts in root or src directory
        const defaultPaths = ["index.ts", "src/index.ts"];
        for (const relativePath of defaultPaths) {
            const sourcePath = tryResolveSourcePath(relativePath);
            if (sourcePath) {
                return sourcePath;
            }
        }

        return undefined;
    }

    private collectImportedFiles(sourceFile: typescript.SourceFile): typescript.SourceFile[] {
        const importedFiles: typescript.SourceFile[] = [];

        sourceFile.forEachChild((node) => {
            // Handle import declarations
            if (ts.isImportDeclaration(node)) {
                const moduleSpecifier = node.moduleSpecifier;
                if (!ts.isStringLiteral(moduleSpecifier)) {
                    return;
                }
                const importPath = moduleSpecifier.text;

                // Resolve the import path relative to the current file
                const resolvedModule = ts.resolveModuleName(
                    importPath,
                    sourceFile.fileName,
                    this.program.getCompilerOptions(),
                    ts.sys,
                );
                if (!resolvedModule.resolvedModule) {
                    return;
                }

                // Find the source file for this import
                const resolvedFileName = resolvedModule.resolvedModule.resolvedFileName;
                const importedFile = this.program.getSourceFile(resolvedFileName);
                if (importedFile && this.programFiles.has(importedFile.fileName)) {
                    importedFiles.push(importedFile);
                }
            }
            // Handle export declarations
            else if (ts.isExportDeclaration(node)) {
                // Skip export declarations without a module specifier (e.g., export { foo })
                if (!node.moduleSpecifier || !ts.isStringLiteral(node.moduleSpecifier)) {
                    return;
                }

                const exportPath = node.moduleSpecifier.text;

                // Resolve the export path relative to the current file
                const resolvedModule = ts.resolveModuleName(
                    exportPath,
                    sourceFile.fileName,
                    this.program.getCompilerOptions(),
                    ts.sys,
                );
                if (!resolvedModule.resolvedModule) {
                    return;
                }

                // Find the source file for this export
                const resolvedFileName = resolvedModule.resolvedModule.resolvedFileName;
                const exportedFile = this.program.getSourceFile(resolvedFileName);
                if (exportedFile && this.programFiles.has(exportedFile.fileName)) {
                    importedFiles.push(exportedFile);
                }
            }
        });

        return importedFiles;
    }

    private analyzeComponent(node: typescript.ClassDeclaration): ComponentDefinition {
        const componentName = node.name?.text!;

        // We expect exactly 1 constructor, and it must have and 'args'
        // parameter that has an interface type.
        const constructors = node.members.filter((member: typescript.ClassElement) =>
            ts.isConstructorDeclaration(member),
        ) as typescript.ConstructorDeclaration[];
        if (constructors.length !== 1) {
            throw new Error(`Component '${componentName}' must have exactly one constructor`);
        }
        const argsParam = constructors?.[0].parameters.find((param: typescript.ParameterDeclaration) => {
            return ts.isIdentifier(param.name) && param.name.escapedText === "args";
        });
        if (!argsParam) {
            throw new Error(`Component '${componentName}' constructor must have an 'args' parameter`);
        }
        if (!argsParam.type) {
            throw new Error(`Component '${componentName}' constructor 'args' parameter must have a type`);
        }
        const args = this.checker.getTypeAtLocation(argsParam.type);
        const argsSymbol = args.getSymbol();
        if (!argsSymbol || !isInterface(argsSymbol)) {
            throw new Error(`Component '${componentName}' constructor 'args' parameter must be an interface`);
        }

        let inputs: Record<string, PropertyDefinition> = {};
        // Use args.getProperties() instead of argsSymbol.members to include
        // properties inherited from extended interfaces.
        const argsProperties = args.getProperties();
        if (argsProperties.length > 0) {
            inputs = this.analyzeSymbols(
                { component: componentName, inputOutput: InputOutput.Neither, typeName: argsSymbol.getName() },
                argsProperties,
            );
        }

        let outputs: Record<string, PropertyDefinition> = {};
        const classType = this.checker.getTypeAtLocation(node);
        const classSymbol = classType.getSymbol();
        if (classSymbol?.members) {
            outputs = this.analyzeSymbols(
                { component: componentName, inputOutput: InputOutput.Output },
                symbolTableToSymbols(classSymbol.members),
            );
        }

        const definition: ComponentDefinition = {
            name: componentName!,
            inputs: inputs,
            outputs: outputs,
        };

        const dNode = node as docNode;
        if (dNode.jsDoc && dNode.jsDoc.length > 0) {
            definition.description = dNode.jsDoc.map((doc: typescript.JSDoc) => doc.comment).join("\n");
        }

        return definition;
    }

    private isPulumiComponent(node: typescript.ClassDeclaration): boolean {
        if (!node.heritageClauses) {
            return false;
        }

        return node.heritageClauses.some((clause) => {
            return clause.types.some((clauseNode) => {
                const type = this.checker.getTypeAtLocation(clauseNode);
                const symbol = type.getSymbol();
                const matchesName = symbol?.escapedName === "ComponentResource";
                const sourceFile = symbol?.declarations?.[0].getSourceFile();
                const matchesSourceFile =
                    sourceFile?.fileName.endsWith("resource.ts") || sourceFile?.fileName.endsWith("resource.d.ts");
                return matchesName && matchesSourceFile;
            });
        });
    }

    private analyzeSymbols(
        context: { component: string; inputOutput: InputOutput; typeName?: string },
        symbols: typescript.Symbol[],
    ): Record<string, PropertyDefinition> {
        const properties: Record<string, PropertyDefinition> = {};
        symbols.forEach((member) => {
            if (!isPropertyDeclaration(member)) {
                return;
            }
            const name = member.escapedName as string;
            properties[name] = this.analyzeSymbol({ ...context, property: name }, member);
        });
        return properties;
    }

    private analyzeSymbol(
        context: {
            component: string;
            property: string;
            inputOutput: InputOutput;
            typeName?: string;
            isPartial?: boolean;
            isRequired?: boolean;
        },
        symbol: typescript.Symbol,
    ): PropertyDefinition {
        // Check if the property is optional, e.g.: myProp?: string; This is
        // defined on the symbol, not the type.
        const propType = this.checker.getTypeOfSymbolAtLocation(symbol, symbol.valueDeclaration);
        const optional = isOptional(symbol);
        const dNode = symbol.valueDeclaration as docNode;
        let docString: string | undefined = undefined;
        if (dNode?.jsDoc && dNode.jsDoc.length > 0) {
            docString = dNode.jsDoc.map((doc: typescript.JSDoc) => doc.comment).join("\n");
        }
        return this.analyzeType({ ...context }, propType, symbol.valueDeclaration, optional, docString);
    }

    private analyzeType(
        context: {
            component: string;
            property: string;
            inputOutput: InputOutput;
            typeName?: string;
            isPartial?: boolean;
            isRequired?: boolean;
        },
        type: typescript.Type,
        location: typescript.Node,
        optional: boolean = false,
        docString: string | undefined = undefined,
    ): PropertyDefinition {
        const makeProp = (prop: PropertyDefinition) => {
            if (optional) {
                prop.optional = true;
            }
            if (context.inputOutput === InputOutput.Neither) {
                prop.plain = true;
            }
            if (docString) {
                prop.description = docString;
            }
            return prop;
        };

        const propType = getSimplePropertyType(type);
        if (propType) {
            return makeProp({ type: propType });
        }

        const partialInnerType = getPartialInnerType(type);
        if (partialInnerType) {
            // For Partial<T>, we need to process T but mark all properties as optional
            return this.analyzeType({ ...context, isPartial: true }, partialInnerType, location, optional, docString);
        }

        const requiredInnerType = getRequiredInnerType(type);
        if (requiredInnerType) {
            // For Required<T>, we need to process T but mark all properties as required
            return this.analyzeType({ ...context, isRequired: true }, requiredInnerType, location, optional, docString);
        }

        const innerInputType = getInputInnerType(type);
        if (innerInputType) {
            const innerType = this.unwrapTypeReference(context, innerInputType);
            return this.analyzeType(
                { ...context, inputOutput: InputOutput.Input },
                innerType,
                location,
                optional,
                docString,
            );
        }

        if (isOutput(type)) {
            type = unwrapOutputIntersection(type);
            // Grab the inner type of the OutputInstance<T> type, and then
            // recurse, passing through the optional flag. The type can now not
            // be plain anymore, since it's wrapped in an output.
            const innerType = this.unwrapTypeReference(context, type);
            return this.analyzeType(
                { ...context, inputOutput: InputOutput.Output },
                innerType,
                location,
                optional,
                docString,
            );
        }

        if (isAny(type)) {
            const prop = makeProp({ $ref: "pulumi.json#/Any" });
            // Any is never plain, since it can be anything, including an Input<T>.
            // biome-ignore lint/performance/noDelete: Completely remove the property to not include it in the schema.
            delete prop.plain;
            return prop;
        }

        if (isAsset(type)) {
            return makeProp({ $ref: "pulumi.json#/Asset" });
        }

        if (isArchive(type)) {
            return makeProp({ $ref: "pulumi.json#/Archive" });
        }

        if (isResourceReference(type, this.checker)) {
            const { dependency, pulumiType } = this.getResourceType(context, type);
            if (!this.dependencies.find((dep) => dep.name === dependency.name && dep.version === dependency.version)) {
                this.dependencies.push(dependency);
            }
            return makeProp({
                $ref: `/${dependency.name}/v${dependency.version}/schema.json#/resources/${pulumiType.replace("/", "%2F")}`,
            });
        }

        if (type.isClassOrInterface()) {
            // This is a complex type, create a typedef and then reference it in
            // the PropertyDefinition.
            let name = type.getSymbol()?.escapedName as string | undefined;
            if (!name) {
                throw new Error(
                    `Class or interface has no name: ${this.formatErrorContext(context)} has type '${this.checker.typeToString(type)}'`,
                );
            }

            // If this is a Partial<T> or Required<T> type, use a different name to avoid conflicts
            // with the regular type T
            if (context.isPartial) {
                name = `Partial${name}`;
            } else if (context.isRequired) {
                name = `Required${name}`;
            }

            if (this.typeDefinitions[name]) {
                // Type already exists, just reference it and we're done.
                const refProp: PropertyDefinition = { $ref: `#/types/${this.providerName}:index:${name}` };
                return makeProp(refProp);
            }
            // Immediately add an empty type definition, so that it can be
            // referenced recursively, then analyze the properties.
            this.typeDefinitions[name] = { name, properties: {}, type: "object" };

            // For Partial/Required types, get description from the original type
            const originalTypeName =
                context.isPartial || context.isRequired ? (type.getSymbol()?.escapedName as string) : name;
            if (this.docStrings[originalTypeName]) {
                this.typeDefinitions[name].description = this.docStrings[originalTypeName];
            }

            const typeContext = {
                ...context,
                // If the type is used in an output, we never set `plain`,
                // otherwise it might or might not be plain, depending on
                // whether it's wrapped in an `Input`.
                inputOutput: context.inputOutput === InputOutput.Output ? InputOutput.Output : InputOutput.Neither,
                typeName: name,
                // Required<T> and Partial<T> are not recursive
                isPartial: false,
                isRequired: false,
            };
            const properties = this.analyzeSymbols(typeContext, type.getProperties());

            if (context.isPartial) {
                for (const key in properties) {
                    if (Object.prototype.hasOwnProperty.call(properties, key)) {
                        properties[key].optional = true;
                    }
                }
            }

            if (context.isRequired) {
                for (const key in properties) {
                    if (Object.prototype.hasOwnProperty.call(properties, key)) {
                        // biome-ignore lint/performance/noDelete: Completely remove the property to not include it in the schema.
                        delete properties[key].optional;
                    }
                }
            }

            this.typeDefinitions[name].properties = properties;
            return makeProp({ $ref: `#/types/${this.providerName}:index:${name}` });
        }

        const arrayItemType = getArrayType(type);
        if (arrayItemType) {
            return makeProp({
                type: "array",
                items: this.analyzeType(
                    {
                        ...context,
                        property: `${context.property}[]`,
                        inputOutput:
                            context.inputOutput === InputOutput.Output ? InputOutput.Output : InputOutput.Neither,
                    },
                    arrayItemType,
                    location,
                    false /* optional */,
                ),
            });
        }

        const mapType = getMapType(type, this.checker);
        if (mapType) {
            return makeProp({
                type: "object",
                additionalProperties: this.analyzeType(
                    {
                        ...context,
                        property: `${context.property} values`,
                    },
                    mapType,
                    location,
                    false,
                ),
            });
        }

        if (isBooleanOptionalType(type, this.checker)) {
            // This is the special case for true | false | undefined
            return makeProp({ type: "boolean", optional: true });
        }

        const optionalType = getOptionalType(type);
        if (optionalType) {
            return this.analyzeType(context, optionalType, location, true, docString);
        }

        // A single-member enum (or `as const` object) is a lone literal type rather than a union, so treat it as a
        // union of one.
        const isSingleLiteral = type.isStringLiteral() || type.isNumberLiteral();
        if (type.isUnion() || isSingleLiteral) {
            // Enums are unions of string or number literals. We support two cases:
            //
            //   enum MyEnum { Value1 = "Value1", Value2 = "Value2" }
            //
            //   const MyEnum = { Value1: "Value1", Value2: "Value2" } as const;
            //   type MyEnum = typeof MyEnum[keyof typeof MyEnum];
            //
            const memberTypes = getLiteralMemberTypes(type);
            const isStringLiteralUnion = memberTypes.every(
                (t) => t.isStringLiteral() || (t.flags & ts.TypeFlags.Undefined) !== 0,
            );
            const isNumberLiteralUnion = memberTypes.every(
                (t) => t.isNumberLiteral() || (t.flags & ts.TypeFlags.Undefined) !== 0,
            );

            if (isStringLiteralUnion || isNumberLiteralUnion) {
                // For `enum MyEnum { ... }` we have the name available directly on the type.
                let name = type.aliasSymbol?.escapedName as string | undefined;
                let typeRefNode: typescript.TypeReferenceNode | undefined;

                // For the `as const` object pattern TypeScript doesn't track the name, we have to go get it from the
                // type of the property.
                if (!name && (ts.isPropertySignature(location) || ts.isPropertyDeclaration(location))) {
                    const typeNode = location.type;
                    if (typeNode && ts.isTypeReferenceNode(typeNode)) {
                        const resolvedType = this.checker.getTypeFromTypeNode(typeNode);
                        const isInputOrOutput = getInputInnerType(resolvedType) !== undefined || isOutput(resolvedType);
                        if (isInputOrOutput && typeNode.typeArguments && typeNode.typeArguments.length > 0) {
                            const innerTypeNode = typeNode.typeArguments[0];
                            if (ts.isTypeReferenceNode(innerTypeNode)) {
                                name = innerTypeNode.typeName.getText();
                                typeRefNode = innerTypeNode;
                            }
                        } else {
                            name = typeNode.typeName.getText();
                            typeRefNode = typeNode;
                        }
                    }
                }

                const enumMembers = name
                    ? this.extractEnumMembers({ ...context, property: name }, type, typeRefNode || location)
                    : undefined;
                if (name && enumMembers && enumMembers.members.length > 0) {
                    if (!this.typeDefinitions[name]) {
                        const propertyType = isStringLiteralUnion ? "string" : "number";
                        this.typeDefinitions[name] = { name, enum: enumMembers.members, type: propertyType };
                        if (enumMembers.description) {
                            this.typeDefinitions[name].description = enumMembers.description;
                        }
                    }
                    return makeProp({ $ref: `#/types/${this.providerName}:index:${name}` });
                }
            }

            if (isSingleLiteral) {
                throw new Error(
                    `Unsupported type for ${this.formatErrorContext(context)}: type '${this.checker.typeToString(type)}'. Use an enum or an \`as const\` object for literal values.`,
                );
            }
            throw new Error(
                `Union types are not supported for ${this.formatErrorContext(context)}: type '${this.checker.typeToString(type)}'`,
            );
        }

        if (type.isIntersection()) {
            throw new Error(
                `Intersection types are not supported for ${this.formatErrorContext(context)}: type '${this.checker.typeToString(type)}'`,
            );
        }

        throw new Error(
            `Unsupported type for ${this.formatErrorContext(context)}: type '${this.checker.typeToString(type)}'`,
        );
    }

    private extractEnumMembers(
        context: { component: string; property: string; typeName?: string },
        type: typescript.Type,
        location: typescript.Node,
    ):
        | { members: Array<{ name: string; value: string | number; description?: string }>; description?: string }
        | undefined {
        // Try to get the symbol from the type first (for enum keyword)
        let symbol = type.aliasSymbol || type.getSymbol();

        // ... then try to get it from a type reference node (for imports)
        if (!symbol && ts.isTypeReferenceNode(location)) {
            symbol = this.checker.getSymbolAtLocation(location.typeName);
        }

        // ... then search for it by name in the location's source file
        if (!symbol) {
            const sourceFile = location.getSourceFile();
            sourceFile.forEachChild((node) => {
                if (ts.isVariableStatement(node)) {
                    for (const decl of node.declarationList.declarations) {
                        if (ts.isIdentifier(decl.name) && decl.name.text === context.typeName) {
                            symbol = this.checker.getSymbolAtLocation(decl.name);
                            return true;
                        }
                    }
                }
                return undefined;
            });
        }

        if (!symbol?.declarations?.[0]) {
            return undefined;
        }
        let declaration = symbol.declarations[0];
        // If the declaration is an import, follow it to the actual declaration
        if (ts.isImportSpecifier(declaration) || ts.isImportClause(declaration)) {
            const importedSymbol = this.checker.getAliasedSymbol(symbol);
            if (importedSymbol?.declarations?.[0]) {
                declaration = importedSymbol.declarations[0];
            }
        }
        // The type of a single-member enum is the type of its only member, so we end up at the member's
        // declaration. Use the enum itself in that case, but not for a member of a larger enum (`MyEnum.Value1`).
        if (ts.isEnumMember(declaration) && declaration.parent.members.length === 1) {
            declaration = declaration.parent;
        }

        if (ts.isEnumDeclaration(declaration)) {
            const members: Array<{ name: string; value: string | number }> = [];
            let lastNumericValue = -1;
            for (const enumMember of declaration.members) {
                const memberName = enumMember.name.getText();
                let memberValue: string | number;
                if (enumMember.initializer) {
                    if (ts.isStringLiteral(enumMember.initializer)) {
                        memberValue = enumMember.initializer.text;
                    } else if (ts.isNumericLiteral(enumMember.initializer)) {
                        memberValue = Number(enumMember.initializer.text);
                        lastNumericValue = memberValue;
                    } else {
                        throw new Error(
                            `Unsupported initializer for enum member ${memberName} in ${this.formatErrorContext(context)}. Must be a string or numeric literal.`,
                        );
                    }
                } else {
                    // No initializer `enum MyEnum { A, B, C }`
                    memberValue = lastNumericValue + 1;
                    lastNumericValue = memberValue;
                }

                const member: { name: string; value: string | number; description?: string } = {
                    name: memberName,
                    value: memberValue,
                };
                let memberDescription: string | undefined;
                const doc = enumMember as docNode;
                if (doc?.jsDoc && doc.jsDoc.length > 0) {
                    memberDescription = doc.jsDoc.map((d: typescript.JSDoc) => d.comment).join("\n");
                }
                if (memberDescription) {
                    member.description = memberDescription;
                }
                members.push(member);
            }

            if (members.length === 0) {
                return undefined;
            }

            const docNode = declaration as docNode;
            let enumDescription: string | undefined;
            if (docNode?.jsDoc && docNode.jsDoc.length > 0) {
                enumDescription = docNode.jsDoc.map((doc: typescript.JSDoc) => doc.comment).join("\n");
            }

            return { members, description: enumDescription };
        }

        if (ts.isVariableDeclaration(declaration)) {
            // `as const` object pattern:
            //   const MyEnum = { Value1: "Value1", Value2: "Value2" } as const;
            //   type MyEnum = typeof MyEnum[keyof typeof MyEnum];
            //
            // We loop over the object (the initializer), and build a reverse map from values to keys. Then we loop over the
            // elements of the union (the actual type is the union of the literal values) and fetch the matching object
            // keys.
            let initializer = declaration.initializer;
            // Unwrap `as const` expression
            if (initializer && ts.isAsExpression(initializer)) {
                initializer = initializer.expression;
            }

            if (initializer && ts.isObjectLiteralExpression(initializer)) {
                const valueToMember = new Map<string | number, { key: string; description?: string }>();

                for (const property of initializer.properties) {
                    if (ts.isPropertyAssignment(property) && ts.isIdentifier(property.name)) {
                        const memberName = property.name.text;
                        let memberValue: string | number | undefined;

                        if (ts.isStringLiteral(property.initializer)) {
                            memberValue = property.initializer.text;
                        } else if (ts.isNumericLiteral(property.initializer)) {
                            memberValue = Number(property.initializer.text);
                        } else {
                            throw new Error(
                                `Unsupported initializer for enum member ${memberName} in ${this.formatErrorContext(context)}. Must be a string or numeric literal.`,
                            );
                        }

                        // JSDoc for the object property
                        const propDocNode = property as docNode;
                        let enumDescription: string | undefined;
                        if (propDocNode?.jsDoc && propDocNode.jsDoc.length > 0) {
                            enumDescription = propDocNode.jsDoc.map((d: typescript.JSDoc) => d.comment).join("\n");
                        }

                        valueToMember.set(memberValue, { key: memberName, description: enumDescription });
                    }
                }

                const members: Array<{ name: string; value: string | number; description?: string }> = [];
                for (const t of getLiteralMemberTypes(type)) {
                    let literalValue: string | number | undefined;
                    if (t.isStringLiteral()) {
                        literalValue = (t as typescript.StringLiteralType).value;
                    } else if (t.isNumberLiteral()) {
                        literalValue = (t as typescript.NumberLiteralType).value;
                    }
                    if (literalValue !== undefined) {
                        const memberInfo = valueToMember.get(literalValue);
                        if (memberInfo) {
                            const member: { name: string; value: string | number; description?: string } = {
                                name: memberInfo.key,
                                value: literalValue,
                            };
                            if (memberInfo.description) {
                                member.description = memberInfo.description;
                            }
                            members.push(member);
                        }
                    }
                }

                if (members.length === 0) {
                    return undefined;
                }

                // JSDoc attached to the object itself
                const variableStatement = declaration.parent?.parent;
                let description: string | undefined;
                if (variableStatement && ts.isVariableStatement(variableStatement)) {
                    const docNode = variableStatement as docNode;
                    if (docNode?.jsDoc && docNode.jsDoc.length > 0) {
                        description = docNode.jsDoc.map((doc: typescript.JSDoc) => doc.comment).join("\n");
                    }
                }

                return { members, description };
            }
        }

        return undefined;
    }

    unwrapTypeReference(
        context: {
            component: string;
            property: string;
            inputOutput: InputOutput;
            typeName?: string;
            isPartial?: boolean;
            isRequired?: boolean;
        },
        type: typescript.Type,
    ): typescript.Type {
        let typeArguments = (type as typescript.TypeReference).typeArguments;
        if (!typeArguments) {
            typeArguments = (type as typescript.TypeReference).aliasTypeArguments;
        }
        if (!typeArguments || typeArguments.length !== 1) {
            throw new Error(
                `Expected exactly one type argument in '${this.checker.typeToString(type)}': ${this.formatErrorContext(context)} has ${typeArguments?.length || 0} type arguments`,
            );
        }
        const innerType = typeArguments[0];
        return innerType;
    }

    private formatErrorContext(context: {
        component: string;
        property?: string;
        inputOutput?: InputOutput;
        typeName?: string;
        isPartial?: boolean;
        isRequired?: boolean;
    }): string {
        const parts: string[] = [];
        parts.push(`component '${context.component}'`);

        if (context.property) {
            let propType = "property";
            if (context.inputOutput !== undefined) {
                if (context.inputOutput === InputOutput.Input) {
                    propType = "input";
                } else if (context.inputOutput === InputOutput.Output) {
                    propType = "output";
                }
            }
            parts.push(propType);

            let propName = context.property;
            if (context.typeName) {
                propName = `${context.typeName}.${propName}`;
            }
            parts.push(`'${propName}'`);
        }

        return parts.join(" ");
    }

    /**
     * Gets the Pulumi resource type information for a resource reference.
     * A strong assumption is that the referenced resource class is in a package installed to node_modules
     * and contains a standard Pulumi-generated SDK compiled into JavaScript. To find the resource type token,
     * the function will attempt to find the JavaScript module file that contains the resource class, and then
     * extract the type from the __pulumiType property of the resource class. To find the package version,
     * the function will attempt to read the package.json file in the root directory of the referenced package.
     * @returns Object containing packageName, packageVersion, and pulumiType token
     * @throws Error if the resource type cannot be determined with detailed context information
     */
    private getResourceType(
        context: {
            component: string;
            property: string;
            inputOutput: InputOutput;
            typeName?: string;
            isPartial?: boolean;
            isRequired?: boolean;
        },
        type: typescript.Type,
    ): {
        pulumiType: string;
        dependency: Dependency;
    } {
        const symbol = type.getSymbol();
        if (!symbol) {
            throw new Error(
                `Cannot determine resource type: source (symbol) not found for type '${this.checker.typeToString(type)}' for ${this.formatErrorContext(context)}`,
            );
        }

        // Try to find the declaration of the class
        const declaration = symbol.declarations?.[0];
        if (!declaration) {
            throw new Error(
                `Cannot determine resource type: source (declaration) not found for symbol '${symbol.name}' for ${this.formatErrorContext(context)}`,
            );
        }

        // Find its declaration source file.
        const sourceFile = declaration.getSourceFile();
        if (!sourceFile) {
            throw new Error(
                `Cannot determine resource type: source file not found for declaration of '${symbol.name}' for ${this.formatErrorContext(context)}`,
            );
        }

        // Find the actual implementation file - use the TypeScript file directly if it's not a .d.ts file
        let implPath = sourceFile.fileName;
        if (implPath.endsWith(".d.ts")) {
            // For declaration files, look for the corresponding .js file
            implPath = implPath.replace(/\.d\.ts$/, ".js");
        }

        if (!ts.sys.fileExists(implPath)) {
            throw new Error(
                `Cannot determine resource type: source file not found at '${implPath}' for '${symbol.name}' for ${this.formatErrorContext(context)}`,
            );
        }

        // Load the module.
        const module = require(implPath);
        if (!module) {
            throw new Error(`Failed to load module from '${implPath}' for ${this.formatErrorContext(context)}`);
        }

        // Find the resource class.
        const resourceClass = module[symbol.name];
        if (!resourceClass) {
            throw new Error(
                `Resource class '${symbol.name}' not found in module '${implPath}' for ${this.formatErrorContext(context)}`,
            );
        }

        // Find the __pulumiType property.
        const pulumiType = resourceClass.__pulumiType;
        if (!pulumiType) {
            throw new Error(
                `Could not determine __pulumiType for resource class '${symbol.name}' in '${implPath}' for ${this.formatErrorContext(context)}`,
            );
        }

        // Extract the package name and pulumi type from the __pulumiType property.
        const packageName = pulumiType.split(":")[0];

        // Extract package name from the path. There might be multiple levels of
        // `node_modules`, we want the right most one.
        // The optional non-capturing group `(?:.*\/node_modules\/)?` will
        // greedily match anything until `node_modules`, leaving anything after
        // that for us to grab.
        const packageMatch = implPath.match(/node_modules\/(?:.*\/node_modules\/)?((@[^/]+\/)?[^/]+)/);
        if (!packageMatch || packageMatch.length < 2) {
            throw new Error(
                `Cannot determine resource type: package name not found for '${symbol.name}' for ${this.formatErrorContext(context)}`,
            );
        }

        const npmPackageName = packageMatch[1];
        // We only support @pulumi/foo packages for resource references for now, so that we know exactly how to build the list
        // of dependencies based on a package name.
        if (!npmPackageName.startsWith("@pulumi/")) {
            throw new Error(
                `Cannot determine resource type: only @pulumi packages are supported for resource references '${symbol.name}' for ${this.formatErrorContext(context)}. Found ${npmPackageName}`,
            );
        }

        // Find package.json to get the version
        const packageJsonPath = path.resolve(
            implPath.substring(0, implPath.indexOf(npmPackageName) + npmPackageName.length),
            "package.json",
        );

        if (!ts.sys.fileExists(packageJsonPath)) {
            throw new Error(
                `Cannot determine resource type: package.json not found for '${symbol.name}' for ${this.formatErrorContext(context)}`,
            );
        }

        const packageJson = JSON.parse(ts.sys.readFile(packageJsonPath)!);
        let packageJsonVersion = packageJson.version;
        if (packageJsonVersion.startsWith("v")) {
            packageJsonVersion = packageJsonVersion.slice(1);
        }
        const dependency: Dependency = {
            // Older SDKs don't write the version to the `pulumi` section, fall
            // back to `version` from the package.json.
            version: packageJson.pulumi.version || packageJsonVersion,
            name: packageJson.pulumi.name,
        };
        if (packageJson.pulumi.server) {
            dependency.downloadURL = packageJson.pulumi.server;
        }
        if (packageJson.pulumi.parameterization) {
            dependency.parameterization = packageJson.pulumi.parameterization;
        }

        return {
            dependency,
            pulumiType,
        };
    }
}

function isOptional(symbol: typescript.Symbol): boolean {
    return (symbol.flags & ts.SymbolFlags.Optional) === ts.SymbolFlags.Optional;
}

function getOptionalType(type: typescript.Type): typescript.Type | undefined {
    if (!(type.flags & ts.TypeFlags.Union)) {
        return undefined;
    }

    const unionType = type as typescript.UnionType;
    // We only support union types with two types, one of which must be undefined
    if (!unionType.types || unionType.types.length !== 2) {
        return undefined;
    }

    // Check if one of the types in the union is undefined
    const undefinedType = unionType.types.find((t) => t.flags & ts.TypeFlags.Undefined || t.flags & ts.TypeFlags.Void); // Also check for void in some cases
    if (!undefinedType) {
        return undefined;
    }

    const nonUndefinedType = unionType.types.find(
        (t) => !(t.flags & ts.TypeFlags.Undefined || t.flags & ts.TypeFlags.Void),
    );
    return nonUndefinedType;
}

// Checks if a type is a union of true | false | undefined, which represents an optional boolean.
function isBooleanOptionalType(type: typescript.Type, checker: typescript.TypeChecker): boolean {
    if (!(type.flags & ts.TypeFlags.Union)) {
        return false;
    }

    const unionType = type as typescript.UnionType;
    // We need exactly 3 types in the union
    if (!unionType.types || unionType.types.length !== 3) {
        return false;
    }

    // Check if types are true, false, and undefined
    let hasTrue = false;
    let hasFalse = false;
    let hasUndefined = false;

    for (const t of unionType.types) {
        if (t.flags & ts.TypeFlags.Undefined) {
            hasUndefined = true;
        } else if (t.flags & ts.TypeFlags.BooleanLiteral) {
            // Check if this is true or false literal
            if (checker.typeToString(t) === "true") {
                hasTrue = true;
            } else if (checker.typeToString(t) === "false") {
                hasFalse = true;
            }
        }
    }

    return hasTrue && hasFalse && hasUndefined;
}

function isInterface(symbol: typescript.Symbol): boolean {
    return (symbol.flags & ts.SymbolFlags.Interface) === ts.SymbolFlags.Interface;
}

function isPropertyDeclaration(symbol: typescript.Symbol): boolean {
    return (symbol.flags & ts.SymbolFlags.Property) === ts.SymbolFlags.Property;
}

function isNumber(type: typescript.Type): boolean {
    return (type.flags & ts.TypeFlags.Number) === ts.TypeFlags.Number;
}

function isString(type: typescript.Type): boolean {
    return (type.flags & ts.TypeFlags.String) === ts.TypeFlags.String;
}

function isBoolean(type: typescript.Type): boolean {
    return (type.flags & ts.TypeFlags.Boolean) === ts.TypeFlags.Boolean;
}

function isAny(type: typescript.Type): boolean {
    return (type.flags & ts.TypeFlags.Any) === ts.TypeFlags.Any;
}

function getSimplePropertyType(type: typescript.Type): PropertyType | undefined {
    if (isNumber(type)) {
        return "number";
    } else if (isString(type)) {
        return "string";
    } else if (isBoolean(type)) {
        return "boolean";
    }
    return undefined;
}

function getMapType(type: typescript.Type, checker: typescript.TypeChecker): typescript.Type | undefined {
    const indexInfo = checker.getIndexInfoOfType(type, ts.IndexKind.String);
    if (!indexInfo) {
        return undefined;
    }
    return indexInfo.type;
}

function getArrayType(type: typescript.Type): typescript.Type | undefined {
    const isArray =
        (type.flags & ts.TypeFlags.Object) === ts.TypeFlags.Object && type.getSymbol()?.escapedName === "Array";
    if (!isArray) {
        return undefined;
    }
    const typeArguments = (type as typescript.TypeReference).typeArguments;
    if (!typeArguments || typeArguments.length !== 1) {
        return undefined;
    }

    return typeArguments[0];
}

function getPartialInnerType(type: typescript.Type): typescript.Type | undefined {
    if (!type.aliasSymbol || type.aliasSymbol.escapedName !== "Partial") {
        return undefined;
    }
    const typeArguments = (type as typescript.TypeReference).aliasTypeArguments;
    if (!typeArguments || typeArguments.length !== 1) {
        return undefined;
    }
    return typeArguments[0];
}

function getRequiredInnerType(type: typescript.Type): typescript.Type | undefined {
    if (!type.aliasSymbol || type.aliasSymbol.escapedName !== "Required") {
        return undefined;
    }
    const typeArguments = (type as typescript.TypeReference).aliasTypeArguments;
    if (!typeArguments || typeArguments.length !== 1) {
        return undefined;
    }
    return typeArguments[0];
}

function isPromise(type: typescript.Type): boolean {
    if (!(type.flags & ts.TypeFlags.Object)) {
        return false;
    }
    const symbol = (type as typescript.ObjectType).symbol;
    if (!symbol) {
        return false;
    }
    return symbol.name === "Promise";
}

function isOutput(type: typescript.Type): boolean {
    // In sdk/nodejs/output.ts we define Output as:
    //
    //   export type Output<T> = OutputInstance<T> & Lifted<T>;
    //
    // Depending on T, we might have an OutputInstance<T> because Lifted<T>
    // does not add anything to the resulting type, or we get the
    // intersection. In the latter case, we want to find the
    // OutputInstance<T> within the intersection.
    if (type.isIntersection()) {
        for (const t of type.types) {
            if (isOutput(t)) {
                return true;
            }
        }
    }
    let symbol = type.getSymbol();
    if (!symbol) {
        symbol = type.aliasSymbol;
    }
    const matchesName = symbol?.escapedName === "OutputInstance" || symbol?.escapedName === "Output";
    const sourceFile = symbol?.declarations?.[0].getSourceFile();
    const matchesSourceFile =
        sourceFile?.fileName.endsWith("output.ts") || sourceFile?.fileName.endsWith("output.d.ts");
    return !!matchesName && !!matchesSourceFile;
}

function isAsset(type: typescript.Type): boolean {
    const symbol = type.getSymbol();
    const matchesName = symbol?.escapedName === "Asset";
    const sourceFile = symbol?.declarations?.[0].getSourceFile();
    const matchesSourceFile = sourceFile?.fileName.endsWith("asset.ts") || sourceFile?.fileName.endsWith("asset.d.ts");
    return !!matchesName && !!matchesSourceFile;
}

function isArchive(type: typescript.Type): boolean {
    const symbol = type.getSymbol();
    const matchesName = symbol?.escapedName === "Archive";
    const sourceFile = symbol?.declarations?.[0].getSourceFile();
    const matchesSourceFile =
        sourceFile?.fileName.endsWith("archive.ts") || sourceFile?.fileName.endsWith("archive.d.ts");
    return !!matchesName && !!matchesSourceFile;
}

function unwrapOutputIntersection(type: typescript.Type): typescript.Type {
    // Output<T> is an intersection type `OutputInstance<T> & Lifted<T>`, and
    // we want to find the `OutputInstance<T>` within the intersection for
    // further analysis.
    // Depending on `T`, TypeScript sometimes infers Output<T> directly as
    // `OutputInstance<T>`, dropping the `Lifted<T>` part.
    if (type.isIntersection()) {
        for (const t of type.types) {
            if (isOutput(t)) {
                return t;
            }
        }
    }
    return type;
}

/**
 * Returns the members of a union type, or the type itself for a non-union (a single-member enum or `as const`
 * object is a lone literal type).
 */
function getLiteralMemberTypes(type: typescript.Type): typescript.Type[] {
    return type.isUnion() ? type.types : [type];
}

/**
 * An input type is a union of Output<T>, Promise<T>, and T.
 */
function getInputInnerType(type: typescript.Type): typescript.Type | undefined {
    if (!type.isUnion()) {
        return undefined;
    }
    let hasOutput = false;
    let hasPromise = false;
    let hasOther = false;
    let promiseType: typescript.Type | undefined;
    for (const t of type.types) {
        if (isOutput(t)) {
            hasOutput = true;
        } else if (isPromise(t)) {
            hasPromise = true;
            promiseType = t;
        } else {
            hasOther = true;
        }
    }
    return hasOutput && hasPromise && hasOther ? promiseType : undefined;
}

function isResourceReference(type: typescript.Type, checker: typescript.TypeChecker): boolean {
    if (!type.isClass()) {
        return false;
    }
    return checker.getBaseTypes(type as typescript.InterfaceType).some((baseType) => {
        const symbol = baseType.getSymbol();
        const matchesName =
            symbol?.escapedName === "CustomResource" ||
            symbol?.escapedName === "ComponentResource" ||
            symbol?.escapedName === "Resource";

        const sourceFile = symbol?.declarations?.[0].getSourceFile();
        const matchesSourceFile =
            sourceFile?.fileName.endsWith("resource.ts") || sourceFile?.fileName.endsWith("resource.d.ts");
        return (matchesName && matchesSourceFile) || isResourceReference(baseType, checker);
    });
}

function symbolTableToSymbols(table: typescript.SymbolTable): typescript.Symbol[] {
    const symbols: typescript.Symbol[] = [];
    table.forEach((symbol) => {
        symbols.push(symbol);
    });
    return symbols;
}
