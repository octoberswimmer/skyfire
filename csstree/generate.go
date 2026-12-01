package csstree

// Generate is a port of CSSTree's generate() (lib/generator/create.js,
// token-before.js and the generate functions of lib/syntax/node of CSSTree
// 3.6.9, MIT license) in its default ("safe") mode, without source maps.

import (
	"strconv"
	"strings"
)

type generator struct {
	buf      strings.Builder
	prevCode int
}

// Generate returns the CSS text of a node as CSSTree's generate(node)
// writes it.
func Generate(n Node) string {
	g := &generator{}
	g.node(n)
	return g.buf.String()
}

func typeCode(k tkind, value string) int {
	if k == tDelim {
		if value == "" {
			return 0
		}
		return charCode(value)
	}
	return int(k)
}

func charCode(s string) int {
	c := firstCharCode(s)
	if c > 0x7F {
		return 0x8000
	}
	return c << 8
}

// firstCharCode returns the first UTF-16 code unit of s, as charCodeAt(0).
func firstCharCode(s string) int {
	for _, r := range s {
		if r >= 0x10000 {
			return 0xD800 + ((int(r) - 0x10000) >> 10)
		}
		return int(r)
	}
	return -1
}

type pair struct {
	prev, next any
}

var specPairs = []pair{
	{tIdent, tIdent}, {tIdent, tFunction}, {tIdent, tURL}, {tIdent, tBadURL}, {tIdent, "-"}, {tIdent, tNumber},
	{tIdent, tPercentage}, {tIdent, tDimension}, {tIdent, tCDC}, {tIdent, tLeftParenthesis},
	{tAtKeyword, tIdent}, {tAtKeyword, tFunction}, {tAtKeyword, tURL}, {tAtKeyword, tBadURL}, {tAtKeyword, "-"},
	{tAtKeyword, tNumber}, {tAtKeyword, tPercentage}, {tAtKeyword, tDimension}, {tAtKeyword, tCDC},
	{tHash, tIdent}, {tHash, tFunction}, {tHash, tURL}, {tHash, tBadURL}, {tHash, "-"}, {tHash, tNumber},
	{tHash, tPercentage}, {tHash, tDimension}, {tHash, tCDC},
	{tDimension, tIdent}, {tDimension, tFunction}, {tDimension, tURL}, {tDimension, tBadURL}, {tDimension, "-"},
	{tDimension, tNumber}, {tDimension, tPercentage}, {tDimension, tDimension}, {tDimension, tCDC},
	{"#", tIdent}, {"#", tFunction}, {"#", tURL}, {"#", tBadURL}, {"#", "-"}, {"#", tNumber}, {"#", tPercentage},
	{"#", tDimension}, {"#", tCDC},
	{"-", tIdent}, {"-", tFunction}, {"-", tURL}, {"-", tBadURL}, {"-", "-"}, {"-", tNumber}, {"-", tPercentage},
	{"-", tDimension}, {"-", tCDC},
	{tNumber, tIdent}, {tNumber, tFunction}, {tNumber, tURL}, {tNumber, tBadURL}, {tNumber, tNumber},
	{tNumber, tPercentage}, {tNumber, tDimension}, {tNumber, "%"}, {tNumber, tCDC},
	{"@", tIdent}, {"@", tFunction}, {"@", tURL}, {"@", tBadURL}, {"@", "-"}, {"@", tCDC},
	{".", tNumber}, {".", tPercentage}, {".", tDimension},
	{"+", tNumber}, {"+", tPercentage}, {"+", tDimension},
	{"/", "*"},
}

var safePairs = append(append([]pair{}, specPairs...), []pair{
	{tIdent, tHash}, {tDimension, tHash}, {tHash, tHash}, {tAtKeyword, tLeftParenthesis}, {tAtKeyword, tString},
	{tAtKeyword, tColon}, {tPercentage, tPercentage}, {tPercentage, tDimension}, {tPercentage, tFunction},
	{tPercentage, "-"}, {tRightParenthesis, tIdent}, {tRightParenthesis, tFunction}, {tRightParenthesis, tPercentage},
	{tRightParenthesis, tDimension}, {tRightParenthesis, tHash}, {tRightParenthesis, "-"},
}...)

func pairCode(v any) int {
	switch v := v.(type) {
	case tkind:
		return int(v)
	case string:
		return charCode(v)
	}
	return 0
}

var safeWhiteSpaceRequired = func() map[int]bool {
	m := map[int]bool{}
	for _, p := range safePairs {
		m[pairCode(p.prev)<<16|pairCode(p.next)] = true
	}
	return m
}()

func (g *generator) token(k tkind, value string) {
	nextCode := typeCode(k, value)
	nextCharCode := firstCharCode(value)
	var emitWs bool
	if (nextCharCode == '-' && k != tIdent && k != tFunction && k != tCDC) || nextCharCode == '+' {
		emitWs = safeWhiteSpaceRequired[g.prevCode<<16|nextCharCode<<8]
	} else {
		emitWs = safeWhiteSpaceRequired[g.prevCode<<16|nextCode]
	}
	if emitWs {
		g.buf.WriteByte(' ')
	}
	g.prevCode = nextCode
	g.buf.WriteString(value)
	if k == tDelim && strings.HasPrefix(value, "\\") {
		g.buf.WriteByte('\n')
	}
}

func (g *generator) tokenize(chunk string) {
	toks, _ := tokenize(chunk)
	for _, t := range toks {
		g.token(t.kind, chunk[t.start:t.end])
	}
}

func (g *generator) children(list []Node, delimiter func(prev Node)) {
	for i, c := range list {
		if i > 0 && delimiter != nil {
			delimiter(list[i-1])
		}
		g.node(c)
	}
}

func (g *generator) node(n Node) {
	switch n := n.(type) {
	case *AnPlusB:
		if n.A != nil && *n.A != "" {
			var a string
			switch *n.A {
			case "+1", "1":
				a = "n"
			case "-1":
				a = "-n"
			default:
				a = *n.A + "n"
			}
			if n.B != nil && *n.B != "" {
				b := *n.B
				if b[0] != '-' && b[0] != '+' {
					b = "+" + b
				}
				g.tokenize(a + b)
			} else {
				g.tokenize(a)
			}
		} else if n.B != nil {
			g.tokenize(*n.B)
		}
	case *Atrule:
		g.token(tAtKeyword, "@"+n.Name)
		if n.Prelude != nil {
			g.node(n.Prelude)
		}
		if n.Block != nil {
			g.node(n.Block)
		} else {
			g.token(tSemicolon, ";")
		}
	case *AtrulePrelude:
		g.children(n.Children, nil)
	case *AttributeSelector:
		g.token(tDelim, "[")
		g.node(n.Name)
		if n.Matcher != nil {
			g.tokenize(*n.Matcher)
			g.node(n.Value)
		}
		if n.Flags != nil {
			g.token(tIdent, *n.Flags)
		}
		g.token(tDelim, "]")
	case *Block:
		g.token(tLeftCurlyBracket, "{")
		g.children(n.Children, func(prev Node) {
			if _, ok := prev.(*Declaration); ok {
				g.token(tSemicolon, ";")
			}
		})
		g.token(tRightCurlyBracket, "}")
	case *Brackets:
		g.token(tDelim, "[")
		g.children(n.Children, nil)
		g.token(tDelim, "]")
	case *CDC:
		g.token(tCDC, "-->")
	case *CDO:
		g.token(tCDO, "<!--")
	case *ClassSelector:
		g.token(tDelim, ".")
		g.token(tIdent, n.Name)
	case *Combinator:
		g.tokenize(n.Name)
	case *Comment:
		g.token(tComment, "/*"+n.Value+"*/")
	case *Condition:
		for _, c := range n.Children {
			if _, ok := c.(*Condition); ok {
				g.token(tLeftParenthesis, "(")
				g.node(c)
				g.token(tRightParenthesis, ")")
			} else {
				g.node(c)
			}
		}
	case *Declaration:
		g.token(tIdent, n.Property)
		g.token(tColon, ":")
		g.node(n.Value)
		switch imp := n.Important.(type) {
		case bool:
			if imp {
				g.token(tDelim, "!")
				g.token(tIdent, "important")
			}
		case string:
			if imp != "" {
				g.token(tDelim, "!")
				g.token(tIdent, imp)
			}
		}
	case *Dimension:
		g.token(tDimension, n.Value+n.Unit)
	case *Feature:
		g.token(tLeftParenthesis, "(")
		g.token(tIdent, n.Name)
		if n.Value != nil {
			g.token(tColon, ":")
			g.node(n.Value)
		}
		g.token(tRightParenthesis, ")")
	case *FeatureFunction:
		g.token(tFunction, n.Feature+"(")
		g.node(n.Value)
		g.token(tRightParenthesis, ")")
	case *FeatureRange:
		g.token(tLeftParenthesis, "(")
		g.node(n.Left)
		g.tokenize(n.LeftComparison)
		g.node(n.Middle)
		if n.Right != nil {
			if n.RightComparison != nil {
				g.tokenize(*n.RightComparison)
			}
			g.node(n.Right)
		}
		g.token(tRightParenthesis, ")")
	case *Function:
		g.token(tFunction, n.Name+"(")
		g.children(n.Children, nil)
		g.token(tRightParenthesis, ")")
	case *GeneralEnclosed:
		if n.Function != nil && *n.Function != "" {
			g.token(tFunction, *n.Function+"(")
		} else {
			g.token(tLeftParenthesis, "(")
		}
		g.children(n.Children, nil)
		g.token(tRightParenthesis, ")")
	case *Hash:
		g.token(tHash, "#"+n.Value)
	case *Identifier:
		g.token(tIdent, n.Name)
	case *IdSelector:
		g.token(tDelim, "#"+n.Name)
	case *Layer:
		g.tokenize(n.Name)
	case *LayerList:
		g.children(n.Children, func(Node) { g.token(tComma, ",") })
	case *MediaQuery:
		if n.MediaType != nil && *n.MediaType != "" {
			if n.Modifier != nil && *n.Modifier != "" {
				g.token(tIdent, *n.Modifier)
			}
			g.token(tIdent, *n.MediaType)
			if n.Condition != nil {
				g.token(tIdent, "and")
				g.node(n.Condition)
			}
		} else if n.Condition != nil {
			g.node(n.Condition)
		}
	case *MediaQueryList:
		g.children(n.Children, func(Node) { g.token(tComma, ",") })
	case *NestingSelector:
		g.token(tDelim, "&")
	case *Nth:
		g.node(n.Nth)
		if n.Selector != nil {
			g.token(tIdent, "of")
			g.node(n.Selector)
		}
	case *Number:
		g.token(tNumber, n.Value)
	case *Operator:
		g.tokenize(n.Value)
	case *Parentheses:
		g.token(tLeftParenthesis, "(")
		g.children(n.Children, nil)
		g.token(tRightParenthesis, ")")
	case *Percentage:
		g.token(tPercentage, n.Value+"%")
	case *PseudoClassSelector:
		g.token(tColon, ":")
		g.pseudo(n.Name, n.Children)
	case *PseudoElementSelector:
		g.token(tColon, ":")
		g.token(tColon, ":")
		g.pseudo(n.Name, n.Children)
	case *Ratio:
		// For a Ratio without a right term, CSSTree's generator calls
		// this.node(Number, 1) and throws "Unknown node type: undefined";
		// the parser builds no such Ratio in a tree it returns, since the
		// Feature or FeatureRange around it fails, and the right term is
		// left out here.
		g.node(n.Left)
		g.token(tDelim, "/")
		if n.Right != nil {
			g.node(n.Right)
		}
	case *Raw:
		g.tokenize(n.Value)
	case *Rule:
		g.node(n.Prelude)
		g.node(n.Block)
	case *Scope:
		if n.Root != nil {
			g.token(tLeftParenthesis, "(")
			g.node(n.Root)
			g.token(tRightParenthesis, ")")
		}
		if n.Limit != nil {
			g.token(tIdent, "to")
			g.token(tLeftParenthesis, "(")
			g.node(n.Limit)
			g.token(tRightParenthesis, ")")
		}
	case *Selector:
		g.children(n.Children, nil)
	case *SelectorList:
		g.children(n.Children, func(Node) { g.token(tComma, ",") })
	case *String:
		g.token(tString, encodeString(n.Value))
	case *StyleSheet:
		g.children(n.Children, nil)
	case *SupportsDeclaration:
		g.token(tLeftParenthesis, "(")
		g.node(n.Declaration)
		g.token(tRightParenthesis, ")")
	case *TypeSelector:
		g.tokenize(n.Name)
	case *UnicodeRange:
		g.tokenize(n.Value)
	case *Url:
		g.token(tURL, encodeURL(n.Value))
	case *Value:
		g.children(n.Children, nil)
	case *WhiteSpace:
		g.token(tWhiteSpace, n.Value)
	}
}

func (g *generator) pseudo(name string, children []Node) {
	if children == nil {
		g.token(tIdent, name)
		return
	}
	g.token(tFunction, name+"(")
	g.children(children, nil)
	g.token(tRightParenthesis, ")")
}

func encodeEscapes(s string, special func(r rune) bool, wsAlsoNeedsSpace bool) string {
	var b strings.Builder
	wsBeforeHexIsNeeded := false
	for _, r := range s {
		switch {
		case r == 0:
			b.WriteRune('�')
			continue
		case r <= 0x1f || r == 0x7f:
			b.WriteString("\\" + strconv.FormatInt(int64(r), 16))
			wsBeforeHexIsNeeded = true
			continue
		case special(r):
			b.WriteByte('\\')
			b.WriteRune(r)
			wsBeforeHexIsNeeded = false
		default:
			if wsBeforeHexIsNeeded && (r < 0x80 && isHexDigit(byte(r)) || wsAlsoNeedsSpace && r < 0x80 && isWhiteSpace(byte(r))) {
				b.WriteByte(' ')
			}
			b.WriteRune(r)
			wsBeforeHexIsNeeded = false
		}
	}
	return b.String()
}

func encodeString(s string) string {
	return `"` + encodeEscapes(s, func(r rune) bool { return r == '"' || r == '\\' }, true) + `"`
}

func encodeURL(s string) string {
	return "url(" + encodeEscapes(s, func(r rune) bool {
		return r == ' ' || r == '\\' || r == '"' || r == '\'' || r == '(' || r == ')'
	}, false) + ")"
}
