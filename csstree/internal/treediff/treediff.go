// Package treediff compares the JSON of a csstree parse with reference JSON
// written by csstree/testdata/dump-csstree.js.
package treediff

import (
	"encoding/json"
	"fmt"
	"sort"
)

// Result lists the differences of a comparison.
type Result struct {
	Diffs []string
}

// Compare compares two JSON values decoded into any.
func Compare(want, got any) Result {
	d := &differ{}
	d.compare("", want, got)
	return Result{Diffs: d.diffs}
}

type differ struct {
	diffs []string
}

func (d *differ) compare(path string, want, got any) {
	switch w := want.(type) {
	case map[string]any:
		g, ok := got.(map[string]any)
		if !ok {
			d.diffs = append(d.diffs, fmt.Sprintf("%s: want object, got %s", path, short(got)))
			return
		}
		keys := map[string]bool{}
		for k := range w {
			keys[k] = true
		}
		for k := range g {
			keys[k] = true
		}
		sorted := make([]string, 0, len(keys))
		for k := range keys {
			sorted = append(sorted, k)
		}
		sort.Strings(sorted)
		for _, k := range sorted {
			wv, wok := w[k]
			gv, gok := g[k]
			switch {
			case !wok:
				d.diffs = append(d.diffs, fmt.Sprintf("%s.%s: unexpected %s", path, k, short(gv)))
			case !gok:
				d.diffs = append(d.diffs, fmt.Sprintf("%s.%s: missing %s", path, k, short(wv)))
			default:
				d.compare(path+"."+k, wv, gv)
			}
		}
	case []any:
		g, ok := got.([]any)
		if !ok {
			d.diffs = append(d.diffs, fmt.Sprintf("%s: want array, got %s", path, short(got)))
			return
		}
		if len(w) != len(g) {
			d.diffs = append(d.diffs, fmt.Sprintf("%s: want %d elements, got %d", path, len(w), len(g)))
		}
		for i := 0; i < len(w) && i < len(g); i++ {
			d.compare(fmt.Sprintf("%s[%d]", path, i), w[i], g[i])
		}
	default:
		if fmt.Sprint(want) != fmt.Sprint(got) || (want == nil) != (got == nil) {
			d.diffs = append(d.diffs, fmt.Sprintf("%s: want %s, got %s", path, short(want), short(got)))
		}
	}
}

func short(v any) string {
	b, _ := json.Marshal(v)
	s := string(b)
	if len(s) > 160 {
		s = s[:160] + "..."
	}
	return s
}
