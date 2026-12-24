// Package jsonlayout lays a JSON document out over lines, for a person to read, without
// changing anything the document says.
package jsonlayout

import (
	"bytes"
	"encoding/json"
	"strings"
	"unicode/utf8"
)

// Indent is src with a line for each member and item, indented two spaces a level, and
// ok false for what is not one JSON document or would grow past any use laid out.
//
// Whitespace is all that changes: a number keeps every digit, a key sent twice is there
// twice, and nothing is escaped that was not. JSON is UTF-8 by definition (RFC 8259) and
// json.Indent does not check, so a text that is not is refused here.
func Indent(src []byte) (laid string, ok bool) {
	var out bytes.Buffer
	if !utf8.Valid(src) || !fits(src, most(len(src))) || json.Indent(&out, src, "", "  ") != nil {
		return "", false
	}
	return strings.TrimRight(out.String(), " \t\r\n"), true
}

// most is how large the indented form of an n-byte document may be before
// it is left as it was: four times the document, and 64 KiB more so a
// small one is never refused. Indenting is not bounded by the document, which is
// what this is for. Each line is indented two spaces per level and JSON may
// nest 10000 levels, so 22 KB of brackets and zeros asked json.Indent for
// 220 MB and a 1 MiB body for about 10 GB — an out-of-memory kill of the
// process, which for `rta mcp serve` is every tool an agent had open, on a
// body any fetched server chooses. What real responses need is far less: an
// API's own pretty-printing is well under twice its compact form, and a flat
// array of one-digit numbers, about the worst an ordinary body gets, is two
// and a half times.
func most(n int) int { return 4*n + 64<<10 }

// fits reports whether json.Indent, with no prefix and a two-space
// indent, would write at most limit bytes for src — without writing them. It
// follows appendIndent in encoding/json byte for byte: whitespace outside a
// string is dropped, a colon gains a space, a comma and a close bracket a
// newline and the indent of their level, and an open bracket one on the
// level inside it, unless the bracket closes at once.
//
// Whitespace after the value is the exception, and the one most documents have:
// json.Indent's scanner reports it as the end of the value, not as space to
// skip, so it is copied as it stands — the newline a file and a server's answer
// end with included. Left out, the count came one byte short of nearly every one.
//
// It is a measure and not a parser. On JSON that is not valid it counts
// something, and json.Indent, which runs only after this says yes, refuses it.
func fits(src []byte, limit int) bool {
	size, depth := 0, 0
	inString, escaped, opened, started := false, false, false, false
	for _, c := range src {
		if inString {
			size++
			switch {
			case escaped:
				escaped = false
			case c == '\\':
				escaped = true
			case c == '"':
				inString = false
			}
			continue
		}
		switch c {
		case ' ', '\t', '\n', '\r':
			if started && depth == 0 && !opened {
				size++
			}
			continue
		}
		started = true
		if opened && c != '}' && c != ']' {
			opened = false
			depth++
			size += 1 + 2*depth
		}
		switch c {
		case '"':
			inString = true
			size++
		case '{', '[':
			opened = true
			size++
		case ',':
			size += 2 + 2*depth
		case ':':
			size += 2
		case '}', ']':
			if opened {
				opened = false
			} else {
				depth = max(depth-1, 0)
				size += 1 + 2*depth
			}
			size++
		default:
			size++
		}
		if size > limit {
			return false
		}
	}
	return size <= limit
}
