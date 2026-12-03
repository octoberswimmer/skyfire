# Skyfire

A fast JavaScript/TypeScript parser library for Go, forked from [esbuild](https://github.com/evanw/esbuild).

## Why Skyfire?

Skyfire exposes esbuild's internal JavaScript parser as a public Go API. This enables:

- **AST access**: Full access to the parsed JavaScript/TypeScript AST
- **Speed**: Leverages esbuild's extremely fast parser
- **ES6+ support**: Handles modern JavaScript including modules, decorators, and class fields
- **Error reporting**: Detailed parse errors with line and column numbers

## Use Cases

- Static analysis of JavaScript/TypeScript code
- Extracting metadata from ES6 modules (imports, exports, decorators)
- Building development tools that need to understand JS/TS structure

## Installation

```bash
go get github.com/octoberswimmer/skyfire
```

## Usage

```go
package main

import (
    "fmt"
    "github.com/octoberswimmer/skyfire/parser"
)

func main() {
    source := `
        import { foo } from 'bar';
        export default class MyClass {
            @api myProperty;
        }
    `

    ast, err := parser.Parse(source, parser.Options{})
    if err != nil {
        fmt.Printf("Parse error: %v\n", err)
        return
    }

    // Access imports, exports, classes, decorators, etc.
    for _, imp := range ast.Imports {
        fmt.Printf("Import: %s\n", imp.Path)
    }
}
```

## ESTree

The `estree` package parses JavaScript, JSX and TypeScript into
[ESTree](https://github.com/estree/estree), the AST format that ESLint rules
work on. For JavaScript the tree matches what
[espree](https://github.com/eslint/js/tree/main/packages/espree) produces;
for TypeScript it matches
[`@typescript-eslint/typescript-estree`](https://typescript-eslint.io/packages/typescript-estree).

```go
import (
    "fmt"

    "github.com/octoberswimmer/skyfire/estree"
    "github.com/octoberswimmer/skyfire/estree/ast"
)

program, err := estree.Parse(source, estree.Options{TypeScript: true, JSX: true})
if err != nil {
    // err is an *estree.Error with Line, Column and Offset (bytes) and
    // Column16 and Offset16 (UTF-16 code units, as JavaScript parsers count)
}
ast.Walk(program, func(n ast.Node) bool {
    if call, ok := n.(*ast.CallExpression); ok {
        fmt.Println(call.Range, call.Loc.Start.Line, call.Callee.Type())
    }
    return true
}, nil)
```

- Every node has `Range` (offsets in UTF-16 code units, as in JavaScript
  strings), `Loc` (1-based line, 0-based column in UTF-16 code units) and
  `Parent`.
- `Program.Tokens` and `Program.Comments` hold the tokens and comments in the
  form espree and typescript-estree produce them.
- The node types in package `estree/ast` are generated from the
  typescript-eslint AST specification. JavaScript nodes carry the TypeScript
  properties of that specification (for example `Identifier.TypeAnnotation`),
  and TypeScript syntax is present as `TS*` nodes.
- `EachChild` visits children in the order of `@typescript-eslint/visitor-keys`;
  `ast.ESTreeVisitorKeys` and `ast.TSESTreeVisitorKeys` hold the key lists of
  `eslint-visitor-keys` and `@typescript-eslint/visitor-keys`. `Prop(name)`
  returns a property by its ESTree name.
- The reference parsers are those of Salesforce Code Analyzer 5.17.0
  (`@salesforce/plugin-code-analyzer`, with
  `@salesforce/code-analyzer-eslint-engine` 0.48.0): ESLint 9.39.5, espree
  10.4.0 with acorn 8.18.0 and acorn-jsx 5.3.2, `@babel/eslint-parser`
  7.25.9 (the copy `@salesforce/eslint-config-lwc` loads, which Code
  Analyzer uses for `.js` files) with `@babel/core` 7.26.10 and
  `@babel/parser` 7.29.15, and `@typescript-eslint/typescript-estree` 8.74.0
  (the copy `@typescript-eslint/parser` loads) with TypeScript 5.9.3. The
  files under `estree/testdata/reference*` were written with these
  versions.
- `Options.Flavor` selects the conventions of espree or typescript-estree.
  By default JavaScript uses espree's and TypeScript uses typescript-estree's.
  The flavors differ in the TypeScript properties written by
  `estree.MarshalJSON`, the Program range (with typescript-estree's it
  covers the whole text; with espree's it starts at the first statement and
  ends at the last token), `sourceType`, the classification of some tokens
  and whether a `#!` line is a comment.
- `Options.SourceType` is `"module"` (the default), `"script"` or
  `"commonjs"`. As in espree, a commonjs source is a script in which
  `return` may appear outside functions, and `Program.SourceType` is
  `"commonjs"`. Scripts and commonjs sources reject `import` and `export`
  statements, `import.meta` and top-level `await`, and allow HTML-like
  comments (`<!--`, `-->`), which appear as `Line` comments. Modules reject
  `return` outside functions (except with typescript-estree and Babel
  conventions, which allow it) and read `<!--` and `-->` as operators, as
  acorn does. The typescript-estree flavor never treats them as comments,
  as TypeScript does not. For TypeScript,
  `Program.SourceType` is `"module"` for `"module"` and `"script"` otherwise,
  whether or not the file has `import` or `export` statements, as
  `@typescript-eslint/parser` reports it; the Babel flavor reports
  `"script"` for `"script"` and `"commonjs"`, as `@babel/parser` does.
- `estree.FlavorBabel` produces the tree that `@babel/eslint-parser` produces
  for JavaScript with the options Salesforce Code Analyzer passes to it (from
  `@salesforce/eslint-config-lwc`, with `@babel/preset-react` added). Set
  `JSX: true` with it, since those options enable JSX in every JavaScript
  file. It differs from espree's conventions in these ways:
  - Classes and class members have a `decorators` property when they have
    decorators, and their range starts at the first decorator.
  - The Program range starts at the first statement, but its `loc.start`
    column is always 0; it ends at the end of the source, or at the last
    token when the last comment comes after that token.
  - `let` and `yield` tokens are `Identifier` tokens; a template token's
    value holds the cooked string instead of the raw text; a BigInt token's
    value has no numeric separators; a JSX attribute string is a `String`
    token.
  - JSX numeric entities are decoded with `String.fromCodePoint`, so code
    points above U+FFFF are kept.
  - `ImportExpression` has an `attributes` property equal to `options`, and
    `JSXOpeningFragment` has no `attributes` or `selfClosing`.
  - The member and call expressions of an unparenthesized decorator such as
    `@a.b()` have no `optional` property in `MarshalJSON` output.
  - A `#!` line is a `Line` comment, as ESLint turns it into one before it
    calls the parser.
  - The parser rejects decorators before `export`, parameter decorators,
    `accessor` fields, `assert` import attributes, `import defer`,
    `import source`, and HTML-like comments, which this Babel configuration
    rejects, and accepts `super` outside methods, which it allows.
  - Identifier tokens with escape sequences hold the decoded name, as in
    espree; a backslash followed by U+2028 or U+2029 in a string or template
    does not start a new line in locations, as in Babel.
- The espree flavor rejects what acorn does not support: decorators,
  `accessor` fields, `assert` import attributes, `import defer` and
  `import source`. In scripts it accepts decimal literals with a leading
  zero and a digit 8 or 9 followed by a fraction or exponent, such as
  `019.5`, as espree does. It also rejects `using` declarations directly in a
  `switch` case and, in scripts, at the top level, as acorn 8.18 does, and
  `>` and `}` in JSX text and JSX spread children, as acorn-jsx does, and gives a `JSXText` whose raw text ends in
  `n` a `bigint` property in `MarshalJSON` output, as acorn's literal parser
  does.
- With the espree and Babel flavors, `Parse` reports the early errors that
  espree and `@babel/eslint-parser` report, so a file that they reject is
  rejected here too:
  - In strict mode code (all of a module, code under a `"use strict"`
    directive, and classes): `with` statements, legacy octal literals and
    escape sequences, the reserved words `implements`, `interface`, `let`,
    `package`, `private`, `protected`, `public`, `static` and `yield` used
    as names, `eval` and `arguments` as binding names or assignment
    targets, duplicate parameters, function declarations as the body of an
    `if` statement or a label, duplicate function declarations in a block,
    `for`-`in` initializers and `delete` of an identifier. Scripts keep the
    sloppy mode rules, including those of Annex B.
  - In any code: duplicate parameters of arrow functions, methods and
    functions with non-simple parameters, `"use strict"` in a function
    with non-simple parameters, legacy octal escape sequences in untagged
    templates, invalid assignment targets (including an assignment such as
    `a = 0` as the target of a `for`-`in` or `for`-`of` loop, a rest
    element with a default value, as in `[...x = 1] = y`, and a rest
    element followed by a comma in an array or object assignment pattern,
    as in `({...a, b} = c)`, and a parenthesized assignment as an element
    or property value of an assignment pattern, as in `[(x = 1)] = y`),
    a setter with a rest parameter, `break` and `continue` without a
    target, duplicate labels, `new.target` outside functions, optional
    chains in `new` expressions, undeclared private names, `arguments` in
    class field initializers and static blocks, duplicate `__proto__`
    properties, and `var` declarations that conflict with a `let`, `const`,
    `class` or block-level function declaration of an enclosing block, with
    a `let` or `const` declaration in a `for` loop head or with a
    destructured `catch` parameter, and `let`, `const`, `class` and
    function declarations in the body of a `catch` clause that declare a
    name of its parameter.
  - In modules: `await` as a name, duplicate exported names, exports of
    undeclared names, and top-level function declarations that conflict
    with other function or `var` declarations.
  - The Babel flavor also rejects JSX numeric entities above U+10FFFF, for
    which Babel throws a RangeError, and, as Babel does, accepts `eval` and
    `arguments` as class names and treats the function declarations of a
    static block as `var` declarations.
  - Regular expression literals: the espree flavor validates the pattern
    and the flags as acorn's regular expression validator does with
    ecmaVersion 2026, including the sloppy grammar of Annex B without the
    `u` and `v` flags, named groups, lookbehind, modifiers, duplicate named
    groups in alternatives, Unicode property escapes (with acorn's list of
    property names and values) and the class set syntax of the `v` flag.
    `internal/js_parser/estree_regexp.go` is a port of acorn's validator
    (MIT License, copyright notice kept in the file). The Babel flavor
    checks only the flags, as `@babel/parser` does: unknown flags,
    duplicate flags and `u` with `v`. The typescript-estree flavor accepts
    any flags and patterns, as typescript-estree does: TypeScript reports
    regular expression errors in its checker, not as parse diagnostics.
- The typescript-estree flavor reports the errors that typescript-estree
  throws for and esbuild's parse pass does not report: legacy octal
  literals and escape sequences in any code, `for`-`in` initializers,
  optional chains in `new` expressions, `++`, `--` and `=` with an operand
  that cannot be assigned to, and the checks of typescript-estree's
  `checkModifiers` and `checkSyntaxError` (modifiers on type members, index
  signatures, type parameters, methods and constructors; repeated
  accessibility modifiers; parameter properties outside constructor
  implementations; decorators on overloads, index signatures and the
  parameters of class expressions; `declare` functions with bodies, async
  or generator; definite assignment assertions and initializers in ambient
  and `using` declarations; abstract members with bodies or initializers;
  `implements` on interfaces; `import type` aliases; type annotations and
  invalid targets in `for`-`in` and `for`-`of`; empty type parameter and
  type argument lists) and TypeScript parse diagnostics such as a function
  type in a union without parentheses, a private name in an optional
  chain, an instantiation expression followed by a property access, a
  `this` parameter that is optional or has an initializer (in functions,
  methods, signatures and function types), `this` as a rest parameter or
  in a pattern of an arrow function's parameters, `?` after the name of
  an accessor, a pattern as the argument of an object rest element of
  arrow function parameters (`({...{a}}) => 1`), a private name as an
  operand other than the left side of `in`, `new import.meta` and `let` at
  the start of a `for`-`in` left side. Since typescript-estree 8.68 it also
  reports `import.` followed by a name other than `meta` or `defer` (including
  `import.source(...)`), `import.defer` that is not called, deferred
  default and named imports, and a definite assignment assertion on an
  abstract property, on a property without a type annotation or on a
  property with an initializer. `import defer * as ns` and `import.defer()`
  have `phase: "defer"`.
- The typescript-estree flavor accepts what TypeScript's parser accepts
  and reports only in its checker, where esbuild's parse pass reports an
  error, and produces typescript-estree's tree for it: redeclared names,
  declarations in single-statement positions, `using` in switch cases and
  `await using` outside async functions, `await` and `yield` followed by
  an operand in any function and in parameters, `await`, `yield`, `let`,
  `eval` and `arguments` as names, `this` as the name of an arrow function
  parameter, `this` and rest parameters that are not last, have a trailing
  comma or an initializer (which typescript-estree leaves out), rest
  elements of binding patterns that are not last or have an initializer
  (an object rest element `...a = 1` has the initializer in the
  RestElement's `value`, as an AssignmentPattern; an array rest element
  `...a = 1` is an AssignmentPattern that starts at `...`), `...a: b` in
  an object binding pattern and in an object of arrow function parameters,
  as in `({...a: T}) => 1` (a RestElement whose argument is `a`; in an
  object literal or assignment pattern it is rejected with TypeScript's
  "',' expected."), private names as the keys of object literal
  properties and methods and of object binding and assignment pattern
  properties (`{ #a: 1, get #b() {} }`, `let { #c: d } = e`),
  parenthesized assignments in assignment patterns, as in
  `[(a = 1)] = b` (kept as AssignmentExpression nodes), `?` and `!` after
  the name of an object literal method (`{ m?() {} }` has
  `optional: true`; the `!` is not in the tree), `{a = 1}`
  outside patterns, `??` mixed with `||` and `&&` (with the precedence of
  `||`), any name after `new.`,
  `super` anywhere, `delete` of a private name, private names as
  expressions, two constructors, getter, setter and generator
  constructors, accessors with any number of parameters, static
  `prototype` members, `#constructor`, `declare` on private fields,
  decorators on static blocks, modifiers in any order and repeated
  `abstract`, `return` in static blocks and namespaces, `for await` in
  any function, keywords in local export lists, duplicate import
  attributes, a trailing comma in type arguments, `a?.<T>` before a
  template, accessor signature bodies, `interface` and `declare` as
  identifiers, `module "a" {}` without `declare` and namespaces in
  single-statement positions. It also parses the JSDoc types that
  TypeScript accepts in `.ts` files (`?T`, `T?`, `!T`, `T!`, `*`, `?` as a
  type argument or before `,`, `)`, `}`, `>`, `=` or `|`, and `Array.<T>`)
  into `TSJSDocNullableType`, `TSJSDocNonNullableType`, `TSJSDocAllType`
  and `TSJSDocUnknownType` nodes with typescript-estree's properties (`id`,
  `postfix` and a `typeAnnotation` wrapper with its range) and tokens.
  These node types are not in the AST specification or in
  `@typescript-eslint/visitor-keys`; `estree/internal/gen` adds them,
  `ast.TSESTreeVisitorKeys` has no entry for them, and `EachChild` visits
  `typeAnnotation`, as ESLint's fallback for unknown node types does.
  It accepts repeated and reordered `export`, `declare`, `abstract`,
  `async` and `default` modifiers before a declaration (`export export class
  C {}`, `declare export default class {}`), with the export statement
  starting at the first modifier and the declaration where
  typescript-estree starts it, and import, import-equals and export
  declarations in any statement position and in namespaces. It also
  accepts private names as enum members, `import(x)` types with a
  non-string argument (`TSImportType` then has no `source`), labeled rest
  tuple elements, `?` and `...` on index signature parameters, `this`
  parameters in any position, U+0085 and U+200B as whitespace, and
  `global { ... }` without `declare` (a `TSModuleDeclaration` of kind
  `"global"`). It sets `directive` on the string literal statements at the
  start of a `TSModuleBlock`, and keeps a parenthesized optional chain
  before `!`, as in `(foo?.bar)!.baz`, as its own `ChainExpression` inside
  the `TSNonNullExpression`. It rejects a comma after a mapped type, `;`
  between enum members, reserved words in import aliases,
  `declare module A.B;`, `import source`, and white space or a comment
  between `<` and `/` of a JSX closing tag, which espree and Babel accept.
- In every flavor a JSX element or fragment in braces as an attribute
  value (`foo={<a />}`) is a `JSXExpressionContainer` holding the element,
  and an element without braces (`foo=<a />`) is the value itself.
- All flavors accept `await using` declarations in the head of a `for`
  loop with an initializer, as espree, Babel and typescript-estree do;
  esbuild's normal parse accepts them only in `for`-`of` loops.
- The espree and Babel flavors accept the identifier characters of
  Unicode 17, as acorn 8.18 and `@babel/parser` 7.29 do; esbuild's tables
  and the typescript-estree flavor use the older Unicode version of
  TypeScript 5.9. In JSX names they accept only characters up to U+FFFF,
  as acorn-jsx and Babel read JSX names one UTF-16 code unit at a time; for
  a character above U+FFFF that can start an identifier they report the
  error at its second code unit, and so does `Parse`. The error's byte
  `Offset` is then one byte into the character, and `Column16` and
  `Offset16` give the code unit that espree and Babel report.
- `MarshalJSON` writes a lone surrogate in a string value, such as the
  value of `"\uD800"`, as a `\uXXXX` escape, so a JSON reader gets the
  same string as from the reference parsers.
- With `TypeScript: false` the typescript-estree flavor parses
  JavaScript, while typescript-estree parses `.js` files with TypeScript's
  JavaScript dialect, which accepts type annotations and declarations but
  not type arguments in expressions.

  The messages use esbuild's wording where esbuild has a message for the
  error, and typescript-estree's or TypeScript's wording for the errors of
  the typescript-estree flavor. The position is the one the reference
  parser of the flavor reports where that was practical to match.

The parser is esbuild's lexer and parser run in a mode that records what
ESTree needs. Only esbuild's parse pass runs; the visit pass, which lowers
syntax and folds constants, does not, so the tree reflects the source as
written. esbuild reports several early errors, including the strict mode
errors, in its visit pass; in ESTree mode a check of the finished tree
(`internal/js_parser/estree_validate.go` and `estree_validate_ts.go`)
reports them instead. In this mode the lexer records every token and
comment, reads every identifier character after a regular expression as a
flag (the check of the tree validates the flags), the parser
records where each node ends and which expressions are parenthesized, and
TypeScript types and declarations, which the normal parse skips, are parsed
into nodes. The `parser` package is not affected.

`estree/testdata/dump-estree.js` prints the ESTree that espree,
typescript-estree or (with `--parser babel`) `@babel/eslint-parser` produces
for a file, and `go run ./estree/internal/compare` compares that output with
this package's output, file by file. The tests in `estree/estree_test.go`
compare the files in `estree/testdata/samples` with the stored output of
espree and typescript-estree in `estree/testdata/reference`, and the
JavaScript files in `estree/testdata/samples` and
`estree/testdata/babel-samples` with the stored output of
`@babel/eslint-parser` in `estree/testdata/reference-babel`. The files in
`estree/testdata/early-errors` each hold one early error, or code that only
some source types reject; their espree output as a module and as a script
and their `@babel/eslint-parser` output, tree or error, are stored in
`estree/testdata/reference-early-errors`. The TypeScript files in
`estree/testdata/ts-errors` each hold one error that typescript-estree
throws for, or, for the files named `ok-*.ts`, code that typescript-estree
accepts and esbuild's parse pass rejects, with typescript-estree's output
in `estree/testdata/reference-ts-errors`.

## CSSTree

The `csstree` package parses CSS into the syntax tree of
[CSSTree](https://github.com/csstree/csstree), the tree that
[`@eslint/css`](https://github.com/eslint/css) gives ESLint rules. The
reference versions are those of Salesforce Code Analyzer 5.16.0 and 5.17.0:
`@eslint/css` 0.9.0 with `@eslint/css-tree` 3.6.9, with Code Analyzer's
language options (`tolerant: true`).

```go
import "github.com/octoberswimmer/skyfire/csstree"

sheet, comments := csstree.Parse(source, csstree.Options{})
csstree.Walk(sheet, func(n csstree.Node) bool {
    if d, ok := n.(*csstree.Declaration); ok {
        fmt.Println(d.Property, d.GetLoc().Start.Line)
    }
    return true
}, nil)

value, err := csstree.ParseValue("1px solid var(--slds-g-color-border-1)")
text := csstree.Generate(value)
```

- `Parse` returns the `StyleSheet` and the comments as `@eslint/css`
  collects them. In tolerant mode a parse never fails: the parts that do
  not parse become `Raw` nodes, as in CSSTree.
- `ParseValue` parses text as CSSTree's `parse(text, {context: "value",
  positions: true})` does, and returns CSSTree's error where CSSTree
  throws. `Generate` is CSSTree's `generate()` in its default mode.
- Node types have CSSTree's names and properties. Every node has `Loc`
  (offsets in UTF-16 code units, 1-based lines and columns, with `\n`,
  `\r\n`, `\r` and `\f` as line breaks, as CSSTree counts them) or no
  location where CSSTree gives none (descendant combinators). `Prop(name)`
  returns a property by its CSSTree name, `EachChild` visits children in the
  order of `@eslint/css`'s visitor keys (`csstree.VisitorKeys`), and
  `json.Marshal` writes a node as `JSON.stringify` writes CSSTree's
  `toPlainObject` output, without `loc.source`.
- The tokens come from esbuild's CSS lexer, with comments as tokens of their
  own and the token types of CSSTree's tokenizer where they differ (an
  unterminated string includes its line break, or is a string token at the
  end of the input; a backslash before the end of the input is a
  delimiter). Selector lists are parsed with esbuild's selector parser
  (`internal/css_parser`, `ParseSelectorsForCSSTree`), which, for package
  csstree only, accepts what CSSTree accepts and esbuild rejects: `&` before
  a type selector, hash selectors that start with a digit, consecutive
  combinators (`>>>`) and `/deep/`. The rest of the tree is built with the
  procedures of CSSTree's parser (style sheets, rules, blocks, at-rules,
  declarations, `Raw` fallbacks, the value recognizer with `var()` and
  `expression()`, attribute and pseudo-class selectors, `An+B`, and the
  preludes of `@media`, `@container`, `@supports`, `@layer`, `@nest`,
  `@scope`, `@page` and `@import` with their media queries, conditions,
  features, ranges and ratios), ported from
  CSSTree, whose license (MIT) is in `csstree/LICENSE-csstree`; the visitor
  keys and the parse options come from `@eslint/css` (Apache-2.0,
  `csstree/LICENSE-eslint-css`).
- The `@keyframes` block selectors (`from`, `to`, percentages), which
  esbuild's selector parser rejects, are read as CSSTree reads them.
- CSSTree's quirks are kept where they change the tree: a range with `=`,
  such as `(width = 600px)`, is a `GeneralEnclosed` (CSSTree does not
  consume the `=`, so the term after it does not parse), and a parse that
  falls back after reaching the end of the input keeps the end of the input
  as its position (CSSTree's token stream does not clear its end flag when
  it moves back), so in `@container card (width > 1px` with no closing
  parenthesis the prelude ends after the `(`.
- SCSS is parsed as `@eslint/css` parses it, as CSS with `Raw` nodes; the
  corpus below matches, but SCSS is not a goal of the package.

`csstree/testdata/dump-csstree.js` writes the reference JSON of
`@eslint/css` for CSS files (`--out DIR --root DIR file...`) and the value
parses and `generate()` output of a JSON list of values (`--values FILE`),
with the installed packages named by `CSSTREE_NODE_MODULES`.
`go run ./csstree/internal/compare -ref DIR -root DIR -list FILE` compares
the package's trees with such references, and with `-values FILE
-values-ref FILE` its value parses. With `--preludes FILE` it writes
CSSTree's `generate()` of each node of the file's at-rule preludes. The
samples in `csstree/testdata/samples`, the values in
`csstree/testdata/values.json` and the generated preludes of
`csstree/testdata/samples/at-rule-preludes.css` are compared in the
package's tests.

Corpus comparisons, every node, property, location and comment:

- 548 `.css` files of lwc-recipes, dreamhouse-lwc, ebikes-lwc,
  design-system-react, Nonprofit-Success-Pack, NebulaLogger, sldsx and
  aura (forcedotcom/aura, without vendored ckeditor and generated docs):
  548 identical.
- 169 `.scss` files of sldsx: 169 identical.
- 1499 `.css` files of npm packages (under 300 KB, minified files left
  out): 1499 identical.
- The 14706 distinct declaration values of these files in the value
  context: 14388 trees and `generate()` outputs identical and 318 errors
  identical (message, offset, line and column).

## HTML

The `eshtml` package parses HTML into the tree that
[`@html-eslint/parser`](https://github.com/yeonjuan/html-eslint) 0.34.0
gives ESLint: a port of es-html-parser 1.0.0-alpha.8 and of
`@html-eslint/parser`'s `parseForESLint` (both MIT; the license texts are in
`eshtml/LICENSE-es-html-parser` and `eshtml/LICENSE-html-eslint-parser`), as
installed with Salesforce Code Analyzer 5.16.0 and 5.17.0.

```go
import "github.com/octoberswimmer/skyfire/eshtml"

program, err := eshtml.Parse(source)
```

- `Parse` returns the `Program` (the `Document` in `Body`, the tokens
  without the comment tokens, and the comments as `CommentContent` entries)
  or `*eshtml.Error` with es-html-parser's message where it throws.
- es-html-parser is not an HTML5 parser, and the port keeps its behavior:
  tag names are lowercased, a close tag closes the current element only
  when the names match, elements are never closed implicitly, a fixed list
  of void elements and any start tag ending in `/>` have no content, `/`
  ends an unquoted attribute value and the attribute list, only `script`
  and `style` hold raw text, tags inside `<![CDATA[` are parsed, and
  character references are not decoded.
- Ranges are UTF-16 offsets, lines are counted as acorn counts them
  (`\r\n`, `\n`, `\r`, U+2028, U+2029) and columns are 0-based. Locations
  come from a table of line starts, so a parse takes linear time, where
  es-html-parser rescans the source for each location.
- Node types have `Type()`, `GetRange()`, `GetLoc()`, `GetParent()` (set
  along the visitor keys, as ESLint sets `parent`), `EachChild` in the
  order of `eshtml.VisitorKeys` and `Prop(name)`; `json.Marshal` of a
  `Program` gives `JSON.stringify` of the JavaScript tree.
- Template engine syntax (`templateEngineSyntax`) is not supported;
  Salesforce Code Analyzer does not set it.

`eshtml/testdata/dump-html.js` writes the reference JSON (with
`ESHTML_NODE_MODULES`), and `go run ./eshtml/internal/compare` compares
with it. On the 1,269 HTML, `.htm` and `.cmp` files of the same Salesforce
projects and 78 further HTML files under 400 KB, every tree, token and
comment is identical.

## License

MIT License - see [LICENSE.md](LICENSE.md)

`csstree` contains code ported from CSSTree (MIT,
`csstree/LICENSE-csstree`) and data from `@eslint/css` (Apache-2.0,
`csstree/LICENSE-eslint-css`); `eshtml` contains code ported from
es-html-parser and `@html-eslint/parser` (MIT, `eshtml/LICENSE-*`).

## Acknowledgments

This project is a fork of [esbuild](https://github.com/evanw/esbuild) by Evan Wallace.
The core parser code is from esbuild with modifications to expose it as a public API.
