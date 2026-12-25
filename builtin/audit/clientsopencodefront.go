package audit

import (
	"regexp"
	"strings"
	"sync"
)

// What stands in front of an agent's text, read once more as OpenCode does it.
//
// Other clients take a value with a colon in it, or with words behind a list, and neither
// is YAML: `description: Use it so: …`. OpenCode makes a text of each such value where the
// whole is none, and goes by the rest as it stands, a key in quotes and one with a mark in
// front of it among that. A reader that knows less of it than OpenCode passes over rules.

// yamlEntry is a line that OpenCode does this for, and aColonInside what no value has that is
// not in quotes, before what is a comment.
var (
	yamlEntry    = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`^([a-zA-Z_][a-zA-Z0-9_]*)\s*:\s*(.*)$`) })
	aColonInside = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`:(?:\s|$)`) })
	aComment     = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`(?:^|\s)#.*$`) })
)

// withTexts is front with a text in the place of every value that is no YAML.
func withTexts(front string) string {
	var out strings.Builder
	var open *flow
	for line := range strings.Lines(front) {
		if open != nil {
			if open.pass(line) != flowOpen {
				open = nil
			}
			out.WriteString(line)
			continue
		}
		entry := yamlEntry().FindStringSubmatch(strings.TrimSuffix(line, "\n"))
		if entry == nil {
			out.WriteString(line)
			continue
		}
		value, isText := strings.TrimSpace(entry[2]), false
		switch {
		case value == "", value[0] == '"', value[0] == '\'':
		case value[0] == '[', value[0] == '{':
			var f flow
			switch f.pass(value) {
			case flowOpen:
				open = &f
			case flowGoesOn:
				isText = true
			}
		default:
			isText = aColonInside().MatchString(aComment().ReplaceAllString(value, ""))
		}
		if isText {
			line = entry[1] + ": |-\n  " + value + "\n"
		}
		out.WriteString(line)
	}
	return out.String()
}

// flow is a list or a mapping in brackets that can go on for more than one line: what
// closes each that is open, and the mark of the quoted text it is in.
type flow struct {
	closes []byte
	quote  byte
}

// flowEnd is how a line leaves one.
type flowEnd int

const (
	flowOpen flowEnd = iota
	flowClosed
	flowGoesOn // with something behind it
)

func (f *flow) pass(line string) flowEnd {
	before := func(i int, marks string) bool { return i == 0 || strings.IndexByte(marks, line[i-1]) >= 0 }
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case f.quote == '"' && c == '\\', f.quote == '\'' && strings.HasPrefix(line[i:], "''"):
			i++
		case f.quote != 0:
			if c == f.quote {
				f.quote = 0
			}
		case (c == '"' || c == '\'') && before(i, " \t[{,:"):
			f.quote = c
		case c == '#' && before(i, " \t"):
			return flowOpen
		case c == '[':
			f.closes = append(f.closes, ']')
		case c == '{':
			f.closes = append(f.closes, '}')
		case c == ']', c == '}':
			last := len(f.closes) - 1
			if last < 0 || f.closes[last] != c {
				return flowClosed
			}
			if f.closes = f.closes[:last]; last > 0 {
				continue
			}
			if rest := strings.TrimSpace(line[i+1:]); rest != "" && rest[0] != '#' {
				return flowGoesOn
			}
			return flowClosed
		}
	}
	return flowOpen
}
