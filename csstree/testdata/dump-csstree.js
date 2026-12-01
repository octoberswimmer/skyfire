#!/usr/bin/env node
// Prints the tree that @eslint/css gives ESLint rules for each input file,
// as JSON, so the Go output of the csstree package can be compared with it.
//
// Usage:
//
//	CSSTREE_NODE_MODULES=/path/to/node_modules node dump-csstree.js \
//		[--out DIR] [--root DIR] [--list FILE] file...
//	CSSTREE_NODE_MODULES=/path/to/node_modules node dump-csstree.js --values FILE
//	CSSTREE_NODE_MODULES=/path/to/node_modules node dump-csstree.js --preludes file
//
// CSSTREE_NODE_MODULES (or --modules DIR) names a node_modules directory
// that contains @eslint/css and @eslint/css-tree, such as the node_modules of
// @salesforce/plugin-code-analyzer. The reference versions are @eslint/css
// 0.9.0 with @eslint/css-tree 3.6.9.
//
// Files are parsed as @eslint/css's CSSLanguage parses them with Salesforce
// Code Analyzer's language options ({tolerant: true}), after a byte order
// mark is removed, as ESLint does. The output is {"ast": <StyleSheet>,
// "comments": [...]} or {"error": {"message": ...}}; loc.source is left out.
//
// With --values FILE, FILE holds a JSON array of strings, each parsed with
// CSSTree's parse(text, {context: "value", positions: true}) as the SLDS
// rules call it, and the output is a JSON array of {"ast": <Value>,
// "generated": [...]} or {"error": {"message", "offset", "line", "column"}},
// where "generated" holds CSSTree's generate() of the Value and of each
// Function node in walk order.
//
// With --preludes, the file is parsed as above and the output is a JSON
// array of {"type", "offset", "generated"} for each node of each at-rule
// prelude in walk order: its type, the offset of its start (null for a
// node without a location) and CSSTree's generate() of it.
"use strict";

const fs = require("fs");
const path = require("path");

const args = process.argv.slice(2);
let modules = process.env.CSSTREE_NODE_MODULES || "";
let out = "";
let root = ".";
let values = "";
let preludes = false;
const files = [];
for (let i = 0; i < args.length; i++) {
	switch (args[i]) {
		case "--modules":
			modules = args[++i];
			break;
		case "--out":
			out = args[++i];
			break;
		case "--root":
			root = args[++i];
			break;
		case "--values":
			values = args[++i];
			break;
		case "--preludes":
			preludes = true;
			break;
		case "--list":
			for (const line of fs.readFileSync(args[++i], "utf8").split("\n")) {
				if (line.trim() !== "") {
					files.push(line.trim());
				}
			}
			break;
		default:
			files.push(args[i]);
	}
}
if (!modules) {
	console.error("set CSSTREE_NODE_MODULES or --modules");
	process.exit(2);
}
const { CSSLanguage } = require(path.join(path.resolve(modules), "@eslint/css"));
const csstree = require(path.join(path.resolve(modules), "@eslint/css-tree"));

function withoutSource(key, value) {
	if (key === "source" && typeof value === "string") {
		return undefined;
	}
	return value;
}

function dump(file) {
	const text = fs.readFileSync(file, "utf8").replace(/^\uFEFF/, "");
	const language = new CSSLanguage();
	const result = language.parse({ body: text, path: file }, { languageOptions: { tolerant: true } });
	if (!result.ok) {
		return JSON.stringify({ error: { message: result.errors.map(String).join("\n") } });
	}
	return JSON.stringify({ ast: result.ast, comments: result.comments }, withoutSource);
}

function generatePreludes(file) {
	const text = fs.readFileSync(file, "utf8").replace(/^\uFEFF/, "");
	const language = new CSSLanguage();
	const result = language.parse({ body: text, path: file }, { languageOptions: { tolerant: true } });
	const generated = [];
	csstree.walk(result.ast, {
		visit: "Atrule",
		enter(atrule) {
			if (atrule.prelude === null) {
				return;
			}
			csstree.walk(atrule.prelude, node => {
				generated.push({ type: node.type, offset: node.loc ? node.loc.start.offset : null, generated: csstree.generate(node) });
			});
		},
	});
	return JSON.stringify(generated, null, "\t");
}

if (preludes) {
	if (files.length !== 1) {
		console.error("give one file with --preludes");
		process.exit(2);
	}
	process.stdout.write(generatePreludes(files[0]) + "\n");
} else if (values) {
	const result = JSON.parse(fs.readFileSync(values, "utf8")).map(text => {
		try {
			const tree = csstree.parse(text, { context: "value", positions: true });
			const generated = [csstree.generate(tree)];
			csstree.walk(tree, node => {
				if (node.type === "Function") {
					generated.push(csstree.generate(node));
				}
			});
			return { ast: csstree.toPlainObject(tree), generated };
		} catch (e) {
			return { error: { message: e.message, offset: e.offset, line: e.line, column: e.column } };
		}
	});
	process.stdout.write(JSON.stringify(result, withoutSource) + "\n");
} else if (!out) {
	if (files.length !== 1) {
		console.error("give one file, or --out");
		process.exit(2);
	}
	process.stdout.write(dump(files[0]) + "\n");
} else {
	for (const file of files) {
		const target = path.join(out, path.relative(root, path.resolve(file)) + ".json");
		fs.mkdirSync(path.dirname(target), { recursive: true });
		fs.writeFileSync(target, dump(file) + "\n");
	}
}
