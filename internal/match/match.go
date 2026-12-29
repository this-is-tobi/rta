// Package match is the one rule for "which of these did the person mean by
// those words": the TUI's search box, `rta explain`'s did-you-mean and the
// hint an unknown command gets all ask it, so a word finds the same thing
// wherever it is typed.
//
// It exists because each of them had its own, and they disagreed. The TUI
// matched a query as a substring of the ID or the summary, so `ports` found
// kv.env first (its summary says "exports") and the capability that scans
// ports below it, while `todo`, `ssl`, `secret` and `disk space` found nothing
// at all; `rta explain` scored shared dotted segments and happened to suggest
// sys.disk for `disk space`; and the unknown-command error did not look at the
// catalogue.
//
// The rule is words, not letters. A query is split into words on anything that
// is not a letter or a digit, so `net.hosts`, `net-hosts` and `net hosts` are
// the same query, and a word has to start a word of the ID, a keyword or the
// summary to count in full. Every word of a query has to find something (Find),
// and a query that finds nothing as a whole can still be answered with the
// nearest things (Nearest). An ID's own segments outrank prose: `ps` is the
// leaf of sys.ps and a word in no summary at all, and it should win either way.
// A word found only in the middle of another (`ports` in "exports") still
// counts, last, because somebody typing a fragment of a name means it: one of a
// few letters does not (shortWord).
package match

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/this-is-tobi/rta/internal/near"
)

// Item is one thing a query can find.
type Item struct {
	// ID is a dotted name — sys.ps, or grant.revoke for a command. Its
	// segments weigh the most, the last one a little more than the rest, since
	// a leaf is what a person means to type.
	ID string
	// Summary is the sentence that says what it is for.
	Summary string
	// Keywords are words that name it without being in either: `todo` for a
	// note, `ssl` for a certificate, `freeze` for a lock.
	Keywords []string
	// Title is what a person calls it: `System` for sys.overview. A name, so a
	// word of it counts for more than one of the summary or of the keywords,
	// and for less than one of the ID's own segments: an ID typed whole still
	// comes first, and a title is its author's to choose where an ID's
	// namespace is nobody else's.
	Title string
}

// Result is one item a query found: where it is in the slice that was asked
// about, and how well it was found. Higher is better.
type Result struct {
	Index int
	Score int
	// Words is how many words of the query found it. Nearest lists what any one of
	// them does, and a caller that names a few of its answers and not a page asks for
	// those the most words found.
	Words int
	// found is how each word of the query was found, which is what Marks reads.
	found []found
}

// Where a word was found, best first. The gaps are wide enough that a word at
// a better place always beats any number of weaker ones: a query is a few words
// and these are summed.
const (
	leafExact     = 100 // the whole last segment of the ID
	segmentExact  = 90  // the whole of an earlier segment
	titleExact    = 88  // a word of the title
	partExact     = 80  // the whole of a hyphen-separated part of a segment
	keywordExact  = 85  // a keyword
	segmentPrefix = 70  // the start of a segment
	partPrefix    = 60  // the start of a hyphen-separated part
	titlePrefix   = 58  // the start of a word of the title
	keywordPrefix = 55  // the start of a keyword
	summaryExact  = 50  // a word of the summary
	summaryPrefix = 40  // the start of a word of the summary
	withinID      = 20  // inside a segment, after its first letter
	withinText    = 10  // inside a keyword or a word of the summary
	typedMore     = 45  // an item's word that the query only extends: `cpuu`, `ports`
	typo          = 45  // an item's word one or two letters from the query's
)

// Whole is the least that Find scores a single word found as a whole: the last
// segment of an ID, an earlier one, or a keyword. A caller that has to say "the
// word is this thing's name" rather than "this thing mentions the word" — the
// unknown-command hint, which names a command, never one whose summary happens
// to contain what was typed — asks for at least this.
const Whole = keywordExact

// Likely is the least that Nearest scores a single word for an item worth
// offering a person who typed it: a start of a segment, a whole word of the
// summary, a word one typo away. A word found only inside another, or only as
// the start of a summary word, scores below it.
const Likely = typo + 30

// idPrefixBonus is what a query that is literally the start of the ID earns on
// top: `net.hosts.l` is not a bag of words, it is a place in the tree.
const idPrefixBonus = 50

// penalty is what a word found only after its trailing s was dropped loses, so
// `notes` finds note and `ports` finds port, a little below finding what was
// typed.
const penalty = 10

// shortWord is the longest word that is no hit where it only sits inside a longer
// one: `tar` is in "start" and "restart", `cat` in every "certificate", and neither
// has anything to do with it, so whoever typed one was shown a page of them. The
// start of a word is not inside it: a name is found from its first letters on.
const shortWord = 4

// Words splits s into the lower-cased words a query or an ID is made of.
func Words(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

// Find is the items that every word of query finds, best first. Equal scores
// keep the order they were given in, so a caller's own ordering (the registry's)
// is the tie-break. An empty query finds nothing.
func Find(query string, items []Item) []Result {
	words := Words(query)
	if len(words) == 0 {
		return nil
	}
	prefix := normalised(query)
	var out []Result
	for i, it := range items {
		if score, by, ok := scoreAll(words, it); ok {
			out = append(out, Result{Index: i, Score: score + bonus(prefix, it), Words: len(by), found: by})
		}
	}
	return ranked(out)
}

// Nearest is for a query that Find answered with nothing: the items that at
// least one word of it finds, or comes within a typo of, with the ones that
// find more of the words first. It is what turns `rta explain sys.cpuu` into
// sys.cpu and `disk space` into sys.disk.
//
// It is a list to look through, so it leans to showing: `cett` finds cert. A caller
// that asks a person whether they meant one of them asks Meant.
func Nearest(query string, items []Item) []Result { return nearest(query, items, anySlip) }

// Meant is Nearest for a question, "did you mean cert?", which is a wrong answer
// given with confidence where the word is one of its own: a short word with another
// letter in it is not taken for a slip (near.AnotherWord).
func Meant(query string, items []Item) []Result { return nearest(query, items, plainSlip) }

// Offer is where in items the ones are that somebody who typed query, which is the ID of
// none, is asked whether they meant: at most limit, the likeliest first.
//
// The name one slip away, where there is one, and otherwise what the words find. Neither is
// enough. A word with a letter wrong in it finds nothing, so `agent.session.lixt` was left
// with the two words that were spelled right, which every capability of a session has; and
// letters say nothing of a name that went, where the third of a long one that may differ
// made `kube.deployment.list` a misspelt `kube.event.list`.
func Offer(query string, items []Item, limit int) []int {
	if at := oneSlipAway(query, items); len(at) > 0 {
		return at[:min(limit, len(at))]
	}
	var at []int
	found := Meant(query, items)
	for _, r := range found {
		// Only what is worth offering: below the floor is a word found inside
		// another (`ports` in the summary of kv.env, which says "exports"), and a
		// list that ends in one teaches that the first line is a guess too. So does
		// one that ends in what fewer of the words found: `kv.gte` is kv.get, and
		// kv.copy is there for the half that was spelled right.
		if r.Score < Likely || r.Words < found[0].Words || len(at) == limit {
			break
		}
		at = append(at, r.Index)
	}
	return at
}

// oneSlipAway is where the items are whose ID is query with one letter added, dropped,
// changed or swapped.
func oneSlipAway(query string, items []Item) []int {
	typed := strings.ToLower(query)
	var at []int
	for i, it := range items {
		id := strings.ToLower(it.ID)
		// One slip changes a length by one at most, and the distance is the product of
		// the two.
		if d := len(id) - len(typed); d < -utf8.UTFMax || d > utf8.UTFMax || near.Distance(typed, id) > 1 {
			continue
		}
		at = append(at, i)
	}
	return at
}

func nearest(query string, items []Item, slips slip) []Result {
	words := Words(query)
	if len(words) == 0 {
		return nil
	}
	prefix := normalised(query)
	var out []Result
	for i, it := range items {
		parts, tokens := it.tokens()
		total := 0
		var by []found
		for _, w := range words {
			s, how := wordScore(w, parts, tokens, slips)
			if s == 0 {
				continue
			}
			total += s
			by = append(by, how)
		}
		if len(by) == 0 {
			continue
		}
		// Words found count for more than their scores say: an item that two of
		// three words find is a better answer than one that one of them finds well.
		out = append(out, Result{Index: i, Score: total + len(by)*30 + bonus(prefix, it), Words: len(by), found: by})
	}
	return ranked(out)
}

func ranked(out []Result) []Result {
	sort.SliceStable(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	return out
}

func normalised(query string) string { return strings.Join(Words(query), ".") }

func bonus(prefix string, it Item) int {
	if strings.Contains(prefix, ".") && strings.HasPrefix(strings.Join(Words(it.ID), "."), prefix) {
		return idPrefixBonus
	}
	return 0
}

func scoreAll(words []string, it Item) (int, []found, bool) {
	parts, tokens := it.tokens()
	total := 0
	var by []found
	for _, w := range words {
		s, how := wordScore(w, parts, tokens, asTyped)
		if s == 0 {
			return 0, nil, false
		}
		total += s
		by = append(by, how)
	}
	return total, by, true
}

// idPart is one segment of an ID and the hyphen-separated parts inside it.
type idPart struct {
	whole string
	words []string
	leaf  bool
}

// text is a word of prose, of the title, or a keyword.
type text struct {
	word    string
	keyword bool
	title   bool
}

func (it Item) tokens() ([]idPart, []text) {
	segments := strings.FieldsFunc(strings.ToLower(it.ID), func(r rune) bool { return r == '.' || r == ' ' || r == '/' })
	parts := make([]idPart, len(segments))
	for i, s := range segments {
		parts[i] = idPart{whole: s, words: Words(s), leaf: i == len(segments)-1}
	}
	var tokens []text
	for _, k := range it.Keywords {
		for _, w := range Words(k) {
			tokens = append(tokens, text{word: w, keyword: true})
		}
	}
	for _, w := range Words(it.Title) {
		tokens = append(tokens, text{word: w, title: true})
	}
	for _, w := range Words(it.Summary) {
		tokens = append(tokens, text{word: w})
	}
	return parts, tokens
}

// wordScore is how well one query word is found in an item: the best place it
// is found, or 0, and how that was. Unless slips is asTyped, a word may also be found
// by an item's word it extends or sits a typo away from; Find leaves that off, because
// a search that shows `cpu` for `cpuu` is guessing, and a hint that does is helping.
func wordScore(w string, parts []idPart, tokens []text, slips slip) (int, found) {
	best := directScore(w, parts, tokens)
	how := found{word: w, within: best <= withinID}
	// "ports" is "port" with an s, and "notes" is "note": the plural is not
	// another word. Not for a word short enough that dropping a letter makes it
	// something else. The better of the two places, since a sentence that has the
	// plural is no reason to pass over a name that is the singular: net.port scans
	// "ports", and was found by that word of its summary, below whatever is only
	// about a port.
	if len(w) > 3 && strings.HasSuffix(w, "s") {
		if s := directScore(w[:len(w)-1], parts, tokens) - penalty; s > best {
			best = s
			how = found{word: w[:len(w)-1], within: s+penalty <= withinID}
		}
	}
	if best == 0 && slips != asTyped {
		best = nearScore(w, parts, tokens, slips)
		how = found{word: w, near: true}
	}
	return best, how
}

func directScore(w string, parts []idPart, tokens []text) int {
	best := 0
	raise := func(s int) {
		if s > best {
			best = s
		}
	}
	fragment := utf8.RuneCountInString(w) > shortWord
	for _, p := range parts {
		switch {
		case p.whole == w && p.leaf:
			raise(leafExact)
		case p.whole == w:
			raise(segmentExact)
		case strings.HasPrefix(p.whole, w):
			raise(segmentPrefix)
		}
		for _, part := range p.words {
			switch {
			case part == w:
				raise(partExact)
			case strings.HasPrefix(part, w):
				raise(partPrefix)
			}
		}
		if fragment && strings.Contains(p.whole, w) {
			raise(withinID)
		}
	}
	for _, t := range tokens {
		switch {
		case t.word == w && t.title:
			raise(titleExact)
		case strings.HasPrefix(t.word, w) && t.title:
			raise(titlePrefix)
		case t.word == w && t.keyword:
			raise(keywordExact)
		case t.word == w:
			raise(summaryExact)
		case strings.HasPrefix(t.word, w) && t.keyword:
			raise(keywordPrefix)
		case strings.HasPrefix(t.word, w):
			raise(summaryPrefix)
		case fragment && strings.Contains(t.word, w):
			raise(withinText)
		}
	}
	return best
}

// nearScore is for a word that is not in the item as typed: one the item's
// own word is the start of (`cpuu` for cpu, `ports` for port) or is a letter or
// two away from (`reovke`).
func nearScore(w string, parts []idPart, tokens []text, slips slip) int {
	words := make([]string, 0, len(parts)*2+len(tokens))
	for _, p := range parts {
		words = append(words, p.whole)
		words = append(words, p.words...)
	}
	for _, t := range tokens {
		words = append(words, t.word)
	}
	for _, have := range words {
		if s := nearWord(w, have, slips); s > 0 {
			return s
		}
	}
	return 0
}

// slip is how far from a word the one that was typed may be.
type slip int

const (
	asTyped   slip = iota // no further than its plural
	plainSlip             // a slip that leaves no other word
	anySlip               // any that is a letter or two
)

// nearWord is what an item's word that is only near the query's scores, or 0.
func nearWord(w, have string, slips slip) int {
	switch {
	case len(have) >= 3 && strings.HasPrefix(w, have) && extendsByALetterOrTwo(w, have):
		return typedMore
	case len(w) >= 3 && len(have) >= 2 && Distance(w, have) <= max(1, len(w)/4) && (slips == anySlip || !near.AnotherWord(w, have)):
		return typo
	}
	return 0
}

// extendsByALetterOrTwo says whether w is have with a slip at its end: one more
// letter, or the plural -es on a word long enough to take it. Any other tail
// is another word that happens to begin the same way — `postgres` begins with
// `post`, `login` with `log`, `backup` with `back` — and offering the shorter
// one for it is a wrong answer given with confidence.
func extendsByALetterOrTwo(w, have string) bool {
	extra := len(w) - len(have)
	return extra <= 1 || (extra == 2 && len(have) >= 4 && strings.HasSuffix(w, "es"))
}

// Distance is the optimal-string-alignment distance between two words, one
// function with the one internal/near answers "did you mean" by, so a typo is
// the same distance away wherever it is asked.
func Distance(a, b string) int { return near.Distance(a, b) }
