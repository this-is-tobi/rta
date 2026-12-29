//go:build !race

package http

import (
	"encoding/json"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/datapath"
)

// Both the path and the answer may be of somebody who wants the reading of them to be dear.
func TestWhatPickingFromAHostileAnswerCosts(t *testing.T) {
	filled := func(open, item, end string) string {
		n := (maxPicked - len(open) - len(end)) / (len(item) + 1)
		return open + strings.Repeat(item+",", n-1) + item + end
	}
	deepest := strings.Repeat("[*]", datapath.MaxLen/3)
	for name, c := range map[string]struct{ doc, pick string }{
		"all of it below every step": {filled(strings.Repeat("[", 400), "0", strings.Repeat("]", 400)), deepest},
		"a million empty lists":      {filled("[", "[]", "]"), "[*]"},
		"a key in each of many":      {filled(`{"a":[`, `{"b":1}`, `]}`), "a[*].b"},
		"a great many keys":          {filled("{", `"":0`, "}"), "x"},
	} {
		path, err := datapath.Parse(c.pick)
		if err != nil {
			t.Fatal(err)
		}
		raw := json.RawMessage(c.doc)
		if !json.Valid(raw) || len(raw) < maxPicked*9/10 {
			t.Fatalf("%s is no answer: %d bytes", name, len(raw))
		}
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		at := time.Now()
		_, _ = path.Find(sentJSON{}, raw)
		took := time.Since(at)
		runtime.ReadMemStats(&after)
		spent := (after.TotalAlloc - before.TotalAlloc) >> 20
		t.Logf("%s: %s, %d MiB", name, took, spent)
		if took > 20*time.Second || spent > 400 {
			t.Errorf("%s took %s and %d MiB", name, took, spent)
		}
	}
}
