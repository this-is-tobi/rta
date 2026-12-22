package yamlguard

import (
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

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
		"a:\nb:\nc: 1\n", "a:\n  b:\n  c:\nd:\n", "-\n-\n- 1\n-\n", "- a:\n  b:\n- c:\n", "a:\n- b\n-\nc:\n", "-\n  -\n-\n",
		"{a: , b: 1, c:}", "{a, b, c: 1}", "{a: 1, b}", "[{a}, {b: }, {c,}]", "{a\n  b, c}", "{\"a\", 'b', 1}",
		"[!!int, !!str, !!float, !!bool, !!null, !!binary, !!timestamp, 1]", "{a: !!int, b: &x !!str, c: 1}", "{!!str, a}",
		"[&x !!int, 1]", "- !!str a:\n  !!int 1:\n", "a: &x\nb: &y\nc: *x\n", "? a\n? b\n: 1\n? c\n", "{? a, ? b : 1}",
		"a: 1\nb: 2\nc: 3\nd: 4\n", "- a: 1\n  b: 2\n  c: 3\n- d: 1\n  e:\n  f:\n", "a:\n  b: 1\n  c: 2\n  d: 3\ne: 4\nf: 5\n",
		"[\n  a: 1\n  b: 2\n  c: 3\n]\n", "[a:\n]\n", "*x : 1\n", "a: |\n  x\nb: |\n  y\nc: >\n  z\n", "a: 1 # c\n# d\nb: # e\nc: # f\nd: 1\n",
		"a:\n---\nb:\n...\n", "a: b\n!!str c: d\n&x e: f\n&y !!str g: h\n!t i: j\n", "\"a\":\n'b':\nc d:\n", "a: b: c\n", "a:\nb\n", "a:\n!!map b: 1\n",
		"  a:\n!t b: 1\n", "? !!map a\nb: 1\n", "&x ? \n  >\n : a: 1", "{\na: 1\n:}", "[x\ny:\n]", "%TAG !! !x\n---\n[!!int, !!int, 1]\n",
		"{? !!int\"q\": ...\n\n  k5:\n}", "a: 1\n<<: \n  k2:\n!t k4:\n", "[!!map a\n  b:\n]", "[\na:\n&x !!str, ]", "[!t &x !!int, 1]",
		"{? a\n&x !!null\n : }", "{!!str, a}", "{!t !u, a}", "[? !t, ? !!int, 1]", "a: !!str &x b\nc:\nd:\ne:\nf: 1\n",
		"& :", "&", "* :", "{& : 1}", "[&]", "? &", "&x", "!t", "a: &", "- *",
		"? *\n? 0", "? *\r? 0", "q:\n &|\nz:\ny:", "p:\nq:\n*|\n:", "q:\n0: {7:\n-\n0:\n}\ny:", "o:\n  2: !\nb:\n4: !!seq\n  5:\n7:",
	} {
		if got, want := asFilled(text), asGiven(text); got != want {
			t.Errorf("%q\nis    %s\nwas   %s", text, got, want)
		}
	}
}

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
func unlike(text string) (how string, parsed bool) {
	given, got := asGiven(text), asFilled(text)
	refused := strings.HasPrefix(got, "refused")
	parsed = !strings.HasPrefix(given, "refused")
	if got == given || refused && (!parsed || strings.Contains(got, "already defined")) {
		return "", parsed
	}
	return fmt.Sprintf("%q\nis    %s\nwas   %s", text, got, given), parsed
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
