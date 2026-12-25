package jsonc

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

// strict reads a text as jsonc-parser does, which is the parser of VS Code and of the CLIs
// that take a file whole or not at all (its 3.3.1, with a comma allowed behind the last
// value): token by token, and by the same steps, so that what the two disagree on is found
// here and not by whoever writes a file for it.
//
// What a file says to one of them and not to the other is where a rule can be hidden, so
// this is a second reading of the format and shares nothing with Strip.
type strict struct {
	text   []byte
	pos    int
	token  string // the one that is looked at, "" at the end
	wrong  bool
	tokens []string // without a comma behind the last value
}

func readStrictly(text []byte) (tokens []string, ok bool) {
	s := &strict{text: text}
	s.next()
	if !s.value() || s.token != "" {
		return nil, false
	}
	return s.tokens, !s.wrong
}

func (s *strict) next() {
	for {
		from := s.pos
		if from >= len(s.text) {
			s.token = ""
			return
		}
		switch c := s.text[from]; {
		case strings.IndexByte(" \t\r\n", c) >= 0:
			s.pos++
			continue
		case strings.IndexByte("{}[]:,", c) >= 0:
			s.pos++
		case c == '"':
			s.str()
		case bytes.HasPrefix(s.text[from:], []byte("//")):
			for s.pos < len(s.text) && s.text[s.pos] != '\n' && s.text[s.pos] != '\r' {
				s.pos++
			}
			continue
		case bytes.HasPrefix(s.text[from:], []byte("/*")):
			_, after, closed := bytes.Cut(s.text[from+2:], []byte("*/"))
			s.wrong = s.wrong || !closed
			s.pos = len(s.text) - len(after)
			continue
		case s.isDigit(from) || c == '-' && s.isDigit(from+1):
			s.number()
		default:
			for s.pos < len(s.text) && strings.IndexByte(" \t\r\n{}[]\":,/", s.text[s.pos]) < 0 {
				s.pos++
			}
			if word := string(s.text[from:s.pos]); word != "true" && word != "false" && word != "null" {
				s.wrong = true
				s.pos = max(s.pos, from+1)
				continue
			}
		}
		s.token = string(s.text[from:s.pos])
		return
	}
}

func (s *strict) isDigit(at int) bool {
	return at < len(s.text) && s.text[at] >= '0' && s.text[at] <= '9'
}

func (s *strict) digits() bool {
	from := s.pos
	for s.isDigit(s.pos) {
		s.pos++
	}
	return s.pos > from
}

func (s *strict) isAt(any string) bool {
	return s.pos < len(s.text) && strings.IndexByte(any, s.text[s.pos]) >= 0
}

func (s *strict) number() {
	if s.isAt("-") {
		s.pos++
	}
	if s.isAt("0") {
		s.pos++
	} else {
		s.digits()
	}
	if s.isAt(".") {
		s.pos++
		if !s.digits() {
			s.wrong = true
			return
		}
	}
	if s.isAt("eE") {
		s.pos++
		if s.isAt("+-") {
			s.pos++
		}
		s.wrong = !s.digits() || s.wrong
	}
}

func (s *strict) str() {
	for s.pos++; s.pos < len(s.text); s.pos++ {
		switch c := s.text[s.pos]; {
		case c == '"':
			s.pos++
			return
		case c == '\n' || c == '\r':
			s.wrong = true
			return
		case c < ' ':
			s.wrong = true
		case c == '\\':
			s.pos++
			if s.isAt("u") {
				for range 4 {
					if s.pos++; !s.isAt("0123456789abcdefABCDEF") {
						s.wrong = true
						return
					}
				}
			} else if !s.isAt("\"\\/bfnrt") {
				s.wrong = true
			}
		}
	}
	s.pos, s.wrong = len(s.text), true
}

func (s *strict) take() {
	s.tokens = append(s.tokens, s.token)
	s.next()
}

func (s *strict) value() bool {
	switch s.token {
	case "{", "[":
		return s.list(map[string]string{"{": "}", "[": "]"}[s.token])
	case "", "}", "]", ":", ",":
		return false
	}
	s.take()
	return true
}

func (s *strict) list(end string) bool {
	s.take()
	for first := true; s.token != end; first = false {
		if !first {
			if s.token != "," {
				return false
			}
			s.next()
			if s.token == end {
				break
			}
			s.tokens = append(s.tokens, ",")
		}
		if end == "}" {
			if !strings.HasPrefix(s.token, `"`) {
				return false
			}
			if s.take(); s.token != ":" {
				return false
			}
			s.take()
		}
		if !s.value() {
			return false
		}
	}
	s.take()
	return true
}

// deepest is where encoding/json gives up on a value inside another, which their parser
// does not. Who reads a file for a client that would read on has to say so.
const deepest = 10000

// What Strip leaves is JSON where their parser takes the file, of the same tokens, and is
// none where theirs does not, but for what Lax is there to find.
//
// A carriage return ends a comment to theirs and not to others, so who reads a file for one
// that goes by it has made it the end of a line before.
func FuzzStrip(f *testing.F) {
	for _, seed := range []string{
		"{\"a\": 1/**/2}", "tr/**/ue", "\"a\"/**/\"b\"", "[1/* */,2]", "1//\n2", "{\"a\" /*:*/ : 1}", "/**/1/**/", "[1,/*]*/]",
		"[1,]", "{\"a\": [1,],}", "[,]", "{,}", "[1,,]", "[1,,2]", "{\"a\",}", "{\"a\":,}", ",", "1,", "[1] ,",
		"{} // no end of line", "{} //", "{} /", "{} /* no end", "{} /*/", "{}/***/", "1/2", "/ /1",
		"{'a': 1}", "['a']", "{a: 1}", "[undefined]", "[True]", "[nul]", "[truefalse]",
		"[01]", "[-]", "[-0]", "[- 1]", "[+1]", "[.5]", "[1.]", "[1.e1]", "[1e]", "[1E+]", "[1e400]", "[0x10]", "[1.5e-3]", "[NaN]", "[1_0]",
		"[\"a\tb\"]", "[\"a\nb\"]", "[\"a\x00b\"]", "[\"\x7f\"]", "[\"\\x41\"]", "[\"\\u00\"]", "[\"\\u00zz\"]", "[\"\\ud800\"]", "[\"\\", "[\"\\\"]", "[\"\\\n\"]",
		"\ufeff{}", "{\ufeff}", "[1\ufeff]", "[\"\ufeff\"]", "[1\u00a0]", "[1\u2028]", "// a\u2028[1", "[1\v]", "[1\f,2]",
		"[\xff]", "[\"\xff\"]", "// \xff\n1", "", " ", "//", "[", "{\"a\"", "[1 2]", "[[1]2]", "{\"a\":1\"b\":2}", "{1:2}", "[}", "{]", "[1}",
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		data = bytes.ReplaceAll(data, []byte("\r"), []byte("\n"))
		if bytes.Count(data, []byte("["))+bytes.Count(data, []byte("{")) > deepest {
			return
		}
		left := Strip(data)
		tokens, ok := readStrictly(data)
		if got := json.Valid(left); got != ok && !Lax(data) {
			t.Fatalf("%q is JSON here: %v, and to their parser: %v", data, got, ok)
		}
		if !ok {
			return
		}
		if Lax(data) {
			t.Fatalf("%q is said to be one their parser does not take", data)
		}
		var compact bytes.Buffer
		if err := json.Compact(&compact, left); err != nil {
			t.Fatal(err)
		}
		if got, want := compact.String(), strings.Join(tokens, ""); got != want {
			t.Fatalf("%q reads as %s, and to their parser as %s", data, got, want)
		}
	})
}
