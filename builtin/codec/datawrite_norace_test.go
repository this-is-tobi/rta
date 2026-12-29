//go:build !race

package codec

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"strconv"
	"strings"
	"testing"
)

// These write texts of megabytes, and thousands of made-up ones. The race build
// leaves them out: it slows down each of the millions of accesses, and has nothing
// to find in them, a conversion being one goroutine. The passes without the
// detector run them on every change.

// What merge keys give a mapping is written as if it had been copied into it,
// however many there are, wherever they stand and whatever those merge.
func TestMergesAreWrittenAsIfCopied(t *testing.T) {
	merged := 0
	for seed := range uint64(3000) {
		r := rand.New(rand.NewPCG(seed, 17))
		var all []*ordered
		for i := range 6 {
			o := &ordered{}
			for j := range r.IntN(12) {
				if i > 0 && r.IntN(3) == 0 {
					if from := all[r.IntN(i)]; !from.empty() {
						o.merges = append(o.merges, merge{at: len(o.keys), from: from})
						merged++
					}
				}
				o.set(fmt.Sprintf("k%d", r.IntN(20)), json.Number(fmt.Sprint(100*i+j)))
			}
			all = append(all, o)
		}
		rows, want := []any{}, []any{}
		for _, o := range all {
			whole := copied(o)
			rows, want = append(rows, o), append(want, whole)
			// And a path finds in it what is written of it.
			for j := range 20 {
				key := fmt.Sprintf("k%d", j)
				got, has, err := looking{ctx: t.Context(), looked: newLookups()}.Get(o, key)
				if at := whole.find(key); err != nil || has != (at >= 0) || has && got != whole.vals[at] {
					t.Fatalf("seed %d: %s is %v, %v, %v, and is not what is written", seed, key, got, has, err)
				}
			}
		}
		for _, to := range dataFormats {
			if got, want := write(t, rows, to), write(t, want, to); got != want {
				t.Fatalf("seed %d, to %s:\n%s\nwant\n%s", seed, to, got, want)
			}
		}
	}
	if merged < 3000 {
		t.Fatalf("only %d merges, so little was compared", merged)
	}
}

// A long text is written twice, the first time to be measured: both have to
// agree, or what comes back is cut or is not what was measured.
func TestALongTextIsWhole(t *testing.T) {
	const items = 80_000
	for _, to := range []string{"json", "ndjson", "yaml", "csv", "tsv"} {
		t.Run(to, func(t *testing.T) {
			var b strings.Builder
			for i := range items {
				fmt.Fprintf(&b, `{"id":%d,"of":[%d]}`+"\n", i, i)
			}
			out, err := convert(t, b.String(), map[string]any{"from": "ndjson", "to": to})
			if err != nil {
				t.Fatal(err)
			}
			if len(out) <= firstKept {
				t.Fatalf("%d bytes, which one pass writes", len(out))
			}
			back, err := convert(t, out, map[string]any{"from": to, "to": "json"})
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Count(back, `"id"`); got != items || !strings.Contains(back, strconv.Itoa(items-1)) {
				t.Errorf("%d of %d items", got, items)
			}
		})
	}
}
