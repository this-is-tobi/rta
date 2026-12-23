package syntax

import "strings"

var yamlValues = set("true false null ~ True False Null TRUE FALSE NULL")

// yamlReader goes through YAML a line at a time: what a line says turns on how far in
// it is and on what the line before opened, which is no table's to say.
type yamlReader struct {
	*scanner
	// flow is how many brackets are open, inside which a line says nothing by itself.
	flow int
}

var yamlQuotes = map[byte]quote{'"': {close: `"`, escapes: true, lines: true}, '\'': {close: `'`, lines: true}}

func readYAML(s *scanner) {
	r := &yamlReader{scanner: s}
	for i := 0; i < len(s.text); i++ {
		from := i
		i = r.oneLine(i)
		s.looked += i - from + 1
	}
}

// oneLine reads the line that begins at start, and what it opens, and returns where the
// last line it read ends.
func (r *yamlReader) oneLine(start int) int {
	i := r.blanks(start)
	switch {
	case r.ends(i):
		return i
	case r.text[i] == '#':
		return r.remark(i)
	case r.flow > 0:
		return r.inFlow(i)
	case i == start && r.text[i] == '%':
		eol := r.line(i)
		r.mark(Mark, i, eol)
		return eol
	case i == start && (r.has(i, "---") || r.has(i, "...")) && r.stands(i+3):
		r.mark(Mark, i, i+3)
		return r.node(r.blanks(i+3), start, -1)
	}
	return r.node(i, start, -1)
}

// node reads what a line holds from i on, on the line that begins at start. What it
// belongs to is parent cells in, which a block of text has to be further in than.
func (r *yamlReader) node(i, start, parent int) int {
	keyed := false
	for {
		if r.ends(i) {
			return i
		}
		switch c := r.text[i]; {
		case c == '#' && (i == start || blankBefore(r.text, i)):
			return r.remark(i)
		case !keyed && (c == '-' || c == '?') && r.stands(i+1):
			parent = i - start
			i = r.blanks(i + 1)
			continue
		case (c == '&' || c == '*' || c == '!') && !r.stands(i+1):
			end := i + 1
			for !r.stands(end) {
				end++
			}
			r.mark(Mark, i, end)
			i = r.blanks(end)
			continue
		case c == '[' || c == '{':
			return r.inFlow(i)
		case c == '|' || c == '>':
			if end, ok := r.block(i, parent); ok {
				return end
			}
		case c == '"' || c == '\'':
			if end, ok := r.quoted(i); ok {
				if after := r.blanks(end); !keyed && r.is(after, ":") && r.stands(after+1) {
					r.mark(Key, i, end)
					keyed, parent = true, i-start
					i = r.blanks(after + 1)
					continue
				}
				r.mark(String, i, end)
				return r.rest(end)
			}
		}
		end, colon := r.plain(i, !keyed)
		if !colon {
			r.scalar(i, end)
			return r.rest(end)
		}
		r.mark(Key, i, end)
		keyed, parent = true, i-start
		i = r.blanks(r.blanks(end) + 1)
	}
}

// plain is where the scalar written without quotes that begins at i ends: at a comment,
// at the end of the line, and at the colon that makes a key of it where it may be one.
func (r *yamlReader) plain(i int, mayBeKey bool) (end int, colon bool) {
	from := i
	defer func() { r.looked += i - from + 1 }()
	for ; !r.ends(i); i++ {
		if r.text[i] == '#' && blankBefore(r.text, i) {
			break
		}
		if mayBeKey && r.text[i] == ':' && r.stands(i+1) {
			colon = true
			break
		}
	}
	return from + len(strings.TrimRight(r.text[from:i], " \t\r")), colon
}

func (r *yamlReader) scalar(from, to int) {
	if literal(r.text[from:to], yamlValues) {
		r.mark(Value, from, to)
	}
}

// rest reads what may follow a value on its line, which is a comment.
func (r *yamlReader) rest(i int) int {
	if at := r.blanks(i); r.is(at, "#") && at > i {
		return r.remark(at)
	}
	return r.line(i)
}

func (r *yamlReader) remark(i int) int {
	eol := r.line(i)
	r.mark(Comment, i, eol)
	return eol
}

// block reads a block of text: what opens it, and every line further in than parent,
// which is the text it is whatever it looks like. A script in a manifest has comments
// and colons of its own, and none of them is the manifest's.
func (r *yamlReader) block(i, parent int) (end int, ok bool) {
	head := i + 1
	for r.is(head, "+-0123456789") {
		head++
	}
	after := r.blanks(head)
	if !r.ends(after) && (after == head || r.text[after] != '#') {
		return 0, false
	}
	r.mark(Mark, i, head)
	end = r.rest(head)
	for end < len(r.text) {
		in := r.blanks(end + 1)
		if !r.ends(in) && in-end-1 <= parent {
			break
		}
		end = r.line(in)
	}
	return end, true
}

// quoted is where the string that opens at i ends. One that nothing closes is looked for
// to the end of the text, and is the last of its kind to be: a quote that opens another
// further on would have closed this one.
func (r *yamlReader) quoted(i int) (end int, ok bool) {
	for end = i + 1; ; {
		if end, ok = r.closing(end, yamlQuotes[r.text[i]]); !ok {
			return 0, false
		}
		// Two of them are one of the string's own.
		if r.text[i] != '\'' || !r.is(end, "'") {
			return end, true
		}
		end++
	}
}

// inFlow reads what is between brackets, up to the last one or the end of the line.
func (r *yamlReader) inFlow(i int) int {
	for !r.ends(i) {
		switch c := r.text[i]; {
		case blank(c) || c == ',' || c == ':':
			i++
		case c == '[' || c == '{':
			r.flow++
			i++
		case c == ']' || c == '}':
			i++
			if r.flow--; r.flow <= 0 {
				r.flow = 0
				return r.rest(i)
			}
		case c == '#' && blankBefore(r.text, i):
			return r.remark(i)
		default:
			i = r.flowed(i)
		}
	}
	return i
}

// flowed reads one scalar between brackets.
func (r *yamlReader) flowed(i int) int {
	if c := r.text[i]; c == '"' || c == '\'' {
		if end, ok := r.quoted(i); ok {
			kind := String
			if r.is(r.blanks(end), ":") {
				kind = Key
			}
			r.mark(kind, i, end)
			return end
		}
	}
	end := i + 1
	for !r.ends(end) && !r.is(end, ",[]{}") {
		if r.text[end] == '#' && blankBefore(r.text, end) {
			break
		}
		if r.text[end] == ':' && (r.stands(end+1) || r.is(end+1, ",[]{}")) {
			break
		}
		end++
	}
	r.looked += end - i
	to := i + len(strings.TrimRight(r.text[i:end], " \t\r"))
	switch {
	case r.is(end, ":"):
		r.mark(Key, i, to)
	case r.is(i, "&*!"):
		r.mark(Mark, i, to)
	default:
		r.scalar(i, to)
	}
	return end
}
