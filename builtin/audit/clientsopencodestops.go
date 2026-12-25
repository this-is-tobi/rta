package audit

import (
	"strings"

	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/findings"
)

// What the plugin that OpenCode reads its rules with (openCodeReader) does not get past.
//
// It leaves out a file that it cannot read, and goes on. There are files it fails at as a whole,
// though, and then no rule of any file holds, the person's own among them. What is left is what
// OpenCode has by itself, which allows every command.

// readerStop is what a file has in it that this comes of, in words that go on with what it does,
// and what to take out of the file.
type readerStop struct{ has, out string }

// mostRules is as many rules as it surely takes. It adds those of all files by one call, each of
// them an argument, and how many of those a call can have is up to the size of a stack.
const mostRules = 100_000

// stopIn is what it fails at in f, with had rules in the files before, nil for nothing.
func (f openCodeFile) stopIn(had int) *readerStop {
	if f.stop == nil && had+f.count > mostRules {
		return &readerStop{has: "makes it more than " + findings.Plural(mostRules, "rule") + ": with as many as that,", out: "what nobody needs of its rules"}
	}
	return f.stop
}

// stop is the first alias in front, nil for none.
//
// An alias inside of what it stands for makes a value that has no end, and aliases for a list of
// aliases, a few steps of that, one that no text can hold. OpenCode writes out as JSON what an
// agent in the older form says, and what is thrown there goes past what catches the rest. Not every
// alias is one of those. Which it is depends on where each value ends, and readers of YAML differ
// on that, while an agent has no use for any.
func (front markdownFront) stop() *readerStop {
	if !front.isYAML() {
		return nil
	}
	text, line := strings.ReplaceAll(front.text, "\r", "\n"), 0
	anchors := map[string]bool{}
	for i := range len(text) {
		switch c := text[i]; {
		case c == '\n':
			line = i + 1
		case c != '&' && c != '*' || !canBegin(text[line:i]):
		case c == '&':
			anchors[nameAt(text[i+1:])] = true
		case anchors[nameAt(text[i+1:])]:
			alias := "the alias `" + drawn(text[i:i+1]+nameAt(text[i+1:]), textclean.Name) + "`"
			return &readerStop{has: "has " + alias + " in front of its text, which rta does not follow: with one inside of what it stands for,", out: alias}
		}
	}
	return nil
}

// canBegin reports whether a value can begin behind before, which is what its line has up to there:
// nothing, a mark of a list or a mapping, or a tag.
func canBegin(before string) bool {
	rest := strings.TrimRight(before, " \t")
	if rest == "" || strings.IndexByte("[{,:?-", rest[len(rest)-1]) >= 0 {
		return true
	}
	return len(rest) < len(before) && strings.Contains(rest[strings.LastIndexAny(rest, " \t")+1:], "!")
}

// nameAt is the name of an anchor that text begins with, as much of it as tells one from another:
// nothing but a blank or a bracket ends one, and a line can have as many as it has characters.
func nameAt(text string) string {
	text = text[:min(len(text), 80)]
	if end := strings.IndexAny(text, " \t\n,[]{}"); end >= 0 {
		return text[:end]
	}
	return text
}
