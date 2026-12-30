package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// boxRegistry declares box.list and box.tree, both of what one box holds, and what their
// keys open with the box taken from the page: box.show at once, box.rm through its form,
// and box.ask, which asks in one line. A box is known by a path and a shelf, a number.
func boxRegistry(t *testing.T, columns []view.Column, row []string, got *callsMade) *registry.Registry {
	t.Helper()
	box := plugin.Field{Name: "box", Type: plugin.Path, Positional: true, Required: true, Help: "the box"}
	shelf := plugin.Field{Name: "shelf", Type: plugin.Int, Default: 1, Config: "shelf", Help: "where it stands"}
	entry := plugin.Field{Name: "entry", Type: plugin.String, Positional: true, Default: ".", Help: "what is in it"}
	keys := func(source plugin.ActionSource) []plugin.Action {
		of := map[string]string{"box": plugin.FromPage, "shelf": plugin.FromPage}
		return []plugin.Action{
			{Key: "enter", Label: "show", Target: "box.show", Source: source, Seed: of, Bare: true},
			{Key: "d", Label: "take out", Target: "box.rm", Source: source, Seed: of},
			{Key: "a", Label: "ask for", Target: "box.ask", Source: source, Seed: of, Confirm: true},
		}
	}
	ran := func(id string) plugin.Handler {
		return func(_ context.Context, req plugin.Request) (view.View, error) {
			*got = append(*got, fmt.Sprintf("%s %s on %d: %s", id, req.String("box"), req.Int("shelf"), req.String("entry")))
			return view.Text{Body: "done"}, nil
		}
	}
	why := plugin.Field{Name: "why", Type: plugin.String, Help: "w"}
	reg := registry.New()
	if err := reg.Register(plugin.Plugin{Name: "box", Summary: "boxes", Capabilities: []plugin.Capability{
		{ID: "box.list", Summary: "list", Safety: plugin.Read, Idempotent: true, Inputs: []plugin.Field{box, shelf}, Actions: keys(plugin.ActionRow),
			Run: func(context.Context, plugin.Request) (view.View, error) {
				return view.Table{Columns: columns, Rows: [][]string{row}, Total: 1}, nil
			}},
		{ID: "box.tree", Summary: "tree", Safety: plugin.Read, Idempotent: true, Inputs: []plugin.Field{box, shelf}, Actions: keys(plugin.ActionNode),
			Run: func(context.Context, plugin.Request) (view.View, error) {
				return view.Tree{Roots: []view.Node{{Label: row[0], Ref: row[0]}}}, nil
			}},
		{ID: "box.show", Summary: "show", Safety: plugin.Read, Idempotent: true, Inputs: []plugin.Field{box, entry, shelf}, Run: ran("show")},
		{ID: "box.rm", Summary: "take out", Safety: plugin.Destructive, Inputs: []plugin.Field{box, entry, shelf, why}, Run: ran("rm")},
		{ID: "box.ask", Summary: "ask", Safety: plugin.Write, Inputs: []plugin.Field{box, entry, shelf, why}, Run: ran("ask")},
	}}); err != nil {
		t.Fatal(err)
	}
	return reg
}

var ofABox = []view.Column{{Name: "Name"}, {Name: "Size"}}

// The rows of a box do not say which box, since the page was asked for one: the key hands
// that on, whoever said it, and what the row is called goes to the target's next place and
// never to the box.
func TestAKeyHandsOnWhatThePageIsOf(t *testing.T) {
	for name, c := range map[string]struct {
		given, stated map[string]any
		want          string
	}{
		"the box, and the default shelf": {map[string]any{"box": "~/a.box"}, nil, "~/a.box on 1: lid"},
		"the configured shelf":           {map[string]any{"box": "a.box"}, map[string]any{"shelf": 4}, "a.box on 4: lid"},
		"a shelf given over it":          {map[string]any{"box": "a.box", "shelf": 3}, map[string]any{"shelf": 4}, "a.box on 3: lid"},
	} {
		for _, id := range []string{"box.list", "box.tree"} {
			t.Run(name+"/"+id, func(t *testing.T) {
				var got callsMade
				m := listingOf(t, boxRegistry(t, ofABox, []string{"lid", "12"}, &got), id, c.given, c.stated)
				pressRun(t, m, keyEnter)
				if want := (callsMade{"show " + c.want}); !slices.Equal(got, want) {
					t.Errorf("enter ran %q, want %q", got, want)
				}
			})
		}
	}
}

// The value is the one the answer on screen was read with. What the configuration says by
// the time the key is pressed is another shelf, and the row was not read from it.
func TestWhatThePageIsOfIsNotAskedAgain(t *testing.T) {
	var got callsMade
	m := listingOf(t, boxRegistry(t, ofABox, []string{"lid", "12"}, &got), "box.list", map[string]any{"box": "a.box"}, map[string]any{"shelf": 4})
	m.pluginCfg = statedConfigOf(map[string]any{"shelf": 9})
	pressRun(t, m, keyEnter)
	if want := (callsMade{"show a.box on 4: lid"}); !slices.Equal(got, want) {
		t.Errorf("enter ran %q, want %q", got, want)
	}
}

// A column that has the name of an input the page gives is about something else, and the
// key says it does not read it.
func TestARowDoesNotSayWhatThePageGives(t *testing.T) {
	var got callsMade
	columns := []view.Column{{Name: "Name"}, {Name: "Box"}, {Name: "Shelf"}}
	m := listingOf(t, boxRegistry(t, columns, []string{"lid", "/etc/passwd", "9"}, &got), "box.list", map[string]any{"box": "a.box"}, nil)
	pressRun(t, m, keyEnter)
	if want := (callsMade{"show a.box on 1: lid"}); !slices.Equal(got, want) {
		t.Errorf("enter ran %q, want %q", got, want)
	}
}

// Both halves are the record, so whatever asks before it runs names both.
func TestWhatAsksNamesWhatThePageGave(t *testing.T) {
	for _, id := range []string{"box.list", "box.tree"} {
		for key, want := range map[string]string{"d": "take out: a.box lid (shelf 3)", "a": "ask for lid (box a.box, shelf 3)"} {
			t.Run(id+" "+key, func(t *testing.T) {
				var got callsMade
				m := listingOf(t, boxRegistry(t, ofABox, []string{"lid", "12"}, &got), id, map[string]any{"box": "a.box", "shelf": 3}, nil)
				m = pressRun(t, m, pressFor(key))
				if screen := plain(m.View().Content); len(got) != 0 || !strings.Contains(screen, want) {
					t.Errorf("%s ran %q and does not say %q:\n%s", key, got, want, screen)
				}
			})
		}
	}
}

// branchRegistry declares repo.branches, whose rows open repo.log: of the repository the page
// is of, at the branch the row names, neither of which that call insists on. Its own rows
// open repo.patch, of one commit, which has nothing to do with the branch it was listed for.
func branchRegistry(t *testing.T, bare bool, rows [][]string, got *callsMade) *registry.Registry {
	t.Helper()
	path := plugin.Field{Name: "path", Type: plugin.Path, Positional: true, Default: ".", Help: "the repository"}
	branch := plugin.Field{Name: "range", Type: plugin.String, Help: "a branch"}
	reg := registry.New()
	if err := reg.Register(plugin.Plugin{Name: "repo", Summary: "repositories", Capabilities: []plugin.Capability{
		{ID: "repo.branches", Summary: "branches", Safety: plugin.Read, Idempotent: true, Inputs: []plugin.Field{path},
			Actions: []plugin.Action{{Key: "enter", Label: "log", Target: "repo.log", Source: plugin.ActionRow, Bare: bare,
				Seed: map[string]string{"path": plugin.FromPage, "range": "Name"}}},
			Run: func(context.Context, plugin.Request) (view.View, error) {
				return view.Table{Columns: []view.Column{{Name: "Current"}, {Name: "Name"}}, Rows: rows, Total: len(rows)}, nil
			}},
		{ID: "repo.log", Summary: "log", Safety: plugin.Read, Idempotent: true,
			Inputs: []plugin.Field{path, branch},
			Actions: []plugin.Action{{Key: "enter", Label: "patch", Target: "repo.patch", Source: plugin.ActionRow, Bare: bare,
				Seed: map[string]string{"path": plugin.FromPage, "commit": "Hash", "range": plugin.NoColumn}}},
			Run: func(_ context.Context, req plugin.Request) (view.View, error) {
				*got = append(*got, fmt.Sprintf("log of %q in %s", req.String("range"), req.String("path")))
				return view.Table{Columns: []view.Column{{Name: "Hash"}}, Rows: [][]string{{"abc1234"}}, Total: 1}, nil
			}},
		{ID: "repo.patch", Summary: "patch", Safety: plugin.Read, Idempotent: true,
			Inputs: []plugin.Field{path, {Name: "commit", Type: plugin.String, Help: "a commit"}, branch},
			Run: func(_ context.Context, req plugin.Request) (view.View, error) {
				*got = append(*got, fmt.Sprintf("patch of %q and %q in %s", req.String("commit"), req.String("range"), req.String("path")))
				return view.Text{Body: "done"}, nil
			}},
	}}); err != nil {
		t.Fatal(err)
	}
	return reg
}

// Where the target insists on nothing, the flag the row fills is all that says what the key
// is for. A row that has nothing in that column opened the history of whatever is checked
// out, as if it had been asked for.
func TestAKeyForAnOptionalFlagNeedsItsColumn(t *testing.T) {
	for _, bare := range []bool{false, true} {
		var got callsMade
		m := listingOf(t, branchRegistry(t, bare, [][]string{{"", "feature"}}, &got), "repo.branches", inFolder("~/src/x"), nil)
		pressRun(t, m, keyEnter)
		if want := (callsMade{`log of "feature" in ~/src/x`}); !slices.Equal(got, want) {
			t.Errorf("bare %v: enter ran %q, want %q", bare, got, want)
		}
		for _, name := range []string{"", "—"} {
			got = nil
			m = listingOf(t, branchRegistry(t, bare, [][]string{{"yes", name}}, &got), "repo.branches", inFolder("~/src/x"), nil)
			m = pressRun(t, m, keyEnter)
			if screen := plain(m.View().Content); len(got) != 0 || m.form != nil || !strings.Contains(screen, "Name") {
				t.Errorf("bare %v: enter on a row called %q ran %q, or did not say what it lacks:\n%s", bare, name, got, screen)
			}
		}
	}
}

// What the list was asked for goes along with a key, but for what the key says it leaves with
// the page: the patch of a commit was asked for the branch as well, and refused for two answers.
func TestAKeyLeavesWithThePageWhatItSays(t *testing.T) {
	for _, bare := range []bool{false, true} {
		var got callsMade
		m := listingOf(t, branchRegistry(t, bare, nil, &got), "repo.log", map[string]any{"path": "~/src/x", "range": "feature"}, nil)
		pressRun(t, m, keyEnter)
		if want := (callsMade{`log of "feature" in ~/src/x`, `patch of "abc1234" and "" in ~/src/x`}); !slices.Equal(got, want) {
			t.Errorf("bare %v: enter ran %q, want %q", bare, got, want)
		}
	}
}
