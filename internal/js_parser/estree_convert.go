package js_parser

// This file converts the AST of esbuild's parse pass, together with the
// information recorded in estreeState, into estree/ast nodes. It never runs
// esbuild's visit pass, so the result reflects the source as written: no
// lowering, constant folding or dead code removal has happened.

import (
	"math/big"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/octoberswimmer/skyfire/estree/ast"
	iast "github.com/octoberswimmer/skyfire/internal/ast"
	"github.com/octoberswimmer/skyfire/internal/helpers"
	"github.com/octoberswimmer/skyfire/internal/js_ast"
	"github.com/octoberswimmer/skyfire/internal/js_lexer"
	"github.com/octoberswimmer/skyfire/internal/logger"
)

type estConv struct {
	p   *parser
	est *estreeState
	src string
	ts  bool // produce the typescript-estree flavor

	// babel produces the @babel/eslint-parser flavor, which follows espree
	// except where babel is checked
	babel bool

	// TemplateElement nodes by the UTF-16 start of their token, for the
	// Babel flavor's template token values
	templateElements map[int]*ast.TemplateElement

	// UTF-16 start offsets of Identifier nodes, for token classification
	identStarts map[int]bool

	// UTF-16 start offsets of identifiers that typescript-estree reports as
	// JSXIdentifier tokens
	jsxIdentStarts map[int]bool
	// Starts of the names in JSX namespaced names, which typescript-estree
	// makes Identifier tokens
	jsxNamespaceStarts map[int]bool
}

func (p *parser) newESTreeConverter() *estConv {
	return &estConv{
		p:     p,
		est:   p.est,
		src:   p.source.Contents,
		ts:    p.est.flavor == ast.FlavorTSESTree,
		babel: p.est.flavor == ast.FlavorBabel,
	}
}

////////////////////////////////////////////////////////////////////////////////
// Positions

func (est *estreeState) initPositions(src string) {
	ascii := true
	for i := 0; i < len(src); i++ {
		if src[i] >= 0x80 {
			ascii = false
			break
		}
	}
	if !ascii {
		est.utf16 = make([]int32, len(src)+1)
		u := int32(0)
		for i := 0; i < len(src); {
			r, size := utf8.DecodeRuneInString(src[i:])
			for j := 0; j < size; j++ {
				est.utf16[i+j] = u
			}
			if r >= 0x10000 {
				u += 2
			} else {
				u++
			}
			i += size
		}
		est.utf16[len(src)] = u
	}
	est.lineStarts = []int32{0}
	for i := 0; i < len(src); i++ {
		switch src[i] {
		case '\n':
			est.lineStarts = append(est.lineStarts, int32(i+1))
		case '\r':
			if i+1 < len(src) && src[i+1] == '\n' {
				i++
			}
			est.lineStarts = append(est.lineStarts, int32(i+1))
		case 0xE2:
			// U+2028 and U+2029 are encoded as E2 80 A8 and E2 80 A9
			if i+2 < len(src) && src[i+1] == 0x80 && (src[i+2] == 0xA8 || src[i+2] == 0xA9) {
				est.lineStarts = append(est.lineStarts, int32(i+3))
				i += 2
			}
		}
	}
}

// dropEscapedLineSeparators removes the line starts that follow a U+2028 or
// U+2029 escaped with a backslash in a string or template literal. Babel
// does not count those as line breaks in its locations.
func (est *estreeState) dropEscapedLineSeparators(src string, tokens []js_lexer.TokenRecord) {
	drop := map[int32]bool{}
	for _, t := range tokens {
		switch t.Kind {
		case js_lexer.TStringLiteral, js_lexer.TNoSubstitutionTemplateLiteral,
			js_lexer.TTemplateHead, js_lexer.TTemplateMiddle, js_lexer.TTemplateTail:
		default:
			continue
		}
		for i := t.Start; i+3 < t.End; i++ {
			if src[i] != '\\' {
				continue
			}
			if src[i+1] == 0xE2 && src[i+2] == 0x80 && (src[i+3] == 0xA8 || src[i+3] == 0xA9) {
				drop[i+4] = true
			}
			i++
		}
	}
	if len(drop) == 0 {
		return
	}
	kept := est.lineStarts[:0]
	for _, start := range est.lineStarts {
		if !drop[start] {
			kept = append(kept, start)
		}
	}
	est.lineStarts = kept
}

func (est *estreeState) offset16(b int32) int {
	if est.utf16 == nil {
		return int(b)
	}
	if int(b) >= len(est.utf16) {
		return int(est.utf16[len(est.utf16)-1])
	}
	return int(est.utf16[b])
}

func (est *estreeState) position(b int32) ast.Position {
	line := sort.Search(len(est.lineStarts), func(i int) bool { return est.lineStarts[i] > b }) - 1
	if line < 0 {
		line = 0
	}
	return ast.Position{Line: line + 1, Column: est.offset16(b) - est.offset16(est.lineStarts[line])}
}

func (est *estreeState) rangeLoc(start int32, end int32) (ast.Range, ast.SourceLocation) {
	return ast.Range{est.offset16(start), est.offset16(end)},
		ast.SourceLocation{Start: est.position(start), End: est.position(end)}
}

// set sets the range and location of a node from byte offsets.
func (c *estConv) set(n ast.Node, start int32, end int32) ast.Node {
	r, loc := c.est.rangeLoc(start, end)
	ast.SetRange(n, r)
	ast.SetLoc(n, loc)
	return n
}

func (c *estConv) setR(n ast.Node, r estRange) ast.Node {
	return c.set(n, r.start, r.end)
}

////////////////////////////////////////////////////////////////////////////////
// Tokens

// tokenIndexAt returns the index of the first token that starts at or after
// pos.
func (c *estConv) tokenIndexAt(pos int32) int {
	return sort.Search(len(c.p.lexer.Tokens), func(i int) bool { return c.p.lexer.Tokens[i].Start >= pos })
}

func (c *estConv) tokenAt(pos int32) (js_lexer.TokenRecord, bool) {
	tokens := c.p.lexer.Tokens
	i := c.tokenIndexAt(pos)
	if i < len(tokens) && tokens[i].Start == pos {
		// A later record with the same start supersedes this one
		for i+1 < len(tokens) && tokens[i+1].Start == pos {
			i++
		}
		return tokens[i], true
	}
	return js_lexer.TokenRecord{}, false
}

// tokenEnd returns the end of the token that starts at pos.
func (c *estConv) tokenEnd(pos int32) int32 {
	if t, ok := c.tokenAt(pos); ok {
		return t.End
	}
	return pos + js_lexer.RangeOfIdentifier(c.p.source, logger.Loc{Start: pos}).Len
}

// tokenBefore returns the last token that ends at or before pos.
func (c *estConv) tokenBefore(pos int32) (js_lexer.TokenRecord, bool) {
	i := sort.Search(len(c.p.lexer.Tokens), func(i int) bool { return c.p.lexer.Tokens[i].End > pos }) - 1
	if i >= 0 {
		return c.p.lexer.Tokens[i], true
	}
	return js_lexer.TokenRecord{}, false
}

// tokenAfter returns the first token that starts at or after pos.
func (c *estConv) tokenAfter(pos int32) (js_lexer.TokenRecord, bool) {
	i := c.tokenIndexAt(pos)
	if i < len(c.p.lexer.Tokens) {
		return c.p.lexer.Tokens[i], true
	}
	return js_lexer.TokenRecord{}, false
}

func (c *estConv) text(start int32, end int32) string {
	if start < 0 || end > int32(len(c.src)) || start > end {
		return ""
	}
	return c.src[start:end]
}

////////////////////////////////////////////////////////////////////////////////
// Ranges

func (c *estConv) exprRange(e js_ast.Expr) estRange {
	if isZeroSizeExpr(e.Data) {
		return estRange{e.Loc.Start, c.tokenEnd(e.Loc.Start)}
	}
	if r, ok := c.est.exprs[e.Data]; ok {
		return r
	}
	return c.structuralExprRange(e)
}

func (c *estConv) outerRange(e js_ast.Expr) estRange {
	if isZeroSizeExpr(e.Data) {
		if r, ok := c.est.zeroSizeParens(e); ok {
			return r
		}
		return c.exprRange(e)
	}
	if r, ok := c.est.parens[e.Data]; ok {
		return r
	}
	return c.exprRange(e)
}

func (c *estConv) isParenthesized(e js_ast.Expr) bool {
	if isZeroSizeExpr(e.Data) {
		_, ok := c.est.zeroSizeParens(e)
		return ok
	}
	_, ok := c.est.parens[e.Data]
	return ok
}

// structuralExprRange computes the range of an expression that the parser
// did not record from the ranges of its parts.
func (c *estConv) structuralExprRange(e js_ast.Expr) estRange {
	start := e.Loc.Start
	switch d := e.Data.(type) {
	case *js_ast.EDot:
		return estRange{c.outerRange(d.Target).start, c.tokenEnd(d.NameLoc.Start)}
	case *js_ast.EIndex:
		if _, ok := d.Index.Data.(*js_ast.EPrivateIdentifier); ok {
			return estRange{c.outerRange(d.Target).start, c.tokenEnd(d.Index.Loc.Start)}
		}
		return estRange{c.outerRange(d.Target).start, d.CloseBracketLoc.Start + 1}
	case *js_ast.ECall:
		return estRange{c.outerRange(d.Target).start, d.CloseParenLoc.Start + 1}
	case *js_ast.ENew:
		if d.CloseParenLoc.Start > 0 {
			return estRange{start, d.CloseParenLoc.Start + 1}
		}
		return estRange{start, c.outerRange(d.Target).end}
	case *js_ast.EBinary:
		return estRange{c.outerRange(d.Left).start, c.outerRange(d.Right).end}
	case *js_ast.EArray:
		return estRange{start, d.CloseBracketLoc.Start + 1}
	case *js_ast.EObject:
		return estRange{start, d.CloseBraceLoc.Start + 1}
	case *js_ast.ESpread:
		return estRange{start, c.outerRange(d.Value).end}
	case *js_ast.EIf:
		return estRange{c.outerRange(d.Test).start, c.outerRange(d.No).end}
	case *js_ast.EJSXText:
		return estRange{start, start + int32(len(d.Raw))}
	case *js_ast.ENewTarget:
		return estRange{d.Range.Loc.Start, d.Range.End()}
	case *js_ast.EImportMeta:
		return estRange{start, start + d.RangeLen}
	}
	return estRange{start, c.tokenEnd(start)}
}

func (c *estConv) bindingRange(b js_ast.Binding) estRange {
	if r, ok := c.est.bindings[b.Data]; ok {
		return r
	}
	switch d := b.Data.(type) {
	case *js_ast.BArray:
		return estRange{b.Loc.Start, d.CloseBracketLoc.Start + 1}
	case *js_ast.BObject:
		return estRange{b.Loc.Start, d.CloseBraceLoc.Start + 1}
	}
	return estRange{b.Loc.Start, c.tokenEnd(b.Loc.Start)}
}

// stmtRange returns the range of the statement itself, without an "export"
// keyword or decorators that were recorded around it.
func (c *estConv) stmtRange(s js_ast.Stmt) estRange {
	if list := c.est.stmts[s.Data]; len(list) > 0 {
		return list[0]
	}
	return c.structuralStmtRange(s)
}

// outerStmtRange returns the widest range recorded for a statement.
func (c *estConv) outerStmtRange(s js_ast.Stmt) estRange {
	if list := c.est.stmts[s.Data]; len(list) > 0 {
		return list[len(list)-1]
	}
	return c.structuralStmtRange(s)
}

func (c *estConv) structuralStmtRange(s js_ast.Stmt) estRange {
	switch d := s.Data.(type) {
	case *js_ast.SEmpty:
		return estRange{s.Loc.Start, s.Loc.Start + 1}
	case *js_ast.SDebugger:
		end := c.tokenEnd(s.Loc.Start)
		if t, ok := c.tokenAfter(end); ok && t.Kind == js_lexer.TSemicolon {
			end = t.End
		}
		return estRange{s.Loc.Start, end}
	case *js_ast.SBlock:
		return estRange{s.Loc.Start, d.CloseBraceLoc.Start + 1}
	case *js_ast.SExpr:
		return c.outerRange(d.Value)
	case *js_ast.SLocal:
		end := s.Loc.Start
		if len(d.Decls) > 0 {
			end = c.declRange(d.Decls[len(d.Decls)-1]).end
		}
		return estRange{s.Loc.Start, end}
	}
	return estRange{s.Loc.Start, c.tokenEnd(s.Loc.Start)}
}

////////////////////////////////////////////////////////////////////////////////
// Names

func (c *estConv) refName(ref iast.Ref) string {
	if ref.SourceIndex&0x80000000 != 0 && ref.SourceIndex != ^uint32(0) {
		return c.p.loadNameFromRef(ref)
	}
	if int(ref.InnerIndex) < len(c.p.symbols) {
		return c.p.symbols[ref.InnerIndex].OriginalName
	}
	return ""
}

// identAt returns the identifier that starts at pos and its end. Escape
// sequences are decoded.
func (c *estConv) identAt(pos int32) (string, int32) {
	end := c.tokenEnd(pos)
	text := c.text(pos, end)
	if strings.IndexByte(text, '\\') >= 0 {
		text = decodeIdentifierEscapes(text)
	}
	return text, end
}

func decodeIdentifierEscapes(text string) string {
	var sb strings.Builder
	for i := 0; i < len(text); {
		if text[i] == '\\' && i+1 < len(text) && text[i+1] == 'u' {
			i += 2
			var code rune
			if i < len(text) && text[i] == '{' {
				i++
				for i < len(text) && text[i] != '}' {
					code = code*16 + hexValue(text[i])
					i++
				}
				i++
			} else {
				for j := 0; j < 4 && i < len(text); j++ {
					code = code*16 + hexValue(text[i])
					i++
				}
			}
			sb.WriteRune(code)
			continue
		}
		sb.WriteByte(text[i])
		i++
	}
	return sb.String()
}

func hexValue(c byte) rune {
	switch {
	case c >= '0' && c <= '9':
		return rune(c - '0')
	case c >= 'a' && c <= 'f':
		return rune(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return rune(c-'A') + 10
	}
	return 0
}

func (c *estConv) identifier(pos int32) *ast.Identifier {
	name, end := c.identAt(pos)
	n := &ast.Identifier{Name: name}
	c.set(n, pos, end)
	return n
}

// identifierRange makes an Identifier with the given name and range, for
// the parts of a MetaProperty.
// metaPropertyName returns the property name of a meta property that ends
// at end. It is the expected name, except in the typescript-estree flavor,
// which accepts any name.
func (c *estConv) metaPropertyName(end int32, expected string) *ast.Identifier {
	if t, ok := c.tokenBefore(end); ok && t.End == end && c.ts {
		return c.identifierRange(c.text(t.Start, t.End), t.Start, t.End)
	}
	return c.identifierRange(expected, end-int32(len(expected)), end)
}

func (c *estConv) identifierRange(name string, start int32, end int32) *ast.Identifier {
	n := &ast.Identifier{Name: name}
	c.set(n, start, end)
	return n
}

// identOrLiteral makes an Identifier or a string Literal for a module
// export name or an import attribute key. value is the decoded string.
func (c *estConv) identOrLiteral(pos int32, value string) ast.Node {
	if t, ok := c.tokenAt(pos); ok && t.Kind == js_lexer.TStringLiteral {
		return c.stringLiteral(pos, t.End, value)
	}
	return c.identifier(pos)
}

////////////////////////////////////////////////////////////////////////////////
// Literals

func (c *estConv) stringLiteral(start int32, end int32, value string) *ast.Literal {
	n := &ast.Literal{Raw: c.text(start, end), Value: value}
	c.set(n, start, end)
	return n
}

func (c *estConv) utf16String(value []uint16) string {
	return helpers.UTF16ToString(value)
}

func (c *estConv) numberLiteral(e js_ast.Expr, value float64) *ast.Literal {
	r := c.exprRange(e)
	n := &ast.Literal{Raw: c.text(r.start, r.end), Value: value}
	c.setR(n, r)
	return n
}

func (c *estConv) bigintLiteral(r estRange) *ast.Literal {
	raw := c.text(r.start, r.end)
	digits := strings.ReplaceAll(strings.TrimSuffix(raw, "n"), "_", "")
	value := new(big.Int)
	if _, ok := value.SetString(digits, 0); !ok {
		value = nil
	}
	n := &ast.Literal{Raw: raw}
	if value != nil {
		n.Value = value
		n.Bigint = value.String()
	} else {
		n.Bigint = digits
	}
	c.setR(n, r)
	return n
}

func (c *estConv) regexpLiteral(r estRange, raw string) *ast.Literal {
	slash := strings.LastIndexByte(raw, '/')
	pattern, flags := raw, ""
	if slash > 0 {
		pattern, flags = raw[1:slash], raw[slash+1:]
	}
	n := &ast.Literal{Raw: raw, Regex: &ast.RegExpInfo{Pattern: pattern, Flags: flags}}
	c.setR(n, r)
	return n
}

////////////////////////////////////////////////////////////////////////////////
// Statements

func (c *estConv) stmts(stmts []js_ast.Stmt) []ast.Node {
	out := make([]ast.Node, 0, len(stmts))
	for _, s := range stmts {
		if n := c.stmt(s); n != nil {
			out = append(out, n)
		}
	}
	return out
}

func (c *estConv) block(loc logger.Loc, b js_ast.SBlock) *ast.BlockStatement {
	n := &ast.BlockStatement{Body: c.stmts(b.Stmts)}
	c.set(n, loc.Start, b.CloseBraceLoc.Start+1)
	return n
}

func (c *estConv) stmt(s js_ast.Stmt) ast.Node {
	switch d := s.Data.(type) {
	case *js_ast.SComment, *js_ast.STypeScript, *js_ast.SLazyExport:
		return nil

	case *js_ast.SESTree:
		n, ok := d.Node.(ast.Node)
		if !ok {
			return nil
		}
		if d.IsExport {
			return c.exportNamed(s, n)
		}
		return n

	case *js_ast.SEmpty:
		return c.setR(&ast.EmptyStatement{}, c.stmtRange(s))

	case *js_ast.SDebugger:
		return c.setR(&ast.DebuggerStatement{}, c.stmtRange(s))

	case *js_ast.SBlock:
		return c.block(s.Loc, *d)

	case *js_ast.SExpr:
		n := &ast.ExpressionStatement{Expression: c.expr(d.Value)}
		if c.est.directives[d] && !c.isParenthesized(d.Value) {
			r := c.exprRange(d.Value)
			raw := c.text(r.start, r.end)
			if len(raw) >= 2 {
				directive := raw[1 : len(raw)-1]
				n.Directive = &directive
			}
		}
		return c.setR(n, c.stmtRange(s))

	case *js_ast.SDirective:
		r := c.stmtRange(s)
		return c.setR(&ast.ExpressionStatement{}, r)

	case *js_ast.SLocal:
		decl := c.varDecl(s, d)
		if d.IsExport {
			return c.exportNamed(s, decl)
		}
		return decl

	case *js_ast.SFunction:
		fn := c.fnDecl(s, d)
		if d.IsExport {
			return c.exportNamed(s, fn)
		}
		return fn

	case *js_ast.SClass:
		class := c.classDecl(s, d)
		if d.IsExport {
			return c.exportNamed(s, class)
		}
		return class

	case *js_ast.SLabel:
		n := &ast.LabeledStatement{Label: c.identifier(d.Name.Loc.Start), Body: c.stmt(d.Stmt)}
		return c.setR(n, c.stmtRange(s))

	case *js_ast.SIf:
		n := &ast.IfStatement{Test: c.expr(d.Test), Consequent: c.stmt(d.Yes)}
		if d.NoOrNil.Data != nil {
			n.Alternate = c.stmt(d.NoOrNil)
		}
		return c.setR(n, c.stmtRange(s))

	case *js_ast.SFor:
		n := &ast.ForStatement{Body: c.stmt(d.Body)}
		if d.InitOrNil.Data != nil {
			n.Init = c.forInit(d.InitOrNil, false)
		}
		if d.TestOrNil.Data != nil {
			n.Test = c.expr(d.TestOrNil)
		}
		if d.UpdateOrNil.Data != nil {
			n.Update = c.expr(d.UpdateOrNil)
		}
		return c.setR(n, c.stmtRange(s))

	case *js_ast.SForIn:
		n := &ast.ForInStatement{Left: c.forInit(d.Init, true), Right: c.expr(d.Value), Body: c.stmt(d.Body)}
		return c.setR(n, c.stmtRange(s))

	case *js_ast.SForOf:
		n := &ast.ForOfStatement{Left: c.forInit(d.Init, true), Right: c.expr(d.Value), Body: c.stmt(d.Body), Await: d.Await.Len > 0}
		return c.setR(n, c.stmtRange(s))

	case *js_ast.SWhile:
		n := &ast.WhileStatement{Test: c.expr(d.Test), Body: c.stmt(d.Body)}
		return c.setR(n, c.stmtRange(s))

	case *js_ast.SDoWhile:
		n := &ast.DoWhileStatement{Body: c.stmt(d.Body), Test: c.expr(d.Test)}
		return c.setR(n, c.stmtRange(s))

	case *js_ast.SWith:
		n := &ast.WithStatement{Object: c.expr(d.Value), Body: c.stmt(d.Body)}
		return c.setR(n, c.stmtRange(s))

	case *js_ast.STry:
		n := &ast.TryStatement{Block: c.block(d.BlockLoc, d.Block)}
		if d.Catch != nil {
			handler := &ast.CatchClause{Body: c.block(d.Catch.BlockLoc, d.Catch.Block)}
			if d.Catch.BindingOrNil.Data != nil {
				handler.Param = c.binding(d.Catch.BindingOrNil)
			}
			c.set(handler, d.Catch.Loc.Start, d.Catch.Block.CloseBraceLoc.Start+1)
			n.Handler = handler
		}
		if d.Finally != nil {
			blockStart := d.Finally.Loc.Start
			if t, ok := c.tokenAfter(d.Finally.Loc.Start + 1); ok {
				blockStart = t.Start
			}
			n.Finalizer = c.block(logger.Loc{Start: blockStart}, d.Finally.Block)
		}
		return c.setR(n, c.stmtRange(s))

	case *js_ast.SSwitch:
		n := &ast.SwitchStatement{Discriminant: c.expr(d.Test)}
		for _, cs := range d.Cases {
			sc := &ast.SwitchCase{Consequent: c.stmts(cs.Body)}
			var colonFrom int32
			if cs.ValueOrNil.Data != nil {
				sc.Test = c.expr(cs.ValueOrNil)
				colonFrom = c.outerRange(cs.ValueOrNil).end
			} else {
				colonFrom = cs.Loc.Start + int32(len("default"))
			}
			end := colonFrom
			if t, ok := c.tokenAfter(colonFrom); ok && t.Kind == js_lexer.TColon {
				end = t.End
			}
			if len(cs.Body) > 0 {
				end = c.outerStmtRange(cs.Body[len(cs.Body)-1]).end
			}
			c.set(sc, cs.Loc.Start, end)
			n.Cases = append(n.Cases, sc)
		}
		if n.Cases == nil {
			n.Cases = []ast.Node{}
		}
		return c.setR(n, c.stmtRange(s))

	case *js_ast.SReturn:
		n := &ast.ReturnStatement{}
		if d.ValueOrNil.Data != nil {
			n.Argument = c.expr(d.ValueOrNil)
		}
		return c.setR(n, c.stmtRange(s))

	case *js_ast.SThrow:
		n := &ast.ThrowStatement{Argument: c.expr(d.Value)}
		return c.setR(n, c.stmtRange(s))

	case *js_ast.SBreak:
		n := &ast.BreakStatement{}
		if d.Label != nil {
			n.Label = c.identifier(d.Label.Loc.Start)
		}
		return c.setR(n, c.stmtRange(s))

	case *js_ast.SContinue:
		n := &ast.ContinueStatement{}
		if d.Label != nil {
			n.Label = c.identifier(d.Label.Loc.Start)
		}
		return c.setR(n, c.stmtRange(s))

	case *js_ast.SImport:
		return c.importDecl(s, d)

	case *js_ast.SExportClause:
		n := &ast.ExportNamedDeclaration{Specifiers: c.exportSpecifiers(d.Items, false), Attributes: []ast.Node{}, ExportKind: c.stmtKind(s)}
		return c.setR(n, c.outerStmtRange(s))

	case *js_ast.SExportFrom:
		n := &ast.ExportNamedDeclaration{Specifiers: c.exportSpecifiers(d.Items, true), ExportKind: c.stmtKind(s)}
		n.Source, n.Attributes = c.importSource(d.ImportRecordIndex)
		return c.setR(n, c.outerStmtRange(s))

	case *js_ast.SExportStar:
		n := &ast.ExportAllDeclaration{ExportKind: c.stmtKind(s)}
		if d.Alias != nil {
			n.Exported = c.identOrLiteral(d.Alias.Loc.Start, d.Alias.OriginalName)
		}
		n.Source, n.Attributes = c.importSource(d.ImportRecordIndex)
		return c.setR(n, c.outerStmtRange(s))

	case *js_ast.SExportDefault:
		n := &ast.ExportDefaultDeclaration{ExportKind: "value"}
		switch v := d.Value.Data.(type) {
		case *js_ast.SExpr:
			n.Declaration = c.expr(v.Value)
		default:
			n.Declaration = c.stmt(d.Value)
		}
		r := c.outerStmtRange(s)
		if start, ok := c.exportStart(s); ok {
			r.start = start
		}
		return c.setR(n, r)

	case *js_ast.SExportEquals:
		n := &ast.TSExportAssignment{Expression: c.expr(d.Value)}
		return c.setR(n, c.outerStmtRange(s))

	case *js_ast.SEnum:
		return c.enumDecl(s, d)

	case *js_ast.SNamespace:
		return c.namespaceDecl(s, d)
	}
	return nil
}

func (c *estConv) stmtKind(s js_ast.Stmt) string {
	if info := c.est.stmtTS[s.Data]; info != nil && info.kind != "" {
		return info.kind
	}
	return "value"
}

// exportStart returns the start of the "export" keyword of a statement,
// which may differ from the start of its outermost range when decorators
// come before "export".
func (c *estConv) exportStart(s js_ast.Stmt) (int32, bool) {
	for _, r := range c.est.stmts[s.Data] {
		if strings.HasPrefix(c.text(r.start, r.end), "export") {
			return r.start, true
		}
	}
	return 0, false
}

// exportNamed wraps a declaration in an ExportNamedDeclaration.
func (c *estConv) exportNamed(s js_ast.Stmt, decl ast.Node) ast.Node {
	n := &ast.ExportNamedDeclaration{Declaration: decl, Specifiers: []ast.Node{}, Attributes: []ast.Node{}, ExportKind: "value"}
	if _, ok := decl.(*ast.TSInterfaceDeclaration); ok {
		n.ExportKind = "type"
	} else if _, ok := decl.(*ast.TSTypeAliasDeclaration); ok {
		n.ExportKind = "type"
	} else if declare, ok := decl.Prop("declare"); ok && declare == true {
		n.ExportKind = "type"
	}
	r := c.outerStmtRange(s)
	if start, ok := c.exportStart(s); ok {
		r.start = start
	}
	return c.setR(n, r)
}

func (c *estConv) declRange(d js_ast.Decl) estRange {
	r := c.bindingRange(d.Binding)
	if info := c.est.bindingTS[d.Binding.Data]; info != nil && info.end > r.end {
		r.end = info.end
	}
	if d.ValueOrNil.Data != nil {
		r.end = c.outerRange(d.ValueOrNil).end
	}
	return r
}

func localKindString(kind js_ast.LocalKind) string {
	switch kind {
	case js_ast.LocalLet:
		return "let"
	case js_ast.LocalConst:
		return "const"
	case js_ast.LocalUsing:
		return "using"
	case js_ast.LocalAwaitUsing:
		return "await using"
	}
	return "var"
}

func (c *estConv) varDecl(s js_ast.Stmt, d *js_ast.SLocal) ast.Node {
	n := &ast.VariableDeclaration{Kind: localKindString(d.Kind), Declarations: []ast.Node{}}
	for _, decl := range d.Decls {
		dn := &ast.VariableDeclarator{ID: c.binding(decl.Binding)}
		if info := c.est.bindingTS[decl.Binding.Data]; info != nil && info.definite {
			dn.Definite = true
		}
		if decl.ValueOrNil.Data != nil {
			dn.Init = c.expr(decl.ValueOrNil)
		}
		c.setR(dn, c.declRange(decl))
		n.Declarations = append(n.Declarations, dn)
	}
	r := c.stmtRange(s)
	if d.IsExport && len(c.est.stmts[s.Data]) < 2 {
		// The declaration was not recorded separately from "export"
		if t, ok := c.tokenAfter(r.start + 1); ok {
			r.start = t.Start
		}
	}
	return c.setR(n, r)
}

func (c *estConv) forInit(s js_ast.Stmt, isForInOf bool) ast.Node {
	switch d := s.Data.(type) {
	case *js_ast.SLocal:
		return c.varDecl(s, d)
	case *js_ast.SExpr:
		if isForInOf {
			return c.pattern(d.Value)
		}
		return c.expr(d.Value)
	}
	return c.stmt(s)
}

////////////////////////////////////////////////////////////////////////////////
// Modules

func (c *estConv) importSource(index uint32) (ast.Node, []ast.Node) {
	record := &c.p.importRecords[index]
	r := record.Range
	source := c.stringLiteral(r.Loc.Start, r.End(), record.Path.Text)
	attributes := []ast.Node{}
	if record.AssertOrWith != nil {
		for _, entry := range record.AssertOrWith.Entries {
			key := c.identOrLiteral(entry.KeyLoc.Start, helpers.UTF16ToString(entry.Key))
			valueEnd := c.tokenEnd(entry.ValueLoc.Start)
			value := c.stringLiteral(entry.ValueLoc.Start, valueEnd, helpers.UTF16ToString(entry.Value))
			attr := &ast.ImportAttribute{Key: key, Value: value}
			c.set(attr, entry.KeyLoc.Start, valueEnd)
			attributes = append(attributes, attr)
		}
	}
	return source, attributes
}

// importPhase returns the phase property of an import declaration or
// expression: "defer", "source" or "" (written as null).
func importPhase(phase iast.ImportPhase) string {
	switch phase {
	case iast.DeferPhase:
		return "defer"
	case iast.SourcePhase:
		return "source"
	}
	return ""
}

func (c *estConv) importDecl(s js_ast.Stmt, d *js_ast.SImport) ast.Node {
	n := &ast.ImportDeclaration{Specifiers: []ast.Node{}, ImportKind: c.stmtKind(s)}
	n.Phase = importPhase(c.p.importRecords[d.ImportRecordIndex].Phase)
	if d.DefaultName != nil {
		local := c.identifier(d.DefaultName.Loc.Start)
		spec := &ast.ImportDefaultSpecifier{Local: local}
		c.set(spec, d.DefaultName.Loc.Start, c.tokenEnd(d.DefaultName.Loc.Start))
		n.Specifiers = append(n.Specifiers, spec)
	}
	if d.StarNameLoc != nil {
		local := c.identifier(d.StarNameLoc.Start)
		start := d.StarNameLoc.Start
		i := c.tokenIndexAt(start)
		for i > 0 {
			i--
			if c.p.lexer.Tokens[i].Kind == js_lexer.TAsterisk {
				start = c.p.lexer.Tokens[i].Start
				break
			}
		}
		spec := &ast.ImportNamespaceSpecifier{Local: local}
		c.set(spec, start, c.tokenEnd(d.StarNameLoc.Start))
		n.Specifiers = append(n.Specifiers, spec)
	}
	if d.Items != nil {
		for _, item := range *d.Items {
			imported := c.identOrLiteral(item.AliasLoc.Start, item.Alias)
			local := c.identifier(item.Name.Loc.Start)
			spec := &ast.ImportSpecifier{Imported: imported, Local: local, ImportKind: "value"}
			start := item.AliasLoc.Start
			if info := c.est.clauseTS[item.AliasLoc]; info != nil {
				spec.ImportKind = info.kind
				if t, ok := c.tokenBefore(start); ok {
					start = t.Start
				}
			}
			c.set(spec, start, c.tokenEnd(item.Name.Loc.Start))
			n.Specifiers = append(n.Specifiers, spec)
		}
	}
	n.Source, n.Attributes = c.importSource(d.ImportRecordIndex)
	return c.setR(n, c.stmtRange(s))
}

func (c *estConv) exportSpecifiers(items []js_ast.ClauseItem, hasSource bool) []ast.Node {
	out := []ast.Node{}
	for _, item := range items {
		local := c.identOrLiteral(item.Name.Loc.Start, item.OriginalName)
		exported := c.identOrLiteral(item.AliasLoc.Start, item.Alias)
		spec := &ast.ExportSpecifier{Local: local, Exported: exported, ExportKind: "value"}
		start := item.Name.Loc.Start
		if info := c.est.clauseTS[item.Name.Loc]; info != nil {
			spec.ExportKind = info.kind
			if t, ok := c.tokenBefore(start); ok {
				start = t.Start
			}
		}
		c.set(spec, start, c.tokenEnd(item.AliasLoc.Start))
		out = append(out, spec)
	}
	return out
}

////////////////////////////////////////////////////////////////////////////////
// Expressions

func (c *estConv) exprs(exprs []js_ast.Expr) []ast.Node {
	out := make([]ast.Node, 0, len(exprs))
	for _, e := range exprs {
		out = append(out, c.expr(e))
	}
	return out
}

func (c *estConv) expr(e js_ast.Expr) ast.Node {
	return c.exprIn(e, false)
}

func (c *estConv) isOptionalChainNode(e js_ast.Expr) bool {
	switch d := e.Data.(type) {
	case *js_ast.EDot:
		return d.OptionalChain != js_ast.OptionalChainNone
	case *js_ast.EIndex:
		return d.OptionalChain != js_ast.OptionalChainNone
	case *js_ast.ECall:
		return d.OptionalChain != js_ast.OptionalChainNone
	case *js_ast.ETSExpr:
		// A parenthesized chain before "!", as in "(a?.b)!", is a chain of
		// its own inside the non-null expression
		return d.Kind == js_ast.TSExprNonNull && !c.isParenthesized(d.Value) && c.isOptionalChainNode(d.Value)
	}
	return false
}

// exprIn converts an expression. inChain is true when the expression is
// the object or callee of an optional chain member, in which case it is
// part of the same ChainExpression.
func (c *estConv) exprIn(e js_ast.Expr, inChain bool) ast.Node {
	if e.Data == nil {
		return nil
	}
	if !inChain && c.isOptionalChainNode(e) {
		inner := c.exprIn(e, true)
		n := &ast.ChainExpression{Expression: inner}
		return c.setR(n, c.exprRange(e))
	}
	r := c.exprRange(e)

	switch d := e.Data.(type) {
	case *js_ast.EMissing:
		return nil

	case *js_ast.EIdentifier:
		name, end := c.identAt(r.start)
		if end > r.end || name == "" {
			name = c.refName(d.Ref)
		}
		n := &ast.Identifier{Name: name}
		c.attachExprTS(n, e)
		return c.setR(n, c.withExprTS(e, r))

	case *js_ast.EPrivateIdentifier:
		name, _ := c.identAt(r.start)
		return c.setR(&ast.PrivateIdentifier{Name: strings.TrimPrefix(name, "#")}, r)

	case *js_ast.EThis:
		return c.setR(&ast.ThisExpression{}, r)

	case *js_ast.ESuper:
		return c.setR(&ast.Super{}, r)

	case *js_ast.ENull:
		return c.setR(&ast.Literal{Raw: "null", Value: nil}, r)

	case *js_ast.EBoolean:
		return c.setR(&ast.Literal{Raw: c.text(r.start, r.end), Value: d.Value}, r)

	case *js_ast.EString:
		if t, ok := c.tokenAt(r.start); ok && t.Kind == js_lexer.TNoSubstitutionTemplateLiteral {
			return c.template(e, nil, r.start, nil)
		}
		n := &ast.Literal{Raw: c.text(r.start, r.end), Value: c.utf16String(d.Value)}
		return c.setR(n, r)

	case *js_ast.ENumber:
		return c.numberLiteral(e, d.Value)

	case *js_ast.EBigInt:
		return c.bigintLiteral(r)

	case *js_ast.ERegExp:
		return c.regexpLiteral(r, d.Value)

	case *js_ast.ETemplate:
		if d.TagOrNil.Data != nil {
			quasi := c.template(e, d, d.HeadLoc.Start, d.Parts)
			n := &ast.TaggedTemplateExpression{Tag: c.expr(d.TagOrNil), Quasi: quasi}
			if ta := c.est.exprTypeArgs(e.Data); ta != nil {
				n.TypeArguments = ta
			}
			return c.setR(n, r)
		}
		return c.template(e, d, d.HeadLoc.Start, d.Parts)

	case *js_ast.EArray:
		n := &ast.ArrayExpression{Elements: make([]ast.Node, 0, len(d.Items))}
		for _, item := range d.Items {
			n.Elements = append(n.Elements, c.expr(item))
		}
		return c.setR(n, r)

	case *js_ast.EObject:
		n := &ast.ObjectExpression{Properties: make([]ast.Node, 0, len(d.Properties))}
		for _, prop := range d.Properties {
			n.Properties = append(n.Properties, c.objectProperty(prop, false))
		}
		return c.setR(n, r)

	case *js_ast.ESpread:
		n := &ast.SpreadElement{Argument: c.expr(d.Value)}
		return c.setR(n, r)

	case *js_ast.EUnary:
		return c.unary(e, d, r)

	case *js_ast.EBinary:
		return c.binary(e, d, r)

	case *js_ast.EIf:
		n := &ast.ConditionalExpression{Test: c.expr(d.Test), Consequent: c.expr(d.Yes), Alternate: c.expr(d.No)}
		return c.setR(n, r)

	case *js_ast.EDot:
		n := &ast.MemberExpression{
			Object:   c.exprIn(d.Target, d.OptionalChain != js_ast.OptionalChainNone && !c.isParenthesized(d.Target)),
			Property: c.identifier(d.NameLoc.Start),
			Optional: d.OptionalChain == js_ast.OptionalChainStart,
		}
		return c.setR(n, r)

	case *js_ast.EIndex:
		n := &ast.MemberExpression{
			Object:   c.exprIn(d.Target, d.OptionalChain != js_ast.OptionalChainNone && !c.isParenthesized(d.Target)),
			Property: c.expr(d.Index),
			Optional: d.OptionalChain == js_ast.OptionalChainStart,
		}
		if _, ok := d.Index.Data.(*js_ast.EPrivateIdentifier); !ok {
			n.Computed = true
		}
		return c.setR(n, r)

	case *js_ast.ECall:
		n := &ast.CallExpression{
			Callee:    c.exprIn(d.Target, d.OptionalChain != js_ast.OptionalChainNone && !c.isParenthesized(d.Target)),
			Arguments: c.exprs(d.Args),
			Optional:  d.OptionalChain == js_ast.OptionalChainStart,
		}
		if ta := c.est.exprTypeArgs(e.Data); ta != nil {
			n.TypeArguments = ta
		}
		return c.setR(n, r)

	case *js_ast.ENew:
		n := &ast.NewExpression{Callee: c.expr(d.Target), Arguments: c.exprs(d.Args)}
		if ta := c.est.exprTypeArgs(e.Data); ta != nil {
			n.TypeArguments = ta
		}
		return c.setR(n, r)

	case *js_ast.EImportCall:
		n := &ast.ImportExpression{Source: c.expr(d.Expr), Phase: importPhase(d.Phase)}
		if d.OptionsOrNil.Data != nil {
			n.Options = c.expr(d.OptionsOrNil)
		}
		return c.setR(n, r)

	case *js_ast.EImportString:
		record := &c.p.importRecords[d.ImportRecordIndex]
		n := &ast.ImportExpression{Source: c.stringLiteral(record.Range.Loc.Start, record.Range.End(), record.Path.Text), Phase: importPhase(record.Phase)}
		return c.setR(n, r)

	case *js_ast.ENewTarget:
		meta := c.identifierRange("new", r.start, r.start+3)
		n := &ast.MetaProperty{Meta: meta, Property: c.metaPropertyName(r.end, "target")}
		return c.setR(n, r)

	case *js_ast.EImportMeta:
		meta := c.identifierRange("import", r.start, r.start+6)
		n := &ast.MetaProperty{Meta: meta, Property: c.metaPropertyName(r.end, "meta")}
		return c.setR(n, r)

	case *js_ast.EAwait:
		n := &ast.AwaitExpression{Argument: c.expr(d.Value)}
		return c.setR(n, r)

	case *js_ast.EYield:
		if d.ValueOrNil.Data == nil && !d.IsStar && c.est.yieldIdentifiers[r.start] {
			return c.setR(&ast.Identifier{Name: "yield"}, r)
		}
		n := &ast.YieldExpression{Delegate: d.IsStar}
		if d.ValueOrNil.Data != nil {
			n.Argument = c.expr(d.ValueOrNil)
		}
		return c.setR(n, r)

	case *js_ast.EArrow:
		return c.arrow(e, d, r)

	case *js_ast.EFunction:
		n := c.function(&d.Fn, false)
		if info := c.est.fns[d.Fn.OpenParenLoc]; info != nil && info.start >= 0 && info.start < r.start {
			r.start = info.start
		}
		return c.setR(n, r)

	case *js_ast.EClass:
		n := &ast.ClassExpression{}
		c.class(&d.Class, &n.ID, &n.SuperClass, &n.Body, &n.Decorators, &n.TypeParameters, &n.SuperTypeArguments, &n.Implements, &n.Abstract, &n.Declare)
		if len(d.Class.Decorators) > 0 && (c.ts || c.babel) {
			if start := d.Class.Decorators[0].AtLoc.Start; start < r.start {
				r.start = start
			}
		}
		return c.setR(n, r)

	case *js_ast.EJSXElement:
		return c.jsxElement(e, d, r)

	case *js_ast.EJSXText:
		raw := c.text(r.start, r.end)
		value := raw
		if len(raw) >= 2 {
			value = c.jsxTextValue(raw[1:len(raw)-1], false)
		}
		return c.setR(&ast.Literal{Raw: raw, Value: value}, r)

	case *js_ast.ETSExpr:
		return c.tsExpr(e, d, r, inChain)
	}
	return nil
}

func (c *estConv) unary(e js_ast.Expr, d *js_ast.EUnary, r estRange) ast.Node {
	switch d.Op {
	case js_ast.UnOpPreInc, js_ast.UnOpPreDec, js_ast.UnOpPostInc, js_ast.UnOpPostDec:
		op := "++"
		if d.Op == js_ast.UnOpPreDec || d.Op == js_ast.UnOpPostDec {
			op = "--"
		}
		n := &ast.UpdateExpression{Operator: op, Argument: c.expr(d.Value), Prefix: d.Op == js_ast.UnOpPreInc || d.Op == js_ast.UnOpPreDec}
		return c.setR(n, r)
	}
	op := ""
	switch d.Op {
	case js_ast.UnOpPos:
		op = "+"
	case js_ast.UnOpNeg:
		op = "-"
	case js_ast.UnOpCpl:
		op = "~"
	case js_ast.UnOpNot:
		op = "!"
	case js_ast.UnOpVoid:
		op = "void"
	case js_ast.UnOpTypeof:
		op = "typeof"
	case js_ast.UnOpDelete:
		op = "delete"
	}
	n := &ast.UnaryExpression{Operator: op, Argument: c.expr(d.Value), Prefix: true}
	return c.setR(n, r)
}

func (c *estConv) binary(e js_ast.Expr, d *js_ast.EBinary, r estRange) ast.Node {
	if d.Op == js_ast.BinOpComma {
		// Flatten "a, b, c", which esbuild nests as "(a, b), c", unless the
		// left side was parenthesized
		var items []js_ast.Expr
		var collect func(x js_ast.Expr)
		collect = func(x js_ast.Expr) {
			if b, ok := x.Data.(*js_ast.EBinary); ok && b.Op == js_ast.BinOpComma && !c.isParenthesized(x) {
				collect(b.Left)
				collect(b.Right)
				return
			}
			items = append(items, x)
		}
		collect(d.Left)
		collect(d.Right)
		n := &ast.SequenceExpression{Expressions: c.exprs(items)}
		if _, ok := c.est.exprs[e.Data]; !ok {
			r = estRange{c.outerRange(items[0]).start, c.outerRange(items[len(items)-1]).end}
		}
		return c.setR(n, r)
	}
	op := js_ast.OpTable[d.Op].Text
	switch d.Op {
	case js_ast.BinOpLogicalOr, js_ast.BinOpLogicalAnd, js_ast.BinOpNullishCoalescing:
		n := &ast.LogicalExpression{Operator: op, Left: c.expr(d.Left), Right: c.expr(d.Right)}
		return c.setR(n, r)
	}
	if d.Op.BinaryAssignTarget() != js_ast.AssignTargetNone {
		n := &ast.AssignmentExpression{Operator: op, Left: c.assignTarget(d.Left, d.Op == js_ast.BinOpAssign), Right: c.expr(d.Right)}
		return c.setR(n, r)
	}
	n := &ast.BinaryExpression{Operator: op, Left: c.expr(d.Left), Right: c.expr(d.Right)}
	return c.setR(n, r)
}

func (c *estConv) assignTarget(e js_ast.Expr, isPlainAssign bool) ast.Node {
	if isPlainAssign {
		switch e.Data.(type) {
		case *js_ast.EArray, *js_ast.EObject:
			if !c.isParenthesized(e) {
				return c.pattern(e)
			}
		}
	}
	return c.expr(e)
}

// pattern converts an expression that is used as a destructuring target.
func (c *estConv) pattern(e js_ast.Expr) ast.Node {
	if c.ts && c.isParenthesized(e) {
		switch e.Data.(type) {
		case *js_ast.EArray, *js_ast.EObject:
			// typescript-estree keeps a parenthesized array or object literal
			// in a pattern as an expression; TypeScript reports it in its
			// checker
			return c.expr(e)
		case *js_ast.EBinary:
			// The same for a parenthesized assignment, as in "[(a = 1)] = b"
			if d := e.Data.(*js_ast.EBinary); d.Op == js_ast.BinOpAssign {
				return c.expr(e)
			}
		}
	}
	r := c.exprRange(e)
	switch d := e.Data.(type) {
	case *js_ast.EMissing:
		return nil
	case *js_ast.EArray:
		n := &ast.ArrayPattern{Elements: make([]ast.Node, 0, len(d.Items))}
		for _, item := range d.Items {
			n.Elements = append(n.Elements, c.pattern(item))
		}
		return c.setR(n, r)
	case *js_ast.EObject:
		n := &ast.ObjectPattern{Properties: make([]ast.Node, 0, len(d.Properties))}
		for _, prop := range d.Properties {
			n.Properties = append(n.Properties, c.objectProperty(prop, true))
		}
		return c.setR(n, r)
	case *js_ast.ESpread:
		n := &ast.RestElement{Argument: c.pattern(d.Value)}
		return c.setR(n, r)
	case *js_ast.EBinary:
		if d.Op == js_ast.BinOpAssign {
			n := &ast.AssignmentPattern{Left: c.pattern(d.Left), Right: c.expr(d.Right)}
			return c.setR(n, r)
		}
	}
	return c.expr(e)
}

func (c *estConv) propertyKey(key js_ast.Expr, computed bool) ast.Node {
	if computed {
		return c.expr(key)
	}
	switch d := key.Data.(type) {
	case *js_ast.EString:
		if t, ok := c.tokenAt(key.Loc.Start); ok {
			switch t.Kind {
			case js_lexer.TStringLiteral:
				n := &ast.Literal{Raw: c.text(t.Start, t.End), Value: c.utf16String(d.Value)}
				return c.set(n, t.Start, t.End)
			}
		}
		return c.identifier(key.Loc.Start)
	case *js_ast.ENameOfSymbol:
		return c.identifier(key.Loc.Start)
	}
	return c.expr(key)
}

func (c *estConv) objectProperty(prop js_ast.Property, isPattern bool) ast.Node {
	if prop.Kind == js_ast.PropertySpread {
		r := estRange{prop.Loc.Start, c.outerRange(prop.ValueOrNil).end}
		if isPattern {
			return c.setR(&ast.RestElement{Argument: c.pattern(prop.ValueOrNil)}, r)
		}
		return c.setR(&ast.SpreadElement{Argument: c.expr(prop.ValueOrNil)}, r)
	}
	computed := prop.Flags.Has(js_ast.PropertyIsComputed)
	n := &ast.Property{Key: c.propertyKey(prop.Key, computed), Computed: computed, Kind: "init"}
	end := prop.ValueEndLoc.Start
	switch prop.Kind {
	case js_ast.PropertyGetter:
		n.Kind = "get"
	case js_ast.PropertySetter:
		n.Kind = "set"
	case js_ast.PropertyMethod:
		n.Method = true
	}
	if prop.Flags.Has(js_ast.PropertyWasShorthand) {
		n.Shorthand = true
	}
	if info := c.est.props[prop.Loc]; info != nil && info.optional {
		n.Optional = true
	}
	switch {
	case prop.Kind.IsMethodDefinition():
		n.Value = c.method(prop.ValueOrNil)
	case isPattern:
		value := c.pattern(prop.ValueOrNil)
		if prop.InitializerOrNil.Data != nil {
			vr := c.outerRange(prop.ValueOrNil)
			ap := &ast.AssignmentPattern{Left: value, Right: c.expr(prop.InitializerOrNil)}
			c.set(ap, vr.start, c.outerRange(prop.InitializerOrNil).end)
			value = ap
			if prop.InitializerEndLoc.Start > end {
				end = prop.InitializerEndLoc.Start
			}
		}
		n.Value = value
	default:
		value := c.expr(prop.ValueOrNil)
		if prop.InitializerOrNil.Data != nil {
			// "{a = 1}" in an object literal that turns out to be an
			// assignment pattern later
			vr := c.outerRange(prop.ValueOrNil)
			ap := &ast.AssignmentPattern{Left: value, Right: c.expr(prop.InitializerOrNil)}
			c.set(ap, vr.start, c.outerRange(prop.InitializerOrNil).end)
			value = ap
			if prop.InitializerEndLoc.Start > end {
				end = prop.InitializerEndLoc.Start
			}
		}
		n.Value = value
	}
	if end <= prop.Loc.Start {
		end = c.outerRange(prop.ValueOrNil).end
	}
	return c.set(n, prop.Loc.Start, end)
}

// method converts the function of an object or class method. Its range
// starts at the parameter list or type parameters.
func (c *estConv) method(value js_ast.Expr) ast.Node {
	fn, ok := value.Data.(*js_ast.EFunction)
	if !ok {
		return c.expr(value)
	}
	n := c.function(&fn.Fn, false)
	start := fn.Fn.OpenParenLoc.Start
	end := fn.Fn.Body.Block.CloseBraceLoc.Start + 1
	if info := c.est.fns[fn.Fn.OpenParenLoc]; info != nil {
		if info.typeParams != nil {
			start = c.est.byteStart(info.typeParams)
		}
		if _, ok := n.(*ast.TSEmptyBodyFunctionExpression); ok {
			end = info.end
		}
	}
	return c.set(n, start, end)
}

func (c *estConv) template(e js_ast.Expr, d *js_ast.ETemplate, headStart int32, parts []js_ast.TemplatePart) ast.Node {
	n := &ast.TemplateLiteral{Quasis: []ast.Node{}, Expressions: []ast.Node{}}
	tagged := d != nil && d.TagOrNil.Data != nil
	addQuasi := func(start int32, cooked []uint16, isTail bool) {
		end := c.tokenEnd(start)
		text := c.text(start, end)
		if len(text) >= 2 {
			if strings.HasSuffix(text, "${") && !isTail {
				text = text[1 : len(text)-2]
			} else {
				text = text[1 : len(text)-1]
			}
		}
		text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
		q := &ast.TemplateElement{Tail: isTail, Value: ast.TemplateValue{Raw: text}}
		if !tagged || (cooked != nil && findLegacyOctalEscape(text) < 0 && !hasOutOfRangeCodePointEscape(text)) {
			s := c.utf16String(cooked)
			q.Value.Cooked = &s
		} else if c.ts && !hasMalformedHexOrUnicodeEscape(text) {
			// typescript-estree gives a tagged template with a legacy octal
			// escape or an empty, unterminated or out of range "\u{...}" escape
			// the raw text as its cooked value, and a malformed "\x" or "\u"
			// escape no cooked value
			s := text
			q.Value.Cooked = &s
		}
		// Otherwise a tagged template with an invalid escape sequence,
		// including a legacy octal escape sequence, has no cooked value
		c.set(q, start, end)
		n.Quasis = append(n.Quasis, q)
	}
	if d == nil {
		// A string that came from a template literal without substitutions
		str := e.Data.(*js_ast.EString)
		addQuasi(headStart, str.Value, true)
		r := c.exprRange(e)
		return c.setR(n, r)
	}
	addQuasi(headStart, d.HeadCooked, len(parts) == 0)
	for i, part := range parts {
		n.Expressions = append(n.Expressions, c.expr(part.Value))
		addQuasi(part.TailLoc.Start, part.TailCooked, i == len(parts)-1)
	}
	end := c.tokenEnd(headStart)
	if len(parts) > 0 {
		end = c.tokenEnd(parts[len(parts)-1].TailLoc.Start)
	}
	return c.set(n, headStart, end)
}

////////////////////////////////////////////////////////////////////////////////
// Bindings

func (c *estConv) binding(b js_ast.Binding) ast.Node {
	r := c.bindingRange(b)
	switch d := b.Data.(type) {
	case *js_ast.BMissing:
		return nil

	case *js_ast.BIdentifier:
		name, end := c.identAt(r.start)
		if name == "" || end > r.end {
			name = c.refName(d.Ref)
		}
		n := &ast.Identifier{Name: name}
		r = c.attachBindingTS(n, b, r)
		return c.setR(n, r)

	case *js_ast.BArray:
		n := &ast.ArrayPattern{Elements: make([]ast.Node, 0, len(d.Items))}
		for i, item := range d.Items {
			if item.Binding.Data == js_ast.BMissingShared || item.Binding.Data == nil {
				n.Elements = append(n.Elements, nil)
				continue
			}
			value := c.binding(item.Binding)
			br := c.bindingRange(item.Binding)
			isRest := d.HasSpread && i == len(d.Items)-1
			if c.ts {
				// The typescript-estree flavor records each rest element,
				// which need not be last
				isRest = c.est.restElements[item.Binding.Data]
			}
			if isRest {
				start := item.Loc.Start
				if item.DefaultValueOrNil.Data != nil {
					// typescript-estree gives a rest element with an
					// initializer as an AssignmentPattern that starts at "..."
					ap := &ast.AssignmentPattern{Left: value, Right: c.expr(item.DefaultValueOrNil)}
					n.Elements = append(n.Elements, c.set(ap, start, c.outerRange(item.DefaultValueOrNil).end))
					continue
				}
				rest := &ast.RestElement{Argument: value}
				n.Elements = append(n.Elements, c.set(rest, start, br.end))
				continue
			}
			if item.DefaultValueOrNil.Data != nil {
				ap := &ast.AssignmentPattern{Left: value, Right: c.expr(item.DefaultValueOrNil)}
				c.set(ap, br.start, c.outerRange(item.DefaultValueOrNil).end)
				value = ap
			}
			n.Elements = append(n.Elements, value)
		}
		r = c.attachBindingTS(n, b, r)
		return c.setR(n, r)

	case *js_ast.BObject:
		n := &ast.ObjectPattern{Properties: make([]ast.Node, 0, len(d.Properties))}
		for _, prop := range d.Properties {
			value := c.binding(prop.Value)
			vr := c.bindingRange(prop.Value)
			if prop.IsSpread {
				rest := &ast.RestElement{Argument: value}
				end := vr.end
				if prop.Key.Data != nil {
					// "...a: b" in the typescript-estree flavor, whose
					// argument is the name "a"
					rest.Argument = c.identifier(prop.Key.Loc.Start)
				}
				if prop.DefaultValueOrNil.Data != nil {
					// typescript-estree keeps the initializer of "...a = 1"
					// in the rest element's value
					end = c.outerRange(prop.DefaultValueOrNil).end
					ap := &ast.AssignmentPattern{Left: c.binding(prop.Value), Right: c.expr(prop.DefaultValueOrNil)}
					rest.Value = c.set(ap, vr.start, end)
				}
				n.Properties = append(n.Properties, c.set(rest, prop.Loc.Start, end))
				continue
			}
			end := vr.end
			if prop.DefaultValueOrNil.Data != nil {
				end = c.outerRange(prop.DefaultValueOrNil).end
				ap := &ast.AssignmentPattern{Left: value, Right: c.expr(prop.DefaultValueOrNil)}
				c.set(ap, vr.start, end)
				value = ap
			}
			isShorthand := !prop.IsComputed && vr.start == prop.Key.Loc.Start
			pn := &ast.Property{Key: c.propertyKey(prop.Key, prop.IsComputed), Value: value, Kind: "init", Computed: prop.IsComputed, Shorthand: isShorthand}
			n.Properties = append(n.Properties, c.set(pn, prop.Loc.Start, end))
		}
		r = c.attachBindingTS(n, b, r)
		return c.setR(n, r)
	}
	return nil
}

////////////////////////////////////////////////////////////////////////////////
// Functions

func (c *estConv) params(args []js_ast.Arg, hasRest bool) []ast.Node {
	out := make([]ast.Node, 0, len(args))
	for i, arg := range args {
		out = append(out, c.param(arg, (hasRest && i == len(args)-1) || c.est.restParams[arg.Binding.Data]))
	}
	return out
}

func (c *estConv) param(arg js_ast.Arg, isRest bool) ast.Node {
	value := c.binding(arg.Binding)
	br := c.bindingRange(arg.Binding)
	if info := c.est.bindingTS[arg.Binding.Data]; info != nil && info.end > br.end && !isRest {
		br.end = info.end
	}
	var n ast.Node = value
	start := br.start
	end := br.end
	if isRest {
		if t, ok := c.tokenBefore(br.start); ok && t.Kind == js_lexer.TDotDotDot {
			start = t.Start
		}
		rest := &ast.RestElement{Argument: value}
		if id, ok := value.(*ast.Identifier); ok && id.Optional {
			// typescript-estree puts the "?" of "...a?" on the rest element
			if idEnd := c.est.byteEnd(id); idEnd > end {
				end = idEnd
			}
			id.Optional = false
			idStart := c.est.byteStart(id)
			c.set(id, idStart, idStart+int32(len(id.Name)))
			rest.Optional = true
		}
		var patternOptional *bool
		switch v := value.(type) {
		case *ast.ArrayPattern:
			patternOptional = &v.Optional
		case *ast.ObjectPattern:
			patternOptional = &v.Optional
		}
		if patternOptional != nil && (*patternOptional || c.est.byteEnd(value) > br.end) {
			// typescript-estree puts the "?" and the type annotation of
			// "...[a]?: T" on the rest element, and the pattern ends at its
			// closing bracket
			if *patternOptional {
				if patternEnd := c.est.byteEnd(value); patternEnd > end {
					end = patternEnd
				}
				*patternOptional = false
				rest.Optional = true
			}
			c.setR(value, br)
		}
		c.moveTypeAnnotationToRest(rest, value)
		if rest.TypeAnnotation != nil {
			end = c.est.byteEnd(rest.TypeAnnotation)
		}
		if arg.DefaultOrNil.Data != nil {
			// typescript-estree leaves out the initializer of a rest
			// parameter but its range covers it
			end = c.outerRange(arg.DefaultOrNil).end
		}
		n = c.set(rest, start, end)
	} else if arg.DefaultOrNil.Data != nil {
		end = c.outerRange(arg.DefaultOrNil).end
		ap := &ast.AssignmentPattern{Left: value, Right: c.expr(arg.DefaultOrNil)}
		n = c.set(ap, start, end)
	}
	return c.wrapParam(arg, n, start, end)
}

func (c *estConv) fnBody(body js_ast.FnBody) *ast.BlockStatement {
	return c.block(body.Loc, body.Block)
}

// function converts a function. The caller sets the range.
func (c *estConv) function(fn *js_ast.Fn, isDecl bool) ast.Node {
	var id ast.Node
	if fn.Name != nil {
		id = c.identifier(fn.Name.Loc.Start)
	}
	params := c.params(fn.Args, fn.HasRestArg)
	info := c.est.fns[fn.OpenParenLoc]
	if info != nil {
		for i, tp := range info.thisParams {
			// Each earlier "this" parameter is already in the list
			at := tp.index + i
			if at > len(params) {
				at = len(params)
			}
			params = append(params[:at], append([]ast.Node{tp.node}, params[at:]...)...)
		}
	}
	var typeParams, returnType ast.Node
	if info != nil {
		typeParams = info.typeParams
		returnType = info.returnType
	}
	hasBody := fn.Body.Loc.Start != 0 || fn.Body.Block.CloseBraceLoc.Start != 0
	if isDecl {
		if !hasBody {
			n := &ast.TSDeclareFunction{ID: id, Params: params, Async: fn.IsAsync, Generator: fn.IsGenerator, TypeParameters: typeParams, ReturnType: returnType}
			if info != nil {
				n.Declare = info.declare
			}
			return n
		}
		n := &ast.FunctionDeclaration{ID: id, Params: params, Body: c.fnBody(fn.Body), Async: fn.IsAsync, Generator: fn.IsGenerator, TypeParameters: typeParams, ReturnType: returnType}
		if info != nil {
			n.Declare = info.declare
		}
		return n
	}
	if !hasBody {
		return &ast.TSEmptyBodyFunctionExpression{ID: id, Params: params, Async: fn.IsAsync, Generator: fn.IsGenerator, TypeParameters: typeParams, ReturnType: returnType}
	}
	return &ast.FunctionExpression{ID: id, Params: params, Body: c.fnBody(fn.Body), Async: fn.IsAsync, Generator: fn.IsGenerator, TypeParameters: typeParams, ReturnType: returnType}
}

func (c *estConv) fnDecl(s js_ast.Stmt, d *js_ast.SFunction) ast.Node {
	n := c.function(&d.Fn, true)
	r := c.stmtRange(s)
	if info := c.est.fns[d.Fn.OpenParenLoc]; info != nil && info.start >= 0 {
		r.start = info.start
	}
	return c.setR(n, r)
}

func (c *estConv) arrow(e js_ast.Expr, d *js_ast.EArrow, r estRange) ast.Node {
	n := &ast.ArrowFunctionExpression{Params: c.params(d.Args, d.HasRestArg), Async: d.IsAsync}
	if info := c.est.arrows[d]; info != nil {
		n.TypeParameters = info.typeParams
		n.ReturnType = info.returnType
	}
	if d.PreferExpr && len(d.Body.Block.Stmts) == 1 {
		if ret, ok := d.Body.Block.Stmts[0].Data.(*js_ast.SReturn); ok {
			n.Expression = true
			n.Body = c.expr(ret.ValueOrNil)
			return c.setR(n, r)
		}
	}
	n.Body = c.fnBody(d.Body)
	return c.setR(n, r)
}

////////////////////////////////////////////////////////////////////////////////
// Classes

func (c *estConv) classDecl(s js_ast.Stmt, d *js_ast.SClass) ast.Node {
	n := &ast.ClassDeclaration{}
	c.class(&d.Class, &n.ID, &n.SuperClass, &n.Body, &n.Decorators, &n.TypeParameters, &n.SuperTypeArguments, &n.Implements, &n.Abstract, &n.Declare)
	r := c.stmtRange(s)
	if len(d.Class.Decorators) > 0 {
		decoratorStart := d.Class.Decorators[0].AtLoc.Start
		exportStart, isExported := c.exportStart(s)
		if (c.ts || c.babel) && (!isExported || decoratorStart > exportStart) {
			// typescript-estree and Babel start a class at its decorators,
			// unless they come before "export"
			if decoratorStart < r.start {
				r.start = decoratorStart
			}
		} else if decoratorStart <= r.start {
			r.start = d.Class.ClassKeyword.Loc.Start
		}
	}
	if !c.ts || len(d.Class.Decorators) == 0 {
		if info := c.est.classes[d.Class.BodyLoc]; info != nil && (info.abstract || info.declare) {
			// The range starts at "abstract" or "declare"
		} else if d.Class.ClassKeyword.Loc.Start > r.start && len(d.Class.Decorators) == 0 {
			r.start = d.Class.ClassKeyword.Loc.Start
		}
	}
	return c.setR(n, r)
}

func (c *estConv) class(class *js_ast.Class, id *ast.Node, superClass *ast.Node, body *ast.Node, decorators *[]ast.Node,
	typeParams *ast.Node, superTypeArgs *ast.Node, implements *[]ast.Node, abstract *bool, declare *bool) {
	*decorators = c.decorators(class.Decorators)
	if class.Name != nil {
		*id = c.identifier(class.Name.Loc.Start)
	}
	if class.ExtendsOrNil.Data != nil {
		*superClass = c.expr(class.ExtendsOrNil)
	}
	if info := c.est.classes[class.BodyLoc]; info != nil {
		*typeParams = info.typeParams
		*superTypeArgs = info.superTypeArguments
		*implements = info.implements
		*abstract = info.abstract
		*declare = info.declare
	}
	if *implements == nil {
		*implements = []ast.Node{}
	}
	b := &ast.ClassBody{Body: []ast.Node{}}
	for _, prop := range class.Properties {
		if m := c.classMember(prop); m != nil {
			b.Body = append(b.Body, m)
		}
	}
	*body = c.set(b, class.BodyLoc.Start, class.CloseBraceLoc.Start+1)
}

func (c *estConv) decorators(list []js_ast.Decorator) []ast.Node {
	out := make([]ast.Node, 0, len(list))
	for _, dec := range list {
		n := &ast.Decorator{Expression: c.expr(dec.Value)}
		out = append(out, c.set(n, dec.AtLoc.Start, c.outerRange(dec.Value).end))
	}
	return out
}

func (c *estConv) classMember(prop js_ast.Property) ast.Node {
	info := c.est.props[prop.Loc]
	if info != nil && info.member != nil {
		return c.set(info.member, info.start, info.end)
	}
	start := prop.Loc.Start
	end := start
	if info != nil {
		if info.start >= 0 && (c.ts || c.babel || len(prop.Decorators) == 0) {
			start = info.start
		}
		end = info.end
	}
	if !c.ts && !c.babel && len(prop.Decorators) > 0 {
		start = prop.Loc.Start
	}
	computed := prop.Flags.Has(js_ast.PropertyIsComputed)
	isStatic := prop.Flags.Has(js_ast.PropertyIsStatic)
	decorators := c.decorators(prop.Decorators)

	switch prop.Kind {
	case js_ast.PropertyClassStaticBlock:
		n := &ast.StaticBlock{Body: c.stmts(prop.ClassStaticBlock.Block.Stmts)}
		if c.ts && info != nil && info.start >= 0 {
			// typescript-estree starts a static block at its decorators,
			// which it accepts and leaves out of the tree
			start = info.start
		}
		return c.set(n, start, prop.ClassStaticBlock.Block.CloseBraceLoc.Start+1)

	case js_ast.PropertyMethod, js_ast.PropertyGetter, js_ast.PropertySetter:
		kind := "method"
		switch prop.Kind {
		case js_ast.PropertyGetter:
			kind = "get"
		case js_ast.PropertySetter:
			kind = "set"
		default:
			if str, ok := prop.Key.Data.(*js_ast.EString); ok && !computed && !isStatic && helpers.UTF16EqualsString(str.Value, "constructor") {
				kind = "constructor"
				if fn, ok := prop.ValueOrNil.Data.(*js_ast.EFunction); ok && fn.Fn.IsGenerator {
					// A generator named "constructor", which typescript-estree
					// accepts, is a method
					kind = "method"
				}
			}
		}
		key := c.propertyKey(prop.Key, computed)
		value := c.method(prop.ValueOrNil)
		if end < c.est.byteEnd(value) {
			end = c.est.byteEnd(value)
		}
		if info != nil && info.abstract {
			n := &ast.TSAbstractMethodDefinition{Key: key, Value: value, Kind: kind, Computed: computed, Static: isStatic, Decorators: decorators}
			c.applyPropTS(info, &n.Accessibility, &n.Optional, &n.Override, nil, nil, nil)
			return c.set(n, start, end)
		}
		n := &ast.MethodDefinition{Key: key, Value: value, Kind: kind, Computed: computed, Static: isStatic, Decorators: decorators}
		c.applyPropTS(info, &n.Accessibility, &n.Optional, &n.Override, nil, nil, nil)
		if kind == "constructor" {
			// typescript-estree does not read modifiers other than
			// accessibility from a constructor
			n.Override = false
		}
		return c.set(n, start, end)

	case js_ast.PropertyAutoAccessor:
		key := c.propertyKey(prop.Key, computed)
		n := &ast.AccessorProperty{Key: key, Computed: computed, Static: isStatic, Decorators: decorators}
		if prop.InitializerOrNil.Data != nil {
			n.Value = c.expr(prop.InitializerOrNil)
		}
		if info != nil {
			n.TypeAnnotation = info.typeAnnotation
			c.applyPropTS(info, &n.Accessibility, &n.Optional, &n.Override, &n.Readonly, &n.Declare, &n.Definite)
			if info.abstract {
				m := &ast.TSAbstractAccessorProperty{Key: n.Key, Computed: computed, Static: isStatic, Decorators: decorators, TypeAnnotation: n.TypeAnnotation}
				c.applyPropTS(info, &m.Accessibility, &m.Optional, &m.Override, &m.Readonly, &m.Declare, &m.Definite)
				return c.set(m, start, end)
			}
		}
		return c.set(n, start, end)
	}

	key := c.propertyKey(prop.Key, computed)
	var value ast.Node
	if prop.InitializerOrNil.Data != nil {
		value = c.expr(prop.InitializerOrNil)
	}
	if info != nil && info.abstract {
		n := &ast.TSAbstractPropertyDefinition{Key: key, Value: value, Computed: computed, Static: isStatic, Decorators: decorators, TypeAnnotation: info.typeAnnotation}
		c.applyPropTS(info, &n.Accessibility, &n.Optional, &n.Override, &n.Readonly, &n.Declare, &n.Definite)
		return c.set(n, start, end)
	}
	n := &ast.PropertyDefinition{Key: key, Value: value, Computed: computed, Static: isStatic, Decorators: decorators}
	if info != nil {
		n.TypeAnnotation = info.typeAnnotation
		c.applyPropTS(info, &n.Accessibility, &n.Optional, &n.Override, &n.Readonly, &n.Declare, &n.Definite)
	}
	return c.set(n, start, end)
}

func (c *estConv) applyPropTS(info *estProp, accessibility *string, optional *bool, override *bool, readonly *bool, declare *bool, definite *bool) {
	if info == nil {
		return
	}
	*accessibility = info.accessibility
	*optional = info.optional
	*override = info.override
	if readonly != nil {
		*readonly = info.readonly
	}
	if declare != nil {
		*declare = info.declare
	}
	if definite != nil {
		*definite = info.definite
	}
}

////////////////////////////////////////////////////////////////////////////////
// Helpers used by the TypeScript conversion

func (est *estreeState) byteStart(n ast.Node) int32 {
	return est.fromOffset16(n.GetRange()[0])
}

func (est *estreeState) byteEnd(n ast.Node) int32 {
	return est.fromOffset16(n.GetRange()[1])
}

// fromOffset16 converts a UTF-16 offset back to a byte offset.
func (est *estreeState) fromOffset16(u int) int32 {
	if est.utf16 == nil {
		return int32(u)
	}
	i := sort.Search(len(est.utf16), func(i int) bool { return int(est.utf16[i]) >= u })
	return int32(i)
}

// hasOutOfRangeCodePointEscape reports whether text has a "\\u{...}" escape
// above U+10FFFF, which is an invalid escape sequence.
func hasOutOfRangeCodePointEscape(text string) bool {
	for i := 0; i+2 < len(text); i++ {
		if text[i] != '\\' {
			continue
		}
		if text[i+1] != 'u' || text[i+2] != '{' {
			i++
			continue
		}
		value := 0
		j := i + 3
		for ; j < len(text) && text[j] != '}'; j++ {
			d := strings.IndexByte("0123456789abcdefABCDEF", text[j])
			if d < 0 {
				break
			}
			if d >= 16 {
				d -= 6
			}
			if value <= 0x10FFFF {
				value = value*16 + d
			}
		}
		if value > 0x10FFFF {
			return true
		}
	}
	return false
}

// hasMalformedHexOrUnicodeEscape reports whether text has a "\\x" escape
// without two hex digits or a "\\u" escape that is neither four hex digits
// nor a braced escape.
func hasMalformedHexOrUnicodeEscape(text string) bool {
	isHex := func(b byte) bool {
		return b >= '0' && b <= '9' || b >= 'a' && b <= 'f' || b >= 'A' && b <= 'F'
	}
	for i := 0; i+1 < len(text); i++ {
		if text[i] != '\\' {
			continue
		}
		switch text[i+1] {
		case 'x':
			if i+3 >= len(text)+0 || !isHex(text[i+2]) || !isHex(text[i+3]) {
				return true
			}
		case 'u':
			if i+2 < len(text) && text[i+2] == '{' {
				break
			}
			for j := i + 2; j < i+6; j++ {
				if j >= len(text) || !isHex(text[j]) {
					return true
				}
			}
		}
		i++
	}
	return false
}
