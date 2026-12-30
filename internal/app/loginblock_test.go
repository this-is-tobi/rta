package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/plugindist"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// forgeRegistry is an installation of github and gitlab from those bytes, each with a
// read that says what it was called with: the address, and whether a credential came,
// and never which.
func forgeRegistry(t *testing.T, origin registry.Origin) *registry.Registry {
	t.Helper()
	reg := registry.New()
	for name, api := range map[string]string{"github": "https://api.github.com", "gitlab": "https://gitlab.com/api/v4"} {
		run := func(_ context.Context, req plugin.Request) (view.View, error) {
			as := "signed out"
			if token := req.String("token"); token != "" {
				as = "signed in with " + token[:len(token)-len(strings.TrimLeft(token, "abcdefghijklmnopqrstuvwxyz"))]
			}
			return view.Text{Body: req.String("url") + " " + as}, nil
		}
		inputs := []plugin.Field{
			{Name: "url", Type: plugin.String, Default: api, Config: "url", Local: true, Endpoint: plugin.EndpointURL, Help: "address"},
			{Name: "token", Type: plugin.Secret, Local: true, EnvFallback: true, Help: "token"},
			{Name: "hook-secret", Type: plugin.Secret, Local: true, EnvFallback: true, Help: "a credential no login is"},
		}
		if err := reg.RegisterFrom(plugin.Plugin{Name: name, Summary: name, Capabilities: []plugin.Capability{
			{ID: name + ".overview", Summary: "what is there", Safety: plugin.Read, Inputs: inputs, Run: run},
			{ID: name + ".version", Summary: "no server is asked", Safety: plugin.Read, Run: run},
		}}, origin); err != nil {
			t.Fatal(err)
		}
	}
	return reg
}

func forgeAt(t *testing.T, digest string) *registry.Registry {
	return forgeRegistry(t, registry.Origin{Path: "/usr/local/bin/rta-plugin-forge", Digest: digest})
}

// An upgrade leaves the line of a login on the build it replaced as it leaves the
// section, and the one command that moves the first moves both.
func TestConfigRepinMovesTheLoginWithTheSection(t *testing.T) {
	run := repinSession(t)
	writeConfig(t, "# mine\nplugins:\n  github@111111111111:\n    url: https://api.github.com\nlogins:\n"+
		"  github@111111111111: [github.com]\n  # said yes to\n  gitlab@111111111111: [gitlab.com]\n")
	reg := forgeAt(t, pgNewDigest)

	out, errOut, err := run(reg, "config", "repin", "--plugin", "github", "--dry-run")
	if err != nil || !strings.Contains(out, "logins.github@111111111111 repinned to github@222222222222") ||
		strings.Contains(configOf(t), "222222222222") {
		t.Fatalf("the dry run (%v %q) wrote, or said nothing:\n%s\n%s", err, errOut, out, configOf(t))
	}
	out, errOut, err = run(reg, "config", "repin", "--plugin", "github")
	if err != nil || !strings.Contains(out, "plugins.github@111111111111 repinned to github@222222222222") ||
		!strings.Contains(out, "logins.github@111111111111 repinned to github@222222222222") {
		t.Fatalf("%v %q\n%s", err, errOut, out)
	}
	cfg, err := config.LoadFile()
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Logins["github@222222222222"]; len(got) != 1 || got[0] != "github.com" || len(cfg.Logins) != 2 {
		t.Errorf("logins: %v", cfg.Logins)
	}
	if after := configOf(t); !strings.Contains(after, "# mine") || !strings.Contains(after, "# said yes to") {
		t.Errorf("a comment was lost:\n%s", after)
	}

	// A login with no section beside it is moved on its own.
	if out, errOut, err = run(reg, "config", "repin", "--plugin", "gitlab"); err != nil ||
		!strings.Contains(out, "logins.gitlab@111111111111 repinned to gitlab@222222222222") {
		t.Errorf("%v %q\n%s", err, errOut, out)
	}
	if out, _, err = run(reg, "config", "repin", "--plugin", "gitlab"); err != nil || !strings.Contains(out, "names the installed build") {
		t.Errorf("a second repin: %v\n%s", err, out)
	}
}

func TestConfigRepinRefusesToFoldTwoLoginsTogether(t *testing.T) {
	run := repinSession(t)
	body := "logins:\n  github@111111111111: [github.com]\n  github@222222222222: [git.example.com]\n"
	writeConfig(t, body)
	_, errOut, err := run(forgeAt(t, pgNewDigest), "config", "repin", "--plugin", "github")
	if err == nil || !strings.Contains(errOut, "core.config.repin.collision") || !strings.Contains(errOut, "logins:") {
		t.Errorf("%v %q", err, errOut)
	}
	if configOf(t) != body {
		t.Errorf("a refused repin wrote:\n%s", configOf(t))
	}
}

func TestConfigRepinKeepsALoginInTheFileItWasIn(t *testing.T) {
	run := repinSession(t)
	writeConfig(t, "output: json\n")
	dropIn := filepath.Join(config.DropInDir(), "forges.yaml")
	if err := os.MkdirAll(filepath.Dir(dropIn), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dropIn, []byte("logins:\n  github@111111111111: [github.com]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, errOut, err := run(forgeAt(t, pgNewDigest), "config", "repin", "--plugin", "github"); err != nil || !strings.Contains(out, dropIn) {
		t.Fatalf("%v %q %s", err, errOut, out)
	}
	moved, err := os.ReadFile(dropIn)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(moved), "github@222222222222:") || strings.Contains(configOf(t), "github@") {
		t.Errorf("the line left its drop-in:\n%s\nconfig file:\n%s", moved, configOf(t))
	}
}

func TestAnUpgradeAndARemoveNameTheLoginPinnedToTheBuild(t *testing.T) {
	repinSession(t)
	writeConfig(t, "logins:\n  github@111111111111: [github.com, git.example.com]\n")
	said := func(pairs []view.Pair) string {
		for _, p := range pairs {
			if p.Key == "your login" {
				return p.Value
			}
		}
		return ""
	}
	now := said(stalePinPairs("github", pgOldDigest, pgNewDigest, false, "upgrade"))
	for _, want := range []string{"logins.github@111111111111 no longer applies", "calls to git.example.com, github.com are refused until",
		"`rta config repin --plugin github` points it at github@222222222222"} {
		if !strings.Contains(now, want) {
			t.Errorf("%q does not say %q", now, want)
		}
	}
	if later := said(stalePinPairs("github", pgOldDigest, pgNewDigest, true, "upgrade")); !strings.Contains(later, "still applies") {
		t.Errorf("a dry run: %q", later)
	}
	if other := said(stalePinPairs("github", pgNewDigest, pgOldDigest, false, "upgrade")); other != "" {
		t.Errorf("a build nothing pins: %q", other)
	}
	// A move back to the build the line names is where it applies again.
	back := plugindist.Upgraded{Report: plugindist.Report{Name: "github", Digest: pgOldDigest}, FromDigest: pgNewDigest}
	if again := said(regainedPairs(back, false)); !strings.Contains(again, "logins.github@111111111111 applies again") ||
		!strings.Contains(again, "gh's login") {
		t.Errorf("a move back: %q", again)
	}
}

func TestConfigCheckAndShowNameTheLoginsThatDoNotApply(t *testing.T) {
	run := repinSession(t)
	pasted := "glpat-" + strings.Repeat("Fake0", 4)
	writeConfig(t, "logins:\n  github@111111111111: [github.com]\n  gitlab@222222222222: [gitlab.com, "+pasted+"]\n")
	reg := forgeAt(t, pgNewDigest)
	out, _, err := run(reg, "config", "check")
	if err == nil || !strings.Contains(out, "logins.github@111111111111") || !strings.Contains(out, "does not match") {
		t.Errorf("%v\n%s", err, out)
	}
	if strings.Contains(strings.ToLower(out), strings.ToLower(pasted)) {
		t.Errorf("the check repeats what was pasted:\n%s", out)
	}
	for _, args := range [][]string{{"config", "show"}, {"config", "get", "logins"}} {
		out, errOut, err := run(reg, args...)
		if err != nil || !strings.Contains(out, "github.com") || !strings.Contains(out, "gitlab.com") {
			t.Errorf("%v: %v %q\n%s", args, err, errOut, out)
		}
		if strings.Contains(out, pasted) {
			t.Errorf("%v prints what was pasted:\n%s", args, out)
		}
	}

	// What a call is refused for is said by the call. An entry that no call meets is said
	// by nothing but a check, and the dashboard counts those.
	for servers, idle := range map[string]int{"api.github.com": 0, "github.com, api.github.com": 1, pasted: 1} {
		writeConfig(t, "logins:\n  github@222222222222: ["+servers+"]\n")
		if got := dashboardConfigProblems(reg); got.Idle != idle || got.Unreadable {
			t.Errorf("[%s]: %+v, want %d", servers, got, idle)
		}
	}

	writeConfig(t, "logins:\n  github@222222222222: [github.com, 'git.example.com:8443']\n")
	if out, errOut, err := run(reg, "config", "check"); err != nil {
		t.Errorf("a block that applies whole: %v %q\n%s", err, errOut, out)
	}
	if _, errOut, err := run(reg, "config", "set", "logins.github", "github.com"); err == nil || !strings.Contains(errOut, "core.config.key.managed") {
		t.Errorf("a login was set by key: %v %q", err, errOut)
	}
}

// The card is where somebody asks how a credential is given, so it names the login
// beside the variable, and only for a build a login is ever handed to.
func TestExplainNamesTheLoginThatFillsACredential(t *testing.T) {
	t.Setenv("RTA_CONFIG", filepath.Join(t.TempDir(), "config.yaml"))
	card := func(origin registry.Origin, id string) string {
		t.Helper()
		out, _, err := run(t, forgeRegistry(t, origin), "explain", id, "-o", "json")
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	installed := registry.Origin{Path: "/usr/local/bin/rta-plugin-forge", Digest: strings.Repeat("a", 64)}
	for id, want := range map[string]string{
		"github.overview": "from $RTA_GITHUB_TOKEN, or gh's login once `rta login github` has turned it on",
		"gitlab.overview": "from $RTA_GITLAB_TOKEN, or glab's login once `rta login gitlab` has turned it on",
	} {
		if out := card(installed, id); !strings.Contains(out, want) || strings.Count(out, "`rta login ") != 1 {
			t.Errorf("%s: the card does not say %q, for that input alone:\n%s", id, want, out)
		}
	}
	dev := installed
	dev.Dev = true
	if out := card(dev, "github.overview"); strings.Contains(out, "rta login") {
		t.Errorf("the card of a dev build names a login it is never given:\n%s", out)
	}
}

// A key set after an upgrade leaves the old section beside the new one, and the calls run.
// The line of the login is still the old build's, and its refusal names this command.
func TestConfigRepinMovesTheLoginBesideTwoSections(t *testing.T) {
	run := repinSession(t)
	sections := "plugins:\n  github@111111111111:\n    url: https://api.github.com\n  github@222222222222:\n    url: https://api.github.com\n"
	writeConfig(t, sections+"logins:\n  github@111111111111: [github.com]\n")
	reg := forgeAt(t, pgNewDigest)
	for _, dry := range []bool{true, false} {
		args := []string{"config", "repin", "--plugin", "github"}
		says := "logins.github@111111111111 repinned to github@222222222222"
		if dry {
			args = append(args, "--dry-run")
		}
		out, errOut, err := run(reg, args...)
		if err != nil || !strings.Contains(out, says) || !strings.Contains(out, "plugins: holds 2 sections") {
			t.Errorf("dry %v: %v %q\n%s", dry, err, errOut, out)
		}
		if moved := strings.Contains(configOf(t), "logins:\n  github@222222222222"); moved == dry || !strings.Contains(configOf(t), sections) {
			t.Errorf("dry %v:\n%s", dry, configOf(t))
		}
	}
	// With nothing left to move, the two sections are what the command was asked about.
	if _, errOut, err := run(reg, "config", "repin", "--plugin", "github"); err == nil || !strings.Contains(errOut, "core.config.repin.collision") {
		t.Errorf("%v %q", err, errOut)
	}
}
