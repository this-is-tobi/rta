// Package jsonc reads the JSON with comments that editors and AI CLIs keep
// their settings and lockfiles in: VS Code's files, bun.lock, the Gemini
// CLI's settings and the CLIs built on it.
package jsonc

// Strip removes what JSONC allows and JSON does not — line comments, block
// comments, and a comma before a closing brace or bracket — without touching
// anything inside a string, where "//" is a URL and not a comment.
//
// The comma is dropped at the brace that shows it was one too many, and not where it
// stands: a comment may be between the two.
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
