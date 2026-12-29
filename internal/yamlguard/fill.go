package yamlguard

import (
	"cmp"
	"slices"
	"strings"

	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/parser"
	"github.com/goccy/go-yaml/token"
)

// What the parser is given that the text left out.
//
// Two things it does go with the square of how many there are, and both are in
// files that people really have. It puts a null among the tokens for each value
// left out, moving every token after it over by one; and it reads the keys of a
// block mapping by recursion, copying the list of those after a key at each. A
// file refused for either is an export whose records have blank fields, or a
// long table, so nothing is refused: the parser finds the null where it would
// have put it, and after each key the mark that ends its reading of one.
//
// What it makes of the tokens has to be what it would have made of the text,
// so whatever is not certain here is left to it (leave), and the tests hold the
// two to the same tree over text of every kind, but for the two places where it
// reads what YAML does not say (takes). Two things are refused that were
// not: a name on its own in braces, given twice, which with a colon it says of
// any key, and a tag it would lose what comes next over (swallows).

// missing is a token the text leaves out: what it is, the one whose place it
// takes, and the index of the one it goes before.
type missing struct {
	what what
	by   *token.Token
	at   int
	// own is one the parser would not have put there (nesting.takes).
	own bool
	// tag is the one an aDefault is for, where that is not by: the value goes after
	// an anchor, and it is the tag before the anchor that says which value.
	tag *token.Token
}

type what int

const (
	// aNull is the value of a key or a dash with none, just after by.
	aNull what = iota
	// aColon is what makes a key of a name on its own in braces.
	aColon
	// aDefault is what a tag stands for with no value after it.
	aDefault
	// aBlank is that where `!!` has another meaning, and the parser reads what
	// comes after any tag as a text, a null too.
	aBlank
	// anEnd stops the parser's recursion. Reading a block mapping, it goes into
	// itself for the next key, and comes back at a closing brace in the column
	// of the keys, which it passes over: the end of a flow mapping written under
	// its key. So with one after each entry it reads the next key where it read
	// the last one.
	anEnd
)

func (m missing) token() *token.Token {
	at := *m.by.Position
	switch m.what {
	case anEnd:
		return token.MappingEnd("}", &at)
	case aColon:
		// Of a name over several lines the parser takes the colon to be on the
		// last.
		if m.by.Type == token.StringType {
			at.Line += lineBreaks(strings.Trim(m.by.Origin, " \r\n"))
		}
		return token.MappingValue(&at)
	case aDefault:
		at.Column++
		return empty[token.ReservedTagKeyword(cmp.Or(m.tag, m.by).Value)].token(&at)
	case aBlank:
		at.Column++
		return empty[token.StringTag].token(&at)
	}
	at.Column++
	tk := token.New("null", " null", &at)
	tk.Type = token.ImplicitNullType
	return tk
}

// defaultOf is a value the parser gives a tag that has none.
type defaultOf struct {
	text string
	kind token.Type
}

func (d defaultOf) token(at *token.Position) *token.Token {
	tk := token.New(d.text, d.text, at)
	tk.Type = d.kind
	return tk
}

// empty are the tags the parser gives a value where there is none, which are
// also the ones it takes together with a value on their line.
var empty = map[token.ReservedTagKeyword]defaultOf{
	token.IntegerTag:   {"0", token.IntegerType},
	token.FloatTag:     {"0", token.FloatType},
	token.StringTag:    {"", token.StringType},
	token.BinaryTag:    {"", token.StringType},
	token.TimestampTag: {"", token.StringType},
	token.BooleanTag:   {"false", token.BoolType},
	token.NullTag:      {"null", token.NullType},
}

func lineBreaks(text string) int {
	return strings.Count(text, "\n") + strings.Count(text, "\r") - strings.Count(text, "\r\n")
}

// fillIn is tokens with what is missing from them.
func fillIn(tokens token.Tokens, all []missing) token.Tokens {
	if len(all) == 0 {
		return tokens
	}
	whole := make(token.Tokens, 0, len(tokens)+len(all))
	from := 0
	for _, m := range all {
		whole = append(whole, tokens[from:m.at]...)
		whole = append(whole, m.token())
		from = m.at
	}
	return append(whole, tokens[from:]...)
}

// add fills in what is missing before the token at an index, unless the document
// is odd by then. Of a value of two tags, or of a tag before an anchor, or a `?`
// before what is no single thing, the parser takes only the beginning for its
// own, and then reads, loses or refuses what comes next by where it is among the
// tokens; what comes next to a `*` with no name is its name; and a brace that
// ended a block mapping has left its own bracket open. So what comes next is left
// to it.
func (n *nesting) add(what what, by *token.Token, at int) {
	if n.odd != nil {
		n.leave()
		return
	}
	n.missing = append(n.missing, missing{what: what, by: by, at: at})
}

// fill puts a null before the token at an index, after a mark that has no
// value, when there is one.
func (n *nesting) fill(at int, mark *token.Token) {
	if mark != nil {
		n.add(aNull, mark, at)
	}
}

// leave counts a value the parser is left to fill in, which moves what comes
// after it. These are left to it, because a null among the tokens would not do:
// what is alone in braces and no plain name (alone); a key after a `?` that is a
// tag and no more, or the value that one goes without; an empty tag that has a tag
// before it, or whose `!!` a directive has given another meaning; the value of a
// colon on a later line than its key and to the left of it (outdented); and all
// that comes after something odd.
func (n *nesting) leave() { n.left++ }

// outdented is an entry whose value, put after its mark, would be to the left of
// the entry, where the parser takes nothing for its value.
func (e entry) outdented() bool { return e.mark.Position.Column < e.column }

// leftOut reports whether an entry has no value if tk starts another: tk is at
// a column that ends it.
func (n *nesting) leftOut(tk *token.Token, of entry) bool {
	l := n.top()
	if of.mark == nil || n.marks > 0 || l != nil && l.flow || tk.Position.Line == of.line {
		return false
	}
	if tk.Position.Column == of.column {
		// A list may stand in the column of the key it is under, and to the
		// parser a mapping may in that of the dash it is under.
		return (tk.Type == token.SequenceEntryType) == (of.dash == of.column)
	}
	return tk.Position.Column < of.column
}

// after is an entry with what it has to know of the one before it.
func (n *nesting) after(at, of entry, tk *token.Token) entry {
	switch {
	case !n.leftOut(tk, of):
	case tk.Type == token.TagType && tk.Position.Column < of.column:
		// The parser refuses a tag there, before it looks at what follows.
		at.loose = true
	case of.outdented() || n.odd != nil:
		n.leave()
	default:
		at.empty = of.mark
	}
	return at
}

// nextKey is a block mapping's next key, at an entry. The entry before it is
// ended, and so is the parser's reading of it, but for the first, which is the
// one that reads the others.
func (n *nesting) nextKey(at entry) {
	l := n.top()
	if l.keys++; l.keys > 2 && !at.loose {
		n.add(anEnd, n.tokens[at.at], at.at)
	}
}

// asOne is a key that ends before the token at an index, once what the text
// left out before it is filled in. One the parser does not read as one thing it
// refuses, nearly always, so nothing is put before it that would have it refuse
// another.
func (n *nesting) asOne(key entry, end int) entry {
	key.loose = key.loose || !oneThing(n.tokens[key.at:end])
	switch {
	case !key.loose:
		n.fill(key.at, key.empty)
	case key.empty != nil:
		n.leave()
	}
	return key
}

// begins is the column of a key that ends before the token at an index. An
// anchor before a tag that is all of the key, and a tag that is not a single
// value's, belong to the mapping that the key begins, and the parser takes the
// key to be what comes after them.
func (n *nesting) begins(key entry, end int) int {
	of := n.tokens[key.at:end]
	if of[0].Type == token.AnchorType {
		// An anchor with no name is all there is of its key.
		of = of[min(1+rest(of), len(of)):]
	}
	switch {
	case len(of) == 0 || of[0].Type != token.TagType:
	case len(of) == 1:
		return of[0].Position.Column
	case !single(of[0]):
		return of[1].Position.Column
	}
	return key.column
}

// single reports whether a tag is one the parser takes together with a single
// value on its line. Of those beginning with `!!` that is the ones it knows.
func single(tag *token.Token) bool {
	_, scalar := empty[token.ReservedTagKeyword(tag.Value)]
	return scalar || !strings.HasPrefix(tag.Value, "!!")
}

// oneThing reports whether the parser takes tokens for a single value: a scalar
// or an alias, after an anchor and a tag, at most, of the kind it takes together
// with what follows them.
func oneThing(tokens token.Tokens) bool {
	anchored := func() bool { return tokens[0].Type == token.AnchorType && len(tokens) > 1+rest(tokens) }
	was := anchored()
	if was {
		tokens = tokens[1+rest(tokens):]
	}
	if len(tokens) > 1 && tokens[0].Type == token.TagType {
		merge := token.ReservedTagKeyword(tokens[0].Value) == token.MergeTag && tokens[1].Type == token.MergeKeyType
		if !single(tokens[0]) && !merge {
			return false
		}
		if tokens = tokens[1:]; !was && anchored() {
			tokens = tokens[1+rest(tokens):]
		}
	}
	switch tokens[0].Type {
	case token.TagType, token.AnchorType:
		return false
	}
	return len(tokens) == 1+rest(tokens)
}

// endEntry is a comma or a closing bracket at an index, which ends the entry
// that was being read, and what that has left out: of is the key or the dash
// whose value would have come next, and key what was read last.
func (n *nesting) endEntry(i int, prev *token.Token, of entry, key *entry, asked bool) {
	l, tk := n.top(), n.tokens[i]
	if l == nil {
		return
	}
	inBraces := l.flow && !l.list
	switch {
	case inBraces && tk.Type == token.SequenceEndType:
	case inBraces && !l.keyed && of.mark == nil && key != nil:
		n.alone(*key, i)
	case n.marks > 0:
		if tk.Type == token.CollectEntryType && prev.Type == token.TagType && !asked {
			n.emptyTag(i, of)
		}
	case !l.flow:
		switch {
		case of.mark == nil || tk.Position.Line == of.line || tk.Position.Column >= of.column:
		case of.outdented():
			n.leave()
		default:
			n.add(aNull, of.mark, i)
		}
	case inBraces && of.mark != nil:
		n.add(aNull, of.mark, i)
	}
}

// alone is a name on its own in braces, up to the token at an index, with
// neither a colon nor a value. It is left to the parser when it is an alias,
// since that takes every alias to be the one key and would refuse the second as
// given twice, and when it is a tag with nothing after it, which is given a
// value of its own as well.
func (n *nesting) alone(key entry, end int) {
	name := n.tokens[key.at]
	switch {
	case n.marks > 0:
		n.leave()
		n.leave()
	case name.Type == token.AliasType:
		n.leave()
	default:
		n.add(aColon, name, end)
		n.add(aNull, name, end)
	}
}

// emptyTag is a comma at an index that comes straight after a value's tag, for
// which the parser has a value of its own: of is the key or the dash whose it is.
func (n *nesting) emptyTag(i int, of entry) {
	tag := n.tokens[i-1]
	_, has := empty[token.ReservedTagKeyword(tag.Value)]
	anchored := n.marks == 2 && i > 2 && n.tokens[i-3].Type == token.AnchorType
	switch {
	case !has:
	case anchored && !n.top().flow && n.tokens[i-3].Position.Column <= of.column:
		// The parser refuses an anchor there, unless a value comes with it.
	case n.retagged || n.marks > 1 && !anchored:
		n.leave()
	default:
		n.add(aDefault, tag, i)
	}
}

// taker is what the parser would give the next thing for its value, whatever that is.
type taker int

const (
	aTag taker = iota + 1
	aDash
)

// takes is what stands before tk with no value and would take tk for it, to the
// parser and not to YAML: prev is the token before, and of the key or the dash it
// belongs to.
//
// A tag takes the next thing wherever that stands, so one with nothing after it
// (`emoji: !!python/name:a.b` in the settings of a documentation site, `ports:
// !reset` in a Compose file) took every key below it into itself; and a dash takes
// a key in its own column, so a blank last item of a list that is not indented
// took the rest of the mapping that the list is in. Neither is refused, and what
// is read is another document than the one that was written. A bracket or a comma
// after either mark (`[!x , 1]`, `{a: &k }`) it takes for the value too, and refuses
// a text that is good YAML. These are the only places where what is filled in is not
// what the parser would have put there.
func (n *nesting) takes(i int, prev *token.Token, of entry, asked bool) taker {
	tk := n.tokens[i]
	if marker := tk.Type == token.DocumentHeaderType || tk.Type == token.DocumentEndType; (marker || closes(tk)) &&
		n.unvalued(i, prev, asked) {
		return aTag
	}
	if of.mark == nil || tk.Position.Line == prev.Position.Line || tk.Type == token.MappingValueType {
		// The last of these begins no value.
		return 0
	}
	same, inList := tk.Position.Column == of.column, of.dash == of.column
	ends := tk.Position.Column < of.column || same && (inList || tk.Type != token.SequenceEntryType)
	by := aTag
	switch tag := token.ReservedTagKeyword(prev.Value); {
	case n.marks == 0, n.marks == 1 && prev.Type == token.AnchorType:
		// Without a tag the parser goes by the column, but for this one.
		by, ends = aDash, same && inList && tk.Type != token.SequenceEntryType && (n.marks > 0 || prev == of.mark)
	case tag == token.SequenceTag, tag == token.OrderedMapTag:
		// The parser takes these for a list with nothing in it.
		return 0
	case prev.Position.Column <= of.column:
		return 0
	}
	if !ends || slices.ContainsFunc(n.open, func(l level) bool { return l.flow }) {
		// In brackets the lines and the columns say nothing.
		return 0
	}
	return by
}

// unvalued reports whether the token at an index, or the end of the text there,
// ends a value that is a tag, an anchor or one of each, with nothing after them:
// prev is the last of the marks. Not a name on its own in braces (alone), and not
// what the parser reads by itself: a comma after a tag that it has a value for
// (emptyTag), which it has for no key after a `?`, and a list or a mapping that is
// all tag. Nor where something is odd.
func (n *nesting) unvalued(i int, prev *token.Token, asked bool) bool {
	if n.marks == 0 || n.odd != nil || !n.oneOfEach(i, prev) {
		return false
	}
	if l := n.top(); l != nil && l.flow && !l.list && !l.keyed {
		return false
	}
	if prev.Type != token.TagType {
		return true
	}
	tag := token.ReservedTagKeyword(prev.Value)
	switch tag {
	case token.SequenceTag, token.OrderedMapTag, token.MappingTag, token.SetTag, token.MergeTag:
		return false
	}
	_, has := empty[tag]
	return !has || asked || i == len(n.tokens) || n.tokens[i].Type != token.CollectEntryType
}

// oneOfEach reports whether the marks before the token at an index are what the
// parser reads before one value: a tag or an anchor, or the two of them, the tag a
// single value's when it is the first. prev is the last of them.
func (n *nesting) oneOfEach(i int, prev *token.Token) bool {
	if n.marks != 2 || i < 3 {
		return n.marks < 2
	}
	// Between the two, or after them, is the name of the anchor.
	first := n.tokens[i-3]
	return prev.Type == token.TagType && first.Type == token.AnchorType ||
		prev.Type == token.AnchorType && first.Type == token.TagType && single(first)
}

// emptied puts what stands for no value before the token at an index: after a
// tag or an anchor, or after the dash whose item is blank. Not by add, for either
// takes what comes next whatever is odd before it.
func (n *nesting) emptied(mark *token.Token, at int) {
	what, tag := aNull, mark
	if mark.Type == token.AnchorType && n.marks == 2 {
		tag = n.tokens[at-3]
	}
	if tag.Type == token.TagType {
		if _, has := empty[token.ReservedTagKeyword(tag.Value)]; n.retagged {
			what = aBlank
		} else if has {
			what = aDefault
		}
	}
	n.missing = append(n.missing, missing{what: what, by: mark, at: at, own: true, tag: tag})
}

// redefinesTags reports whether the directive at an index gives `!!` another
// meaning, in which the parser gives an empty tag no value.
func (n *nesting) redefinesTags(i int) bool {
	return i+2 < len(n.tokens) && n.tokens[i+1].Value == "TAG" && n.tokens[i+2].Value == "!!"
}

// parseDocuments parses a stream one document at a time.
//
// Given the whole stream, the parser copies the list of documents once for each
// of them, and stops at an empty one, dropping every document after it without
// a word. A document ends where the next begins, so the parser is given each
// between its own markers. A directive belongs to the document it precedes.
//
// The parser panics too: on a tag that has no value, at the end of a line, where
// a %TAG directive has given `!!` another meaning, it reads the token that is not
// there. It is answered as the decoder's panics are (NodeToValue).
func parseDocuments(tokens token.Tokens) (_ *ast.File, err error) {
	defer answerPanic(&err)
	// What the lexer could not read is refused before anything is built, and
	// wherever it stands: it is what is wrong with the text, and not what the
	// document before it lacks.
	if tokens.InvalidToken() != nil {
		return parser.Parse(tokens, 0)
	}
	file := &ast.File{}
	add := func(document token.Tokens) error {
		parsed, err := parser.Parse(document, 0)
		if err != nil {
			return err
		}
		file.Docs = append(file.Docs, parsed.Docs...)
		return nil
	}
	// directive is set while the document that is open has begun with one, and
	// its marker is still to come. One after content is the parser's to refuse.
	first, content, directive := 0, false, false
	for i, tk := range tokens {
		switch tk.Type {
		case token.CommentType:
			continue
		case token.DirectiveType:
			directive = directive || !content
		case token.DocumentHeaderType:
			if content && !directive {
				if err := add(tokens[first:i]); err != nil {
					return nil, err
				}
				first = i
			}
			directive = false
		case token.DocumentEndType:
			if err := add(tokens[first : i+1]); err != nil {
				return nil, err
			}
			first, content, directive = i+1, false, false
			// The parser is not given what comes next beside the marker, so it is
			// for this to say that it may not be on the marker's line.
			if first < len(tokens) && tokens[first].Type != token.CommentType && tokens[first].Position.Line == tk.Position.Line {
				return nil, &yaml.SyntaxError{Message: "unexpected end content", Token: tokens[first]}
			}
			continue
		}
		content = true
	}
	if content || len(file.Docs) == 0 {
		if err := add(tokens[first:]); err != nil {
			return nil, err
		}
	}
	return file, nil
}
