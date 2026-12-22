//go:build !race

package yamlguard

import (
	"math/rand/v2"
	"testing"
)

// What is held here is what reading a document costs, on texts of hundreds of
// kilobytes and on thousands of made-up ones. The race build leaves these tests
// out: it allocates more by itself, so that the bounds would be the detector's,
// and it slows down each of the millions of accesses. It has nothing to find in
// them either, a read being one goroutine. The passes without the detector run
// them on every change.

// The same of documents in the styles that people and programs write.
func TestAFilledInDocumentIsTheDocument(t *testing.T) {
	found := map[what]int{}
	for seed := range uint64(6000) {
		d := &document{Rand: rand.New(rand.NewPCG(seed, 21))}
		d.block(1+d.IntN(6), 0)
		text := d.b.String()
		if got, want := asFilled(text), asGiven(text); got != want {
			t.Fatalf("seed %d\n%s\nis    %s\nwas   %s", seed, text, got, want)
		}
		for _, m := range weighed(text).missing {
			found[m.what]++
		}
	}
	if found[aNull] < 1000 || found[anEnd] < 1000 {
		t.Fatalf("little was filled in, so little was compared: %v", found)
	}
}

// And of text nobody would write.
func TestAnyTextFilledInIsTheText(t *testing.T) {
	parsed, found := 0, map[what]int{}
	for seed := range uint64(60_000) {
		text := anyText(rand.New(rand.NewPCG(seed, 13)))
		how, read := unlike(text)
		if how != "" {
			t.Errorf("seed %d: %s", seed, how)
		}
		if !read {
			continue
		}
		parsed++
		for _, m := range weighed(text).missing {
			found[m.what]++
		}
	}
	if parsed < 5000 || found[aNull] < 500 || found[aColon] < 100 || found[aDefault] < 100 || found[anEnd] < 100 {
		t.Fatalf("%d texts parsed and %v filled in, so little was compared", parsed, found)
	}
}

// The same of what nobody thought of. Some shapes nest a level each time they
// are written, which is what those are refused for.
func TestWhatAnyTextLeavesToTheParserIsCounted(t *testing.T) {
	parsed := 0
	for seed := range uint64(60_000) {
		times := func(n int) string { return anyRepeated(rand.New(rand.NewPCG(seed, 17)), n) }
		few, fewLeft, read := moved(times(5))
		if !read {
			continue
		}
		more, moreLeft, read := moved(times(11))
		if !read {
			continue
		}
		parsed++
		if more-moreLeft <= few-fewLeft {
			continue
		}
		if _, err := ParseWithAliases([]byte(times(MaxNesting+maxLeft)), unbounded); err == nil {
			t.Errorf("seed %d: %q: made %d with %d counted, and %d with %d further on", seed, times(5), few, fewLeft, more, moreLeft)
		}
	}
	if parsed < 5000 {
		t.Fatalf("only %d texts parsed, so little was compared", parsed)
	}
}
