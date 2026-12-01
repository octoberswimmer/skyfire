package js_parser

// This file holds the checks of the typescript-estree flavor that follow
// typescript-estree's own checks (checkSyntaxError and checkModifiers in
// its check-syntax-errors.ts and check-modifiers.ts) and TypeScript parse
// diagnostics that esbuild's parse pass does not report. The messages are
// typescript-estree's and TypeScript's.

import (
	"fmt"

	"github.com/octoberswimmer/skyfire/estree/ast"
)

var tsModifierWords = map[string]bool{
	"abstract":  true,
	"accessor":  true,
	"async":     true,
	"const":     true,
	"declare":   true,
	"default":   true,
	"export":    true,
	"in":        true,
	"out":       true,
	"override":  true,
	"private":   true,
	"protected": true,
	"public":    true,
	"readonly":  true,
	"static":    true,
}

// leadingModifiers returns the modifier keyword tokens at the start of n,
// after its decorators and before the UTF-16 offset limit.
func (v *estValidator) leadingModifiers(n ast.Node, decorators []ast.Node, limit int) []ast.Token {
	start := n.GetRange()[0]
	if len(decorators) > 0 {
		start = decorators[len(decorators)-1].GetRange()[1]
	}
	var out []ast.Token
	for i := v.tokenIndexFrom(start); i < len(v.tokens) && v.tokens[i].Range[0] < limit; i++ {
		t := v.tokens[i]
		if (t.Type != "Keyword" && t.Type != "Identifier") || !tsModifierWords[t.Value] {
			break
		}
		out = append(out, t)
	}
	return out
}

// tokenIndexFrom returns the index of the first token that starts at or
// after the UTF-16 offset.
func (v *estValidator) tokenIndexFrom(offset int) int {
	lo, hi := 0, len(v.tokens)
	for lo < hi {
		mid := (lo + hi) / 2
		if v.tokens[mid].Range[0] < offset {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	return lo
}

func (v *estValidator) errorAtToken(t ast.Token, text string) {
	v.errorAt(v.est.fromOffset16(t.Range[0]), text)
}

// tsMember describes a class member, type member or parameter property
// for the modifier checks.
type tsMemberKind uint8

const (
	tsMemberProperty tsMemberKind = iota // property declaration or accessor property
	tsMemberMethod                       // method or accessor
	tsMemberConstructor
	tsMemberPropertySignature
	tsMemberMethodSignature
	tsMemberIndexSignature
	tsMemberParameter
)

func (v *estValidator) tsModifiers(n ast.Node, kind tsMemberKind, decorators []ast.Node, limit int) {
	modifiers := v.leadingModifiers(n, decorators, limit)
	_, inClass := n.GetParent().(*ast.ClassBody)
	for i, m := range modifiers {
		if m.Value != "readonly" {
			switch kind {
			case tsMemberPropertySignature, tsMemberMethodSignature:
				v.errorAtToken(m, fmt.Sprintf("'%s' modifier cannot appear on a type member", m.Value))
				return
			case tsMemberIndexSignature:
				if m.Value != "static" || !inClass {
					v.errorAtToken(m, fmt.Sprintf("'%s' modifier cannot appear on an index signature", m.Value))
					return
				}
			}
		}
		if m.Value == "readonly" {
			switch kind {
			case tsMemberProperty, tsMemberPropertySignature, tsMemberIndexSignature, tsMemberParameter:
			default:
				v.errorAtToken(m, "'readonly' modifier can only appear on a property declaration or index signature.")
				return
			}
		}
		if m.Value == "declare" && inClass && kind != tsMemberProperty {
			v.errorAtToken(m, "'declare' modifier cannot appear on class elements of this kind.")
			return
		}
		if m.Value == "abstract" && kind != tsMemberProperty && kind != tsMemberMethod {
			v.errorAtToken(m, "'abstract' modifier can only appear on a class, method, or property declaration.")
			return
		}
		switch m.Value {
		case "public", "private", "protected":
			for _, other := range modifiers[i+1:] {
				switch other.Value {
				case "public", "private", "protected":
					v.errorAtToken(other, "Accessibility modifier already seen.")
					return
				}
			}
		}
	}
	if kind == tsMemberParameter && len(modifiers) > 0 {
		// A parameter property is only allowed in a constructor
		// implementation
		fn := n.GetParent()
		method, _ := fn.GetParent().(*ast.MethodDefinition)
		if _, hasBody := fn.(*ast.FunctionExpression); !hasBody || method == nil || method.Kind != "constructor" {
			v.errorAtToken(modifiers[0], "A parameter property is only allowed in a constructor implementation.")
		}
	}
}

// paramDecorators reports decorators on the parameters of a function that
// is not a method, constructor or setter implementation of a class
// declaration, which is where TypeScript allows them.
func (v *estValidator) paramDecorators(fn ast.Node, params []ast.Node) {
	allowed := false
	if method, ok := fn.GetParent().(*ast.MethodDefinition); ok && method.Kind != "get" {
		if body, ok := method.GetParent().(*ast.ClassBody); ok {
			_, allowed = body.GetParent().(*ast.ClassDeclaration)
		}
	}
	for _, param := range params {
		decorators, _ := param.Prop("decorators")
		list, _ := decorators.([]ast.Node)
		if len(list) == 0 {
			continue
		}
		name := param
		if pp, ok := param.(*ast.TSParameterProperty); ok {
			name = pp.Parameter
		}
		if id, ok := name.(*ast.Identifier); !allowed || (ok && id.Name == "this") {
			v.error(list[0], "Decorators are not valid here.")
			return
		}
	}
}

// tsChecks reports the errors that typescript-estree reports for n and
// esbuild's parse pass does not.
func (v *estValidator) tsChecks(n ast.Node) {
	switch n := n.(type) {
	case *ast.TSPropertySignature:
		v.tsModifiers(n, tsMemberPropertySignature, nil, n.Key.GetRange()[0])
	case *ast.TSMethodSignature:
		v.tsModifiers(n, tsMemberMethodSignature, nil, n.Key.GetRange()[0])
		v.thisParams(n.Params)
	case *ast.TSIndexSignature:
		if i := v.tokenIndex(n.Range[0]); i >= 0 && v.tokens[i].Value == "@" {
			v.errorAtToken(v.tokens[i], "Decorators are not valid here.")
			return
		}
		v.tsModifiers(n, tsMemberIndexSignature, nil, n.Range[1])
	case *ast.PropertyDefinition:
		v.tsModifiers(n, tsMemberProperty, n.Decorators, n.Key.GetRange()[0])
		v.definiteProperty(n, n.Key, n.Definite, false, n.TypeAnnotation, n.Value)
	case *ast.AccessorProperty:
		v.tsModifiers(n, tsMemberProperty, n.Decorators, n.Key.GetRange()[0])
		v.definiteProperty(n, n.Key, n.Definite, false, n.TypeAnnotation, n.Value)
	case *ast.TSAbstractAccessorProperty:
		v.tsModifiers(n, tsMemberProperty, n.Decorators, n.Key.GetRange()[0])
		if n.Value != nil {
			v.error(n.Value, "Abstract property cannot have an initializer.")
		}
		v.definiteProperty(n, n.Key, n.Definite, true, n.TypeAnnotation, n.Value)
	case *ast.TSAbstractPropertyDefinition:
		v.tsModifiers(n, tsMemberProperty, n.Decorators, n.Key.GetRange()[0])
		if n.Value != nil {
			v.error(n.Value, "Abstract property cannot have an initializer.")
		}
		v.definiteProperty(n, n.Key, n.Definite, true, n.TypeAnnotation, n.Value)
	case *ast.MethodDefinition:
		kind := tsMemberMethod
		if n.Kind == "constructor" {
			kind = tsMemberConstructor
		}
		v.tsModifiers(n, kind, n.Decorators, n.Key.GetRange()[0])
		if _, overload := n.Value.(*ast.TSEmptyBodyFunctionExpression); overload && len(n.Decorators) > 0 && n.Kind == "method" {
			v.error(n.Decorators[0], "A decorator can only decorate a method implementation, not an overload.")
		}
	case *ast.TSAbstractMethodDefinition:
		kind := tsMemberMethod
		if n.Kind == "constructor" {
			kind = tsMemberConstructor
		}
		v.tsModifiers(n, kind, n.Decorators, n.Key.GetRange()[0])
		if len(n.Decorators) > 0 {
			if n.Kind == "method" {
				v.error(n.Decorators[0], "A decorator can only decorate a method implementation, not an overload.")
			} else {
				v.error(n.Decorators[0], "Decorators are not valid here.")
			}
		}
		if _, hasBody := n.Value.(*ast.FunctionExpression); hasBody {
			if n.Kind == "get" || n.Kind == "set" {
				v.error(n.Key, "An abstract accessor cannot have an implementation.")
			} else {
				v.error(n.Key, fmt.Sprintf("Method '%s' cannot have an implementation because it is marked abstract.", v.text(n.Key)))
			}
		}
	case *ast.TSParameterProperty:
		limit := n.Range[1]
		if n.Parameter != nil {
			limit = n.Parameter.GetRange()[0]
		}
		v.tsModifiers(n, tsMemberParameter, n.Decorators, limit)
	case *ast.FunctionDeclaration:
		if i := v.tokenIndex(n.Range[0]); i >= 0 && v.tokens[i].Value == "declare" {
			v.error(n, "An implementation cannot be declared in ambient contexts.")
		}
		v.paramDecorators(n, n.Params)
		v.thisParams(n.Params)
	case *ast.FunctionExpression:
		v.paramDecorators(n, n.Params)
		v.thisParams(n.Params)
	case *ast.TSEmptyBodyFunctionExpression:
		v.paramDecorators(n, n.Params)
		v.thisParams(n.Params)
	case *ast.TSDeclareFunction:
		switch {
		case n.Declare && n.Async:
			v.error(n, "'async' modifier cannot be used in an ambient context.")
		case n.Declare && n.Generator:
			v.error(n, "Generators are not allowed in an ambient context.")
		case !n.Declare && n.Generator:
			v.error(n, "A function signature cannot be declared as a generator.")
		}
		v.thisParams(n.Params)
	case *ast.ArrowFunctionExpression:
		v.thisParams(n.Params)
	case *ast.TSFunctionType:
		v.thisParams(n.Params)
	case *ast.TSConstructorType:
		v.thisParams(n.Params)
	case *ast.TSCallSignatureDeclaration:
		v.thisParams(n.Params)
	case *ast.TSConstructSignatureDeclaration:
		v.thisParams(n.Params)
	case *ast.VariableDeclaration:
		v.tsVariableDeclaration(n)
	case *ast.ForInStatement:
		v.tsForInOf(n.Left, "for...in")
	case *ast.ForOfStatement:
		v.tsForInOf(n.Left, "for...of")
	case *ast.TSInterfaceDeclaration:
		if n.ID != nil && n.Body != nil {
			for i := v.tokenIndexFrom(n.ID.GetRange()[1]); i < len(v.tokens) && v.tokens[i].Range[0] < n.Body.GetRange()[0]; i++ {
				if v.tokens[i].Value == "implements" && v.tokens[i].Type != "String" {
					v.errorAtToken(v.tokens[i], "Interface declaration cannot have 'implements' clause.")
					break
				}
			}
		}
	case *ast.TSImportEqualsDeclaration:
		if _, external := n.ModuleReference.(*ast.TSExternalModuleReference); n.ImportKind == "type" && !external {
			v.error(n, "An import alias cannot use 'import type'")
		}
		v.entityNameReservedWords(n.ModuleReference)
	case *ast.TSModuleDeclaration:
		if _, isString := n.ID.(*ast.Literal); !isString && n.ID != nil && n.Body == nil && n.Kind != "global" {
			if i := v.tokenIndexAfter(n.ID); i >= 0 {
				v.errorAtToken(v.tokens[i], "'{' expected.")
			}
		}
	case *ast.TSTypeParameterDeclaration:
		if len(n.Params) == 0 {
			v.error(n, "Type parameter list cannot be empty.")
			return
		}
		switch n.GetParent().(type) {
		case *ast.ClassDeclaration, *ast.ClassExpression, *ast.TSInterfaceDeclaration, *ast.TSTypeAliasDeclaration:
		default:
			for _, p := range n.Params {
				if p, ok := p.(*ast.TSTypeParameter); ok && (p.In || p.Out) {
					word := "in"
					if !p.In {
						word = "out"
					}
					if i := v.tokenIndex(p.Range[0]); i >= 0 {
						for ; i < len(v.tokens) && v.tokens[i].Value != word; i++ {
						}
						if i < len(v.tokens) {
							v.errorAtToken(v.tokens[i], fmt.Sprintf("'%s' modifier can only appear on a type parameter of a class, interface or type alias", word))
							return
						}
					}
				}
			}
		}
	case *ast.MemberExpression:
		if inst, ok := n.Object.(*ast.TSInstantiationExpression); ok && !n.Computed && !v.parenthesized(inst) && inst.TypeArguments != nil {
			v.error(inst.TypeArguments, "An instantiation expression cannot be followed by a property access.")
		}
		if priv, ok := n.Property.(*ast.PrivateIdentifier); ok && inOptionalChain(n) {
			v.error(priv, "An optional chain cannot contain private identifiers.")
		}
	case *ast.NewExpression:
		if meta, ok := n.Callee.(*ast.MetaProperty); ok && !v.parenthesized(meta) {
			if id, ok := meta.Meta.(*ast.Identifier); ok && id.Name == "import" {
				v.error(meta, "Expression expected.")
			}
		}
	case *ast.TSUnionType:
		v.unparenthesizedFunctionTypes(n.Types, "union")
	case *ast.TSIntersectionType:
		v.unparenthesizedFunctionTypes(n.Types, "intersection")
	case *ast.TSTypeParameterInstantiation:
		if len(n.Params) == 0 {
			v.error(n, "Type argument list cannot be empty.")
		}
	case *ast.BinaryExpression:
		if assertion, ok := n.Left.(*ast.TSTypeAssertion); ok && n.Operator == "**" && !v.parenthesized(assertion) {
			v.error(assertion, "A type assertion expression is not allowed in the left-hand side of an exponentiation expression. Consider enclosing the expression in parentheses.")
		}
		v.privateNameOperands(n.Left, n.Right, n.Operator)
	case *ast.LogicalExpression:
		v.privateNameOperands(n.Left, n.Right, n.Operator)
	case *ast.AssignmentExpression:
		v.privateNameOperands(n.Left, n.Right, n.Operator)
	}
}

// privateNameOperands follows typescript-estree's check of binary
// expressions, which include assignments in TypeScript: a private name may
// only be the left operand of "in".
func (v *estValidator) privateNameOperands(left ast.Node, right ast.Node, operator string) {
	if _, ok := left.(*ast.PrivateIdentifier); ok && operator != "in" {
		v.error(left, "Private identifiers cannot appear on the right-hand-side of an 'in' expression.")
	} else if _, ok := right.(*ast.PrivateIdentifier); ok {
		v.error(right, "Private identifiers are only allowed on the left-hand-side of an 'in' expression.")
	}
}

// inOptionalChain reports whether a member expression is part of an
// optional chain: it or a member or call expression in its object has "?.".
func inOptionalChain(n *ast.MemberExpression) bool {
	for cur := ast.Node(n); cur != nil; {
		switch c := cur.(type) {
		case *ast.MemberExpression:
			if c.Optional {
				return true
			}
			cur = c.Object
		case *ast.CallExpression:
			if c.Optional {
				return true
			}
			cur = c.Callee
		case *ast.TSNonNullExpression:
			cur = c.Expression
		default:
			return false
		}
	}
	return false
}

// unparenthesizedFunctionTypes reports a function or constructor type that
// is a member of a union or intersection type without parentheses.
func (v *estValidator) unparenthesizedFunctionTypes(types []ast.Node, where string) {
	for _, t := range types {
		what := ""
		switch t.(type) {
		case *ast.TSFunctionType:
			what = "Function"
		case *ast.TSConstructorType:
			what = "Constructor"
		default:
			continue
		}
		if !v.parenthesized(t) {
			article := "a"
			if where == "intersection" {
				article = "an"
			}
			// TypeScript reports the position after the operator, where the
			// type's leading trivia starts
			offset := v.est.byteStart(t)
			if i := v.tokenIndex(t.GetRange()[0]); i > 0 {
				offset = v.est.fromOffset16(v.tokens[i-1].Range[1])
			}
			v.errorAt(offset, fmt.Sprintf("%s type notation must be parenthesized when used in %s %s type.", what, article, where))
			return
		}
	}
}

func (v *estValidator) text(n ast.Node) string {
	start, end := v.est.byteStart(n), v.est.byteEnd(n)
	if start < 0 || int(end) > len(v.src) || start > end {
		return ""
	}
	return v.src[start:end]
}

var tsReservedWords = map[string]bool{
	"break": true, "case": true, "catch": true, "class": true, "const": true, "continue": true, "debugger": true,
	"default": true, "delete": true, "do": true, "else": true, "enum": true, "export": true, "extends": true,
	"false": true, "finally": true, "for": true, "function": true, "if": true, "import": true, "in": true,
	"instanceof": true, "new": true, "null": true, "return": true, "super": true, "switch": true, "this": true,
	"throw": true, "true": true, "try": true, "typeof": true, "var": true, "void": true, "while": true, "with": true,
}

// entityNameReservedWords reports a reserved word in the entity name of an
// import alias, where TypeScript's parser expects identifiers.
func (v *estValidator) entityNameReservedWords(n ast.Node) {
	switch n := n.(type) {
	case *ast.TSQualifiedName:
		v.entityNameReservedWords(n.Left)
		v.entityNameReservedWords(n.Right)
	case *ast.ThisExpression:
		v.error(n, "Identifier expected. 'this' is a reserved word that cannot be used here.")
	case *ast.Identifier:
		if tsReservedWords[n.Name] {
			v.error(n, fmt.Sprintf("Identifier expected. '%s' is a reserved word that cannot be used here.", n.Name))
		}
	}
}

// definiteProperty reports a definite assignment assertion on a class
// property that is abstract, has no type annotation or has an initializer,
// as typescript-estree does.
func (v *estValidator) definiteProperty(n ast.Node, key ast.Node, definite bool, abstract bool, typeAnnotation ast.Node, value ast.Node) {
	if !definite || (abstract && value != nil) {
		// typescript-estree reports the initializer of an abstract property
		// first
		return
	}
	switch {
	case abstract:
		for i := v.tokenIndexFrom(key.GetRange()[1]); i < len(v.tokens) && v.tokens[i].Range[0] < n.GetRange()[1]; i++ {
			if v.tokens[i].Type == "Punctuator" && v.tokens[i].Value == "!" {
				v.errorAtToken(v.tokens[i], "A definite assignment assertion '!' is not permitted in this context.")
				return
			}
		}
	case typeAnnotation == nil:
		v.error(n, "Declarations with definite assignment assertions must also have type annotations.")
	case value != nil:
		v.error(n, "Declarations with initializers cannot also have definite assignment assertions.")
	}
}

// thisParams reports an optional "this" parameter and a "this" parameter
// with an initializer. TypeScript parses a "this" parameter as "this" and
// an optional type annotation, so it expects a "," after them.
func (v *estValidator) thisParams(params []ast.Node) {
	for _, param := range params {
		id, ok := param.(*ast.Identifier)
		if p, isAssign := param.(*ast.AssignmentPattern); isAssign {
			id, ok = p.Left.(*ast.Identifier)
		}
		if !ok || id.Name != "this" {
			continue
		}
		if id.Optional {
			if i := v.tokenIndex(id.Range[0]); i >= 0 && i+1 < len(v.tokens) {
				v.errorAtToken(v.tokens[i+1], "',' expected.")
			}
			return
		}
		if _, isAssign := param.(*ast.AssignmentPattern); isAssign {
			if i := v.tokenIndexFrom(id.Range[1]); i < len(v.tokens) {
				v.errorAtToken(v.tokens[i], "',' expected.")
			}
			return
		}
	}
}

func (v *estValidator) tsVariableDeclaration(n *ast.VariableDeclaration) {
	using := n.Kind == "using" || n.Kind == "await using"
	if using && n.Declare {
		v.error(n, fmt.Sprintf("'declare' modifier cannot appear on a '%s' declaration.", n.Kind))
		return
	}
	_, inForInOf := n.GetParent().(*ast.ForInStatement)
	if _, ok := n.GetParent().(*ast.ForOfStatement); ok {
		inForInOf = true
	}
	for _, d := range n.Declarations {
		d, ok := d.(*ast.VariableDeclarator)
		if !ok {
			continue
		}
		_, isIdentifier := d.ID.(*ast.Identifier)
		if d.Definite && !isIdentifier {
			// TypeScript parses "!" only after an identifier
			for i := v.tokenIndexFrom(d.ID.GetRange()[0]); i+1 < len(v.tokens) && v.tokens[i].Range[0] < d.Range[1]; i++ {
				if v.tokens[i].Value == "!" && v.tokens[i+1].Value == ":" {
					v.errorAtToken(v.tokens[i], "',' expected.")
					return
				}
			}
		}
		if d.Definite && d.Init != nil {
			v.error(d, "Declarations with initializers cannot also have definite assignment assertions.")
			return
		}
		if using && !inForInOf && d.Init == nil {
			v.error(d, fmt.Sprintf("'%s' declarations must be initialized.", n.Kind))
			return
		}
		if d.Definite && (n.Declare || n.Kind == "const" || using) {
			v.error(d, "A definite assignment assertion '!' is not permitted in this context.")
			return
		}
		if n.Declare && d.Init != nil {
			typed := false
			if t, _ := d.ID.Prop("typeAnnotation"); t != nil {
				typed = t.(ast.Node) != nil
			}
			if n.Kind == "let" || n.Kind == "var" || typed {
				v.error(d, "Initializers are not permitted in ambient contexts.")
				return
			}
		}
	}
}

// tsForInOf follows checkForStatementDeclaration in typescript-estree.
func (v *estValidator) tsForInOf(left ast.Node, loop string) {
	if decl, ok := left.(*ast.VariableDeclaration); ok {
		for _, d := range decl.Declarations {
			if d, ok := d.(*ast.VariableDeclarator); ok {
				if t, _ := d.ID.Prop("typeAnnotation"); t != nil && t.(ast.Node) != nil {
					v.error(d, fmt.Sprintf("The variable declaration of a '%s' statement cannot have a type annotation.", loop))
				}
			}
		}
		return
	}
	switch left := left.(type) {
	case *ast.ObjectPattern, *ast.ArrayPattern:
		return
	case *ast.MemberExpression:
		if obj, ok := left.Object.(*ast.Identifier); ok && obj.Name == "let" && !left.Computed && !v.parenthesized(obj) {
			// TypeScript reads "let" here as the start of a declaration
			v.error(left.Property, "Variable declaration expected.")
			return
		}
	case *ast.Identifier:
		if left.Name == "let" && !v.parenthesized(left) {
			// TypeScript reads "let" here as a declaration without names
			v.error(left, fmt.Sprintf("Only a single variable declaration is allowed in a '%s' statement.", loop))
			return
		}
	}
	if !tsValidAssignmentTarget(left) {
		v.error(left, fmt.Sprintf("The left-hand side of a '%s' statement must be a variable or a property access.", loop))
	}
}
