// Package jsonc reads the JSON with comments that editors and AI CLIs keep
// their settings and lockfiles in: VS Code's files, bun.lock, the Gemini
// CLI's settings and the CLIs built on it.
package jsonc

import "bytes"

// Strip removes what JSONC allows and JSON does not — line comments, block
// comments, and a comma before a closing brace or bracket — without touching
// anything inside a string, where "//" is a URL and not a comment.
//
// The comma is dropped at the brace that shows it was one too many, and not where it
// stands: a comment may be between the two.
//
// A comment leaves a blank, as it is one to every parser of the format: `1/**/2` is two
// numbers, and a file with that in it is one that no client takes, where 12 would have
// been a file like any other.
func Strip(data []byte) []byte {
	out := make([]byte, 0, len(data))
	inStr, esc := false, false
	comma := -1 // where out has one with nothing but blanks after it
	for i := 0; i < len(data); i++ {
		c := data[i]
		if inStr {
			out = append(out, c)
			switch {
			case esc:
				esc = false
			case c == '\\':
				esc = true
			case c == '"':
				inStr = false
			}
			continue
		}
		switch {
		case c == '"':
			inStr, comma = true, -1
			out = append(out, c)
		case c == '/' && i+1 < len(data) && data[i+1] == '/':
			for i < len(data) && data[i] != '\n' {
				i++
			}
			out = append(out, '\n')
		case c == '/' && i+1 < len(data) && data[i+1] == '*':
			for i += 2; i+1 < len(data) && (data[i] != '*' || data[i+1] != '/'); i++ {
			}
			i++
			out = append(out, ' ')
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			out = append(out, c)
		case (c == '}' || c == ']') && comma >= 0:
			out, comma = append(append(out[:comma], out[comma+1:]...), c), -1
		default:
			comma = -1
			if c == ',' {
				comma = len(out)
			}
			out = append(out, c)
		}
	}
	return out
}

// Place is what one character of a JSONC text is a part of.
type Place byte

const (
	// Outside is any part that is not one of the others.
	Outside Place = iota
	String
	LineComment
	BlockComment
)

// Places are those of every character of data, by the rules Strip goes by. The marks that
// begin and end a string or a comment belong to it, and the end of a line to no comment.
func Places(data []byte) []Place {
	out := make([]Place, len(data))
	for i := 0; i < len(data); {
		in, n := part(data[i:])
		n = min(n, len(data)-i)
		for at := range n {
			out[i+at] = in
		}
		i += n
	}
	return out
}

// Lax reports whether data has one of the two mistakes that Strip passes over and a parser
// of the format need not: a comma with no value before it, and a comment of several lines
// with no end. What reads such a file whole or not at all goes by nothing in it.
func Lax(data []byte) bool {
	opened := false // a brace or a bracket, with nothing after it so far
	for i := 0; i < len(data); {
		in, n := part(data[i:])
		switch c := data[i]; {
		case in == BlockComment && n > len(data)-i:
			return true
		case in == LineComment || in == BlockComment || c == ' ' || c == '\t' || c == '\n' || c == '\r':
		case c == ',' && opened:
			return true
		default:
			opened = c == '{' || c == '['
		}
		i += n
	}
	return false
}

// part is what text, which is not empty, begins with, and how much of it that is: more than
// there is for a comment of several lines with no end.
func part(text []byte) (Place, int) {
	switch {
	case text[0] == '"':
		return String, stringLen(text)
	case bytes.HasPrefix(text, []byte("//")):
		return LineComment, through(text, 2, "\n") - 1
	case bytes.HasPrefix(text, []byte("/*")):
		return BlockComment, through(text, 2, "*/")
	}
	return Outside, 1
}

// through is where the first end in text after from is over, and past all of text where
// there is none.
func through(text []byte, from int, end string) int {
	if at := bytes.Index(text[from:], []byte(end)); at >= 0 {
		return from + at + len(end)
	}
	return len(text) + 1
}

// stringLen is how much of text, which begins with a string, that string is.
func stringLen(text []byte) int {
	for i := 1; i < len(text); i++ {
		switch text[i] {
		case '\\':
			i++
		case '"':
			return i + 1
		}
	}
	return len(text)
}
