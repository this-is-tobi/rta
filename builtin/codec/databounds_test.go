package codec

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"testing"
)

// allocated is how many bytes f allocated, garbage included: what it cost, and
// the same on every run where a peak or a clock is not.
func allocated(f func()) uint64 {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

func listOf(n int, item string) string {
	return "[" + strings.TrimSuffix(strings.Repeat(item+",", n), ",") + "]"
}

func unlikeObjects(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, `,{"k%d":1}`, i)
	}
	return "[" + b.String()[1:] + "]"
}

// mergeBomb merges ten of the last mapping into each: 10^n entries, all with
// the one key.
func mergeBomb(n int) string {
	var b strings.Builder
	b.WriteString("a0: &a0 {x: 1}\n")
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "a%d: &a%d {<<: %s}\n", i, i, listOf(10, fmt.Sprintf("*a%d", i-1)))
	}
	return b.String()
}

// aliasStairs nests each value in the next: as deep as it has lines, with no
// line that nests anything.
func aliasStairs(n int) string {
	var b strings.Builder
	b.WriteString("- &a0 1\n")
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "- &a%d [*a%d]\n", i, i-1)
	}
	return b.String()
}

// longName is the most of a key, for keys that are alike to their last letter.
var longName = strings.Repeat("k", 60<<10)

// base is an entry of n keys, for others to merge.
func base(n int, key string) string {
	var b strings.Builder
	b.WriteString("- &a {")
	for i := range n {
		fmt.Fprintf(&b, key+": %d, ", i, i)
	}
	return b.String() + "}\n"
}

// Keys that begin alike are read to their last letter by each comparison, so one
// of any length is found by its hash and not among the others.
func TestALongKeyIsIndexed(t *testing.T) {
	short, long := &ordered{}, &ordered{}
	short.set("a", nil)
	long.set("a", nil)
	long.set(strings.Repeat("k", longKey+1), nil)
	if short.index != nil || long.index == nil || long.find("a") != 0 || long.find("b") != -1 {
		t.Errorf("indexed: a short one %v, a long one %v", short.index != nil, long.index != nil)
	}
}

// What a mapping was put together in serves the next one, but not one far
// smaller: emptying it costs what it held.
func TestWhatHeldALargeMappingDoesNotServeSmallOnes(t *testing.T) {
	merging := func(n int) *ordered {
		from := &ordered{}
		for i := range n {
			from.set(fmt.Sprint(i), nil)
		}
		return &ordered{merges: []merge{{from: from}}}
	}
	s := &sink{ctx: context.Background(), looked: newLookups()}
	for i, n := range []int{1000, 900, 10} {
		keys, _, scratch := s.entries(merging(n))
		if len(keys) != n || s.err != nil {
			t.Fatalf("%d entries of %d, %v", len(keys), n, s.err)
		}
		s.done(scratch)
		if want := []int{1, 1, 0}[i]; len(s.spare) != want {
			t.Errorf("after %d entries %d are kept, want %d", n, len(s.spare), want)
		}
	}
}

func distinct(n int, entry string) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, entry, i)
	}
	return b.String()
}

// The nesting limit is one, however it is written: a document at it converts to
// every format and back, and one level more does not.
func TestDataNestsAsDeepInEveryFormat(t *testing.T) {
	for name, c := range map[string]struct {
		from   string
		nested func(n int) string
	}{
		"json lists":   {"json", func(n int) string { return strings.Repeat("[", n) + "1" + strings.Repeat("]", n) }},
		"json objects": {"json", func(n int) string { return strings.Repeat(`{"a":`, n) + "1" + strings.Repeat("}", n) }},
		"yaml":         {"yaml", func(n int) string { return strings.Repeat("- ", n) + "1" }},
		"yaml aliases": {"yaml", func(n int) string {
			return "x: &x " + strings.Repeat("[", n/2) + "1" + strings.Repeat("]", n/2) + "\ny: " +
				strings.Repeat("[", n-n/2-1) + "*x" + strings.Repeat("]", n-n/2-1)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			for _, to := range []string{"json", "yaml", "ndjson"} {
				out, err := convert(t, c.nested(maxDataDepth), map[string]any{"from": c.from, "to": to})
				if err != nil {
					t.Fatalf("%d deep, to %s: %v", maxDataDepth, to, err)
				}
				if to == "ndjson" {
					continue
				}
				back, err := convert(t, out, map[string]any{"from": to, "compact": true})
				direct, _ := convert(t, c.nested(maxDataDepth), map[string]any{"from": c.from, "compact": true})
				if err != nil || back != direct {
					t.Errorf("%d deep, to %s and back: %v", maxDataDepth, to, err)
				}
			}
			if _, err := convert(t, c.nested(maxDataDepth+1), map[string]any{"from": c.from}); dataCode(err) != "codec.data.invalid" {
				t.Errorf("one more: %v", err)
			}
		})
	}
}

// countedContext is cancelled once it has been asked a number of times, so that a
// test can stop a conversion in the middle of what it does.
type countedContext struct {
	context.Context
	left int
}

func (c *countedContext) Err() error {
	if c.left--; c.left < 0 {
		return context.Canceled
	}
	return nil
}

// A cancelled call stops where it is: in the reading and in the writing of every
// format.
func TestACancelledConversionStops(t *testing.T) {
	const values = 20_000
	list := listOf(values, "1")
	rows := listOf(values, `{"a":1}`)
	for name, c := range map[string]struct {
		value, from, to, path string
	}{
		"json":          {list, "json", "json", ""},
		"yaml":          {list, "yaml", "yaml", ""},
		"ndjson":        {strings.Repeat("1\n", values), "ndjson", "ndjson", ""},
		"csv":           {"a\n" + strings.Repeat("1\n", values), "csv", "csv", ""},
		"objects":       {rows, "json", "tsv", ""},
		"yaml mappings": {rows, "yaml", "json", ""},
		"a path":        {rows, "json", "text", "[*].a"},
	} {
		t.Run(name, func(t *testing.T) {
			run := func(ctx context.Context) error {
				_, err := runData(ctx, req(map[string]any{"value": c.value, "from": c.from, "to": c.to, "pick": c.path}))
				return err
			}
			whole := &countedContext{Context: context.Background(), left: 1 << 40}
			if err := run(whole); err != nil {
				t.Fatal(err)
			}
			asked := 1<<40 - whole.left
			if asked < 2*values {
				t.Fatalf("asked %d times over reading and writing %d values", asked, values)
			}
			for _, after := range []int{0, 10, asked / 4, asked / 2, asked - 10} {
				ctx := &countedContext{Context: context.Background(), left: after}
				if err := run(ctx); dataCode(err) != "codec.data.cancelled" {
					t.Errorf("cancelled after %d of %d: %v", after, asked, err)
				}
				if over := -ctx.left; over > 3 {
					t.Errorf("cancelled after %d, and asked %d times more", after, over)
				}
			}
		})
	}
}

// And neither the path nor the text it is written as goes on by itself.
func TestACancelledPathStops(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	o := &ordered{}
	o.set("a", "b")
	if _, _, err := (looking{ctx: ctx, looked: newLookups()}).Get(o, "a"); dataCode(err) != "codec.data.cancelled" {
		t.Errorf("a key was looked up: %v", err)
	}
	if _, err := render(ctx, maxData, nil, newLookups(), func(s *sink) error { return writeText(s, []any{"a"}) }); dataCode(err) != "codec.data.cancelled" {
		t.Errorf("a list was written: %v", err)
	}
}

// An alias is the value its name was last given, and one with no end is refused
// rather than read as a null.
func TestDataReadsAliases(t *testing.T) {
	for value, want := range map[string]string{
		"a: &x 1\nb: *x\nc: &x 2\nd: *x\n":                  `{"a":1,"b":1,"c":2,"d":2}`,
		"a: &x 1\nb: &y [*x]\nc: &x 2\nd: *y\n":             `{"a":1,"b":[1],"c":2,"d":[1]}`,
		"a: &x {k: [1, 2]}\nb: [*x, *x]\n":                  `{"a":{"k":[1,2]},"b":[{"k":[1,2]},{"k":[1,2]}]}`,
		"a: &x k\n*x : 1\n":                                 `{"a":"k","k":1}`,
		"a: !!str &x 1\nb: *x\n":                            `{"a":"1","b":"1"}`,
		"a: &x !!str 1\nb: *x\n":                            `{"a":"1","b":"1"}`,
		"a: &x\nb: *x\n":                                    `{"a":null,"b":null}`,
		"a: !mine [1]\nb: !mine x\nc: !!map {d: 3}\n":       `{"a":[1],"b":"x","c":{"d":3}}`,
		"1: a\ntrue: b\n~: c\n0x10: d\n":                    `{"1":"a","true":"b","null":"c","16":"d"}`,
		"a: |\n  x\n  y\nb: >-\n  x\n  y\n":                 `{"a":"x\ny\n","b":"x y"}`,
		"c: 0x1F\nd: 1.5e3\ne: -0.5\n":                      `{"c":31,"d":1.5e3,"e":-0.5}`,
		"a: 1\n---\n---\n# nothing\n---\nb: 2\n---\nnull\n": `[{"a":1},{"b":2},null]`,
		"%YAML 1.2\n---\na: 1\n":                            `{"a":1}`,
		"a: &x 1\n---\nb: *x\n":                             `[{"a":1},{"b":1}]`,
		"# nothing\n":                                       `null`,
	} {
		got, err := convert(t, value, map[string]any{"from": "yaml", "compact": true})
		if err != nil || strings.TrimSpace(got) != want {
			t.Errorf("%q = %s, %v\nwant %s", value, got, err, want)
		}
	}
	for value, says := range map[string]string{
		"a: &x [*x]\n":                      "no end",
		"a: 1\nb: *x\n":                     "line 2: the alias *x",
		"a: &x [1]\n*x : 1\n":               "line 2: a list is used as a key",
		"a: &x {b: 1}\n*x : 1\n":            "line 2: a mapping is used as a key",
		"c:\n  a: &x b\n  *x : 1\n  b: 2\n": "c.b is given twice",
	} {
		_, err := convert(t, value, map[string]any{"from": "yaml"})
		if dataCode(err) == "" || !strings.Contains(err.Error(), says) {
			t.Errorf("%q: %v, want %q", value, err, says)
		}
	}
}

// What a merge key gives a mapping, the mapping's own key overrides: a base and
// what differs from it is what merge keys are for, and it was refused as a key
// given twice.
func TestDataMergeKeys(t *testing.T) {
	for value, want := range map[string]string{
		"b: &b {x: 1, y: 2}\nc:\n  <<: *b\n  y: 3\n  z: 4\n":      `{"b":{"x":1,"y":2},"c":{"x":1,"y":3,"z":4}}`,
		"b: &b {x: 1, y: 2}\nc:\n  y: 3\n  <<: *b\n":              `{"b":{"x":1,"y":2},"c":{"y":3,"x":1}}`,
		"b: &b {x: 1}\nd: &d {x: 2, w: 5}\nc:\n  <<: [*b, *d]\n":  `{"b":{"x":1},"d":{"x":2,"w":5},"c":{"x":1,"w":5}}`,
		"b: &b {x: 1}\nd: &d {<<: *b, y: 2}\nc: {<<: *d, z: 3}\n": `{"b":{"x":1},"d":{"x":1,"y":2},"c":{"x":1,"y":2,"z":3}}`,
		"c:\n  <<: {x: 1}\n  x: 2\n":                              `{"c":{"x":2}}`,
	} {
		got, err := convert(t, value, map[string]any{"from": "yaml", "compact": true})
		if err != nil || got != want {
			t.Errorf("%q = %s, %v\nwant %s", value, got, err, want)
		}
	}
	if _, err := convert(t, "a:\n  <<: 1\n", map[string]any{"from": "yaml"}); dataCode(err) != "codec.data.invalid" ||
		!strings.Contains(err.Error(), "a.<<") || !strings.Contains(err.Error(), "number") {
		t.Errorf("a merge key of a number: %v", err)
	}
}

// YAML's three numbers that are no decimal were written `+Inf` and `NaN`, which YAML reads
// back as text: a limit of infinity became a word.
func TestDataKeepsTheNumbersOnlyYAMLHas(t *testing.T) {
	const value = "a: .inf\nb: -.inf\nc: .nan\nd: [.INF, \".inf\"]\n.inf: e\n"
	const want = "a: .inf\nb: -.inf\nc: .nan\nd:\n  - .inf\n  - \".inf\"\n\".inf\": e\n"
	got, err := convert(t, value, map[string]any{"from": "yaml", "to": "yaml"})
	if err != nil || got != want {
		t.Errorf("YAML to YAML is %q (%v)\nwant %q", got, err, want)
	}
	if again, err := convert(t, got, map[string]any{"from": "yaml", "to": "yaml"}); err != nil || again != want {
		t.Errorf("read again it is %q (%v)", again, err)
	}
	// A cell is text whatever it holds, and one that spells a number is no formula.
	if got, err := convert(t, "- {a: -.inf, b: .nan}\n", map[string]any{"from": "yaml", "to": "csv"}); err != nil || got != "a,b\n-.inf,.nan\n" {
		t.Errorf("as CSV it is %q (%v)", got, err)
	}
	for _, to := range []string{"json", "ndjson"} {
		_, err := convert(t, "a: [1, -.inf]\n", map[string]any{"from": "yaml", "to": to})
		if dataCode(err) != "codec.data.number" || !strings.Contains(err.Error(), "-.inf") {
			t.Errorf("to %s: %v, want it said that JSON has no such number", to, err)
		}
	}
	if _, err := convert(t, "- a: [.nan]\n", map[string]any{"from": "yaml", "to": "csv"}); dataCode(err) != "codec.data.number" {
		t.Errorf("a list in a cell, which is JSON: %v, want it refused", err)
	}
}
