package js_parser

// This file reports the early errors that espree and @babel/eslint-parser
// report and that esbuild reports only in its visit pass, which ESTree mode
// does not run. It checks the finished ESTree: strict mode rules (in modules,
// under "use strict" directives and in classes), labels and break/continue
// targets, new.target, private names, exports, duplicate parameters,
// duplicate __proto__ properties and function declarations that conflict
// with other declarations.

import (
	"fmt"
	"sort"
	"strings"

	"github.com/octoberswimmer/skyfire/estree/ast"
	"github.com/octoberswimmer/skyfire/internal/logger"
)

type estValidator struct {
	est    *estreeState
	src    string
	babel  bool
	module bool
	tokens []ast.Token
	errs   []estValidationError
}

type estValidationError struct {
	offset int32 // byte offset
	// late errors are those that the reference parsers report after the
	// whole program has been parsed
	late bool
	text string
}

type estLabel struct {
	name   string
	isLoop bool
}

// estValidationCtx describes the code that contains a node.
type estValidationCtx struct {
	strict bool
	// newTarget is true inside non-arrow functions, class field
	// initializers and static blocks
	newTarget bool
	// classInit is true inside a class field initializer or static block
	// and not inside a non-arrow function within it, where "arguments" is
	// not allowed
	classInit bool
	inLoop    bool
	inSwitch  bool
	labels    []estLabel
	// private names declared by the enclosing classes, innermost last
	privates []map[string]bool
}

// validateESTree checks program for early errors and logs the first one.
// module is true when the source is parsed as a module.
func (p *parser) validateESTree(program *ast.Program, module bool) {
	v := &estValidator{
		est:    p.est,
		src:    p.source.Contents,
		babel:  p.est.flavor == ast.FlavorBabel,
		module: module,
		tokens: program.Tokens,
	}
	ctx := estValidationCtx{strict: module || hasUseStrictDirective(program.Body)}
	v.stmts(program.Body, ctx)
	if module {
		v.scopeDeclarations(program.Body, ctx, estScopeModule)
	} else {
		v.scopeDeclarations(program.Body, ctx, estScopeScript)
	}
	if module {
		v.exports(program)
	}
	if len(v.errs) == 0 {
		return
	}
	sort.SliceStable(v.errs, func(i, j int) bool {
		a, b := v.errs[i], v.errs[j]
		if a.late != b.late {
			return !a.late
		}
		return a.offset < b.offset
	})
	e := v.errs[0]
	p.log.AddError(&p.tracker, logger.Range{Loc: logger.Loc{Start: e.offset}}, e.text)
}

func (v *estValidator) errorAt(offset int32, text string) {
	v.errs = append(v.errs, estValidationError{offset: offset, text: text})
}

func (v *estValidator) error(n ast.Node, text string) {
	v.errorAt(v.est.byteStart(n), text)
}

func (v *estValidator) where() string {
	if v.module {
		return "in an ECMAScript module"
	}
	return "in strict mode"
}

func hasUseStrictDirective(body []ast.Node) bool {
	for _, s := range body {
		es, ok := s.(*ast.ExpressionStatement)
		if !ok || es.Directive == nil {
			return false
		}
		if *es.Directive == "use strict" {
			return true
		}
	}
	return false
}

func functionBodyHasUseStrict(body ast.Node) bool {
	if b, ok := body.(*ast.BlockStatement); ok {
		return hasUseStrictDirective(b.Body)
	}
	return false
}

var estStrictReservedWords = map[string]bool{
	"implements": true,
	"interface":  true,
	"let":        true,
	"package":    true,
	"private":    true,
	"protected":  true,
	"public":     true,
	"static":     true,
	"yield":      true,
}

// identifierName checks an identifier that is a reference, binding or label.
func (v *estValidator) identifierName(id *ast.Identifier, ctx estValidationCtx) {
	if ctx.strict && estStrictReservedWords[id.Name] {
		v.error(id, fmt.Sprintf("%q is a reserved word and cannot be used %s", id.Name, v.where()))
	} else if v.module && id.Name == "await" {
		v.error(id, "Cannot use \"await\" as an identifier here:")
	}
}

func (v *estValidator) reference(id *ast.Identifier, ctx estValidationCtx) {
	v.identifierName(id, ctx)
	if ctx.classInit && id.Name == "arguments" {
		v.error(id, "Cannot use \"arguments\" in a class field initializer or static block")
	}
}

func (v *estValidator) binding(id *ast.Identifier, ctx estValidationCtx, lexical bool) {
	v.identifierName(id, ctx)
	if ctx.strict && (id.Name == "eval" || id.Name == "arguments") {
		v.error(id, fmt.Sprintf("Declarations with the name %q cannot be used %s", id.Name, v.where()))
	}
	if lexical && id.Name == "let" {
		v.error(id, "Cannot use \"let\" as an identifier here:")
	}
}

func (v *estValidator) assignmentTarget(id *ast.Identifier, ctx estValidationCtx) {
	v.reference(id, ctx)
	if ctx.strict && (id.Name == "eval" || id.Name == "arguments") {
		v.error(id, fmt.Sprintf("Assignments to %q cannot be used %s", id.Name, v.where()))
	}
}

type estPatternMode uint8

const (
	estPatternAssign estPatternMode = iota
	estPatternBinding
	estPatternLexical
)

// pattern checks a binding or assignment pattern. Each bound identifier is
// passed to bound when it is not nil.
func (v *estValidator) pattern(n ast.Node, ctx estValidationCtx, mode estPatternMode, bound func(*ast.Identifier)) {
	switch n := n.(type) {
	case nil:
	case *ast.Identifier:
		if mode == estPatternAssign {
			v.assignmentTarget(n, ctx)
		} else {
			v.binding(n, ctx, mode == estPatternLexical)
		}
		if bound != nil {
			bound(n)
		}
	case *ast.MemberExpression:
		v.node(n, ctx)
	case *ast.AssignmentPattern:
		v.pattern(n.Left, ctx, mode, bound)
		v.node(n.Right, ctx)
	case *ast.ArrayPattern:
		if mode == estPatternAssign && v.parenthesized(n) {
			v.parenthesizedPattern(n)
		}
		for i, e := range n.Elements {
			if rest, ok := e.(*ast.RestElement); ok {
				if i+1 < len(n.Elements) || v.tokenAfter(rest) == "," {
					v.restFollowedByComma(rest, i+1 == len(n.Elements))
				}
				if _, ok := rest.Argument.(*ast.AssignmentPattern); ok {
					v.assignmentInPattern(rest.Argument)
				}
			} else if _, ok := e.(*ast.AssignmentPattern); ok && v.parenthesized(e) {
				v.assignmentInPattern(e)
			}
			v.pattern(e, ctx, mode, bound)
		}
	case *ast.ObjectPattern:
		if mode == estPatternAssign && v.parenthesized(n) {
			v.parenthesizedPattern(n)
		}
		for i, prop := range n.Properties {
			switch prop := prop.(type) {
			case *ast.Property:
				v.propertyKey(prop.Key, prop.Computed, ctx)
				if _, ok := prop.Value.(*ast.AssignmentPattern); ok && v.parenthesized(prop.Value) {
					v.assignmentInPattern(prop.Value)
				}
				v.pattern(prop.Value, ctx, mode, bound)
			case *ast.RestElement:
				if i+1 < len(n.Properties) || v.tokenAfter(prop) == "," {
					v.restFollowedByComma(prop, i+1 == len(n.Properties))
				}
				// The rest element of an object pattern takes a simple target
				switch prop.Argument.(type) {
				case *ast.Identifier, *ast.MemberExpression:
				case *ast.AssignmentPattern:
					v.assignmentInPattern(prop.Argument)
				default:
					v.error(prop.Argument, "Invalid assignment target")
				}
				v.pattern(prop, ctx, mode, bound)
			default:
				v.pattern(prop, ctx, mode, bound)
			}
		}
	case *ast.RestElement:
		v.pattern(n.Argument, ctx, mode, bound)
	default:
		if mode == estPatternAssign {
			switch n.(type) {
			case *ast.ObjectExpression, *ast.ArrayExpression:
				// A parenthesized object or array literal stays an expression
				v.parenthesizedPattern(n)
			default:
				v.error(n, "Invalid assignment target")
			}
		}
		v.node(n, ctx)
	}
}

// restFollowedByComma reports a rest element of an assignment pattern that
// is followed by a comma. espree reports the comma; Babel reports the rest
// element, or the comma when the rest element is the last element.
func (v *estValidator) restFollowedByComma(rest ast.Node, last bool) {
	if i := v.tokenIndexAfter(rest); i >= 0 && (!v.babel || last) {
		v.errorAt(v.est.fromOffset16(v.tokens[i].Range[0]), "Invalid assignment target")
		return
	}
	v.error(rest, "Invalid assignment target")
}

// assignmentInPattern reports the default value of a rest element in an
// array assignment pattern, as in "[...x = 1] = y", and a parenthesized
// assignment as an element or property value of an assignment pattern, as
// in "[(x = 1)] = y". espree reports the opening parenthesis of a
// parenthesized "(x = 1)" and Babel the target.
func (v *estValidator) assignmentInPattern(arg ast.Node) {
	if !v.babel && v.parenthesized(arg) {
		// espree reports the outermost of the parentheses
		open, close := v.tokenIndex(arg.GetRange()[0])-1, v.tokenIndexAfter(arg)
		for open > 0 && close+1 < len(v.tokens) && v.tokens[open-1].Value == "(" && v.tokens[close+1].Value == ")" &&
			v.tokens[open-1].Type == "Punctuator" && v.tokens[close+1].Type == "Punctuator" {
			open--
			close++
		}
		v.errorAt(v.est.fromOffset16(v.tokens[open].Range[0]), "Invalid assignment target")
		return
	}
	v.error(arg, "Invalid assignment target")
}

// parenthesizedPattern reports an object or array pattern in parentheses.
// espree reports the opening parenthesis and Babel the pattern.
func (v *estValidator) parenthesizedPattern(n ast.Node) {
	if i := v.tokenIndex(n.GetRange()[0]); !v.babel && i > 0 {
		v.errorAt(v.est.fromOffset16(v.tokens[i-1].Range[0]), "Invalid assignment target")
		return
	}
	v.error(n, "Invalid assignment target")
}

// forTarget checks the target of a for-in or for-of loop. An assignment
// such as "a = 0" is not a target there, while the sloppy mode exception of
// Annex B allows an initializer only in a "var" declaration.
func (v *estValidator) forTarget(n ast.Node, ctx estValidationCtx) {
	if _, ok := n.(*ast.AssignmentPattern); ok {
		v.error(n, "Invalid assignment target")
	}
	v.pattern(n, ctx, estPatternAssign, nil)
}

// simpleAssignmentTarget checks the target of a compound assignment or of
// an update expression, which is an identifier or a member expression.
func (v *estValidator) simpleAssignmentTarget(n ast.Node, ctx estValidationCtx) {
	switch n := n.(type) {
	case *ast.Identifier:
		v.assignmentTarget(n, ctx)
	case *ast.MemberExpression:
		v.node(n, ctx)
	default:
		v.error(n, "Invalid assignment target")
		v.node(n, ctx)
	}
}

// propertyKey checks the key of a property, method or field. An identifier
// key that is not computed is a name, not a reference.
func (v *estValidator) propertyKey(key ast.Node, computed bool, ctx estValidationCtx) {
	switch key.(type) {
	case *ast.Identifier, *ast.PrivateIdentifier:
		if !computed {
			return
		}
	}
	v.node(key, ctx)
}

func (v *estValidator) stmts(list []ast.Node, ctx estValidationCtx) {
	for _, s := range list {
		v.node(s, ctx)
	}
}

func (v *estValidator) children(n ast.Node, ctx estValidationCtx) {
	n.EachChild(func(c ast.Node) { v.node(c, ctx) })
}

func isLoopStatement(n ast.Node) bool {
	switch n.(type) {
	case *ast.ForStatement, *ast.ForInStatement, *ast.ForOfStatement, *ast.WhileStatement, *ast.DoWhileStatement:
		return true
	}
	return false
}

func (v *estValidator) node(n ast.Node, ctx estValidationCtx) {
	switch n := n.(type) {
	case nil:

	case *ast.Identifier:
		v.reference(n, ctx)

	case *ast.Literal:
		if n.Regex != nil {
			v.regexp(n)
		} else {
			v.literal(n, ctx)
		}

	case *ast.TemplateLiteral:
		v.templateEscapes(n)
		v.stmts(n.Expressions, ctx)

	case *ast.TaggedTemplateExpression:
		v.node(n.Tag, ctx)
		if q, ok := n.Quasi.(*ast.TemplateLiteral); ok {
			// A tagged template may contain any escape sequence
			v.stmts(q.Expressions, ctx)
		}

	case *ast.WithStatement:
		if ctx.strict {
			v.error(n, fmt.Sprintf("With statements cannot be used %s", v.where()))
		}
		v.children(n, ctx)

	case *ast.IfStatement:
		v.node(n.Test, ctx)
		for _, body := range []ast.Node{n.Consequent, n.Alternate} {
			if _, ok := body.(*ast.FunctionDeclaration); ok && ctx.strict {
				v.error(body, fmt.Sprintf("Function declarations inside if statements cannot be used %s", v.where()))
			}
			v.node(body, ctx)
		}

	case *ast.LabeledStatement:
		label, _ := n.Label.(*ast.Identifier)
		body := n.Body
		for {
			inner, ok := body.(*ast.LabeledStatement)
			if !ok {
				break
			}
			body = inner.Body
		}
		if _, ok := n.Body.(*ast.FunctionDeclaration); ok && ctx.strict {
			v.error(n.Body, fmt.Sprintf("Function declarations inside labels cannot be used %s", v.where()))
		}
		if label != nil {
			v.identifierName(label, ctx)
			for _, l := range ctx.labels {
				if l.name == label.Name {
					v.error(label, fmt.Sprintf("Duplicate label %q", label.Name))
					break
				}
			}
			ctx.labels = append(ctx.labels[:len(ctx.labels):len(ctx.labels)], estLabel{name: label.Name, isLoop: isLoopStatement(body)})
		}
		v.node(n.Body, ctx)

	case *ast.BreakStatement:
		if label, ok := n.Label.(*ast.Identifier); ok {
			if !ctx.hasLabel(label.Name) {
				v.error(n, fmt.Sprintf("There is no containing label named %q", label.Name))
			}
		} else if !ctx.inLoop && !ctx.inSwitch {
			v.error(n, "Cannot use \"break\" here:")
		}

	case *ast.ContinueStatement:
		if label, ok := n.Label.(*ast.Identifier); ok {
			found, isLoop := false, false
			for i := len(ctx.labels) - 1; i >= 0; i-- {
				if ctx.labels[i].name == label.Name {
					found, isLoop = true, ctx.labels[i].isLoop
					break
				}
			}
			if !found {
				v.error(n, fmt.Sprintf("There is no containing label named %q", label.Name))
			} else if !isLoop {
				v.error(n, fmt.Sprintf("Cannot continue to label %q", label.Name))
			}
		} else if !ctx.inLoop {
			v.error(n, "Cannot use \"continue\" here:")
		}

	case *ast.ForStatement:
		ctx.inLoop = true
		v.node(n.Init, ctx)
		v.node(n.Test, ctx)
		v.node(n.Update, ctx)
		v.node(n.Body, ctx)
		v.headDeclarations(n.Init, n.Body)

	case *ast.ForInStatement:
		ctx.inLoop = true
		if decl, ok := n.Left.(*ast.VariableDeclaration); ok {
			if ctx.strict && len(decl.Declarations) > 0 {
				if d, ok := decl.Declarations[0].(*ast.VariableDeclarator); ok && d.Init != nil {
					v.error(decl, fmt.Sprintf("Variable initializers inside for-in loops cannot be used %s", v.where()))
				}
			}
			v.node(decl, ctx)
		} else {
			v.forTarget(n.Left, ctx)
		}
		v.node(n.Right, ctx)
		v.node(n.Body, ctx)
		if decl, ok := n.Left.(*ast.VariableDeclaration); ok {
			v.headDeclarations(decl, n.Body)
		}

	case *ast.ForOfStatement:
		ctx.inLoop = true
		if decl, ok := n.Left.(*ast.VariableDeclaration); ok {
			v.node(decl, ctx)
		} else {
			v.forTarget(n.Left, ctx)
		}
		v.node(n.Right, ctx)
		v.node(n.Body, ctx)
		if decl, ok := n.Left.(*ast.VariableDeclaration); ok {
			v.headDeclarations(decl, n.Body)
		}

	case *ast.WhileStatement, *ast.DoWhileStatement:
		ctx.inLoop = true
		v.children(n, ctx)

	case *ast.SwitchStatement:
		v.node(n.Discriminant, ctx)
		ctx.inSwitch = true
		var stmts []ast.Node
		for _, c := range n.Cases {
			if c, ok := c.(*ast.SwitchCase); ok {
				v.node(c.Test, ctx)
				v.stmts(c.Consequent, ctx)
				stmts = append(stmts, c.Consequent...)
			}
		}
		v.scopeDeclarations(stmts, ctx, estScopeBlock)

	case *ast.BlockStatement:
		v.stmts(n.Body, ctx)
		v.scopeDeclarations(n.Body, ctx, estScopeBlock)

	case *ast.StaticBlock:
		ctx = ctx.functionBody(ctx.strict)
		ctx.classInit = true
		v.stmts(n.Body, ctx)
		v.scopeDeclarations(n.Body, ctx, estScopeStaticBlock)

	case *ast.VariableDeclaration:
		mode := estPatternLexical
		if n.Kind == "var" {
			mode = estPatternBinding
		}
		for _, d := range n.Declarations {
			if d, ok := d.(*ast.VariableDeclarator); ok {
				v.pattern(d.ID, ctx, mode, nil)
				v.node(d.Init, ctx)
			}
		}

	case *ast.CatchClause:
		v.pattern(n.Param, ctx, estPatternBinding, nil)
		v.node(n.Body, ctx)
		if _, ok := n.Param.(*ast.Identifier); !ok && n.Param != nil {
			// Only a catch parameter that is an identifier may be redeclared
			// by var (Annex B)
			v.headDeclarations(n.Param, n.Body)
		}
		v.catchParamConflicts(n)

	case *ast.FunctionDeclaration:
		v.function(n, n.ID, n.Params, n.Body, false, false, ctx)

	case *ast.FunctionExpression:
		_, isMethod := n.Parent.(*ast.MethodDefinition)
		if p, ok := n.Parent.(*ast.Property); ok && (p.Method || p.Kind == "get" || p.Kind == "set") {
			isMethod = true
		}
		v.setterRestParam(n)
		v.function(n, n.ID, n.Params, n.Body, isMethod, false, ctx)

	case *ast.ArrowFunctionExpression:
		v.function(n, nil, n.Params, n.Body, false, true, ctx)

	case *ast.ClassDeclaration:
		v.class(n, n.ID, n.SuperClass, n.Body, n.Decorators, true, ctx)

	case *ast.ClassExpression:
		v.class(n, n.ID, n.SuperClass, n.Body, n.Decorators, false, ctx)

	case *ast.AssignmentExpression:
		if n.Operator == "=" {
			v.pattern(n.Left, ctx, estPatternAssign, nil)
		} else {
			v.simpleAssignmentTarget(n.Left, ctx)
		}
		v.node(n.Right, ctx)

	case *ast.UpdateExpression:
		v.simpleAssignmentTarget(n.Argument, ctx)

	case *ast.UnaryExpression:
		if _, ok := n.Argument.(*ast.Identifier); ok && n.Operator == "delete" && ctx.strict {
			v.error(n, fmt.Sprintf("Delete of a bare identifier cannot be used %s", v.where()))
		}
		v.node(n.Argument, ctx)

	case *ast.MemberExpression:
		v.node(n.Object, ctx)
		if priv, ok := n.Property.(*ast.PrivateIdentifier); ok {
			v.privateName(priv, ctx)
		} else if n.Computed {
			v.node(n.Property, ctx)
		}

	case *ast.BinaryExpression:
		if priv, ok := n.Left.(*ast.PrivateIdentifier); ok {
			v.privateName(priv, ctx)
		} else {
			v.node(n.Left, ctx)
		}
		v.node(n.Right, ctx)

	case *ast.ObjectExpression:
		v.duplicateProto(n)
		v.children(n, ctx)

	case *ast.Property:
		v.propertyKey(n.Key, n.Computed, ctx)
		v.node(n.Value, ctx)

	case *ast.MetaProperty:
		if meta, ok := n.Meta.(*ast.Identifier); ok && meta.Name == "new" && !ctx.newTarget {
			v.error(n, "Cannot use \"new.target\" here:")
		}

	case *ast.NewExpression:
		v.newWithOptionalChain(n)
		if _, isSuper := n.Callee.(*ast.Super); isSuper && v.babel {
			// new super() (Babel 7.29.15)
			v.error(n.Callee, "Cannot use new with super(...).")
		}
		v.children(n, ctx)

	case *ast.ImportDeclaration:
		for _, s := range n.Specifiers {
			switch s := s.(type) {
			case *ast.ImportSpecifier:
				v.pattern(s.Local, ctx, estPatternLexical, nil)
			case *ast.ImportDefaultSpecifier:
				v.pattern(s.Local, ctx, estPatternLexical, nil)
			case *ast.ImportNamespaceSpecifier:
				v.pattern(s.Local, ctx, estPatternLexical, nil)
			}
		}
		v.node(n.Source, ctx)
		v.stmts(n.Attributes, ctx)

	case *ast.ImportAttribute:
		v.node(n.Value, ctx)

	case *ast.ExportNamedDeclaration:
		v.node(n.Declaration, ctx)
		for _, s := range n.Specifiers {
			if s, ok := s.(*ast.ExportSpecifier); ok {
				if id, ok := s.Local.(*ast.Identifier); ok && n.Source == nil {
					v.reference(id, ctx)
				}
			}
		}
		v.node(n.Source, ctx)
		v.stmts(n.Attributes, ctx)

	case *ast.ExportAllDeclaration:
		v.node(n.Source, ctx)
		v.stmts(n.Attributes, ctx)

	case *ast.JSXAttribute:
		v.node(n.Name, ctx)
		if lit, ok := n.Value.(*ast.Literal); ok {
			// JSX attribute strings have no escape sequences
			if v.babel {
				v.jsxEntities(lit)
			}
		} else {
			v.node(n.Value, ctx)
		}

	case *ast.JSXText:
		if v.babel {
			v.jsxEntities(n)
		}

	case *ast.JSXSpreadChild:
		if !v.babel {
			// acorn-jsx (espree) has no spread children
			offset := v.est.byteStart(n)
			if i := v.tokenIndex(n.Range[0]); i >= 0 && i+1 < len(v.tokens) {
				offset = v.est.fromOffset16(v.tokens[i+1].Range[0])
			}
			v.errorAt(offset, "Unexpected \"...\"")
		}
		v.children(n, ctx)

	default:
		v.children(n, ctx)
	}
}

func (ctx estValidationCtx) hasLabel(name string) bool {
	for _, l := range ctx.labels {
		if l.name == name {
			return true
		}
	}
	return false
}

// functionBody returns the context for the body of a non-arrow function,
// a class field initializer or a static block.
func (ctx estValidationCtx) functionBody(strict bool) estValidationCtx {
	return estValidationCtx{
		strict:    strict,
		newTarget: true,
		privates:  ctx.privates,
	}
}

func (v *estValidator) function(fn ast.Node, id ast.Node, params []ast.Node, body ast.Node, isMethod bool, isArrow bool, ctx estValidationCtx) {
	ownStrict := functionBodyHasUseStrict(body)
	inner := ctx.functionBody(ctx.strict || ownStrict)
	if isArrow {
		inner.newTarget = ctx.newTarget
		inner.classInit = ctx.classInit
	}

	simple := true
	for _, param := range params {
		if _, ok := param.(*ast.Identifier); !ok {
			simple = false
		}
	}
	if ownStrict && !simple {
		v.error(fn, "Cannot use a \"use strict\" directive in a function with a non-simple parameter list")
	}

	// The name of a function whose body is strict is checked as strict code
	if id, ok := id.(*ast.Identifier); ok {
		nameCtx := ctx
		nameCtx.strict = inner.strict
		v.binding(id, nameCtx, false)
	}

	var seen map[string]bool
	if inner.strict || isArrow || isMethod || !simple {
		seen = make(map[string]bool)
	}
	for _, param := range params {
		v.pattern(param, inner, estPatternBinding, func(id *ast.Identifier) {
			if seen == nil {
				return
			}
			if seen[id.Name] {
				v.error(id, fmt.Sprintf("%q cannot be bound multiple times in the same parameter list", id.Name))
			}
			seen[id.Name] = true
		})
	}

	if block, ok := body.(*ast.BlockStatement); ok {
		v.stmts(block.Body, inner)
		v.scopeDeclarations(block.Body, inner, estScopeFunctionBody)
	} else {
		v.node(body, inner)
	}
}

func (v *estValidator) class(n ast.Node, id ast.Node, superClass ast.Node, body ast.Node, decorators []ast.Node, isDecl bool, ctx estValidationCtx) {
	v.stmts(decorators, ctx)
	ctx.strict = true
	if id, ok := id.(*ast.Identifier); ok {
		if isDecl || v.babel {
			v.binding(id, ctx, true)
		} else {
			// espree rejects the class names "eval" and "arguments" only
			// for class declarations; Babel (since 7.29.15) rejects them
			// for class expressions too
			v.identifierName(id, ctx)
		}
	}
	v.node(superClass, ctx)

	classBody, ok := body.(*ast.ClassBody)
	if !ok {
		return
	}
	names := make(map[string]bool)
	for _, m := range classBody.Body {
		if key, _ := m.Prop("key"); key != nil {
			if priv, ok := key.(*ast.PrivateIdentifier); ok {
				names[priv.Name] = true
			}
		}
	}
	ctx.privates = append(ctx.privates[:len(ctx.privates):len(ctx.privates)], names)

	for _, m := range classBody.Body {
		switch m := m.(type) {
		case *ast.MethodDefinition:
			v.stmts(m.Decorators, ctx)
			v.propertyKey(m.Key, m.Computed, ctx)
			v.node(m.Value, ctx)
		case *ast.PropertyDefinition:
			v.stmts(m.Decorators, ctx)
			v.propertyKey(m.Key, m.Computed, ctx)
			init := ctx.functionBody(true)
			init.classInit = true
			v.node(m.Value, init)
		case *ast.AccessorProperty:
			v.stmts(m.Decorators, ctx)
			v.propertyKey(m.Key, m.Computed, ctx)
			init := ctx.functionBody(true)
			init.classInit = true
			v.node(m.Value, init)
		default:
			v.node(m, ctx)
		}
	}
}

func (v *estValidator) privateName(n *ast.PrivateIdentifier, ctx estValidationCtx) {
	for _, names := range ctx.privates {
		if names[n.Name] {
			return
		}
	}
	v.error(n, fmt.Sprintf("Private name %q must be declared in an enclosing class", "#"+n.Name))
}

func (v *estValidator) literal(n *ast.Literal, ctx estValidationCtx) {
	if !ctx.strict {
		return
	}
	start, end := v.est.byteStart(n), v.est.byteEnd(n)
	if start < 0 || int(end) > len(v.src) || start >= end {
		return
	}
	text := v.src[start:end]
	switch n.Value.(type) {
	case float64:
		if len(text) > 1 && text[0] == '0' && text[1] >= '0' && text[1] <= '9' {
			v.error(n, fmt.Sprintf("Legacy octal literals cannot be used %s", v.where()))
		}
	case string:
		if i := findLegacyOctalEscape(text); i >= 0 {
			offset := start + int32(i)
			if v.babel || text[i+1] == '8' || text[i+1] == '9' {
				// Babel reports the digit, and espree reports the digit of
				// "\8" and "\9" and the backslash of other escapes
				offset++
			}
			v.errorAt(offset, fmt.Sprintf("Legacy octal escape sequences cannot be used %s", v.where()))
		}
	}
}

// regexp reports the errors that the reference parser of the flavor
// reports for a regular expression literal: espree validates the flags and
// the pattern and reports the start of the pattern, and Babel validates
// only the flags and reports the end of the offending flag.
func (v *estValidator) regexp(n *ast.Literal) {
	start, end := v.est.byteStart(n), v.est.byteEnd(n)
	if start < 0 || int(end) > len(v.src) || start >= end {
		return
	}
	raw := v.src[start:end]
	slash := strings.LastIndexByte(raw, '/')
	if slash <= 0 {
		return
	}
	pattern, flags := raw[1:slash], raw[slash+1:]
	if v.babel {
		if msg, offset := babelRegExpFlagsError(flags); msg != "" {
			v.errorAt(start+int32(slash+1+offset), msg)
		}
		return
	}
	if msg := acornRegExpError(pattern, flags); msg != "" {
		v.errorAt(start+1, msg)
	}
}

// findLegacyOctalEscape returns the offset of the backslash of the first
// escape sequence in text that is not allowed in strict mode strings or in
// untagged templates: "\0" followed by a digit, "\1" to "\7", "\8" and
// "\9". It returns -1 when there is none.
func findLegacyOctalEscape(text string) int {
	for i := 0; i+1 < len(text); i++ {
		if text[i] != '\\' {
			continue
		}
		c := text[i+1]
		if c >= '1' && c <= '9' {
			return i
		}
		if c == '0' && i+2 < len(text) && text[i+2] >= '0' && text[i+2] <= '9' {
			return i
		}
		i++
	}
	return -1
}

func (v *estValidator) templateEscapes(n *ast.TemplateLiteral) {
	for _, q := range n.Quasis {
		start, end := v.est.byteStart(q), v.est.byteEnd(q)
		if start < 0 || int(end) > len(v.src) || start >= end {
			continue
		}
		if i := findLegacyOctalEscape(v.src[start:end]); i >= 0 {
			// Babel reports the digit after the backslash and espree the
			// start of the template element's text
			offset := start + int32(i) + 1
			if !v.babel {
				offset = start + 1
			}
			v.errorAt(offset, "Legacy octal escape sequences cannot be used in template literals")
			return
		}
	}
}

// jsxEntities reports a numeric character reference above U+10FFFF, for
// which Babel's String.fromCodePoint call throws.
func (v *estValidator) jsxEntities(n ast.Node) {
	start, end := v.est.byteStart(n), v.est.byteEnd(n)
	if start < 0 || int(end) > len(v.src) || start >= end {
		return
	}
	if i, entity := babelJSXEntityOutOfRange(v.src[start:end]); i >= 0 {
		v.errorAt(start+int32(i), fmt.Sprintf("The JSX entity %q is above U+10FFFF", entity))
	}
}

// duplicateProto reports a second "__proto__: value" property in an object
// literal.
func (v *estValidator) duplicateProto(n *ast.ObjectExpression) {
	seen := false
	for _, p := range n.Properties {
		prop, ok := p.(*ast.Property)
		if !ok || prop.Computed || prop.Shorthand || prop.Method || prop.Kind != "init" {
			continue
		}
		name := ""
		switch key := prop.Key.(type) {
		case *ast.Identifier:
			name = key.Name
		case *ast.Literal:
			name, _ = key.Value.(string)
		}
		if name != "__proto__" {
			continue
		}
		if seen {
			v.error(prop.Key, "Duplicate key \"__proto__\" in object literal")
			return
		}
		seen = true
	}
}

// tokenIndex returns the index of the token that starts at the UTF-16
// offset, or -1.
func (v *estValidator) tokenIndex(offset int) int {
	i := sort.Search(len(v.tokens), func(i int) bool { return v.tokens[i].Range[0] >= offset })
	if i < len(v.tokens) && v.tokens[i].Range[0] == offset {
		return i
	}
	return -1
}

// tokenIndexAfter returns the index of the first token after the node, or
// -1.
func (v *estValidator) tokenIndexAfter(n ast.Node) int {
	end := n.GetRange()[1]
	i := sort.Search(len(v.tokens), func(i int) bool { return v.tokens[i].Range[0] >= end })
	if i < len(v.tokens) {
		return i
	}
	return -1
}

// tokenAfter returns the value of the first token after the node.
func (v *estValidator) tokenAfter(n ast.Node) string {
	if i := v.tokenIndexAfter(n); i >= 0 && v.tokens[i].Type == "Punctuator" {
		return v.tokens[i].Value
	}
	return ""
}

// parenthesized reports whether the node is enclosed in parentheses.
func (v *estValidator) parenthesized(n ast.Node) bool {
	i := v.tokenIndex(n.GetRange()[0])
	return i > 0 && v.tokens[i-1].Type == "Punctuator" && v.tokens[i-1].Value == "(" && v.tokenAfter(n) == ")"
}

func (v *estValidator) newWithOptionalChain(n *ast.NewExpression) {
	if chain, ok := n.Callee.(*ast.ChainExpression); ok && !v.parenthesized(chain) {
		v.optionalChainInNew(chain)
	} else if i := v.tokenIndexAfter(n.Callee); i >= 0 && v.tokens[i].Value == "?." && v.tokens[i].Range[0] < n.Range[1] {
		// esbuild parses "new a?.()" as "new a" with arguments
		v.errorAt(v.est.fromOffset16(v.tokens[i].Range[0]), "Cannot use an optional chain in the target of a \"new\" expression")
	}
}

// optionalChainInNew reports the first "?." of an optional chain that is
// the callee of a "new" expression.
func (v *estValidator) optionalChainInNew(chain *ast.ChainExpression) {
	var first, object ast.Node
	for cur := chain.Expression; cur != nil; {
		switch n := cur.(type) {
		case *ast.MemberExpression:
			if n.Optional {
				first, object = n, n.Object
			}
			cur = n.Object
		case *ast.CallExpression:
			if n.Optional {
				first, object = n, n.Callee
			}
			cur = n.Callee
		default:
			cur = nil
		}
	}
	if first == nil {
		return
	}
	offset := v.est.byteStart(chain)
	end := object.GetRange()[1]
	i := sort.Search(len(v.tokens), func(i int) bool { return v.tokens[i].Range[0] >= end })
	for ; i < len(v.tokens); i++ {
		if v.tokens[i].Value == "?." {
			offset = v.est.fromOffset16(v.tokens[i].Range[0])
			break
		}
	}
	v.errorAt(offset, "Cannot use an optional chain in the target of a \"new\" expression")
}

type estDeclarationKind uint8

const (
	estDeclVar estDeclarationKind = iota
	estDeclFunction
	estDeclLexical
)

type estDeclaredName struct {
	id   *ast.Identifier
	kind estDeclarationKind
}

type estScopeKind uint8

const (
	estScopeBlock estScopeKind = iota
	estScopeModule
	estScopeScript
	estScopeFunctionBody
	estScopeStaticBlock
)

// scopeDeclarations reports declarations in a statement list that conflict
// in ways that esbuild reports only after its parse pass: a let, const or
// class declaration and a var declaration of the same name in a nested
// block, a function declaration in a block and a var declaration of the
// same name within the block, and two function declarations with the same
// name in a block in strict mode code. At the top level of a module,
// function declarations are lexical declarations too. Conflicts between
// declarations of the same scope are also reported by the parse pass.
func (v *estValidator) scopeDeclarations(stmts []ast.Node, ctx estValidationCtx, kind estScopeKind) {
	// Function declarations are lexical in blocks and at the top level of
	// modules. acorn also treats those of static blocks as lexical, and
	// Babel, as the specification does, as var declarations.
	functionsLexical := kind == estScopeBlock || kind == estScopeModule || (kind == estScopeStaticBlock && !v.babel)
	byName := make(map[string][]estDeclaredName)
	for _, s := range stmts {
		if kind == estScopeModule {
			switch d := s.(type) {
			case *ast.ExportNamedDeclaration:
				s = d.Declaration
			case *ast.ExportDefaultDeclaration:
				s = d.Declaration
			}
		}
		switch d := s.(type) {
		case *ast.FunctionDeclaration:
			if id, ok := d.ID.(*ast.Identifier); ok && functionsLexical {
				byName[id.Name] = append(byName[id.Name], estDeclaredName{id: id, kind: estDeclFunction})
			}
		case *ast.ClassDeclaration:
			if id, ok := d.ID.(*ast.Identifier); ok {
				byName[id.Name] = append(byName[id.Name], estDeclaredName{id: id, kind: estDeclLexical})
			}
		case *ast.VariableDeclaration:
			if d.Kind != "var" {
				for _, decl := range d.Declarations {
					if decl, ok := decl.(*ast.VariableDeclarator); ok {
						boundNames(decl.ID, func(id *ast.Identifier) {
							byName[id.Name] = append(byName[id.Name], estDeclaredName{id: id, kind: estDeclLexical})
						})
					}
				}
			}
		}
	}
	if len(byName) == 0 {
		return
	}
	for _, s := range stmts {
		varDeclaredNames(s, func(id *ast.Identifier) {
			if list, ok := byName[id.Name]; ok {
				byName[id.Name] = append(list, estDeclaredName{id: id, kind: estDeclVar})
			}
		})
	}
	// Duplicate function declarations are allowed in sloppy mode blocks
	// (Annex B); esbuild's parse pass rejects those that involve
	// generators and async functions
	duplicateFunctions := ctx.strict || kind != estScopeBlock
	for name, list := range byName {
		if len(list) < 2 {
			continue
		}
		sort.Slice(list, func(i, j int) bool { return list[i].id.Range[0] < list[j].id.Range[0] })
		var seen [3]bool
		for i, d := range list {
			seen[d.kind] = true
			if i == 0 {
				continue
			}
			if seen[estDeclLexical] || (seen[estDeclFunction] && (seen[estDeclVar] || duplicateFunctions)) {
				v.error(d.id, fmt.Sprintf("The symbol %q has already been declared", name))
				break
			}
		}
	}
}

// catchParamConflicts reports a let, const, class or function declaration
// directly in the body of a catch clause that declares a name of the catch
// parameter. Annex B allows only var declarations of such a name.
func (v *estValidator) catchParamConflicts(n *ast.CatchClause) {
	body, ok := n.Body.(*ast.BlockStatement)
	if !ok || n.Param == nil {
		return
	}
	names := make(map[string]bool)
	boundNames(n.Param, func(id *ast.Identifier) { names[id.Name] = true })
	report := func(id *ast.Identifier) bool {
		if names[id.Name] {
			v.error(id, fmt.Sprintf("The symbol %q has already been declared", id.Name))
			return true
		}
		return false
	}
	for _, s := range body.Body {
		switch s := s.(type) {
		case *ast.VariableDeclaration:
			if s.Kind == "var" {
				continue
			}
			reported := false
			for _, d := range s.Declarations {
				if d, ok := d.(*ast.VariableDeclarator); ok && !reported {
					boundNames(d.ID, func(id *ast.Identifier) {
						if !reported {
							reported = report(id)
						}
					})
				}
			}
			if reported {
				return
			}
		case *ast.ClassDeclaration:
			if id, ok := s.ID.(*ast.Identifier); ok && report(id) {
				return
			}
		case *ast.FunctionDeclaration:
			if id, ok := s.ID.(*ast.Identifier); ok && report(id) {
				return
			}
		}
	}
}

// setterRestParam reports a setter whose parameter is a rest parameter.
// espree reports the rest element and Babel the setter.
func (v *estValidator) setterRestParam(fn *ast.FunctionExpression) {
	var member ast.Node
	switch p := fn.Parent.(type) {
	case *ast.MethodDefinition:
		if p.Kind == "set" {
			member = p
		}
	case *ast.Property:
		if p.Kind == "set" {
			member = p
		}
	}
	if member == nil || len(fn.Params) == 0 {
		return
	}
	rest, ok := fn.Params[0].(*ast.RestElement)
	if !ok {
		return
	}
	if v.babel {
		v.error(member, "A setter cannot have a rest parameter")
	} else {
		v.error(rest, "A setter cannot have a rest parameter")
	}
}

// headDeclarations reports a var declaration in the body of a for
// loop whose head declares the same name with let or const, or in the body
// of a catch clause whose parameter is a pattern that binds the name.
func (v *estValidator) headDeclarations(head ast.Node, body ast.Node) {
	names := make(map[string]bool)
	add := func(id *ast.Identifier) { names[id.Name] = true }
	switch head := head.(type) {
	case *ast.VariableDeclaration:
		if head.Kind == "var" {
			return
		}
		for _, d := range head.Declarations {
			if d, ok := d.(*ast.VariableDeclarator); ok {
				boundNames(d.ID, add)
			}
		}
	case *ast.ArrayPattern, *ast.ObjectPattern:
		boundNames(head, add)
	default:
		return
	}
	reported := false
	varDeclaredNames(body, func(id *ast.Identifier) {
		if names[id.Name] && !reported {
			v.error(id, fmt.Sprintf("The symbol %q has already been declared", id.Name))
			reported = true
		}
	})
}

// varDeclaredNames calls f for each identifier that a var declaration in
// the statement declares, without entering functions or classes.
func varDeclaredNames(s ast.Node, f func(*ast.Identifier)) {
	switch s := s.(type) {
	case *ast.VariableDeclaration:
		if s.Kind != "var" {
			return
		}
		for _, d := range s.Declarations {
			if d, ok := d.(*ast.VariableDeclarator); ok {
				boundNames(d.ID, f)
			}
		}
	case *ast.BlockStatement:
		for _, c := range s.Body {
			varDeclaredNames(c, f)
		}
	case *ast.IfStatement:
		varDeclaredNames(s.Consequent, f)
		varDeclaredNames(s.Alternate, f)
	case *ast.ForStatement:
		varDeclaredNames(s.Init, f)
		varDeclaredNames(s.Body, f)
	case *ast.ForInStatement:
		varDeclaredNames(s.Left, f)
		varDeclaredNames(s.Body, f)
	case *ast.ForOfStatement:
		varDeclaredNames(s.Left, f)
		varDeclaredNames(s.Body, f)
	case *ast.WhileStatement:
		varDeclaredNames(s.Body, f)
	case *ast.DoWhileStatement:
		varDeclaredNames(s.Body, f)
	case *ast.LabeledStatement:
		varDeclaredNames(s.Body, f)
	case *ast.WithStatement:
		varDeclaredNames(s.Body, f)
	case *ast.TryStatement:
		varDeclaredNames(s.Block, f)
		if h, ok := s.Handler.(*ast.CatchClause); ok {
			varDeclaredNames(h.Body, f)
		}
		varDeclaredNames(s.Finalizer, f)
	case *ast.SwitchStatement:
		for _, c := range s.Cases {
			if c, ok := c.(*ast.SwitchCase); ok {
				for _, x := range c.Consequent {
					varDeclaredNames(x, f)
				}
			}
		}
	case *ast.ExportNamedDeclaration:
		varDeclaredNames(s.Declaration, f)
	}
}

// boundNames calls f for each identifier that a binding pattern binds.
func boundNames(n ast.Node, f func(*ast.Identifier)) {
	switch n := n.(type) {
	case *ast.Identifier:
		f(n)
	case *ast.AssignmentPattern:
		boundNames(n.Left, f)
	case *ast.ArrayPattern:
		for _, e := range n.Elements {
			boundNames(e, f)
		}
	case *ast.ObjectPattern:
		for _, p := range n.Properties {
			if prop, ok := p.(*ast.Property); ok {
				boundNames(prop.Value, f)
			} else {
				boundNames(p, f)
			}
		}
	case *ast.RestElement:
		boundNames(n.Argument, f)
	}
}

// exports reports duplicate exported names and exports of names that the
// module does not declare.
func (v *estValidator) exports(program *ast.Program) {
	type export struct {
		name   string
		offset int32
	}
	var exported []export
	add := func(name string, n ast.Node) {
		exported = append(exported, export{name: name, offset: v.est.byteStart(n)})
	}
	declared := make(map[string]bool)
	declare := func(id *ast.Identifier) { declared[id.Name] = true }
	for _, s := range program.Body {
		varDeclaredNames(s, declare)
		switch s := s.(type) {
		case *ast.ExportNamedDeclaration:
			v.declaredNames(s.Declaration, declare)
			v.declaredNames(s.Declaration, func(id *ast.Identifier) {
				switch s.Declaration.(type) {
				case *ast.FunctionDeclaration, *ast.ClassDeclaration:
					if v.babel {
						add(id.Name, s)
						return
					}
				}
				add(id.Name, id)
			})
			for _, spec := range s.Specifiers {
				if spec, ok := spec.(*ast.ExportSpecifier); ok {
					name := moduleExportName(spec.Exported)
					if v.babel {
						add(name, spec)
					} else {
						add(name, spec.Exported)
					}
				}
			}
		case *ast.ExportDefaultDeclaration:
			v.declaredNames(s.Declaration, declare)
			offset := v.est.byteStart(s)
			if !v.babel {
				// espree reports the "default" keyword
				if i := v.tokenIndex(s.Range[0]); i >= 0 && i+1 < len(v.tokens) {
					offset = v.est.fromOffset16(v.tokens[i+1].Range[0])
				}
			}
			exported = append(exported, export{name: "default", offset: offset})
		case *ast.ExportAllDeclaration:
			if s.Exported != nil {
				add(moduleExportName(s.Exported), s.Exported)
			}
		case *ast.ImportDeclaration:
			for _, spec := range s.Specifiers {
				if local, ok := spec.Prop("local"); ok {
					if id, ok := local.(*ast.Identifier); ok {
						declare(id)
					}
				}
			}
		default:
			v.declaredNames(s, declare)
		}
	}

	seen := make(map[string]bool)
	for _, e := range exported {
		if seen[e.name] {
			v.errorAt(e.offset, fmt.Sprintf("Multiple exports with the same name %q", e.name))
			break
		}
		seen[e.name] = true
	}

	for _, s := range program.Body {
		s, ok := s.(*ast.ExportNamedDeclaration)
		if !ok || s.Source != nil {
			continue
		}
		for _, spec := range s.Specifiers {
			if spec, ok := spec.(*ast.ExportSpecifier); ok {
				if id, ok := spec.Local.(*ast.Identifier); ok && !declared[id.Name] {
					v.errs = append(v.errs, estValidationError{
						offset: v.est.byteStart(id),
						late:   true,
						text:   fmt.Sprintf("%q is not declared in this file", id.Name),
					})
					return
				}
			}
		}
	}
}

// declaredNames calls f for the names that a top-level declaration
// declares, other than those of var declarations.
func (v *estValidator) declaredNames(n ast.Node, f func(*ast.Identifier)) {
	switch n := n.(type) {
	case *ast.VariableDeclaration:
		for _, d := range n.Declarations {
			if d, ok := d.(*ast.VariableDeclarator); ok {
				boundNames(d.ID, f)
			}
		}
	case *ast.FunctionDeclaration:
		if id, ok := n.ID.(*ast.Identifier); ok {
			f(id)
		}
	case *ast.ClassDeclaration:
		if id, ok := n.ID.(*ast.Identifier); ok {
			f(id)
		}
	}
}

func moduleExportName(n ast.Node) string {
	switch n := n.(type) {
	case *ast.Identifier:
		return n.Name
	case *ast.Literal:
		s, _ := n.Value.(string)
		return s
	}
	return ""
}

// validateTSESTree reports the errors that typescript-estree reports and
// esbuild reports only in its visit pass, or not at all. typescript-estree
// throws for TypeScript's syntactic diagnostics, which include legacy octal
// literals and escape sequences in any code, for-in initializers and
// optional chains in "new" expressions, and for some invalid assignment
// targets.
func (p *parser) validateTSESTree(program *ast.Program) {
	v := &estValidator{
		est:    p.est,
		src:    p.source.Contents,
		tokens: program.Tokens,
	}
	ast.Walk(program, func(n ast.Node) bool {
		v.tsChecks(n)
		switch n := n.(type) {
		case *ast.Literal:
			if _, ok := n.Parent.(*ast.JSXAttribute); !ok && n.Regex == nil {
				v.tsLiteral(n)
			}
		case *ast.TemplateLiteral:
			if tagged, ok := n.Parent.(*ast.TaggedTemplateExpression); !ok || tagged.Quasi != ast.Node(n) {
				v.tsTemplate(n)
			}
		case *ast.ForInStatement:
			if decl, ok := n.Left.(*ast.VariableDeclaration); ok {
				for _, d := range decl.Declarations {
					if d, ok := d.(*ast.VariableDeclarator); ok && d.Init != nil {
						v.error(d, "Variable initializers inside for-in loops are not allowed")
					}
				}
			}
			v.tsAssignmentPattern(n.Left)
		case *ast.NewExpression:
			v.newWithOptionalChain(n)
		case *ast.ForOfStatement:
			v.tsAssignmentPattern(n.Left)
		case *ast.ObjectExpression:
			v.tsObjectLiteral(n)
		case *ast.ClassDeclaration:
			v.tsExportAfterAbstract(n)
		case *ast.UpdateExpression:
			if !tsValidAssignmentTarget(n.Argument) {
				offset := v.est.byteStart(n.Argument)
				if i := v.tokenIndex(n.Argument.GetRange()[0]); i > 0 && v.parenthesized(n.Argument) {
					// TypeScript reports the parenthesized expression
					offset = v.est.fromOffset16(v.tokens[i-1].Range[0])
				}
				v.errorAt(offset, "Invalid assignment target")
			}
		case *ast.AssignmentExpression:
			if n.Operator == "=" {
				v.tsAssignmentPattern(n.Left)
			}
			switch n.Left.(type) {
			case *ast.UnaryExpression, *ast.BinaryExpression, *ast.LogicalExpression, *ast.UpdateExpression,
				*ast.AwaitExpression, *ast.ConditionalExpression, *ast.ArrowFunctionExpression, *ast.YieldExpression,
				*ast.TSTypeAssertion:
				// TypeScript parses such an expression and then expects the end
				// of the statement at the "="
				if !v.parenthesized(n.Left) {
					if i := v.tokenIndexAfter(n.Left); i >= 0 {
						v.errorAt(v.est.fromOffset16(v.tokens[i].Range[0]), "Invalid assignment target")
					}
				}
			}
		}
		return true
	}, nil)
	if len(v.errs) > 0 {
		sort.SliceStable(v.errs, func(i, j int) bool { return v.errs[i].offset < v.errs[j].offset })
		p.log.AddError(&p.tracker, logger.Range{Loc: logger.Loc{Start: v.errs[0].offset}}, v.errs[0].text)
	}
}

func (v *estValidator) tsLiteral(n *ast.Literal) {
	start, end := v.est.byteStart(n), v.est.byteEnd(n)
	if start < 0 || int(end) > len(v.src) || start >= end {
		return
	}
	text := v.src[start:end]
	switch n.Value.(type) {
	case float64:
		if len(text) > 1 && text[0] == '0' && text[1] >= '0' && text[1] <= '9' {
			v.error(n, "Legacy octal literals are not allowed")
		}
	case string:
		if i := findLegacyOctalEscape(text); i >= 0 {
			v.errorAt(start+int32(i), "Legacy octal escape sequences are not allowed")
		}
	}
}

func (v *estValidator) tsTemplate(n *ast.TemplateLiteral) {
	for _, q := range n.Quasis {
		start, end := v.est.byteStart(q), v.est.byteEnd(q)
		if start < 0 || int(end) > len(v.src) || start >= end {
			continue
		}
		if i := findLegacyOctalEscape(v.src[start:end]); i >= 0 {
			v.errorAt(start+int32(i), "Legacy octal escape sequences cannot be used in template literals")
			return
		}
	}
}

// The checks below are those that typescript-estree 8.74.0 added for object
// and array literals that are destructuring assignment targets, for object
// literal methods and for the order of modifiers.

const tsInvalidDestructuringTarget = "The left-hand side of an assignment expression must be a variable or a property access."

// tsAssignmentPattern checks the elements of an object or array literal
// that is the target of a destructuring assignment or of a for-in or for-of
// loop. Binding patterns are not checked: TypeScript parses only names and
// patterns there.
func (v *estValidator) tsAssignmentPattern(n ast.Node) {
	switch n := n.(type) {
	case *ast.ObjectPattern:
		for _, p := range n.Properties {
			switch p := p.(type) {
			case *ast.Property:
				if p.Method || p.Kind == "get" || p.Kind == "set" {
					v.errorAt(v.tsPropertyNameStart(p), "Property assignment expected.")
				} else if !p.Shorthand {
					v.tsDestructuringTarget(p.Value, tsInvalidDestructuringTarget)
				}
			case *ast.RestElement:
				v.tsDestructuringTarget(p.Argument, "The target of an object rest assignment must be a variable or a property access.")
			}
		}
	case *ast.ArrayPattern:
		for _, element := range n.Elements {
			switch element := element.(type) {
			case nil:
			case *ast.RestElement:
				if initializer, ok := element.Argument.(*ast.AssignmentPattern); ok && !v.parenthesized(initializer) {
					if i := v.tokenIndexAfter(initializer.Left); i >= 0 {
						v.errorAt(v.est.fromOffset16(v.tokens[i].Range[0]), "A rest element cannot have an initializer.")
					}
					continue
				}
				v.tsDestructuringTarget(element.Argument, tsInvalidDestructuringTarget)
			default:
				v.tsDestructuringTarget(element, tsInvalidDestructuringTarget)
			}
		}
	}
}

// tsDestructuringTarget checks an element of a destructuring assignment,
// "b" in "({ a: b } = x)" or "[b = 1] = x": without its default value, it
// must be a valid assignment target or an object or array literal, which is
// checked in turn.
func (v *estValidator) tsDestructuringTarget(n ast.Node, message string) {
	target := n
	if initializer, ok := n.(*ast.AssignmentPattern); ok && !v.parenthesized(initializer) {
		target = initializer.Left
	}
	switch target.(type) {
	case *ast.ObjectPattern, *ast.ArrayPattern:
		// A parenthesized literal is a parenthesized expression to
		// TypeScript, which is not a valid target
		if !v.parenthesized(target) {
			v.tsAssignmentPattern(target)
			return
		}
	default:
		if tsValidAssignmentTarget(target) {
			return
		}
	}
	offset := v.est.byteStart(target)
	if i := v.tokenIndex(target.GetRange()[0]); i > 0 && v.parenthesized(target) {
		offset = v.est.fromOffset16(v.tokens[i-1].Range[0])
	}
	v.errorAt(offset, message)
}

// tsObjectLiteral checks an object literal that is not a destructuring
// target: a shorthand property cannot have a default value, and a method or
// accessor cannot be optional.
func (v *estValidator) tsObjectLiteral(n *ast.ObjectExpression) {
	for _, p := range n.Properties {
		p, ok := p.(*ast.Property)
		if !ok {
			continue
		}
		if initializer, ok := p.Value.(*ast.AssignmentPattern); ok && p.Shorthand {
			if i := v.tokenIndexAfter(initializer.Left); i >= 0 {
				v.errorAt(v.est.fromOffset16(v.tokens[i].Range[0]), "Did you mean to use a ':'? An '=' can only follow a property name when the containing object literal is part of a destructuring pattern.")
			}
		}
		if (p.Method || p.Kind == "get" || p.Kind == "set") && p.Optional {
			for i := v.tokenIndexAfter(p.Key); i >= 0 && i < len(v.tokens) && v.tokens[i].Range[0] < p.Value.GetRange()[0]; i++ {
				if v.tokens[i].Value == "?" {
					v.errorAt(v.est.fromOffset16(v.tokens[i].Range[0]), "An object member cannot be declared optional.")
					break
				}
			}
		}
	}
}

// tsPropertyNameStart is the offset of a property's name, which for a
// computed name is its "[".
func (v *estValidator) tsPropertyNameStart(p *ast.Property) int32 {
	if p.Computed {
		if i := v.tokenIndex(p.Key.GetRange()[0]); i > 0 {
			for j := i - 1; j >= 0; j-- {
				if v.tokens[j].Value == "[" {
					return v.est.fromOffset16(v.tokens[j].Range[0])
				}
			}
		}
	}
	return v.est.byteStart(p.Key)
}

// tsExportAfterAbstract reports "abstract export class": the export
// modifier must come first.
func (v *estValidator) tsExportAfterAbstract(n *ast.ClassDeclaration) {
	if !n.Abstract {
		return
	}
	start := n.GetRange()[0]
	if len(n.Decorators) > 0 {
		start = n.Decorators[len(n.Decorators)-1].GetRange()[1]
	}
	abstract := false
	for i := sort.Search(len(v.tokens), func(i int) bool { return v.tokens[i].Range[0] >= start }); i < len(v.tokens); i++ {
		switch v.tokens[i].Value {
		case "abstract":
			abstract = true
		case "export":
			if abstract {
				v.errorAt(v.est.fromOffset16(v.tokens[i].Range[0]), "'export' modifier must precede 'abstract' modifier.")
				return
			}
		case "class":
			return
		}
	}
}

// tsValidAssignmentTarget follows isValidAssignmentTarget in
// typescript-estree, which checks the operand of "++" and "--".
func tsValidAssignmentTarget(n ast.Node) bool {
	switch n := n.(type) {
	case *ast.Identifier:
		return true
	case *ast.MemberExpression:
		return !n.Optional
	case *ast.TSAsExpression:
		return tsValidAssignmentTarget(n.Expression)
	case *ast.TSSatisfiesExpression:
		return tsValidAssignmentTarget(n.Expression)
	case *ast.TSTypeAssertion:
		return tsValidAssignmentTarget(n.Expression)
	case *ast.TSNonNullExpression:
		return tsValidAssignmentTarget(n.Expression)
	case *ast.TSInstantiationExpression:
		return tsValidAssignmentTarget(n.Expression)
	}
	return false
}
