package app

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/pluginconf"
	"github.com/this-is-tobi/rta/pkg/view"
)

// signedInPrograms is a gh signed in to github.com and to git.example.com, and a glab
// that is signed in to nothing, each answering the commands rta asks it with.
func signedInPrograms(t *testing.T) (token string, starts func() []string) {
	t.Helper()
	token = invented("gho_")
	return token, stubLogins(t, `case "$*" in
"auth token --hostname github.com" | "auth token --hostname git.example.com") printf '`+token+`\n' ;;
"auth token"*) echo "no oauth token found for $4" >&2; exit 1 ;;
"config get user --host github.com") echo octocat ;;
"auth status --hostname github.com --active --json hosts") printf '{"hosts":{"github.com":[{"scopes":"repo, delete_repo"}]}}' ;;
"config get"*) echo ;;
esac`)
}

func loginsStated(t *testing.T) map[string][]string {
	t.Helper()
	cfg, err := config.LoadFile()
	if err != nil {
		t.Fatal(err)
	}
	return cfg.Logins
}

func TestLoginSaysWhoseItIsAndWhatItMayDoAndWritesOneLine(t *testing.T) {
	run := repinSession(t)
	token, _ := signedInPrograms(t)
	writeConfig(t, "# mine\noutput: pretty\n")
	reg := forgeAt(t, pgNewDigest)

	out, errOut, err := run(reg, "login", "github", "--dry-run")
	if err != nil || !strings.Contains(out, "would write") || loginsStated(t) != nil {
		t.Errorf("a dry run: %v %q\n%s", err, errOut, out)
	}
	out, errOut, err = run(reg, "login", "github", "--yes")
	if err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	for _, want := range []string{"gh's login", "octocat", "github.com", "repo, delete_repo", "logins.github@222222222222",
		"rta login github --off", "an agent"} {
		if !strings.Contains(out, want) {
			t.Errorf("the answer does not say %q:\n%s", want, out)
		}
	}
	if strings.Contains(out+errOut+configOf(t), token) {
		t.Error("the token was printed or written")
	}
	if got := loginsStated(t); len(got) != 1 || !slices.Equal(got["github@222222222222"], []string{"github.com"}) {
		t.Errorf("logins: %v", got)
	}
	if !strings.Contains(configOf(t), "# mine") {
		t.Errorf("a comment was lost:\n%s", configOf(t))
	}
	if out, _, err := run(reg, "github", "overview"); err != nil || !strings.Contains(out, "signed in with gho") {
		t.Errorf("the next call: %v\n%s", err, out)
	}

	// Another server is a line of its own answer, on the same line of the file.
	if out, errOut, err = run(reg, "login", "github", "--host", "git.example.com", "--yes"); err != nil {
		t.Errorf("%v %q\n%s", err, errOut, out)
	}
	if got := loginsStated(t)["github@222222222222"]; !slices.Equal(got, []string{"github.com", "git.example.com"}) {
		t.Errorf("logins: %v", got)
	}
	if !strings.Contains(out, "gh does not say") {
		t.Errorf("a login nobody said the scopes of:\n%s", out)
	}
	before := configOf(t)
	if out, _, err = run(reg, "login", "github"); err != nil || !strings.Contains(out, "unchanged") || configOf(t) != before {
		t.Errorf("one that is agreed already: %v\n%s", err, out)
	}
}

// What a yes gives is said before it is asked for, and nothing but a yes is one.
func TestLoginAsksAPersonAndRefusesWhereThereIsNone(t *testing.T) {
	run := repinSession(t)
	signedInPrograms(t)
	writeConfig(t, "output: pretty\n")
	reg := forgeAt(t, pgNewDigest)

	_, errOut, err := run(reg, "login", "github")
	var verr *view.Error
	if !errors.As(err, &verr) || verr.Code != CodeConfirmRequired || !strings.Contains(verr.Message, "no terminal to ask at") || loginsStated(t) != nil {
		t.Errorf("with nobody to ask: %v %q, %v", err, errOut, loginsStated(t))
	}
	for answer, want := range map[string]int{"n\n": 0, "\n": 0, "yes please\n": 0, "y\n": 1} {
		asked := askedOf(t, answer, nil)
		_, errOut, err := run(reg, "login", "github")
		if len(*asked) != 1 || !strings.Contains(errOut, "octocat") || !strings.Contains(errOut, "delete_repo") {
			t.Errorf("%q: asked %q over\n%s", answer, *asked, errOut)
		}
		if got := len(loginsStated(t)); got != want || (err == nil) != (want == 1) {
			t.Errorf("%q: %d lines written, %v", answer, got, err)
		}
		writeConfig(t, "output: pretty\n")
	}
}

func TestLoginRefusesWhatNoCallCouldActWith(t *testing.T) {
	run := repinSession(t)
	signedInPrograms(t)
	reg := forgeAt(t, pgNewDigest)
	for name, tc := range map[string]struct {
		config string
		args   []string
		code   string
	}{
		"signed out":               {"output: json\n", []string{"gitlab"}, "core.login.signedout"},
		"another server":           {"output: json\n", []string{"github", "--host", "git.example.org"}, "core.login.signedout"},
		"a plugin with no program": {"output: json\n", []string{"pg"}, "core.login.unknown"},
		"an address":               {"output: json\n", []string{"github", "--host", "https://git.example.com"}, "core.login.host"},
		"a path":                   {"output: json\n", []string{"github", "--host", "git.example.com/api/v3"}, "core.login.host"},
		"a user":                   {"output: json\n", []string{"github", "--host", "me@git.example.com"}, "core.login.host"},
		"an empty host":            {"output: json\n", []string{"github", "--host", ""}, "core.login.host"},
		"no plugin named":          {"output: json\n", []string{"--host", "git.example.com"}, "core.login.which"},
		"off, no plugin named":     {"output: json\n", []string{"--off"}, "core.login.which"},
		"a line for another build": {"logins:\n  github@111111111111: [git.example.com]\n", []string{"github"}, "core.login.unapplied"},
	} {
		t.Run(name, func(t *testing.T) {
			writeConfig(t, tc.config)
			_, errOut, err := run(reg, append([]string{"login", "--yes"}, tc.args...)...)
			if err == nil || !strings.Contains(errOut, tc.code) {
				t.Errorf("%v %q, want %s", err, errOut, tc.code)
			}
			if configOf(t) != tc.config {
				t.Errorf("a refusal wrote:\n%s", configOf(t))
			}
		})
	}
	body := "plugins:\n  github@222222222222:\n    url: http://git.example.com\n"
	writeConfig(t, body)
	cfg, err := config.LoadFile()
	if err != nil {
		t.Fatal(err)
	}
	SetPluginConfig(pluginconf.Resolve(cfg, reg))
	t.Cleanup(func() { SetPluginConfig(nil, nil) })
	if _, errOut, err := run(reg, "login", "github", "--yes"); err == nil || !strings.Contains(errOut, "core.login.host") || configOf(t) != body {
		t.Errorf("a server that is configured over http: %v %q\n%s", err, errOut, configOf(t))
	}
	writeConfig(t, "output: json\n")
	if _, errOut, err := run(testRegistry(t), "login", "github", "--yes"); err == nil || !strings.Contains(errOut, "core.login.plugin") {
		t.Errorf("a plugin that is not installed: %v %q", err, errOut)
	}
}

// Taking it back asks nothing, starts nothing, and needs neither the plugin nor the
// program: it is what is reached for when one of them is not what it was.
func TestLoginOffTakesTheLoginBack(t *testing.T) {
	run := repinSession(t)
	_, starts := signedInPrograms(t)
	body := "# mine\nlogins:\n  github@111111111111: [git.example.com]\n  github@222222222222: [github.com, git.example.com]\n" +
		"  gitlab@222222222222: [gitlab.com]\n"
	reg := testRegistry(t)

	writeConfig(t, body)
	if out, errOut, err := run(reg, "login", "github", "--off", "--dry-run"); err != nil || !strings.Contains(out, "github.com") || configOf(t) != body {
		t.Errorf("a dry run: %v %q\n%s", err, errOut, out)
	}
	if out, errOut, err := run(reg, "login", "github", "--off", "--host", "git.example.com"); err != nil || !strings.Contains(out, "git.example.com") {
		t.Errorf("%v %q\n%s", err, errOut, out)
	}
	if got := loginsStated(t); len(got) != 2 || !slices.Equal(got["github@222222222222"], []string{"github.com"}) || len(got["gitlab@222222222222"]) != 1 {
		t.Errorf("one server taken back left %v", got)
	}
	if out, errOut, err := run(reg, "login", "github", "--off"); err != nil || !strings.Contains(out, "stays signed in") {
		t.Errorf("%v %q\n%s", err, errOut, out)
	}
	if got := loginsStated(t); len(got) != 1 || len(got["gitlab@222222222222"]) != 1 || !strings.Contains(configOf(t), "# mine") {
		t.Errorf("%v\n%s", got, configOf(t))
	}
	before := configOf(t)
	if out, _, err := run(reg, "login", "github", "--off"); err != nil || !strings.Contains(out, "unchanged") || configOf(t) != before {
		t.Errorf("a second time: %v\n%s", err, out)
	}
	if s := starts(); s != nil {
		t.Errorf("started %q", s)
	}
}

func TestLoginListsWhoIsSignedInAndWhatIsUsed(t *testing.T) {
	run := repinSession(t)
	token, _ := signedInPrograms(t)
	writeConfig(t, "logins:\n  github@222222222222: [git.example.com]\n  gitlab@111111111111: [gitlab.com]\n")
	out, errOut, err := run(forgeAt(t, pgNewDigest), "login")
	if err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	row := func(server string) string {
		for line := range strings.Lines(out) {
			if strings.Contains(line, " "+server+" ") {
				return line
			}
		}
		return ""
	}
	for server, wants := range map[string][]string{
		"github.com":      {"octocat", "not used"},
		"git.example.com": {"signed in", "your calls"},
		"gitlab.com":      {"signed out", "not applied: the installed one is `gitlab@222222222222`"},
	} {
		for _, want := range wants {
			if !strings.Contains(row(server), want) {
				t.Errorf("%s does not say %q:\n%s", server, want, out)
			}
		}
	}
	if strings.Contains(out+errOut, token) {
		t.Error("the token was printed")
	}
	// An entry of another spelling is listed as the server it comes to, with the way to write it.
	writeConfig(t, "logins:\n  github@222222222222: [api.github.com, git.example.com/api/v3]\n")
	if out, _, err = run(forgeAt(t, pgNewDigest), "login"); err != nil {
		t.Fatal(err)
	}
	for _, server := range []string{"github.com", "git.example.com"} {
		if !strings.Contains(row(server), "not applied: write it as `"+server+"`") {
			t.Errorf("%s:\n%s", server, out)
		}
	}
	// A token pasted there is no server: the list does not show it, and no program is asked
	// about it.
	pasted := "glpat-" + strings.Repeat("fake0", 4)
	writeConfig(t, "logins:\n  github@222222222222: [github.com, "+pasted+"]\n")
	starts := stubLogins(t, "exit 1")
	if out, _, err := run(forgeAt(t, pgNewDigest), "login"); err != nil || strings.Contains(out+strings.Join(starts(), " "), pasted) {
		t.Errorf("%v\n%s\nstarted %q", err, out, starts())
	}
	if out, _, err := run(testRegistry(t), "login"); err != nil || strings.Count(out, "not installed") != 2 {
		t.Errorf("with neither plugin: %v\n%s", err, out)
	}
}

func TestDoctorSaysWhetherAnAgreedLoginCanBeHad(t *testing.T) {
	run := repinSession(t)
	signedInPrograms(t)
	writeConfig(t, "logins:\n  github@222222222222: [github.com, git.example.org]\n  gitlab@111111111111: [gitlab.com]\n")
	out, _, _ := run(forgeAt(t, pgNewDigest), "doctor", "-o", "json")
	for _, want := range []string{"your calls of github to github.com act with gh's login (octocat)", "gh is not signed in to git.example.org",
		"logins.gitlab@111111111111: this pin does not match"} {
		if !strings.Contains(out, want) {
			t.Errorf("doctor does not say %q", want)
		}
	}

	// The program gone is a login that is on and cannot be had.
	t.Setenv("PATH", t.TempDir())
	if out, _, _ = run(forgeAt(t, pgNewDigest), "doctor", "-o", "json"); !strings.Contains(out, "gh is not on $PATH") {
		t.Error("doctor does not say that gh is gone")
	}
}

func TestLoginCompletesThePluginsItKnowsAndTheServersToTakeBack(t *testing.T) {
	repinSession(t)
	starts := stubLogins(t, "exit 1")
	writeConfig(t, "logins:\n  github@222222222222: [github.com, git.example.com]\n")
	got, _ := completeLoginPlugins(nil, nil, "")
	if len(got) != 2 || !strings.HasPrefix(got[0], "github\t") || !strings.HasPrefix(got[1], "gitlab\t") {
		t.Errorf("%q", got)
	}
	if got, _ := completeLoginPlugins(nil, []string{"github"}, ""); len(got) != 0 {
		t.Errorf("a second plugin is offered: %q", got)
	}
	cmd := newLoginCommand(&globalOpts{})
	if got, _ := completeLoginHosts(cmd, []string{"github"}, ""); len(got) != 0 {
		t.Errorf("offered with nothing to take back: %q", got)
	}
	if err := cmd.Flags().Set("off", "true"); err != nil {
		t.Fatal(err)
	}
	if got, how := completeLoginHosts(cmd, []string{"github"}, ""); !slices.Equal(got, []cobra.Completion{"git.example.com", "github.com"}) ||
		how != cobra.ShellCompDirectiveNoFileComp {
		t.Errorf("%q", got)
	}
	if s := starts(); s != nil {
		t.Errorf("a keystroke started %q", s)
	}
}

// A server is added to the plugin's line where it is, a drop-in as well as the config file.
func TestLoginAddsToTheLineInTheFileItIsIn(t *testing.T) {
	run := repinSession(t)
	signedInPrograms(t)
	writeConfig(t, "output: pretty\n")
	dropIn := filepath.Join(config.DropInDir(), "forges.yaml")
	if err := os.MkdirAll(filepath.Dir(dropIn), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dropIn, []byte("logins:\n  github@222222222222: [git.example.com]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, errOut, err := run(forgeAt(t, pgNewDigest), "login", "github", "--yes")
	if err != nil || !strings.Contains(out, dropIn) || strings.Contains(configOf(t), "github@") {
		t.Errorf("%v %q\n%s\n%s", err, errOut, out, configOf(t))
	}
	if got := loginsStated(t)["github@222222222222"]; !slices.Equal(got, []string{"git.example.com", "github.com"}) {
		t.Errorf("logins: %v", got)
	}
}

// What main does once the command has returned: the watch is ended and the process exits.
// By then a renewal the cancelled call left behind is finished, and its lock given back.
func TestACancelledCommandLeavesNoRenewalBehindTheExit(t *testing.T) {
	repinSession(t)
	reg := forgeAt(t, pgNewDigest)
	mark := t.TempDir()
	stubLogins(t, ": > '"+mark+"/renewing'; /bin/sleep 0.3; : > '"+mark+"/renewed'; printf '"+invented("gho_")+"\\n'")
	writeConfig(t, agreedConfig)
	ctx, watch := WatchSignals(t.Context())
	root := NewRoot(reg, "test")
	root.SetOut(io.Discard)
	root.SetErr(io.Discard)
	root.SetArgs([]string{"github", "overview"})
	watch.Attach(root, func() {})
	go func() {
		for end := time.Now().Add(owed); time.Now().Before(end); time.Sleep(time.Millisecond) {
			if _, err := os.Stat(filepath.Join(mark, "renewing")); err == nil {
				watch.signals <- os.Interrupt
				return
			}
		}
	}()
	if err := root.ExecuteContext(ctx); err == nil {
		t.Error("the call answered: nothing was left behind it")
	}
	watch.Stop()
	if _, err := os.Stat(filepath.Join(mark, "renewed")); err != nil {
		t.Errorf("gh was still renewing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("RTA_DATA_DIR"), "login-gh.lock")); err == nil {
		t.Error("the lock was still on the disk")
	}
}

// A section of the plugin that does not apply names a server the person chose, and with it
// left out the plugin's own default answers: a yes would be to a server nobody configured.
func TestLoginAsksNothingWhileThePluginsSettingsDoNotApply(t *testing.T) {
	run := repinSession(t)
	signedInPrograms(t)
	reg := forgeAt(t, pgNewDigest)
	body := "plugins:\n  github@111111111111:\n    url: https://git.example.com/api/v3\n"
	writeConfig(t, body)
	cfg, err := config.LoadFile()
	if err != nil {
		t.Fatal(err)
	}
	SetPluginConfig(pluginconf.Resolve(cfg, reg))
	t.Cleanup(func() { SetPluginConfig(nil, nil) })
	for _, args := range [][]string{{"login", "github", "--yes"}, {"login", "github", "--dry-run"}} {
		out, errOut, err := run(reg, args...)
		if err == nil || !strings.Contains(errOut, "rta config repin --plugin github") || strings.Contains(out+errOut, "github.com") {
			t.Errorf("%q: %v\n%s%s", args, err, out, errOut)
		}
	}
	if configOf(t) != body {
		t.Errorf("wrote:\n%s", configOf(t))
	}
	out, errOut, err := run(reg, "login")
	if err != nil || strings.Contains(out, "github.com") || !strings.Contains(out, "settings do not apply") {
		t.Errorf("the list: %v %s\n%s", err, errOut, out)
	}
	// A server the person names is not the default's to answer for.
	if _, errOut, err = run(reg, "login", "github", "--host", "git.example.com", "--yes"); err != nil {
		t.Errorf("a server named: %v %s", err, errOut)
	}
	if got := loginsStated(t)["github@222222222222"]; !slices.Equal(got, []string{"git.example.com"}) {
		t.Errorf("agreed %q", got)
	}
}

// Any start of the digest that is long enough names the build, and calls take it so.
func TestALineUnderALongerPinIsTheInstalledBuilds(t *testing.T) {
	run := repinSession(t)
	signedInPrograms(t)
	reg := forgeAt(t, pgNewDigest)
	writeConfig(t, "logins:\n  github@"+pgNewDigest+": [github.com]\n")
	if _, errOut, err := run(reg, "login", "github", "--host", "git.example.com", "--yes"); err != nil {
		t.Fatalf("%v %s", err, errOut)
	}
	if got := loginsStated(t); len(got) != 1 || !slices.Equal(got["github@"+pgNewDigest], []string{"github.com", "git.example.com"}) {
		t.Errorf("agreed %q", got)
	}
	// One too short to name a build is not one.
	writeConfig(t, "logins:\n  github@"+pgNewDigest[:6]+": [github.com]\n")
	if _, errOut, err := run(reg, "login", "github", "--host", "git.example.com", "--yes"); err == nil || !strings.Contains(errOut, "another build") {
		t.Errorf("%v %s", err, errOut)
	}
}
