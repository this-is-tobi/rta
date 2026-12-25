package charset

import "testing"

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
