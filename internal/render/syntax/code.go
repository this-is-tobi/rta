package syntax

import "strings"

type words map[string]bool

func set(list string) words {
	out := words{}
	for _, w := range strings.Fields(list) {
		out[w] = true
	}
	return out
}

// quote is a way a language writes a string.
type quote struct {
	open, close string
	// escapes says a backslash takes the character after it, so \" ends nothing.
	escapes bool
	// lines says the string may go on past the end of its line.
	lines bool
}

// language is what tells the parts of a text apart in one that is made of words,
// strings and comments, which is most of them: a table and not a scanner, so that one
// more costs a few lines (languages.go).
type language struct {
	// comments open a comment that runs to the end of the line: anywhere, only after a
	// blank, and only where nothing but blanks is before them. The second is the shell's
	// and the reason `$#` and `a#b` are not one.
	comments, spaced, leading []string
	// block is what a comment over lines opens and closes with.
	block [2]string
	// quotes in the order they are tried, so a longer opening goes first.
	quotes []quote
	// word is what a word may hold beside letters, digits and "_".
	word string

	keywords, values words
	// fold reads a keyword in either case, and first only the first word of a line.
	fold, first bool
	// opens says the first word of a line that ends in "{" is a keyword: a block's type.
	opens bool

	// pair is what makes the word or the string before it a key: ":" or "=".
	pair string
	// tight says no blank may stand between them, and leads that a key is the first
	// thing on its line.
	tight, leads bool
	// bare says what follows a key is written without quotes to the end of the line, as
	// an ini file writes it, where an apostrophe opens nothing.
	bare bool
	// sections says a line that is one word in brackets names what follows it.
	sections bool
	// variables says "$" opens a variable's name, and here that << opens a here document.
	variables, here bool
}

// reader is a language on its way through a text.
type reader struct {
	*language
	*scanner
	i int
	// lead is whether nothing but blanks is before i on its line, and gap whether a
	// blank is.
	lead, gap bool
	// depth is how many brackets are open, inside which a line in brackets is a value.
	depth int
	// dead is, for each quote, how far no close was found: what keeps a text of openings
	// nothing closes from being searched to its end once for each. The last is "${"'s.
	dead []int
	// until is the word the here document opened on this line ends at, and noHere says
	// one of them never did, after which none is looked for.
	until  string
	noHere bool
}

func (l *language) read(s *scanner) {
	r := &reader{language: l, scanner: s, lead: true, gap: true, dead: make([]int, len(l.quotes)+1)}
	for r.i < len(r.text) {
		from := r.i
		r.next()
		s.looked += r.i - from
	}
}

// next takes one token, which is at least one byte.
func (r *reader) next() {
	c := r.text[r.i]
	switch {
	case c == '\n':
		// A line ended by a backslash goes on, so what opens the next one leads nothing.
		r.lead, r.gap = r.i == 0 || r.text[r.i-1] != '\\', true
		r.i++
		r.document()
		return
	case blank(c):
		r.i++
		r.gap = true
		return
	case r.comment(), r.section():
		return
	}
	lead := r.lead
	switch {
	case r.str(lead):
	case r.variable():
	case r.heredoc():
	case letter(c) || r.is(r.i, r.word) || r.signed():
		r.token(lead)
		return
	default:
		switch c {
		case '[':
			r.depth++
		case ']':
			r.depth--
		}
		r.i++
	}
	r.lead, r.gap = false, false
}

func (r *reader) comment() bool {
	if open, shut := r.block[0], r.block[1]; r.has(r.i, open) {
		end := r.past(r.i+len(open), shut)
		if end < 0 {
			end = len(r.text)
		}
		r.take(Comment, end)
		return true
	}
	if !r.hasAny(r.comments) && (!r.gap || !r.hasAny(r.spaced)) && (!r.lead || !r.hasAny(r.leading)) {
		return false
	}
	r.take(Comment, r.line(r.i))
	return true
}

func (r *reader) hasAny(openings []string) bool {
	for _, o := range openings {
		if r.has(r.i, o) {
			return true
		}
	}
	return false
}

// section takes a line that is a name in brackets and nothing else but a comment.
func (r *reader) section() bool {
	if !r.sections || !r.lead || r.depth > 0 || r.text[r.i] != '[' {
		return false
	}
	eol := r.line(r.i)
	n := strings.IndexByte(r.text[r.i:eol], ']')
	if n < 0 {
		return false
	}
	end := r.i + n + 1
	for end < eol && r.text[end] == ']' {
		end++
	}
	if after := r.blanks(end); !r.ends(after) && !r.is(after, "#;") {
		return false
	}
	r.take(Title, end)
	return true
}

// str takes a string, or the key it is where what makes one follows it.
func (r *reader) str(lead bool) bool {
	for n, q := range r.quotes {
		if r.i < r.dead[n] || !r.has(r.i, q.open) {
			continue
		}
		end, closed := r.closing(r.i+len(q.open), q)
		if !closed {
			r.dead[n] = end
			continue
		}
		if r.keyed(end, lead) {
			r.take(Key, end)
			r.value()
			return true
		}
		r.take(String, end)
		return true
	}
	return false
}

// closing is where the string opened before i ends, or how far its end was looked for.
func (s *scanner) closing(i int, q quote) (end int, closed bool) {
	from := i
	defer func() { s.looked += end - from + 1 }()
	for i < len(s.text) {
		switch {
		case s.has(i, q.close):
			return i + len(q.close), true
		case s.text[i] == '\n' && !q.lines:
			return i, false
		case q.escapes && s.text[i] == '\\' && i+1 < len(s.text) && (q.lines || s.text[i+1] != '\n'):
			i += 2
		default:
			i++
		}
	}
	return len(s.text), false
}

// keyed reports whether what ends at end is a key.
func (r *reader) keyed(end int, lead bool) bool {
	if r.pair == "" || (r.leads && !lead) {
		return false
	}
	if !r.tight {
		end = r.blanks(end)
	}
	// Not where it is half of a comparison or an arrow.
	return r.is(end, r.pair) && !r.is(end+1, "=~>")
}

// value takes what a key is given, in a language that writes it bare.
func (r *reader) value() {
	if !r.bare {
		return
	}
	start := r.blanks(r.blanks(r.i) + 1)
	r.i, r.gap = start, true
	if r.ends(start) || r.is(start, `"'`) {
		return
	}
	end := start
	for !r.ends(end) {
		if r.i = end; blankBefore(r.text, end) && r.hasAny(r.spaced) {
			break
		}
		end++
	}
	r.looked += end - start
	r.i = end
	if word := strings.TrimRight(r.text[start:end], " \t\r"); literal(word, r.values) {
		r.mark(Value, start, start+len(word))
	}
}

func blankBefore(text string, i int) bool { return i > 0 && blank(text[i-1]) }

// variable takes a shell variable: $a, ${a:-b}, $1, $?.
func (r *reader) variable() bool {
	if !r.variables || r.text[r.i] != '$' {
		return false
	}
	end := r.i + 1
	switch last := len(r.dead) - 1; {
	case r.is(end, "{"):
		if r.i < r.dead[last] {
			return false
		}
		shut, closed := r.closing(end+1, quote{close: "}"})
		if !closed {
			r.dead[last] = shut
			return false
		}
		end = shut
	case r.is(end, "#?$!@*-"):
		end++
	default:
		for end < len(r.text) && letter(r.text[end]) {
			end++
		}
	}
	if end == r.i+1 {
		return false
	}
	r.take(Key, end)
	return true
}

// heredoc takes the opening of a here document, whose text begins on the next line.
func (r *reader) heredoc() bool {
	if !r.here || !r.has(r.i, "<<") {
		return false
	}
	if r.has(r.i, "<<<") {
		r.i += 3
		return true
	}
	at := r.i + 2
	if r.is(at, "-~") {
		at++
	}
	around := ""
	if r.is(at, `'"`) {
		around = r.text[at : at+1]
		at++
	}
	end := at
	for end < len(r.text) && letter(r.text[end]) {
		end++
	}
	if end == at || (around != "" && !r.has(end, around)) {
		return false
	}
	if !r.noHere && r.until == "" {
		r.until = r.text[at:end]
	}
	r.take(Mark, end+len(around))
	return true
}

// document takes the here document the line before opened, up to the line that is its
// word and nothing else.
func (r *reader) document() {
	word := r.until
	if r.until = ""; word == "" {
		return
	}
	for at := r.i; at < len(r.text); {
		eol := r.line(at)
		if strings.Trim(r.text[at:eol], " \t\r") == word {
			r.take(String, at)
			r.take(Mark, eol)
			return
		}
		at = eol + 1
	}
	r.noHere = true
}

// signed reports whether a number with its sign begins here.
func (r *reader) signed() bool {
	return r.is(r.i, "-+") && r.i+1 < len(r.text) && digit(r.text[r.i+1]) && (r.i == 0 || !letter(r.text[r.i-1]))
}

// token takes a word, and says what it is.
func (r *reader) token(lead bool) {
	end := r.i + 1
	for end < len(r.text) && (letter(r.text[end]) || r.is(end, r.word)) {
		end++
	}
	if digit(r.text[r.i]) || r.signed() {
		end = r.number(end)
	}
	word := r.text[r.i:end]
	name := word
	if r.fold {
		name = strings.ToLower(word)
	}
	kind := Plain
	switch {
	case r.keyed(end, lead):
		r.lead, r.gap = false, false
		r.take(Key, end)
		r.value()
		return
	case r.keywords[name] && (lead || !r.first):
		kind = Keyword
	case lead && r.opens && strings.HasSuffix(strings.TrimRight(r.text[end:r.line(end)], " \t\r"), "{"):
		kind = Keyword
	case literal(name, r.values):
		kind = Value
	}
	r.take(kind, end)
	// `export A=1` gives A a value as `A=1` does.
	r.lead, r.gap = lead && kind == Keyword && r.leads, false
}

// number is where the number that goes at least to end does: past a point, the sign of
// an exponent, and through a date.
func (r *reader) number(end int) int {
	if from := r.i; end-from == 4 && dated(r.text[from:min(from+10, len(r.text))]) {
		for end < len(r.text) && (digit(r.text[end]) || r.is(end, "-:.+TtZz")) {
			end++
		}
		return end
	}
	for end < len(r.text) {
		switch {
		case letter(r.text[end]):
		case r.is(end, ".") && end+1 < len(r.text) && digit(r.text[end+1]):
		case r.is(end, "+-") && r.text[end-1]|0x20 == 'e' && end+1 < len(r.text) && digit(r.text[end+1]) && !r.has(r.i, "0x"):
		default:
			return end
		}
		end++
	}
	return end
}

// take marks what goes from here to end, and goes there.
func (r *reader) take(kind Kind, end int) {
	if kind != Plain {
		r.mark(kind, r.i, end)
	}
	r.i = end
}
