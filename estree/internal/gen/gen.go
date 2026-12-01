// Command gen writes estree/ast/nodes_gen.go from spec.json.
//
// spec.json is produced by extract-spec.js from the typescript-eslint AST
// specification and the visitor key lists of eslint-visitor-keys and
// @typescript-eslint/visitor-keys.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"go/format"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

type propSpec struct {
	Kinds       []string `json:"kinds"`
	Literals    []string `json:"literals"`
	Nullable    bool     `json:"nullable"`
	Undefinable bool     `json:"undefinable"`
	Espree      bool     `json:"espree"`
}

type nodeSpec struct {
	Props      map[string]propSpec `json:"props"`
	TSKeys     []string            `json:"tsKeys"`
	EspreeKeys []string            `json:"espreeKeys"`
	Espree     bool                `json:"espree"`

	// noVisitorKeys is set for node types that the visitor key packages
	// do not list. TSKeys then only gives the order of EachChild.
	noVisitorKeys bool
}

// Node types that typescript-estree produces and the AST specification does
// not define: the JSDoc types that TypeScript's parser accepts in type
// positions of .ts files, which typescript-estree copies from the
// TypeScript node (deeplyCopy) with the node's "id" and "postfix"
// properties. @typescript-eslint/visitor-keys has no keys for them, so
// they are left out of TSESTreeVisitorKeys, and EachChild visits
// typeAnnotation, as ESLint's fallback (eslint-visitor-keys getKeys) does.
var extraNodes = func() map[string]nodeSpec {
	id := propSpec{Kinds: []string{"number"}}
	wrapper := nodeSpec{
		Props: map[string]propSpec{
			"id":             id,
			"postfix":        {Kinds: []string{"boolean"}},
			"typeAnnotation": {Kinds: []string{"node"}},
		},
		TSKeys:        []string{"typeAnnotation"},
		noVisitorKeys: true,
	}
	leaf := nodeSpec{Props: map[string]propSpec{"id": id}, TSKeys: []string{}, noVisitorKeys: true}
	return map[string]nodeSpec{
		"TSJSDocNullableType":    wrapper,
		"TSJSDocNonNullableType": wrapper,
		"TSJSDocAllType":         leaf,
		"TSJSDocUnknownType":     leaf,
	}
}()

type spec struct {
	Nodes map[string]nodeSpec `json:"nodes"`
}

// Properties that espree sets on nodes that the spec sample does not
// produce.
var extraEspreeProps = map[string][]string{
	"Program":    {"body", "sourceType", "tokens", "comments"},
	"Literal":    {"bigint", "regex"},
	"Identifier": {"name"},
}

// Go types of properties whose spec kinds do not map to a single Go type.
var specialTypes = map[string]string{
	"Literal.value":                      "any",
	"Literal.regex":                      "*RegExpInfo",
	"TemplateElement.value":              "TemplateValue",
	"TSMappedType.optional":              "any",
	"TSMappedType.readonly":              "any",
	"UnaryExpression.operator":           "string",
	"ExpressionStatement.directive":      "*string",
	"VariableDeclaration.declarations":   "[]Node",
	"TSDeclareFunction.body":             "Node",
	"TSEmptyBodyFunctionExpression.body": "Node",
	"TSEmptyBodyFunctionExpression.id":   "Node",
	"TSAbstractAccessorProperty.value":   "Node",
	"TSAbstractPropertyDefinition.value": "Node",
	"ArrowFunctionExpression.id":         "Node",
}

// Properties that are not written by this package because the value is
// derived from other properties or is deprecated.
var skippedProps = map[string]bool{
	"Identifier.value":                  true,
	"PrivateIdentifier.value":           true,
	"JSXIdentifier.value":               true,
	"ImportExpression.attributes":       true,
	"ImportDeclaration.assertions":      true,
	"ExportAllDeclaration.assertions":   true,
	"ExportNamedDeclaration.assertions": true,
	"TSEnumDeclaration.members":         true,
	"TSImportType.argument":             true,
	"TSMappedType.typeParameter":        true,
	"Program.tokens":                    true,
	"Program.comments":                  true,
	"Program.body":                      true,
	"Program.sourceType":                true,
}

// Properties that typescript-estree leaves out when they have no value,
// although the specification declares them required. typescript-estree
// leaves out TSImportType.source when the argument of "import(...)" is not
// a string literal, which TypeScript's parser accepts.
var extraUndefinable = map[string]bool{
	"TSImportType.source": true,
}

// Properties that typescript-estree leaves out when they are false.
var omitWhenFalse = map[string]bool{
	"TSEnumMember.computed": true,
}

func goName(prop string) string {
	if prop == "id" {
		return "ID"
	}
	return strings.ToUpper(prop[:1]) + prop[1:]
}

func goType(node string, prop string, p propSpec) string {
	if t, ok := specialTypes[node+"."+prop]; ok {
		return t
	}
	if len(p.Kinds) != 1 {
		panic(fmt.Sprintf("%s.%s: kinds %v", node, prop, p.Kinds))
	}
	switch p.Kinds[0] {
	case "node":
		return "Node"
	case "nodes", "nodes-with-null":
		return "[]Node"
	case "string":
		return "string"
	case "boolean":
		return "bool"
	case "number":
		return "float64"
	}
	panic(fmt.Sprintf("%s.%s: kind %v", node, prop, p.Kinds))
}

func main() {
	out := flag.String("out", "", "output file")
	flag.Parse()
	_, self, _, _ := runtime.Caller(0)
	dir := filepath.Dir(self)
	data, err := os.ReadFile(filepath.Join(dir, "spec.json"))
	if err != nil {
		panic(err)
	}
	var s spec
	if err := json.Unmarshal(data, &s); err != nil {
		panic(err)
	}
	for name, n := range extraNodes {
		s.Nodes[name] = n
	}
	if *out == "" {
		*out = filepath.Join(dir, "..", "..", "ast", "nodes_gen.go")
	}

	names := make([]string, 0, len(s.Nodes))
	for name := range s.Nodes {
		if name == "Program" {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)

	var b bytes.Buffer
	b.WriteString("// Code generated by estree/internal/gen from spec.json. DO NOT EDIT.\n\n")
	b.WriteString("package ast\n\n")

	// Visitor keys
	b.WriteString("// TSESTreeVisitorKeys lists, for each node type, the properties that hold\n")
	b.WriteString("// child nodes, in the order of @typescript-eslint/visitor-keys.\n")
	b.WriteString("var TSESTreeVisitorKeys = map[string][]string{\n")
	all := append([]string{"Program"}, names...)
	sort.Strings(all)
	for _, name := range all {
		if s.Nodes[name].noVisitorKeys {
			continue
		}
		fmt.Fprintf(&b, "\t%q: {", name)
		for i, k := range s.Nodes[name].TSKeys {
			if i > 0 {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "%q", k)
		}
		b.WriteString("},\n")
	}
	b.WriteString("}\n\n")
	b.WriteString("// ESTreeVisitorKeys lists, for each node type that espree produces, the\n")
	b.WriteString("// properties that hold child nodes, in the order of eslint-visitor-keys.\n")
	b.WriteString("var ESTreeVisitorKeys = map[string][]string{\n")
	for _, name := range all {
		n := s.Nodes[name]
		if n.EspreeKeys == nil {
			continue
		}
		// Check that the espree order agrees with the typescript-eslint order,
		// so that one EachChild implementation serves both.
		var common []string
		for _, k := range n.TSKeys {
			for _, e := range n.EspreeKeys {
				if e == k {
					common = append(common, k)
				}
			}
		}
		if strings.Join(common, ",") != strings.Join(n.EspreeKeys, ",") {
			panic("visitor key order differs for " + name)
		}
		fmt.Fprintf(&b, "\t%q: {", name)
		for i, k := range n.EspreeKeys {
			if i > 0 {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "%q", k)
		}
		b.WriteString("},\n")
	}
	b.WriteString("}\n\n")

	// Property metadata
	b.WriteString("var propInfo = map[string][]propMeta{\n")
	for _, name := range names {
		n := s.Nodes[name]
		fmt.Fprintf(&b, "\t%q: {\n", name)
		for _, prop := range sortedProps(name, n) {
			p := n.Props[prop]
			espree := p.Espree
			for _, e := range extraEspreeProps[name] {
				if e == prop {
					espree = true
				}
			}
			if n.EspreeKeys != nil {
				for _, e := range n.EspreeKeys {
					if e == prop {
						espree = true
					}
				}
			}
			fmt.Fprintf(&b, "\t\t{name: %q, espree: %v, nullable: %v, undefinable: %v, anyType: %v, omitFalse: %v},\n", prop, espree, p.Nullable, p.Undefinable || extraUndefinable[name+"."+prop], goType(name, prop, p) == "any", omitWhenFalse[name+"."+prop])
		}
		b.WriteString("\t},\n")
	}
	b.WriteString("}\n\n")

	for _, name := range names {
		n := s.Nodes[name]
		props := sortedProps(name, n)
		fmt.Fprintf(&b, "// %s is the ESTree node of type %q.\n", name, name)
		fmt.Fprintf(&b, "type %s struct {\n\tBase\n", name)
		for _, prop := range props {
			fmt.Fprintf(&b, "\t%s %s `json:%q`\n", goName(prop), goType(name, prop, n.Props[prop]), prop)
		}
		b.WriteString("}\n\n")
		fmt.Fprintf(&b, "// Type returns %q.\n", name)
		fmt.Fprintf(&b, "func (n *%s) Type() string { return %q }\n\n", name, name)

		fmt.Fprintf(&b, "// EachChild calls f for each child node in visitor key order.\n")
		fmt.Fprintf(&b, "func (n *%s) EachChild(f func(Node)) {\n", name)
		for _, key := range n.TSKeys {
			p, ok := n.Props[key]
			if !ok || skippedProps[name+"."+key] {
				continue
			}
			switch goType(name, key, p) {
			case "Node":
				fmt.Fprintf(&b, "\tif n.%s != nil {\n\t\tf(n.%s)\n\t}\n", goName(key), goName(key))
			case "[]Node":
				fmt.Fprintf(&b, "\tfor _, c := range n.%s {\n\t\tif c != nil {\n\t\t\tf(c)\n\t\t}\n\t}\n", goName(key))
			default:
				panic(name + "." + key)
			}
		}
		b.WriteString("}\n\n")

		fmt.Fprintf(&b, "// Prop returns the value of the named ESTree property.\n")
		fmt.Fprintf(&b, "func (n *%s) Prop(name string) (any, bool) {\n\tswitch name {\n", name)
		for _, prop := range props {
			fmt.Fprintf(&b, "\tcase %q:\n\t\treturn n.%s, true\n", prop, goName(prop))
		}
		b.WriteString("\t}\n\treturn nil, false\n}\n\n")
	}

	b.WriteString("// newNode returns a new node of the given type, or nil.\n")
	b.WriteString("func newNode(typ string) Node {\n\tswitch typ {\n")
	for _, name := range names {
		fmt.Fprintf(&b, "\tcase %q:\n\t\treturn &%s{}\n", name, name)
	}
	b.WriteString("\t}\n\treturn nil\n}\n")

	src, err := format.Source(b.Bytes())
	if err != nil {
		os.WriteFile(*out, b.Bytes(), 0o644)
		panic(err)
	}
	if err := os.WriteFile(*out, src, 0o644); err != nil {
		panic(err)
	}
}

func sortedProps(name string, n nodeSpec) []string {
	var props []string
	for prop := range n.Props {
		if skippedProps[name+"."+prop] {
			continue
		}
		props = append(props, prop)
	}
	sort.Strings(props)
	return props
}
