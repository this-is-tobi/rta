package yamlguard

import (
	"errors"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
)

// **A text without quotes says what the file has.** A tab in one was left out, so
// that a command lost the separator it was given, two numbers became one and a
// word became true; and a text over several lines with one that begins `- ` kept
// its line breaks.
func TestATextWithoutQuotesIsReadAsItIsWritten(t *testing.T) {
	for text, want := range map[string]string{
		"a: x\ty\n":                               `a:"x\ty"`,
		"a: cut -d\"\t\" -f2\n":                   `a:"cut -d\"\t\" -f2"`,
		"a: x \t y\t \n":                          `a:"x \t y"`,
		"a: x\t# c\n":                             `a:"x"`,
		"a:\tx\n":                                 `a:"x"`,
		"a:\t1\n":                                 `a:1`,
		"a: 1\t2\n":                               `a:"1\t2"`,
		"a: tr\tue\n":                             `a:"tr\tue"`,
		"a: nu\tll\n":                             `a:"nu\tll"`,
		"k\tl: 1\n":                               "k\tl:1",
		"k\tl: 1\nkl: 2\n":                        "k\tl:1 kl:2",
		"- x\ty\n- z\n":                           `["x\ty" "z"]`,
		"[x\ty, {a\tb: 1\t2}]\n":                  `["x\ty" {a` + "\t" + `b:"1\t2"}]`,
		"a: !t 1\t2\n":                            `a:"1\t2"`,
		"a: !!str 1\t2\n":                         `a:"1\t2"`,
		"a: &x 1\t2\n":                            `a:"1\t2"`,
		"a: one\n  two\n":                         `a:"one two"`,
		"a: one\n  - two\n  three\nb: 1\n":        `a:"one - two three" b:1`,
		"a: one\n  - two\n\n  - three\nb: 1\n":    `a:"one - two\n- three" b:1`,
		"a: one\t\n  \t two\tb \n\n\n  three\n":   `a:"one two\tb\n\nthree"`,
		"a: one\r\n  tw\to\r\nb: 1\r\n":           `a:"one tw\to" b:1`,
		"a: one\r  tw\to\rb: 1\r":                 `a:"one tw\to" b:1`,
		"a:\n  one\ttwo\n  three\n":               `a:"one\ttwo three"`,
		"a: \"x\\ty\"\nb: 'x\ty'\nc: |\n  x\ty\n": `a:"x\ty" b:"x\ty" c:"x\ty\n"`,
		"a: >-\n  x\ty\n  z\n":                    `a:"x\ty z"`,
	} {
		file, err := ParseWithAliases([]byte(text), unbounded)
		var v any
		if err == nil {
			err = NodeToValue(file.Docs[0].Body, &v, yaml.UseOrderedMap())
		}
		if got := said(v); err != nil || got != want {
			t.Errorf("%q is read as %s, %v, want %s", text, got, err, want)
		}
	}
}

// **A tab that the lexer drops something over is refused.** After one it goes on
// with the name of a tag, and what was the value is in it; and for each between
// double quotes it passes over a character after them, a key and its value for six.
func TestATabThatWouldLoseWhatComesNextIsRefused(t *testing.T) {
	for _, text := range []string{
		"a: \"1\t2\t3\t4\t5\t6\"\nb: 1\nc: 2\n", "[\"a\tb\tc\td\te\", 12, 3]\n", "a: \"x \ty\"\n", "a: \"x\t \"\n", "a: \"x\n  y\tz\"\n", "\"a\tb\": 1\n",
		"a: !!str\tb\n", "a: !t\t1\nb: 2\n", "x: 1\na: &k\tb\n", "- &k\t{a: 1}\n"} {
		_, err := Parse([]byte(text))
		if !errors.Is(err, ErrTabs) || !Refused(err) || !strings.Contains(err.Error(), "(line ") {
			t.Errorf("%q: %v, want ErrTabs", text, err)
		}
	}
	for _, text := range []string{"a: &k b\nc: *k\t\nd: *k \t# c\n", "a: \"x\\ty\"\nb: 1\n", "a: \"x\\\ty\"\nb: 1\n",
		"a: \"x\t\n  y\"\nb: 1\n", "a: \"x\n  \ty\"\nb: 1\n", "a: \"x\t\"\nb: 1\n", "a: 'x\ty'\nb: 1\n", "a: !t \tb\n", "a: !t\n  b\tc\n", "a: &k\n  b\tc\n"} {
		if _, err := ParseWithAliases([]byte(text), unbounded); err != nil {
			t.Errorf("%q: %v", text, err)
		}
	}
}
