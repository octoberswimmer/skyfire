package estree_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/octoberswimmer/skyfire/estree"
	"github.com/octoberswimmer/skyfire/estree/ast"
)

// The files in testdata/reference were written by testdata/dump-estree.js
// with "--jsx" from the files in testdata/samples, with "--source-type
// commonjs" for commonjs.cjs and "--source-type script" for ts-script.ts.
// Regenerate them with:
//
//	ESTREE_NODE_MODULES=/path/to/node_modules node estree/testdata/dump-estree.js \
//		--jsx --out estree/testdata/reference --root estree/testdata/samples estree/testdata/samples/*
//
// followed by the same command with the source type option for those two
// files. The test parses each sample with the reference's sourceType.
func TestParse_matches_reference_parsers_for_samples(t *testing.T) {
	samples, err := filepath.Glob(filepath.Join("testdata", "samples", "*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(samples) == 0 {
		t.Fatal("no samples")
	}
	for _, sample := range samples {
		name := filepath.Base(sample)
		t.Run(name, func(t *testing.T) {
			source, err := os.ReadFile(sample)
			if err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(filepath.Join("testdata", "reference", name+".json"))
			if err != nil {
				t.Fatal(err)
			}
			var ref struct {
				Parser string          `json:"parser"`
				AST    json.RawMessage `json:"ast"`
			}
			if err := json.Unmarshal(data, &ref); err != nil {
				t.Fatal(err)
			}
			var head struct {
				SourceType string `json:"sourceType"`
			}
			if err := json.Unmarshal(ref.AST, &head); err != nil {
				t.Fatal(err)
			}
			ext := filepath.Ext(name)
			opts := estree.Options{
				TypeScript: ext == ".ts" || ext == ".tsx",
				JSX:        ext != ".ts",
				SourceType: head.SourceType,
				Flavor:     estree.FlavorESTree,
			}
			if ref.Parser == "typescript-estree" {
				opts.Flavor = estree.FlavorTSESTree
			}
			program, err := estree.Parse(string(source), opts)
			if err != nil {
				t.Fatal(err)
			}
			got, err := estree.MarshalJSON(program, opts.Flavor)
			if err != nil {
				t.Fatal(err)
			}
			var want, have any
			if err := json.Unmarshal(ref.AST, &want); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(got, &have); err != nil {
				t.Fatal(err)
			}
			if path, w, h, ok := firstDifference("", stripOffsets(want), have); !ok {
				t.Errorf("%s: want %s, got %s", path, short(w), short(h))
			}
		})
	}
}

// The files in testdata/reference-babel were written by
// testdata/dump-estree.js with "--parser babel" from the JavaScript files in
// testdata/samples and testdata/babel-samples. ESTREE_NODE_MODULES must be the
// node_modules directory of @salesforce/plugin-code-analyzer. Regenerate
// them with:
//
//	node estree/testdata/dump-estree.js --parser babel --out estree/testdata/reference-babel \
//		--root estree/testdata/samples estree/testdata/samples/*.js estree/testdata/samples/*.jsx
//	node estree/testdata/dump-estree.js --parser babel --out estree/testdata/reference-babel \
//		--root estree/testdata/babel-samples estree/testdata/babel-samples/*
func TestParse_matches_babel_eslint_parser_for_samples(t *testing.T) {
	var samples []string
	for _, pattern := range []string{"samples/*.js", "samples/*.jsx", "babel-samples/*"} {
		matches, err := filepath.Glob(filepath.Join("testdata", pattern))
		if err != nil {
			t.Fatal(err)
		}
		samples = append(samples, matches...)
	}
	if len(samples) == 0 {
		t.Fatal("no samples")
	}
	for _, sample := range samples {
		name := filepath.Base(sample)
		t.Run(name, func(t *testing.T) {
			source, err := os.ReadFile(sample)
			if err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(filepath.Join("testdata", "reference-babel", name+".json"))
			if err != nil {
				t.Fatal(err)
			}
			var ref struct {
				AST json.RawMessage `json:"ast"`
			}
			if err := json.Unmarshal(data, &ref); err != nil {
				t.Fatal(err)
			}
			opts := estree.Options{JSX: true, Flavor: estree.FlavorBabel}
			program, err := estree.Parse(string(source), opts)
			if err != nil {
				t.Fatal(err)
			}
			got, err := estree.MarshalJSON(program, opts.Flavor)
			if err != nil {
				t.Fatal(err)
			}
			var want, have any
			if err := json.Unmarshal(ref.AST, &want); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(got, &have); err != nil {
				t.Fatal(err)
			}
			if path, w, h, ok := firstDifference("", stripOffsets(want), have); !ok {
				t.Errorf("%s: want %s, got %s", path, short(w), short(h))
			}
		})
	}
}

func TestParse_babel_flavor_accepts_and_rejects_what_code_analyzers_babel_options_do(t *testing.T) {
	tests := []struct {
		name   string
		source string
		ok     bool
	}{
		{name: "decorators after export", source: "export @dec class A {}", ok: true},
		{name: "decorators after export default", source: "export default @dec class {}", ok: true},
		{name: "decorators before export", source: "@dec export class A {}"},
		{name: "decorators before export default", source: "@dec export default class {}"},
		{name: "parameter decorators", source: "class A { m(@dec x) {} }"},
		{name: "auto accessors", source: "class A { accessor x = 1; }"},
		{name: "import assertions", source: `import x from "./a.json" assert { type: "json" };`},
		{name: "import attributes", source: `import x from "./a.json" with { type: "json" };`, ok: true},
		{name: "deferred import", source: `import defer * as x from "y";`},
		{name: "source phase import", source: `import source x from "y";`},
		{name: "dynamic source phase import", source: `import.source("y");`},
		{name: "HTML comments in a module", source: "<!-- x\nfoo();"},
		{name: "JSX in a .js file", source: "const a = <div>hi</div>;", ok: true},
		{name: "super outside a method", source: "function f() { return super.x; }", ok: true},
		{name: "return outside a function", source: "return;", ok: true},
		{name: "top-level await", source: "await foo();", ok: true},
		{name: "class fields and private names", source: "class A { x = 1; static #y; m() { return #y in this; } }", ok: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := estree.Parse(tt.source, estree.Options{JSX: true, Flavor: estree.FlavorBabel})
			if tt.ok && err != nil {
				t.Errorf("want no error, got %v", err)
			}
			if !tt.ok && err == nil {
				t.Error("want an error")
			}
		})
	}
}

// The expectations follow espree with sourceType module and script and
// @babel/eslint-parser with Code Analyzer's options.
func TestParse_reports_early_errors_by_flavor_and_source_type(t *testing.T) {
	tests := []struct {
		name     string
		source   string
		okModule bool
		okScript bool
		okBabel  bool
	}{
		// Strict mode code: modules, "use strict" directives and classes
		{name: "with in sloppy code", source: "with (a) {}", okScript: true},
		{name: "with under a program directive", source: "'use strict'; with (a) {}"},
		{name: "with in a strict function", source: "function f() { \"use strict\"; with (a) {} }"},
		{name: "with after a strict function", source: "function f() { \"use strict\"; } with (a) {}", okScript: true},
		{name: "with in a class method", source: "class A { m() { with (a) {} } }"},
		{name: "with in a function that encloses a strict function", source: "with (a) { function f() { \"use strict\"; } }", okScript: true},
		{name: "escaped use strict is not a directive", source: "\"use\\x20strict\"; with (a) {}", okScript: true},
		{name: "parenthesized use strict is not a directive", source: "(\"use strict\"); with (a) {}", okScript: true},
		{name: "use strict after a statement is not a directive", source: "x; \"use strict\"; with (a) {}", okScript: true},
		{name: "legacy octal literal", source: "0123;", okScript: true},
		{name: "decimal literal with a leading zero", source: "09.5;", okScript: true},
		{name: "legacy octal literal in a strict function", source: "\"use strict\"; x = function () { 010 };"},
		{name: "zero, hexadecimal, octal and binary literals", source: "0; 0.5; 0x1F; 0o17; 0b1; 0n; .0;", okModule: true, okScript: true, okBabel: true},
		{name: "octal escape", source: "\"\\01\";", okScript: true},
		{name: "zero followed by a digit", source: "\"\\08\";", okScript: true},
		// Lexer
		{name: "escaped surrogate pair in an identifier", source: "var \\uD835\\uDC9C;"},
		{name: "escaped identifier and keyword names", source: "var \\u0061bc; x.\\u0069f;", okModule: true, okScript: true, okBabel: true},
		{name: "greater than sign in JSX text", source: "x = <a>></a>;", okBabel: true},
		{name: "closing brace in JSX text", source: "x = <a>}</a>;", okBabel: true},
		{name: "spread child in JSX", source: "x = <a>{...b}</a>;", okBabel: true},
		{name: "dashed JSX member names", source: "x = <A.b-c />; y = <a-b.c d-e=\"1\" />;", okModule: true, okScript: true, okBabel: true},
		{name: "HTML open comment, a comparison in modules", source: "x = 1 <!--y;", okModule: true, okScript: true, okBabel: true},
		{name: "HTML close comment at the start of a line", source: "x = 1;\n--> comment", okScript: true},
		{name: "decorator", source: "@dec class A {}", okBabel: true},
		{name: "auto accessor", source: "class A { accessor x = 1; }"},
		{name: "import assertion", source: "import x from \"./a.json\" assert { type: \"json\" };"},
		{name: "deferred import", source: "import defer * as x from \"y\";"},
		{name: "source phase import", source: "import source x from \"y\";"},
		{name: "using declaration directly in a switch case", source: "switch (x) { case 1: using y = z; }"},
		{name: "leading-zero decimal with a fraction", source: "x = 019.5;", okScript: true},
		{name: "leading-zero decimal with an exponent", source: "x = 019e1; y = 09e+1;", okScript: true},
		{name: "leading-zero decimal with a fraction and an exponent", source: "x = 019.1e1; y = 019.e1; z = 019.;", okScript: true},
		{name: "leading-zero decimal with a fraction under use strict", source: "\"use strict\"; x = 019.5;"},
		{name: "legacy octal literal with a fraction", source: "x = 017.5;"},
		{name: "await using in a for loop head", source: "for (await using r = g(); ;) {}", okModule: true, okBabel: true},
		{name: "await using in a for-of head", source: "for (await using x of y) {}", okModule: true, okBabel: true},
		{name: "using in a for await-of head", source: "for await (using x of y) {}", okModule: true, okBabel: true},
		{name: "await using in a for loop head in an async function", source: "async function f() { for (await using r = g(); ;) {} }", okModule: true, okScript: true, okBabel: true},
		{name: "await using in a for loop head in a function", source: "function f() { for (await using r = g(); ;) {} }"},
		{name: "using declaration at the top level", source: "using x = y;", okModule: true, okBabel: true},
		{name: "using declaration named of in a for loop", source: "for (using of = a;;);", okModule: true, okScript: true, okBabel: true},
		{name: "new super()", source: "class A extends B { constructor() { new super(); } }", okBabel: true},
		{name: "Unicode 17 identifier", source: "var \U00010940; x = /(?<a\U00016EA0>b)/;", okModule: true, okScript: true, okBabel: true},
		{name: "character above U+FFFF in a JSX name", source: "x = <a\U0001D49C />;"},
		{name: "character above U+FFFF starting a JSX name", source: "x = <\U0001D49C />;"},
		{name: "character above U+FFFF in a JSX attribute name", source: "x = <a \U0001D49C=\"1\" />;"},
		{name: "JSX element in braces as an attribute value", source: "x = <x foo={<a />} bar={(<>b</>)} />;", okModule: true, okScript: true, okBabel: true},
		{name: "JSX element without braces as an attribute value", source: "x = <x foo=<a /> />;", okModule: true, okScript: true, okBabel: true},
		{name: "white space and a comment inside a JSX closing tag", source: "x = <a>< /a>; y = <></* c *//>;", okModule: true, okScript: true, okBabel: true},
		{name: "character above U+FFFF in a JSX string", source: "x = <a b=\"\U0001D49C\">\U0001D49C</a>;", okModule: true, okScript: true, okBabel: true},
		{name: "non-octal decimal escape", source: "\"\\9\";", okScript: true},
		{name: "zero escape", source: "\"\\0\";", okModule: true, okScript: true, okBabel: true},
		{name: "escaped backslash before digits", source: "\"\\\\01\";", okModule: true, okScript: true, okBabel: true},
		{name: "octal escape in an import source", source: "import x from \"\\01\";", okBabel: false},
		{name: "octal escape in a string property key", source: "x = { \"\\01\": 1 };", okScript: true},
		{name: "octal escape in an untagged template", source: "`\\01`;"},
		{name: "non-octal decimal escape in an untagged template", source: "`\\8`;"},
		{name: "octal escape in a tagged template", source: "tag`\\01\\8`;", okModule: true, okScript: true, okBabel: true},
		{name: "octal escape in a JSX attribute", source: "<a b=\"\\01\" />;", okModule: true, okScript: true, okBabel: true},
		{name: "strict reserved word as a variable", source: "var interface;", okScript: true},
		{name: "strict reserved word as a reference", source: "x = { static };", okScript: true},
		{name: "strict reserved word in a pattern", source: "({ static } = x);", okScript: true},
		{name: "strict reserved word as a class name", source: "class implements {}"},
		{name: "strict reserved word as a parameter of a strict function", source: "function f(static) { \"use strict\"; }"},
		{name: "strict reserved word as the name of a strict function", source: "x = function static() { \"use strict\"; };"},
		{name: "strict reserved word in a computed class key", source: "class A { [function () { var static; }]() {} }"},
		{name: "strict reserved words as property names", source: "x = { implements: 1, static() {} }; x.static; class A { static() {} }", okModule: true, okScript: true, okBabel: true},
		{name: "yield as a label", source: "yield: x;", okScript: true},
		{name: "let as an assignment target", source: "let = 1;", okScript: true},
		{name: "let in a lexical pattern", source: "let [let] = x;"},
		{name: "await as an identifier in a module function", source: "function f() { var await; }", okScript: true},
		{name: "await as a property name in a module", source: "x = { await: 1 }; x.await;", okModule: true, okScript: true, okBabel: true},
		{name: "eval as a variable", source: "var eval;", okScript: true},
		{name: "arguments as a catch parameter", source: "try {} catch (arguments) {}", okScript: true},
		{name: "eval as an arrow parameter", source: "eval => 1;", okScript: true},
		{name: "eval as a function expression name", source: "x = function eval() {};", okScript: true},
		{name: "eval as the name of a strict function", source: "x = function eval() { \"use strict\"; };"},
		{name: "eval as an import binding", source: "import eval from \"x\";"},
		{name: "eval as a class declaration name", source: "class eval {}", okBabel: true},
		{name: "arguments as a class expression name", source: "x = class arguments {};", okModule: true, okScript: true, okBabel: true},
		{name: "compound assignment to eval", source: "eval += 1;", okScript: true},
		{name: "assignment to eval in an object pattern", source: "({ eval = 1 } = y);", okScript: true},
		{name: "eval as a for-of target", source: "for (eval of x);", okScript: true},
		{name: "prefix update of arguments", source: "++arguments;", okScript: true},
		{name: "assignment to a property of arguments", source: "arguments.x = 1; eval(1);", okModule: true, okScript: true, okBabel: true},
		{name: "duplicate parameters", source: "function f(a, a) {}", okScript: true},
		{name: "duplicate parameters of a generator", source: "function* f(a, a) {}", okScript: true},
		{name: "duplicate parameters of a strict function", source: "function f(a, a) { \"use strict\"; }"},
		{name: "duplicate parameters of an arrow function", source: "async (a, a) => 1;"},
		{name: "duplicate parameters of a class method", source: "class A { m(a, a) {} }"},
		{name: "duplicate parameters of a setter", source: "x = { set m([a, a]) {} };"},
		{name: "duplicate parameters with a rest parameter", source: "function f(a, ...a) {}"},
		{name: "duplicate parameters with a default", source: "function f(a = 1, a) {}"},
		{name: "use strict with a rest parameter", source: "function f(...a) { \"use strict\"; }"},
		{name: "use strict in an arrow with a default", source: "(a = 1) => { \"use strict\"; };"},
		{name: "function declaration as an if body", source: "if (x) function f() {}", okScript: true},
		{name: "function declaration as an else body", source: "if (x) ; else function f() {}", okScript: true},
		{name: "function declaration in nested labels", source: "l: l2: function f() {}", okScript: true},
		{name: "duplicate functions in a block", source: "{ function f() {} function f() {} }", okScript: true},
		{name: "duplicate functions in a switch", source: "switch (x) { case 1: function f() {} case 2: function f() {} }", okScript: true},
		{name: "duplicate functions in a block of a strict function", source: "function g() { \"use strict\"; { function f() {} function f() {} } }"},
		{name: "duplicate functions in a function body", source: "function g() { \"use strict\"; function f() {} function f() {} }", okModule: true, okScript: true, okBabel: true},
		{name: "same function in separate strict blocks", source: "\"use strict\"; { function f() {} } { function f() {} }", okModule: true, okScript: true, okBabel: true},
		{name: "duplicate top-level functions", source: "function f() {} function f() {}", okScript: true},
		{name: "top-level function and var", source: "function f() {} var f;", okScript: true},
		{name: "top-level var and exported function", source: "var f; export default function f() {}"},
		{name: "top-level function and var in a strict script", source: "\"use strict\"; var f; function f() {}", okScript: true},
		{name: "block function and var in a nested block", source: "{ function f() {} { var f; } }"},
		{name: "duplicate functions in a static block", source: "class A { static { function f() {} function f() {} } }", okBabel: true},
		{name: "function and var in a static block", source: "class A { static { var f; function f() {} } }", okBabel: true},
		{name: "let and a var in a nested block", source: "{ let a; { var a; } }"},
		{name: "class and a var in a nested block", source: "class a {} { var a; }"},
		{name: "let in a loop head and a var in the body", source: "for (const a in x) { { var a; } }"},
		{name: "let in a switch case and a var in another case", source: "switch (x) { case 1: let a; case 2: { var a; } }"},
		{name: "let in a static block and a var in a nested block", source: "class A { static { let a; { var a; } } }"},
		{name: "function in a function body and a var in a nested block", source: "function f() { function g() {} { var g; } }", okModule: true, okScript: true, okBabel: true},
		{name: "var in a function and let in a nested block", source: "function f() { var a; { let a; } }", okModule: true, okScript: true, okBabel: true},
		{name: "catch pattern and a var in the body", source: "try {} catch ([e]) { var e; }"},
		{name: "catch identifier and a var in the body", source: "try {} catch (e) { var e; for (var e of x); }", okModule: true, okScript: true, okBabel: true},
		{name: "destructuring loop targets and a var in the body", source: "for ([a] in x) { var a; } for ({ b } of x) { var b; }", okModule: true, okScript: true, okBabel: true},
		{name: "for-in initializer", source: "for (var i = 0 in x) {}", okScript: true},
		{name: "for-in initializer under a directive", source: "\"use strict\"; for (var i = 0 in x) {}"},
		{name: "delete of an identifier", source: "delete x;", okScript: true},
		{name: "delete of a parenthesized identifier", source: "delete ((x));", okScript: true},
		{name: "delete of a member", source: "delete x.y; delete this; delete 1;", okModule: true, okScript: true, okBabel: true},

		// Other early errors
		{name: "duplicate exports", source: "export var a; export var a;"},
		{name: "duplicate exports from specifiers", source: "export { a as b, c as b }; var a, c;"},
		{name: "duplicate string exports", source: "export { a as \"b\" }; export { c as b }; var a, c;"},
		{name: "duplicate exports in a pattern", source: "export let { a, b: [c] } = x; export { c };"},
		{name: "duplicate exports of a namespace", source: "export * as x from \"y\"; export const x = 1;"},
		{name: "duplicate default exports", source: "export default function () {} export { x as default }; var x;"},
		{name: "two export-all declarations", source: "export * from \"y\"; export * from \"z\";", okModule: true, okBabel: true},
		{name: "export of an undeclared name", source: "export { undefined };"},
		{name: "export of a block function", source: "export { x }; if (a) { function x() {} }"},
		{name: "export of names declared later", source: "export { x, f, C, i }; var x; function f() {} class C {} import i from \"y\";", okModule: true, okBabel: true},
		{name: "export of a var in a block", source: "export { x }; { var x; }", okModule: true, okBabel: true},
		{name: "duplicate __proto__", source: "x = { __proto__: 1, __proto__: 2 };"},
		{name: "duplicate __proto__ after a getter", source: "x = { get __proto__() {}, __proto__: 1, __proto__: 2 };"},
		{name: "duplicate __proto__ in call arguments", source: "async ({ __proto__: a, __proto__: b });"},
		{name: "__proto__ shorthand, method and computed key", source: "x = { __proto__: 1, __proto__, __proto__() {}, [\"__proto__\"]: 2 };", okModule: true, okScript: true, okBabel: true},
		{name: "duplicate __proto__ in patterns", source: "({ __proto__: a, __proto__: b } = x); ({ __proto__: a, __proto__: b }) => 1; for ({ __proto__: a, __proto__: b } of x);", okModule: true, okScript: true, okBabel: true},
		{name: "continue outside a loop", source: "continue;"},
		{name: "break in a function in a loop", source: "while (1) { function f() { break; } }"},
		{name: "break in an arrow in a loop", source: "while (1) { () => { break; } }"},
		{name: "break in a static block in a loop", source: "while (1) { class A { static { break; } } }"},
		{name: "break to a label outside a static block", source: "a: while (1) { class A { static { break a; } } }"},
		{name: "break to an undefined label", source: "break b;"},
		{name: "continue to a label of a block", source: "a: { b: { continue a; } }"},
		{name: "continue in a switch in a labelled loop", source: "foo: for (;;) { switch (x) { case 1: continue foo; } }", okModule: true, okScript: true, okBabel: true},
		{name: "break to a label of a block", source: "a: b: c: { break b; }", okModule: true, okScript: true, okBabel: true},
		{name: "duplicate nested labels", source: "a: a: x;"},
		{name: "same label in a nested function", source: "a: { function f() { a: x; } }", okModule: true, okScript: true, okBabel: true},
		{name: "new.target at the top level", source: "new.target;"},
		{name: "new.target in a computed class key", source: "class A { [new.target] = 1; }"},
		{name: "new.target in functions, fields and static blocks", source: "function f(a = new.target) { () => new.target; } class A { x = new.target; static { new.target; } }", okModule: true, okScript: true, okBabel: true},
		{name: "new with an optional member", source: "new a.b?.c();"},
		{name: "new of an optional chain on a new expression", source: "new new a()?.b();"},
		{name: "new with a parenthesized optional chain", source: "new (a?.b.c)();", okModule: true, okScript: true, okBabel: true},
		{name: "private name outside a class", source: "#x in obj;"},
		{name: "undeclared private name in a class", source: "class A { m() { #x in obj; } }"},
		{name: "private name of an enclosing class", source: "class A { #x; m() { class B { n() { #x in obj; } } } }", okModule: true, okScript: true, okBabel: true},
		{name: "private method declared after its use", source: "class A { m() { this.#x(); } #x() {} }", okModule: true, okScript: true, okBabel: true},
		{name: "arguments in an arrow in a class field", source: "class A { x = () => arguments; }"},
		{name: "arguments in a function in a class field", source: "class A { x = function () { arguments; }; }", okModule: true, okScript: true, okBabel: true},
		{name: "assignment to a call", source: "f() = 1;"},
		{name: "for-in with a call target", source: "for (f() in y);"},
		{name: "assignment to an optional chain", source: "a?.b++;"},
		{name: "assignment to this", source: "this = 1;"},
		{name: "assignment to a template literal", source: "`${a}` = 1;"},
		{name: "assignment to a sequence", source: "(a, b) = 1;"},
		{name: "parenthesized nested pattern", source: "[({ a })] = 1;"},
		{name: "rest element with a trailing comma", source: "[a, ...b,] = 1;"},
		{name: "object rest with a pattern", source: "({ ...[a] } = 1);"},
		{name: "valid assignment targets", source: "[(a), b.c, ...[d]] = x; ({ a: (b), ...c.d } = x); for ((a) in b);", okModule: true, okScript: true, okBabel: true},
		{name: "assignment as a for-in target", source: "for (a = 0 in {});"},
		{name: "parenthesized assignment as a for-of target", source: "for ((a = 0) of []);"},
		{name: "rest element with a default value", source: "[...x = 1] = [];"},
		{name: "rest element with a parenthesized assignment", source: "[...(x = 1)] = [];"},
		{name: "object rest element before a property", source: "({ ...a, b } = c);"},
		{name: "object rest element with a trailing comma", source: "({ ...a, } = c);"},
		{name: "object rest element before a property in a for-of target", source: "for ({ ...a, b } of c);"},
		{name: "object rest element last", source: "({ a, ...b } = c); x = { ...a, b };", okModule: true, okScript: true, okBabel: true},
		{name: "rest parameter with a default value", source: "function f(...a = 1) {}"},
		{name: "rest element of an arrow parameter with a default value", source: "(...a = 1) => a;"},
		{name: "object rest element of an arrow parameter with a default value", source: "({ ...a = 1 }) => a;"},
		{name: "object rest element of an arrow parameter before a property", source: "({ ...a, b }) => a;"},
		{name: "object rest element of a declaration before a property", source: "let { ...a, b } = c;"},
		{name: "array rest element of a declaration before an element", source: "let [...a, b] = c;"},
		{name: "parenthesized assignment as an array pattern element", source: "[(x = 1)] = [];"},
		{name: "parenthesized assignment as an object pattern value", source: "({ a: ((x = 1)) } = {});"},
		{name: "parenthesized assignment as an object rest element", source: "({ ...(x = 1) } = {});"},
		{name: "catch parameter redeclared by let", source: "try {} catch (a) { let a; }"},
		{name: "catch parameter redeclared by const", source: "try {} catch (a) { const a = 1; }"},
		{name: "catch parameter redeclared by a class", source: "try {} catch (a) { class a {} }"},
		{name: "catch parameter redeclared by a function", source: "try {} catch (a) { function a() {} }"},
		{name: "catch pattern redeclared by let", source: "try {} catch ([a]) { let a; }"},
		{name: "catch parameter and declarations it does not conflict with", source: "try {} catch (a) { { let a; } var a; let b; }", okModule: true, okScript: true, okBabel: true},
		{name: "setter with a rest parameter", source: "x = { set m(...a) {} };"},
		{name: "class setter with a rest parameter", source: "class C { static set m(...[a]) {} }"},
		{name: "setter with a pattern or a default", source: "x = { set m([...a]) {}, set n(b = 1) {} };", okModule: true, okScript: true, okBabel: true},
		{name: "private name as an object literal key", source: "x = { #a: 1 };"},
		{name: "private name as an object literal method", source: "x = { #a() {} };"},
		{name: "private name as a binding property key", source: "let { #a: b } = c;"},
		{name: "rest property with a target in arrow parameters", source: "({ ...a: T }) => 1;"},
		{name: "parenthesized targets with defaults", source: "[(x) = 1] = []; ({ a: (y) = 1 } = {}); x = [(a = 1)];", okModule: true, okScript: true, okBabel: true},
		{name: "regexp with a duplicate group name", source: "/(?<a>x)(?<a>y)/;", okBabel: true},
		{name: "regexp with the same group name in alternatives", source: "/(?<a>x)|(?<a>y)/;", okModule: true, okScript: true, okBabel: true},
		{name: "regexp forms of Annex B", source: "/{/; /]/; /\\c/; /[\\d-a]/; /\\8/; /a{1}?/; /(?=a)*/;", okModule: true, okScript: true, okBabel: true},
		{name: "regexp quantifier out of order", source: "/a{2,1}/;", okBabel: true},
		{name: "regexp range out of order", source: "/[b-a]/;", okBabel: true},
		{name: "regexp unterminated group", source: "/(/;", okBabel: true},
		{name: "regexp lone bracket with u", source: "/]/u;", okBabel: true},
		{name: "regexp identity escape with u", source: "/\\-/u;", okBabel: true},
		{name: "regexp unknown property", source: "/\\p{Foo}/u;", okBabel: true},
		{name: "regexp property of strings with u", source: "/\\p{RGI_Emoji}/u;", okBabel: true},
		{name: "regexp properties and class set operations", source: "/\\p{L}\\p{Script=Greek}/u; /\\p{RGI_Emoji}[[a]&&[b]][\\q{ab|c}]/v;", okModule: true, okScript: true, okBabel: true},
		{name: "regexp invalid class set operator", source: "/[a&&&b]/v;", okBabel: true},
		{name: "regexp modifiers", source: "/(?i:a)(?-m:b)(?<=c)(?<!d)/;", okModule: true, okScript: true, okBabel: true},
		{name: "regexp duplicate modifiers", source: "/(?i-i:a)/;", okBabel: true},
		{name: "regexp undefined named reference", source: "/\\k<b>(?<a>x)/;", okBabel: true},
		{name: "regexp u and v flags", source: "/a/uv;"},
		{name: "regexp unknown flag", source: "/a/gz;"},
		{name: "regexp duplicate flag", source: "/a/gig;"},
		{name: "JSX entity above U+10FFFF", source: "x = <a>&#99999999999;</a>;", okModule: true, okScript: true},
		{name: "JSX entities up to U+10FFFF", source: "x = <a b=\"&#x10FFFF;\">&#x1F600; &#x110000</a>;", okModule: true, okScript: true, okBabel: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, mode := range []struct {
				name string
				opts estree.Options
				ok   bool
			}{
				{"espree module", estree.Options{JSX: true, Flavor: estree.FlavorESTree}, tt.okModule},
				{"espree script", estree.Options{JSX: true, Flavor: estree.FlavorESTree, SourceType: "script"}, tt.okScript},
				{"babel", estree.Options{JSX: true, Flavor: estree.FlavorBabel}, tt.okBabel},
			} {
				_, err := estree.Parse(tt.source, mode.opts)
				if mode.ok && err != nil {
					t.Errorf("%s: want no error, got %v", mode.name, err)
				}
				if !mode.ok && err == nil {
					t.Errorf("%s: want an error", mode.name)
				}
			}
		})
	}
}

// typescript-estree throws only for TypeScript's syntactic diagnostics, so
// the typescript-estree flavor rejects few of the early errors that espree
// and Babel report. The expectations follow typescript-estree as
// @typescript-eslint/parser calls it, for .ts and .js files.
func TestParse_typescript_flavor_reports_the_errors_typescript_estree_reports(t *testing.T) {
	tests := []struct {
		source string
		ok     bool
	}{
		{source: "with (a) {}", ok: true},
		{source: "function f(a, a) {}", ok: true},
		{source: "var static, eval;", ok: true},
		{source: "export { x };", ok: true},
		{source: "x = { __proto__: 1, __proto__: 2 };", ok: true},
		{source: "new.target;", ok: true},
		{source: "delete x;", ok: true},
		{source: "x = 0; y = \"\\0\"; z = tag`\\01\\8`; ++a.b; (a)++;", ok: true},
		{source: "1 = 2; (a + b) = 1; a?.b = 1; a ? b : c = 1; new (a?.b)();", ok: true},
		{source: "x = /(/; y = /x/gz; z = /a{2,1}/u; w = /x/uv; v = /(?<a>x)(?<a>y)/;", ok: true},
		{source: "x = 0123;"},
		{source: "x = 08;"},
		{source: "x = \"\\01\";"},
		{source: "x = \"\\08\";"},
		{source: "x = \"\\8\";"},
		{source: "x = `\\01`;"},
		{source: "x = `\\8`;"},
		{source: "for (var i = 0 in x);"},
		{source: "for (let i = 0 in x);"},
		{source: "new a?.b();"},
		{source: "new a?.();"},
		{source: "a + b = 1;"},
		{source: "!a = 1;"},
		{source: "a = b + c = d;"},
		{source: "f()++;"},
		{source: "++(a + b);"},
		{source: "a?.b++;"},
	}
	for _, tt := range tests {
		for _, ts := range []bool{false, true} {
			_, err := estree.Parse(tt.source, estree.Options{TypeScript: ts, Flavor: estree.FlavorTSESTree})
			if tt.ok && err != nil {
				t.Errorf("%q with TypeScript %v: want no error, got %v", tt.source, ts, err)
			}
			if !tt.ok && err == nil {
				t.Errorf("%q with TypeScript %v: want an error", tt.source, ts)
			}
		}
	}
}

// The files in testdata/reference-ts-errors were written by
// testdata/dump-estree.js from the files in testdata/ts-errors, which each
// contain one error that typescript-estree throws for, except ok-*.ts.
// Regenerate them with:
//
//	node estree/testdata/dump-estree.js --out estree/testdata/reference-ts-errors \
//		--root estree/testdata/ts-errors estree/testdata/ts-errors/*
func TestParse_reports_the_errors_that_typescript_estree_reports(t *testing.T) {
	samples, err := filepath.Glob(filepath.Join("testdata", "ts-errors", "*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(samples) == 0 {
		t.Fatal("no samples")
	}
	for _, sample := range samples {
		name := filepath.Base(sample)
		t.Run(name, func(t *testing.T) {
			source, err := os.ReadFile(sample)
			if err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(filepath.Join("testdata", "reference-ts-errors", name+".json"))
			if err != nil {
				t.Fatal(err)
			}
			var ref struct {
				AST   json.RawMessage `json:"ast"`
				Error *struct {
					Message string `json:"message"`
					Line    int    `json:"line"`
					Column  int    `json:"column"`
					Index   *int   `json:"index"`
				} `json:"error"`
			}
			if err := json.Unmarshal(data, &ref); err != nil {
				t.Fatal(err)
			}
			opts := estree.Options{TypeScript: true, JSX: strings.HasSuffix(name, ".tsx"), Flavor: estree.FlavorTSESTree}
			program, err := estree.Parse(string(source), opts)
			if ref.Error != nil {
				if err == nil {
					t.Fatalf("want an error like %q", ref.Error.Message)
				}
				e := err.(*estree.Error)
				if e.Line != ref.Error.Line || e.Column16 != ref.Error.Column {
					t.Errorf("want an error at %d:%d like %q, got %d:%d (UTF-16): %v", ref.Error.Line, ref.Error.Column, ref.Error.Message, e.Line, e.Column16, err)
				}
				if ref.Error.Index != nil && e.Offset16 != *ref.Error.Index {
					t.Errorf("want an error at offset %d like %q, got offset %d (UTF-16): %v", *ref.Error.Index, ref.Error.Message, e.Offset16, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			got, err := estree.MarshalJSON(program, opts.Flavor)
			if err != nil {
				t.Fatal(err)
			}
			var want, have any
			if err := json.Unmarshal(ref.AST, &want); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(got, &have); err != nil {
				t.Fatal(err)
			}
			if path, w, h, ok := firstDifference("", stripOffsets(want), have); !ok {
				t.Errorf("%s: want %s, got %s", path, short(w), short(h))
			}
		})
	}
}

// The expectations follow typescript-estree as @typescript-eslint/parser
// calls it, for .ts and .tsx files: the errors of its checkSyntaxError and
// checkModifiers and TypeScript parse diagnostics that esbuild's parse pass
// does not report. Errors that TypeScript reports in its checker must not
// be reported.
func TestParse_typescript_flavor_reports_typescript_estree_syntax_errors(t *testing.T) {
	tests := []struct {
		source string
		ok     bool
	}{
		{source: "interface I { readonly a: string }", ok: true},
		{source: "class C { static [k: string]: any }", ok: true},
		{source: "class C { readonly [k: string]: any }", ok: true},
		{source: "type T<in out X> = X;", ok: true},
		{source: "interface I<in X> {}", ok: true},
		{source: "class C<out X> {}", ok: true},
		{source: "class C { constructor(readonly x) {} }", ok: true},
		{source: "class C { declare x: number }", ok: true},
		{source: "abstract class C { abstract x: number }", ok: true},
		{source: "abstract class C { abstract m(): void }", ok: true},
		{source: "class C { accessor x = 1 }", ok: true},
		{source: "class C { constructor(public x) {} }", ok: true},
		{source: "class C { constructor(override x) {} }", ok: true},
		{source: "abstract class C { @dec abstract x: number }", ok: true},
		{source: "class C { m(@dec x) {} }", ok: true},
		{source: "class C { constructor(@dec x) {} }", ok: true},
		{source: "class C { set x(@dec v) {} }", ok: true},
		{source: "declare const x = 1;", ok: true},
		{source: "for (using x of y);", ok: true},
		{source: "using [a] = b;", ok: true},
		{source: "using x = y;", ok: true},
		{source: "class C implements a.b<T> {}", ok: true},
		{source: "interface I extends a.b<T> {}", ok: true},
		{source: "abstract class C { abstract get x(): number }", ok: true},
		{source: "declare global {}", ok: true},
		{source: "declare global { x; }", ok: true},
		{source: "declare module \"a\" {}", ok: true},
		{source: "declare module \"a\";", ok: true},
		{source: "module a.b {}", ok: true},
		{source: "for ([a] of b);", ok: true},
		{source: "for ({a} in b);", ok: true},
		{source: "for (a.b of c);", ok: true},
		{source: "for (a! of c);", ok: true},
		{source: "for (a as T of c);", ok: true},
		{source: "type T = readonly string;", ok: true},
		{source: "namespace N { export = x; }", ok: true},
		{source: "declare class C { m() {} }", ok: true},
		{source: "declare namespace N { function f() {} }", ok: true},
		{source: "abstract class C { private abstract x: number }", ok: true},
		{source: "abstract class C { abstract private x: number }", ok: true},
		{source: "class C { readonly readonly x }", ok: true},
		{source: "class C { override override m() {} }", ok: true},
		{source: "class C { static public x }", ok: true},
		{source: "class C { public static x }", ok: true},
		{source: "class C { declare readonly x: number }", ok: true},
		{source: "class C { readonly declare x: number }", ok: true},
		{source: "class C { static async m() {} }", ok: true},
		{source: "class C { override x = 1 }", ok: true},
		{source: "declare declare class C {}", ok: true},
		{source: "export declare class C {}", ok: true},
		{source: "declare export class C {}", ok: true},
		{source: "declare const enum E {}", ok: true},
		{source: "declare enum E { A = 1 }", ok: true},
		{source: "class C { constructor(readonly x?) {} }", ok: true},
		{source: "class C { constructor(public x = 1) {} }", ok: true},
		{source: "let x: typeof y.z<T>;", ok: true},
		{source: "let f = function <T,>() {};", ok: true},
		{source: "class C<T,> {}", ok: true},
		{source: "type T = { (): void; new (): T; readonly [k: string]: X };", ok: true},
		{source: "interface I { get x(): number }", ok: true},
		{source: "type T = abstract new () => void;", ok: true},
		{source: "let x: this is T;", ok: true},
		{source: "declare function f(): this is T;", ok: true},
		{source: "function f(this: T) {}", ok: true},
		{source: "x = function (this) {};", ok: true},
		{source: "namespace A.B.C {}", ok: true},
		{source: "declare module A.B {}", ok: true},
		{source: "declare module \"a\" { export default x; }", ok: true},
		{source: "module a {}", ok: true},
		{source: "declare global { interface Window {} }", ok: true},
		{source: "export declare global {}", ok: true},
		{source: "export as namespace N;", ok: true},
		{source: "type T = { +readonly [k in K]-?: T };", ok: true},
		{source: "let x = f<T>;", ok: true},
		{source: "let x = new f<T>;", ok: true},
		{source: "let x = a?.<T>();", ok: true},
		{source: "a?.b<T>();", ok: true},
		{source: "accessor;", ok: true},
		{source: "class C { accessor; }", ok: true},
		{source: "class C { static accessor x = 1 }", ok: true},
		{source: "declare abstract class C {}", ok: true},
		{source: "export abstract class C {}", ok: true},
		{source: "export default abstract class C {}", ok: true},
		{source: "class C { declare static x: number }", ok: true},
		{source: "class C { static declare x: number }", ok: true},
		{source: "class C { private constructor() {} }", ok: true},
		{source: "class C { static constructor() {} }", ok: true},
		{source: "class C { override constructor() {} }", ok: true},
		{source: "interface string {}", ok: true},
		{source: "interface any {}", ok: true},
		{source: "namespace string {}", ok: true},
		{source: "class C { @dec static x }", ok: true},
		{source: "function f(this, this) {}", ok: true},
		{source: "abstract", ok: true},
		{source: "let x: typeof y<T>;", ok: true},
		{source: "for (const x of [1]) { continue; }", ok: true},
		{source: "interface I { public a: string }"},
		{source: "interface I { private m(): void }"},
		{source: "interface I { static a: string }"},
		{source: "interface I { declare a: string }"},
		{source: "type T = { protected a: number };"},
		{source: "interface I { public [k: string]: any }"},
		{source: "interface I { static [k: string]: any }"},
		{source: "class C { public [k: string]: any }"},
		{source: "function f<in T>() {}"},
		{source: "function f<out T>() {}"},
		{source: "class C { readonly m() {} }"},
		{source: "class C { readonly get x() { return 1 } }"},
		{source: "declare using x = y;"},
		{source: "class C { abstract constructor() }"},
		{source: "class C { public private x }"},
		{source: "class C { private public m() {} }"},
		{source: "class C { protected protected x }"},
		{source: "class C { m(public x) {} }"},
		{source: "class C { constructor(public x); constructor(x) {} }"},
		{source: "function f(public x) {}"},
		{source: "declare class C { constructor(public x) }"},
		{source: "class C { @dec m(); m() {} }"},
		{source: "abstract class C { @dec abstract m(): void }"},
		{source: "x = class { m(@dec x) {} };"},
		{source: "class C { @dec [k: string]: any }"},
		{source: "declare function f() {}"},
		{source: "declare async function f();"},
		{source: "declare function* f();"},
		{source: "function* f();"},
		{source: "let [x]!: T;"},
		{source: "declare let x!: number;"},
		{source: "const x!: number = 1;"},
		{source: "declare let x = 1;"},
		{source: "declare var x = 1;"},
		{source: "declare const x: number = 1;"},
		{source: "using x;"},
		{source: "for (using x;;);"},
		{source: "abstract class C { abstract x = 1 }"},
		{source: "interface I implements J {}"},
		{source: "abstract class C { abstract m() {} }"},
		{source: "abstract class C { abstract get x() { return 1 } }"},
		{source: "abstract class C { abstract set x(v) {} }"},
		{source: "import type A = B.C;"},
		{source: "declare namespace N;"},
		{source: "for (let a: T of c);"},
		{source: "for (let a: T in c);"},
		{source: "for (a() of b);"},
		{source: "for (a + b in c);"},
		{source: "class C<> {}"},
		{source: "function f<>() {}"},
		{source: "type T<> = 1;"},
		{source: "function f(this?: X) {}"},
		{source: "let x = f<T>.g;"},
		{source: "class C { readonly constructor() {} }"},
		{source: "class C { #x; m() { a?.#x; } }"},
		{source: "type T = A | () => void;"},
		{source: "type T = A & () => void;"},
		{source: "type T = A | new () => B;"},
		{source: "let x = <T>a ** 2;"},
		{source: "type T = A<>;"},
		{source: "class C { #x; m() { a?.b.#x; } }"},
		{source: "class C { #x; m() { a?.b!.#x; } }"},
		{source: "let a: ?number, b: number?, c: !number, d: number!, e: *, f: Array<?>, g: Array.<number>, h: ??number;", ok: true},
		{source: "let a: [number?]; let b: *= 1; type T = A extends B ? ?C : *;", ok: true},
		{source: "let x: ?;"},
		{source: "let x: function(string): void;"},
		{source: "class C { #x = 1; m() { return y = #x; } }"},
		{source: "class C { #x = 1; m() { return #x + 1; } }"},
		{source: "class C { #x = 1; m() { f(#x); return #x in this; } }", ok: true},
		{source: "new import.meta();"},
		{source: "for (let in x);"},
		{source: "for (let.x in y);"},
		{source: "for ((let) in y);", ok: true},
		{source: "export export class C {}", ok: true},
		{source: "declare export export abstract class C {}", ok: true},
		{source: "export declare export function f(): void;", ok: true},
		{source: "export export default class {}", ok: true},
		{source: "declare export default class {}", ok: true},
		{source: "export export * from 'y';", ok: true},
		{source: "if (a) import x = y;", ok: true},
		{source: "if (a) export const x = 1;", ok: true},
		{source: "while (a) import x from 'y';", ok: true},
		{source: "l: export default 1;", ok: true},
		{source: "function f() { import x = y; export { x }; }", ok: true},
		{source: "namespace N { export default 1; import x from 'y'; export * from 'z'; export { x }; }", ok: true},
		{source: "enum E { #a }", ok: true},
		{source: "type T = import(x);", ok: true},
		{source: "type T = [a: ...string];", ok: true},
		{source: "interface I { [k?: string]: number }", ok: true},
		{source: "interface I { [...k: string[]]: number }", ok: true},
		{source: "x\u0085= 1;", ok: true},
		{source: "x\u200b= 1;", ok: true},
		{source: "function f(this, this) {}", ok: true},
		{source: "function f(...a?) {}", ok: true},
		{source: "import { type as } from 'x';", ok: true},
		{source: "x = 1 <!--y;", ok: true},
		{source: "export using x = y;", ok: true},
		{source: "export await using x = y;", ok: true},
		{source: "class A extends B { constructor() { new super(); } }", ok: true},
		{source: "for (using of = a;;);", ok: true},
		{source: "x = import.defer('a');", ok: true},
		{source: "for (await using r = g(); ;) {}", ok: true},
		{source: "global { interface Array<T> { foo(): void } }", ok: true},
		{source: "declare module 'x' { global { interface Array<T> { foo(): void } } }", ok: true},
		{source: "export global {}", ok: true},
		{source: "global; global.x = 1;", ok: true},
		{source: "(foo?.bar)!.baz;", ok: true},
		{source: "x = <a>< /a>;"},
		{source: "x = <></* c *//>;"},
		{source: "function f() { for (await using r = g(); ;) {} }", ok: true},
		{source: "x = 019.5;"},
		{source: "import.foo;"},
		{source: "x = import.source('a');"},
		{source: "x = import.defer;"},
		{source: "import defer { a } from 'y';"},
		{source: "class C { x!; }"},
		{source: "class C { x!: number = 1; }"},
		{source: "abstract class C { abstract x!: number; }"},
		{source: "enum E { A = 1; B }"},
		{source: "type T = { [K in X]: K, };"},
		{source: "import a = b.default;"},
		{source: "import a = this;"},
		{source: "declare module A.B;"},
		{source: "import source x from 'y';"},
		{source: "import source from from 'y';"},
		{source: "var \\uD835\\uDC9C;"},
		{source: "x = 1;\n--> comment"},
		{source: "(this: T) => 1;", ok: true},
		{source: "(a, this) => 1;", ok: true},
		{source: "[...this] = a;", ok: true},
		{source: "({ ...a, b } = c);", ok: true},
		{source: "[...x = 1] = [];", ok: true},
		{source: "function f(...a = 1) {}", ok: true},
		{source: "(...this) => 1;"},
		{source: "(a, ...this) => 1;"},
		{source: "({ a: this }) => 1;"},
		{source: "([this]) => 1;"},
		{source: "(this = 1) => 1;"},
		{source: "(this?: T) => 1;"},
		{source: "function f(this = 1) {}"},
		{source: "function f(a, this: T = 1) {}"},
		{source: "function f(a, this?: T) {}"},
		{source: "type F = (this?: T) => void;"},
		{source: "type F = new (this = 1) => void;"},
		{source: "interface I { m(this = 1): void }"},
		{source: "let x: { (this?: T): void };"},
		{source: "let { ...a, b } = c;", ok: true},
		{source: "let [...a, b] = c;", ok: true},
		{source: "function f({ ...a, b }, [...c, d]) {}", ok: true},
		{source: "({ ...a, b }) => 1;", ok: true},
		{source: "([...a, b]) => 1;", ok: true},
		{source: "try {} catch ({ ...a, b }) {}", ok: true},
		{source: "let { ...a = 1 } = b; let [...c = 2] = d;", ok: true},
		{source: "({ ...a = 1 }) => 1; ([...b = 2]) => 1;", ok: true},
		{source: "let { ...a: [b] = [] } = c;", ok: true},
		{source: "[...(x = 1)] = []; [(y = 2)] = []; ({ a: (z = 3) } = {});", ok: true},
		{source: "x = { m?() {}, n?<T>() {}, async o?() {}, p!() {}, get?() {} };", ok: true},
		{source: "({ ...{ a } }) => 1;"},
		{source: "({ ...[a] }) => 1;"},
		{source: "x = { get m?() {} };"},
		{source: "x = { set m!(v) {} };"},
		{source: "class C { get m?() {} }"},
		{source: "x = { a?: 1 };"},
		{source: "x = { a? };"},
		{source: "try {} catch (a) { let a; } try {} catch ([b]) { function b() {} }", ok: true},
		{source: "class C { set m(...a) {} } x = { set n(...b) {} };", ok: true},
		{source: "({ ...a: T }) => 1;", ok: true},
		{source: "({ ...a: [b] = [], c }) => 1;", ok: true},
		{source: "([{ ...a: T }], { b: { ...c: U } }) => 1;", ok: true},
		{source: "({ ...a: T } = {}) => 1;", ok: true},
		{source: "x = ({ ...a: T });"},
		{source: "f({ ...a: T });"},
		{source: "({ ...a: T } = c);"},
		{source: "[{ ...a: T }] = c;"},
		{source: "for ({ ...a: T } of c);"},
		{source: "x = { #a: 1, #b() {}, #c?<T>() {}, get #d() { return 1; }, async *#e() {} };", ok: true},
		{source: "({ #a: b, #c() {} } = d); let { #e: f } = g;", ok: true},
		{source: "x = { #a };"},
		{source: "x = { #a = 1 };"},
		{source: "let { #a } = b;"},
		{source: "let { ...#a } = b;"},
	}
	for _, tt := range tests {
		for _, jsx := range []bool{false, true} {
			_, err := estree.Parse(tt.source, estree.Options{TypeScript: true, JSX: jsx, Flavor: estree.FlavorTSESTree})
			if tt.ok && err != nil {
				t.Errorf("%q with JSX %v: want no error, got %v", tt.source, jsx, err)
			}
			if !tt.ok && err == nil {
				t.Errorf("%q with JSX %v: want an error", tt.source, jsx)
			}
		}
	}
}

// typescript-estree accepts these, and TypeScript reports them in its
// checker, while esbuild's parse pass rejects them. The typescript-estree
// flavor accepts them; the espree and Babel flavors follow espree and
// @babel/eslint-parser.
func TestParse_typescript_flavor_accepts_what_typescript_reports_in_its_checker(t *testing.T) {
	tests := []struct {
		source   string
		okModule bool
		okScript bool
		okBabel  bool
	}{
		{source: "let a; let a;"},
		{source: "class C { #a; #a; }"},
		{source: "if (a) let x = 1;"},
		{source: "switch (x) { case 1: using y = z; }"},
		{source: "async (a = await 1) => 1;"},
		{source: "function f() { yield 1; }"},
		{source: "function f(a = await 1) {}"},
		{source: "function* g(a = yield) {}"},
		{source: "(this) => 1;"},
		{source: "(...a, b) => 1;"},
		{source: "function f(...a,) {}"},
		{source: "let [...a,] = b;"},
		{source: "({ a = 1 });"},
		{source: "a ?? b || c;"},
		{source: "let let = 1;"},
		{source: "function* g() { let yield; }"},
		{source: "async function await() {}", okScript: true},
		{source: "for (async of x);"},
		{source: "new.foo;"},
		{source: "super();", okBabel: true},
		{source: "function f() { super.x; }", okBabel: true},
		{source: "delete this.#x;"},
		{source: "class C { constructor() {} constructor() {} }"},
		{source: "class C { get constructor() { return 1; } }"},
		{source: "class C { get x(a) { return 1; } }"},
		{source: "class C { set x() {} }"},
		{source: "class C { static prototype() {} }"},
		{source: "class C { #constructor() {} }"},
		{source: "class C { @dec static {} }"},
		{source: "class C { async static m() {} }"},
		{source: "class C { static { return; } }"},
		{source: "function f() { for await (x of y); }"},
		{source: "interface;", okScript: true},
		{source: "#x;"},
		{source: "export { if };"},
		{source: "import j from \"./x.json\" with { type: \"json\", type: \"json\" };"},
		{source: "f<T,>();"},
		{source: "function f() { await using x = y; }"},
	}
	for _, tt := range tests {
		for _, jsx := range []bool{false, true} {
			if _, err := estree.Parse(tt.source, estree.Options{TypeScript: true, JSX: jsx, Flavor: estree.FlavorTSESTree}); err != nil {
				t.Errorf("%q with typescript-estree flavor and JSX %v: %v", tt.source, jsx, err)
			}
		}
		for _, mode := range []struct {
			name string
			opts estree.Options
			ok   bool
		}{
			{"espree module", estree.Options{JSX: true, Flavor: estree.FlavorESTree}, tt.okModule},
			{"espree script", estree.Options{JSX: true, Flavor: estree.FlavorESTree, SourceType: "script"}, tt.okScript},
			{"babel", estree.Options{JSX: true, Flavor: estree.FlavorBabel}, tt.okBabel},
		} {
			_, err := estree.Parse(tt.source, mode.opts)
			if mode.ok && err != nil {
				t.Errorf("%q with %s: want no error, got %v", tt.source, mode.name, err)
			}
			if !mode.ok && err == nil {
				t.Errorf("%q with %s: want an error", tt.source, mode.name)
			}
		}
	}
}

func TestParse_typescript_estree_flavor_keeps_accepting_syntax_that_babel_and_espree_reject(t *testing.T) {
	sources := []string{
		"@dec export class A {}",
		"class A { accessor x = 1; }",
		`import x from "./a.json" assert { type: "json" };`,
		`import defer * as x from "y";`,
	}
	for _, source := range sources {
		if _, err := estree.Parse(source, estree.Options{Flavor: estree.FlavorTSESTree, TypeScript: true}); err != nil {
			t.Errorf("%q: %v", source, err)
		}
		for _, flavor := range []estree.Flavor{estree.FlavorESTree, estree.FlavorBabel} {
			if _, err := estree.Parse(source, estree.Options{Flavor: flavor}); err == nil {
				t.Errorf("%q with flavor %d: want an error", source, flavor)
			}
		}
	}
}

// The files in testdata/reference-early-errors were written by
// testdata/dump-estree.js from the files in testdata/early-errors, which
// each contain one early error (or, for the files named ok-*, none that
// some of the reference parsers report). Regenerate them with:
//
//	R=estree/testdata/reference-early-errors S=estree/testdata/early-errors
//	node estree/testdata/dump-estree.js --parser espree --jsx --source-type module \
//		--out $R/espree-module --root $S $S/*
//	node estree/testdata/dump-estree.js --parser espree --jsx --source-type script \
//		--out $R/espree-script --root $S $S/*
//	node estree/testdata/dump-estree.js --parser babel --out $R/babel --root $S $S/*
//
// Where a reference parser fails, Parse must fail at the same line and
// column; where it succeeds, Parse must produce the same tree.
func TestParse_reports_the_early_errors_that_the_reference_parsers_report(t *testing.T) {
	samples, err := filepath.Glob(filepath.Join("testdata", "early-errors", "*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(samples) == 0 {
		t.Fatal("no samples")
	}
	modes := []struct {
		dir  string
		opts estree.Options
	}{
		{dir: "espree-module", opts: estree.Options{JSX: true, Flavor: estree.FlavorESTree, SourceType: "module"}},
		{dir: "espree-script", opts: estree.Options{JSX: true, Flavor: estree.FlavorESTree, SourceType: "script"}},
		{dir: "babel", opts: estree.Options{JSX: true, Flavor: estree.FlavorBabel}},
	}
	for _, sample := range samples {
		name := filepath.Base(sample)
		source, err := os.ReadFile(sample)
		if err != nil {
			t.Fatal(err)
		}
		for _, mode := range modes {
			t.Run(mode.dir+"/"+name, func(t *testing.T) {
				data, err := os.ReadFile(filepath.Join("testdata", "reference-early-errors", mode.dir, name+".json"))
				if err != nil {
					t.Fatal(err)
				}
				var ref struct {
					Parser string          `json:"parser"`
					AST    json.RawMessage `json:"ast"`
					Error  *struct {
						Message string `json:"message"`
						Line    *int   `json:"line"`
						Column  *int   `json:"column"`
						Index   *int   `json:"index"`
					} `json:"error"`
				}
				if err := json.Unmarshal(data, &ref); err != nil {
					t.Fatal(err)
				}
				program, err := estree.Parse(string(source), mode.opts)
				if ref.Error != nil {
					if err == nil {
						t.Fatalf("want an error like %q", ref.Error.Message)
					}
					e := err.(*estree.Error)
					if ref.Error.Line == nil || ref.Error.Column == nil {
						// Babel throws a RangeError without a position for a JSX
						// entity above U+10FFFF
						return
					}
					column := *ref.Error.Column
					if ref.Parser == "espree" {
						// espree's columns are 1-based
						column--
					}
					// The reference parsers count columns and offsets in UTF-16
					// code units
					if e.Line != *ref.Error.Line || e.Column16 != column {
						t.Errorf("want an error at %d:%d like %q, got %d:%d (UTF-16): %v", *ref.Error.Line, column, ref.Error.Message, e.Line, e.Column16, err)
					}
					if ref.Error.Index != nil && e.Offset16 != *ref.Error.Index {
						t.Errorf("want an error at offset %d like %q, got offset %d (UTF-16): %v", *ref.Error.Index, ref.Error.Message, e.Offset16, err)
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				got, err := estree.MarshalJSON(program, mode.opts.Flavor)
				if err != nil {
					t.Fatal(err)
				}
				var want, have any
				if err := json.Unmarshal(ref.AST, &want); err != nil {
					t.Fatal(err)
				}
				if err := json.Unmarshal(got, &have); err != nil {
					t.Fatal(err)
				}
				if path, w, h, ok := firstDifference("", stripOffsets(want), have); !ok {
					t.Errorf("%s: want %s, got %s", path, short(w), short(h))
				}
			})
		}
	}
}

func TestParse_reports_and_applies_the_source_type(t *testing.T) {
	tests := []struct {
		name       string
		source     string
		opts       estree.Options
		want       string
		wantErrors bool
	}{
		{name: "espree module is the default", source: "x;", want: "module"},
		{name: "espree script", source: "x;", opts: estree.Options{SourceType: "script"}, want: "script"},
		{name: "espree commonjs", source: "x;", opts: estree.Options{SourceType: "commonjs"}, want: "commonjs"},
		{name: "commonjs allows return outside functions", source: "if (x) return;", opts: estree.Options{SourceType: "commonjs"}, want: "commonjs"},
		{name: "script rejects return outside functions", source: "return;", opts: estree.Options{SourceType: "script"}, wantErrors: true},
		{name: "module rejects return outside functions", source: "return;", wantErrors: true},
		{name: "globalReturn allows return outside functions in a module", source: "return;", opts: estree.Options{GlobalReturn: true}, want: "module"},
		{name: "globalReturn allows return outside functions in a script", source: "return;", opts: estree.Options{SourceType: "script", GlobalReturn: true}, want: "script"},
		{name: "Babel allows return outside functions", source: "return;", opts: estree.Options{Flavor: estree.FlavorBabel}, want: "module"},
		{name: "TypeScript allows return outside functions", source: "return;", opts: estree.Options{TypeScript: true}, want: "module"},
		{name: "commonjs rejects import declarations", source: `import x from "y";`, opts: estree.Options{SourceType: "commonjs"}, wantErrors: true},
		{name: "script rejects export declarations", source: "export const a = 1;", opts: estree.Options{SourceType: "script"}, wantErrors: true},
		{name: "commonjs rejects import.meta", source: "import.meta.url;", opts: estree.Options{SourceType: "commonjs"}, wantErrors: true},
		{name: "commonjs rejects top-level await", source: "await x;", opts: estree.Options{SourceType: "commonjs"}, wantErrors: true},
		{name: "commonjs allows dynamic import", source: `import("x");`, opts: estree.Options{SourceType: "commonjs"}, want: "commonjs"},
		{name: "script allows HTML-like comments", source: "<!-- c\nx;", opts: estree.Options{SourceType: "script"}, want: "script"},
		{name: "module rejects HTML-like comments", source: "<!-- c\nx;", wantErrors: true},
		{name: "TypeScript module without import or export", source: "let x: number;", opts: estree.Options{TypeScript: true}, want: "module"},
		{name: "TypeScript script with import", source: `import x from "y";`, opts: estree.Options{TypeScript: true, SourceType: "script"}, want: "script"},
		{name: "TypeScript commonjs is reported as script", source: "return;", opts: estree.Options{TypeScript: true, SourceType: "commonjs"}, want: "script"},
		{name: "TypeScript script allows top-level await", source: "await x;", opts: estree.Options{TypeScript: true, SourceType: "script"}, want: "script"},
		{name: "Babel module", source: "x;", opts: estree.Options{Flavor: estree.FlavorBabel}, want: "module"},
		{name: "Babel commonjs is reported as script", source: "return;", opts: estree.Options{Flavor: estree.FlavorBabel, SourceType: "commonjs"}, want: "script"},
		{name: "unknown source type", source: "x;", opts: estree.Options{SourceType: "esm"}, wantErrors: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			program, err := estree.Parse(tt.source, tt.opts)
			if tt.wantErrors {
				if err == nil {
					t.Fatal("want an error")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if program.SourceType != tt.want {
				t.Errorf("want sourceType %q, got %q", tt.want, program.SourceType)
			}
		})
	}
}

func TestParse_accepts_decorators_on_private_members_in_typescript(t *testing.T) {
	program, err := estree.Parse("class A { @dec #x = 1; @dec static #m() {} }", estree.Options{TypeScript: true})
	if err != nil {
		t.Fatal(err)
	}
	props := find(program, "PropertyDefinition")
	methods := find(program, "MethodDefinition")
	if len(props) != 1 || len(methods) != 1 {
		t.Fatalf("want 1 property and 1 method, got %d and %d", len(props), len(methods))
	}
	for _, n := range []ast.Node{props[0], methods[0]} {
		decorators, _ := n.Prop("decorators")
		if list, _ := decorators.([]ast.Node); len(list) != 1 {
			t.Errorf("%s: want 1 decorator, got %v", n.Type(), decorators)
		}
		key, _ := n.Prop("key")
		if k, _ := key.(ast.Node); k == nil || k.Type() != "PrivateIdentifier" {
			t.Errorf("%s: want a PrivateIdentifier key, got %v", n.Type(), key)
		}
	}
}

func TestParse_babel_flavor_rejects_typescript(t *testing.T) {
	if _, err := estree.Parse("let x: number;", estree.Options{TypeScript: true, Flavor: estree.FlavorBabel}); err == nil {
		t.Error("want an error")
	}
}

// stripOffsets removes the start and end offsets that espree adds next to
// range.
func stripOffsets(v any) any {
	switch v := v.(type) {
	case map[string]any:
		for _, key := range []string{"start", "end"} {
			if _, ok := v[key].(float64); ok {
				delete(v, key)
			}
		}
		for k, x := range v {
			v[k] = stripOffsets(x)
		}
	case []any:
		for i, x := range v {
			v[i] = stripOffsets(x)
		}
	}
	return v
}

func firstDifference(path string, want any, have any) (string, any, any, bool) {
	switch w := want.(type) {
	case map[string]any:
		h, ok := have.(map[string]any)
		if !ok {
			return path, want, have, false
		}
		keys := map[string]bool{}
		for k := range w {
			keys[k] = true
		}
		for k := range h {
			keys[k] = true
		}
		sorted := make([]string, 0, len(keys))
		for k := range keys {
			sorted = append(sorted, k)
		}
		sort.Strings(sorted)
		for _, k := range sorted {
			if p, wv, hv, ok := firstDifference(path+"."+k, w[k], h[k]); !ok {
				return p, wv, hv, false
			}
		}
		return "", nil, nil, true
	case []any:
		h, ok := have.([]any)
		if !ok || len(h) != len(w) {
			return path, want, have, false
		}
		for i := range w {
			if p, wv, hv, ok := firstDifference(fmt.Sprintf("%s[%d]", path, i), w[i], h[i]); !ok {
				return p, wv, hv, false
			}
		}
		return "", nil, nil, true
	}
	if !reflect.DeepEqual(want, have) {
		return path, want, have, false
	}
	return "", nil, nil, true
}

func short(v any) string {
	data, _ := json.Marshal(v)
	if len(data) > 200 {
		return string(data[:200]) + "..."
	}
	return string(data)
}

// find returns the nodes of the given type in visitor key order.
func find(root ast.Node, typ string) []ast.Node {
	var out []ast.Node
	ast.Walk(root, func(n ast.Node) bool {
		if n.Type() == typ {
			out = append(out, n)
		}
		return true
	}, nil)
	return out
}

func TestParse_records_ranges_and_locations(t *testing.T) {
	tests := []struct {
		name   string
		source string
		opts   estree.Options
		typ    string
		index  int
		want   ast.Range
		loc    ast.SourceLocation
	}{
		{
			name:   "parenthesized operand starts the binary expression",
			source: "(a) + b;",
			typ:    "BinaryExpression",
			want:   ast.Range{0, 7},
			loc:    ast.SourceLocation{Start: ast.Position{Line: 1, Column: 0}, End: ast.Position{Line: 1, Column: 7}},
		},
		{
			name:   "parenthesized identifier excludes the parentheses",
			source: "(a) + b;",
			typ:    "Identifier",
			want:   ast.Range{1, 2},
			loc:    ast.SourceLocation{Start: ast.Position{Line: 1, Column: 1}, End: ast.Position{Line: 1, Column: 2}},
		},
		{
			name:   "statement includes its semicolon",
			source: "let x = 1;\nfoo()",
			typ:    "VariableDeclaration",
			want:   ast.Range{0, 10},
			loc:    ast.SourceLocation{Start: ast.Position{Line: 1, Column: 0}, End: ast.Position{Line: 1, Column: 10}},
		},
		{
			name:   "offsets count UTF-16 code units",
			source: "const s = \"\U0001F600\"; x;",
			typ:    "ExpressionStatement",
			want:   ast.Range{16, 18},
			loc:    ast.SourceLocation{Start: ast.Position{Line: 1, Column: 16}, End: ast.Position{Line: 1, Column: 18}},
		},
		{
			name:   "lines start after CRLF",
			source: "a;\r\nbb;",
			typ:    "ExpressionStatement",
			index:  1,
			want:   ast.Range{4, 7},
			loc:    ast.SourceLocation{Start: ast.Position{Line: 2, Column: 0}, End: ast.Position{Line: 2, Column: 3}},
		},
		{
			name:   "template element includes the delimiters",
			source: "`a${b}c`",
			typ:    "TemplateElement",
			index:  1,
			want:   ast.Range{5, 8},
			loc:    ast.SourceLocation{Start: ast.Position{Line: 1, Column: 5}, End: ast.Position{Line: 1, Column: 8}},
		},
		{
			name:   "type annotation starts at the colon",
			source: "let x: number;",
			opts:   estree.Options{TypeScript: true},
			typ:    "TSTypeAnnotation",
			want:   ast.Range{5, 13},
			loc:    ast.SourceLocation{Start: ast.Position{Line: 1, Column: 5}, End: ast.Position{Line: 1, Column: 13}},
		},
		{
			name:   "identifier with a type annotation covers the annotation",
			source: "let x: number;",
			opts:   estree.Options{TypeScript: true},
			typ:    "Identifier",
			want:   ast.Range{4, 13},
			loc:    ast.SourceLocation{Start: ast.Position{Line: 1, Column: 4}, End: ast.Position{Line: 1, Column: 13}},
		},
		{
			name:   "union type ends after a parenthesized member",
			source: "type T = A | (() => void);",
			opts:   estree.Options{TypeScript: true},
			typ:    "TSUnionType",
			want:   ast.Range{9, 25},
			loc:    ast.SourceLocation{Start: ast.Position{Line: 1, Column: 9}, End: ast.Position{Line: 1, Column: 25}},
		},
		{
			name:   "declarator ends after a parenthesized this",
			source: "const a = (this);",
			typ:    "VariableDeclarator",
			want:   ast.Range{6, 16},
			loc:    ast.SourceLocation{Start: ast.Position{Line: 1, Column: 6}, End: ast.Position{Line: 1, Column: 16}},
		},
		{
			name:   "member expression starts at the parentheses around null",
			source: "x = ((null)).y;",
			opts:   estree.Options{Flavor: estree.FlavorBabel},
			typ:    "MemberExpression",
			want:   ast.Range{4, 14},
			loc:    ast.SourceLocation{Start: ast.Position{Line: 1, Column: 4}, End: ast.Position{Line: 1, Column: 14}},
		},
		{
			name:   "rest element of an arrow parameter pattern starts at the dots",
			source: "([b, ...a]) => a;",
			typ:    "RestElement",
			want:   ast.Range{5, 9},
			loc:    ast.SourceLocation{Start: ast.Position{Line: 1, Column: 5}, End: ast.Position{Line: 1, Column: 9}},
		},
		{
			name:   "pattern of a rest parameter ends before the type annotation",
			source: "(...[a, b]: T) => a;",
			opts:   estree.Options{TypeScript: true},
			typ:    "ArrayPattern",
			want:   ast.Range{4, 10},
			loc:    ast.SourceLocation{Start: ast.Position{Line: 1, Column: 4}, End: ast.Position{Line: 1, Column: 10}},
		},
		{
			name:   "optional rest parameter pattern ends at its bracket",
			source: "function f(...{ a }?: T) {}",
			opts:   estree.Options{TypeScript: true},
			typ:    "ObjectPattern",
			want:   ast.Range{14, 19},
			loc:    ast.SourceLocation{Start: ast.Position{Line: 1, Column: 14}, End: ast.Position{Line: 1, Column: 19}},
		},
		{
			name:   "JSX element ends at the closing tag",
			source: "x = <a b=\"c\">{d}</a>;",
			opts:   estree.Options{JSX: true},
			typ:    "JSXElement",
			want:   ast.Range{4, 20},
			loc:    ast.SourceLocation{Start: ast.Position{Line: 1, Column: 4}, End: ast.Position{Line: 1, Column: 20}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			program, err := estree.Parse(tt.source, tt.opts)
			if err != nil {
				t.Fatal(err)
			}
			nodes := find(program, tt.typ)
			if len(nodes) <= tt.index {
				t.Fatalf("found %d %s nodes", len(nodes), tt.typ)
			}
			n := nodes[tt.index]
			if n.GetRange() != tt.want {
				t.Errorf("range: want %v, got %v", tt.want, n.GetRange())
			}
			if n.GetLoc() != tt.loc {
				t.Errorf("loc: want %+v, got %+v", tt.loc, n.GetLoc())
			}
		})
	}
}

func TestParse_keeps_typescript_syntax(t *testing.T) {
	tests := []struct {
		name   string
		source string
		types  []string
	}{
		{"interface", "interface I<T> extends J { a?: T; m(): void; [k: string]: any }",
			[]string{"TSInterfaceDeclaration", "TSInterfaceHeritage", "TSPropertySignature", "TSMethodSignature", "TSIndexSignature"}},
		{"type alias", "type T = { readonly [K in keyof U]-?: U[K] };",
			[]string{"TSTypeAliasDeclaration", "TSMappedType", "TSTypeOperator", "TSIndexedAccessType"}},
		{"expressions", "x as T; y satisfies U; z!; <V>w; f<A>(1); g<B>;",
			[]string{"TSAsExpression", "TSSatisfiesExpression", "TSNonNullExpression", "TSTypeAssertion", "TSTypeParameterInstantiation", "TSInstantiationExpression"}},
		{"declarations", "declare const a: number; declare function f(): void; enum E { A } namespace N {} declare module 'm';",
			[]string{"VariableDeclaration", "TSDeclareFunction", "TSEnumDeclaration", "TSEnumMember", "TSModuleDeclaration"}},
		{"class members", "abstract class C implements I { constructor(private x: number) { } abstract m(): void; o(): void; o() {} }",
			[]string{"TSClassImplements", "TSParameterProperty", "TSAbstractMethodDefinition", "TSEmptyBodyFunctionExpression"}},
		{"imports", "import type { A } from 'a'; import B = require('b'); export = B;",
			[]string{"ImportDeclaration", "TSImportEqualsDeclaration", "TSExternalModuleReference", "TSExportAssignment"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			program, err := estree.Parse(tt.source, estree.Options{TypeScript: true})
			if err != nil {
				t.Fatal(err)
			}
			for _, typ := range tt.types {
				if len(find(program, typ)) == 0 {
					t.Errorf("no %s node", typ)
				}
			}
		})
	}
}

func TestParse_produces_tokens_like_espree(t *testing.T) {
	program, err := estree.Parse("let x = a.default ?? /re/g; `t${1}`; #!x", estree.Options{})
	if err == nil {
		t.Fatal("expected an error for a hashbang that is not at the start")
	}
	program, err = estree.Parse("let x = a.default ?? /re/g; `t${1}`;", estree.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, tok := range program.Tokens {
		got = append(got, tok.Type+":"+tok.Value)
	}
	want := []string{
		"Keyword:let", "Identifier:x", "Punctuator:=", "Identifier:a", "Punctuator:.", "Identifier:default",
		"Punctuator:??", "RegularExpression:/re/g", "Punctuator:;", "Template:`t${", "Numeric:1", "Template:}`", "Punctuator:;",
	}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("want %v\n got %v", want, got)
	}
	regex := program.Tokens[7].Regex
	if regex == nil || regex.Pattern != "re" || regex.Flags != "g" {
		t.Errorf("regex: %+v", regex)
	}
}

func TestParse_splits_greater_than_tokens_in_type_arguments(t *testing.T) {
	program, err := estree.Parse("let x: A<B<C>> = y >> 1;", estree.Options{TypeScript: true})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, tok := range program.Tokens {
		got = append(got, tok.Value)
	}
	want := "let x : A < B < C > > = y >> 1 ;"
	if strings.Join(got, " ") != want {
		t.Errorf("want %q, got %q", want, strings.Join(got, " "))
	}
}

func TestParse_collects_comments(t *testing.T) {
	program, err := estree.Parse("#!/usr/bin/env node\n// line\n/* block */ x;", estree.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range program.Comments {
		got = append(got, fmt.Sprintf("%s:%q@%d", c.Type, c.Value, c.Range[0]))
	}
	want := []string{`Hashbang:"/usr/bin/env node"@0`, `Line:" line"@20`, `Block:" block "@28`}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("want %v, got %v", want, got)
	}

	// typescript-estree does not report the hashbang as a comment
	program, err = estree.Parse("#!/usr/bin/env node\nx;", estree.Options{TypeScript: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(program.Comments) != 0 {
		t.Errorf("want no comments, got %+v", program.Comments)
	}
}

func TestParse_reports_syntax_errors_with_line_and_column(t *testing.T) {
	_, err := estree.Parse("let a = 1;\nlet b = ;", estree.Options{})
	e, ok := err.(*estree.Error)
	if !ok {
		t.Fatalf("want *estree.Error, got %v", err)
	}
	if e.Line != 2 || e.Column != 8 || e.Offset != 19 {
		t.Errorf("want 2:8 at offset 19, got %d:%d at offset %d (%s)", e.Line, e.Column, e.Offset, e.Message)
	}
}

func TestParse_reports_error_positions_in_bytes_and_utf16_code_units(t *testing.T) {
	tests := []struct {
		source   string
		flavor   estree.Flavor
		line     int
		column   int
		offset   int
		column16 int
		offset16 int
	}{
		// "é" is two bytes and one code unit
		{source: "é;\nlet b = ;", flavor: estree.FlavorESTree, line: 2, column: 8, offset: 12, column16: 8, offset16: 11},
		// espree and Babel stop at the second code unit of "𝒜"
		{source: "x = <a\U0001D49C />;", flavor: estree.FlavorESTree, line: 1, column: 7, offset: 7, column16: 7, offset16: 7},
		{source: "é;\nx = <a.\U0001D49C />;", flavor: estree.FlavorBabel, line: 2, column: 8, offset: 12, column16: 8, offset16: 11},
		{source: "x = <\U0001D49C />;", flavor: estree.FlavorBabel, line: 1, column: 6, offset: 6, column16: 6, offset16: 6},
	}
	for _, tt := range tests {
		_, err := estree.Parse(tt.source, estree.Options{JSX: true, Flavor: tt.flavor})
		e, ok := err.(*estree.Error)
		if !ok {
			t.Errorf("%q: want *estree.Error, got %v", tt.source, err)
			continue
		}
		if e.Line != tt.line || e.Column != tt.column || e.Offset != tt.offset || e.Column16 != tt.column16 || e.Offset16 != tt.offset16 {
			t.Errorf("%q: want %d:%d at %d, UTF-16 column %d at %d; got %d:%d at %d, UTF-16 column %d at %d (%s)",
				tt.source, tt.line, tt.column, tt.offset, tt.column16, tt.offset16, e.Line, e.Column, e.Offset, e.Column16, e.Offset16, e.Message)
		}
	}
}

func TestParse_sets_parents_and_walks_in_visitor_key_order(t *testing.T) {
	program, err := estree.Parse("function f(a, b = 1) { return a + b; }", estree.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	ast.Walk(program, func(n ast.Node) bool {
		if n != ast.Node(program) && n.GetParent() == nil {
			t.Errorf("%s has no parent", n.Type())
		}
		order = append(order, n.Type())
		return true
	}, nil)
	want := "Program FunctionDeclaration Identifier Identifier AssignmentPattern Identifier Literal BlockStatement ReturnStatement BinaryExpression Identifier Identifier"
	if strings.Join(order, " ") != want {
		t.Errorf("want %s\n got %s", want, strings.Join(order, " "))
	}
	ret := find(program, "ReturnStatement")[0]
	if ret.GetParent().Type() != "BlockStatement" {
		t.Errorf("parent of ReturnStatement: %s", ret.GetParent().Type())
	}
	if op, ok := find(program, "BinaryExpression")[0].Prop("operator"); !ok || op != "+" {
		t.Errorf("operator: %v", op)
	}
}

func TestParse_uses_typescript_estree_conventions_for_typescript(t *testing.T) {
	program, err := estree.Parse("let x = 1;\n", estree.Options{TypeScript: true})
	if err != nil {
		t.Fatal(err)
	}
	if program.SourceType != "module" {
		t.Errorf("sourceType: want module, got %s", program.SourceType)
	}
	if program.Range != (ast.Range{0, 11}) {
		t.Errorf("program range: want [0,11], got %v", program.Range)
	}
	data, err := estree.MarshalJSON(program, estree.FlavorTSESTree)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"decorators":[]`) {
		t.Errorf("typescript-estree JSON should have decorators: %s", data)
	}
	data, err = estree.MarshalJSON(program, estree.FlavorESTree)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), `"decorators"`) {
		t.Errorf("espree JSON should not have decorators: %s", data)
	}
}
