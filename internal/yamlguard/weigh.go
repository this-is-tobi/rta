package yamlguard

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/goccy/go-yaml/scanner"
	"github.com/goccy/go-yaml/token"

	"github.com/this-is-tobi/rta/pkg/format"
)

// What parsing alone may cost.
//
// goccy/go-yaml (v1.19.2, the latest release) has one limit on depth, in the
// decoder and at 10,000, which is after the parser has built the tree. The
// parser has none, and what it does is not proportional to the text:
//
//   - Every node keeps its path from the root as a string of its own
//     ("$.a[0].b"), so `[` sixty thousand times, or one long key over many
//     values, is gigabytes of path for kilobytes of file.
//   - It recurses once per level and once per tag, so a few megabytes of tags
//     end the process on Go's stack limit, which no recover answers.
//   - The keys of a block mapping are read by recursion too, each handing the
//     list of all that come after it to the one before, copied; and where a
//     value was left out it puts a null among the tokens, and moves all that
//     come after over by one. Both go with the square of how many there are.
//
// So the text is judged before the parser runs, on the tokens of the library's
// own lexer. A scan of our own would have to agree with that lexer on what is
// inside a quoted string, a comment, a block scalar, a tag, and wherever the
// two differed there would be a document that hides its brackets from one of
// them. The lexer is linear in the text and holds no tree, with the exceptions
// that refuseRuns looks for, and the tokens are handed to the parser
// afterwards, so a document that passes is lexed once.
//
// The first two are refused past a limit, which no document people write comes
// near. The third is not, since ordinary files have it: an export with a field
// or two left empty in each of its records, a table of translations. The same
// walk that judges the tokens finds what the parser would stop to fill in, and
// the parser is handed tokens that have it already (missing).

// MaxNesting is how many lists and mappings may be open at once. No document
// a person or a program writes for others to read comes near it; what bounds
// the memory below it is the budget on paths.
const MaxNesting = 1000

const (
	// maxTokens is how many words and marks a file of rta's own may hold. Each
	// is some hundreds of bytes in memory, in the lexer's list, in the parser's
	// and in the tree, whether it was one character or a page.
	maxTokens = 500_000

	// pathBase and pathPerByte are what the parser may spend on paths, in
	// bytes: a paths' worth of 256 bytes for each byte of text is several
	// times what the most deeply indented of real documents (a Kubernetes
	// CRD) asks for, and less than the tree itself costs beside it.
	pathBase    = 16 << 20
	pathPerByte = 256
	// indexLen is a list's part of a path, `[123456]`, whatever the index is.
	indexLen = 8

	// firstWindow is how much of the text is lexed before anything is judged.
	firstWindow = 64 << 10

	maxDocuments = 100
	maxLeft      = 1000
)

// Each of these is wrapped by its caller in a *view.Error of its own, beside
// the name of the file or the input, so each reads as the end of a sentence
// about the document.
var (
	// ErrNesting is a document whose lists and mappings are nested deeper than
	// MaxNesting.
	ErrNesting = fmt.Errorf("nests lists and mappings more than %d deep, the most rta reads; flatten it", MaxNesting)
	// ErrPaths is a document that puts many values under a long path of keys.
	ErrPaths = errors.New("puts too many values under long, deeply nested keys")
	// ErrLeft is a document of values left out where the parser has to be left to
	// fill them in (nesting.leave).
	ErrLeft = fmt.Errorf("leaves out more than %d values of aliases, of tags or of ? keys, the most rta reads; "+
		"write null for them", maxLeft)
	// ErrTags is a document that the parser would lose a part of (swallows).
	ErrTags = errors.New("has a tag like !!str before an anchor or another tag, with no text after the two on that line, " +
		"and the YAML parser drops the key or the bracket that follows; write the anchor first, and one tag")
	// ErrTokens is a document of more words and marks than its caller takes.
	ErrTokens = errors.New("holds too many words and marks")
	// ErrDocuments is a file of a second document (only), or of so many markers
	// that they are not worth looking behind.
	ErrDocuments = fmt.Errorf("holds more than %d documents, and rta reads one from a file; put what they say in one", maxDocuments)
)

// refusal is one of the errors above in the words of the document it is about,
// for one whose limit goes with the document or with who asked.
type refusal struct {
	kind error
	says string
}

func (r refusal) Error() string { return r.says }
func (r refusal) Unwrap() error { return r.kind }

// limits is what the parser may be asked for: levels open at once, bytes of
// paths, and documents begun with a marker.
type limits struct{ depth, paths, documents int }

// lex is data as tokens, comments aside, once they have been judged, and what
// the parser would have to add to them (missing).
//
// A long text is lexed in windows that grow, each from the start, so that a
// document that is refused is refused for what its beginning costs: a token is
// some two hundred bytes for a character of text, and megabytes of brackets
// would be a gigabyte of tokens before the first of them was looked at. A
// lexer reads from left to right, so a window's tokens are the document's,
// but for the ones its end cuts short, which are left out of the judgement.
func lex(data []byte, most, documents int) (nesting, error) {
	if err := refuseRuns(data); err != nil {
		return nesting{}, err
	}
	text := string(data)
	judge := func(tokens token.Tokens) (nesting, error) {
		var tooMany error
		if len(tokens) > most {
			tooMany = refusal{ErrTokens, fmt.Sprintf("holds more than %d words and marks, the most rta reads at once; "+
				"split it (line %d goes past that)", most, tokens[most].Position.Line)}
			tokens = tokens[:most]
		}
		// The parser would leave the comments out too, and with none between them
		// what belongs together is side by side.
		n := nesting{tokens: slices.DeleteFunc(tokens, func(tk *token.Token) bool { return tk.Type == token.CommentType })}
		if err := respell(n.tokens); err != nil {
			return n, err
		}
		if err := n.weigh(limits{depth: MaxNesting, paths: pathBase + pathPerByte*len(text), documents: documents}); err != nil {
			return n, err
		}
		return n, tooMany
	}
	for end, held := nextWindow(text, 0, 0, most), 0; end < len(text); end = nextWindow(text, end, held, most) {
		window := tokenize(text[:end])
		if _, err := judge(window[:max(len(window)-2, 0)]); err != nil {
			return nesting{}, err
		}
		held = len(window)
	}
	return judge(tokenize(text))
}

// tokenize is lexer.Tokenize up to the first thing that is no YAML, where the
// parser stops whatever comes after it.
func tokenize(text string) token.Tokens {
	var s scanner.Scanner
	s.Init(text)
	var tokens token.Tokens
	for {
		more, err := s.Scan()
		if errors.Is(err, io.EOF) {
			return lastTag(tokens, text)
		}
		tokens.Add(more...)
		if err != nil {
			return tokens
		}
	}
}

// lastTag is tokens with the tag that text ends with, when nothing comes after it,
// not so much as a line break. The lexer drops that one, so that `a: !!str` was a
// null, and the empty text it is with a line break after it.
func lastTag(tokens token.Tokens, text string) token.Tokens {
	at := strings.LastIndexAny(text, " \r\n") + 1
	if !strings.HasPrefix(text[at:], "!") {
		// To the lexer a tag may begin after a tab, and goes on over one.
		tab := strings.Index(text[at:], "\t!")
		if tab < 0 {
			return tokens
		}
		at += tab + 1
	}
	// What else ends that way, a text or a comment, is in the tokens of it.
	for unread, i := text[at:], len(tokens)-1; i >= 0; i-- {
		of := tokens[i].Origin
		if strings.HasSuffix(of, unread) {
			return tokens
		}
		if !strings.HasSuffix(unread, of) {
			break
		}
		unread = strings.TrimSuffix(unread, of)
	}
	line := strings.LastIndexAny(text, "\r\n") + 1
	tokens.Add(token.Tag(text[at:], text[at:], &token.Position{
		Line:   1 + lineBreaks(text),
		Column: 1 + utf8.RuneCountInString(text[line:at]),
		Offset: 1 + utf8.RuneCountInString(text[:at]),
	}))
	return tokens
}

// nextWindow is where the window after the one that ends at end does. held is
// the tokens there were by then, of the most that are taken.
//
// It doubles while the text it adds is sparse, a page of it to a token, and
// where the text turns dense it grows by about the tokens that may still come:
// one that doubled over megabytes of brackets, after a string as long, made
// four times the tokens the text would have been refused for. It grows by a
// quarter however dense the text looks, since marks may be a string's, and
// each window is lexed from the start.
func nextWindow(text string, end, held, most int) int {
	last := min(max(2*end, firstWindow), len(text))
	least := end + end/4
	// A mark is a token, and ends the one before it.
	marks, take := 0, (max(most-held, 0)+most/4)/2
	directive := false
	for i := end; i < last; i++ {
		switch c := text[i]; {
		case c == '%':
			directive = true
		case c == '\n', c == '\r':
			directive = false
		case c == ' ' && directive:
		case c < '!', c >= '0' && c <= '9', c >= 'A' && c <= 'Z', c == '\\', c == '_', c >= 'a' && c <= 'z', c > '~',
			c == '.', c == '/', c == '$', c == '(', c == ')', c == ';', c == '=', c == '+', c == '^', c == '~':
			continue
		}
		if marks++; marks > take && i >= least && i >= firstWindow {
			return i
		}
	}
	return last
}

// level is a list or a mapping that is open: where its entries start, and what
// it adds to the path of each value in it.
type level struct {
	flow   bool // written with brackets, so closed by one and not by a column
	list   bool
	keyed  bool // a flow mapping whose entry has had its key
	column int
	keys   int // how many a block mapping has had
	marks  int // see nesting.marks
	path   int
}

// nesting follows the parser through a document's tokens: the levels that are
// open at each token are the calls the parser is inside of at that point.
//
// Where the parser is looser than YAML this is as loose, because it is the
// parser's memory that is being counted. A key under a dash on the line above,
// in the dash's own column, is not a mapping in that list to YAML, but to the
// parser it is, and the next dash under that key is a list in the mapping, so a
// page of `-` and `a:` with no indentation at all nests as deep as it is long.
// A tag with nothing after it on its line does the same: the parser takes the
// next thing for its value, at whatever column that stands.
type nesting struct {
	tokens token.Tokens
	open   []level
	depth  int
	path   int
	// marks counts the tags and anchors met since the last token that is
	// neither. The parser recurses into each; a value has at most one of each,
	// so only what is past two counts as nesting.
	marks     int
	documents int
	// spent is the bytes of path the parser has made by then.
	spent int

	// missing is what the parser would have to add, and left how much of that it
	// is left to.
	missing []missing
	left    int
	// retagged is set once a directive has given `!!` another meaning, after
	// which the parser gives an empty tag no value.
	retagged bool
	// odd is set for the rest of a document past what has to be left to the
	// parser with all that comes after it (add).
	odd *odd
}

// odd is something the parser reads in a way of its own, so that what comes
// after it is not for this to fill in: what it is, and what to write instead.
type odd struct{ is, instead string }

var (
	twoTags = odd{"a value with two tags, or with a tag before its anchor,", "write one tag, after the anchor"}
	noValue = odd{"a ? key that is no single value", "make the key a word"}
	noName  = odd{"an & or a * with no name after it", "put the value in quotes if it is text"}
	noList  = odd{"a !!seq before what is no list", "leave the tag out"}
	noBrace = odd{"a } in the column of the keys before it", "write it where the { is"}
)

func (n *nesting) push(l level) {
	l.marks = n.marks
	n.depth += 1 + extra(l.marks)
	n.path += l.path
	n.open = append(n.open, l)
}

func (n *nesting) pop() {
	l := n.open[len(n.open)-1]
	n.open = n.open[:len(n.open)-1]
	n.depth -= 1 + extra(l.marks)
	n.path -= l.path
}

func extra(marks int) int { return max(marks-2, 0) }

func (n *nesting) top() *level {
	if len(n.open) == 0 {
		return nil
	}
	return &n.open[len(n.open)-1]
}

// under sets what the innermost level adds to the path: the key, or the index,
// of the entry that is being read.
func (n *nesting) under(path int) {
	if l := n.top(); l != nil {
		n.path += path - l.path
		l.path = path
	}
}

// block is the innermost level when it is a block list, or a block mapping,
// whose entries start at column.
func (n *nesting) block(list bool, column int) bool {
	l := n.top()
	return l != nil && !l.flow && l.list == list && l.column == column
}

// closeBlocks ends the block lists and mappings that start to the right of
// column, up to the innermost bracket.
func (n *nesting) closeBlocks(column int) {
	for l := n.top(); l != nil && !l.flow && l.column > column; l = n.top() {
		n.pop()
	}
}

// entry is where a key or a dash stands: its line and column, the column of a
// dash that is all there is before it, or 0, and whether it is a tag's value,
// which it is wherever it stands.
type entry struct {
	line, column, dash int
	tagged             bool
	// at is the index of its first token.
	at int
	// mark is what a null in place of its value goes after: its colon, or its
	// dash, or its name when it has neither. An entry with none is no entry.
	mark *token.Token
	// empty is the mark of the entry before this one, when that has no value if
	// this one is a key.
	empty *token.Token
	// loose is a key the parser does not read as one thing (oneThing), or not
	// where it stands.
	loose bool
}

func (n *nesting) dash(at entry) {
	if !at.tagged {
		n.closeBlocks(at.column)
		if n.block(true, at.column) {
			return
		}
	}
	n.push(level{list: true, column: at.column, path: indexLen})
}

// key names the entry of a flow mapping, or opens or continues the block
// mapping whose keys start at a column. A pair written straight into a flow
// list, or after a flow mapping's entry has its key, is a mapping of its own,
// and the parser reads those by their columns too.
func (n *nesting) key(at entry, length int) {
	if l := n.top(); l != nil && l.flow && !l.list && !l.keyed {
		l.keyed = true
		n.under(length + 1)
		return
	}
	if !at.tagged {
		n.closeBlocks(at.column)
		if n.block(true, at.column) && at.dash != at.column {
			n.pop()
		}
		if n.block(false, at.column) {
			n.under(length + 1)
			n.nextKey(at)
			return
		}
	}
	n.push(level{column: at.column, path: length + 1, keys: 1})
}

func (n *nesting) openFlow(list bool) {
	l := level{flow: true, list: list}
	if list {
		l.path = indexLen
	}
	n.push(l)
}

// closeInFlow ends the blocks written inside the innermost bracket.
func (n *nesting) closeInFlow() {
	for l := n.top(); l != nil && !l.flow; l = n.top() {
		n.pop()
	}
}

func (n *nesting) closeFlow() {
	n.closeInFlow()
	if len(n.open) > 0 {
		n.pop()
	}
}

// passesOver reports whether a closing brace at a column closes no brace. The
// parser takes one in the column of the keys of a block mapping, wherever that
// is inside of the bracket, for the end of that mapping, and is still inside of
// the bracket after it. The mapping counts as open too: whether it is depends on
// how many keys it has had.
func (n *nesting) passesOver(column int) bool {
	for i := len(n.open) - 1; i >= 0 && !n.open[i].flow; i-- {
		if l := n.open[i]; !l.list && l.column == column {
			for len(n.open) > i+1 {
				n.pop()
			}
			return true
		}
	}
	return false
}

// nextFlowEntry is a comma, which ends the entry that was being read.
func (n *nesting) nextFlowEntry() {
	n.closeInFlow()
	if l := n.top(); l != nil && !l.list {
		l.keyed = false
		n.under(0)
	}
}

// weigh refuses tokens the parser would nest deeper than the limits, or do more
// than they allow for, and finds what it would have to add to them.
//
// It stops where the lexer found the text invalid: the parser looks for that
// before anything else, and builds nothing.
func (n *nesting) weigh(most limits) error {
	// prev is the last token and line where the text has come to. valueOf is the
	// key or the dash whose value is next, or nothing when something else was
	// read last, a tag or an anchor aside.
	var prev *token.Token
	var valueOf entry
	line, dash := 0, 0
	// more is how many of the next tokens are the rest of the one before them.
	more := 0
	// beside is the line a scalar has to be on, after a tag that swallows what
	// comes after it otherwise, or 0.
	beside := 0
	// The key a `:` belongs to is what was read last, a tag or an anchor on the
	// same line included. After a `?` it was opened there, and has the one value
	// that follows it.
	var key *entry
	length, asked := 0, false
	for i, tk := range n.tokens {
		if tk.Type == token.InvalidType {
			return nil
		}
		by := taker(0)
		if more == 0 {
			by = n.takes(i, prev, valueOf, asked)
			if beside > 0 && by == 0 && (tk.Position.Line != beside || !scalar(tk)) {
				return fmt.Errorf("%w (line %d)", ErrTags, beside)
			}
			beside = 0
		}
		column := tk.Position.Column
		if n.marks > 0 && token.ReservedTagKeyword(prev.Value) == token.SequenceTag && column > valueOf.column &&
			tk.Type != token.SequenceEntryType && tk.Type != token.SequenceStartType && !closes(tk) {
			// To the parser that is a list with nothing in it, and what is there
			// belongs to whichever mapping around it has its keys in that column.
			n.odd = &noList
		}
		switch by {
		case aTag:
			if !n.oneOfEach(i, prev) {
				return fmt.Errorf("%w (line %d)", ErrTags, prev.Position.Line)
			}
			n.emptied(prev, i)
			if asked {
				// The key has its value now, and the entry has none.
				n.leave()
			}
			n.marks, valueOf, dash = 0, entry{}, 0
		case aDash:
			n.emptied(valueOf.mark, i)
			n.marks, valueOf, dash = 0, entry{}, 0
		}
		at := n.after(entry{line: tk.Position.Line, column: column, dash: dash, at: i}, valueOf, tk)
		// An anchor alone on the line of its key or its dash is an empty value
		// to the parser when what comes next is to its left. After any other
		// tag or anchor, what comes next is the value.
		alone := n.marks == 1 && prev.Type == token.AnchorType && valueOf.line == prev.Position.Line
		at.tagged = n.marks > 0 && !alone
		if asked && n.marks > 0 && (tk.Position.Line != line || closes(tk)) {
			// The tag after a `?` is all of the key, and it has no value.
			n.leave()
		}
		marks, next := 0, entry{}
		switch tk.Type {
		case token.DirectiveType:
			n.retagged = n.retagged || n.redefinesTags(i)
			key = nil
		case token.DocumentHeaderType, token.DocumentEndType:
			n.open, n.depth, n.path, n.odd = n.open[:0], 0, 0, nil
			key = nil
			if tk.Type == token.DocumentHeaderType {
				n.documents++
			}
		case token.SequenceStartType, token.MappingStartType:
			n.openFlow(tk.Type == token.SequenceStartType)
			key = nil
		case token.SequenceEndType, token.MappingEndType:
			if tk.Type == token.MappingEndType && n.passesOver(column) {
				n.odd = &noBrace
				n.leave()
			} else {
				n.endEntry(i, prev, valueOf, key, asked)
				n.closeFlow()
			}
			key = nil
		case token.CollectEntryType:
			n.endEntry(i, prev, valueOf, key, asked)
			n.nextFlowEntry()
			key = nil
		case token.SequenceEntryType:
			n.fill(i, at.empty)
			n.dash(at)
			key, next = nil, entry{line: at.line, column: column, dash: column, mark: tk}
		case token.MappingValueType:
			if key != nil {
				next = entry{line: key.line, column: n.begins(*key, i), mark: tk}
				if !asked {
					n.key(n.asOne(*key, i), length)
				}
			}
			key, asked = nil, false
		case token.MappingKeyType:
			n.fill(i, at.empty)
			n.key(at, 0)
			key, asked = &at, true
		default:
			if more > 0 {
				more, length = more-1, len(tk.Value)
				continue
			}
			mark := tk.Type == token.TagType || tk.Type == token.AnchorType
			joined := key != nil && (prev.Type == token.MappingKeyType || n.marks > 0 && line == tk.Position.Line &&
				(prev.Type != token.AnchorType || tk.Type != token.MergeKeyType))
			if !joined {
				key, asked = &at, false
			}
			length = len(tk.Value)
			if !n.named(i) {
				n.odd = &noName
			}
			if asked {
				// The parser has the key in the path once it has read it, and
				// whether a colon comes after it or not.
				n.under(length + 1)
				if key.mark == nil {
					key.mark = tk
				}
			}
			if mark {
				if n.marks > 0 && swallows(prev) {
					beside = tk.Position.Line
				}
				if n.marks > 0 && prev.Type == token.TagType && (tk.Type == token.TagType || !single(prev)) {
					n.odd = &twoTags
				}
				marks, next = n.marks+1, valueOf
			} else if asked {
				next = entry{line: key.line, column: key.column, mark: key.mark}
				if end := min(len(n.tokens), i+1+rest(n.tokens[i:])); !oneThing(n.tokens[key.at+1 : end]) {
					next.mark = nil
					n.odd = &noValue
				}
			}
		}
		n.marks = marks
		if tk.Type == token.SequenceEntryType {
			dash = column
		} else if marks == 0 {
			dash = 0
		}
		prev, line, valueOf, more = tk, tk.Position.Line, next, rest(n.tokens[i:])
		n.spent += n.path
		if refused := n.past(most, extra(marks)); refused != nil {
			return fmt.Errorf("%w (line %d goes past that)", refused, line)
		}
	}
	if end := len(n.tokens); n.unvalued(end, prev, asked) {
		n.emptied(prev, end)
	}
	return nil
}

// past is the limit that has been passed, if one has.
func (n *nesting) past(most limits, marks int) error {
	switch {
	case n.depth+marks > most.depth:
		return ErrNesting
	case n.spent > most.paths:
		return refusal{ErrPaths, fmt.Sprintf("puts so many values under long, deeply nested keys that the paths to them come to "+
			"more than %s, the most rta reads in one of its size; shorten the keys or nest them less", format.Bytes(most.paths))}
	case n.left > maxLeft && n.odd != nil:
		return refusal{ErrLeft, fmt.Sprintf("has %s and rta reads one only with up to %d keys and blank values after it; %s",
			n.odd.is, maxLeft, n.odd.instead)}
	case n.left > maxLeft:
		return ErrLeft
	case n.documents > most.documents:
		return ErrDocuments
	}
	return nil
}

// closes reports whether a token ends an entry in brackets.
func closes(tk *token.Token) bool {
	return tk.Type == token.CollectEntryType || tk.Type == token.SequenceEndType || tk.Type == token.MappingEndType
}

// rest is how many tokens after the first are the rest of it: the text
// of a block scalar, and the name of an anchor or an alias. The parser puts the
// texts together first, so to it a `|` after an `&` is the name with its text.
func rest(tokens token.Tokens) int {
	switch tokens[0].Type {
	case token.LiteralType, token.FoldedType:
		return 1
	case token.AnchorType, token.AliasType:
		if len(tokens) > 1 && tokens[1].Indicator == token.BlockScalarIndicator {
			return 2
		}
		return 1
	}
	return 0
}

// swallows reports whether the parser loses a token over a tag that has another
// mark after it, unless a scalar follows on the line of that one. For the value of
// a tag that is a scalar's it reads one thing and passes over it. Where that is an
// anchor or another tag with its own value on a later line, or with a third mark or
// nothing for one, it has read that value and passed over it by then, and what it
// passes over is what comes next: a key, which nobody is told was dropped, or the
// bracket that ends the list it is in, so that a page of them nests as deep as it
// is long.
func swallows(tag *token.Token) bool {
	_, scalar := empty[token.ReservedTagKeyword(tag.Value)]
	return tag.Type == token.TagType && scalar
}

// scalar reports whether a token is a single value, or begins one.
func scalar(tk *token.Token) bool {
	switch tk.Type {
	case token.MergeKeyType:
		return false
	case token.AliasType:
		return true
	}
	return tk.Indicator == token.NotIndicator || tk.Indicator == token.QuotedScalarIndicator || tk.Indicator == token.BlockScalarIndicator
}

// named reports whether the token at an index has the name it needs, if it does:
// a word or a quoted one, on whatever line. A null put where the name of an
// anchor or an alias is missing would be its name.
func (n *nesting) named(i int) bool {
	switch n.tokens[i].Type {
	case token.AnchorType, token.AliasType:
		if i+1 == len(n.tokens) {
			return false
		}
		next := n.tokens[i+1].Indicator
		return next == token.NotIndicator || next == token.QuotedScalarIndicator
	}
	return true
}
