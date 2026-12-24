package tui

import (
	"context"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// filesRegistry declares demo.ls and demo.du, one listing name under a folder as a tree
// and the other as a table, and what their keys open: demo.cat at once, and demo.rm
// through its form.
func filesRegistry(t *testing.T, name string, got *callsMade) *registry.Registry {
	t.Helper()
	folder := plugin.Field{Name: "path", Type: plugin.Path, Default: ".", Config: "path", Local: true, Help: "the folder"}
	file := plugin.Field{Name: "file", Type: plugin.Path, Positional: true, Required: true, Help: "the file"}
	keys := func(source plugin.ActionSource) []plugin.Action {
		return []plugin.Action{
			{Key: "enter", Label: "open", Target: "demo.cat", Source: source, Under: "path", Bare: true},
			{Key: "d", Label: "delete", Target: "demo.rm", Source: source, Under: "path"},
		}
	}
	reg := registry.New()
	err := reg.Register(plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{
		{ID: "demo.ls", Summary: "list", Safety: plugin.Read, Idempotent: true, Inputs: []plugin.Field{folder}, Actions: keys(plugin.ActionNode),
			Run: func(context.Context, plugin.Request) (view.View, error) {
				return view.Tree{Roots: []view.Node{{Label: name, Ref: name}}}, nil
			}},
		{ID: "demo.du", Summary: "sizes", Safety: plugin.Read, Idempotent: true, Inputs: []plugin.Field{folder}, Actions: keys(plugin.ActionRow),
			Run: func(context.Context, plugin.Request) (view.View, error) {
				return view.Table{Columns: []view.Column{{Name: "Path"}, {Name: "Size"}}, Rows: [][]string{{name, "12"}}}, nil
			}},
		{ID: "demo.cat", Summary: "file", Safety: plugin.Read, Idempotent: true, Inputs: []plugin.Field{file, {Name: "lines", Type: plugin.Int, Help: "l"}},
			Run: got.run("demo.cat", "file")},
		{ID: "demo.rm", Summary: "remove", Safety: plugin.Destructive, Inputs: []plugin.Field{file, {Name: "why", Type: plugin.String, Help: "w"}},
			Run: got.run("demo.rm", "file")},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

// ranHere is m with the answer of the run cmd is, by the command itself, so that what a
// run hands over with its answer is in it.
func ranHere(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	for _, msg := range answers(cmd) {
		if got, ok := msg.(resultMsg); ok {
			next, _ := m.Update(got)
			return next.(Model)
		}
	}
	t.Fatal("the command ran nothing")
	return m
}

// listingOf is capability id on screen, run with values over what the configuration states.
func listingOf(t *testing.T, reg *registry.Registry, id string, values, stated map[string]any) Model {
	t.Helper()
	t.Setenv("RTA_CONFIG", t.TempDir()+"/config.yaml")
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	sized, _ := New(reg, config.Dashboard{}, statedConfigOf(stated)).Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m := sized.(Model)
	m.current, m.lastValues = mustCap(t, reg, id), values
	return ranHere(t, m, m.startRun(m.current, values, false))
}

func inFolder(s string) map[string]any { return map[string]any{"path": s} }

// The key on `docs` in a listing of ~/src opens ~/src/docs, whoever said ~/src: the call,
// the configuration or the input's default. The folder is handed on as it was written,
// and a name that would read as another place alone is read beneath it.
func TestAKeyOpensWhatIsBeneathTheListing(t *testing.T) {
	for name, c := range map[string]struct {
		given, stated map[string]any
		entry, want   string
	}{
		"the default":                  {nil, nil, "docs", "./docs"},
		"the one given":                {inFolder("~/src"), nil, "docs", "~/src/docs"},
		"the configured one":           {nil, inFolder("/srv/data"), "docs", "/srv/data/docs"},
		"the given over the stated":    {inFolder("notes"), inFolder("/srv/data"), "docs", "notes/docs"},
		"a slash at its end":           {inFolder("src/"), nil, "docs", "src/docs"},
		"the root":                     {inFolder("/"), nil, "etc", "/etc"},
		"an entry of some depth":       {inFolder("src"), nil, "docs/guide/a.md", "src/docs/guide/a.md"},
		"an entry called a tilde":      {nil, nil, "~", "./~"},
		"an entry like somebody's":     {nil, nil, "~root", "./~root"},
		"an entry like a flag":         {nil, nil, "-rf", "./-rf"},
		"the folder itself":            {inFolder("~/src"), nil, ".", "~/src"},
		"a way round that stays in it": {inFolder("src"), nil, "docs/../guide", "src/guide"},
		"dots that climb nowhere":      {inFolder("src"), nil, "..docs", "src/..docs"},
	} {
		for _, id := range []string{"demo.ls", "demo.du"} {
			t.Run(name+"/"+id, func(t *testing.T) {
				var got callsMade
				m := listingOf(t, filesRegistry(t, c.entry, &got), id, c.given, c.stated)
				pressRun(t, m, keyEnter)
				if want := (callsMade{"demo.cat " + c.want}); !slices.Equal(got, want) {
					t.Errorf("enter on %q ran %q, want %q", c.entry, got, want)
				}
			})
		}
	}
}

// The listing says docs, and the form of what the key would do to it says which docs:
// the box is answered, so nothing else on the screen has the path.
func TestAFormSaysWhereWhatItIsAboutIs(t *testing.T) {
	for _, id := range []string{"demo.ls", "demo.du"} {
		t.Run(id, func(t *testing.T) {
			var got callsMade
			m := pressRun(t, listingOf(t, filesRegistry(t, "docs", &got), id, inFolder("~/src"), nil), pressFor("d"))
			if m.mode != modeForm || len(got) != 0 {
				t.Fatalf("d left mode %v and ran %q, want the form", m.mode, got)
			}
			if screen := plain(m.View().Content); !strings.Contains(screen, "delete: ~/src/docs ─") {
				t.Errorf("the form does not say what it would delete:\n%s", screen)
			}
		})
	}
}

// Nothing beneath a folder is called by a name that climbs out of it, so a listing that
// holds one, an archive's or a bucket's, sends its key nowhere: not there, and not to the
// form either, where the box would read as a place somebody chose.
func TestAnEntryThatClimbsOutOfItsListingOpensNothing(t *testing.T) {
	for _, entry := range []string{"..", "../other", "docs/../../other", "../../etc/passwd", "./.."} {
		for _, id := range []string{"demo.ls", "demo.du"} {
			for _, k := range []string{"enter", "d"} {
				t.Run(id+" "+k+" "+entry, func(t *testing.T) {
					var got callsMade
					m := listingOf(t, filesRegistry(t, entry, &got), id, inFolder("~/src"), nil)
					m = pressRun(t, m, pressFor(k))
					if len(got) != 0 || m.mode != modeResult || m.current.ID != id {
						t.Fatalf("%s on %q ran %q and left mode %v on %s", k, entry, got, m.mode, m.current.ID)
					}
					if want := entry + " is outside the folder listed here, ~/src — " + k + " "; !strings.Contains(m.flashBad, want) {
						t.Errorf("%s says %q, want %q in it", k, m.flashBad, want)
					}
				})
			}
		}
	}
}

// An absolute entry is a place of its own, and whoever wrote the listing named it: the
// key opens the form with it in its box, one that is bare included, and runs nothing.
func TestAnAbsoluteEntryIsReadBeforeItIsOpened(t *testing.T) {
	for _, id := range []string{"demo.ls", "demo.du"} {
		for k, target := range map[string]string{"enter": "demo.cat", "d": "demo.rm"} {
			t.Run(id+" "+k, func(t *testing.T) {
				var got callsMade
				m := listingOf(t, filesRegistry(t, "/etc/hosts", &got), id, inFolder("~/src"), nil)
				m = pressRun(t, m, pressFor(k))
				if len(got) != 0 || m.mode != modeForm || m.current.ID != target {
					t.Fatalf("%s ran %q and left mode %v on %s, want the form of %s", k, got, m.mode, m.current.ID, target)
				}
				if asked := askedNames(m.form); asked[0] != "file" {
					t.Errorf("the form asks %q, want the path first", asked)
				}
				if screen := plain(m.View().Content); !strings.Contains(screen, "/etc/hosts") {
					t.Errorf("the form does not show where the key goes:\n%s", screen)
				}
				if sent := m.form.values()["file"]; sent != "/etc/hosts" {
					t.Errorf("the form as it opened sends %v", sent)
				}
			})
		}
	}
}

// What a listing was read from is the folder its run had: one the configuration states
// since is another, and no entry on screen is of it.
func TestAKeyIsBeneathTheFolderTheListingWasReadFrom(t *testing.T) {
	var got callsMade
	m := listingOf(t, filesRegistry(t, "docs", &got), "demo.ls", nil, inFolder("/srv/old"))
	m.pluginCfg = statedConfigOf(inFolder("/srv/new"))
	pressRun(t, m, keyEnter)
	next, cmd := m.Update(pressFor("r"))
	pressRun(t, ranHere(t, next.(Model), cmd), keyEnter)
	if want := (callsMade{"demo.cat /srv/old/docs", "demo.cat /srv/new/docs"}); !slices.Equal(got, want) {
		t.Errorf("ran %q, want the folder of each answer: %q", got, want)
	}
}
