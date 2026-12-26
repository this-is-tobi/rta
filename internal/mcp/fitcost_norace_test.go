//go:build !race

// The race detector makes these encodings some fifteen times as long, and has
// nothing to find in them: one goroutine cuts one page.

package mcp

import (
	"strconv"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The cut an answer gets is a matter of what fits, and how it is found is not.
// Measuring a value alone rather than the page around it, and each part of a
// page once rather than at every step, has to land on the very cut that
// encoding the whole page for every question finds, byte for byte: that one is
// below as the oracle, and every fixture is cut both ways.
//
// Under budgets smaller than a result's, so the oracle, which is what was too
// slow, stays a fraction of a second; the code is the same at any budget.
func TestACutIsTheSameCutHoweverCheaplyItIsFound(t *testing.T) {
	narrow := narrowingFor(plugin.Capability{})
	for _, limit := range []int{4 << 10, 9 << 10} {
		for _, tc := range costFixtures(limit) {
			t.Run(strconv.Itoa(limit)+"/"+tc.name, func(t *testing.T) {
				v := cleanedView(tc.v)
				if size(v) <= limit {
					if tc.name != fitsFixture {
						t.Fatalf("the fixture fits in %d bytes, so it tests no cut", limit)
					}
					return
				}
				got, ok := shrink(v, size(v), limit, narrow)
				want, wantOK := probedShrink(v, limit, narrow)
				if ok != wantOK {
					t.Fatalf("cut %t, the whole-page probing cut %t", ok, wantOK)
				}
				if !ok {
					return
				}
				gotText, wantText := encodedText(t, got), encodedText(t, want)
				if len(gotText) > limit {
					t.Errorf("the cut weighs %d, over the %d there is", len(gotText), limit)
				}
				if gotText != wantText {
					t.Errorf("sent %d bytes, the whole-page probing sent %d, and they part at byte %d",
						len(gotText), len(wantText), firstDifference(gotText, wantText))
				}
			})
		}
	}
}

func encodedText(t *testing.T, v view.View) string {
	t.Helper()
	raw, err := encoded(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func firstDifference(a, b string) int {
	for i := range min(len(a), len(b)) {
		if a[i] != b[i] {
			return i
		}
	}
	return min(len(a), len(b))
}

// probedShrink is the cut as it is found with no thought for what that costs:
// every question about a candidate answered by encoding the whole page.
func probedShrink(v view.View, limit int, narrow narrowing) (view.View, bool) {
	switch t := v.(type) {
	case view.Table:
		return shrinkTable(t, limit, narrow)
	case view.Text:
		return shrinkText(t, limit)
	case view.KeyValue:
		with := func(page view.KeyValue, most int) view.KeyValue {
			o := page
			o.Pairs = append([]view.Pair(nil), page.Pairs...)
			for i, p := range page.Pairs {
				o.Pairs[i].Value = capped(p.Value, most)
			}
			return o
		}
		page := t
		if size(with(page, 0)) > limit {
			k := largest(len(t.Pairs), func(k int) bool {
				return size(with(firstPairs(t, k, narrow), shortestCut)) <= limit
			})
			if k == 0 {
				return nil, false
			}
			page = firstPairs(t, k, narrow)
		}
		most := largest(limit, func(most int) bool { return size(with(page, most)) <= limit })
		out := with(page, most)
		for i, p := range page.Pairs {
			was := out.Pairs[i].Value
			if out.Pairs[i].Value = capped(p.Value, most+1); size(out) > limit {
				out.Pairs[i].Value = was
			}
		}
		return out, true
	case view.Sections:
		stuck := map[int]bool{}
		for {
			items := append([]view.Section(nil), t.Items...)
			share := largest(limit, func(share int) bool {
				weighs := size(t)
				for i, it := range t.Items {
					if !stuck[i] {
						weighs -= max(size(it.View)-share, 0)
					}
				}
				return weighs <= limit
			})
			before := len(stuck)
			for i, it := range t.Items {
				if stuck[i] || size(it.View) <= share {
					continue
				}
				cut, ok := probedShrink(it.View, share, narrow)
				if !ok {
					stuck[i] = true
					break
				}
				items[i].View = cut
			}
			if out := (view.Sections{Items: items}); len(stuck) == before {
				return out, size(out) <= limit
			}
		}
	}
	return nil, false
}

const fitsFixture = "a page that fits"

type costFixture struct {
	name string
	v    view.View
}

// costFixtures are answers over a budget of limit bytes in every shape that is
// cut, with what makes measuring one part apart from the rest hard: values
// that need escaping, characters of several bytes, lines to cut at, a number
// beside the pairs, keys that alone are over the budget, and a section nothing
// can cut.
func costFixtures(limit int) []costFixture {
	// A generator of its own rather than math/rand, so the fixtures are the
	// same text on every Go release.
	state := uint64(0x9e3779b97f4a7c15)
	next := func(n int) int {
		state ^= state << 13
		state ^= state >> 7
		state ^= state << 17
		return int(state % uint64(n))
	}
	alphabet := []string{"a", "b", "z", " ", "\n", "é", "日本", "😀", `"`, `\`, "<", "&", "\t", "x", "\x01", "\u2028", "\xff"}
	text := func(n int) string {
		var b strings.Builder
		for b.Len() < n {
			b.WriteString(alphabet[next(len(alphabet))])
		}
		return b.String()
	}
	pairs := func(n, longest int) view.KeyValue {
		kv := view.KeyValue{Pairs: []view.Pair{{Key: "status", Value: "200 OK"}}, Numbers: map[string]float64{"pairs": float64(n)}}
		for i := range n {
			kv.Pairs = append(kv.Pairs, view.Pair{Key: "field_" + strconv.Itoa(i), Value: text(next(longest))})
		}
		return kv
	}
	masked := func(kv view.KeyValue) view.View {
		for i := 0; i < len(kv.Pairs); i += 3 {
			kv.Redacted = append(kv.Redacted, kv.Pairs[i].Key)
		}
		return view.Redact(kv)
	}
	return []costFixture{
		{name: fitsFixture, v: pairs(8, limit/20)},
		{name: "one large value", v: view.KeyValue{Pairs: []view.Pair{{Key: "status", Value: "200 OK"}, {Key: "body", Value: text(limit * 4)}}}},
		{name: "many large values", v: pairs(24, limit*3/20)},
		{name: "many values of every size", v: pairs(60, limit/13)},
		{name: "values of one length a little over", v: fieldsPage(limit/125, 100)},
		{name: "more fields than there is room for", v: fieldsPage(limit/40, 18)},
		{name: "more fields than there is room for, with long values", v: fieldsPage(limit/40, 300)},
		{name: "more fields than there is room for, some masked", v: masked(fieldsPage(limit/40, 30))},
		{name: "keys over the budget", v: view.KeyValue{Pairs: []view.Pair{
			{Key: strings.Repeat("k", limit*5/8), Value: text(limit / 90)},
			{Key: strings.Repeat("q", limit*5/8), Value: text(limit / 115)},
		}}},
		{name: "a sections page", v: view.Sections{Items: []view.Section{
			{ID: "summary", Title: "summary", View: pairs(4, limit/400+1)},
			{ID: "rows", Title: "rows", View: bigTable(limit / 55)},
			{ID: "values", Title: "values", View: pairs(12, limit/9)},
			{ID: "body", Title: "body", View: view.Text{Body: text(limit / 2)}},
		}}},
		{name: "a sections page of two lists over the budget each", v: view.Sections{Items: []view.Section{
			{ID: "left", Title: "left", View: bigTable(limit / 30)},
			{ID: "note", Title: "note", View: view.Text{Body: "two lists"}},
			{ID: "right", Title: "right", View: bigTable(limit / 20)},
		}}},
		{name: "a sections page with a part that cannot be cut", v: view.Sections{Items: []view.Section{
			{ID: "tree", Title: "tree", View: view.Tree{Roots: []view.Node{{Label: text(limit * 3 / 8)}}}},
			{ID: "values", Title: "values", View: pairs(10, limit/4)},
		}}},
		{name: "a sections page with parts there is no room for any of", v: view.Sections{Items: []view.Section{
			{ID: "rows", Title: "rows", View: bigTable(limit / 30)},
			{ID: "one", Title: "one", View: view.KeyValue{Pairs: []view.Pair{{Key: strings.Repeat("k", limit*3/8), Value: "a"}}}},
			{ID: "two", Title: "two", View: view.KeyValue{Pairs: []view.Pair{{Key: strings.Repeat("q", limit*2/8), Value: "b"}}}},
			{ID: "values", Title: "values", View: pairs(10, limit/4)},
		}}},
	}
}

// What sending an answer costs, at the budget a result is held to: one that
// fits, which is most of them, and the shapes whose cut is searched for.
func BenchmarkFittingAnAnswer(b *testing.B) {
	for _, tc := range costFixtures(maxResultBytes) {
		b.Run(tc.name, func(b *testing.B) {
			for b.Loop() {
				if _, err := viewResult(tc.v); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
