package js_parser

import (
	"sort"
	"strings"

	"github.com/octoberswimmer/skyfire/estree/ast"
	"github.com/octoberswimmer/skyfire/internal/config"
	"github.com/octoberswimmer/skyfire/internal/js_lexer"
	"github.com/octoberswimmer/skyfire/internal/logger"
)

// ESTreeOptions configures ParseESTree.
type ESTreeOptions struct {
	TypeScript bool
	JSX        bool
	// SourceType is "module" (the default), "script" or "commonjs". A
	// commonjs source is parsed as a script in which "return" may appear
	// outside functions, as espree does.
	SourceType string
	// GlobalReturn allows "return" outside functions, as espree's
	// ecmaFeatures.globalReturn does
	GlobalReturn bool
	// Flavor selects the output conventions of espree (ast.FlavorESTree),
	// typescript-estree (ast.FlavorTSESTree) or @babel/eslint-parser
	// (ast.FlavorBabel).
	Flavor ast.Flavor
}

// ParseESTree parses source and returns its ESTree. It runs only the parse
// pass of esbuild's parser, with the lexer recording tokens and comments
// and the parser recording the information that ESTree needs. Errors are
// written to log; ok is false when parsing failed.
func ParseESTree(log logger.Log, source logger.Source, opts ESTreeOptions) (program *ast.Program, ok bool) {
	ok = true
	defer func() {
		r := recover()
		if _, isLexerPanic := r.(js_lexer.LexerPanic); isLexerPanic {
			ok = false
			program = nil
		} else if r != nil {
			panic(r)
		}
	}()

	configOpts := &config.Options{}
	if opts.TypeScript {
		configOpts.TS.Parse = true
		configOpts.TS.Config.ExperimentalDecorators = config.True
	}
	if opts.JSX {
		configOpts.JSX.Parse = true
	}
	options := OptionsFromConfig(configOpts)
	options.jsx.Preserve = true
	if len(options.jsx.Factory.Parts) == 0 {
		options.jsx.Factory = config.DefineExpr{Parts: defaultJSXFactory}
	}
	if len(options.jsx.Fragment.Parts) == 0 && options.jsx.Fragment.Constant == nil {
		options.jsx.Fragment = config.DefineExpr{Parts: defaultJSXFragment}
	}
	if len(options.jsx.ImportSource) == 0 {
		options.jsx.ImportSource = defaultJSXImportSource
	}

	lexer := js_lexer.NewLexerWithSettings(log, source, options.ts, func(lexer *js_lexer.Lexer) {
		lexer.RecordTokens = true
		lexer.StrictJSXText = opts.Flavor == ast.FlavorESTree
		lexer.TypeScriptWhitespace = opts.Flavor == ast.FlavorTSESTree
		lexer.Unicode17Identifiers = opts.Flavor != ast.FlavorTSESTree && !opts.TypeScript
		// HTML-like comments exist only in scripts; TypeScript has none
		lexer.NoHTMLComments = (opts.SourceType != "script" && opts.SourceType != "commonjs") || opts.TypeScript || opts.Flavor == ast.FlavorTSESTree
	})

	p := newParser(log, source, lexer, &options)
	p.est = newESTreeState(opts.Flavor)
	p.est.initPositions(source.Contents)
	p.estc = p.newESTreeConverter()

	var hashbang logger.Range
	if p.lexer.Token == js_lexer.THashbang {
		hashbang = p.lexer.Range()
		p.lexer.Next()
	}

	script := opts.SourceType == "script" || opts.SourceType == "commonjs"
	p.est.script = script
	if !script || opts.TypeScript {
		// TypeScript parses top-level await whatever the source type
		p.fnOrArrowDataParse.await = allowExpr
	}
	p.fnOrArrowDataParse.isTopLevel = true
	if opts.Flavor == ast.FlavorESTree && !opts.TypeScript && opts.SourceType != "commonjs" && !opts.GlobalReturn {
		// espree allows "return" outside functions only for commonjs or with
		// globalReturn; typescript-estree and Code Analyzer's Babel options
		// always allow it
		p.fnOrArrowDataParse.isReturnDisallowed = true
	}

	stmts := p.parseStmtsUpTo(js_lexer.TEndOfFile, parseStmtOpts{
		isModuleScope:          true,
		allowDirectivePrologue: true,
	})

	if script && !opts.TypeScript {
		// espree and Babel accept import and export statements and
		// import.meta only in modules; TypeScript accepts them in any file
		for _, r := range []logger.Range{p.esmImportStatementKeyword, p.esmExportKeyword} {
			if r.Len > 0 {
				p.log.AddError(&p.tracker, r, "\"import\" and \"export\" can only be used in a module")
			}
		}
		if p.esmImportMeta.Len > 0 {
			p.log.AddError(&p.tracker, p.esmImportMeta, "\"import.meta\" can only be used in a module")
		}
	}
	if p.lexer.LegacyHTMLCommentRange.Len > 0 && !script && !opts.TypeScript {
		// HTML-like comments are not allowed in modules. Babel parses every
		// file as a module.
		p.log.AddError(&p.tracker, p.lexer.LegacyHTMLCommentRange, "Legacy HTML single-line comments are not allowed in ECMAScript modules")
	}

	if opts.Flavor == ast.FlavorBabel {
		p.est.dropEscapedLineSeparators(source.Contents, p.lexer.Tokens)
	}
	c := p.estc
	program = &ast.Program{SourceType: "module", Body: c.stmts(stmts)}
	p.estFixSoupRanges(program)
	switch {
	case c.ts || c.babel:
		// @typescript-eslint/parser reports the configured source type,
		// with any value other than "module" reported as "script", and
		// Babel reports a commonjs source as "script"
		if script {
			program.SourceType = "script"
		}
	case opts.SourceType != "":
		program.SourceType = opts.SourceType
	}
	p.lexer.Tokens = normalizeTokens(p.lexer.Tokens)
	program.Tokens = c.convertTokens(program)
	program.Comments = c.convertComments(hashbang)

	start, end := int32(0), int32(len(source.Contents))
	if c.ts {
		// The Program covers the whole text (typescript-estree 8.74.0; up
		// to 8.68.0 it started at the first token)
	} else if c.babel {
		// @babel/eslint-parser's convertProgramNode starts the Program at
		// the first statement and ends it at the end of the source, or at
		// the last token when the last comment comes after it
		if len(program.Body) > 0 {
			start = p.est.byteStart(program.Body[0])
		}
		if nc, nt := len(program.Comments), len(program.Tokens); nc > 0 && nt > 0 &&
			program.Comments[nc-1].Range[1] > program.Tokens[nt-1].Range[1] {
			end = p.est.fromOffset16(program.Tokens[nt-1].Range[1])
		}
	} else {
		if len(program.Body) > 0 {
			start = p.est.byteStart(program.Body[0])
		}
		if n := len(program.Tokens); n > 0 {
			end = p.est.fromOffset16(program.Tokens[n-1].Range[1])
		}
	}
	c.set(program, start, end)
	if c.babel {
		// Babel moves only the line of the start, so the column stays 0, and
		// sets both lines to 1 when there are no tokens or comments
		program.Loc.Start.Column = 0
		if len(program.Tokens) == 0 && len(program.Comments) == 0 {
			program.Loc.Start.Line = 1
			program.Loc.End.Line = 1
		}
	}
	ast.SetParents(program)
	// esbuild reports these errors in its visit pass, which does not run.
	// The log keeps the error that comes first in the source.
	if opts.Flavor == ast.FlavorTSESTree {
		p.validateTSESTree(program)
	} else if !opts.TypeScript {
		p.validateESTree(program, !script)
	}
	return program, true
}

func (c *estConv) convertTokens(program *ast.Program) []ast.Token {
	out := make([]ast.Token, 0, len(c.p.lexer.Tokens))
	{
		// Keywords that are used as names, as in "x.default", are Identifier
		// tokens, and typescript-estree classifies words such as "static" by
		// how they are used, so find the words that are identifiers
		c.identStarts = make(map[int]bool)
		ast.Walk(program, func(n ast.Node) bool {
			if _, ok := n.(*ast.Identifier); ok {
				c.identStarts[n.GetRange()[0]] = true
			}
			return true
		}, nil)
		if c.ts {
			c.markJSXMemberIdentifiers(program)
		}
		if c.babel {
			c.collectTemplateElements(program)
		}
		// The "new" of "new.target" and the "import" of "import.meta" are
		// keyword tokens
		ast.Walk(program, func(n ast.Node) bool {
			if m, ok := n.(*ast.MetaProperty); ok && m.Meta != nil {
				delete(c.identStarts, m.Meta.GetRange()[0])
			}
			if c.ts {
				c.markTSTokenIdentifiers(n)
			}
			return true
		}, nil)
	}
	for _, t := range c.p.lexer.Tokens {
		if t.Kind == js_lexer.THashbang || t.Kind == js_lexer.TEndOfFile {
			continue
		}
		raw := c.text(t.Start, t.End)
		tok := ast.Token{Value: raw}
		switch {
		case t.Mode == js_lexer.TokenModeRegExp:
			tok.Type = "RegularExpression"
			slash := strings.LastIndexByte(raw, '/')
			if slash > 0 {
				tok.Regex = &ast.RegExpInfo{Pattern: raw[1:slash], Flags: raw[slash+1:]}
			}
		case t.Mode == js_lexer.TokenModeJSXElementChild && t.Kind == js_lexer.TStringLiteral:
			tok.Type = "JSXText"
			if !c.ts {
				tok.Value = c.jsxTextValue(raw, true)
			}
		case t.Mode == js_lexer.TokenModeInsideJSXElement && t.Kind == js_lexer.TIdentifier:
			tok.Type = "JSXIdentifier"
			if c.ts && c.jsxNamespaceStarts[c.est.offset16(t.Start)] {
				tok.Type = "Identifier"
			}
		case t.Mode == js_lexer.TokenModeInsideJSXElement && t.Kind == js_lexer.TStringLiteral:
			tok.Type = "JSXText"
			if c.babel {
				tok.Type = "String"
			}
		default:
			tok.Type = c.tokenType(t, raw)
			if tok.Type == "PrivateIdentifier" {
				tok.Value = strings.TrimPrefix(raw, "#")
			}
			if !c.ts && (tok.Type == "Identifier" || tok.Type == "Keyword" || tok.Type == "PrivateIdentifier") && strings.IndexByte(tok.Value, '\\') >= 0 {
				// espree and Babel give a name with escape sequences its decoded
				// value
				tok.Value = decodeIdentifierEscapes(tok.Value)
			}
			if c.babel {
				tok.Value = c.babelTokenValue(t, tok.Value)
			}
		}
		tok.Range, tok.Loc = c.est.rangeLoc(t.Start, t.End)
		out = append(out, tok)
	}
	return out
}

func (c *estConv) tokenType(t js_lexer.TokenRecord, raw string) string {
	switch t.Kind {
	case js_lexer.TIdentifier, js_lexer.TEscapedKeyword:
		if c.jsxIdentStarts[c.est.offset16(t.Start)] {
			return "JSXIdentifier"
		}
		if c.ts {
			switch raw {
			case "implements", "interface", "let", "package", "private", "protected", "public", "static", "yield":
				if !c.identStarts[c.est.offset16(t.Start)] {
					return "Keyword"
				}
			}
			return "Identifier"
		}
		switch raw {
		case "static":
			return "Keyword"
		case "yield", "let":
			if !c.babel {
				return "Keyword"
			}
		}
		return "Identifier"
	case js_lexer.TPrivateIdentifier:
		return "PrivateIdentifier"
	case js_lexer.TTrue, js_lexer.TFalse:
		if c.identStarts[c.est.offset16(t.Start)] {
			return "Identifier"
		}
		return "Boolean"
	case js_lexer.TNull:
		if c.identStarts[c.est.offset16(t.Start)] {
			return "Identifier"
		}
		return "Null"
	case js_lexer.TNumericLiteral, js_lexer.TBigIntegerLiteral:
		return "Numeric"
	case js_lexer.TStringLiteral:
		return "String"
	case js_lexer.TNoSubstitutionTemplateLiteral, js_lexer.TTemplateHead, js_lexer.TTemplateMiddle, js_lexer.TTemplateTail:
		return "Template"
	}
	if t.Kind >= js_lexer.TBreak {
		if c.identStarts[c.est.offset16(t.Start)] {
			return "Identifier"
		}
		return "Keyword"
	}
	return "Punctuator"
}

func (c *estConv) convertComments(hashbang logger.Range) []ast.Comment {
	var out []ast.Comment
	if hashbang.Len > 0 && !c.ts {
		text := c.text(hashbang.Loc.Start, hashbang.End())
		r, loc := c.est.rangeLoc(hashbang.Loc.Start, hashbang.End())
		typ := "Hashbang"
		if c.babel {
			// ESLint changes "#!" to "//" before it calls @babel/eslint-parser
			typ = "Line"
		}
		out = append(out, ast.Comment{Type: typ, Value: strings.TrimPrefix(text, "#!"), Range: r, Loc: loc})
	}
	comments := c.p.lexer.AllComments
	if len(c.p.lexer.LegacyHTMLComments) > 0 {
		comments = append(append([]logger.Range{}, comments...), c.p.lexer.LegacyHTMLComments...)
		sort.SliceStable(comments, func(i, j int) bool { return comments[i].Loc.Start < comments[j].Loc.Start })
		// The parser may scan a comment again after it backtracks
		unique := comments[:0]
		for _, cr := range comments {
			if n := len(unique); n == 0 || unique[n-1].Loc.Start != cr.Loc.Start {
				unique = append(unique, cr)
			}
		}
		comments = unique
	}
	for _, cr := range comments {
		text := c.text(cr.Loc.Start, cr.End())
		comment := ast.Comment{}
		if strings.HasPrefix(text, "/*") {
			comment.Type = "Block"
			comment.Value = strings.TrimSuffix(strings.TrimPrefix(text, "/*"), "*/")
		} else if strings.HasPrefix(text, "<!--") || strings.HasPrefix(text, "-->") {
			// An HTML-like comment in a script is a Line comment whose value
			// follows "<!--" or "-->", as in acorn
			comment.Type = "Line"
			comment.Value = strings.TrimPrefix(strings.TrimPrefix(text, "<!--"), "-->")
		} else {
			comment.Type = "Line"
			comment.Value = strings.TrimPrefix(text, "//")
		}
		comment.Range, comment.Loc = c.est.rangeLoc(cr.Loc.Start, cr.End())
		out = append(out, comment)
	}
	if out == nil {
		out = []ast.Comment{}
	}
	return out
}

// collectTemplateElements records the TemplateElement nodes by the UTF-16
// start of their token, for babelTokenValue.
func (c *estConv) collectTemplateElements(program *ast.Program) {
	c.templateElements = make(map[int]*ast.TemplateElement)
	ast.Walk(program, func(n ast.Node) bool {
		if q, ok := n.(*ast.TemplateElement); ok {
			c.templateElements[q.Range[0]] = q
		}
		return true
	}, nil)
}

// babelTokenValue returns the value that @babel/eslint-parser gives a
// token where it differs from espree's. A template token's value is its
// delimiters around the cooked string (empty when there is no cooked value)
// and a BigInt token's value has no numeric separators.
func (c *estConv) babelTokenValue(t js_lexer.TokenRecord, value string) string {
	switch t.Kind {
	case js_lexer.TNoSubstitutionTemplateLiteral, js_lexer.TTemplateHead, js_lexer.TTemplateMiddle, js_lexer.TTemplateTail:
		q := c.templateElements[c.est.offset16(t.Start)]
		if q == nil {
			return value
		}
		open, close := "}", "`"
		if t.Kind == js_lexer.TNoSubstitutionTemplateLiteral || t.Kind == js_lexer.TTemplateHead {
			open = "`"
		}
		if t.Kind == js_lexer.TTemplateHead || t.Kind == js_lexer.TTemplateMiddle {
			close = "${"
		}
		cooked := ""
		if q.Value.Cooked != nil {
			cooked = *q.Value.Cooked
		}
		return open + cooked + close
	case js_lexer.TBigIntegerLiteral:
		return strings.ReplaceAll(value, "_", "")
	}
	return value
}

// markJSXMemberIdentifiers finds the identifiers of non-computed member
// expressions inside JSX elements. typescript-estree gives their tokens the
// type JSXIdentifier.
// markTSTokenIdentifiers corrects the token types of keywords whose node
// type differs from their token type in TypeScript: "this" in a type query
// is an identifier, and "with" in the options of an import type is a
// keyword.
func (c *estConv) markTSTokenIdentifiers(n ast.Node) {
	switch n := n.(type) {
	case *ast.TSTypeQuery:
		name := n.ExprName
		for {
			if q, ok := name.(*ast.TSQualifiedName); ok {
				name = q.Left
				continue
			}
			break
		}
		if this, ok := name.(*ast.ThisExpression); ok {
			c.identStarts[this.Range[0]] = true
		}
	case *ast.TSImportType:
		if obj, ok := n.Options.(*ast.ObjectExpression); ok {
			for _, prop := range obj.Properties {
				if p, ok := prop.(*ast.Property); ok {
					if key, ok := p.Key.(*ast.Identifier); ok && key.Name == "with" {
						delete(c.identStarts, key.Range[0])
					}
				}
			}
		}
	}
}

func (c *estConv) markJSXMemberIdentifiers(program *ast.Program) {
	c.jsxIdentStarts = make(map[int]bool)
	c.jsxNamespaceStarts = make(map[int]bool)
	depth := 0
	ast.Walk(program, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.JSXNamespacedName:
			c.jsxNamespaceStarts[n.Namespace.GetRange()[0]] = true
			c.jsxNamespaceStarts[n.Name.GetRange()[0]] = true
		case *ast.JSXElement, *ast.JSXFragment:
			depth++
		case *ast.MemberExpression:
			if depth > 0 && !n.Computed {
				if id, ok := n.Object.(*ast.Identifier); ok {
					c.jsxIdentStarts[id.Range[0]] = true
				}
				if id, ok := n.Property.(*ast.Identifier); ok {
					c.jsxIdentStarts[id.Range[0]] = true
				}
			}
		}
		return true
	}, func(n ast.Node) {
		switch n.(type) {
		case *ast.JSXElement, *ast.JSXFragment:
			depth--
		}
	})
}

// normalizeTokens drops token records that a later record with the same
// start supersedes, which happens when the lexer splits a token such as
// ">>" into two ">" tokens.
func normalizeTokens(tokens []js_lexer.TokenRecord) []js_lexer.TokenRecord {
	out := tokens[:0:0]
	for _, t := range tokens {
		if n := len(out); n > 0 && out[n-1].Start == t.Start {
			out[n-1] = t
			continue
		}
		out = append(out, t)
	}
	return out
}
