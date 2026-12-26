package app

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/paths"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func TestAFirstPartyWordIsAnsweredWithTheInstall(t *testing.T) {
	withFailedPlugins(t)
	for _, c := range []struct{ word, want string }{
		{"pg", "pg is a first-party plugin — `rta plugin install pg` installs it"},
		{"docker", "docker is a first-party plugin — `rta plugin install docker` installs it"},
		{"qdrant", "qdrant is a first-party plugin — `rta plugin install qdrant` installs it"},
		{"postgres", "postgres is the first-party plugin pg — `rta plugin install pg` installs it"},
		{"k8s", "k8s is the first-party plugin kube — `rta plugin install kube` installs it"},
	} {
		if got, ok := pluginWordHint(nil, c.word); !ok || got != c.want {
			t.Errorf("pluginWordHint(%q) = %q, %v, want %q", c.word, got, ok, c.want)
		}
	}
	for _, word := range []string{"mongo", "revoke", "pkg", "install", "version"} {
		if got, ok := pluginWordHint(nil, word); ok {
			t.Errorf("pluginWordHint(%q) = %q, want no answer for a word that is no plugin", word, got)
		}
	}
}

// A plugin that is installed and failed to start is not one to install: the
// answer for it is where to read why.
func TestAWordNamingAPluginThatFailedToStartSaysSo(t *testing.T) {
	withFailedPlugins(t, helloFailed)
	got, ok := pluginWordHint(nil, "hello")
	if !ok || !strings.Contains(got, "installed and failed to start") || !strings.Contains(got, "`rta plugin list`") {
		t.Errorf("pluginWordHint(hello) = %q, %v", got, ok)
	}

	pg := helloFailed
	pg.Name = "pg"
	withFailedPlugins(t, pg)
	if got, _ := pluginWordHint(nil, "pg"); strings.Contains(got, "plugin install") {
		t.Errorf("a first-party plugin that is installed and broken was told to install it: %q", got)
	}
}

func coded(t *testing.T, err error) *view.Error {
	t.Helper()
	var verr *view.Error
	if !errors.As(err, &verr) {
		t.Fatalf("err = %v, want a coded error", err)
	}
	return verr
}

// `rta k8s` with kube installed is a way of asking for `rta kube`, and `explain
// pg.qury` with pg installed is a typo: telling either to install the plugin
// is the one answer that is wrong, so a plugin that is running gets none.
func TestAPluginThatIsRunningIsNotToldToInstallIt(t *testing.T) {
	withFailedPlugins(t)
	root := &cobra.Command{Use: "rta"}
	root.AddCommand(&cobra.Command{Use: "kube"})
	if got, ok := pluginWordHint(commandsOf(root), "k8s"); ok {
		t.Errorf("pluginWordHint(k8s) with kube a command = %q, want none", got)
	}
	if got, ok := pluginWordHint(commandsOf(root), "pg"); !ok || !strings.Contains(got, "`rta plugin install pg`") {
		t.Errorf("pluginWordHint(pg) = %q, %v, want the install of the plugin that is not there", got, ok)
	}

	pg := []plugin.Capability{{ID: "pg.status"}}
	if got, ok := missingPluginHint(pg, "pg.qury"); ok {
		t.Errorf("missingPluginHint(pg.qury) with pg registered = %q, want none", got)
	}
	if got, ok := missingPluginHint(pg, "redis.get"); !ok || !strings.Contains(got, "`rta plugin install redis`") {
		t.Errorf("missingPluginHint(redis.get) = %q, %v, want the install", got, ok)
	}
	withFailedPlugins(t, helloFailed)
	if got, ok := missingPluginHint(pg, "hello.greet"); !ok || !strings.Contains(got, "failed to start") {
		t.Errorf("missingPluginHint(hello.greet) = %q, %v, want the failure said", got, ok)
	}
}

// The help of `rta profile set` shows `--plugin pg`, and on a machine without
// the plugin the first thing that happened was "not a registered plugin" and a
// pointer at `plugin list`, which cannot show what is not there.
func TestAProfileNamingAFirstPartyPluginThatIsNotInstalledNamesTheInstall(t *testing.T) {
	withFailedPlugins(t)
	run := session(t, registry.New())
	_, _, err := run("profile", "set", "staging", "--plugin", "pg", "--set", "host=db.internal")
	verr := coded(t, err)
	if verr.Code != "core.profile.unusable" || !strings.Contains(verr.Hint, "`rta plugin install pg`") {
		t.Errorf("err = %v (hint %q), want the install of pg", err, verr.Hint)
	}

	_, _, err = run("profile", "set", "staging", "--plugin", "ghost", "--set", "host=db.internal")
	if hint := coded(t, err).Hint; !strings.Contains(hint, "`rta plugin list`") || strings.Contains(hint, "first-party") {
		t.Errorf("a plugin rta has never heard of was answered with %q, want the generic pointer", hint)
	}
}

// A `plugins:` section for a plugin that is not here was told that `plugin list` shows
// what is installed, which cannot show what is not. It is answered as the same word typed
// as a command is, with the index that carries it when rta does not ship it.
func TestASectionForAPluginThatIsNotHereSaysHowToGetIt(t *testing.T) {
	withFailedPlugins(t)
	reg := registry.New()
	run := session(t, reg)
	dir := filepath.Join(paths.Indexes(), "lab", "index")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "weather.yaml"), []byte(strings.ReplaceAll(noBuildHerePG, "pg", "weather")), 0o644); err != nil {
		t.Fatal(err)
	}
	text := "plugins:\n  pg:\n    tls: verify-full\n  weather@0123456789ab:\n    city: Lyon\n  ghost:\n    a: 1\n  rediss:\n    a: 1\n"
	if err := os.WriteFile(config.Path(), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"2", "plugins.pg", "no plugin named \"pg\" is registered (pg is a first-party plugin — `rta plugin install pg` installs it)"},
		{"4", "plugins.weather@0123456789ab", "no plugin named \"weather\" is registered " +
			"(weather is a plugin in the lab index — `rta plugin install weather` installs it)"},
		{"6", "plugins.ghost", "no plugin named \"ghost\" is registered (`rta plugin list` shows what is installed)"},
		{"8", "plugins.rediss", "no plugin named \"rediss\" is registered (did you mean `redis`?)"},
	}
	if got := checkRows(t, run); !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("the check lists\n%s\nwant\n%s", rowLines(got), rowLines(want))
	}
	// And `rta config set` answers for the same name what the check says of the section.
	for _, row := range want {
		ns, _, _ := strings.Cut(strings.TrimPrefix(row[1], "plugins."), "@")
		_, _, err := run("config", "set", "plugins."+ns+".a", "1")
		if verr := view.AsError(err, ""); verr.Code != "core.config.key.plugin" || verr.Message+" ("+verr.Hint+")" != row[2] {
			t.Errorf("`rta config set plugins.%s.a` is refused with %q (%q), want %q", ns, verr.Message, verr.Hint, row[2])
		}
	}
	var said []string
	doctorPluginConfig(reg, func(_, _, detail string) { said = append(said, detail) })
	if doctor := strings.Join(said, "\n"); !strings.Contains(doctor, "`rta plugin install pg`") || !strings.Contains(doctor, "`rta plugin install weather`") {
		t.Errorf("doctor says\n%s\nwant how to get each", doctor)
	}
	if hint := capabilityNotFound(reg, "weather.now").Hint; !strings.Contains(hint, "in the lab index") {
		t.Errorf("a capability of the same plugin is answered %q", hint)
	}
	if hint, ok := missingPluginHint([]plugin.Capability{{ID: "weather.today"}}, "weather.now"); ok {
		t.Errorf("a plugin that runs is told to install it: %q", hint)
	}
}
