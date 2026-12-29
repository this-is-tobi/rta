package pluginconf

import (
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
)

// pins is an installation of one artifact for each name.
type pins map[string]registry.Origin

func (p pins) Origin(ns string) (registry.Origin, bool) { o, known := p[ns]; return o, known }

const installedDigest = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

var github = pins{
	"github": {Path: "/bin/rta-github", Digest: installedDigest},
	"gitlab": {Path: "/bin/rta-gitlab", Digest: installedDigest},
	"pg":     {Path: "/bin/rta-pg", Digest: installedDigest},
}

func loginsOf(t *testing.T, body string) config.Config {
	t.Helper()
	path := t.TempDir() + "/config.yaml"
	t.Setenv("RTA_CONFIG", path)
	cfg, err := config.Validate(path, []byte(body))
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestALoginIsAgreedForTheBuildItsLineNames(t *testing.T) {
	l, problems := ResolveLogins(loginsOf(t, "logins:\n  github@aaaaaaaaaaaa: [github.com, git.example.com:8443]\n"), github)
	if len(problems) != 0 || !slices.Equal(l.Agreed("github"), []string{"github.com", "git.example.com:8443"}) {
		t.Errorf("agreed %q, problems %v", l.Agreed("github"), problems)
	}
	if l.Agreed("gitlab") != nil {
		t.Errorf("gitlab: %q", l.Agreed("gitlab"))
	}
	var none *Logins
	if _, withheld := none.Withheld("github", "github.com"); withheld || none.Agreed("github") != nil {
		t.Error("no block at all agrees to something")
	}
}

func TestALineForAnotherBuildAgreesToNothingAndSaysSo(t *testing.T) {
	for name, tc := range map[string]struct{ heading, says string }{
		"an older pin": {"github@bbbbbbbbbbbb", "does not match"},
		"no pin":       {"github", "must name the artifact"},
		"a short pin":  {"github@aaaa", "too short to trust"},
	} {
		l, problems := ResolveLogins(loginsOf(t, "logins:\n  "+tc.heading+": [github.com]\n"), github)
		if l.Agreed("github") != nil {
			t.Errorf("%s: agreed %q", name, l.Agreed("github"))
		}
		p, withheld := l.Withheld("github", "github.com")
		if !withheld || !strings.Contains(p.Reason, tc.says) || !strings.Contains(p.Hint, "`rta config repin --plugin github` points the line at it") {
			t.Errorf("%s: %v %+v", name, withheld, p)
		}
		if len(problems) != 1 || !strings.HasPrefix(problems[0].String(), "logins."+tc.heading+": ") {
			t.Errorf("%s: %v", name, problems)
		}
		// Nothing was agreed of any other server.
		if _, withheld := l.Withheld("github", "git.example.com"); withheld {
			t.Errorf("%s: another server is withheld", name)
		}
	}
	// Beside a line that applies, the ones that do not still stand for the servers only
	// they name, each of them.
	l, problems := ResolveLogins(loginsOf(t, "logins:\n  github@aaaaaaaaaaaa: [github.com]\n"+
		"  github@bbbbbbbbbbbb: [github.com, git.example.com]\n  github@cccccccccccc: [git.example.org]\n"), github)
	if len(problems) != 2 || len(l.Agreed("github")) != 1 {
		t.Errorf("agreed %q, problems %v", l.Agreed("github"), problems)
	}
	for server, want := range map[string]string{"github.com": "", "git.example.com": "github@bbbbbbbbbbbb", "git.example.org": "github@cccccccccccc"} {
		if p, withheld := l.Withheld("github", server); withheld != (want != "") || p.Section != want {
			t.Errorf("%s: withheld for %q, want %q", server, p.Section, want)
		}
	}
}

func TestAFileNobodyNamedAgreesToNothing(t *testing.T) {
	cfg := config.Config{Logins: map[string][]string{"github@aaaaaaaaaaaa": {"github.com"}}}
	asked := false
	l, problems := ResolveLogins(cfg, originFunc(func(string) (registry.Origin, bool) { asked = true; return github["github"], true }))
	if _, withheld := l.Withheld("github", "github.com"); withheld || l.Agreed("github") != nil {
		t.Errorf("agreed %q", l.Agreed("github"))
	}
	if len(problems) != 1 || !strings.Contains(problems[0].Reason, "not honoured") || asked {
		t.Errorf("problems %v, the installation asked: %v", problems, asked)
	}
}

type originFunc func(string) (registry.Origin, bool)

func (f originFunc) Origin(ns string) (registry.Origin, bool) { return f(ns) }

func TestALineNoCallCouldMatchIsSaid(t *testing.T) {
	pasted := "glpat-" + strings.Repeat("Fake0", 4)
	for name, tc := range map[string]struct{ line, says string }{
		"a plugin with no program": {"pg@aaaaaaaaaaaa: [github.com]", "knows no program"},
		"a plugin not installed":   {"gitlab@aaaaaaaaaaaa: [gitlab.com]", "no plugin named"},
		"no server":                {"github@aaaaaaaaaaaa: []", "names no server"},
		"an address":               {"github@aaaaaaaaaaaa: ['https://github.com']", "not a server"},
		"the API's host":           {"github@aaaaaaaaaaaa: [api.github.com]", "not how the server is named"},
		"upper case":               {"github@aaaaaaaaaaaa: [GitHub.com]", "not how the server is named"},
		"a path":                   {"github@aaaaaaaaaaaa: [github.com/x]", "not how the server is named"},
		"a token":                  {"github@aaaaaaaaaaaa: [" + pasted + "]", "reads as a credential"},
		"one in lower case":        {"github@aaaaaaaaaaaa: [" + strings.ToLower(pasted) + "]", "reads as a credential"},
	} {
		installed := pins{"github": github["github"], "pg": github["pg"]}
		l, problems := ResolveLogins(loginsOf(t, "logins:\n  "+tc.line+"\n"), installed)
		if len(problems) != 1 || !strings.Contains(problems[0].String(), tc.says) {
			t.Errorf("%s: %v", name, problems)
			continue
		}
		if strings.Contains(strings.ToLower(problems[0].String()), strings.ToLower(pasted)) {
			t.Errorf("%s: repeated in %s", name, problems[0])
		}
		if got := l.Agreed("github"); len(got) != 0 {
			t.Errorf("%s: agreed %q", name, got)
		}
		if got := l.Unapplied("github"); strings.Contains(strings.Join(got, " "), "glpat") {
			t.Errorf("%s: handed on as a server: %q", name, got)
		}
	}
}

// An entry that is a server under another spelling agrees to nothing, and it is known which
// server was meant: a call there is refused for the line and not made signed out.
func TestAServerNamedOtherwiseIsWithheldAndNotForgotten(t *testing.T) {
	for entry, server := range map[string]string{"api.github.com": "github.com", "GitHub.com": "github.com", "git.example.com/api/v3": "git.example.com"} {
		l, _ := ResolveLogins(loginsOf(t, "logins:\n  github@aaaaaaaaaaaa: ["+entry+"]\n"), github)
		p, withheld := l.Withheld("github", server)
		if !withheld || p.Hint != "write it as `"+server+"`" || len(l.Agreed("github")) != 0 {
			t.Errorf("%s: withheld %v, %+v, agreed %q", entry, withheld, p, l.Agreed("github"))
		}
		if _, withheld := l.Withheld("github", "git.example.org"); withheld {
			t.Errorf("%s: another server is withheld", entry)
		}
		if got := l.Unapplied("github"); !slices.Equal(got, []string{server}) {
			t.Errorf("%s: unapplied %q", entry, got)
		}
		// Named as it is on the same line too, it is agreed to.
		l, _ = ResolveLogins(loginsOf(t, "logins:\n  github@aaaaaaaaaaaa: ["+entry+", "+server+"]\n"), github)
		if _, withheld := l.Withheld("github", server); withheld || len(l.Agreed("github")) != 1 || l.Unapplied("github") != nil {
			t.Errorf("%s beside %s: withheld %v, agreed %q, unapplied %q", entry, server, withheld, l.Agreed("github"), l.Unapplied("github"))
		}
	}
}
