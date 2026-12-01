package csstree

// The at-rule preludes of lib/syntax/atrule of CSSTree 3.6.9 (MIT license):
// @media and the media queries of @import (lib/syntax/node/{MediaQueryList,
// MediaQuery}.js), @container (atrule/container.js), @supports, the
// conditions of the three (Condition, Feature, FeatureRange, Ratio,
// FeatureFunction, SupportsDeclaration and GeneralEnclosed), @layer
// (LayerList, Layer), @scope (Scope), @page and @nest (selector lists) and
// @import (atrule/import.js).

import "strings"

func (p *parser) condition(kind string) Node {
	children := []Node{}
scan:
	for !p.eof {
		switch p.tokenType {
		case tComment, tWhiteSpace:
			p.next()
			continue
		case tIdent:
			children = append(children, p.identifier())
		case tLeftParenthesis:
			term := p.parseWithFallback(func() Node {
				if kind == "supports" {
					return p.supportsDeclaration()
				}
				return p.featureOrRange(kind)
			}, func() Node { return nil })
			if term == nil {
				term = p.parseWithFallback(func() Node {
					p.eat(tLeftParenthesis)
					res := p.condition(kind)
					p.eat(tRightParenthesis)
					return res
				}, func() Node { return p.generalEnclosed(kind) })
			}
			children = append(children, term)
		case tFunction:
			term := p.parseWithFallback(func() Node { return p.featureFunction(kind) }, func() Node { return nil })
			if term == nil {
				term = p.generalEnclosed(kind)
			}
			children = append(children, term)
		default:
			break scan
		}
	}
	if len(children) == 0 {
		p.error("Condition is expected", -1)
	}
	return &Condition{Base: Base{Loc: p.locationFromList(children)}, Kind: kind, Children: children}
}

func (p *parser) supportsDeclaration() Node {
	start := p.tokenStart
	p.eat(tLeftParenthesis)
	p.skipSC()
	declaration := p.declaration()
	if !p.eof {
		p.eat(tRightParenthesis)
	}
	return &SupportsDeclaration{Base: Base{Loc: p.location(start, p.tokenStart)}, Declaration: declaration}
}

func (p *parser) featureFunction(kind string) Node {
	start := p.tokenStart
	name := p.consumeFunctionName()
	var parse func() Node
	switch {
	case kind == "supports" && cmpStr(name, 0, len(name), "selector"):
		parse = func() Node { return p.selector() }
	case kind == "container" && cmpStr(name, 0, len(name), "style"):
		parse = func() Node { return p.declaration() }
	default:
		p.error("Unknown feature "+name+"()", -1)
	}
	p.skipSC()
	value := p.parseWithFallback(func() Node {
		startValueToken := p.tokenIndex
		v := parse()
		if !p.eof && !p.isBalanceEdge(startValueToken) {
			p.error("", -1)
		}
		return v
	}, func() Node { return p.raw(nil, false) })
	if !p.eof {
		p.eat(tRightParenthesis)
	}
	return &FeatureFunction{Base: Base{Loc: p.location(start, p.tokenStart)}, Kind: kind, Feature: name, Value: value}
}

func (p *parser) generalEnclosed(kind string) Node {
	start := p.tokenStart
	var function *string
	if p.tokenType == tFunction {
		name := p.consumeFunctionName()
		function = &name
	} else {
		p.eat(tLeftParenthesis)
	}
	var children []Node
	startIndex := p.tokenIndex
	n, err := p.try(func() Node {
		startValueToken := p.tokenIndex
		children = p.readSequence(valueRecognizer, nil)
		if !p.eof && !p.isBalanceEdge(startValueToken) {
			p.error("", -1)
		}
		return nil
	})
	_ = n
	if err != nil {
		p.seek(startIndex)
		children = []Node{p.raw(nil, false)}
	}
	if !p.eof {
		p.eat(tRightParenthesis)
	}
	return &GeneralEnclosed{Base: Base{Loc: p.location(start, p.tokenStart)}, Kind: kind, Function: function, Children: children}
}

func (p *parser) scope() Node {
	var root, limit Node
	p.skipSC()
	startOffset := p.tokenStart
	rawSelector := func() Node { return p.raw(nil, true) }
	if p.tokenType == tLeftParenthesis {
		p.next()
		p.skipSC()
		root = p.parseWithFallback(func() Node { return p.selectorList() }, rawSelector)
		p.skipSC()
		p.eat(tRightParenthesis)
	}
	if p.lookupNonWSType(0) == tIdent {
		p.skipSC()
		p.eatIdent("to")
		p.skipSC()
		p.eat(tLeftParenthesis)
		p.skipSC()
		limit = p.parseWithFallback(func() Node { return p.selectorList() }, rawSelector)
		p.skipSC()
		p.eat(tRightParenthesis)
	}
	return &Scope{Base: Base{Loc: p.location(startOffset, p.tokenStart)}, Root: root, Limit: limit}
}

func (p *parser) layer() Node {
	start := p.tokenStart
	name := p.consume(tIdent)
	for p.isDelim('.') {
		p.eat(tDelim)
		name += "." + p.consume(tIdent)
	}
	return &Layer{Base: Base{Loc: p.location(start, p.tokenStart)}, Name: name}
}

// importFunctionArgument parses the argument of layer() or supports() in
// @import, as parseWithFallback of lib/syntax/atrule/import.js does.
func (p *parser) importFunctionArgument(parse func() Node, fallback func() Node) Node {
	if fallback == nil {
		fallback = func() Node { return p.raw(nil, true) }
	}
	return p.parseWithFallback(func() Node {
		n, err := p.try(parse)
		p.skipSC()
		if p.lookupNonWSType(0) != tRightParenthesis {
			p.error("", -1)
		}
		if err != nil {
			panic(err)
		}
		return n
	}, fallback)
}

func (p *parser) importPrelude() []Node {
	children := []Node{}
	switch p.tokenType {
	case tString:
		children = append(children, p.string())
	case tURL, tFunction:
		children = append(children, p.url())
	default:
		p.error("String or url() is expected", -1)
	}
	p.skipSC()
	if p.tokenType == tIdent && cmpStr(p.src, p.tokenStart, p.tokenEnd, "layer") {
		children = append(children, p.identifier())
	} else if p.tokenType == tFunction && cmpStr(p.src, p.tokenStart, p.tokenEnd, "layer(") {
		children = append(children, p.importFunction(func() []Node {
			p.skipSC()
			list := []Node{}
			node := p.importFunctionArgument(func() Node { return p.layer() }, nil)
			if r, ok := node.(*Raw); !ok || r.Value != "" {
				list = append(list, node)
			}
			return list
		}))
	}
	p.skipSC()
	if p.tokenType == tFunction && cmpStr(p.src, p.tokenStart, p.tokenEnd, "supports(") {
		children = append(children, p.importFunction(func() []Node {
			p.skipSC()
			list := []Node{}
			node := p.importFunctionArgument(func() Node { return p.declaration() }, func() Node {
				return p.importFunctionArgument(func() Node { return p.condition("supports") }, nil)
			})
			if r, ok := node.(*Raw); !ok || r.Value != "" {
				list = append(list, node)
			}
			return list
		}))
	}
	if k := p.lookupNonWSType(0); k == tIdent || k == tLeftParenthesis {
		children = append(children, p.mediaQueryList())
	}
	return children
}

// importFunction parses layer() or supports() of @import with its own
// argument parser, as Function with the recognizer of import.js does.
func (p *parser) importFunction(args func() []Node) Node {
	start := p.tokenStart
	name := p.consumeFunctionName()
	children := args()
	if !p.eof {
		p.eat(tRightParenthesis)
	}
	return &Function{Base: Base{Loc: p.location(start, p.tokenStart)}, Name: name, Children: children}
}

// containerPrelude parses the prelude of @container: a container name, unless
// it is one of the keywords that cannot be one, and a condition.
func (p *parser) containerPrelude() []Node {
	children := []Node{}
	if p.tokenType == tIdent {
		switch strings.ToLower(p.substring(p.tokenStart, p.tokenEnd)) {
		case "none", "and", "not", "or":
		default:
			children = append(children, p.identifier())
		}
	}
	return append(children, p.condition("container"))
}

func (p *parser) mediaQueryList() Node {
	children := []Node{}
	p.skipSC()
	for !p.eof {
		children = append(children, p.mediaQuery())
		if p.tokenType != tComma {
			break
		}
		p.next()
	}
	return &MediaQueryList{Base: Base{Loc: p.locationFromList(children)}, Children: children}
}

func (p *parser) mediaQuery() Node {
	start := p.tokenStart
	var modifier, mediaType *string
	var condition Node
	p.skipSC()
	if p.tokenType == tIdent && p.lookupTypeNonSC(1) != tLeftParenthesis {
		// [ not | only ]? <media-type>
		ident := p.consume(tIdent)
		if lower := strings.ToLower(ident); lower == "not" || lower == "only" {
			p.skipSC()
			modifier = &lower
			name := p.consume(tIdent)
			mediaType = &name
		} else {
			mediaType = &ident
		}
		switch p.lookupTypeNonSC(0) {
		case tIdent:
			// and <media-condition-without-or>
			p.skipSC()
			p.eatIdent("and")
			condition = p.condition("media")
		case tLeftCurlyBracket, tSemicolon, tComma, tEOF:
		default:
			p.error("Identifier or parenthesis is expected", -1)
		}
	} else {
		switch p.tokenType {
		case tIdent, tLeftParenthesis, tFunction:
			condition = p.condition("media")
		case tLeftCurlyBracket, tSemicolon, tEOF:
		default:
			p.error("Identifier or parenthesis is expected", -1)
		}
	}
	return &MediaQuery{Base: Base{Loc: p.location(start, p.tokenStart)}, Modifier: modifier, MediaType: mediaType, Condition: condition}
}

// featureOrRange parses a parenthesized media or container feature: a
// Feature when an identifier is followed by ":", ")" or the end, and a
// FeatureRange otherwise.
func (p *parser) featureOrRange(kind string) Node {
	if p.lookupTypeNonSC(1) == tIdent {
		switch p.lookupTypeNonSC(2) {
		case tColon, tRightParenthesis, tEOF:
			return p.feature(kind)
		}
	}
	return p.featureRange(kind)
}

// featureFunctionValue parses a function in the value of a feature: the
// function, unless a "/" follows it, which makes it the left term of a
// Ratio.
func (p *parser) featureFunctionValue() Node {
	return p.parseWithFallback(func() Node {
		res := p.function(valueRecognizer)
		p.skipSC()
		if p.isDelim('/') {
			p.error("", -1)
		}
		return res
	}, func() Node { return p.ratio() })
}

func (p *parser) feature(kind string) Node {
	start := p.tokenStart
	var value Node
	p.eat(tLeftParenthesis)
	p.skipSC()
	name := p.consume(tIdent)
	p.skipSC()
	if p.tokenType != tRightParenthesis {
		p.eat(tColon)
		p.skipSC()
		switch p.tokenType {
		case tNumber:
			if p.lookupNonWSType(1) == tDelim {
				value = p.ratio()
			} else {
				value = p.number()
			}
		case tDimension:
			value = p.dimension()
		case tIdent:
			value = p.identifier()
		case tFunction:
			value = p.featureFunctionValue()
		default:
			p.error("Number, dimension, ratio or identifier is expected", -1)
		}
		p.skipSC()
	}
	if !p.eof {
		p.eat(tRightParenthesis)
	}
	return &Feature{Base: Base{Loc: p.location(start, p.tokenStart)}, Kind: kind, Name: name, Value: value}
}

func (p *parser) featureRangeTerm() Node {
	p.skipSC()
	switch p.tokenType {
	case tNumber:
		if p.isDelimAt('/', p.lookupOffsetNonSC(1)) {
			return p.ratio()
		}
		return p.number()
	case tDimension:
		return p.dimension()
	case tIdent:
		return p.identifier()
	case tFunction:
		return p.featureFunctionValue()
	}
	p.error("Number, dimension, ratio or identifier is expected", -1)
	return nil
}

// featureRangeComparison reads "<", "<=", ">", ">=" or "=". As in CSSTree,
// "=" is not consumed, so the term after it fails to parse and a range with
// "=" becomes a GeneralEnclosed.
func (p *parser) featureRangeComparison(expectColon bool) string {
	p.skipSC()
	if p.isDelim('<') || p.isDelim('>') {
		value := p.src[p.tokenStart : p.tokenStart+1]
		p.next()
		if p.isDelim('=') {
			p.next()
			return value + "="
		}
		return value
	}
	if p.isDelim('=') {
		return "="
	}
	if expectColon {
		p.error(`Expected ":", "<", ">", "=" or ")"`, -1)
	}
	p.error(`Expected "<", ">", "=" or ")"`, -1)
	return ""
}

func (p *parser) featureRange(kind string) Node {
	start := p.tokenStart
	p.skipSC()
	p.eat(tLeftParenthesis)
	left := p.featureRangeTerm()
	leftComparison := p.featureRangeComparison(left.Type() == "Identifier")
	middle := p.featureRangeTerm()
	var rightComparison *string
	var right Node
	if p.lookupNonWSType(0) != tRightParenthesis {
		c := p.featureRangeComparison(false)
		rightComparison = &c
		right = p.featureRangeTerm()
	}
	p.skipSC()
	p.eat(tRightParenthesis)
	return &FeatureRange{
		Base:            Base{Loc: p.location(start, p.tokenStart)},
		Kind:            kind,
		Left:            left,
		LeftComparison:  leftComparison,
		Middle:          middle,
		RightComparison: rightComparison,
		Right:           right,
	}
}

func (p *parser) ratioTerm() Node {
	p.skipSC()
	switch p.tokenType {
	case tNumber:
		return p.number()
	case tFunction:
		return p.function(valueRecognizer)
	}
	p.error("Number of function is expected", -1)
	return nil
}

func (p *parser) ratio() Node {
	start := p.tokenStart
	left := p.ratioTerm()
	var right Node
	p.skipSC()
	if p.isDelim('/') {
		p.eatDelim('/')
		right = p.ratioTerm()
	}
	return &Ratio{Base: Base{Loc: p.location(start, p.tokenStart)}, Left: left, Right: right}
}

func (p *parser) layerList() Node {
	children := []Node{}
	p.skipSC()
	for !p.eof {
		children = append(children, p.layer())
		if p.lookupTypeNonSC(0) != tComma {
			break
		}
		p.skipSC()
		p.next()
		p.skipSC()
	}
	return &LayerList{Base: Base{Loc: p.locationFromList(children)}, Children: children}
}
