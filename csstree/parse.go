package csstree

// The procedures of CSSTree's parser (lib/parser/create.js and
// lib/syntax/node/{StyleSheet,Rule,Block,Atrule,AtrulePrelude,Declaration,
// Raw}.js of CSSTree 3.6.9, MIT license), over esbuild's tokens.

import (
	"fmt"
	"strings"
)

// Error is a syntax error of a parse, as CSSTree's SyntaxError: the message
// and the position (UTF-16 offset, 1-based line and column).
type Error struct {
	Message string
	Offset  int
	Line    int
	Column  int
}

func (e *Error) Error() string {
	return fmt.Sprintf("%s (%d:%d)", e.Message, e.Line, e.Column)
}

type syntaxError struct {
	message string
	offset  int // byte offset
}

type parser struct {
	*stream
	loc *locator
}

func newParser(src string) *parser {
	toks, esTokens := tokenize(src)
	s := newStream(src, toks)
	s.esTokens = esTokens
	return &parser{stream: s, loc: newLocator(src)}
}

// Options configures Parse.
type Options struct{}

// Parse parses a style sheet as @eslint/css parses it in tolerant mode
// (CSSTree's parse with positions, where parse errors give Raw nodes) and
// returns the StyleSheet and the comments, as @eslint/css's onComment
// collects them.
func Parse(source string, _ Options) (*StyleSheet, []*Comment) {
	p := newParser(source)
	sheet := p.styleSheet()
	return sheet, p.comments()
}

// ParseValue parses text in CSSTree's "value" context with positions, as
// parse(text, {context: "value", positions: true}) does: a Value node, or
// the error that CSSTree throws.
func ParseValue(text string) (v *Value, err *Error) {
	p := newParser(text)
	defer func() {
		if r := recover(); r != nil {
			se, ok := r.(*syntaxError)
			if !ok {
				panic(r)
			}
			v, err = nil, p.toError(se)
		}
	}()
	v = p.value()
	if !p.eof {
		p.error("", -1)
	}
	return v, nil
}

func (p *parser) toError(se *syntaxError) *Error {
	pos := p.loc.position(se.offset)
	msg := se.message
	if msg == "" {
		msg = "Unexpected input"
	}
	return &Error{Message: msg, Offset: pos.Offset, Line: pos.Line, Column: pos.Column}
}

func (p *parser) comments() []*Comment {
	result := []*Comment{}
	for _, t := range p.toks {
		if t.kind != tComment {
			continue
		}
		value := p.src[t.start+2 : t.end]
		if t.end-t.start >= 4 && strings.HasSuffix(p.src[t.start:t.end], "*/") {
			value = p.src[t.start+2 : t.end-2]
		}
		result = append(result, &Comment{Base: Base{Loc: p.loc.loc(t.start, t.end)}, Value: value})
	}
	return result
}

// error stops the current parse; offset is a byte offset, or -1 for the
// current token, as in CSSTree's error().
func (p *parser) error(message string, offset int) {
	if offset < 0 || offset >= len(p.src) {
		if p.eof {
			offset = findWhiteSpaceStart(p.src, len(p.src)-1)
		} else {
			offset = p.tokenStart
		}
	}
	panic(&syntaxError{message: message, offset: offset})
}

func findWhiteSpaceStart(src string, offset int) int {
	for ; offset >= 0; offset-- {
		if !isWhiteSpace(src[offset]) {
			break
		}
	}
	return offset + 1
}

func isWhiteSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f'
}

// try runs f and returns the syntax error it stops with, if any.
func (p *parser) try(f func() Node) (n Node, err *syntaxError) {
	defer func() {
		if r := recover(); r != nil {
			se, ok := r.(*syntaxError)
			if !ok {
				panic(r)
			}
			n, err = nil, se
		}
	}()
	return f(), nil
}

func (p *parser) parseWithFallback(consumer, fallback func() Node) Node {
	start := p.tokenIndex
	if n, err := p.try(consumer); err == nil {
		return n
	}
	p.seek(start)
	return fallback()
}

func (p *parser) location(start, end int) *Loc { return p.loc.loc(start, end) }

func (p *parser) locationFromList(list []Node) *Loc {
	start, end := p.loc.position(p.tokenStart), p.loc.position(p.tokenStart)
	if len(list) > 0 {
		start = list[0].GetLoc().Start
		end = list[len(list)-1].GetLoc().End
	}
	return &Loc{Start: start, End: end}
}

func (p *parser) substring(start, end int) string { return p.src[start:end] }

func (p *parser) substrToCursor(start int) string { return p.src[start:p.tokenStart] }

func (p *parser) eat(k tkind) {
	if p.tokenType != k {
		name := tkindNames[k]
		message := name + " is expected"
		if strings.ContainsAny(name, "[](){}") {
			message = `"` + name + `" is expected`
		}
		offset := p.tokenStart
		switch k {
		case tIdent:
			if p.tokenType == tFunction || p.tokenType == tURL {
				offset = p.tokenEnd - 1
				message = "Identifier is expected but function found"
			} else {
				message = "Identifier is expected"
			}
		case tHash:
			if p.isDelim('#') {
				p.next()
				offset++
				message = "Name is expected"
			}
		case tPercentage:
			if p.tokenType == tNumber {
				offset = p.tokenEnd
				message = "Percent sign is expected"
			}
		}
		p.error(message, offset)
	}
	p.next()
}

func (p *parser) eatIdent(name string) {
	if p.tokenType != tIdent || !p.lookupValue(0, name) {
		p.error(`Identifier "`+name+`" is expected`, -1)
	}
	p.next()
}

func (p *parser) eatDelim(code byte) {
	if !p.isDelim(code) {
		p.error(`Delim "`+string(code)+`" is expected`, -1)
	}
	p.next()
}

func (p *parser) consume(k tkind) string {
	start := p.tokenStart
	p.eat(k)
	return p.substrToCursor(start)
}

func (p *parser) consumeFunctionName() string {
	name := p.src[p.tokenStart : p.tokenEnd-1]
	p.eat(tFunction)
	return name
}

// StyleSheet

func (p *parser) styleSheet() *StyleSheet {
	start := p.tokenStart
	children := []Node{}
	for !p.eof {
		var child Node
		switch p.tokenType {
		case tWhiteSpace:
			p.next()
			continue
		case tComment:
			if p.charCodeAt(p.tokenStart+2) != '!' {
				p.next()
				continue
			}
			child = p.comment()
		case tCDO:
			child = p.cdo()
		case tCDC:
			child = p.cdc()
		case tAtKeyword:
			child = p.parseWithFallback(func() Node { return p.atrule(false, false) }, func() Node { return p.raw(nil, false) })
		default:
			child = p.parseWithFallback(func() Node { return p.rule() }, func() Node { return p.raw(nil, false) })
		}
		children = append(children, child)
	}
	return &StyleSheet{Base: Base{Loc: p.location(start, p.tokenStart)}, Children: children}
}

func (p *parser) comment() Node {
	start := p.tokenStart
	end := p.tokenEnd
	p.next()
	value := p.src[start+2 : end]
	if end-start >= 4 && strings.HasSuffix(p.src[start:end], "*/") {
		value = p.src[start+2 : end-2]
	}
	return &Comment{Base: Base{Loc: p.location(start, end)}, Value: value}
}

func (p *parser) cdo() Node {
	start := p.tokenStart
	p.eat(tCDO)
	return &CDO{Base: Base{Loc: p.location(start, p.tokenStart)}}
}

func (p *parser) cdc() Node {
	start := p.tokenStart
	p.eat(tCDC)
	return &CDC{Base: Base{Loc: p.location(start, p.tokenStart)}}
}

// Raw

func (p *parser) raw(stop stopFunc, excludeWhiteSpace bool) *Raw {
	startOffset := p.getTokenStart(p.tokenIndex)
	if stop == nil {
		stop = consumeUntilBalanceEnd
	}
	p.skipUntilBalanced(p.tokenIndex, stop)
	endOffset := p.tokenStart
	if excludeWhiteSpace && p.tokenStart > startOffset {
		endOffset = p.offsetExcludeWS()
	}
	return &Raw{Base: Base{Loc: p.location(startOffset, endOffset)}, Value: p.substring(startOffset, endOffset)}
}

func (p *parser) offsetExcludeWS() int {
	if p.tokenIndex > 0 && p.lookupType(-1) == tWhiteSpace {
		if p.tokenIndex > 1 {
			return p.getTokenStart(p.tokenIndex - 1)
		}
		return p.firstCharOffset
	}
	return p.tokenStart
}

// Rule

func (p *parser) rule() Node {
	startOffset := p.tokenStart
	prelude := p.parseWithFallback(func() Node {
		list := p.selectorList()
		if !p.eof && p.tokenType != tLeftCurlyBracket {
			p.error("", -1)
		}
		return list
	}, func() Node { return p.raw(consumeUntilLeftCurlyBracket, true) })
	block := p.block(true, true)
	return &Rule{Base: Base{Loc: p.location(startOffset, p.tokenStart)}, Prelude: prelude, Block: block}
}

// Block

func (p *parser) block(isStyleBlock, allowNestedRules bool) *Block {
	start := p.tokenStart
	children := []Node{}
	p.eat(tLeftCurlyBracket)
scan:
	for !p.eof {
		switch p.tokenType {
		case tRightCurlyBracket:
			break scan
		case tWhiteSpace, tComment:
			p.next()
		case tAtKeyword:
			children = append(children, p.parseWithFallback(func() Node {
				return p.atrule(isStyleBlock, allowNestedRules)
			}, func() Node { return p.raw(nil, true) }))
		default:
			if isStyleBlock {
				if allowNestedRules && p.isSelectorStart() {
					children = append(children, p.consumeRule())
				} else {
					children = append(children, p.consumeDeclaration())
				}
			} else {
				children = append(children, p.consumeRule())
			}
		}
	}
	if !p.eof {
		p.eat(tRightCurlyBracket)
	}
	return &Block{Base: Base{Loc: p.location(start, p.tokenStart)}, Children: children}
}

func (p *parser) consumeRule() Node {
	return p.parseWithFallback(func() Node { return p.rule() }, func() Node { return p.raw(nil, true) })
}

func (p *parser) consumeDeclaration() Node {
	rawDecl := func() Node { return p.raw(consumeUntilSemicolonIncluded, true) }
	if p.tokenType == tSemicolon {
		return rawDecl()
	}
	n := p.parseWithFallback(func() Node { return p.declaration() }, rawDecl)
	if p.tokenType == tSemicolon {
		p.next()
	}
	return n
}

func (p *parser) isElementSelectorStart() bool {
	if p.tokenType != tIdent {
		return false
	}
	next := p.lookupTypeNonSC(1)
	if next != tColon && next != tSemicolon && next != tRightCurlyBracket {
		return true
	}
	if next == tColon {
		after := p.lookupTypeNonSC(2)
		if after == tIdent || after == tFunction {
			for offset := 3; offset <= 15; offset++ {
				switch p.lookupType(offset) {
				case tLeftCurlyBracket:
					return true
				case tSemicolon, tRightCurlyBracket:
					return false
				}
			}
		}
		return false
	}
	return false
}

func (p *parser) isSelectorStart() bool {
	if p.tokenType == tDelim {
		switch code := p.src[p.tokenStart]; code {
		case '&', '.', '*', '+', '>', '~':
			if code == '*' || code == '+' || code == '&' {
				if p.lookupType(1) == tIdent && p.lookupTypeNonSC(1) == tIdent {
					return false
				}
			}
			return true
		}
	}
	if p.tokenType == tHash {
		return true
	}
	return p.tokenType == tLeftSquareBracket || p.tokenType == tColon || p.isElementSelectorStart()
}

// Atrule

func isDeclarationBlockAtrule(p *parser) bool {
	for offset := 1; ; offset++ {
		k := p.lookupType(offset)
		if k == tEOF {
			return false
		}
		if k == tRightCurlyBracket {
			return true
		}
		if k == tLeftCurlyBracket || k == tAtKeyword {
			return false
		}
	}
}

func (p *parser) atrule(isDeclaration, allowNestedRules bool) Node {
	start := p.tokenStart
	var prelude Node
	var block *Block
	p.eat(tAtKeyword)
	name := p.substrToCursor(start + 1)
	lower := strings.ToLower(name)
	p.skipSC()
	if !p.eof && p.tokenType != tLeftCurlyBracket && p.tokenType != tSemicolon {
		prelude = p.parseWithFallback(func() Node {
			return p.atrulePrelude(lower)
		}, func() Node { return p.raw(consumeUntilLeftCurlyBracketOrSemicolon, true) })
		p.skipSC()
	}
	switch p.tokenType {
	case tSemicolon:
		p.next()
	case tLeftCurlyBracket:
		switch lower {
		case "font-face", "page", "nest":
			block = p.block(true, false)
		case "media", "layer":
			block = p.block(isDeclaration, allowNestedRules)
		case "supports", "scope", "starting-style", "container":
			block = p.block(isDeclaration, false)
		default:
			block = p.block(isDeclaration || isDeclarationBlockAtrule(p), allowNestedRules)
		}
	}
	return &Atrule{Base: Base{Loc: p.location(start, p.tokenStart)}, Name: name, Prelude: prelude, Block: block}
}

func (p *parser) atrulePrelude(name string) Node {
	p.skipSC()
	var children []Node
	switch name {
	case "media":
		children = []Node{p.mediaQueryList()}
	case "container":
		children = p.containerPrelude()
	case "layer":
		children = []Node{p.layerList()}
	case "nest":
		children = []Node{p.selectorList()}
	case "supports":
		children = []Node{p.condition("supports")}
	case "page":
		children = []Node{p.selectorList()}
	case "scope":
		children = []Node{p.scope()}
	case "import":
		children = p.importPrelude()
	default:
		children = p.readSequence(defaultRecognizer, nil)
	}
	p.skipSC()
	if !p.eof && p.tokenType != tLeftCurlyBracket && p.tokenType != tSemicolon {
		p.error("Semicolon or block is expected", -1)
	}
	return &AtrulePrelude{Base: Base{Loc: p.locationFromList(children)}, Children: children}
}

// Declaration

func (p *parser) declaration() Node {
	start := p.tokenStart
	startToken := p.tokenIndex
	property := p.readProperty()
	custom := strings.HasPrefix(property, "--")
	var important any = false
	var value Node
	p.skipSC()
	p.eat(tColon)
	if !custom {
		p.skipSC()
	}
	if custom {
		value = p.raw(consumeUntilExclamationMarkOrSemicolon, false)
	} else {
		value = p.parseWithFallback(func() Node {
			startValueToken := p.tokenIndex
			v := p.value()
			if !p.eof && p.tokenType != tSemicolon && !p.isDelim('!') && !p.isBalanceEdge(startValueToken) {
				p.error("", -1)
			}
			return v
		}, func() Node { return p.raw(consumeUntilExclamationMarkOrSemicolon, true) })
	}
	if p.isDelim('!') {
		important = p.important()
		p.skipSC()
	}
	if !p.eof && p.tokenType != tSemicolon && !p.isBalanceEdge(startToken) {
		p.error("", -1)
	}
	return &Declaration{Base: Base{Loc: p.location(start, p.tokenStart)}, Important: important, Property: property, Value: value}
}

func (p *parser) readProperty() string {
	start := p.tokenStart
	if p.tokenType == tDelim {
		switch p.src[p.tokenStart] {
		case '*', '$', '+', '#', '&':
			p.next()
		case '/':
			p.next()
			if p.isDelim('/') {
				p.next()
			}
		}
	}
	if p.tokenType == tHash {
		p.eat(tHash)
	} else {
		p.eat(tIdent)
	}
	return p.substrToCursor(start)
}

func (p *parser) important() any {
	p.eat(tDelim)
	p.skipSC()
	important := p.consume(tIdent)
	if important == "important" {
		return true
	}
	return important
}
