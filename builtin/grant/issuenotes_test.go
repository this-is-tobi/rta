package grant

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/guard"
	profiles "github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// noted is what an answer of grant issue warns of the lines that it issued.
func noted(t *testing.T, v view.View) []string {
	t.Helper()
	var out []string
	for _, w := range view.WarningsOf(v) {
		if w.Code != "grant.note" || !w.Advisory {
			t.Errorf("it warns %+v, want an advisory of the lines", w)
		}
		out = append(out, w.Message)
	}
	return out
}

// Where what is issued is not what was asked for, or does less than it reads as, the TUI said
// "grant.issue done": its footer holds one line, and only an answer that warns is opened as a page.
// So each is a warning, on every surface and on a dry run too, and an answer with nothing to say
// warns of nothing.
func TestWhatIsIssuedOtherThanItWasAskedForIsAWarning(t *testing.T) {
	role := func(body string) func(t *testing.T, configDir, repo string) {
		return func(t *testing.T, configDir, _ string) { t.Helper(); ownRole(t, configDir, body) }
	}
	environment := func(t *testing.T, configDir, _ string) {
		t.Helper()
		writeFile(t, filepath.Join(configDir, "config.yaml"), envConfig)
	}
	const dev = "  dev:\n    grants:\n      - kv.get db-password\n      - kv.env\n"
	theRole, theEnvironment := map[string]any{"role": "dev", "agent": "test"}, map[string]any{"profile": "staging", "agent": "test"}
	for name, c := range map[string]struct {
		config func(t *testing.T, configDir, repo string)
		policy string
		on     string
		values map[string]any
		// How each warning begins: a file is named after some of them.
		want []string
	}{
		"a role as it was asked for":         {role(dev), "", "", theRole, nil},
		"an environment as it was asked for": {environment, "", "", theEnvironment, nil},
		"a role cut short, once for its lines": {role(dev), "max-ttl: 1h\n", "", theRole, []string{
			"kv.get db-password and kv.env: capped at 1h by your team's policy (you asked for 12h)"}},
		"one line of a role cut short, and one that asked for less": {
			role("  dev:\n    grants:\n      - kv.env --ttl 30m\n      - kv.get db-password\n"), "max-ttl: 1h\n", "", theRole, []string{
				"kv.get db-password: capped at 1h by your team's policy (you asked for 12h)"}},
		"an environment cut short": {environment, "max-ttl: 1h\n", "", theEnvironment, []string{
			"capped at 1h by your team's policy (you asked for 12h)"}},
		"an environment that is not switched on": {environment, "", "prod", theEnvironment, []string{
			"prod is switched on, so this grant does nothing until `rta use staging`"}},
		"an environment the policy forbids in part": {environment, "never: [db.query]\nnever-profile: [staging/analytics]\n", "", theEnvironment, []string{
			`skipped by policy: "db.query" is not grantable here`,
			`skipped by policy: no grant may name the "staging/analytics" connection`}},
	} {
		t.Run(name, func(t *testing.T) {
			configDir, repo := roleSetup(t)
			c.config(t, configDir, repo)
			if c.policy != "" {
				teamPolicy(t, repo, c.policy)
			}
			if c.on != "" {
				if verr := profiles.SaveSelection(profiles.Selection{Active: c.on}); verr != nil {
					t.Fatal(verr)
				}
			}
			reg := catalog
			if c.values["profile"] != nil {
				reg = envCatalog
			}
			for _, sf := range []plugin.Surface{plugin.SurfaceCLI, plugin.SurfaceTUI} {
				for _, dry := range []bool{true, false} {
					v, err := runIssue(context.Background(), issueReq(c.values, dry, false).WithSurface(sf), reg, builtIn, noneRefused)
					if err != nil {
						t.Fatal(err)
					}
					if got := noted(t, v); !slices.EqualFunc(got, c.want, strings.HasPrefix) {
						t.Errorf("%s, dry run %v: it warns\n%q, want\n%q", sf, dry, got, c.want)
					}
				}
			}
		})
	}
}

// Before the passphrase each is a line, which is the last place to stop: the receipt comes after it.
func TestWhatIsIssuedOtherThanItWasAskedForIsSaidBeforeThePassphrase(t *testing.T) {
	_, repo := envSetup(t)
	teamPolicy(t, repo, "max-ttl: 1h\nnever: [db.query]\n")
	guardOn(t, "correct horse")
	unlock := unlockPrompted
	t.Cleanup(func() { unlockPrompted = unlock })
	unlockPrompted = func(plugin.Request) (guard.Signer, *view.Error) { return guard.Unlock("correct horse") }

	var answer view.View
	listed := captureStderr(t, func() { answer = bundleIssue(t, map[string]any{"profile": "staging", "agent": "test"}) })
	// The path of a file is broken across lines wherever the listing is as wide as it may be.
	joined := func(s string) string { return strings.Join(strings.Fields(strings.ReplaceAll(s, "│", " ")), "") }
	for _, n := range noted(t, answer) {
		if strings.Count(joined(listed), joined("note: "+n)) != 1 || strings.Contains(joined(listed), joined(n+" —")) {
			t.Errorf("before the passphrase it says\n%s\nwant once, and with no empty hint after it\n%s", listed, n)
		}
	}
	if got := noted(t, answer); len(got) != 2 {
		t.Errorf("it warns %q, want of the policy and of the window", got)
	}
}
