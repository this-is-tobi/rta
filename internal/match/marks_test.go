package match

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

// marked is text with what the result marks of it in brackets.
func marked(r Result, text string) string {
	var b strings.Builder
	at := 0
	for _, m := range r.Marks(text) {
		b.WriteString(text[at:m.Start] + "[" + text[m.Start:m.End] + "]")
		at = m.End
	}
	return b.String() + text[at:]
}

// resultOf is how query finds the item, as a caller asks: Find, and Nearest where
// that has no answer.
func resultOf(t *testing.T, query string, it Item) Result {
	t.Helper()
	for _, ask := range []func(string, []Item) []Result{Find, Nearest} {
		if got := ask(query, []Item{it}); len(got) == 1 {
			return got[0]
		}
	}
	t.Fatalf("%q does not find %s", query, it.ID)
	return Result{}
}

// A result says which characters found it, so that a list can show why an entry is
// in it. They are the matcher's own answer: the start of a word where that is what
// counted, the inside of one only where nothing better did, and nothing where a
// keyword did it.
func TestAResultMarksTheCharactersThatFoundIt(t *testing.T) {
	password := Item{ID: "gen.password", Summary: "Generate a password, random", Keywords: []string{"secret"}, Title: "Password"}
	for _, tc := range []struct {
		name, query string
		item        Item
		id, summary string
	}{
		{"the start of a word, in the ID and in the prose", "pass", password, "gen.[pass]word", "Generate a [pass]word, random"},
		{"a whole word", "gen", password, "[gen].password", "[Gen]erate a password, random"},
		{"each word of the query", "gen random", password, "[gen].password", "[Gen]erate a password, [random]"},
		{"a query typed as an ID", "gen.pass", password, "[gen].[pass]word", "[Gen]erate a [pass]word, random"},
		{"a query in capitals", "PASS", password, "gen.[pass]word", "Generate a [pass]word, random"},
		{"a query with the characters of a glob or an expression", "^gen.*(pass)?$", password, "[gen].[pass]word", "[Gen]erate a [pass]word, random"},
		{"a keyword, which is in neither", "secret", password, "gen.password", "Generate a password, random"},
		{"a word inside others, when a better place found it", "port", Item{ID: "net.port", Summary: "Exports a port"}, "net.[port]", "Exports a [port]"},
		{"a word inside others, when nothing better did", "ports", Item{ID: "kv.env", Summary: "Print values as shell exports"}, "kv.env", "Print values as shell ex[ports]"},
		{"every time inside one word", "hotel", Item{ID: "x.y", Summary: "one xhotelhotels"}, "x.y", "one x[hotelhotel]s"},
		{"the singular of a plural", "ports", Item{ID: "net.port", Summary: "Scan a host"}, "net.[port]", "Scan a host"},
		{"a part of a hyphenated segment", "update", Item{ID: "pkg.self-update", Summary: "Itself"}, "pkg.self-[update]", "Itself"},
		{"a word with a letter too many", "cpuu", Item{ID: "sys.cpu", Summary: "Show CPU model"}, "sys.[cpu]", "Show [CPU] model"},
		{"a word with two letters the wrong way round", "reovke", Item{ID: "grant.revoke", Summary: "Take it back"}, "grant.[re]vo[ke]", "Take it back"},
		{"a word with a wrong letter", "cett", Item{ID: "cert.pem", Summary: "Print it"}, "[ce]r[t].pem", "Print it"},
		{"only the word of two that finds something", "disk space", Item{ID: "sys.disk", Summary: "Show usage"}, "sys.[disk]", "Show usage"},
	} {
		r := resultOf(t, tc.query, tc.item)
		if got := marked(r, tc.item.ID); got != tc.id {
			t.Errorf("%s: %q marks the ID %s, want %s", tc.name, tc.query, got, tc.id)
		}
		if got := marked(r, tc.item.Summary); got != tc.summary {
			t.Errorf("%s: %q marks the summary %q, want %q", tc.name, tc.query, got, tc.summary)
		}
	}
}

// The marks are bytes of the text that is drawn, and lower case is not always as long
// as what it is the lower case of: the Kelvin sign is three bytes and its k is one.
func TestMarksAreOfTheTextAsItIsWritten(t *testing.T) {
	for _, tc := range []struct{ query, text, want string }{
		{"kel", "300 \u212aelvin", "300 [\u212ael]vin"},
		{"été", "Tout l'ÉTÉ", "Tout l'[ÉTÉ]"},
		{"日本", "東京 日本語 text", "東京 [日本]語 text"},
		{"text", "a\xffb \xfe text", "a\xffb \xfe [text]"},
		{"b", "a\xffb", "a\xff[b]"},
	} {
		r := resultOf(t, tc.query, Item{ID: "x.y", Summary: tc.text})
		if got := marked(r, tc.text); got != tc.want {
			t.Errorf("%q marks %q, want %q", tc.query, got, tc.want)
		}
	}
}

// What is marked and what is ranked are one answer: an item found by its ID, its title
// or its summary has a mark in one of them, one found by its keywords alone has none,
// and what is marked is in order, apart, and whole characters of the text.
func TestMarksAndTheRankingAreOneAnswer(t *testing.T) {
	queries := []string{"kv", "e", "port", "ports", "hosts list", "cpuu", "usage", "sho", "todo", "note a", "ssl", "stored", "LIST", "s", "update"}
	for _, it := range catalogue {
		for _, query := range queries {
			named := Item{ID: it.ID, Summary: it.Summary, Title: it.Title}
			for _, r := range append(Find(query, []Item{it}), Nearest(query, []Item{it})...) {
				marks := 0
				for _, text := range []string{it.ID, it.Title, it.Summary} {
					end := -1
					for _, m := range r.Marks(text) {
						if m.Start <= end || m.End <= m.Start || !utf8.ValidString(text[m.Start:m.End]) {
							t.Errorf("%q marks %v of %q", query, r.Marks(text), text)
						}
						end = m.End
						marks++
					}
				}
				inText := len(Find(query, []Item{named})) > 0 || len(Nearest(query, []Item{named})) > 0
				if marks > 0 && !inText {
					t.Errorf("%q marks %s, which only its keywords answer to", query, it.ID)
				}
				if marks == 0 && inText && len(Find(query, []Item{{ID: "x", Keywords: it.Keywords}})) == 0 {
					t.Errorf("%q finds %s and marks nothing of it", query, it.ID)
				}
			}
		}
	}
	if got := (Result{}).Marks("anything"); got != nil {
		t.Errorf("a result nothing found marks %v", got)
	}
	if got := resultOf(t, "kv", catalogue[3]).Marks(""); got != nil {
		t.Errorf("no text has marks: %v", got)
	}
}

// The words a text is marked by are the words it is ranked by.
func TestTheWordsThatAreMarkedAreTheWordsThatAreRanked(t *testing.T) {
	for _, s := range []string{"", "net.hosts-list 3x", "ÉTÉ l'été", "İstanbul \u212a", "a\xffb\xfe", "日本語 text", "_a_b", "—…·"} {
		var got []string
		for _, w := range wordsIn(s) {
			got = append(got, w.word)
		}
		if want := Words(s); !slices.Equal(got, want) {
			t.Errorf("%q is marked by %q and ranked by %q", s, got, want)
		}
	}
}
