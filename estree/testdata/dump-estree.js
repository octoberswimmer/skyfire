#!/usr/bin/env node
// Prints the ESTree that espree, @typescript-eslint/typescript-estree or
// @babel/eslint-parser produces for each input file, as JSON, so the Go
// output of the estree package can be compared with it.
//
// Usage:
//
//	ESTREE_NODE_MODULES=/path/to/node_modules node dump-estree.js \
//		[--parser espree|typescript-estree|babel|auto] [--jsx] \
//		[--source-type module|script|commonjs] [--script] \
//		[--out DIR] [--root DIR] file...
//
// ESTREE_NODE_MODULES (or --modules DIR) names a node_modules directory that
// contains espree and @typescript-eslint/typescript-estree. For --parser
// babel it must contain @salesforce/eslint-config-lwc and
// @babel/preset-react, as the node_modules of
// @salesforce/plugin-code-analyzer does.
//
// --parser babel calls @babel/eslint-parser's parseForESLint with the
// options that Salesforce Code Analyzer's ESLint engine uses for .js, .jsx,
// .mjs and .cjs files when its JavaScript and LWC base configs are enabled
// (the default): the parser and parserOptions from
// @salesforce/eslint-config-lwc, with sourceType undefined, Babel's
// configFile turned off and @babel/preset-react added, merged with the
// options ESLint 9 adds. As ESLint does, a byte order mark is removed and a
// #! line is turned into a // comment first. --jsx and --script have no
// effect in this mode. The output keeps Babel's start and end offsets,
// which the compare tool ignores as it does espree's; Babel's
// loc.start.index and loc.end.index are not enumerable and are not written.
//
// --source-type (default module) is passed to espree. typescript-estree is
// called the way @typescript-eslint/parser calls it: a source type other than
// module or script becomes script, it is passed as the sourceType option,
// and the Program's sourceType is set to it after parsing. --script is
// --source-type script.
//
// With --out, the JSON for each input file is written to DIR/<path>.json,
// where <path> is the input path relative to --root (default: the current
// directory). Without --out, the JSON for a single input file is written to
// standard output.
//
// --parser auto (the default) uses typescript-estree for .ts, .tsx, .mts and
// .cts files and espree for other files. When espree fails on a JavaScript
// file, auto mode parses the file again with typescript-estree and records
// "parser": "typescript-estree" in the output; this covers JavaScript that
// uses decorators, which espree does not support. Before that, a JavaScript
// file that espree cannot parse as a module is parsed as a script.
//
// The output object has the fields "parser", "ast" (the Program, without
// "parent" properties) or "error" ({message, line, column, index}).
// Values that JSON cannot represent are converted: a RegExp literal value
// becomes null and a BigInt literal value becomes its decimal string.

"use strict";

const fs = require("fs");
const path = require("path");

const args = process.argv.slice(2);
let modulesDir = process.env.ESTREE_NODE_MODULES || "";
let parserName = "auto";
let jsx = false;
let sourceType = "module";
let outDir = "";
let rootDir = process.cwd();
const files = [];

for (let i = 0; i < args.length; i++) {
	const a = args[i];
	switch (a) {
		case "--modules":
			modulesDir = args[++i];
			break;
		case "--parser":
			parserName = args[++i];
			break;
		case "--jsx":
			jsx = true;
			break;
		case "--script":
			sourceType = "script";
			break;
		case "--source-type":
			sourceType = args[++i];
			break;
		case "--out":
			outDir = args[++i];
			break;
		case "--root":
			rootDir = args[++i];
			break;
		default:
			files.push(a);
	}
}

if (!modulesDir) {
	console.error("set ESTREE_NODE_MODULES or pass --modules DIR");
	process.exit(2);
}

// Resolve packages the way a module in the directory that contains
// node_modules would, so that package "exports" maps are honored.
const requireFromModules = require("module").createRequire(path.join(path.resolve(modulesDir), "..", "resolve.js"));
const espree = parserName === "babel" ? null : requireFromModules("espree");
// The copy of typescript-estree that @typescript-eslint/parser loads, which
// may be another version than the one at the top of node_modules
const tsestree = parserName === "babel" ? null : require("module").createRequire(requireFromModules.resolve("@typescript-eslint/parser/package.json"))("@typescript-eslint/typescript-estree");

let babelParser = null;
let babelParserOptions = null;
if (parserName === "babel") {
	// Load the parser and options from @salesforce/eslint-config-lwc the way
	// code-analyzer-eslint-engine's base-config.ts does
	// (createJavascriptPlusLwcConfigArray).
	const lwcRequire = require("module").createRequire(requireFromModules.resolve("@salesforce/eslint-config-lwc/package.json"));
	const lwcLanguageOptions = lwcRequire("./lib/defaults");
	babelParser = lwcLanguageOptions.parser;
	const original = lwcLanguageOptions.parserOptions;
	const originalBabel = original.babelOptions || {};
	babelParserOptions = {
		...original,
		sourceType: undefined,
		babelOptions: {
			...originalBabel,
			configFile: false,
			presets: [...(originalBabel.presets || []), requireFromModules.resolve("@babel/preset-react")],
		},
	};
}

// ESLint 9 (lib/languages/js/index.js) replaces a #! line with a // comment
// and calls the parser with these options.
const shebangPattern = /^#!([^\r\n]+)/u;

function parseBabel(code, file) {
	// ESLint removes a byte order mark before parsing
	const text = code.replace(/^\uFEFF/u, "").replace(shebangPattern, (match, captured) => `//${captured}`);
	// ESLint passes its normalized ecmaVersion; @babel/eslint-parser uses it
	// only for scope analysis, so its value does not change the AST
	const options = Object.assign({ ecmaVersion: 2026, sourceType: "module" }, babelParserOptions, {
		loc: true,
		range: true,
		raw: true,
		tokens: true,
		comment: true,
		eslintVisitorKeys: true,
		eslintScopeManager: true,
		filePath: path.resolve(file),
	});
	return babelParser.parseForESLint(text, options).ast;
}

function isTypeScriptFile(file) {
	return /\.(ts|tsx|mts|cts)$/.test(file);
}

function parseEspree(code, type) {
	return espree.parse(code, {
		ecmaVersion: "latest",
		sourceType: type || sourceType,
		range: true,
		loc: true,
		tokens: true,
		comment: true,
		ecmaFeatures: { jsx, globalReturn: false },
	});
}

function parseTSESTree(code, file) {
	// @typescript-eslint/parser (parser.ts, parseForESLint)
	const tsSourceType = sourceType === "module" || sourceType === "script" ? sourceType : "script";
	const ast = tsestree.parse(code, {
		range: true,
		loc: true,
		tokens: true,
		comment: true,
		jsx: jsx || /\.(tsx|jsx)$/.test(file),
		filePath: file,
		errorOnUnknownASTType: false,
		sourceType: tsSourceType,
	});
	ast.sourceType = tsSourceType;
	return ast;
}

function clean(value) {
	if (value === null || typeof value !== "object") {
		if (typeof value === "bigint") {
			return value.toString();
		}
		return value;
	}
	if (value instanceof RegExp) {
		return null;
	}
	if (Array.isArray(value)) {
		return value.map(clean);
	}
	const out = {};
	for (const key of Object.keys(value)) {
		if (key === "parent") {
			continue;
		}
		const v = value[key];
		if (v === undefined || typeof v === "function") {
			continue;
		}
		out[key] = clean(v);
	}
	return out;
}

function errorInfo(err) {
	return {
		message: err.message,
		line: err.lineNumber !== undefined ? err.lineNumber : err.location ? err.location.start.line : null,
		column: err.column !== undefined ? err.column : err.location ? err.location.start.column : null,
		// espree sets index, typescript-estree location.start.offset and
		// Babel pos, each a UTF-16 offset
		index: err.index !== undefined ? err.index : err.location ? err.location.start.offset : err.pos !== undefined ? err.pos : null,
	};
}

function dump(file) {
	const code = fs.readFileSync(file, "utf8");
	if (parserName === "babel") {
		try {
			return { parser: "babel", ast: clean(parseBabel(code, file)) };
		} catch (err) {
			return { parser: "babel", error: errorInfo(err) };
		}
	}
	const useTS = parserName === "typescript-estree" || (parserName === "auto" && isTypeScriptFile(file));
	if (useTS) {
		try {
			return { parser: "typescript-estree", ast: clean(parseTSESTree(code, file)) };
		} catch (err) {
			return { parser: "typescript-estree", error: errorInfo(err) };
		}
	}
	try {
		return { parser: "espree", ast: clean(parseEspree(code)) };
	} catch (err) {
		if (parserName !== "auto") {
			return { parser: "espree", error: errorInfo(err) };
		}
		if (sourceType === "module") {
			try {
				return { parser: "espree", ast: clean(parseEspree(code, "script")), moduleError: errorInfo(err) };
			} catch (err2) {
				// fall through to typescript-estree
			}
		}
		try {
			return { parser: "typescript-estree", ast: clean(parseTSESTree(code, file)), espreeError: errorInfo(err) };
		} catch (err3) {
			return { parser: "espree", error: errorInfo(err) };
		}
	}
}

if (!outDir) {
	if (files.length !== 1) {
		console.error("without --out, pass exactly one file");
		process.exit(2);
	}
	process.stdout.write(JSON.stringify(dump(files[0]), null, "\t") + "\n");
} else {
	for (const file of files) {
		const rel = path.relative(rootDir, path.resolve(file));
		const target = path.join(outDir, rel + ".json");
		fs.mkdirSync(path.dirname(target), { recursive: true });
		fs.writeFileSync(target, JSON.stringify(dump(file)) + "\n");
	}
}
