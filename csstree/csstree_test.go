package csstree

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/octoberswimmer/skyfire/csstree/internal/treediff"
)

func decode(t *testing.T, data []byte) any {
	t.Helper()
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// The samples in testdata/samples and their reference JSON, written by
// testdata/dump-csstree.js with @eslint/css 0.9.0 and CSSTree 3.6.9.
func TestParse_matches_the_reference_trees_of_the_samples(t *testing.T) {
	samples, err := filepath.Glob("testdata/samples/*")
	if err != nil || len(samples) == 0 {
		t.Fatal("no samples", err)
	}
	for _, sample := range samples {
		name := filepath.Base(sample)
		t.Run(name, func(t *testing.T) {
			src, err := os.ReadFile(sample)
			if err != nil {
				t.Fatal(err)
			}
			ref, err := os.ReadFile(filepath.Join("testdata/reference", name+".json"))
			if err != nil {
				t.Fatal(err)
			}
			sheet, comments := Parse(strings.TrimPrefix(string(src), "\uFEFF"), Options{})
			got, err := json.Marshal(map[string]any{"ast": sheet, "comments": comments})
			if err != nil {
				t.Fatal(err)
			}
			result := treediff.Compare(decode(t, ref), decode(t, got))
			for i, d := range result.Diffs {
				if i == 10 {
					break
				}
				t.Error(d)
			}
		})
	}
}

type valueReference struct {
	AST       json.RawMessage `json:"ast"`
	Generated []string        `json:"generated"`
	Error     *struct {
		Message string `json:"message"`
		Offset  int    `json:"offset"`
		Line    int    `json:"line"`
		Column  int    `json:"column"`
	} `json:"error"`
}

// testdata/values.json holds values parsed in CSSTree's "value" context, as
// the SLDS rules parse declaration values; testdata/values-reference.json
// holds CSSTree's trees, the generate() output of each tree and of its
// Function nodes, or the errors it throws.
func TestParseValue_matches_CSSTree(t *testing.T) {
	var values []string
	var refs []valueReference
	data, err := os.ReadFile("testdata/values.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &values); err != nil {
		t.Fatal(err)
	}
	data, err = os.ReadFile("testdata/values-reference.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &refs); err != nil {
		t.Fatal(err)
	}
	if len(values) != len(refs) {
		t.Fatalf("%d values, %d references", len(values), len(refs))
	}
	for i, text := range values {
		ref := refs[i]
		v, perr := ParseValue(text)
		if ref.Error != nil {
			if perr == nil {
				t.Errorf("%q: want error %q, got none", text, ref.Error.Message)
				continue
			}
			if perr.Message != ref.Error.Message || perr.Offset != ref.Error.Offset || perr.Line != ref.Error.Line || perr.Column != ref.Error.Column {
				t.Errorf("%q: want error %+v, got %+v", text, *ref.Error, *perr)
			}
			continue
		}
		if perr != nil {
			t.Errorf("%q: unexpected error %v", text, perr)
			continue
		}
		got, _ := json.Marshal(v)
		for _, d := range treediff.Compare(decode(t, ref.AST), decode(t, got)).Diffs {
			t.Errorf("%q: %s", text, d)
		}
		generated := []string{Generate(v)}
		Walk(v, func(n Node) bool {
			if n.Type() == "Function" {
				generated = append(generated, Generate(n))
			}
			return true
		}, nil)
		if strings.Join(generated, "\n") != strings.Join(ref.Generated, "\n") {
			t.Errorf("%q: generate gives %q, want %q", text, generated, ref.Generated)
		}
	}
}

// testdata/at-rule-preludes-generated.json holds CSSTree's generate() of
// each node of the at-rule preludes of testdata/samples/at-rule-preludes.css
// (dump-csstree.js --preludes).
func TestGenerate_matches_CSSTree_for_the_nodes_of_at_rule_preludes(t *testing.T) {
	src, err := os.ReadFile("testdata/samples/at-rule-preludes.css")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("testdata/at-rule-preludes-generated.json")
	if err != nil {
		t.Fatal(err)
	}
	type generated struct {
		Type      string `json:"type"`
		Offset    *int   `json:"offset"`
		Generated string `json:"generated"`
	}
	var want []generated
	if err := json.Unmarshal(data, &want); err != nil {
		t.Fatal(err)
	}
	sheet, _ := Parse(string(src), Options{})
	var got []generated
	Walk(sheet, func(n Node) bool {
		a, ok := n.(*Atrule)
		if !ok || a.Prelude == nil {
			return true
		}
		Walk(a.Prelude, func(n Node) bool {
			g := generated{Type: n.Type(), Generated: Generate(n)}
			if loc := n.GetLoc(); loc != nil {
				g.Offset = &loc.Start.Offset
			}
			got = append(got, g)
			return true
		}, nil)
		return true
	}, nil)
	if len(got) != len(want) {
		t.Fatalf("%d nodes, want %d", len(got), len(want))
	}
	for i := range want {
		if jsonString(got[i]) != jsonString(want[i]) {
			t.Errorf("node %d: got %s, want %s", i, jsonString(got[i]), jsonString(want[i]))
		}
	}
}

func jsonString(v any) string {
	data, _ := json.Marshal(v)
	return string(data)
}

func TestDeclarationProperties(t *testing.T) {
	sheet, _ := Parse(".a { color: var(--slds-x, 1px) !important; --y: z }", Options{})
	rule := sheet.Children[0].(*Rule)
	decl := rule.Block.Children[0].(*Declaration)
	for _, tc := range []struct {
		name string
		want any
	}{
		{"property", "color"},
		{"important", true},
	} {
		got, ok := decl.Prop(tc.name)
		if !ok || got != tc.want {
			t.Errorf("Prop(%q) = %v, %v; want %v", tc.name, got, ok, tc.want)
		}
	}
	if _, ok := decl.Prop("type"); ok {
		t.Error("Prop(type) should not be available")
	}
	value := decl.Value.(*Value)
	fn := value.Children[0].(*Function)
	if fn.Name != "var" || len(fn.Children) != 3 {
		t.Fatalf("unexpected var(): %+v", fn)
	}
	if raw := fn.Children[2].(*Raw); raw.Value != " 1px" {
		t.Errorf("fallback Raw = %q", raw.Value)
	}
	custom := rule.Block.Children[1].(*Declaration)
	if raw, ok := custom.Value.(*Raw); !ok || raw.Value != " z " {
		t.Errorf("custom property value = %#v", custom.Value)
	}
	if loc := decl.GetLoc(); loc.Start.Offset != 5 || loc.Start.Column != 6 || loc.End.Offset != 41 {
		t.Errorf("declaration loc = %+v", loc)
	}
}

func TestEachChildFollowsTheVisitorKeys(t *testing.T) {
	sheet, _ := Parse("@media x and (min-width: 1px) { .a:not(.b) > .c { top: calc(1px + 2px) } }", Options{})
	var types []string
	Walk(sheet, func(n Node) bool {
		if _, ok := VisitorKeys[n.Type()]; !ok {
			t.Errorf("no visitor keys for %s", n.Type())
		}
		types = append(types, n.Type())
		return n.Type() != "Function"
	}, nil)
	want := "StyleSheet Atrule AtrulePrelude MediaQueryList MediaQuery Condition Feature Dimension Block Rule SelectorList Selector ClassSelector PseudoClassSelector SelectorList Selector ClassSelector Combinator ClassSelector Block Declaration Value Function"
	if got := strings.Join(types, " "); got != want {
		t.Errorf("walk order\n got %s\nwant %s", got, want)
	}
}

func TestDescendantCombinatorsHaveNoLocation(t *testing.T) {
	sheet, _ := Parse(".a .b {}", Options{})
	sel := sheet.Children[0].(*Rule).Prelude.(*SelectorList).Children[0].(*Selector)
	comb := sel.Children[1].(*Combinator)
	if comb.Name != " " || comb.GetLoc() != nil {
		t.Errorf("combinator = %+v", comb)
	}
	data, _ := json.Marshal(comb)
	if string(data) != `{"type":"Combinator","loc":null,"name":" "}` {
		t.Errorf("JSON = %s", data)
	}
}

func TestComments(t *testing.T) {
	_, comments := Parse("/* @sldsValidatorIgnore */\n.a { color: red /* x */ }\n/* open", Options{})
	var values []string
	for _, c := range comments {
		values = append(values, c.Value)
	}
	if got := strings.Join(values, "|"); got != " @sldsValidatorIgnore | x | open" {
		t.Errorf("comments = %q", got)
	}
	if loc := comments[1].GetLoc(); loc.Start.Line != 2 || loc.Start.Column != 17 {
		t.Errorf("comment loc = %+v", loc)
	}
}

func TestPositionsAreUTF16(t *testing.T) {
	sheet, _ := Parse(".😀 { color: red }", Options{})
	decl := sheet.Children[0].(*Rule).Block.Children[0].(*Declaration)
	if loc := decl.GetLoc(); loc.Start.Offset != 6 || loc.Start.Column != 7 {
		t.Errorf("loc = %+v", loc)
	}
}
