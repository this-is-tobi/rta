//go:build !race

// One goroutine cuts values of megabytes here: the race detector finds nothing in that,
// and takes many times as long to say so.

package tui

import (
	"strings"
	"testing"
)

// A value can be as long as whoever filled it in made it, and a title is a line.
func TestATitleHoldsTheStartOfALongValue(t *testing.T) {
	long := strings.Repeat("é", 1<<20)
	many := make([]string, 1<<18)
	for i := range many {
		many[i] = "22"
	}
	for name, values := range map[string]map[string]any{
		"a value": {"host": long}, "a list": {"ports": many}, "one element": {"ports": []string{long}},
	} {
		got := askedFor(probed, values)
		if len(got) > 2*longestSaid || !strings.HasSuffix(got, "…") || strings.ContainsRune(got, '�') {
			t.Errorf("%s: a title of %d bytes that ends in %q", name, len(got), got[max(len(got)-12, 0):])
		}
	}
	// Whatever is past the part that is said, the whole of it is looked at for a credential.
	hidden := strings.Repeat("a", 2*longestSaid) + " PASSWORD=" + "notreal"
	if got := askedFor(probed, map[string]any{"host": hidden}); got != "" {
		t.Errorf("a value with a credential past what is said of it is drawn as %q", got)
	}
}
