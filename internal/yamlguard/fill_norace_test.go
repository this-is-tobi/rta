//go:build !race

package yamlguard

import (
	"math/rand/v2"
	"regexp"
	"strings"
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
	found, own := map[what]int{}, 0
	for seed := range uint64(6000) {
		text := aDocument(seed, false, false)
		n := weighed(text)
		if n.own() {
			own++
			continue
		}
		if got, want := asFilled(text), asGiven(text); got != want {
			t.Fatalf("seed %d\n%s\nis    %s\nwas   %s", seed, text, got, want)
		}
		for _, m := range n.missing {
			found[m.what]++
		}
	}
	if found[aNull] < 1000 || found[anEnd] < 1000 || own < 200 {
		t.Fatalf("little was filled in, so little was compared: %v, and %d as the parser would not", found, own)
	}
}

func aDocument(seed uint64, tags, said bool) string {
	d := &document{Rand: rand.New(rand.NewPCG(seed, 21)), tags: tags, said: said}
	d.block(1+d.IntN(6), 0)
	return d.b.String()
}

// **A value left out is a null, wherever it was left out.** A document with its
// blanks is the one that says null in each place.
func TestABlankIsTheNullItStandsFor(t *testing.T) {
	where := regexp.MustCompile(` \d+:\d+`)
	blank := 0
	for seed := range uint64(6000) {
		text, said := aDocument(seed, true, false), aDocument(seed, true, true)
		if text == said || strings.TrimSpace(text) == "" {
			continue
		}
		blank++
		got, want := where.ReplaceAllString(asFilled(text), ""), where.ReplaceAllString(asFilled(said), "")
		refused := strings.HasPrefix(got, "refused") && strings.HasPrefix(want, "refused")
		if got != want && !refused {
			t.Fatalf("seed %d\n%s\nis    %s\nand with every null written\n      %s", seed, text, got, want)
		}
	}
	if blank < 2000 {
		t.Fatalf("only %d documents had a blank", blank)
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
