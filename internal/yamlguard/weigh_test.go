package yamlguard

import (
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"runtime"
	"strings"
	"testing"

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
	"dashes and keys at one column":   {"[" + filled(60<<10, "-\na:\n"), ErrNesting},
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
	"keys with a tag for a value":     {"[" + distinctKeys(60<<10, "k%d: !a\n"), ErrNesting},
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

// The parser drops the key after a value of two marks with no text on their line,
// and the bracket after one in a list, which then nests as deep as it is long. So
// that is refused, whatever comes after it, and what the parser reads whole is
// read.
func TestAValueTheParserWouldLoseAKeyOverIsRefused(t *testing.T) {
	for _, text := range []string{
		"a: !!str &x\n  v\nb: 1\n", "a: !!int !!str\n  1\nb: 1\n", "- !!str &x\n  v\n- 1\n", "[!!null &x\n1]",
		"a: !!str !!str !!str v\nb: 1\n", "a: !!str &x\n  !t v\nb: 1\n", "a: !!str !t &x v\nb: 1\n",
		"a: !!str &x {c: 1}\nb: 1\n", "!!null &x <<: {a: 1}\nb: 1\n",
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
	// tags is that a value left out may have a tag, and said that it is written as
	// the null it is.
	tags, said bool
}

func (d *document) blank(tag, null string) string {
	if d.said {
		return tag + null + "\n"
	}
	return tag + "\n"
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
		if d.tags && d.IntN(8) == 0 {
			// What comes next, a comma or a bracket, would be in the name without a space.
			return strings.TrimSuffix(d.blank(d.pick("!!null", "&x", "&x !!null", "!!null &x", "!t &x"), " null"), "\n") + " "
		}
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
			d.b.WriteString(d.blank("", " null"))
		case 4:
			tag := d.pick(" !!null", " &x !!null", " !!null &x", " !t &x", " &x")
			if !d.tags {
				tag = ""
			}
			d.b.WriteString(d.blank(tag, " null"))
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
		d := &document{Rand: rand.New(rand.NewPCG(seed, 7)), tags: true}
		if d.IntN(4) == 0 {
			d.b.WriteString("---")
		}
		d.block(1+d.IntN(6), 0)
		text := d.b.String()
		file, err := parser.ParseBytes([]byte(text), 0)
		if n := weighed(text); n.own() {
			// By itself it builds another document than the text is.
			file, err = parseDocuments(fillIn(n.tokens, n.missing))
		}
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

// record is one of an export that writes a field with no value as a key alone.
const record = "- id: 1\n  first: a\n  middle:\n  last: b\n  phone:\n  city: c\n  country: d\n  zip: 1\n"

// What is no YAML is refused in the parser's own words, or in the ones that stand for
// them (plainly), about the same place:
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
		if want == nil || got == nil || got.Error() != withoutValues(yaml.FormatError(want, false, false)) {
			t.Errorf("%q: %v\nwant %v", text, got, want)
		}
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
