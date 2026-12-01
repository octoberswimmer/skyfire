package csstree

// The token stream of CSSTree's parser (lib/tokenizer/TokenStream.js of
// CSSTree, MIT license), over the tokens of esbuild's CSS lexer. esbuild's
// lexer leaves comments out of its tokens and lets whitespace tokens contain
// comments; the stream splits them so that, as in CSSTree, comments are
// tokens of their own between whitespace tokens.

import (
	"sort"
	"strings"

	"github.com/octoberswimmer/skyfire/internal/css_lexer"
	"github.com/octoberswimmer/skyfire/internal/logger"
)

// tkind is a CSSTree token type.
type tkind uint8

const (
	tEOF tkind = iota
	tIdent
	tFunction
	tAtKeyword
	tHash
	tString
	tBadString
	tURL
	tBadURL
	tDelim
	tNumber
	tPercentage
	tDimension
	tWhiteSpace
	tCDO
	tCDC
	tColon
	tSemicolon
	tComma
	tLeftSquareBracket
	tRightSquareBracket
	tLeftParenthesis
	tRightParenthesis
	tLeftCurlyBracket
	tRightCurlyBracket
	tComment
)

// tkindNames are the names of CSSTree's token types (lib/tokenizer/names.js)
// as its error messages write them.
var tkindNames = [...]string{
	tEOF:                "EOF",
	tIdent:              "Ident",
	tFunction:           "Function",
	tAtKeyword:          "At keyword",
	tHash:               "Hash",
	tString:             "String",
	tBadString:          "Bad string",
	tURL:                "Url",
	tBadURL:             "Bad url",
	tDelim:              "Delim",
	tNumber:             "Number",
	tPercentage:         "Percentage",
	tDimension:          "Dimension",
	tWhiteSpace:         "Whitespace",
	tCDO:                "CDO",
	tCDC:                "CDC",
	tColon:              "Colon",
	tSemicolon:          "Semicolon",
	tComma:              "Comma",
	tLeftSquareBracket:  "[",
	tRightSquareBracket: "]",
	tLeftParenthesis:    "(",
	tRightParenthesis:   ")",
	tLeftCurlyBracket:   "{",
	tRightCurlyBracket:  "}",
	tComment:            "Comment",
}

func kindOf(k css_lexer.T) tkind {
	switch k {
	case css_lexer.TEndOfFile:
		return tEOF
	case css_lexer.TAtKeyword:
		return tAtKeyword
	case css_lexer.TUnterminatedString:
		return tBadString
	case css_lexer.TBadURL:
		return tBadURL
	case css_lexer.TCDC:
		return tCDC
	case css_lexer.TCDO:
		return tCDO
	case css_lexer.TCloseBrace:
		return tRightCurlyBracket
	case css_lexer.TCloseBracket:
		return tRightSquareBracket
	case css_lexer.TCloseParen:
		return tRightParenthesis
	case css_lexer.TColon:
		return tColon
	case css_lexer.TComma:
		return tComma
	case css_lexer.TDimension:
		return tDimension
	case css_lexer.TFunction:
		return tFunction
	case css_lexer.THash:
		return tHash
	case css_lexer.TIdent, css_lexer.TSymbol:
		return tIdent
	case css_lexer.TNumber:
		return tNumber
	case css_lexer.TOpenBrace:
		return tLeftCurlyBracket
	case css_lexer.TOpenBracket:
		return tLeftSquareBracket
	case css_lexer.TOpenParen:
		return tLeftParenthesis
	case css_lexer.TPercentage:
		return tPercentage
	case css_lexer.TSemicolon:
		return tSemicolon
	case css_lexer.TString:
		return tString
	case css_lexer.TURL:
		return tURL
	case css_lexer.TWhitespace:
		return tWhiteSpace
	}
	return tDelim
}

func balancePair(k tkind) tkind {
	switch k {
	case tFunction, tLeftParenthesis:
		return tRightParenthesis
	case tLeftSquareBracket:
		return tRightSquareBracket
	case tLeftCurlyBracket:
		return tRightCurlyBracket
	}
	return 0
}

func isBlockOpener(k tkind) bool {
	return k == tFunction || k == tLeftParenthesis || k == tLeftSquareBracket || k == tLeftCurlyBracket
}

type token struct {
	kind       tkind
	start, end int // byte offsets
	unitOffset int // for dimensions: the length of the number
	es         int // index of the esbuild token, or -1 for comments
}

// stream is CSSTree's TokenStream.
type stream struct {
	src      string
	toks     []token
	balance  []int
	esTokens []css_lexer.Token

	firstCharOffset int
	tokenIndex      int
	tokenType       tkind
	tokenStart      int
	tokenEnd        int
	eof             bool
}

// tokenize lexes src with esbuild's CSS lexer and builds CSSTree's token
// list: the lexer's tokens with comments as tokens of their own. Comments
// are found in the gaps between the lexer's tokens and inside its
// whitespace tokens, which only contain whitespace and comments; this also
// finds an unterminated comment at the end, which the lexer does not record.
func tokenize(src string) (toks []token, esTokens []css_lexer.Token) {
	log := logger.NewDeferLog(logger.DeferLogNoVerboseOrDebug, nil)
	result := css_lexer.Tokenize(log, logger.Source{Contents: src}, css_lexer.Options{})
	esTokens = result.Tokens
	pos := 0
	for i, t := range esTokens {
		start, end := int(t.Range.Loc.Start), int(t.Range.End())
		toks = appendTrivia(toks, src, pos, start, -1)
		if t.Kind == css_lexer.TWhitespace {
			toks = appendTrivia(toks, src, start, end, i)
		} else {
			toks = append(toks, token{kind: kindOf(t.Kind), start: start, end: end, unitOffset: int(t.UnitOffset), es: i})
		}
		pos = end
	}
	toks = appendTrivia(toks, src, pos, len(src), -1)
	toks = includeNewlinesInBadStrings(toks, src)
	return endOfInputAsCSSTree(toks, src), esTokens
}

// endOfInputAsCSSTree gives the last token the type CSSTree's tokenizer
// gives it where esbuild's lexer differs at the end of the input: a string
// without its closing quote is a string token, not a bad string, and a
// backslash just before the end is not an escape but a delimiter.
func endOfInputAsCSSTree(toks []token, src string) []token {
	n := len(toks)
	if n == 0 || toks[n-1].end != len(src) {
		return toks
	}
	last := &toks[n-1]
	switch last.kind {
	case tBadString:
		if !isNewline(src[len(src)-1]) {
			last.kind = tString
		}
	case tIdent, tHash, tAtKeyword, tDimension:
		slashes := 0
		for i := last.end - 1; i >= last.start && src[i] == '\\'; i-- {
			slashes++
		}
		if slashes%2 == 1 {
			last.end--
			if last.kind == tDimension && last.end-last.start <= last.unitOffset {
				last.kind = tNumber
			}
			if last.end == last.start || (last.kind == tHash || last.kind == tAtKeyword) && last.end-last.start == 1 {
				last.kind = tDelim
				last.end = len(src) - 1
				if last.end == last.start {
					toks = toks[:n-1]
				}
			}
			toks = append(toks, token{kind: tDelim, start: len(src) - 1, end: len(src), es: -1})
		}
	}
	return toks
}

// includeNewlinesInBadStrings moves the line break that ends an
// unterminated string into the string's token, as CSSTree's tokenizer does;
// esbuild's lexer leaves it in the whitespace token that follows.
func includeNewlinesInBadStrings(toks []token, src string) []token {
	out := toks[:0]
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		if t.kind == tBadString && t.end < len(src) && isNewline(src[t.end]) && i+1 < len(toks) && toks[i+1].kind == tWhiteSpace && toks[i+1].start == t.end {
			n := 1
			if src[t.end] == '\r' && t.end+1 < len(src) && src[t.end+1] == '\n' {
				n = 2
			}
			t.end += n
			toks[i+1].start += n
			out = append(out, t)
			if toks[i+1].start >= toks[i+1].end {
				i++
			}
			continue
		}
		out = append(out, t)
	}
	return out
}

// appendTrivia appends the whitespace and comment tokens of src[start:end].
func appendTrivia(toks []token, src string, start, end, es int) []token {
	pos := start
	for pos < end {
		if strings.HasPrefix(src[pos:end], "/*") {
			close := strings.Index(src[pos+2:end], "*/")
			cend := end
			if close >= 0 {
				cend = pos + 2 + close + 2
			}
			toks = append(toks, token{kind: tComment, start: pos, end: cend, es: -1})
			pos = cend
			continue
		}
		wend := pos
		for wend < end && !strings.HasPrefix(src[wend:end], "/*") {
			wend++
		}
		toks = append(toks, token{kind: tWhiteSpace, start: pos, end: wend, es: es})
		pos = wend
	}
	return toks
}

func newStream(src string, toks []token) *stream {
	s := &stream{src: src, toks: toks}
	n := len(toks)
	balance := make([]int, n+1)
	balanceStart := n
	var balanceCloseType tkind
	// "balance" uses the token count as the index of the EOF token.
	kindAt := func(i int) tkind {
		if i >= n {
			return tEOF
		}
		return toks[i].kind
	}
	for index, t := range toks {
		balance[index] = balanceStart
		if t.kind == balanceCloseType && balanceCloseType != 0 {
			prevBalanceStart := balance[balanceStart]
			balance[balanceStart] = index
			balanceStart = prevBalanceStart
			balanceCloseType = balancePair(kindAt(prevBalanceStart))
		} else if isBlockOpener(t.kind) {
			balanceStart = index
			balanceCloseType = balancePair(t.kind)
		}
	}
	balance[n] = n
	for i := 0; i < n; i++ {
		bs := balance[i]
		if bs <= i {
			be := balance[bs]
			if be != i {
				balance[i] = be
			}
		} else if bs > n {
			balance[i] = n
		}
	}
	s.balance = balance
	if n > 0 {
		s.firstCharOffset = toks[0].start
	}
	s.reset()
	s.next()
	return s
}

func (s *stream) reset() {
	s.eof = false
	s.tokenIndex = -1
	s.tokenType = 0
	s.tokenStart = s.firstCharOffset
	s.tokenEnd = s.firstCharOffset
}

func (s *stream) tokenCount() int { return len(s.toks) }

func (s *stream) next() {
	next := s.tokenIndex + 1
	if next < len(s.toks) {
		s.tokenIndex = next
		s.tokenStart = s.toks[next].start
		s.tokenType = s.toks[next].kind
		s.tokenEnd = s.toks[next].end
	} else {
		s.eof = true
		s.tokenIndex = len(s.toks)
		s.tokenType = tEOF
		s.tokenStart = len(s.src)
		s.tokenEnd = len(s.src)
	}
}

// skip moves count tokens forward or back. As in CSSTree, eof stays set
// when the stream moves back from the end, so a parse that goes back to
// its start after reaching the end (parseWithFallback) sees the end at once.
func (s *stream) skip(count int) {
	next := s.tokenIndex + count
	if next < len(s.toks) {
		s.tokenIndex = next
		s.tokenStart = s.toks[next].start
		s.tokenType = s.toks[next].kind
		s.tokenEnd = s.toks[next].end
	} else {
		s.tokenIndex = len(s.toks)
		s.next()
	}
}

// seek moves to the token at index.
func (s *stream) seek(index int) { s.skip(index - s.tokenIndex) }

func (s *stream) skipSC() {
	for s.tokenType == tWhiteSpace || s.tokenType == tComment {
		s.next()
	}
}

func (s *stream) lookupType(offset int) tkind {
	offset += s.tokenIndex
	if offset >= 0 && offset < len(s.toks) {
		return s.toks[offset].kind
	}
	return tEOF
}

func (s *stream) lookupTypeNonSC(idx int) tkind {
	for offset := s.tokenIndex; offset < len(s.toks); offset++ {
		k := s.toks[offset].kind
		if k != tWhiteSpace && k != tComment {
			if idx == 0 {
				return k
			}
			idx--
		}
	}
	return tEOF
}

// lookupOffsetNonSC returns the offset from the current token of the
// token that is the idx-th one that is not white space or a comment, or 0
// when there is none (CSSTree returns the EOF type, 0).
func (s *stream) lookupOffsetNonSC(idx int) int {
	for offset := s.tokenIndex; offset < len(s.toks); offset++ {
		k := s.toks[offset].kind
		if k != tWhiteSpace && k != tComment {
			if idx == 0 {
				return offset - s.tokenIndex
			}
			idx--
		}
	}
	return 0
}

func (s *stream) lookupNonWSType(offset int) tkind {
	for {
		k := s.lookupType(offset)
		offset++
		if k != tWhiteSpace && k != tComment {
			return k
		}
		if k == tEOF {
			return tEOF
		}
	}
}

// lookupOffset returns the start of the token at the offset.
func (s *stream) lookupOffset(offset int) int {
	offset += s.tokenIndex
	if offset < len(s.toks) {
		return s.toks[offset].start
	}
	return len(s.src)
}

func (s *stream) lookupValue(offset int, ref string) bool {
	offset += s.tokenIndex
	if offset < len(s.toks) {
		return cmpStr(s.src, s.toks[offset].start, s.toks[offset].end, ref)
	}
	return false
}

func (s *stream) getTokenStart(index int) int {
	if index == s.tokenIndex {
		return s.tokenStart
	}
	if index >= 0 && index < len(s.toks) {
		return s.toks[index].start
	}
	if index >= len(s.toks) {
		return len(s.src)
	}
	return s.firstCharOffset
}

func (s *stream) charCodeAt(offset int) byte {
	if offset >= 0 && offset < len(s.src) {
		return s.src[offset]
	}
	return 0
}

func (s *stream) cmpChar(offset int, c byte) bool {
	return s.charCodeAt(offset)|lowerBit(s.charCodeAt(offset)) == c
}

func lowerBit(c byte) byte {
	if c >= 'A' && c <= 'Z' {
		return 32
	}
	return 0
}

// cmpStr compares src[start:end] with ref, ignoring the case of ASCII
// letters in src; ref is lower case.
func cmpStr(src string, start, end int, ref string) bool {
	if end-start != len(ref) || start < 0 || end > len(src) {
		return false
	}
	for i := start; i < end; i++ {
		c := src[i]
		if c >= 'A' && c <= 'Z' {
			c |= 32
		}
		if c != ref[i-start] {
			return false
		}
	}
	return true
}

func (s *stream) isDelim(code byte) bool {
	return s.tokenType == tDelim && s.src[s.tokenStart] == code
}

func (s *stream) isDelimAt(code byte, offset int) bool {
	return s.lookupType(offset) == tDelim && s.charCodeAt(s.lookupOffset(offset)) == code
}

func (s *stream) isBalanceEdge(pos int) bool {
	return s.balance[s.tokenIndex] < pos
}

// stop functions return 0 to continue, 1 to stop before the token and 2 to
// stop after it.
type stopFunc func(code byte) int

func consumeUntilBalanceEnd(byte) int { return 0 }

func consumeUntilLeftCurlyBracket(c byte) int {
	if c == '{' {
		return 1
	}
	return 0
}

func consumeUntilLeftCurlyBracketOrSemicolon(c byte) int {
	if c == '{' || c == ';' {
		return 1
	}
	return 0
}

func consumeUntilExclamationMarkOrSemicolon(c byte) int {
	if c == '!' || c == ';' {
		return 1
	}
	return 0
}

func consumeUntilSemicolonIncluded(c byte) int {
	if c == ';' {
		return 2
	}
	return 0
}

func (s *stream) skipUntilBalanced(startToken int, stop stopFunc) {
	cursor := startToken
loop:
	for ; cursor < len(s.toks); cursor++ {
		balanceEnd := s.balance[cursor]
		if balanceEnd < startToken {
			break loop
		}
		offset := s.toks[cursor].start
		switch stop(s.charCodeAt(offset)) {
		case 1:
			break loop
		case 2:
			cursor++
			break loop
		default:
			if isBlockOpener(s.toks[cursor].kind) {
				cursor = balanceEnd
			}
		}
	}
	s.skip(cursor - s.tokenIndex)
}

// esTokensIn returns esbuild's tokens that start in [start, end).
func (s *stream) esTokensIn(start, end int) []css_lexer.Token {
	lo := sort.Search(len(s.esTokens), func(i int) bool { return int(s.esTokens[i].Range.Loc.Start) >= start })
	hi := sort.Search(len(s.esTokens), func(i int) bool { return int(s.esTokens[i].Range.Loc.Start) >= end })
	return s.esTokens[lo:hi]
}
