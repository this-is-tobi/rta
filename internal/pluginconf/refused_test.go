package pluginconf

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// partly is a registry holding a plugin this rta reads in part: demo.show, which
// reads `host`, runs, and demo.wipe, which reads `window` and `host` and maps a
// credential, is refused. The build renamed `span` to `window`, and `gone` to a key
// it no longer has.
func partly(t *testing.T) *registry.Registry {
	t.Helper()
	reg := registry.New()
	if err := reg.RegisterFrom(plugin.Plugin{Name: "demo", Summary: "d", Renamed: map[string]string{"span": "window", "gone": "away"}, Capabilities: []plugin.Capability{{
		ID: "demo.show", Summary: "show", Safety: plugin.Read,
		Inputs: []plugin.Field{{Name: "host", Type: plugin.String, Config: "host", Help: "host"}},
		Run:    func(context.Context, plugin.Request) (view.View, error) { return view.Text{}, nil },
	}}}, registry.Origin{}, registry.Refused{
		Capability: plugin.Capability{ID: "demo.wipe", Summary: "wipe", Safety: plugin.Destructive,
			Inputs: []plugin.Field{
				{Name: "host", Type: plugin.String, Config: "host", Help: "host"},
				{Name: "window", Type: plugin.Int, Config: "window", Min: 1, Max: 9, Help: "window"},
				{Name: "token", Type: plugin.Secret},
			}},
		Unknown: []string{`the restriction "two_person"`},
	}); err != nil {
		t.Fatal(err)
	}
	return reg
}

// A key that only a capability this rta refuses reads is stated for that
// capability, and read by it on the day rta is upgraded: the section applies, for
// the capabilities beside it, and the key waits. Its value is not judged, since
// what a refused declaration says of it may be newer than this rta too.
func TestAKeyOfARefusedCapabilityLeavesTheSectionApplied(t *testing.T) {
	reg := partly(t)
	stating := func(section map[string]any) config.Config {
		return trusted(t, config.Config{Plugins: map[string]map[string]any{"demo": section}})
	}
	r, problems := Resolve(stating(map[string]any{"host": "db.internal", "window": "soon"}), reg)
	if len(problems) != 0 {
		t.Errorf("the section is reported: %v", problems)
	}
	if p, withheld := r.Withheld("demo"); withheld {
		t.Errorf("the plugin is withheld: %s", p)
	}
	if got := r.For("demo")["host"]; got != "db.internal" {
		t.Errorf("host reaches the plugin as %v", got)
	}
	if got := r.Check(reg); len(got) != 0 {
		t.Errorf("the value of a key nothing here can judge is reported: %v", got)
	}

	// It is the one key that waits: `host` is read by what runs, and is judged by
	// that. What is known of it is its type and no other word of a declaration that
	// was held to no rule.
	want := map[string]plugin.Field{"window": {Name: "window", Config: "window", Type: plugin.Int}}
	if got := Unused(reg.RefusedBy("demo"), Readers(reg, "demo")); !reflect.DeepEqual(got, want) {
		t.Errorf("the keys that wait are %+v", got)
	}

	// A key nothing declares is what it was, and so is a credential, which no
	// section holds.
	for _, key := range []string{"windw", "token"} {
		if _, problems := Resolve(stating(map[string]any{key: "x"}), reg); len(problems) != 1 ||
			!strings.Contains(problems[0].Reason, "nothing in") {
			t.Errorf("%s: %v", key, problems)
		}
	}
}

// The section holds the plugin back until its old key is fixed, and what the key
// became is there to be said: the build reads it, whichever rta runs what reads it.
// Without the word the advice left is to delete a setting that only wants another
// name. The new key's help is not said with it, being held to no rule.
func TestAKeyRenamedToOneARefusedCapabilityReadsSaysSo(t *testing.T) {
	reg := partly(t)
	for key, want := range map[string]string{
		"span": `demo reads "window" in its place`,
		"gone": "`rta explain` lists the keys a capability reads",
	} {
		_, problems := Resolve(trusted(t, config.Config{Plugins: map[string]map[string]any{"demo": {key: 3}}}), reg)
		if len(problems) != 1 || problems[0].Hint != want {
			t.Errorf("%s: %+v, want the hint %q", key, problems, want)
		}
	}
}
