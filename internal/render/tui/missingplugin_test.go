package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/paths"
)

// The pane said that an entry's plugin is not a registered one and nothing of how
// to get it, where `rta profile show` names the install, the index that carries it
// or the name that was meant. What it had to say it with ended at the first-party
// names, and was dropped before it was drawn.
func TestThePaneSaysHowToGetAPluginThatIsNotHereAsTheCommandLineDoes(t *testing.T) {
	noHistory(t)
	entries := map[string]config.Connection{"weather": {}, "rediss": {}, "ghost": {}, "pg": {}}
	m := profileModel(t, config.Config{Profiles: map[string]config.Profile{
		"staging": {Plugins: entries},
		"late":    {TTL: "soon", Plugins: map[string]config.Connection{"db": {}}},
	}})
	dir := filepath.Join(paths.Indexes(), "lab", "index")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := "name: weather\nversion: 0.1.0\nsummary: the weather\nplatforms:\n  - os: linux\n    arch: amd64\n" +
		"    url: https://example.test/weather_linux_amd64\n    sha256: " + strings.Repeat("a", 64) +
		"\ncapabilities:\n  - id: weather.today\n    safety: read\n"
	if err := os.WriteFile(filepath.Join(dir, "weather.yaml"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	m.profiles = m.profileRows()

	for _, width := range []int{120, 80, 60, 40} {
		m.width, m.height = width, 60
		m.profileOpen, m.mode = "staging", modeProfilePlugins
		inner := paneText(plain(m.connsView()))
		for name, fix := range map[string]string{
			"weather": "weather is a plugin in the lab index — `rta plugin install weather` installs it",
			"rediss":  "did you mean `redis`?",
			"pg":      "pg is a first-party plugin — `rta plugin install pg` installs it",
			"ghost":   "`rta plugin list` shows what is installed, including anything found and not run",
		} {
			if want := `profile names "` + name + `", which is not a registered plugin ` + fix; !strings.Contains(inner, want) {
				t.Errorf("width %d: the plugins pane does not say %q:\n%s", width, want, plain(m.connsView()))
			}
		}

		// A problem of the environment itself has no entry to say its fix under.
		m.profileOpen, m.mode = "", modeProfiles
		if out, want := paneText(plain(m.profilesView())), "has ttl soon, which is not a duration write it as `30m`, `2h`, `12h`"; !strings.Contains(out, want) {
			t.Errorf("width %d: the environments pane does not say %q:\n%s", width, want, plain(m.profilesView()))
		}
	}
}
