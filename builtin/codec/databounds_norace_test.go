//go:build !race

package codec

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// What is held here is what a conversion costs, on texts of hundreds of
// kilobytes. The race build leaves these tests out: it allocates more by itself,
// so that the bounds would be the detector's, and it slows down each of the
// millions of accesses. It has nothing to find in them either, a conversion being
// one goroutine. The passes without the detector run them on every change.

// **A small value costs what a small value should, whatever it would be once
// converted.** codec.data is a free read: any agent that shares the server may
// call it, and what one call allocates is the whole server's. A hundred
// kilobytes that named a long string ten thousand times took four gigabytes to
// be refused, since the text was measured once all of it was written.
func TestASmallValueIsRefusedForLittle(t *testing.T) {
	long := strings.Repeat("x", 50<<10)
	for name, c := range map[string]struct {
		value, from, to string
		code            string
	}{
		"a long string named again":     {"a: &a " + long + "\nb: " + listOf(4000, "*a"), "yaml", "json", "codec.data.toobig"},
		"named again, to yaml":          {"a: &a " + long + "\nb: " + listOf(4000, "*a"), "yaml", "yaml", "codec.data.toobig"},
		"named again, to ndjson":        {"a: &a " + long + "\nb: " + listOf(4000, "*a"), "yaml", "ndjson", "codec.data.toobig"},
		"named again, in a row":         {"- &a " + long + "\n---\n" + listOf(4000, "*a"), "yaml", "csv", "codec.data.toobig"},
		"a formula named in a row":      {"- &a =" + long + "\n---\n" + listOf(4000, "*a"), "yaml", "csv", "codec.data.toobig"},
		"named again, in a cell":        {"- a\n---\n- &a " + long + "\n- " + listOf(4000, "*a"), "yaml", "csv", "codec.data.toobig"},
		"a long key named again":        {"a: &a {" + long + ": 1}\nb: " + listOf(4000, "*a"), "yaml", "json", "codec.data.toobig"},
		"objects of unlike keys":        {unlikeObjects(6000), "json", "csv", "codec.data.toobig"},
		"unlike keys, to tsv":           {unlikeObjects(6000), "json", "tsv", "codec.data.toobig"},
		"values under deep indentation": {strings.Repeat("[", 990) + listOf(40_000, "1") + strings.Repeat("]", 990), "json", "json", "codec.data.toobig"},
		"deep indentation, to yaml":     {strings.Repeat("[", 990) + listOf(40_000, "1") + strings.Repeat("]", 990), "json", "yaml", "codec.data.toobig"},
		"brackets, as yaml":             {strings.Repeat("[", 20_000), "yaml", "json", "codec.data.invalid"},
		"brackets, as json":             {strings.Repeat("[", 20_000), "json", "json", "codec.data.invalid"},
		"brackets, told apart":          {strings.Repeat("[", 20_000), "auto", "json", "codec.data.invalid"},
		"dashes, told apart":            {strings.Repeat("- ", 20_000), "auto", "json", "codec.data.invalid"},
		"aliases of aliases":            {aliasStairs(1500), "yaml", "json", "codec.data.invalid"},
		"merges of merges":              {mergeBomb(9), "yaml", "json", "codec.data.toobig"},
		"a base merged into thousands":  {base(1000, "k%d") + strings.Repeat("- <<: *a\n", 2500), "yaml", "json", "codec.data.toobig"},
		"long keys merged into rows":    {base(16, longName+"%x") + strings.Repeat("- <<: *a\n", 20_000), "yaml", "csv", "codec.data.toobig"},
		"long keys merged over again":   {base(16, longName+"%x") + "- <<: " + listOf(20_000, "*a"), "yaml", "json", "codec.data.toobig"},
		"long keys merged into cells": {base(16, longName+"%x") + "- &b\n  <<: " + listOf(200, "*a") + "\n---\n- [1]\n- " + listOf(20, "[*b]"),
			"yaml", "csv", "codec.data.toobig"},
		"a long key named by aliases": {"- &a " + longName + "\n" + strings.Repeat("- {*a : 1}\n", 20_000), "yaml", "csv", "codec.data.toobig"},
	} {
		t.Run(name, func(t *testing.T) {
			var err error
			got := allocated(func() { _, err = convert(t, c.value, map[string]any{"from": c.from, "to": c.to}) })
			if dataCode(err) != c.code {
				t.Errorf("answered %v, want %s", err, c.code)
			}
			// Reading YAML is hundreds of bytes for a character. What these are
			// once converted is from two hundred megabytes to a terabyte, and
			// no more than the most that is written is ever held of it.
			if limit := uint64(maxData + 16<<20 + 800*len(c.value)); got > limit {
				t.Errorf("allocated %d MiB for %d KiB, want under %d", got>>20, len(c.value)>>10, limit>>20)
			}
		})
	}
}

// Every time a key is looked up counts against the one limit, wherever that is.
// In each of these what goes with one of the places alone would pass.
func TestEveryLookupOfAKeyIsCounted(t *testing.T) {
	kilobyte := strings.Repeat("k", 1000) + "%d"
	other := strings.Replace(base(1000, kilobyte), "&a", "&b", 1)
	for name, value := range map[string]string{
		// Found among those merged, given its place, and given its column.
		"a base merged into rows": base(1000, kilobyte) + strings.Repeat("- <<: *a\n", 105),
		"rows of one and another": base(1000, kilobyte) + other + strings.Repeat("- *a\n- *b\n", 150),
		"a base merged into cells": strings.Replace(base(1000, kilobyte), "- ", "- - ", 1) +
			strings.Replace(strings.Repeat("  - <<: "+listOf(160, "*a")+"\n", 2), " ", "-", 1),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := convert(t, value, map[string]any{"from": "yaml", "to": "csv"})
			if dataCode(err) != "codec.data.toobig" || !strings.Contains(err.Error(), "more than 1.0 GiB") {
				t.Errorf("answered %v", err)
			}
		})
	}
}

// A path is asked of each item for no more than reading the items cost: one that
// merges a long base is asked for the one key and not written out, and a long key is
// not compared with more than the limit on keys, however few bytes hold the items.
func TestAPathIsFollowedForLittle(t *testing.T) {
	ask := func(value, path string) (body string, cost uint64, err error) {
		cost = allocated(func() { body, err = convert(t, value, map[string]any{"from": "yaml", "to": "text", "pick": path}) })
		return body, cost, err
	}
	rows := base(1000, "k%d") + strings.Repeat("- <<: *a\n  own: 1\n", 1950)
	if body, cost, err := ask(rows, "[*].k999"); err != nil || strings.Count(body, "999\n") != 1951 || cost > 64<<20 {
		t.Errorf("a key of 1951 rows: %d bytes, %v, for %d MiB", len(body), err, cost>>20)
	}
	lists := func(n int) string { return "a: &a " + listOf(1000, "{}") + "\nb: " + listOf(n, "*a") + "\n" }
	kilobyte := strings.Repeat("k", 1000)
	if _, cost, err := ask(lists(1900), "b[*][*]."+kilobyte); dataCode(err) != "codec.data.toobig" || !strings.Contains(err.Error(), "more than 1.0 GiB") || cost > 64<<20 {
		t.Errorf("a long key of 1,900,000 mappings: %v, for %d MiB", err, cost>>20)
	}
	if _, _, err := ask(lists(900), "b[*][*]."+kilobyte); dataCode(err) != "codec.data.nopath" {
		t.Errorf("a long key of 900,000 mappings: %v", err)
	}
}

// A base that thousands of entries merge is held once: what they come to is
// written, up to what is taken of it, and is not worked out in memory first.
func TestAMergedBaseIsNotCopied(t *testing.T) {
	doc := base(1000, "k%d") + strings.Repeat("- <<: *a\n  own: 1\n", 1950)
	ask := func(limit int) (body string, cost uint64, err error) {
		cost = allocated(func() {
			var out view.View
			out, err = runData(context.Background(), plugin.NewRequest(map[string]any{"value": doc, "from": "yaml", "to": "json", "compact": true},
				false, false).WithResultLimit(limit))
			if text, ok := out.(view.Text); ok {
				body = text.Body
			}
		})
		return body, cost, err
	}
	if _, cost, err := ask(4 << 20); dataCode(err) != "core.result.toolarge" || cost > 64<<20 {
		t.Errorf("past the limit: %v, for %d MiB", err, cost>>20)
	}
	if cost := allocated(func() { _, _, _ = readData(context.Background(), doc, "yaml", maxYAMLTokens) }); cost > 64<<20 {
		t.Errorf("read for %d MiB, with nothing written", cost>>20)
	}
	body, cost, err := ask(0)
	if err != nil || strings.Count(body, `"k999":999`) != 1951 || strings.Count(body, `"own":1`) != 1950 {
		t.Fatalf("answered %d bytes, %v", len(body), err)
	}
	if limit := uint64(64<<20 + 10*len(body)); cost > limit {
		t.Errorf("allocated %d MiB for an answer of %d", cost>>20, len(body)>>20)
	}
}

// An export writes a field with no value as a key alone, in every record it has,
// and a table of settings is a page of keys: ordinary files, of any length.
func TestAnExportWithBlankFieldsConverts(t *testing.T) {
	table := func(rows, fields, blanks int) string {
		var b strings.Builder
		for i := range rows {
			for j := range fields {
				b.WriteString(map[bool]string{true: "- ", false: "  "}[j == 0])
				if j > 0 && j <= blanks {
					fmt.Fprintf(&b, "field%d:\n", j)
				} else {
					fmt.Fprintf(&b, "field%d: %d\n", j, i)
				}
			}
		}
		return b.String()
	}
	for name, c := range map[string]struct {
		doc          string
		keys, blanks int
	}{
		"two of eight":    {table(20_000, 8, 2), 160_000, 40_000},
		"six of fourteen": {table(12_000, 14, 6), 168_000, 72_000},
		"a flat table":    {strings.TrimPrefix(distinct(40_000, "key%d: 1\n"), "\n"), 40_000, 0},
		"a list of none":  {strings.Repeat("-\n", 40_000), 0, 40_000},
	} {
		t.Run(name, func(t *testing.T) {
			var out string
			var err error
			cost := allocated(func() { out, err = convert(t, c.doc, map[string]any{"from": "yaml", "compact": true}) })
			if err != nil {
				t.Fatal(err)
			}
			if keys, blanks := strings.Count(out, `":`), strings.Count(out, "null"); keys != c.keys || blanks != c.blanks {
				t.Errorf("%d keys and %d nulls, want %d and %d", keys, blanks, c.keys, c.blanks)
			}
			if limit := uint64(64<<20 + 10_000*(c.keys+c.blanks)); cost > limit {
				t.Errorf("allocated %d MiB for %d KiB", cost>>20, len(c.doc)>>10)
			}
		})
	}
}

// Columns with a sentence for a name are looked up for the first row and no
// other: a survey of thousands is no more to read than its cells are.
func TestATableOfLongNamesConverts(t *testing.T) {
	const columns, rows = 100, 15_000
	names := make([]string, columns)
	for i := range names {
		names[i] = fmt.Sprintf("%d %s", i, strings.Repeat("how was it, in your own words ", 30))
	}
	doc := strings.Join(names, ",") + "\n" + strings.Repeat(strings.Repeat("1,", columns-1)+"1\n", rows)
	doc = strings.ReplaceAll(doc, "it, in", "it in")
	out, err := convert(t, doc, map[string]any{"from": "csv", "to": "tsv"})
	if err != nil || strings.Count(out, "\n") != rows+1 {
		t.Fatalf("%d bytes, %v", len(out), err)
	}
}

// A refusal repeats the beginning of a name and not all of it, in every format.
func TestARefusalIsNotAsLongAsTheNameItIsAbout(t *testing.T) {
	name := strings.Repeat("n", 1<<20)
	for of, c := range map[string]struct{ value, from, says string }{
		"json, twice":          {`{"` + name + `":1,"` + name + `":2}`, "json", "nnn… is given twice"},
		"json, twice, further": {`{"` + name + `":{"` + name + `":1,"` + name + `":2}}`, "json", "nnn… is given twice"},
		"yaml, twice":          {name + ": 1\n" + name + ": 2\n", "yaml", "already defined"},
		"yaml, twice by alias": {"- &a " + name + "\n- {*a : 1, " + name + ": 2}\n", "yaml", "nnn… is given twice"},
		"csv, twice":           {name + "," + name + "\n1,2\n", "csv", "nnn… is given twice"},
		"an alias of nothing":  {"a: *" + name + "\n", "yaml", "nnn… names an anchor"},
		"an alias of itself":   {"a: &" + name + " [*" + name + "]\n", "yaml", "nnn… is inside the value"},
		"a tag of another":     {"a: !!bool " + name + "\n", "yaml", "to boolean"},
	} {
		t.Run(of, func(t *testing.T) {
			_, err := convert(t, c.value, map[string]any{"from": c.from})
			if dataCode(err) == "" || !strings.Contains(err.Error(), c.says) || len(err.Error()) > 500 {
				t.Errorf("answered %.600v, want %s", err, c.says)
			}
		})
	}
}

// A path was kept as text at every value, so that a duplicate could be named: as
// many copies of the longest key as there are values under it.
func TestValuesUnderALongKeyCostNoMoreThanOthers(t *testing.T) {
	doc := `{"` + strings.Repeat("k", 100<<10) + `":` + listOf(50_000, "1") + `}`
	var err error
	got := allocated(func() { _, err = convert(t, doc, map[string]any{"compact": true}) })
	if err != nil {
		t.Fatal(err)
	}
	if got > 100<<20 {
		t.Errorf("allocated %d MiB for %d KiB", got>>20, len(doc)>>10)
	}
}

// A call from an agent is bounded by what its server answers with, which is less
// than what a person may convert, and is told so as every other call is.
func TestDataStopsAtTheAnswerItsSurfaceTakes(t *testing.T) {
	value := "a: &a " + strings.Repeat("x", 10<<10) + "\nb: " + listOf(200, "*a")
	ask := func(limit int) (view.View, error) {
		return runData(context.Background(), plugin.NewRequest(map[string]any{"value": value, "from": "yaml", "to": "json"}, false, false).
			WithSurface(plugin.SurfaceMCP).WithResultLimit(limit))
	}
	if _, err := ask(1 << 20); dataCode(err) != "core.result.toolarge" || !strings.Contains(err.Error(), "1.0 MiB") {
		t.Errorf("past the limit: %v", err)
	}
	_, err := runData(context.Background(), plugin.NewRequest(map[string]any{
		"value": listOf(300_000, "1"), "from": "yaml", "to": "json"}, false, false).WithResultLimit(4<<20))
	if dataCode(err) != "codec.data.toobig" || !strings.Contains(err.Error(), "500000 words and marks") {
		t.Errorf("a value no agent writes: %v", err)
	}
	if out, err := ask(4 << 20); err != nil || len(out.(view.Text).Body) < 1<<20 {
		t.Errorf("under the limit: %v", err)
	}
}

// Every refusal says what the limit is and what to do about it.
func TestEachBoundIsNamedWithWhatToDo(t *testing.T) {
	for name, c := range map[string]struct {
		value    string
		in       map[string]any
		says     string
		hint     string
		wantCode string
	}{
		"too many": {"[" + listOf(1_000_000, "1") + "," + listOf(1_000_000, "1") + "]", map[string]any{"from": "json"},
			"2000000 values", "in parts", "codec.data.toobig"},
		"cells": {unlikeObjects(1500), map[string]any{"from": "json", "to": "csv"},
			"1500 rows of 1500 columns, and 2000000 cells is the most", "fewer objects", "codec.data.toobig"},
		"size": {"a: &a " + strings.Repeat("x", 70<<10) + "\nb: " + listOf(1000, "*a"), map[string]any{"from": "yaml"},
			"64.0 MiB", "in parts", "codec.data.toobig"},
		"words": {listOf(2_000_001, "1"), map[string]any{"from": "yaml"},
			"4000000 words and marks", "as JSON", "codec.data.toobig"},
		"long keys": {base(16, longName+"%x") + strings.Repeat("- <<: *a\n", 2000), map[string]any{"from": "yaml", "to": "csv"},
			"more than 1.0 GiB", "shorten the keys", "codec.data.toobig"},
		"nesting": {strings.Repeat("[", 1001) + strings.Repeat("]", 1001), map[string]any{"from": "json"},
			"more than 1000 deep", "flatten", "codec.data.invalid"},
		"nesting in yaml": {strings.Repeat("- ", 1001) + "1", map[string]any{"from": "yaml"},
			"more than 1000 deep", "", "codec.data.invalid"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := convert(t, c.value, c.in)
			var verr *view.Error
			if !errors.As(err, &verr) || verr.Code != c.wantCode {
				t.Fatalf("answered %v", err)
			}
			if !strings.Contains(verr.Message, c.says) || !strings.Contains(verr.Hint, c.hint) {
				t.Errorf("says %q, hint %q", verr.Message, verr.Hint)
			}
		})
	}
}
