package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/testenv"
)

// stubLogins puts a gh and a glab in front of PATH that answer body, and answers how
// often either was started, with what.
func stubLogins(t *testing.T, body string) (starts func() []string) {
	t.Helper()
	bodies := map[string]string{}
	for _, name := range []string{"gh", "glab"} {
		bodies[name] = `printf '%s\n' "` + name + ` $*" >> "$dir/starts"` + "\n" + body
	}
	dir := testenv.ProgramsFirst(t, bodies)
	return func() []string {
		text, err := os.ReadFile(filepath.Join(dir, "starts"))
		if err != nil {
			return nil
		}
		return strings.Split(strings.TrimSuffix(string(text), "\n"), "\n")
	}
}

func invented(prefix string) string { return prefix + strings.Repeat("Fake0x", 6) }

const agreedConfig = "logins:\n  github@222222222222: [github.com]\n"

func TestACallAPersonMakesActsWithTheLoginTheyAgreedTo(t *testing.T) {
	run := repinSession(t)
	token := invented("gho_")
	starts := stubLogins(t, "echo "+token+" >&2; printf '"+token+"\\n'")
	writeConfig(t, agreedConfig)
	reg := forgeAt(t, pgNewDigest)

	// The token is in the call and in nothing the call printed, a dry run included.
	for i, args := range [][]string{
		{"github", "overview"}, {"github", "overview", "-o", "json"}, {"github", "overview", "--dry-run"},
	} {
		out, errOut, err := run(reg, args...)
		if err != nil || !strings.Contains(out, "signed in with gho") {
			t.Errorf("%q: %v %q\n%s", args, err, errOut, out)
		}
		if strings.Contains(out+errOut, token) {
			t.Errorf("%q prints the token:\n%s%s", args, out, errOut)
		}
		if got := starts(); len(got) != i+1 {
			t.Errorf("%q: %d starts of a program for %d calls", args, len(got), i+1)
		}
	}
	for _, args := range [][]string{
		{"github", "overview", "--url", "https://git.example.com"},
		{"gitlab", "overview"},
		{"github", "version"},
	} {
		before := len(starts())
		out, errOut, err := run(reg, args...)
		if err != nil || !strings.Contains(out, "signed out") || len(starts()) != before {
			t.Errorf("%q: %v %q, %q\n%s", args, err, errOut, starts()[before:], out)
		}
	}
	t.Setenv("RTA_GITHUB_TOKEN", "exported"+strings.Repeat("0", 4))
	before := len(starts())
	if out, errOut, err := run(reg, "github", "overview"); err != nil || !strings.Contains(out, "signed in with exported") ||
		len(starts()) != before {
		t.Errorf("an exported token: %v %q\n%s", err, errOut, out)
	}
}

// A connection a profile states carries its own credential or none, and so does each
// target of one that names several.
func TestACallThroughAProfileDoesNotActWithTheAgreedLogin(t *testing.T) {
	run := repinSession(t)
	starts := stubLogins(t, "printf '"+invented("gho_")+"\\n'")
	writeConfig(t, agreedConfig+"profiles:\n  work:\n    plugins:\n      github@222222222222:\n"+
		"        set: {url: https://api.github.com}\n"+
		"  forges:\n    plugins:\n      github/a@222222222222: {set: {url: https://api.github.com}}\n"+
		"      github/b@222222222222: {set: {url: https://api.github.com}}\n")
	reg := forgeAt(t, pgNewDigest)
	for _, name := range []string{"work", "forges"} {
		out, errOut, err := run(reg, "github", "overview", "--profile", name)
		if err != nil || !strings.Contains(out, "signed out") || strings.Contains(out, "signed in") {
			t.Errorf("%s: %v %q\n%s", name, err, errOut, out)
		}
	}
	if s := starts(); s != nil {
		t.Errorf("started %q", s)
	}
}

func TestALoginThatCannotBeUsedRefusesTheCall(t *testing.T) {
	run := repinSession(t)
	starts := stubLogins(t, "echo 'no oauth token found for github.com' >&2; exit 1")
	reg := forgeAt(t, pgNewDigest)

	writeConfig(t, agreedConfig)
	out, errOut, err := run(reg, "github", "overview")
	if err == nil || strings.Contains(out, "signed out") || !strings.Contains(errOut, "core.login.signedout") ||
		!strings.Contains(errOut, "gh auth login") {
		t.Errorf("signed out: %v %q\n%s", err, errOut, out)
	}
	before := len(starts())
	writeConfig(t, "logins:\n  github@111111111111: [github.com]\n")
	out, errOut, err = run(reg, "github", "overview")
	if err == nil || strings.Contains(out, "signed out") || !strings.Contains(errOut, "core.login.unapplied") || len(starts()) != before {
		t.Errorf("another build's: %v %q, %d starts\n%s", err, errOut, len(starts())-before, out)
	}
}

// `login:gh` in a profile is that connection's credential, on every surface a
// connection is stated on. Each target of a fan-out is a call, and asks for its own.
func TestAConnectionThatNamesALoginActsWithIt(t *testing.T) {
	run := repinSession(t)
	token := invented("gho_")
	starts := stubLogins(t, "printf '"+token+"\\n'")
	reg := forgeAt(t, pgNewDigest)
	SetInstalled(reg)
	writeConfig(t, "output: pretty\n")

	if _, errOut, err := run(reg, "profile", "set", "work", "--plugin", "github", "--secret", "token=login:gh"); err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	if out, errOut, err := run(reg, "profile", "show", "work"); err != nil || !strings.Contains(out, "login:gh") {
		t.Errorf("%v %q\n%s", err, errOut, out)
	}
	for _, args := range [][]string{
		{"github", "overview", "--profile", "work"},
		{"github", "overview", "--profile", "work", "--dry-run"},
		{"github", "overview", "--secret", "token=login:gh", "--url", "https://git.example.com/api/v3"},
	} {
		before := len(starts())
		out, errOut, err := run(reg, args...)
		if err != nil || !strings.Contains(out, "signed in with gho") || strings.Contains(out+errOut, token) {
			t.Errorf("%q: %v %q\n%s", args, err, errOut, out)
		}
		if n := len(starts()) - before; n != 1 {
			t.Errorf("%q started gh %d times", args, n)
		}
	}
	before := len(starts())
	if out, errOut, err := run(reg, "github", "overview", "--profile", "work", "--url", "https://git.example.com"); err == nil ||
		!strings.Contains(errOut, "core.profile.login.elsewhere") || len(starts()) != before {
		t.Errorf("another server's address: %v %q\n%s", err, errOut, out)
	}

	writeConfig(t, "profiles:\n  forges:\n    plugins:\n"+
		"      github/a@222222222222: {secrets: {token: 'login:gh'}}\n"+
		"      github/b@222222222222: {set: {url: 'https://git.example.com/api/v3'}, secrets: {token: 'login:gh'}}\n")
	before = len(starts())
	out, errOut, err := run(reg, "github", "overview", "--profile", "forges")
	if err != nil || strings.Contains(out, "signed out") || strings.Contains(out+errOut, token) {
		t.Errorf("%v %q\n%s", err, errOut, out)
	}
	asked := strings.Join(starts()[before:], "\n")
	if len(starts())-before != 2 || !strings.Contains(asked, "--hostname github.com") || !strings.Contains(asked, "--hostname git.example.com") {
		t.Errorf("the two targets asked %q", asked)
	}
}
