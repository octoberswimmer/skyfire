// Package csstree parses CSS into the syntax tree of CSSTree
// (https://github.com/csstree/csstree), the tree that @eslint/css gives
// ESLint rules. The reference versions are those of Salesforce Code
// Analyzer 5.16.0: @eslint/css 0.9.0 with @eslint/css-tree 3.6.9.
//
// The tokens come from esbuild's CSS lexer and selectors from esbuild's
// selector parser; the tree is built with the procedures of CSSTree's parser
// (lib/syntax/node, lib/syntax/scope, lib/syntax/atrule, lib/syntax/pseudo),
// which are under CSSTree's MIT license (see LICENSE-csstree).
package csstree

// Position is a point in the source: Offset in UTF-16 code units, 1-based
// Line and 1-based Column (in UTF-16 code units), as CSSTree counts them.
// Line breaks are "\n", "\r\n", "\r" and "\f".
type Position struct {
	Offset int `json:"offset"`
	Line   int `json:"line"`
	Column int `json:"column"`
}

// Loc is the location of a node.
type Loc struct {
	Start Position `json:"start"`
	End   Position `json:"end"`
}

// Node is a node of the tree.
type Node interface {
	// Type returns the CSSTree type name, such as "Declaration".
	Type() string
	// GetLoc returns the location, or nil (CSSTree gives no location to
	// descendant combinators and to some WhiteSpace nodes).
	GetLoc() *Loc
	// Prop returns the property of the node with the given CSSTree name,
	// such as "property". It reports false when the node type has no such
	// property. The type and loc properties are not available through Prop.
	Prop(name string) (any, bool)
	// EachChild calls f for each child node, in the order of @eslint/css's
	// visitor keys. Null children are skipped.
	EachChild(f func(Node))
	fields() []field
}

type field struct {
	name  string
	value any
}

// Base holds the location of a node.
type Base struct {
	Loc *Loc
}

// GetLoc returns the location of the node.
func (b *Base) GetLoc() *Loc { return b.Loc }

// VisitorKeys are the visitor keys of @eslint/css 0.9.0.
var VisitorKeys = map[string][]string{
	"AnPlusB":               {},
	"Atrule":                {"prelude", "block"},
	"AtrulePrelude":         {"children"},
	"AttributeSelector":     {"name", "value"},
	"Block":                 {"children"},
	"Brackets":              {"children"},
	"CDC":                   {},
	"CDO":                   {},
	"ClassSelector":         {},
	"Combinator":            {},
	"Comment":               {},
	"Condition":             {"children"},
	"Declaration":           {"value"},
	"DeclarationList":       {"children"},
	"Dimension":             {},
	"Feature":               {"value"},
	"FeatureFunction":       {"value"},
	"FeatureRange":          {"left", "middle", "right"},
	"Function":              {"children"},
	"GeneralEnclosed":       {"children"},
	"Hash":                  {},
	"IdSelector":            {},
	"Identifier":            {},
	"Layer":                 {},
	"LayerList":             {"children"},
	"MediaQuery":            {"condition"},
	"MediaQueryList":        {"children"},
	"NestingSelector":       {},
	"Nth":                   {"nth", "selector"},
	"Number":                {},
	"Operator":              {},
	"Parentheses":           {"children"},
	"Percentage":            {},
	"PseudoClassSelector":   {"children"},
	"PseudoElementSelector": {"children"},
	"Ratio":                 {"left", "right"},
	"Raw":                   {},
	"Rule":                  {"prelude", "block"},
	"Scope":                 {"root", "limit"},
	"Selector":              {"children"},
	"SelectorList":          {"children"},
	"String":                {},
	"StyleSheet":            {"children"},
	"SupportsDeclaration":   {"declaration"},
	"TypeSelector":          {},
	"UnicodeRange":          {},
	"Url":                   {},
	"Value":                 {"children"},
	"WhiteSpace":            {},
}

func prop(n Node, name string) (any, bool) {
	for _, f := range n.fields() {
		if f.name == name {
			return f.value, true
		}
	}
	return nil, false
}

func eachChild(n Node, f func(Node)) {
	keys := VisitorKeys[n.Type()]
	for _, fd := range n.fields() {
		for _, k := range keys {
			if k != fd.name {
				continue
			}
			switch v := fd.value.(type) {
			case Node:
				if v != nil && !isNilNode(v) {
					f(v)
				}
			case []Node:
				for _, c := range v {
					f(c)
				}
			}
		}
	}
}

func isNilNode(n Node) bool {
	switch v := n.(type) {
	case *Raw:
		return v == nil
	case *SelectorList:
		return v == nil
	case *Block:
		return v == nil
	case *AtrulePrelude:
		return v == nil
	case *Selector:
		return v == nil
	case *Identifier:
		return v == nil
	case *String:
		return v == nil
	case *Value:
		return v == nil
	case *Declaration:
		return v == nil
	}
	return false
}

// Walk calls enter for each node in depth-first order, before its children,
// and leave after them (leave may be nil). When enter returns false, the
// children of the node are skipped, as CSSTree's walk does with this.skip.
func Walk(n Node, enter func(Node) bool, leave func(Node)) {
	if enter(n) {
		n.EachChild(func(c Node) { Walk(c, enter, leave) })
	}
	if leave != nil {
		leave(n)
	}
}

// The node types. Each has the properties of CSSTree's node of the same
// name, in the order CSSTree creates them. Lists are slices; a list that
// CSSTree sets to null is nil.

type AnPlusB struct {
	Base
	A *string
	B *string
}

type Atrule struct {
	Base
	Name    string
	Prelude Node // *AtrulePrelude, *Raw or nil
	Block   *Block
}

type AtrulePrelude struct {
	Base
	Children []Node
}

type AttributeSelector struct {
	Base
	Name    *Identifier
	Matcher *string
	Value   Node // *String, *Identifier or nil
	Flags   *string
}

type Block struct {
	Base
	Children []Node
}

type Brackets struct {
	Base
	Children []Node
}

type CDC struct{ Base }

type CDO struct{ Base }

type ClassSelector struct {
	Base
	Name string
}

type Combinator struct {
	Base
	Name string
}

type Comment struct {
	Base
	Value string
}

type Condition struct {
	Base
	Kind     string
	Children []Node
}

// Declaration is a declaration. Important is false, true or the identifier
// after "!" when it is not "important" (as in "!ie").
type Declaration struct {
	Base
	Important any
	Property  string
	Value     Node // *Value or *Raw
}

type Dimension struct {
	Base
	Value string
	Unit  string
}

type Feature struct {
	Base
	Kind  string
	Name  string
	Value Node // *Identifier, *Number, *Dimension, *Ratio, *Function or nil
}

type FeatureFunction struct {
	Base
	Kind    string
	Feature string
	Value   Node
}

type FeatureRange struct {
	Base
	Kind            string
	Left            Node
	LeftComparison  string
	Middle          Node
	RightComparison *string
	Right           Node // nil without a second comparison
}

type Function struct {
	Base
	Name     string
	Children []Node
}

type GeneralEnclosed struct {
	Base
	Kind     string
	Function *string
	Children []Node
}

type Hash struct {
	Base
	Value string
}

type IdSelector struct {
	Base
	Name string
}

type Identifier struct {
	Base
	Name string
}

type Layer struct {
	Base
	Name string
}

type LayerList struct {
	Base
	Children []Node
}

type MediaQuery struct {
	Base
	Modifier  *string
	MediaType *string
	Condition Node
}

type MediaQueryList struct {
	Base
	Children []Node
}

type NestingSelector struct{ Base }

type Nth struct {
	Base
	Nth      Node // *AnPlusB or *Identifier
	Selector *SelectorList
}

type Number struct {
	Base
	Value string
}

type Operator struct {
	Base
	Value string
}

type Parentheses struct {
	Base
	Children []Node
}

type Percentage struct {
	Base
	Value string
}

type PseudoClassSelector struct {
	Base
	Name     string
	Children []Node // nil without parentheses
}

type PseudoElementSelector struct {
	Base
	Name     string
	Children []Node // nil without parentheses
}

type Ratio struct {
	Base
	Left  Node // *Number or *Function
	Right Node // *Number, *Function or nil
}

type Raw struct {
	Base
	Value string
}

type Rule struct {
	Base
	Prelude Node // *SelectorList or *Raw
	Block   *Block
}

type Scope struct {
	Base
	Root  Node
	Limit Node
}

type Selector struct {
	Base
	Children []Node
}

type SelectorList struct {
	Base
	Children []Node
}

type String struct {
	Base
	Value string
}

type StyleSheet struct {
	Base
	Children []Node
}

type SupportsDeclaration struct {
	Base
	Declaration Node
}

type TypeSelector struct {
	Base
	Name string
}

type UnicodeRange struct {
	Base
	Value string
}

type Url struct {
	Base
	Value string
}

type Value struct {
	Base
	Children []Node
}

type WhiteSpace struct {
	Base
	Value string
}

func optString(s *string) any {
	if s == nil {
		return nil
	}
	return *s
}

func optNode[T Node](n T) any {
	if isNilNode(n) {
		return nil
	}
	return Node(n)
}

func (n *AnPlusB) fields() []field {
	return []field{{"a", optString(n.A)}, {"b", optString(n.B)}}
}
func (n *Atrule) fields() []field {
	return []field{{"name", n.Name}, {"prelude", n.Prelude}, {"block", optNode(n.Block)}}
}
func (n *AtrulePrelude) fields() []field { return []field{{"children", n.Children}} }
func (n *AttributeSelector) fields() []field {
	return []field{{"name", optNode(n.Name)}, {"matcher", optString(n.Matcher)}, {"value", n.Value}, {"flags", optString(n.Flags)}}
}
func (n *Block) fields() []field         { return []field{{"children", n.Children}} }
func (n *Brackets) fields() []field      { return []field{{"children", n.Children}} }
func (n *CDC) fields() []field           { return nil }
func (n *CDO) fields() []field           { return nil }
func (n *ClassSelector) fields() []field { return []field{{"name", n.Name}} }
func (n *Combinator) fields() []field    { return []field{{"name", n.Name}} }
func (n *Comment) fields() []field       { return []field{{"value", n.Value}} }
func (n *Condition) fields() []field {
	return []field{{"kind", n.Kind}, {"children", n.Children}}
}
func (n *Declaration) fields() []field {
	return []field{{"important", n.Important}, {"property", n.Property}, {"value", n.Value}}
}
func (n *Dimension) fields() []field { return []field{{"value", n.Value}, {"unit", n.Unit}} }
func (n *Feature) fields() []field {
	return []field{{"kind", n.Kind}, {"name", n.Name}, {"value", n.Value}}
}
func (n *FeatureFunction) fields() []field {
	return []field{{"kind", n.Kind}, {"feature", n.Feature}, {"value", n.Value}}
}
func (n *FeatureRange) fields() []field {
	return []field{{"kind", n.Kind}, {"left", n.Left}, {"leftComparison", n.LeftComparison}, {"middle", n.Middle}, {"rightComparison", optString(n.RightComparison)}, {"right", n.Right}}
}
func (n *Function) fields() []field { return []field{{"name", n.Name}, {"children", n.Children}} }
func (n *GeneralEnclosed) fields() []field {
	return []field{{"kind", n.Kind}, {"function", optString(n.Function)}, {"children", n.Children}}
}
func (n *Hash) fields() []field       { return []field{{"value", n.Value}} }
func (n *IdSelector) fields() []field { return []field{{"name", n.Name}} }
func (n *Identifier) fields() []field { return []field{{"name", n.Name}} }
func (n *Layer) fields() []field      { return []field{{"name", n.Name}} }
func (n *LayerList) fields() []field  { return []field{{"children", n.Children}} }
func (n *MediaQuery) fields() []field {
	return []field{{"modifier", optString(n.Modifier)}, {"mediaType", optString(n.MediaType)}, {"condition", n.Condition}}
}
func (n *MediaQueryList) fields() []field  { return []field{{"children", n.Children}} }
func (n *NestingSelector) fields() []field { return nil }
func (n *Nth) fields() []field {
	return []field{{"nth", n.Nth}, {"selector", optNode(n.Selector)}}
}
func (n *Number) fields() []field      { return []field{{"value", n.Value}} }
func (n *Operator) fields() []field    { return []field{{"value", n.Value}} }
func (n *Parentheses) fields() []field { return []field{{"children", n.Children}} }
func (n *Percentage) fields() []field  { return []field{{"value", n.Value}} }
func (n *PseudoClassSelector) fields() []field {
	return []field{{"name", n.Name}, {"children", n.Children}}
}
func (n *PseudoElementSelector) fields() []field {
	return []field{{"name", n.Name}, {"children", n.Children}}
}
func (n *Ratio) fields() []field { return []field{{"left", n.Left}, {"right", n.Right}} }
func (n *Raw) fields() []field   { return []field{{"value", n.Value}} }
func (n *Rule) fields() []field  { return []field{{"prelude", n.Prelude}, {"block", optNode(n.Block)}} }
func (n *Scope) fields() []field {
	return []field{{"root", n.Root}, {"limit", n.Limit}}
}
func (n *Selector) fields() []field     { return []field{{"children", n.Children}} }
func (n *SelectorList) fields() []field { return []field{{"children", n.Children}} }
func (n *String) fields() []field       { return []field{{"value", n.Value}} }
func (n *StyleSheet) fields() []field   { return []field{{"children", n.Children}} }
func (n *SupportsDeclaration) fields() []field {
	return []field{{"declaration", n.Declaration}}
}
func (n *TypeSelector) fields() []field { return []field{{"name", n.Name}} }
func (n *UnicodeRange) fields() []field { return []field{{"value", n.Value}} }
func (n *Url) fields() []field          { return []field{{"value", n.Value}} }
func (n *Value) fields() []field        { return []field{{"children", n.Children}} }
func (n *WhiteSpace) fields() []field   { return []field{{"value", n.Value}} }
