package js_parser

import (
	"github.com/octoberswimmer/skyfire/estree/ast"
	"github.com/octoberswimmer/skyfire/internal/js_ast"
	"github.com/octoberswimmer/skyfire/internal/js_lexer"
	"github.com/octoberswimmer/skyfire/internal/logger"
)

// estCopyExprToBinding copies what was recorded for an expression to the
// binding that convertExprToBinding made from it.
func (p *parser) estCopyExprToBinding(expr js_ast.Expr, binding js_ast.Binding) {
	if r, ok := p.est.exprs[expr.Data]; ok {
		if _, ok := p.est.bindings[binding.Data]; !ok {
			p.est.bindings[binding.Data] = r
		}
	}
	if info := p.est.exprTSOf(expr); info != nil {
		p.est.bindingTS[binding.Data] = info
	}
}

// estApplyTypeArgs handles type arguments that follow an expression, as in
// "f<T>()" or "f<T>". If a call, a "new" call or a tagged template follows,
// the type arguments are kept for it; otherwise the expression becomes an
// instantiation expression.
func (p *parser) estApplyTypeArgs(left js_ast.Expr, typeArgs ast.Node, level js_ast.L, start int32) js_ast.Expr {
	switch p.lexer.Token {
	case js_lexer.TOpenParen, js_lexer.TNoSubstitutionTemplateLiteral, js_lexer.TTemplateHead:
		p.est.pendingTypeArgs = typeArgs
		return left
	}
	p.estNoteExpr(left, start, p.est.byteStart(typeArgs))
	return js_ast.Expr{Loc: left.Loc, Data: &js_ast.ETSExpr{Kind: js_ast.TSExprInstantiation, Value: left, Type: typeArgs}}
}

// estTakeTypeArgs attaches pending type arguments to a call or tagged
// template.
func (p *parser) estTakeTypeArgs(e js_ast.E) {
	if typeArgs := p.estTakePendingTypeArgs(); typeArgs != nil {
		p.est.typeArgs[e] = typeArgs
	}
}

// estTakePendingTypeArgs returns and clears the pending type arguments. A
// call takes them before its arguments are parsed so that a call in the
// arguments does not take them.
func (p *parser) estTakePendingTypeArgs() ast.Node {
	typeArgs := p.est.pendingTypeArgs
	p.est.pendingTypeArgs = nil
	return typeArgs
}

// estFnTypeParameters parses the type parameters of a function. They are
// stored for the function whose parameter list starts at the next token.
func (p *parser) estFnTypeParameters() {
	if p.est == nil {
		p.skipTypeScriptTypeParameters(allowConstModifier)
		return
	}
	if typeParams := p.tsTypeParametersOpt(allowConstModifier); typeParams != nil {
		p.estFnAt(p.lexer.Loc()).typeParams = typeParams
	}
}

// estParseAngleBracketPrefix parses an expression that starts with "<" in
// a TypeScript file that is not a TSX file: "<T>(x) => x" (an arrow
// function with type parameters) or "<T>x" (a type assertion).
func (p *parser) estParseAngleBracketPrefix(loc logger.Loc, level js_ast.L, errors *deferredErrors, flags exprFlag) js_ast.Expr {
	old := p.lexer
	if result := p.trySkipTypeScriptTypeParametersThenOpenParenWithBacktracking(); result != didNotSkipAnything {
		// Decide between an arrow function and a type assertion of a
		// parenthesized expression by looking for "=>" after the parameters
		isArrow := result == definitelyTypeParameters || p.estIsArrowAfterParens()
		p.lexer = old
		if isArrow {
			typeParams := p.tsTypeParametersOpt(allowConstModifier)
			p.lexer.Expect(js_lexer.TOpenParen)
			return p.parseParenExpr(loc, level, parenExprOpts{forceArrowFn: true, estTypeParams: typeParams})
		}
	}
	p.lexer = old

	// "<T>x"
	p.lexer.Next()
	typ := p.tsType(0)
	p.lexer.ExpectGreaterThan(false /* isInsideJSXElement */)
	valueStart := p.lexer.Loc().Start
	value := p.parseExprCommon(js_ast.LPrefix, errors, flags)
	p.estNoteExpr(value, valueStart, p.estPrevEnd())
	return js_ast.Expr{Loc: loc, Data: &js_ast.ETSExpr{Kind: js_ast.TSExprTypeAssertion, Value: value, Type: typ}}
}

// estIsArrowAfterParens reports whether the parenthesized list at the
// current "(" is followed by "=>" or by a return type and "=>".
func (p *parser) estIsArrowAfterParens() (result bool) {
	old := p.lexer
	p.lexer.IsLogDisabled = true
	defer func() {
		r := recover()
		if _, isLexerPanic := r.(js_lexer.LexerPanic); isLexerPanic {
			result = false
		} else if r != nil {
			panic(r)
		}
		p.lexer = old
	}()
	depth := 0
	for {
		switch p.lexer.Token {
		case js_lexer.TOpenParen, js_lexer.TOpenBracket, js_lexer.TOpenBrace:
			depth++
		case js_lexer.TCloseParen, js_lexer.TCloseBracket, js_lexer.TCloseBrace:
			depth--
		case js_lexer.TEndOfFile:
			return false
		}
		p.lexer.Next()
		if depth == 0 {
			break
		}
	}
	if p.lexer.Token == js_lexer.TEqualsGreaterThan {
		return true
	}
	if p.lexer.Token == js_lexer.TColon {
		return p.trySkipTypeScriptArrowReturnTypeWithBacktracking()
	}
	return false
}

// estClassIndexSignature parses the rest of an index signature in a class
// body, "[key: string]: any;", after "[key". The member is recorded for the
// property that starts at startLoc.
func (p *parser) estClassIndexSignature(startLoc logger.Loc, keyRange logger.Range, key js_ast.Expr, opts propertyOpts) js_ast.Property {
	r := p.estc.exprRange(key)
	name, _ := p.estc.identAt(r.start)
	param := &ast.Identifier{Name: name}
	param.TypeAnnotation = p.tsTypeAnnotation()
	p.tsSet(param, r.start, p.estPrevEnd())
	p.lexer.Expect(js_lexer.TCloseBracket)
	sig := &ast.TSIndexSignature{Parameters: []ast.Node{param}, Static: opts.isStatic, Readonly: opts.tsReadonly, Accessibility: opts.tsAccessibility}
	if p.lexer.Token == js_lexer.TColon {
		sig.TypeAnnotation = p.tsTypeAnnotation()
	}
	p.lexer.ExpectOrInsertSemicolon()
	p.estPropAt(startLoc).member = sig
	return js_ast.Property{Loc: startLoc, Key: key, Kind: js_ast.PropertyField}
}

// estBabel reports whether the parser runs in ESTree mode with the
// @babel/eslint-parser flavor. That flavor rejects the syntax that Babel
// rejects with the options Salesforce Code Analyzer passes to it: the
// "decorators" plugin with decoratorsBeforeExport set to false, the "jsx"
// plugin, and no other syntax plugins.
// estTSFlavor reports whether the parser produces the typescript-estree
// flavor. That flavor accepts the code that TypeScript's parser accepts,
// including code for which TypeScript reports errors only in its checker
// and esbuild's parse pass reports an error.
func (p *parser) estTSFlavor() bool {
	return p.est != nil && p.est.flavor == ast.FlavorTSESTree
}

// estNextIsIdentifierOrLiteralOnSameLine reports whether the current token,
// which follows "await" or "yield", is an identifier, a keyword or a
// literal on the same line, as TypeScript's
// nextTokenIsIdentifierOrKeywordOrLiteralOnSameLine checks.
func (p *parser) estNextIsIdentifierOrLiteralOnSameLine() bool {
	if p.lexer.HasNewlineBefore {
		return false
	}
	switch p.lexer.Token {
	case js_lexer.TNumericLiteral, js_lexer.TBigIntegerLiteral, js_lexer.TStringLiteral:
		return true
	}
	return p.lexer.IsIdentifierOrKeyword()
}

// estMarkRestParam records that a parameter binding is a rest parameter.
func (p *parser) estMarkRestParam(b js_ast.Binding) {
	if b.Data == nil {
		return
	}
	if p.est.restParams == nil {
		p.est.restParams = make(map[js_ast.B]bool)
	}
	p.est.restParams[b.Data] = true
}

// estMarkRestElement records an array pattern element of the
// typescript-estree flavor that is a rest element. TypeScript accepts
// elements after it, so it need not be the last one.
func (p *parser) estMarkRestElement(b js_ast.Binding) {
	if b.Data == nil || b.Data == js_ast.BMissingShared {
		return
	}
	if p.est.restElements == nil {
		p.est.restElements = make(map[js_ast.B]bool)
	}
	p.est.restElements[b.Data] = true
}

// estMethodMarker reports whether the current token is a "?" or "!" after
// the name of an object literal method, as in "{ m?() {} }" or
// "{ m!<T>() {} }", which the typescript-estree flavor accepts as
// TypeScript's parser does.
func (p *parser) estMethodMarker() bool {
	if !p.estTSFlavor() || (p.lexer.Token != js_lexer.TQuestion && p.lexer.Token != js_lexer.TExclamation) {
		return false
	}
	old := p.lexer
	defer func() { p.lexer = old }()
	p.lexer.Next()
	return p.lexer.Token == js_lexer.TOpenParen || p.lexer.Token == js_lexer.TLessThan
}

func (p *parser) estBabel() bool {
	return p.est != nil && p.est.flavor == ast.FlavorBabel
}

// estBabelReject adds an error for syntax that Babel rejects.
func (p *parser) estBabelReject(r logger.Range, text string) {
	if p.estBabel() {
		p.log.AddError(&p.tracker, r, text)
	}
}

// estEspree reports whether the parse is for the espree flavor of
// JavaScript.
func (p *parser) estEspree() bool {
	return p.est != nil && p.est.flavor == ast.FlavorESTree && !p.options.ts.Parse
}

// estUsingOfInitializer reports whether the current "of" token, after
// "using" in a for loop head, is the name of a using declaration with an
// initializer, as in "for (using of = a;;)".
func (p *parser) estUsingOfInitializer() bool {
	if p.est == nil {
		return false
	}
	oldLexer := p.lexer
	p.lexer.Next()
	isInitializer := p.lexer.Token == js_lexer.TEquals
	p.lexer = oldLexer
	return isInitializer
}

// estNextIsUsing reports whether the token after the current one is
// "using".
func (p *parser) estNextIsUsing() bool {
	oldLexer := p.lexer
	p.lexer.Next()
	isUsing := p.lexer.IsContextualKeyword("using")
	p.lexer = oldLexer
	return isUsing
}

// estAwaitUsingDeclaration reports whether the current "await" token starts
// an "await using" declaration, "using" followed by a name on the same line,
// and returns the range of "using".
func (p *parser) estAwaitUsingDeclaration() (logger.Range, bool) {
	oldLexer := p.lexer
	defer func() { p.lexer = oldLexer }()
	p.lexer.Next()
	if !p.lexer.IsContextualKeyword("using") || p.lexer.HasNewlineBefore {
		return logger.Range{}, false
	}
	usingRange := p.lexer.Range()
	p.lexer.Next()
	return usingRange, p.lexer.Token == js_lexer.TIdentifier && !p.lexer.HasNewlineBefore
}

// estNextIsOpenBrace reports whether the token after the current one is
// "{".
func (p *parser) estNextIsOpenBrace() bool {
	oldLexer := p.lexer
	p.lexer.Next()
	isOpenBrace := p.lexer.Token == js_lexer.TOpenBrace
	p.lexer = oldLexer
	return isOpenBrace
}

// estEspreeReject adds an error for the token at r, which espree rejects as
// syntax that acorn does not support.
func (p *parser) estEspreeReject(r logger.Range) {
	if p.estEspree() {
		p.log.AddError(&p.tracker, r, "Unexpected \""+p.source.TextForRange(r)+"\"")
	}
}

// estBabelRejectPlugin adds an error for syntax that needs a Babel parser
// plugin that Code Analyzer does not enable.
func (p *parser) estBabelRejectPlugin(r logger.Range, plugin string) {
	p.estBabelReject(r, "This syntax requires the Babel parser plugin \""+plugin+"\"")
}
