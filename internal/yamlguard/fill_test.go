package yamlguard

import (
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/lexer"
	"github.com/goccy/go-yaml/token"
)

// treeOf is a tree as text: what each node is, what it says, and where.
func treeOf(file *ast.File, err error) string {
	if err != nil {
		return "refused: " + inWords(err).Error()
	}
	var b strings.Builder
	var write func(ast.Node)
	at := func(node ast.Node, value string) {
		tk := node.GetToken()
		fmt.Fprintf(&b, "%s %q %d:%d", node.Type(), value, tk.Position.Line, tk.Position.Column)
	}
	write = func(node ast.Node) {
		b.WriteString("(")
		defer b.WriteString(")")
		switch n := node.(type) {
		case nil:
			b.WriteString("nothing")
		case *ast.MappingNode:
			at(n, "")
			for _, pair := range n.Values {
				write(pair)
			}
		case *ast.MappingValueNode:
			// The place of a name on its own in braces is the name's, and that
			// of its colon in what was filled in, which may be lines further on.
			if n.Start.Position.Column == n.Key.GetToken().Position.Column {
				b.WriteString("on its own")
			} else {
				at(n, "")
			}
			write(n.Key)
			write(n.Value)
		case *ast.MappingKeyNode:
			at(n, "")
			write(n.Value)
		case *ast.SequenceNode:
			at(n, "")
			for _, value := range n.Values {
				write(value)
			}
		case *ast.AnchorNode:
			at(n, n.Name.GetToken().Value)
			write(n.Value)
		case *ast.AliasNode:
			at(n, n.Value.GetToken().Value)
		case *ast.TagNode:
			at(n, n.Start.Value)
			write(n.Value)
		case *ast.LiteralNode:
			at(n, n.Value.Value)
		case ast.ScalarNode:
			at(n, fmt.Sprint(n.GetValue()))
		default:
			at(n, n.String())
		}
	}
	for _, doc := range file.Docs {
		write(doc.Body)
	}
	return b.String()
}

// tokensOf is a text's tokens as they are lexed, comments aside.
func tokensOf(text string) token.Tokens {
	return slices.DeleteFunc(lexer.Tokenize(text), func(tk *token.Token) bool { return tk.Type == token.CommentType })
}

// weighed is a text's tokens walked under no limit.
func weighed(text string) *nesting {
	n := &nesting{tokens: tokensOf(text)}
	_ = n.weigh(limits{depth: math.MaxInt, paths: math.MaxInt, documents: math.MaxInt})
	return n
}

// own reports whether something was filled in that the parser would have put
// elsewhere, which makes what it is handed another document than the one it would
// read.
func (n *nesting) own() bool {
	return slices.ContainsFunc(n.missing, func(m missing) bool { return m.own })
}

// asGiven is what the parser makes of a text by itself, and asFilled what it
// makes of the tokens it is handed.
func asGiven(text string) string { return treeOf(parseDocuments(tokensOf(text))) }
func asFilled(text string) string {
	n := weighed(text)
	return treeOf(parseDocuments(fillIn(n.tokens, n.missing)))
}

// **What the parser makes of what was filled in is what it makes of the text.**
// The tokens it is spared from adding are where it would have added them, and
// what stops its recursion leaves nothing behind.
func TestWhatIsFilledInIsWhatTheParserWouldHave(t *testing.T) {
	for _, text := range []string{
		"a:\nb:\nc: 1\n", "a:\n  b:\n  c:\nd:\n", "-\n-\n- 1\n-\n", "- a:\n  b:\n- c:\n", "a:\n- b\n-\n  c:\n", "-\n  -\n-\n",
		"{a: , b: 1, c:}", "{a, b, c: 1}", "{a: 1, b}", "[{a}, {b: }, {c,}]", "{a\n  b, c}", "{\"a\", 'b', 1}",
		"[!!int, !!str, !!float, !!bool, !!null, !!binary, !!timestamp, 1]", "{a: !!int, b: &x !!str, c: 1}", "{!!str, a}",
		"[&x !!int, 1]", "- !!str a:\n  !!int 1:\n", "a: &x\nb: &y\nc: *x\n", "? a\n? b\n: 1\n? c\n", "{? a, ? b : 1}",
		"a: 1\nb: 2\nc: 3\nd: 4\n", "- a: 1\n  b: 2\n  c: 3\n- d: 1\n  e:\n  f:\n", "a:\n  b: 1\n  c: 2\n  d: 3\ne: 4\nf: 5\n",
		"[\n  a: 1\n  b: 2\n  c: 3\n]\n", "[a:\n]\n", "*x : 1\n", "a: |\n  x\nb: |\n  y\nc: >\n  z\n", "a: 1 # c\n# d\nb: # e\nc: # f\nd: 1\n",
		"a:\n---\nb:\n...\n", "a: b\n!!str c: d\n&x e: f\n&y !!str g: h\n!t i: j\n", "\"a\":\n'b':\nc d:\n", "a: b: c\n", "a:\nb\n", "a:\n!!map b: 1\n",
		"  a:\n!t b: 1\n", "? !!map a\nb: 1\n", "&x ? \n  >\n : a: 1", "{\na: 1\n:}", "[x\ny:\n]", "%TAG !! !x\n---\n[!!int, !!int, 1]\n",
		"{? !!int\"q\": ...\n\n  k5:\n}", "a: 1\n<<: \n  k2:\n!t k4:\n", "[!!map a\n  b:\n]", "[\na:\n&x !!str, ]", "[!t &x !!int, 1]",
		"{? a\n&x !!null\n : }", "{!!str, a}", "{!t !u, a}", "[? !t, ? !!int, 1]", "a: !!str &x b\nc:\nd:\ne:\nf: 1\n",
		"& :", "&", "* :", "{& : 1}", "[&]", "? &", "a: &", "- *",
		"? *\n? 0", "? *\r? 0", "q:\n &|\nz:\ny:", "p:\nq:\n*|\n:", "q:\n0: {7:\n-\n0:\n}\ny:", "o:\n  2:\nb:\n4: !!seq\n  5:\n7:",
	} {
		if got, want := asFilled(text), asGiven(text); got != want {
			t.Errorf("%q\nis    %s\nwas   %s", text, got, want)
		}
	}
}

// **What comes after a tag or a dash with no value is not its value.** The parser
// takes it for that, and every key below went into the one with the tag, or into
// the blank last item of a list written in the column of its key, with nothing
// said: a Compose file's `ports: !reset` held the rest of its service.
func TestATagOrADashWithNoValueTakesNothing(t *testing.T) {
	for text, want := range map[string]string{
		"a: !x\nb: 1\nc: 2\n":                     "a:null b:1 c:2",
		"a:\n  b: !x\n  c: 1\nd: 2\n":             "a:{b:null c:1} d:2",
		"a:\n  b: !x\nc: 1\n":                     "a:{b:null} c:1",
		"a: !x # why\n\n# c\nb: 1\n":              "a:null b:1",
		"a: !x\nb: !y\nc: !z\nd: 1\n":             "a:null b:null c:null d:1",
		"a: &k !x\nb: 1\n":                        "a:null b:1",
		"a: !!str\nb: 1\n":                        `a:"" b:1`,
		"a: !!null\nb: 1\n":                       "a:null b:1",
		"a: !!bool\nb: 1\n":                       "a:false b:1",
		"a: !!bool\n---\n":                        "a:false",
		"a: !!bool\n...\n":                        "a:false",
		"- !x\n- 1\n":                             "[null 1]",
		"- a: !x\n- b: !x\n  c: 1\n":              "[{a:null} {b:null c:1}]",
		"? a\n: !x\n? b\n: 1\n":                   "a:null b:1",
		"a:\n- !x\nb: 1\n":                        "a:[null] b:1",
		"a:\n-\nb: 1\nc: 2\nd: 3\n":               "a:[null] b:1 c:2 d:3",
		"a:\n- 1\n- # why\nb: 1\n":                "a:[1 null] b:1",
		"a:\n- &k\nb: 1\n":                        "a:[null] b:1",
		"a:\n- &k !x\n!t b: 1\n":                  "a:[null] b:1",
		"- a:\n  -\n  b: 1\n- c\n":                `[{a:[null] b:1} "c"]`,
		"a:\n- -\nb: 1\n":                         "a:[[null]] b:1",
		"a: !x\n  b: 1\nc: 2\n":                   "a:{b:1} c:2",
		"a: !x\n- 1\nb: 2\n":                      "a:[1] b:2",
		"a: !x\n  - 1\nb: 2\n":                    "a:[1] b:2",
		"a: !x\n  v\nb: 2\n":                      `a:"v" b:2`,
		"!x\na: 1\nb: 2\n":                        "a:1 b:2",
		"%TAG ! !x\n---\na: !y\nb: 1\n":           "a:null b:1",
		"%TAG !! !x\n---\na: !!int\nb: 1\nc: 2\n": `a:"" b:1 c:2`,
		"%TAG !! !x\n---\na: !y\nb: 1\n":          `a:"" b:1`,
		"%TAG !! !x\n---\na:\n- !!int\nb: 1\n":    `a:[""] b:1`,
		// The marks in either order.
		"a: !x &k\nb: 1\n":        "a:null b:1",
		"a: !!str &k\nb: 1\n":     `a:"" b:1`,
		"a: !!null &k\nb: 1\n":    "a:null b:1",
		"- !!int &k\n- 1\n":       "[0 1]",
		"a: !!bool &k\n...\n":     "a:false",
		"a:\n  b: !x &k\nc: 1\n":  "a:{b:null} c:1",
		"a:\n- !!str &k\n!t b: 1": `a:[""] b:1`,
		// In brackets, where a comma or the bracket is what comes next.
		"[!x , !!str , &k , &l !x , !x &m , !!str &n , 1]":     `[null "" null null null "" 1]`,
		"[[!x ], [!!str ], [&k ], [&l !!str ], [!!str &m ]]":   `[[null] [""] [null] [""] [""]]`,
		"{a: !x , b: !!str , c: &k , d: &l !x , e: !!int &m }": `a:null b:"" c:null d:null e:0`,
		"{a: !!str }":                  `a:""`,
		"{a: {b: !x }, c: !!bool\n}":   "a:{b:null} c:false",
		"[a: !x , b: &k ]":             "[{a:null} {b:null}]",
		"[\na: !x\n]":                  "[{a:null}]",
		"[!!foo , 1]":                  "[null 1]",
		"[1, !!seq ]":                  "[1 []]",
		"%TAG !! !x\n---\n[1, !!int ]": `[1 ""]`,
		// A key after a ?.
		"? !!str\n": `:null`, "{? !x , ? &k !!str , ? !!int &m }": "null:null :null 0:null",
		// At the end of the text, with a line break or without.
		"a: !!bool\n": "a:false", "a: !!bool": "a:false", "a: !!str # why\n": `a:""`, "a: !!str": `a:""`, "a:\t!!str": `a:""`, "é: &k !!str": `é:""`,
		"a: !x &k\n": "a:null", "a: &k !x": "a:null", "a: &k\n": "a:null", "a: &k": "a:null", "- 1\n- !!str &k": `[1 ""]`,
		"!!str": `""`, "&k": "null", "a: !!map\n": "a:null", "a: !!seq\n": "a:null",
		"%TAG !! !x\n---\na: !!int\n": `a:""`,
		"a: &k !x\n...\n":             "a:null",
		// The last word is a text's, though a tag is written like it.
		"a: b !!str": `a:"b !!str"`, "a: |\n  !!str": `a:"!!str"`, "[b !x]": `["b !x"]`, "{a: 'b !x'}": `a:"b !x"`, "a: 1 # !x": "a:1", "a: b\t!x": `a:"b\t!x"`,
	} {
		var v any
		if err := Unmarshal([]byte(text), &v, yaml.UseOrderedMap()); err != nil && !errors.Is(err, ErrAnchors) {
			t.Errorf("%q: %v", text, err)
			continue
		}
		file, err := ParseWithAliases([]byte(text), unbounded)
		if err == nil {
			err = NodeToValue(file.Docs[len(file.Docs)-1].Body, &v, yaml.UseOrderedMap())
		}
		if got := said(v); err != nil || got != want {
			t.Errorf("%q is read as %s, %v, want %s", text, got, err, want)
		}
	}
	// A colon begins no value, so there is none to give the tag here.
	if _, err := Parse([]byte("? a\n: !x\n: 2\n")); err == nil {
		t.Error("a second colon was read as a mapping under the tag before it")
	}
	// Which mapping this is of is not for rta to say.
	for _, text := range []string{"a: !x !y\nb: 1\n", "a: !!map &k\nb: 1\n", "a: &k !x !y\nb: 1\n", "a: !x &k !y\nb: 1\n"} {
		if _, err := Parse([]byte(text)); !errors.Is(err, ErrTags) {
			t.Errorf("%q: %v, want ErrTags", text, err)
		}
	}
}

// What a tag or an anchor in brackets is not the end of, or not alone at, is the
// parser's to refuse as it did.
func TestABlankInBracketsIsOnlyFilledInWhereItIsOne(t *testing.T) {
	for _, text := range []string{"[!!map , 1]", "{a: !!map }", "{!x }", "{&k , a: 1}", "[!x", "[1, &k", "a: !x ]\n", "[& , 1]", "a: 'x' !!str", "a: !!str\tx"} {
		if file, err := ParseWithAliases([]byte(text), unbounded); err == nil {
			t.Errorf("%q is read as %s", text, treeOf(file, nil))
		}
	}
}

// **The last tag is read with a line break after it or without.** The lexer drops
// the one without, and what only looks like a tag, in a text or a comment, is not
// one more.
func TestATagThatEndsTheTextIsATag(t *testing.T) {
	last := func(text string) string {
		tokens := tokenize(text)
		if len(tokens) == 0 || tokens[len(tokens)-1].Type != token.TagType {
			return fmt.Sprint(len(tokens), " and no tag")
		}
		tag := tokens[len(tokens)-1]
		return fmt.Sprintf("%d and %s on line %d", len(tokens), tag.Value, tag.Position.Line)
	}
	before := []string{"", "a ", "'a ", "\"a ", "# ", "[a ", "{a: ", "[ ", "&k ", "- ", "|\n  ", ">-\n a\n\n ", "*k ", "? ", "\"\\x41 ", "\r\n", "é "}
	words := []string{"!x", "!!str", "!", "!x]", "!x\"", "!x'", "!x:", "!x,y", "!é", "!<tag:a,b>", "![[", "!#", "!{"}
	tags := 0
	for seed := range uint64(4000) {
		r := rand.New(rand.NewPCG(seed, 29))
		// The lexer counts some of the lines that end in both marks twice.
		text := strings.ReplaceAll(anyText(r)+[]string{"", " ", "\n"}[r.IntN(3)]+before[r.IntN(len(before))], "\r", "")
		if strings.Trim(text[max(len(text)-1, 0):], " \t\n") != "" {
			text += " "
		}
		text += words[r.IntN(len(words))]
		got, want := last(text), last(text+"\n")
		if got != want {
			t.Fatalf("%q ends in %s, and with a line break in %s", text, got, want)
		}
		if !strings.Contains(got, "no tag") {
			tags++
		}
	}
	if tags < 1000 || tags > 3500 {
		t.Fatalf("%d of the texts ended in a tag, so little was compared", tags)
	}
}

// said is a value in one line, a mapping of the whole document without braces.
func said(v any) string {
	var of func(any) string
	entries := func(m yaml.MapSlice) string {
		var parts []string
		for _, item := range m {
			parts = append(parts, fmt.Sprint(item.Key)+":"+of(item.Value))
		}
		return strings.Join(parts, " ")
	}
	of = func(v any) string {
		switch t := v.(type) {
		case nil:
			return "null"
		case string:
			return fmt.Sprintf("%q", t)
		case yaml.MapSlice:
			return "{" + entries(t) + "}"
		case []any:
			var parts []string
			for _, item := range t {
				parts = append(parts, of(item))
			}
			return "[" + strings.Join(parts, " ") + "]"
		}
		return fmt.Sprint(v)
	}
	if m, ok := v.(yaml.MapSlice); ok {
		return entries(m)
	}
	return of(v)
}

// pieces are the marks with keys and tags whole, so that a text of them is more
// often one the parser reads. Each K is a key of its own.
var pieces = append(slices.Clone(marks), "K", "K: ", "K:\n", "\nK:\n", "\nK: 1\n", "\nK: 1\n", "\n  K: 1\n", "\n  K:\n", "!!int", "!!str ",
	"!!str, ", "!!null", "? K\n", "K, ", "K,", "*x, ", "\n- ", "\n- K:\n", "&x K: ", "!!map ")

func anyText(r *rand.Rand) string {
	around := [][2]string{{}, {}, {"{", "}"}, {"[", "]"}}[r.IntN(4)]
	var b strings.Builder
	b.WriteString(around[0])
	for at := range 1 + r.IntN(14) {
		b.WriteString(strings.ReplaceAll(pieces[r.IntN(len(pieces))], "K", fmt.Sprintf("k%d", at%9)))
	}
	b.WriteString(around[1])
	return b.String()
}

// unlike is how what the parser makes of what it is handed for a text differs
// from what it makes of the text, and whether it makes anything of the text. Two
// refusals are alike, and so is the one of a name that is on its own in braces
// twice, which is refused like any other key.
//
// A text it would read as what it does not say is not compared (takes).
func unlike(text string) (how string, parsed bool) {
	if weighed(text).own() {
		return "", false
	}
	given, got := asGiven(text), asFilled(text)
	refused := strings.HasPrefix(got, "refused")
	parsed = !strings.HasPrefix(given, "refused")
	if got == given || refused && (!parsed || strings.Contains(got, "already defined")) {
		return "", parsed
	}
	return fmt.Sprintf("%q\nis    %s\nwas   %s", text, got, given), parsed
}

// moved is how many values the parser put among the tokens it was handed for a
// text, which moves all that come after, and left how many it was counted to be
// left to. One that goes after everything moves nothing, and nor does one inside
// a key, which is read by itself. What it puts there is linked to what is next.
func moved(text string) (made, left int, read bool) {
	n, _ := lex([]byte(text), unbounded, math.MaxInt)
	tokens := fillIn(n.tokens, n.missing)
	seen := map[*token.Token]bool{}
	for _, tk := range tokens {
		seen[tk] = true
	}
	file, err := parseDocuments(tokens)
	if err != nil {
		return 0, 0, false
	}
	for _, doc := range file.Docs {
		if doc.Body == nil {
			continue
		}
		ast.Walk(each(func(node ast.Node) {
			if _, scalar := node.(ast.ScalarNode); !scalar || seen[node.GetToken()] {
				return
			}
			tk := node.GetToken()
			seen[tk] = true
			if tk.Next != nil && tk.Next.Type != token.MappingValueType {
				made++
			}
		}), doc.Body)
	}
	return made, n.left, true
}

type each func(ast.Node)

func (e each) Visit(node ast.Node) ast.Visitor {
	e(node)
	return e
}

// **What the parser is left to fill in is counted.** A shape of it that was not
// would cost the square of how often it is written, up to the limit on words. So
// each is written a few times, and then more often, and what was made of it that
// was not counted does not become more.
func TestWhatTheParserIsLeftToFillInIsCounted(t *testing.T) {
	for _, c := range []struct{ open, unit, end string }{
		{"{", "!!int,,", "}"},
		{"{", "!t !t ,", "}"},
		{"[", "!t &x !!int,", "]"},
		{"[", "? !t \n,", "]"},
		{"[", "{? !!int, }, ", "]"},
		{"[", "{? !t }, ", "]"},
		{"", "- - ? !t\n  - a\n", ""},
		{"[", "? !!str\n  k:\n,", "]"},
		{"[", "- [\na: 1\nb:\n!!str : \nK: 1\n], ", "]"},
		{"[", "K: {? a\n&x \t!!null\n : }, ", "]"},
	} {
		times := func(n int) string {
			var b strings.Builder
			for i := range n {
				b.WriteString(strings.ReplaceAll(c.unit, "K", fmt.Sprintf("k%d", i)))
			}
			return c.open + b.String() + c.end
		}
		few, fewLeft, read := moved(times(5))
		more, moreLeft, readMore := moved(times(25))
		if !read || !readMore {
			t.Errorf("%q does not parse, so nothing was compared", times(5))
		} else if more-moreLeft > few-fewLeft {
			t.Errorf("%q: made %d with %d counted, and %d with %d further on", times(5), few, fewLeft, more, moreLeft)
		}
	}
}

// anyRepeated is a few marks written n times over, each time with keys of its own.
func anyRepeated(r *rand.Rand, n int) string {
	pick := func(of ...[2]string) [2]string { return of[r.IntN(len(of))] }
	around := pick([2]string{}, [2]string{"{", "}"}, [2]string{"[", "]"}, [2]string{"a:\n", ""}, [2]string{"- [", "]\n"})
	each := pick([2]string{}, [2]string{}, [2]string{"{", "}"}, [2]string{"[", "]"}, [2]string{"- [", "]"}, [2]string{"- ", ""}, [2]string{"m@: {", "}"})
	end := pick([2]string{}, [2]string{","}, [2]string{"\n"})
	unit := each[0]
	for at := range 1 + r.IntN(7) {
		unit += strings.ReplaceAll(pieces[r.IntN(len(pieces))], "K", fmt.Sprintf("k%d_@", at))
	}
	unit += each[1] + end[0]
	var b strings.Builder
	for i := range n {
		b.WriteString(strings.ReplaceAll(unit, "@", fmt.Sprint(i)))
	}
	return around[0] + b.String() + around[1]
}
