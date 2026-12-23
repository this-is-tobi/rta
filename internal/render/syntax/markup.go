package syntax

// readMarkup goes through XML and HTML: the tags, and the text between them as it is.
func readMarkup(s *scanner) {
	for i := 0; i < len(s.text); {
		if s.text[i] != '<' {
			i++
			s.looked++
			continue
		}
		switch {
		case s.has(i, "<!--"):
			i = s.upTo(Comment, i, "-->")
		case s.has(i, "<![CDATA["):
			i = s.upTo(Plain, i, "]]>")
		case s.has(i, "<!"), s.has(i, "<?"):
			i = s.upTo(Mark, i, ">")
		default:
			name := i + 1
			if s.is(name, "/") {
				name++
			}
			end := name
			for end < len(s.text) && named(s.text[end]) {
				end++
			}
			if end == name || digit(s.text[name]) {
				i++
				s.looked++
				continue
			}
			s.mark(Keyword, name, end)
			s.looked += end - i
			i = s.attributes(end)
		}
	}
}

// upTo marks what goes from i to the end of what, or of the text.
func (s *scanner) upTo(kind Kind, i int, what string) int {
	end := s.past(i, what)
	if end < 0 {
		end = len(s.text)
	}
	s.mark(kind, i, end)
	return end
}

// attributes reads a tag from after its name to where it closes. A quote nothing closes is
// looked for to the end of the text once, since any other of its kind would close it.
func (s *scanner) attributes(i int) int {
	from := i
	defer func() { s.looked += i - from }()
	for i < len(s.text) {
		switch c := s.text[i]; {
		case c == '>':
			i++
			return i
		case c == '<':
			return i // the tag was never closed, and this is the next one
		case c == '"' || c == '\'':
			end, closed := s.closing(i+1, quote{close: string(rune(c)), lines: true})
			if !closed {
				i++
				continue
			}
			s.mark(String, i, end)
			i = end
		case named(c):
			end := i + 1
			for end < len(s.text) && named(s.text[end]) {
				end++
			}
			s.mark(Key, i, end)
			i = end
		default:
			i++
		}
	}
	return i
}

// named reports whether b is part of an element's or an attribute's name.
func named(b byte) bool { return letter(b) || b == '-' || b == ':' || b == '.' || b == '@' }
