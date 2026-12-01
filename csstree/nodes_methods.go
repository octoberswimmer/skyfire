// The methods of the node types of nodes.go.

package csstree

// Type returns "AnPlusB".
func (n *AnPlusB) Type() string { return "AnPlusB" }

// Prop returns a property of the node.
func (n *AnPlusB) Prop(name string) (any, bool) { return prop(n, name) }

// EachChild calls f for each child node.
func (n *AnPlusB) EachChild(f func(Node)) { eachChild(n, f) }

// Type returns "Atrule".
func (n *Atrule) Type() string { return "Atrule" }

// Prop returns a property of the node.
func (n *Atrule) Prop(name string) (any, bool) { return prop(n, name) }

// EachChild calls f for each child node.
func (n *Atrule) EachChild(f func(Node)) { eachChild(n, f) }

// Type returns "AtrulePrelude".
func (n *AtrulePrelude) Type() string { return "AtrulePrelude" }

// Prop returns a property of the node.
func (n *AtrulePrelude) Prop(name string) (any, bool) { return prop(n, name) }

// EachChild calls f for each child node.
func (n *AtrulePrelude) EachChild(f func(Node)) { eachChild(n, f) }

// Type returns "AttributeSelector".
func (n *AttributeSelector) Type() string { return "AttributeSelector" }

// Prop returns a property of the node.
func (n *AttributeSelector) Prop(name string) (any, bool) { return prop(n, name) }

// EachChild calls f for each child node.
func (n *AttributeSelector) EachChild(f func(Node)) { eachChild(n, f) }

// Type returns "Block".
func (n *Block) Type() string { return "Block" }

// Prop returns a property of the node.
func (n *Block) Prop(name string) (any, bool) { return prop(n, name) }

// EachChild calls f for each child node.
func (n *Block) EachChild(f func(Node)) { eachChild(n, f) }

// Type returns "Brackets".
func (n *Brackets) Type() string { return "Brackets" }

// Prop returns a property of the node.
func (n *Brackets) Prop(name string) (any, bool) { return prop(n, name) }

// EachChild calls f for each child node.
func (n *Brackets) EachChild(f func(Node)) { eachChild(n, f) }

// Type returns "CDC".
func (n *CDC) Type() string { return "CDC" }

// Prop returns a property of the node.
func (n *CDC) Prop(name string) (any, bool) { return prop(n, name) }

// EachChild calls f for each child node.
func (n *CDC) EachChild(f func(Node)) { eachChild(n, f) }

// Type returns "CDO".
func (n *CDO) Type() string { return "CDO" }

// Prop returns a property of the node.
func (n *CDO) Prop(name string) (any, bool) { return prop(n, name) }

// EachChild calls f for each child node.
func (n *CDO) EachChild(f func(Node)) { eachChild(n, f) }

// Type returns "ClassSelector".
func (n *ClassSelector) Type() string { return "ClassSelector" }

// Prop returns a property of the node.
func (n *ClassSelector) Prop(name string) (any, bool) { return prop(n, name) }

// EachChild calls f for each child node.
func (n *ClassSelector) EachChild(f func(Node)) { eachChild(n, f) }

// Type returns "Combinator".
func (n *Combinator) Type() string { return "Combinator" }

// Prop returns a property of the node.
func (n *Combinator) Prop(name string) (any, bool) { return prop(n, name) }

// EachChild calls f for each child node.
func (n *Combinator) EachChild(f func(Node)) { eachChild(n, f) }

// Type returns "Comment".
func (n *Comment) Type() string { return "Comment" }

// Prop returns a property of the node.
func (n *Comment) Prop(name string) (any, bool) { return prop(n, name) }

// EachChild calls f for each child node.
func (n *Comment) EachChild(f func(Node)) { eachChild(n, f) }

// Type returns "Condition".
func (n *Condition) Type() string { return "Condition" }

// Prop returns a property of the node.
func (n *Condition) Prop(name string) (any, bool) { return prop(n, name) }

// EachChild calls f for each child node.
func (n *Condition) EachChild(f func(Node)) { eachChild(n, f) }

// Type returns "Declaration".
func (n *Declaration) Type() string { return "Declaration" }

// Prop returns a property of the node.
func (n *Declaration) Prop(name string) (any, bool) { return prop(n, name) }

// EachChild calls f for each child node.
func (n *Declaration) EachChild(f func(Node)) { eachChild(n, f) }

// Type returns "Dimension".
func (n *Dimension) Type() string { return "Dimension" }

// Prop returns a property of the node.
func (n *Dimension) Prop(name string) (any, bool) { return prop(n, name) }

// EachChild calls f for each child node.
func (n *Dimension) EachChild(f func(Node)) { eachChild(n, f) }

// Type returns "Feature".
func (n *Feature) Type() string { return "Feature" }

// Prop returns a property of the node.
func (n *Feature) Prop(name string) (any, bool) { return prop(n, name) }

// EachChild calls f for each child node.
func (n *Feature) EachChild(f func(Node)) { eachChild(n, f) }

// Type returns "FeatureFunction".
func (n *FeatureFunction) Type() string { return "FeatureFunction" }

// Prop returns a property of the node.
func (n *FeatureFunction) Prop(name string) (any, bool) { return prop(n, name) }

// EachChild calls f for each child node.
func (n *FeatureFunction) EachChild(f func(Node)) { eachChild(n, f) }

// Type returns "FeatureRange".
func (n *FeatureRange) Type() string { return "FeatureRange" }

// Prop returns a property of the node.
func (n *FeatureRange) Prop(name string) (any, bool) { return prop(n, name) }

// EachChild calls f for each child node.
func (n *FeatureRange) EachChild(f func(Node)) { eachChild(n, f) }

// Type returns "Function".
func (n *Function) Type() string { return "Function" }

// Prop returns a property of the node.
func (n *Function) Prop(name string) (any, bool) { return prop(n, name) }

// EachChild calls f for each child node.
func (n *Function) EachChild(f func(Node)) { eachChild(n, f) }

// Type returns "GeneralEnclosed".
func (n *GeneralEnclosed) Type() string { return "GeneralEnclosed" }

// Prop returns a property of the node.
func (n *GeneralEnclosed) Prop(name string) (any, bool) { return prop(n, name) }

// EachChild calls f for each child node.
func (n *GeneralEnclosed) EachChild(f func(Node)) { eachChild(n, f) }

// Type returns "Hash".
func (n *Hash) Type() string { return "Hash" }

// Prop returns a property of the node.
func (n *Hash) Prop(name string) (any, bool) { return prop(n, name) }

// EachChild calls f for each child node.
func (n *Hash) EachChild(f func(Node)) { eachChild(n, f) }

// Type returns "IdSelector".
func (n *IdSelector) Type() string { return "IdSelector" }

// Prop returns a property of the node.
func (n *IdSelector) Prop(name string) (any, bool) { return prop(n, name) }

// EachChild calls f for each child node.
func (n *IdSelector) EachChild(f func(Node)) { eachChild(n, f) }

// Type returns "Identifier".
func (n *Identifier) Type() string { return "Identifier" }

// Prop returns a property of the node.
func (n *Identifier) Prop(name string) (any, bool) { return prop(n, name) }

// EachChild calls f for each child node.
func (n *Identifier) EachChild(f func(Node)) { eachChild(n, f) }

// Type returns "Layer".
func (n *Layer) Type() string { return "Layer" }

// Prop returns a property of the node.
func (n *Layer) Prop(name string) (any, bool) { return prop(n, name) }

// EachChild calls f for each child node.
func (n *Layer) EachChild(f func(Node)) { eachChild(n, f) }

// Type returns "LayerList".
func (n *LayerList) Type() string { return "LayerList" }

// Prop returns a property of the node.
func (n *LayerList) Prop(name string) (any, bool) { return prop(n, name) }

// EachChild calls f for each child node.
func (n *LayerList) EachChild(f func(Node)) { eachChild(n, f) }

// Type returns "MediaQuery".
func (n *MediaQuery) Type() string { return "MediaQuery" }

// Prop returns a property of the node.
func (n *MediaQuery) Prop(name string) (any, bool) { return prop(n, name) }

// EachChild calls f for each child node.
func (n *MediaQuery) EachChild(f func(Node)) { eachChild(n, f) }

// Type returns "MediaQueryList".
func (n *MediaQueryList) Type() string { return "MediaQueryList" }

// Prop returns a property of the node.
func (n *MediaQueryList) Prop(name string) (any, bool) { return prop(n, name) }

// EachChild calls f for each child node.
func (n *MediaQueryList) EachChild(f func(Node)) { eachChild(n, f) }

// Type returns "NestingSelector".
func (n *NestingSelector) Type() string { return "NestingSelector" }

// Prop returns a property of the node.
func (n *NestingSelector) Prop(name string) (any, bool) { return prop(n, name) }

// EachChild calls f for each child node.
func (n *NestingSelector) EachChild(f func(Node)) { eachChild(n, f) }

// Type returns "Nth".
func (n *Nth) Type() string { return "Nth" }

// Prop returns a property of the node.
func (n *Nth) Prop(name string) (any, bool) { return prop(n, name) }

// EachChild calls f for each child node.
func (n *Nth) EachChild(f func(Node)) { eachChild(n, f) }

// Type returns "Number".
func (n *Number) Type() string { return "Number" }

// Prop returns a property of the node.
func (n *Number) Prop(name string) (any, bool) { return prop(n, name) }

// EachChild calls f for each child node.
func (n *Number) EachChild(f func(Node)) { eachChild(n, f) }

// Type returns "Operator".
func (n *Operator) Type() string { return "Operator" }

// Prop returns a property of the node.
func (n *Operator) Prop(name string) (any, bool) { return prop(n, name) }

// EachChild calls f for each child node.
func (n *Operator) EachChild(f func(Node)) { eachChild(n, f) }

// Type returns "Parentheses".
func (n *Parentheses) Type() string { return "Parentheses" }

// Prop returns a property of the node.
func (n *Parentheses) Prop(name string) (any, bool) { return prop(n, name) }

// EachChild calls f for each child node.
func (n *Parentheses) EachChild(f func(Node)) { eachChild(n, f) }

// Type returns "Percentage".
func (n *Percentage) Type() string { return "Percentage" }

// Prop returns a property of the node.
func (n *Percentage) Prop(name string) (any, bool) { return prop(n, name) }

// EachChild calls f for each child node.
func (n *Percentage) EachChild(f func(Node)) { eachChild(n, f) }

// Type returns "PseudoClassSelector".
func (n *PseudoClassSelector) Type() string { return "PseudoClassSelector" }

// Prop returns a property of the node.
func (n *PseudoClassSelector) Prop(name string) (any, bool) { return prop(n, name) }

// EachChild calls f for each child node.
func (n *PseudoClassSelector) EachChild(f func(Node)) { eachChild(n, f) }

// Type returns "PseudoElementSelector".
func (n *PseudoElementSelector) Type() string { return "PseudoElementSelector" }

// Prop returns a property of the node.
func (n *PseudoElementSelector) Prop(name string) (any, bool) { return prop(n, name) }

// EachChild calls f for each child node.
func (n *PseudoElementSelector) EachChild(f func(Node)) { eachChild(n, f) }

// Type returns "Ratio".
func (n *Ratio) Type() string { return "Ratio" }

// Prop returns a property of the node.
func (n *Ratio) Prop(name string) (any, bool) { return prop(n, name) }

// EachChild calls f for each child node.
func (n *Ratio) EachChild(f func(Node)) { eachChild(n, f) }

// Type returns "Raw".
func (n *Raw) Type() string { return "Raw" }

// Prop returns a property of the node.
func (n *Raw) Prop(name string) (any, bool) { return prop(n, name) }

// EachChild calls f for each child node.
func (n *Raw) EachChild(f func(Node)) { eachChild(n, f) }

// Type returns "Rule".
func (n *Rule) Type() string { return "Rule" }

// Prop returns a property of the node.
func (n *Rule) Prop(name string) (any, bool) { return prop(n, name) }

// EachChild calls f for each child node.
func (n *Rule) EachChild(f func(Node)) { eachChild(n, f) }

// Type returns "Scope".
func (n *Scope) Type() string { return "Scope" }

// Prop returns a property of the node.
func (n *Scope) Prop(name string) (any, bool) { return prop(n, name) }

// EachChild calls f for each child node.
func (n *Scope) EachChild(f func(Node)) { eachChild(n, f) }

// Type returns "Selector".
func (n *Selector) Type() string { return "Selector" }

// Prop returns a property of the node.
func (n *Selector) Prop(name string) (any, bool) { return prop(n, name) }

// EachChild calls f for each child node.
func (n *Selector) EachChild(f func(Node)) { eachChild(n, f) }

// Type returns "SelectorList".
func (n *SelectorList) Type() string { return "SelectorList" }

// Prop returns a property of the node.
func (n *SelectorList) Prop(name string) (any, bool) { return prop(n, name) }

// EachChild calls f for each child node.
func (n *SelectorList) EachChild(f func(Node)) { eachChild(n, f) }

// Type returns "String".
func (n *String) Type() string { return "String" }

// Prop returns a property of the node.
func (n *String) Prop(name string) (any, bool) { return prop(n, name) }

// EachChild calls f for each child node.
func (n *String) EachChild(f func(Node)) { eachChild(n, f) }

// Type returns "StyleSheet".
func (n *StyleSheet) Type() string { return "StyleSheet" }

// Prop returns a property of the node.
func (n *StyleSheet) Prop(name string) (any, bool) { return prop(n, name) }

// EachChild calls f for each child node.
func (n *StyleSheet) EachChild(f func(Node)) { eachChild(n, f) }

// Type returns "SupportsDeclaration".
func (n *SupportsDeclaration) Type() string { return "SupportsDeclaration" }

// Prop returns a property of the node.
func (n *SupportsDeclaration) Prop(name string) (any, bool) { return prop(n, name) }

// EachChild calls f for each child node.
func (n *SupportsDeclaration) EachChild(f func(Node)) { eachChild(n, f) }

// Type returns "TypeSelector".
func (n *TypeSelector) Type() string { return "TypeSelector" }

// Prop returns a property of the node.
func (n *TypeSelector) Prop(name string) (any, bool) { return prop(n, name) }

// EachChild calls f for each child node.
func (n *TypeSelector) EachChild(f func(Node)) { eachChild(n, f) }

// Type returns "UnicodeRange".
func (n *UnicodeRange) Type() string { return "UnicodeRange" }

// Prop returns a property of the node.
func (n *UnicodeRange) Prop(name string) (any, bool) { return prop(n, name) }

// EachChild calls f for each child node.
func (n *UnicodeRange) EachChild(f func(Node)) { eachChild(n, f) }

// Type returns "Url".
func (n *Url) Type() string { return "Url" }

// Prop returns a property of the node.
func (n *Url) Prop(name string) (any, bool) { return prop(n, name) }

// EachChild calls f for each child node.
func (n *Url) EachChild(f func(Node)) { eachChild(n, f) }

// Type returns "Value".
func (n *Value) Type() string { return "Value" }

// Prop returns a property of the node.
func (n *Value) Prop(name string) (any, bool) { return prop(n, name) }

// EachChild calls f for each child node.
func (n *Value) EachChild(f func(Node)) { eachChild(n, f) }

// Type returns "WhiteSpace".
func (n *WhiteSpace) Type() string { return "WhiteSpace" }

// Prop returns a property of the node.
func (n *WhiteSpace) Prop(name string) (any, bool) { return prop(n, name) }

// EachChild calls f for each child node.
func (n *WhiteSpace) EachChild(f func(Node)) { eachChild(n, f) }

// MarshalJSON writes the node as CSSTree's toPlainObject gives it.
func (n *AnPlusB) MarshalJSON() ([]byte, error) { return marshalNode(n) }

// MarshalJSON writes the node as CSSTree's toPlainObject gives it.
func (n *Atrule) MarshalJSON() ([]byte, error) { return marshalNode(n) }

// MarshalJSON writes the node as CSSTree's toPlainObject gives it.
func (n *AtrulePrelude) MarshalJSON() ([]byte, error) { return marshalNode(n) }

// MarshalJSON writes the node as CSSTree's toPlainObject gives it.
func (n *AttributeSelector) MarshalJSON() ([]byte, error) { return marshalNode(n) }

// MarshalJSON writes the node as CSSTree's toPlainObject gives it.
func (n *Block) MarshalJSON() ([]byte, error) { return marshalNode(n) }

// MarshalJSON writes the node as CSSTree's toPlainObject gives it.
func (n *Brackets) MarshalJSON() ([]byte, error) { return marshalNode(n) }

// MarshalJSON writes the node as CSSTree's toPlainObject gives it.
func (n *CDC) MarshalJSON() ([]byte, error) { return marshalNode(n) }

// MarshalJSON writes the node as CSSTree's toPlainObject gives it.
func (n *CDO) MarshalJSON() ([]byte, error) { return marshalNode(n) }

// MarshalJSON writes the node as CSSTree's toPlainObject gives it.
func (n *ClassSelector) MarshalJSON() ([]byte, error) { return marshalNode(n) }

// MarshalJSON writes the node as CSSTree's toPlainObject gives it.
func (n *Combinator) MarshalJSON() ([]byte, error) { return marshalNode(n) }

// MarshalJSON writes the node as CSSTree's toPlainObject gives it.
func (n *Comment) MarshalJSON() ([]byte, error) { return marshalNode(n) }

// MarshalJSON writes the node as CSSTree's toPlainObject gives it.
func (n *Condition) MarshalJSON() ([]byte, error) { return marshalNode(n) }

// MarshalJSON writes the node as CSSTree's toPlainObject gives it.
func (n *Declaration) MarshalJSON() ([]byte, error) { return marshalNode(n) }

// MarshalJSON writes the node as CSSTree's toPlainObject gives it.
func (n *Dimension) MarshalJSON() ([]byte, error) { return marshalNode(n) }

// MarshalJSON writes the node as CSSTree's toPlainObject gives it.
func (n *Feature) MarshalJSON() ([]byte, error) { return marshalNode(n) }

// MarshalJSON writes the node as CSSTree's toPlainObject gives it.
func (n *FeatureFunction) MarshalJSON() ([]byte, error) { return marshalNode(n) }

// MarshalJSON writes the node as CSSTree's toPlainObject gives it.
func (n *FeatureRange) MarshalJSON() ([]byte, error) { return marshalNode(n) }

// MarshalJSON writes the node as CSSTree's toPlainObject gives it.
func (n *Function) MarshalJSON() ([]byte, error) { return marshalNode(n) }

// MarshalJSON writes the node as CSSTree's toPlainObject gives it.
func (n *GeneralEnclosed) MarshalJSON() ([]byte, error) { return marshalNode(n) }

// MarshalJSON writes the node as CSSTree's toPlainObject gives it.
func (n *Hash) MarshalJSON() ([]byte, error) { return marshalNode(n) }

// MarshalJSON writes the node as CSSTree's toPlainObject gives it.
func (n *IdSelector) MarshalJSON() ([]byte, error) { return marshalNode(n) }

// MarshalJSON writes the node as CSSTree's toPlainObject gives it.
func (n *Identifier) MarshalJSON() ([]byte, error) { return marshalNode(n) }

// MarshalJSON writes the node as CSSTree's toPlainObject gives it.
func (n *Layer) MarshalJSON() ([]byte, error) { return marshalNode(n) }

// MarshalJSON writes the node as CSSTree's toPlainObject gives it.
func (n *LayerList) MarshalJSON() ([]byte, error) { return marshalNode(n) }

// MarshalJSON writes the node as CSSTree's toPlainObject gives it.
func (n *MediaQuery) MarshalJSON() ([]byte, error) { return marshalNode(n) }

// MarshalJSON writes the node as CSSTree's toPlainObject gives it.
func (n *MediaQueryList) MarshalJSON() ([]byte, error) { return marshalNode(n) }

// MarshalJSON writes the node as CSSTree's toPlainObject gives it.
func (n *NestingSelector) MarshalJSON() ([]byte, error) { return marshalNode(n) }

// MarshalJSON writes the node as CSSTree's toPlainObject gives it.
func (n *Nth) MarshalJSON() ([]byte, error) { return marshalNode(n) }

// MarshalJSON writes the node as CSSTree's toPlainObject gives it.
func (n *Number) MarshalJSON() ([]byte, error) { return marshalNode(n) }

// MarshalJSON writes the node as CSSTree's toPlainObject gives it.
func (n *Operator) MarshalJSON() ([]byte, error) { return marshalNode(n) }

// MarshalJSON writes the node as CSSTree's toPlainObject gives it.
func (n *Parentheses) MarshalJSON() ([]byte, error) { return marshalNode(n) }

// MarshalJSON writes the node as CSSTree's toPlainObject gives it.
func (n *Percentage) MarshalJSON() ([]byte, error) { return marshalNode(n) }

// MarshalJSON writes the node as CSSTree's toPlainObject gives it.
func (n *PseudoClassSelector) MarshalJSON() ([]byte, error) { return marshalNode(n) }

// MarshalJSON writes the node as CSSTree's toPlainObject gives it.
func (n *PseudoElementSelector) MarshalJSON() ([]byte, error) { return marshalNode(n) }

// MarshalJSON writes the node as CSSTree's toPlainObject gives it.
func (n *Ratio) MarshalJSON() ([]byte, error) { return marshalNode(n) }

// MarshalJSON writes the node as CSSTree's toPlainObject gives it.
func (n *Raw) MarshalJSON() ([]byte, error) { return marshalNode(n) }

// MarshalJSON writes the node as CSSTree's toPlainObject gives it.
func (n *Rule) MarshalJSON() ([]byte, error) { return marshalNode(n) }

// MarshalJSON writes the node as CSSTree's toPlainObject gives it.
func (n *Scope) MarshalJSON() ([]byte, error) { return marshalNode(n) }

// MarshalJSON writes the node as CSSTree's toPlainObject gives it.
func (n *Selector) MarshalJSON() ([]byte, error) { return marshalNode(n) }

// MarshalJSON writes the node as CSSTree's toPlainObject gives it.
func (n *SelectorList) MarshalJSON() ([]byte, error) { return marshalNode(n) }

// MarshalJSON writes the node as CSSTree's toPlainObject gives it.
func (n *String) MarshalJSON() ([]byte, error) { return marshalNode(n) }

// MarshalJSON writes the node as CSSTree's toPlainObject gives it.
func (n *StyleSheet) MarshalJSON() ([]byte, error) { return marshalNode(n) }

// MarshalJSON writes the node as CSSTree's toPlainObject gives it.
func (n *SupportsDeclaration) MarshalJSON() ([]byte, error) { return marshalNode(n) }

// MarshalJSON writes the node as CSSTree's toPlainObject gives it.
func (n *TypeSelector) MarshalJSON() ([]byte, error) { return marshalNode(n) }

// MarshalJSON writes the node as CSSTree's toPlainObject gives it.
func (n *UnicodeRange) MarshalJSON() ([]byte, error) { return marshalNode(n) }

// MarshalJSON writes the node as CSSTree's toPlainObject gives it.
func (n *Url) MarshalJSON() ([]byte, error) { return marshalNode(n) }

// MarshalJSON writes the node as CSSTree's toPlainObject gives it.
func (n *Value) MarshalJSON() ([]byte, error) { return marshalNode(n) }

// MarshalJSON writes the node as CSSTree's toPlainObject gives it.
func (n *WhiteSpace) MarshalJSON() ([]byte, error) { return marshalNode(n) }
