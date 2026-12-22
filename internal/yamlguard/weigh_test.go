package yamlguard

import (
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/parser"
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

// unbounded is for a test whose words and marks are not what it is about.
const unbounded = 1 << 40

func filled(size int, unit string) string { return strings.Repeat(unit, size/len(unit)) }

// distinctKeys is entries of keys of their own, up to a size, or a number.
func distinctKeys(size int, entry string, most ...int) string {
	var b strings.Builder
	for i := 0; b.Len() < size && (len(most) == 0 || i < most[0]); i++ {
		fmt.Fprintf(&b, entry, i)
	}
	return b.String()
}

// hostile are small documents that cost the parser hundreds of times what the
// largest real one does, by the refusal each one is met with.
var hostile = map[string]struct {
	doc  string
	want error
}{
	"open brackets":                   {filled(60<<10, "["), ErrNesting},
	"brackets that close":             {filled(30<<10, "[") + filled(30<<10, "]"), ErrNesting},
	"brackets under a key":            {"never: " + filled(60<<10, "["), ErrNesting},
	"braces":                          {filled(60<<10, "{a: "), ErrNesting},
	"dashes on one line":              {filled(60<<10, "- "), ErrNesting},
	"dashes in a bracket":             {"[" + filled(60<<10, "- "), ErrNesting},
	"dashes and keys at one column":   {filled(60<<10, "-\na:\n"), ErrNesting},
	"brackets a comma apart":          {filled(60<<10, "[1,"), ErrNesting},
	"tags, a line each":               {filled(60<<10, "!a\n") + "1", ErrNesting},
	"tags and brackets":               {filled(60<<10, "!a\n!a\n!a\n!a\n["), ErrNesting},
	"brackets far into the text":      {"a: |\n" + filled(200<<10, "  text\n") + "b: " + filled(200<<10, "["), ErrNesting},
	"many values under one long key":  {strings.Repeat("k", 30<<10) + ": [" + filled(30<<10, "1,") + "]", ErrPaths},
	"many values under long keys":     {longKeys(100, 300) + "[" + filled(30<<10, "1,") + "]", ErrPaths},
	"blank lines after a block":       {"a: |\n x" + filled(60<<10, "\n"), ErrRuns},
	"indented blank lines":            {"a: |\n x" + filled(60<<10, "\n  "), ErrRuns},
	"blank lines, returns for breaks": {"a: |\n x" + filled(60<<10, "\r\n"), ErrRuns},
	"tabs in a quoted string":         {`a: "` + filled(60<<10, "\t") + `b"`, ErrRuns},
	"a row of merge signs":            {filled(60<<10, "<"), ErrRuns},
	"documents":                       {filled(60<<10, "---\n1\n"), ErrDocuments},
	"documents, the last one broken":  {filled(60<<10, "---\n1\n") + "---\n[", ErrDocuments},
	"keys with a tag for a value":     {distinctKeys(60<<10, "k%d: !a\n"), ErrNesting},
	"more words than a file has":      {"[" + filled(2<<20, "1,") + "1]", ErrTokens},
	"blanks after a long text":        {"a: |\n  " + longText + blankLines, ErrRuns},
	"blanks after a long text, a key": {"a: |\n  " + longText + blankLines + "b: 1\n", ErrRuns},
	"blanks after many lines":         {"a: |\n" + filled(200<<10, "  text\n") + blankLines + "b: 1\n", ErrRuns},
	"blanks after a folded text":      {"a: >\n  " + longText + blankLines + "b: 1\n", ErrRuns},
	"blanks after an indented text":   {"a: |2\n     x\n  " + longText + blankLines + "b: 1\n", ErrRuns},
	"blanks after a text in a list":   {"a:\n  - |\n    " + longText + blankLines + "b: 1\n", ErrRuns},
	"blanks after a text of texts":    {"a: |\n  b: |\n    c\n  " + longText + blankLines + "b: 1\n", ErrRuns},
	"blanks at a document's end":      {"a: |\n  " + longText + blankLines + "---\nb: 1\n", ErrRuns},
	"aliases on their own in braces":  {"{" + filled(60<<10, "*a,") + "}", ErrLeft},
	"empty tags of another meaning":   {"%TAG !! !x\n---\n[" + filled(60<<10, "!!int,") + "]", ErrLeft},
	"empty tags for keys":             {"{" + filled(60<<10, "? !!str, ") + "}", ErrLeft},
	"many keys after two tags":        {"a: !!x !y z\n" + distinctKeys(60<<10, "k%d: 1\n"), ErrLeft},
	"empty tags on their own":         {"{" + filled(60<<10, "!!int,,") + "}", ErrLeft},
	"empty tags after another":        {"[" + filled(60<<10, "!t &x !!int,") + "]", ErrLeft},
	"tags for keys":                   {"[" + filled(60<<10, "? !t ,") + "]", ErrLeft},
	"blanks after a whole document":   {"--- |\n" + longText + blankLines + "---\nb: 1\n", ErrRuns},
	"many values under a ? key":       {"? " + strings.Repeat("k", 30<<10) + "\n" + filled(30<<10, "- 1\n"), ErrPaths},
	"many values under a quoted one":  {`? "` + strings.Repeat("k", 30<<10) + "\"\n" + filled(30<<10, "- 1\n"), ErrPaths},
	"zeros before a text":             {"a: |" + filled(30<<10, "0") + "1\n" + filled(30<<10, " x\n"), ErrRuns},
	"zeros before a folded text":      {"a: >+" + filled(30<<10, "0") + "1 # why\n" + filled(30<<10, " x\n"), ErrRuns},
	"zeros before a text that strips": {"- |" + filled(30<<10, "0") + "1-\n" + filled(30<<10, " x\n"), ErrRuns},
	"braces a mapping takes":          {"[" + filled(60<<10, "{a:\n-\nb:\n}\n,c: "), ErrLeft},
	"anchors named by a text":         {filled(60<<10, "-\n &|\n"), ErrNesting},
	"keys under anchors of a text":    {distinctKeys(60<<10, "k%d:\n &|\n"), ErrNesting},
	"many keys after a lone *":        {"a: *|\n" + distinctKeys(60<<10, "k%d: 1\n"), ErrLeft},
}

var (
	longText   = strings.Repeat("x", 200<<10)
	blankLines = strings.Repeat("\n", maxBlankLines)
)

func longKeys(levels, length int) string {
	return strings.Repeat("{"+strings.Repeat("k", length)+": ", levels)
}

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

// What a refusal is for has to be the document's, and not a bracket's that is
// text in it: these hold as many brackets as the hostile ones and nest nothing.
func TestBracketsThatAreTextAreNotNesting(t *testing.T) {
	many := strings.Repeat("[{- ", 5000)
	for name, doc := range map[string]string{
		"double-quoted":       `a: "` + many + `"`,
		"single-quoted":       `a: '` + many + `it''s'`,
		"a comment":           "a: 1 # " + many + "\n",
		"a line of comment":   "# " + many + "\na: 1\n",
		"a literal block":     "a: |\n  " + many + "\n  " + many + "\nb: 1\n",
		"a folded block":      "a: >-\n  " + many + "\n",
		"a plain scalar":      "a: x" + many + "\n",
		"a plain dash":        "a: x" + strings.Repeat(" -", 5000) + "\n",
		"closed again":        "a: [" + strings.Repeat("[], {}, ", 5000) + "]\n",
		"a list of lists":     strings.Repeat("- - - 1\n", 5000),
		"a quoted key":        `"` + many[:400] + `": 1`,
		"separate documents":  strings.Repeat("---\na: [[1]]\n", 5000),
		"a tag on each value": strings.Repeat("- !a &b\n  - !!str 1\n", 2000),
	} {
		t.Run(name, func(t *testing.T) {
			if err := costly(doc); err != nil {
				t.Errorf("refused: %v", err)
			}
			if _, err := ParseWithAliases([]byte(doc), unbounded); err != nil {
				t.Errorf("does not parse: %v", err)
			}
		})
	}
}

// costly is the refusal of a document the parser may read whatever it answers.
func costly(doc string) error {
	_, err := ParseWithAliases([]byte(doc), unbounded)
	for _, refusal := range []error{ErrNesting, ErrPaths, ErrLeft, ErrRuns} {
		if errors.Is(err, refusal) {
			return err
		}
	}
	return nil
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
		"documents": {func(n int) string { return strings.Repeat("---\n1\n", n) },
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
		"keys after a !!seq": {func(n int) string { return "o:\n  a: !\nb:\nc: !!seq\n  d:\n" + distinctKeys(1<<40, "k%d: 1\n", n-1) },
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

// The parser drops the key after a value of two marks with no text on their line,
// and the bracket after one in a list, which then nests as deep as it is long. So
// that is refused, whatever comes after it, and what the parser reads whole is
// read.
func TestAValueTheParserWouldLoseAKeyOverIsRefused(t *testing.T) {
	for _, text := range []string{
		"a: !!str &x\n  v\nb: 1\n", "a: !!int !!str\n  1\nb: 1\n", "a: !!null &x\nb: 1\n", "- !!str &x\n  v\n- 1\n", "[!!null &x\n1]",
		"a: !!str !!str !!str v\nb: 1\n", "a: !!str &x\n  !t v\nb: 1\n", "a: !!str !t &x v\nb: 1\n",
		"[!!null &x]", "a: !!str &x {c: 1}\nb: 1\n", "!!null &x <<: {a: 1}\nb: 1\n",
		"[" + filled(60<<10, "[!!null &x\n1],"),
	} {
		var err error
		got := allocated(func() { _, err = ParseWithAliases([]byte(text), unbounded) })
		if !errors.Is(err, ErrTags) || !Refused(err) || !strings.HasSuffix(fmt.Sprint(err), "(line 1)") {
			t.Errorf("%.40q: %v, want ErrTags", text, err)
		}
		if limit := uint64(8<<20 + 600*len(text)); got > limit {
			t.Errorf("%.40q: allocated %d MiB", text, got>>20)
		}
	}
	for _, text := range []string{
		"a: !!str &x v\nb: 1\n", "a: !!str\n  &x v\nb: 1\n", "a: !t &x\n  v\nb: 1\n", "a: &x !!str\n  v\nb: 1\n", "a: !!str\n  v\nb: 1\n",
		"a: !!binary &x |\n  AAAA\nb: 1\n",
	} {
		file, err := ParseWithAliases([]byte(text), unbounded)
		if err != nil {
			t.Errorf("%q: %v", text, err)
		} else if root, ok := file.Docs[0].Body.(*ast.MappingNode); !ok || len(root.Values) != 2 {
			t.Errorf("%q is read as %s", text, treeOf(file, nil))
		}
	}
}

// And of any three marks before a value, each on the line of the one before it or
// on the next: what is read has every key the text has.
func TestNoKeyIsLostAfterAMarkedValue(t *testing.T) {
	read := 0
	var after func(marked string, more int)
	after = func(marked string, more int) {
		for _, gap := range []string{" ", "\n  "} {
			text := marked + gap + "v\nb: 1\nc: 1\n"
			if file, err := ParseWithAliases([]byte(text), unbounded); err == nil {
				read++
				if root, ok := file.Docs[0].Body.(*ast.MappingNode); !ok || len(root.Values) != 3 {
					t.Errorf("%q is read as %s", text, treeOf(file, nil))
				}
			}
			for _, mark := range []string{"!!str", "!!map", "!t", "&x"} {
				if more > 0 {
					after(marked+gap+mark, more-1)
				}
			}
		}
	}
	after("a:", 3)
	if read < 50 {
		t.Fatalf("only %d texts were read, so little was compared", read)
	}
}

// A window ends wherever it ends, and what its last word is cut to may be a mark:
// the `-` of a number begins a list.
func TestAWordAWindowCutsIsNotJudged(t *testing.T) {
	nested := strings.Repeat("- ", MaxNesting) + "-1\n"
	for before := range len(nested) {
		if before > 6 && before < len(nested)-6 {
			continue
		}
		pad := firstWindow - before
		text := "#" + strings.Repeat("x", pad-2) + "\n" + nested + "#" + strings.Repeat("x", firstWindow) + "\n"
		if err := refuse([]byte(text)); err != nil {
			t.Errorf("a window that ends %d into it: %v", before, err)
		}
	}
}

func stairs(n int, step string) string {
	var b strings.Builder
	for i := range n {
		b.WriteString(strings.Repeat(" ", i) + step + "\n")
	}
	return b.String() + strings.Repeat(" ", n) + "1"
}

// deepest is how many lists and mappings the parser nested, in the document
// where it nested the most.
func deepest(file *ast.File) int {
	most := 0
	for _, doc := range file.Docs {
		most = max(most, depthOf(doc.Body))
	}
	return most
}

func depthOf(node ast.Node) int {
	most := 0
	switch n := node.(type) {
	case *ast.MappingNode:
		for _, pair := range n.Values {
			most = max(most, depthOf(pair.Value))
		}
		return most + 1
	case *ast.SequenceNode:
		for _, value := range n.Values {
			most = max(most, depthOf(value))
		}
		return most + 1
	case *ast.TagNode:
		return depthOf(n.Value)
	case *ast.AnchorNode:
		return depthOf(n.Value)
	}
	return 0
}

// refuse is what Parse refuses data for.
func refuse(data []byte) error {
	_, err := Parse(data)
	return err
}

// nestingOf is what weigh counts: the lowest limit it lets the text pass at.
func nestingOf(text string) int {
	most := limits{paths: math.MaxInt, documents: math.MaxInt}
	n := nesting{tokens: tokensOf(text)}
	for errors.Is(n.weigh(most), ErrNesting) {
		most.depth++
		n = nesting{tokens: n.tokens}
	}
	return most.depth
}

// document writes a random value in the styles people and programs write YAML
// in, with brackets, dashes and colons in its strings.
type document struct {
	*rand.Rand
	b strings.Builder
}

func (d *document) pick(of ...string) string { return of[d.IntN(len(of))] }

func (d *document) scalar() string {
	return d.pick("1", "x", "a b", "null", "~", `"[{- "`, `'a: [b'`, `"\"["`, "2001-12-14", "-1", "'it''s ['", "x[1]{2}", "a-b",
		"!t x", "!!str 1")
}

func (d *document) key(i int) string {
	return d.pick("k", "key", `"q["`, `'s: '`, "long-key", "a b") + fmt.Sprint(i) + d.pick("", "", `x`)
}

func (d *document) flow(depth int) string {
	if depth == 0 {
		return d.scalar()
	}
	var parts []string
	list := d.IntN(2) == 0
	for i := range d.IntN(3) {
		value := d.flow(d.IntN(depth))
		if !list {
			value = fmt.Sprintf("f%d: %s", i, value)
		} else if d.IntN(6) == 0 {
			value = fmt.Sprintf("p%d: %s", i, value)
		}
		parts = append(parts, value)
	}
	if list {
		return "[" + strings.Join(parts, d.pick(",", ", ", ",\n                    ")) + "]"
	}
	return "{" + strings.Join(parts, d.pick(", ", ", ", ",\n                    ")) + "}"
}

// block writes a value whose first line continues the one it is on.
func (d *document) block(depth, indent int) {
	pad := strings.Repeat(" ", indent)
	if depth == 0 || d.IntN(8) == 0 {
		switch d.IntN(8) {
		case 0:
			d.b.WriteString(" |\n" + pad + "  text [ {\n\n" + pad + "  - a: # b\n")
		case 1:
			d.b.WriteString(" >-\n" + pad + "  folded [[\n")
		case 2:
			d.b.WriteString(" " + d.flow(depth) + d.pick("", " # [[[") + "\n")
		case 3:
			d.b.WriteString("\n")
		default:
			d.b.WriteString(" " + d.scalar() + d.pick("", "", " # - [") + "\n")
		}
		return
	}
	d.b.WriteString(d.pick("", " # {[") + "\n")
	entries := 1 + d.IntN(3)
	list := d.IntN(2) == 0
	for i := range entries {
		if d.IntN(6) == 0 {
			d.b.WriteString(d.pick("\n", pad+"# [ { -\n"))
		}
		d.b.WriteString(pad)
		if !list {
			fmt.Fprintf(&d.b, "%s:", strings.ReplaceAll(d.key(i), `"x`, `"`))
			step := 2
			if d.IntN(4) == 0 {
				step = 0
			}
			d.nested(depth-1, indent, step)
			continue
		}
		d.b.WriteString("-")
		if d.IntN(3) == 0 && depth > 1 {
			// A mapping or a list that starts on the dash's own line.
			if d.IntN(2) == 0 {
				d.b.WriteString(" - 1\n" + pad + "  - 2\n")
			} else {
				d.b.WriteString(" c: 1\n" + pad + "  d:")
				d.block(depth-2, indent+4)
			}
			continue
		}
		d.block(d.IntN(depth), indent+2)
	}
}

// nested writes a key's value. Only a list may stand in the key's own column.
func (d *document) nested(depth, indent, step int) {
	if step == 0 && depth > 0 {
		pad := strings.Repeat(" ", indent)
		d.b.WriteString("\n" + pad + "- 1\n" + pad + "-")
		d.block(d.IntN(depth), indent+2)
		return
	}
	d.block(max(depth, 0), indent+2)
}

// **A document is counted as deep as it is.** One counted deeper would be
// refused for a nesting it does not have. The real parser is what says how deep
// it is, over documents in every style the generator writes.
func TestARealDocumentIsCountedAsDeepAsTheParserBuildsIt(t *testing.T) {
	parsed := 0
	for seed := range uint64(6000) {
		d := &document{Rand: rand.New(rand.NewPCG(seed, 7))}
		if d.IntN(4) == 0 {
			d.b.WriteString("---")
		}
		d.block(1+d.IntN(6), 0)
		text := d.b.String()
		file, err := parser.ParseBytes([]byte(text), 0)
		if err != nil {
			continue
		}
		parsed++
		if got, want := nestingOf(text), deepest(file); got != want {
			t.Fatalf("seed %d: counted %d levels where the parser built %d\n%s", seed, got, want, text)
		}
	}
	if parsed < 3000 {
		t.Fatalf("only %d documents parsed, so little was compared", parsed)
	}
}

// marks are what gives YAML its structure, and enough text to hang it on.
var marks = []string{"[", "[", "{", "{a: ", "]", "}", "-", "- ", "- ", "? ", ": ", ":", ",", ", ", "\n", "\n", "\n", "\n ", "\n  ", "\n   ", " ",
	"a", "b:", "c: ", "c:\n", `"q"`, "'s'", "&x ", "*x ", "!t ", "|\n", ">\n", "#", " # c\n", "---\n", "...\n", "<<: ", "\t", "\r\n"}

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

// record is one of an export that writes a field with no value as a key alone.
const record = "- id: 1\n  first: a\n  middle:\n  last: b\n  phone:\n  city: c\n  country: d\n  zip: 1\n"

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

// What is no YAML is refused in the parser's own words, about the same place:
// parsed a document at a time, a text whose second document holds a character
// YAML has no use for was refused for what the first one lacked. What the parser
// adds to its words, the lines around the place, is left out.
func TestASyntaxErrorIsTheParsersOwn(t *testing.T) {
	for _, text := range []string{
		"{a: 1\n---\nb: `x`\n",
		"a: `x`\n",
		"a: 1\n---\nb: [1\n",
		"a: [1\n---\nb: 1\n",
		"a: b: c\n",
		"a: 1\n  b: 2\n",
		"a: 1\n... x\n",
	} {
		_, want := parser.ParseBytes([]byte(text), 0)
		_, got := Parse([]byte(text))
		if want == nil || got == nil || got.Error() != yaml.FormatError(want, false, false) {
			t.Errorf("%q: %v\nwant %v", text, got, want)
		}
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
		"a list never closed":     {"never: [" + strings.Repeat("1,", 125_000), "[1:8] sequence end token ']' not found"},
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

// Documents are parsed one at a time, so that a stream costs its length, and so
// that an empty one is not the end of it: the parser, given the whole stream,
// answered `---` twice with nothing and dropped what followed.
func TestEveryDocumentOfAStreamIsRead(t *testing.T) {
	for text, want := range map[string]int{
		"":                                     1,
		"a: 1\n":                               1,
		"---\na: 1\n":                          1,
		"# c\n---\na: 1\n":                     1,
		"a: 1\n---\nb: 2\n":                    2,
		"---\na: 1\n---\nb: 2\n---\nc: 3\n":    3,
		"a: 1\n---\n---\nb: 2\n":               3,
		"---\n---\nb: 2\n":                     2,
		"a: 1\n...\n---\nb: 2\n":               2,
		"a: 1\n...\nb: 2\n":                    2,
		"%YAML 1.2\n---\na: 1\n":               1 + 1, // the parser makes the directive a document
		"a: 1\n...\n%YAML 1.2\n---\nb: 2\n":    2 + 1,
		"a: 1\n...\n# the end\n":               1,
		"a: 1\n... # the end\nx\n":             2,
		"a: \"---\"\nb: |\n  ---\n  x\nc: 1\n": 1,
	} {
		file, err := ParseWithAliases([]byte(text), unbounded)
		if err != nil {
			t.Errorf("%q: %v", text, err)
			continue
		}
		if len(file.Docs) != want {
			t.Errorf("%q is %d documents, want %d", text, len(file.Docs), want)
		}
	}
	// Nothing but a comment may be on the line that ends one.
	for _, text := range []string{"a: 1\n... b: 2\n", "a: 1\n... [b]\n", "... - b\n"} {
		if _, err := ParseWithAliases([]byte(text), unbounded); err == nil || !strings.Contains(err.Error(), "unexpected end content") {
			t.Errorf("%q: %v", text, err)
		}
	}
	for name, document := range map[string]string{
		"documents":             "---\n1\n",
		"documents, directives": "%YAML 1.2\n---\n1\n",
	} {
		stream := strings.Repeat(document, 20_000)
		var err error
		got := allocated(func() { _, err = ParseWithAliases([]byte(stream), unbounded) })
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
		// Given whole either is gigabytes.
		if got > 200<<20 {
			t.Errorf("%s: allocated %d MiB for %d KiB", name, got>>20, len(stream)>>10)
		}
	}
}
