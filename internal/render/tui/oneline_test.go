package tui

import "testing"

func TestAnOneLineTextKeepsNoLineBreak(t *testing.T) {
	for name, tc := range map[string]struct{ in, want string }{
		"plain text is left alone":               {"prod/db/password", "prod/db/password"},
		"a newline becomes one space":            {"first\nsecond", "first second"},
		"the spaces around a break go with it":   {"first  \r\n  second", "first second"},
		"a tab is a break":                       {"name\tvalue", "name value"},
		"a vertical tab and a form feed break":   {"a\vb\fc", "a b c"},
		"a run of breaks is a single space":      {"a\n\n\nb", "a b"},
		"a space inside a line is left as it is": {"a  b", "a  b"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := oneLine(tc.in); got != tc.want {
				t.Fatalf("oneLine(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}
