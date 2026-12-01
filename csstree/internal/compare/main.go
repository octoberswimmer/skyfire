// Command compare parses CSS files with package csstree and compares the
// result with reference JSON written by csstree/testdata/dump-csstree.js.
//
// Usage:
//
//	go run ./csstree/internal/compare -ref DIR [-root DIR] [-list FILE] [-n N] file...
//
// For each file, the reference is read from DIR/<path relative to root>.json.
// The Go output, {"ast": ..., "comments": [...]}, is compared with the
// reference as JSON values (property order and string escapes aside). For a
// file that differs, the tool prints the first differing JSON paths; a
// summary counts the files by result.
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/octoberswimmer/skyfire/csstree"
	"github.com/octoberswimmer/skyfire/csstree/internal/treediff"
)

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

// compareValues compares csstree.ParseValue and csstree.Generate with
// CSSTree's value-context parses and generate() output.
func compareValues(valuesFile, refFile string, maxDiffs int) {
	var values []string
	var refs []valueReference
	for file, v := range map[string]any{valuesFile: &values, refFile: &refs} {
		data, err := os.ReadFile(file)
		if err == nil {
			err = json.Unmarshal(data, v)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
	}
	counts := map[string]int{}
	shown := 0
	report := func(kind, text, detail string) {
		counts[kind]++
		if shown < maxDiffs*10 {
			shown++
			fmt.Printf("%s %q: %s\n", kind, text, detail)
		}
	}
	for i, text := range values {
		ref := refs[i]
		v, perr := csstree.ParseValue(text)
		switch {
		case ref.Error != nil && perr == nil:
			report("error expected", text, ref.Error.Message)
		case ref.Error != nil:
			if perr.Message != ref.Error.Message || perr.Offset != ref.Error.Offset || perr.Line != ref.Error.Line || perr.Column != ref.Error.Column {
				report("error differs", text, fmt.Sprintf("want %+v, got %+v", *ref.Error, *perr))
			} else {
				counts["same error"]++
			}
		case perr != nil:
			report("unexpected error", text, perr.Error())
		default:
			var want, got any
			_ = json.Unmarshal(ref.AST, &want)
			data, _ := json.Marshal(v)
			_ = json.Unmarshal(data, &got)
			d := treediff.Compare(want, got)
			generated := []string{csstree.Generate(v)}
			csstree.Walk(v, func(n csstree.Node) bool {
				if n.Type() == "Function" {
					generated = append(generated, csstree.Generate(n))
				}
				return true
			}, nil)
			switch {
			case len(d.Diffs) > 0:
				report("tree differs", text, d.Diffs[0])
			case strings.Join(generated, "\n") != strings.Join(ref.Generated, "\n"):
				report("generate differs", text, fmt.Sprintf("want %q, got %q", ref.Generated, generated))
			default:
				counts["identical"]++
			}
		}
	}
	var keys []string
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Printf("%s: %d\n", k, counts[k])
	}
}

func main() {
	refDir := flag.String("ref", "", "directory of reference JSON files")
	root := flag.String("root", ".", "directory that file paths are relative to")
	list := flag.String("list", "", "file with one input path per line")
	maxDiffs := flag.Int("n", 3, "differences to print per file")
	values := flag.String("values", "", "JSON array of values to parse in the value context (with -values-ref)")
	valuesRef := flag.String("values-ref", "", "output of dump-csstree.js --values for -values")
	flag.Parse()

	if *values != "" {
		compareValues(*values, *valuesRef, *maxDiffs)
		return
	}

	files := flag.Args()
	if *list != "" {
		f, err := os.Open(*list)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		scanner := bufio.NewScanner(f)
		for scanner.Scan() {
			if line := strings.TrimSpace(scanner.Text()); line != "" {
				files = append(files, line)
			}
		}
		f.Close()
	}

	counts := map[string]int{}
	for _, file := range files {
		abs, _ := filepath.Abs(filepath.Join(*root, file))
		if filepath.IsAbs(file) {
			abs = file
		}
		absRoot, _ := filepath.Abs(*root)
		rel, err := filepath.Rel(absRoot, abs)
		if err != nil {
			rel = file
		}
		data, err := os.ReadFile(filepath.Join(*refDir, rel+".json"))
		if err != nil {
			counts["no reference"]++
			continue
		}
		var want any
		if err := json.Unmarshal(data, &want); err != nil {
			counts["bad reference"]++
			continue
		}
		src, err := os.ReadFile(abs)
		if err != nil {
			counts["unreadable"]++
			continue
		}
		text := strings.TrimPrefix(string(src), "\uFEFF")
		sheet, comments := csstree.Parse(text, csstree.Options{})
		gotJSON, err := json.Marshal(map[string]any{"ast": sheet, "comments": comments})
		if err != nil {
			counts["marshal error"]++
			fmt.Println(rel, err)
			continue
		}
		var got any
		_ = json.Unmarshal(gotJSON, &got)
		d := treediff.Compare(want, got)
		if len(d.Diffs) == 0 {
			counts["identical"]++
			continue
		}
		counts["different"]++
		fmt.Printf("%s: %d differences\n", rel, len(d.Diffs))
		for i, diff := range d.Diffs {
			if i >= *maxDiffs {
				break
			}
			fmt.Println("    " + diff)
		}
	}
	var keys []string
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Printf("%s: %d\n", k, counts[k])
	}
}
