package charset

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func env(vars map[string]string) func(string) string {
	return func(name string) string { return vars[name] }
}

// A session over an old ssh, a CI log or a legacy console under LC_ALL=C drew
// box-drawing characters as mojibake, with no way to say "plain". The locale
// decides, and the terminal types that cannot draw a rounded corner at all.
func TestASCIIOnlyFollowsTheLocaleAndTheTerminal(t *testing.T) {
	for _, c := range []struct {
		name string
		vars map[string]string
		want bool
	}{
		{"nothing set says nothing", map[string]string{}, false},
		{"a UTF-8 locale", map[string]string{"LANG": "en_US.UTF-8"}, false},
		{"the spelling without the dash", map[string]string{"LANG": "en_US.utf8"}, false},
		{"C.UTF-8, which containers set", map[string]string{"LANG": "C.UTF-8"}, false},
		{"a modifier after the charset", map[string]string{"LANG": "de_DE.UTF-8@euro"}, false},
		{"macOS Terminal's bare charset", map[string]string{"LC_CTYPE": "UTF-8"}, false},
		{"the C locale", map[string]string{"LANG": "C"}, true},
		{"POSIX", map[string]string{"LC_ALL": "POSIX"}, true},
		{"Latin-1", map[string]string{"LANG": "en_US.ISO-8859-1"}, true},
		{"a locale that names no charset", map[string]string{"LANG": "en_US"}, true},
		{"LC_ALL beats LANG", map[string]string{"LC_ALL": "C", "LANG": "en_US.UTF-8"}, true},
		{"LC_ALL beats LANG the other way", map[string]string{"LC_ALL": "en_US.UTF-8", "LANG": "C"}, false},
		{"LC_CTYPE beats LANG", map[string]string{"LC_CTYPE": "C", "LANG": "en_US.UTF-8"}, true},
		{"an empty LC_ALL is unset", map[string]string{"LC_ALL": "", "LANG": "C"}, true},
		{"the Linux console", map[string]string{"TERM": "linux", "LANG": "en_US.UTF-8"}, true},
		{"a terminal that cannot move the cursor", map[string]string{"TERM": "dumb"}, true},
		{"an ordinary terminal", map[string]string{"TERM": "xterm-256color", "LANG": "en_US.UTF-8"}, false},
	} {
		if got := ASCIIOnly(env(c.vars)); got != c.want {
			t.Errorf("%s: ASCIIOnly = %v, want %v", c.name, got, c.want)
		}
	}
}

// The console and a terminal that cannot place a cursor draw no box, and read UTF-8 where
// their locale says so. Only the locale says what the bytes of a character are taken for.
func TestACharacterIsSpelledOutWhereTheLocaleIsNotUTF8(t *testing.T) {
	const text = "R\u00e9f\u00e9rence \u00dbH a\tb \U0001f600 \x1b[1mplain\x1b[m"
	const spelled = `R\u00e9f\u00e9rence \u00dbH a` + "\t" + `b \ud83d\ude00 ` + "\x1b[1mplain\x1b[m"
	for name, c := range map[string]struct {
		vars map[string]string
		want string
	}{
		"nothing set":                    {nil, text},
		"UTF-8":                          {map[string]string{"LANG": "fr_FR.UTF-8"}, text},
		"the console in UTF-8":           {map[string]string{"TERM": "linux", "LANG": "en_US.UTF-8"}, text},
		"no cursor and no locale":        {map[string]string{"TERM": "dumb"}, text},
		"the C locale":                   {map[string]string{"LC_ALL": "C", "LANG": "en_US.UTF-8"}, spelled},
		"Latin-1":                        {map[string]string{"LC_CTYPE": "fr_FR.ISO-8859-1"}, spelled},
		"a locale that names no charset": {map[string]string{"LANG": "en_US"}, spelled},
	} {
		got := Shown(env(c.vars), text)
		if got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
		if again := Shown(env(c.vars), got); again != got {
			t.Errorf("%s: a second time %q", name, again)
		}
	}
}

func TestADrawingKeepsItsCellsInASCII(t *testing.T) {
	for drawn, want := range map[string]string{
		"\u256d\u2500 kv \u2500\u256e\n\u2502 \u2022 a\u2026 \u2502\n\u2570\u2500\u2500\u2500\u2500\u2500\u2500\u256f": "+- kv -+\n| * a~ |\n+------+",
		"\x1b[31m\u2717\x1b[m no":                 "\x1b[31mx\x1b[m no",
		"\u4f60\u597d \u00db\u009b2J":             "???? ?" + "",
		"plain":                                   "plain",
		"\x1b]8;;https://a.test\x07b\x1b]8;;\x07": "\x1b]8;;https://a.test\x07b\x1b]8;;\x07",
	} {
		got := Framed(drawn)
		if strings.ContainsFunc(got, func(r rune) bool { return r > 0x7f }) || ansi.StringWidth(got) != ansi.StringWidth(drawn) {
			t.Errorf("%q: %q, %d cells of %d", drawn, got, ansi.StringWidth(got), ansi.StringWidth(drawn))
		}
		if !strings.Contains(drawn, "\u009b") && got != want {
			t.Errorf("%q: %q, want %q", drawn, got, want)
		}
	}
}
