//go:build !race

package yamlguard

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/parser"
)

// What is held here is what reading a document costs, on texts of hundreds of
// kilobytes and on thousands of made-up ones. The race build leaves these tests
// out: it allocates more by itself, so that the bounds would be the detector's,
// and it slows down each of the millions of accesses. It has nothing to find in
// them either, a read being one goroutine. The passes without the detector run
// them on every change.

// **A small document costs what a small document should.** `never: ` and sixty
// thousand brackets in a cloned repository's .rta-policy.yaml cost each gated
// call four gigabytes, and the anchor check that was meant to come before the
// cost parsed the text to make its check.
func TestASmallDocumentThatWouldCostGigabytesIsRefusedForLittle(t *testing.T) {
	for name, c := range hostile {
		t.Run(name, func(t *testing.T) {
			var err error
			got := allocated(func() { err = refuse([]byte(c.doc)) })
			if !errors.Is(err, c.want) {
				t.Errorf("answered %v, want %v", err, c.want)
			}
			if !Refused(err) {
				t.Errorf("%v passes for a mistake in the document", err)
			}
			// Lexing is some two hundred bytes for a character, and a long
			// text is lexed in windows; the parser, given these, allocates
			// from a hundred megabytes to eighteen gigabytes, or shifts as much
			// about without allocating it.
			if limit := uint64(8<<20 + 600*len(c.doc)); got > limit {
				t.Errorf("allocated %d MiB for %d KiB of text", got>>20, len(c.doc)>>10)
			}
			// Who reads it is told how much is taken, and where that was passed.
			if says := fmt.Sprint(err); len(says) > 400 || !strings.Contains(says, "(line ") ||
				!strings.ContainsAny(strings.Split(says, "(line ")[0], "123456789") {
				t.Errorf("says %.500q", says)
			}
		})
	}
}

// A long text is judged by its beginning when that is enough to refuse it, for
// its tokens alone are hundreds of times its size: whether it is dense from its
// first character, or turns so after a page that made one token of megabytes.
func TestALongTextIsRefusedForWhatItsBeginningCosts(t *testing.T) {
	sparse := "a: \"" + strings.Repeat("x", 2<<20) + "\"\nb: "
	for name, c := range map[string]struct {
		doc  string
		want error
		most uint64
	}{
		"dense":                     {filled(4<<20, "["), ErrNesting, 64 << 20},
		"dense after a long string": {sparse + filled(2<<20, "["), ErrNesting, 500 << 20},
		"a list of words after one": {sparse + "[" + filled(8<<20, "1,") + "1]", ErrTokens, 700 << 20},
	} {
		t.Run(name, func(t *testing.T) {
			var err error
			if got := allocated(func() { err = refuse([]byte(c.doc)) }); got > c.most || !errors.Is(err, c.want) {
				t.Errorf("answered %v for %d MiB", err, got>>20)
			}
		})
	}
}

// **What the parser does badly is done for it.** It moves every token for each
// value left out and copies a mapping's keys for each of them, and exports and
// tables have both by the thousand, so none of these is refused, and none of
// them costs more for each word than another document does.
func TestWhatIsLeftOutIsReadForLittle(t *testing.T) {
	const size = 128 << 10
	for name, doc := range map[string]string{
		"keys of one mapping":       distinctKeys(size, "k%d: 1\n"),
		"empty keys of one mapping": distinctKeys(size, "k%d:\n"),
		"empty keys further in":     "a:\n" + distinctKeys(size, "  k%d:\n") + "b: 1\n",
		"empty entries of a list":   filled(size, "-\n"),
		"empty values in braces":    "{" + distinctKeys(size, "k%d:,") + "}",
		"names in braces":           "{" + distinctKeys(size, "k%d,") + "}",
		"empty tags in brackets":    "[" + filled(size, "!!int,") + "]",
		"empty tags in braces":      "{" + distinctKeys(size, "k%d: !!str,") + "}",
		"keys with a question mark": distinctKeys(size, "? k%d\n"),
		"lists of a question mark":  filled(size, "- ? k\n"),
		"records with blanks":       filled(size, "- id: 1\n  first: a\n  middle:\n  last: b\n  phone:\n"),
		"mappings of blanks":        distinctKeys(size, "k%d:\n  a:\n  b:\n  c:\n"),
		"blanks with a comment":     distinctKeys(size, "k%d: # why\n"),
		"anchors with no value":     distinctKeys(size, "k%d: &x\n") + "z: 1\n",
		"tags with no value":        distinctKeys(size, "k%d: !a\n") + "z: 1\n",
		"lists that end in a blank": distinctKeys(size, "k%d:\n- 1\n-\n") + "z: 1\n",
	} {
		t.Run(name, func(t *testing.T) {
			var err error
			got := allocated(func() { _, err = ParseWithAliases([]byte(doc), unbounded) })
			if err != nil {
				t.Fatalf("refused: %v", err)
			}
			if words := len(tokensOf(doc)); got > uint64(16<<20+3000*words) {
				t.Errorf("allocated %d MiB for %d words", got>>20, words)
			}
			if made, left, _ := moved(doc); made+left > 1 {
				t.Errorf("the parser still had to fill in %d values, and was counted to for %d", made, left)
			}
		})
	}
}

// What the lexer copies of a text for the blank lines after it was counted, so a
// document that is not refused for it costs what its length does. Any line that
// has a mark of a text in it may be the beginning of one.
func TestNoTextIsCopiedMoreThanWasCounted(t *testing.T) {
	refused, read := 0, 0
	for seed := range uint64(200) {
		r := rand.New(rand.NewPCG(seed, 3))
		pick := func(of ...string) string { return of[r.IntN(len(of))] }
		var b strings.Builder
		b.WriteString(pick("a: |", "a: >", "- |", "a: |+", "a: >-", "a: |2", "a: |-  # >", "a: |  # >-", "x: \n  b: |", "- - |", "a: !t |", "a: &x >", "a: x|") + "\n")
		for range 1 + r.IntN(8) {
			switch r.IntN(4) {
			case 0:
				b.WriteString(strings.Repeat(strings.Repeat(" ", r.IntN(3))+"\n", r.IntN(maxBlankLines-1)))
			case 1:
				b.WriteString(strings.Repeat(" ", r.IntN(5)) + pick("b: 1", "b: |", "- |", "---", "...", "- c: >", "# x", "|", "x: y |2") + "\n")
			default:
				b.WriteString(strings.Repeat(" ", 2+r.IntN(4)) + strings.Repeat("x", r.IntN(150<<10)) + "\n")
			}
		}
		text := b.String()
		if refuseRuns([]byte(text)) != nil {
			refused++
			continue
		}
		read++
		if got := allocated(func() { tokenize(text) }); got > uint64(32<<20+300*len(text)) {
			t.Fatalf("seed %d: %d MiB for %d KiB", seed, got>>20, len(text)>>10)
		}
	}
	if refused < 30 || read < 30 {
		t.Fatalf("%d refused and %d read, so one side was not tried", refused, read)
	}
}

// The limit is the one the message states: a document at it is read, and one
// level more is refused, however the levels are written.
func TestTheLimitIsTheNumberTheRefusalNames(t *testing.T) {
	for name, nested := range map[string]func(n int) string{
		"lists in brackets":   func(n int) string { return strings.Repeat("[", n) + strings.Repeat("]", n) },
		"mappings in braces":  func(n int) string { return strings.Repeat("{a: ", n) + "1" + strings.Repeat("}", n) },
		"dashes on a line":    func(n int) string { return strings.Repeat("- ", n) + "1" },
		"mappings, indented":  func(n int) string { return stairs(n, "a:") },
		"lists, indented":     func(n int) string { return stairs(n, "-") },
		"lists under keys":    func(n int) string { return strings.Repeat("[{a: ", n/2) + "1" + strings.Repeat("}]", n/2) },
		"tagged and anchored": func(n int) string { return stairs(n, "- !a &b") },
	} {
		t.Run(name, func(t *testing.T) {
			at := nested(MaxNesting)
			if file, err := ParseWithAliases([]byte(at), unbounded); err != nil {
				t.Errorf("%d levels: %v", MaxNesting, err)
			} else if got := deepest(file); got != MaxNesting {
				t.Fatalf("the parser counts %d levels where the test meant %d", got, MaxNesting)
			}
			if _, err := ParseWithAliases([]byte(nested(MaxNesting+2)), unbounded); !errors.Is(err, ErrNesting) {
				t.Errorf("past the limit: %v", err)
			}
		})
	}
	if !strings.Contains(ErrNesting.Error(), fmt.Sprint(MaxNesting)) {
		t.Errorf("the refusal does not name the limit: %v", ErrNesting)
	}
}

// And so of the others: one more is refused, in words that say how many are read.
func TestEachLimitIsTheNumberItsRefusalNames(t *testing.T) {
	for name, c := range map[string]struct {
		doc         func(n int) string
		read, taken int
		want        error
		says        string
	}{
		"words and marks": {func(n int) string { return strings.Repeat("- ", n%2) + strings.Repeat("- 1\n", n/2) },
			maxTokens, maxTokens + 1, ErrTokens, fmt.Sprintf("more than %d words and marks", maxTokens)},
		"documents": {func(n int) string { return strings.Repeat("---\n", n) },
			maxDocuments, maxDocuments + 1, ErrDocuments, fmt.Sprintf("more than %d documents", maxDocuments)},
		"blank lines": {func(n int) string { return "a: 1\n" + strings.Repeat("\n", n) + "b: 1\n" },
			maxBlankLines, maxBlankLines + 1, ErrRuns, fmt.Sprintf("more than %d blank lines", maxBlankLines)},
		"values left out": {func(n int) string { return "%TAG !! !x\n---\n[" + strings.Repeat("!!int,", n) + "]" },
			maxLeft, maxLeft + 1, ErrLeft, fmt.Sprintf("more than %d values", maxLeft)},
		// The keys after the second have to be told apart from the one before.
		"keys after two tags": {func(n int) string { return "a: !!str !t b\n" + distinctKeys(1<<40, "k%d: 1\n", n+1) },
			maxLeft, maxLeft + 1, ErrLeft, fmt.Sprintf("has a value with two tags, or with a tag before its anchor, "+
				"and rta reads one only with up to %d keys and blank values after it; write one tag, after the anchor", maxLeft)},
		"keys after a ? map": {func(n int) string { return "? !!map a\n" + distinctKeys(1<<40, "k%d: 1\n", n+1) },
			maxLeft, maxLeft + 1, ErrLeft, fmt.Sprintf("has a ? key that is no single value "+
				"and rta reads one only with up to %d keys and blank values after it; make the key a word", maxLeft)},
		"keys after a !!seq": {func(n int) string {
			return "[\no:\n  a: !\nb:\nc: !!seq\n  d:\n" + distinctKeys(1<<40, "k%d: 1\n", n-1) + "]"
		},
			maxLeft, maxLeft + 1, ErrLeft, fmt.Sprintf("has a !!seq before what is no list "+
				"and rta reads one only with up to %d keys and blank values after it; leave the tag out", maxLeft)},
		"keys after a lone *": {func(n int) string { return "a: *|\n" + distinctKeys(1<<40, "k%d: 1\n", n+1) },
			maxLeft, maxLeft + 1, ErrLeft, fmt.Sprintf("has an & or a * with no name after it "+
				"and rta reads one only with up to %d keys and blank values after it; put the value in quotes", maxLeft)},
		// A thousand and nine bytes of path for each word, against 256 for each of
		// the text and 16 MiB.
		"paths": {func(n int) string { return strings.Repeat("k", 1000) + ": [" + strings.Repeat("1,", n) + "]" },
			11_000, 11_600, ErrPaths, "more than 21.9 MiB"},
	} {
		t.Run(name, func(t *testing.T) {
			// The anchor is looked for once the rest has passed.
			if err := refuse([]byte(c.doc(c.read))); err != nil && !errors.Is(err, ErrAnchors) {
				t.Errorf("%d: %v", c.read, err)
			}
			if err := refuse([]byte(c.doc(c.taken))); !errors.Is(err, c.want) || !strings.Contains(err.Error(), c.says) {
				t.Errorf("%d: %v, want one that says %q", c.taken, err, c.says)
			}
		})
	}
}

// **The bytes of path the parser makes are counted**, over text that nobody
// would write, with keys long enough to tell a path that has one from a path that
// has not. A path is made for each word at most a few times over, and a key's own
// is as long as the key.
func TestThePathsTheParserMakesAreCounted(t *testing.T) {
	const width = 400
	long := []string{"K", "K:", "K: ", "K: 1", "\nK:", "\nK: 1", "\n  K: 1", "\n  K:", "\n    K:", "? K", "? K\n", "? K\n: ", "\n? K", "\n- ",
		"\n  - ", "- ", "[", "]", "{", "}", ", ", "1", "\n", ": ", "&K ", "*K ", "!K ", "!!str K", "!!str K: ", `"K"`, `"K": `, `? "K"` + "\n",
		"'K': ", "&x K: ", "|\n  K\n", "{K: ", "{K, ", "[1, 1, 1]", "\n- 1\n- 1\n- 1", " 1, 1, 1", "!!map ", "? &x K\n", "? !t K\n"}
	parsed, most := 0, 0
	for seed := range uint64(60_000) {
		r := rand.New(rand.NewPCG(seed, 31))
		var b strings.Builder
		keys := 0
		for at := range 2 + r.IntN(9) {
			piece := long[r.IntN(len(long))]
			keys += strings.Count(piece, "K")
			b.WriteString(strings.ReplaceAll(piece, "K", fmt.Sprintf("k%d", at)+strings.Repeat("k", width)))
		}
		text := b.String()
		n := weighed(text)
		file, err := parseDocuments(fillIn(n.tokens, n.missing))
		if err != nil {
			continue
		}
		parsed++
		made := 0
		for _, doc := range file.Docs {
			if doc.Body != nil {
				ast.Walk(each(func(node ast.Node) { made += len(node.GetPath()) }), doc.Body)
			}
		}
		most = max(most, made)
		if made > 3*n.spent+3*width*(keys+2) {
			t.Fatalf("seed %d: the paths come to %d bytes, and %d were counted: %q", seed, made, n.spent, text)
		}
	}
	if parsed < 5000 || most < 50*width {
		t.Fatalf("%d texts parsed, of %d bytes of path at most, so little was compared", parsed, most)
	}
}

// The other side, over text nobody would write: what the parser accepts, it did
// not nest twice as deep as was counted, so no arrangement of marks gets it far
// past the limit unseen. (Two tags on one key hide a level of it.)
func TestNoTextNestsFarDeeperThanItIsCounted(t *testing.T) {
	parsed, nested := 0, 0
	for seed := range uint64(150000) {
		r := rand.New(rand.NewPCG(seed, 11))
		var b strings.Builder
		for range 1 + r.IntN(14) {
			b.WriteString(marks[r.IntN(len(marks))])
		}
		text := b.String()
		if strings.Count(text, "[") > strings.Count(text, "]") && r.IntN(2) == 0 {
			text += strings.Repeat("]", strings.Count(text, "[")-strings.Count(text, "]"))
		}
		file, err := parser.ParseBytes([]byte(text), 0)
		if err != nil {
			continue
		}
		parsed++
		built := deepest(file)
		if built > 2 {
			nested++
		}
		if got := nestingOf(text); 2*got < built {
			t.Fatalf("seed %d: counted %d levels where the parser built %d\n%q", seed, got, built, text)
		}
	}
	if parsed < 5000 || nested < 200 {
		t.Fatalf("%d texts parsed and %d nested, so little was compared", parsed, nested)
	}
}

// Whatever the marks are, written over and over they are refused or they cost
// what text of that length does. This is the one that covers the documents the
// parser gives up on, whose depth nobody can read afterwards.
func TestAnyMarksRepeatedAreRefusedOrCheap(t *testing.T) {
	refused, read := 0, 0
	for seed := range uint64(500) {
		r := rand.New(rand.NewPCG(seed, 5))
		var unit strings.Builder
		for range 1 + r.IntN(6) {
			unit.WriteString(marks[r.IntN(len(marks))])
		}
		text := filled(16<<10, unit.String())
		if costly(text) != nil {
			refused++
			continue
		}
		read++
		got := allocated(func() { _, _ = ParseWithAliases([]byte(text), unbounded) })
		if got > 40<<20 {
			t.Errorf("%q over and over: %d MiB for %d KiB", unit.String(), got>>20, len(text)>>10)
		}
	}
	if refused < 50 || read < 50 {
		t.Fatalf("%d refused and %d read, so one side was not tried", refused, read)
	}
}

// What a file is refused for must not be its size: the shapes real documents
// grow in, at a size few have, are read.
func TestALargeRealDocumentIsRead(t *testing.T) {
	var crd strings.Builder
	crd.WriteString("spec:\n  versions:\n  - schema:\n      openAPIV3Schema:\n        properties:\n")
	for i := range 40 {
		pad := "          "
		for level := range 9 {
			fmt.Fprintf(&crd, "%sproperty%d_%d:\n%s  properties:\n", pad, i, level, pad)
			pad += "    "
		}
		for j := range 40 {
			fmt.Fprintf(&crd, "%sfield%d:\n%s  type: string\n%s  description: |-\n%s    What it is.\n", pad, j, pad, pad, pad)
		}
	}
	points := "features: [{geometry: {coordinates: [[" + strings.Repeat("[1,2],", 100_000) + "]]}}]"
	for name, doc := range map[string]string{
		"a schema":               crd.String(),
		"coordinates":            points,
		"a flat list":            strings.Repeat("- 1\n", 100_000),
		"a stream of manifests":  strings.Repeat("---\nkind: Pod\nmetadata: {name: a}\n", 20_000),
		"translations":           distinctKeys(200<<10, "message.%d: some words\n"),
		"a table in a block":     "a: |\n" + strings.Repeat("  a\tb\tc\td\te\tf\tg\th\n", 50_000),
		"a table of numbers":     "a: |\n" + strings.Repeat("  |000000001|"+strings.Repeat("0", 64)+"|\n", 20_000),
		"a text with a number":   "a: |0002-\n" + strings.Repeat("  some words\n", 20_000) + "b: 1\n",
		"a template's gaps":      strings.Repeat("a: 1\n"+strings.Repeat("\n", 300)+"---\n", 100),
		"a conflict's marks":     "a: |\n" + strings.Repeat("  <<<<<<< ours\n", 10_000),
		"a key of some length":   strings.Repeat("https://example.com/a/", 40) + ": [" + strings.Repeat("1,", 5000) + "]",
		"a minified json object": `{"a":{"b":{"c":{"d":{"e":[` + strings.Repeat(`{"x":1},`, 50_000) + `{}]}}}}}`,
		"records with blanks":    strings.Repeat(record, 20_000),
		"more of them":           strings.Repeat(record, 50_000),
		"wide ones": strings.Repeat("- id: 1\n  a: 1\n  b:\n  c: 1\n  d:\n  e: 1\n  f:\n  g: 1\n  h:\n  i: 1\n  j:\n  k: 1\n  l:\n  m: 1\n",
			12_000),
		"keys after marks":       "a: !!str &x v\nb: !t &y w\nc: !!seq\nd: !!seq [1]\n" + distinctKeys(100<<10, "key.%d: 1\n"),
		"a flat table":           distinctKeys(600<<10, "key.%d: 1\n"),
		"a document of prose":    "a: |\n" + strings.Repeat("  A paragraph of it, some words long.\n\n", 30_000) + "b: 1\n",
		"a text and some blanks": "a: |\n" + strings.Repeat("  some words\n", 80_000) + strings.Repeat("\n", 30) + "b: 1\n",
		"a text that strips":     "a: |-\n" + strings.Repeat("  some words\n", 80_000) + blankLines + "b: 1\n",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseWithAliases([]byte(doc), unbounded); err != nil {
				t.Errorf("%d KiB refused: %v", len(doc)>>10, err)
			}
		})
	}
}

// A refusal of the library's is some words about a place. It wrote out the line
// at fault whole, however long, and three before it, at a cost that goes with
// the square of the line; a config that a person mistyped is on a terminal, in a
// log, and in an agent's context, with whatever stood above the mistake.
func TestARefusalDoesNotRepeatTheDocument(t *testing.T) {
	long, letters := strings.Repeat("k", 1<<20), strings.Repeat("漢", 1<<10)
	secret := "hunter2-" + fmt.Sprint(len(long))
	for name, c := range map[string]struct{ doc, says string }{
		"a list never closed":     {"never: [" + strings.Repeat("1,", 125_000), "[1:8] the list that [ opens here is not closed with ]"},
		"a row of signs":          {strings.Repeat("@", 250_000), "[1:1] '@' is a reserved character"},
		"a key given twice":       {long + ": 1\n" + long + ": 2\n", "already defined at [1:1]"},
		"a tag of another kind":   {"a: !!bool " + long, "[1:10] cannot convert"},
		"a key of long letters":   {letters + ": 1\n" + letters + ": 2\n", "already defined at [1:1]"},
		"one a byte further in":   {"x" + letters + ": 1\nx" + letters + ": 2\n", "already defined at [1:1]"},
		"lines above the mistake": {"token: " + secret + "\npassword: " + secret + "\nmcp: [1\nweb: 1\n", "[4:1] "},
	} {
		t.Run(name, func(t *testing.T) {
			var err error
			var says string
			got := allocated(func() {
				var v any
				if err = Unmarshal([]byte(c.doc), &v); err != nil {
					says = err.Error()
				}
			})
			if !strings.Contains(says, c.says) || len(says) > 400 || !utf8.ValidString(says) || strings.Contains(says, secret) || strings.Contains(says, "\n") {
				t.Errorf("says %.500q", says)
			}
			if limit := uint64(16<<20 + 2000*len(c.doc)); got > limit {
				t.Errorf("allocated %d MiB for %d KiB", got>>20, len(c.doc)>>10)
			}
		})
	}
}
