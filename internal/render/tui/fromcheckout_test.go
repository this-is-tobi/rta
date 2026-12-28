package tui

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/checkout/remotes"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// forge declares forge.run.show, a read of one run whose repository the checkout may fill,
// and what its keys do about that run: retry it at once (u), or once a form was answered
// (a). And forge.run.list, the runs of a repository, with a key that syncs it at once and
// one that starts a run of it once a form was answered. None that changes something takes
// its repository from the checkout, as none may. Every call is answered by run, told which
// capability it is of.
func forge(run func(id string, req plugin.Request) view.View) plugin.Plugin {
	id := plugin.Field{Name: "id", Type: plugin.Int, Positional: true, Required: true, Help: "which run"}
	repo := plugin.Field{Name: "repo", Type: plugin.String, Config: "repo", Help: "the repository"}
	read := repo
	read.Checkout = plugin.CheckoutRepo
	api := plugin.Field{Name: "url", Type: plugin.String, Config: "url", Local: true, Endpoint: plugin.EndpointURL,
		Default: "https://api.github.com", Help: "the API"}
	key := func(key, target string, source plugin.ActionSource, bare bool) plugin.Action {
		return plugin.Action{Key: key, Label: "act", Target: target, Source: source, Bare: bare}
	}
	asking := func(name string) plugin.Field {
		return plugin.Field{Name: name, Type: plugin.String, Required: true, Help: "what to say"}
	}
	p := plugin.Plugin{Name: "forge", Summary: "forge", Capabilities: []plugin.Capability{
		{ID: "forge.run.show", Summary: "show", Safety: plugin.Read, Idempotent: true, Inputs: []plugin.Field{id, read, api},
			Actions: []plugin.Action{key("u", "forge.run.retry", plugin.ActionSelf, true), key("a", "forge.run.note", plugin.ActionSelf, false)}},
		{ID: "forge.run.retry", Summary: "retry", Safety: plugin.Write, Inputs: []plugin.Field{id, repo, api}},
		{ID: "forge.run.note", Summary: "note", Safety: plugin.Write,
			Inputs: []plugin.Field{id, repo, api, asking("text")}},
		{ID: "forge.run.list", Summary: "list", Safety: plugin.Read, Idempotent: true, Inputs: []plugin.Field{read, api},
			Actions: []plugin.Action{key("u", "forge.sync", plugin.ActionNone, true), key("a", "forge.run.start", plugin.ActionNone, false)}},
		{ID: "forge.sync", Summary: "sync", Safety: plugin.Write, Inputs: []plugin.Field{repo, api}},
		{ID: "forge.run.start", Summary: "start", Safety: plugin.Write, Inputs: []plugin.Field{repo, api, asking("branch")}},
	}}
	for i := range p.Capabilities {
		c := &p.Capabilities[i]
		c.Run = func(_ context.Context, req plugin.Request) (view.View, error) { return run(c.ID, req), nil }
	}
	return p
}

func forgeRegistry(t *testing.T) *registry.Registry {
	t.Helper()
	reg := registry.New()
	if err := reg.Register(forge(func(string, plugin.Request) view.View { return view.Text{Body: "done"} })); err != nil {
		t.Fatal(err)
	}
	return reg
}

// checkedOut is the test in a clone whose one remote is acme/api on GitHub.
func checkedOut(t *testing.T) {
	t.Helper()
	previous := remotes.Set(func() []remotes.Remote { return []remotes.Remote{{Host: "github.com", Path: "acme/api"}} })
	t.Cleanup(func() { remotes.Set(previous) })
}

// A page opened in a clone by the number of its run alone found the repository there, and
// a key on it found none, since a call that changes something takes no record from the
// checkout: it went to the repository the configuration names, or was refused for naming
// none. The page says which repository it is about, and so does its key.
func TestAKeyTakesTheRepositoryItsPageFoundInTheCheckout(t *testing.T) {
	checkedOut(t)
	run := func(more map[string]any) map[string]any { return over(map[string]any{"id": 7}, more) }
	elsewhere := map[string]any{"repo": "acme/other"}
	for name, tc := range map[string]struct {
		given, stated map[string]any
		ran           any
		box           string
	}{
		"nobody named one":            {run(nil), nil, "acme/api", "acme/api"},
		"the configuration names one": {run(nil), elsewhere, "acme/api", "acme/api"},
		"the page was given one":      {run(elsewhere), nil, "acme/other", "acme/other"},
		// No remote of the checkout is on that server, so the page was the
		// configuration's, which the key reads for itself.
		"the page was of another server": {run(map[string]any{"url": "https://git.acme.dev/api"}), elsewhere, nil, "acme/other"},
	} {
		page := listingOf(t, forgeRegistry(t), "forge.run.show", tc.given, tc.stated)
		if got, formed := ranWith(t, page, "u"); formed || got["repo"] != tc.ran {
			t.Errorf("%s: the key ran with %v (a form: %v), want repo %v", name, got, formed, tc.ran)
		}
		m := press(t, page, "a")
		if m.mode != modeForm {
			t.Fatalf("%s: the key opened no form: %v", name, m.mode)
		}
		if got := m.form.textOf("repo"); got != tc.box {
			t.Errorf("%s: the form opened with repo %q, want %q", name, got, tc.box)
		}
	}
}

// The key of a tile is about what the tile is about: the repository the checkout gave it,
// and not the one it gave the page of the same capability left before, nor one it gave the
// tile while another environment was switched on, whose server the checkout knows.
func TestAKeyOfATileTakesTheRepositoryTheCheckoutGaveTheTile(t *testing.T) {
	checkedOut(t)
	var ran []string
	record := func(id string, req plugin.Request) view.View {
		ran = append(ran, id+" "+req.String("repo")+" on "+req.String("url"))
		return view.Text{Body: "done"}
	}
	selected := func(m Model) Model {
		m.selected = slices.IndexFunc(m.tiles, func(tl tile) bool { return tl.cap.ID == "forge.run.list" })
		return m
	}
	press := func(m Model) string {
		ran = nil
		pressing(t, selected(m), "u")
		return strings.Join(ran, ", ")
	}
	forgeAt := func(url string) config.Profile {
		return config.Profile{Plugins: map[string]config.Connection{"forge": conn(map[string]any{"url": url})}}
	}
	m := pinnedModel(t, config.Config{Profiles: map[string]config.Profile{"work": forgeAt("https://git.acme.dev/api")}},
		config.Dashboard{Tiles: []config.Tile{{ID: "forge.run.list"}}}, forge(record))
	m = tickedOver(t, m)

	const here = "forge.sync acme/api on https://api.github.com"
	if got := press(m); got != here {
		t.Errorf("the key of the tile ran %q, want %q", got, here)
	}
	page := selected(m)
	page.result = resultMsg{cap: page.tiles[page.selected].cap, checkout: map[string]any{"repo": "acme/before"}}
	if got := press(page); got != here {
		t.Errorf("after a page about another repository the key of the tile ran %q, want %q", got, here)
	}
	rebuilt := m
	rebuilt.rebuildTiles()
	if got := press(rebuilt); got != here {
		t.Errorf("once the dashboard was put together again the key of the tile ran %q, want %q", got, here)
	}
	form := pressing(t, selected(m), "a")
	if form.mode != modeForm {
		t.Fatalf("the key of the tile opened no form: mode %v, saying %q", form.mode, form.flash)
	}
	if got := form.form.textOf("repo"); got != "acme/api" {
		t.Errorf("the form of the tile's key opened with repo %q, want acme/api", got)
	}

	switchTo(t, "work")
	switched := tickedOver(t, m)
	const there = "forge.sync  on https://git.acme.dev/api"
	if got := press(switched); got != there {
		t.Errorf("about work the key of the tile ran %q, want %q", got, there)
	}
	i := selected(m).selected
	unanswered := switched
	unanswered.tiles = slices.Clone(switched.tiles)
	unanswered.tiles[i].from, unanswered.tiles[i].checkout = m.tiles[i].from, m.tiles[i].checkout
	if got := press(unanswered); got != there {
		t.Errorf("before work has answered the key of the tile ran %q, want %q", got, there)
	}
	unanswered.landTile(i, nil, view.Errorf("tui.tile.overdue", "no answer yet"))
	if got := press(unanswered); got != there {
		t.Errorf("while work is late to answer the key of the tile ran %q, want %q", got, there)
	}
}

// A tile about one record has no row to pick: its key opens the page of the record, which
// is where the key acts.
func TestAKeyOfATileAboutOneRecordAsksForNoRow(t *testing.T) {
	m := pinnedModel(t, config.Config{}, config.Dashboard{Tiles: []config.Tile{{ID: "forge.run.show", With: map[string]any{"id": 7}}}},
		forge(func(string, plugin.Request) view.View { return view.Text{Body: "run 7"} }))
	m = tickedOver(t, m)
	m.selected = slices.IndexFunc(m.tiles, func(tl tile) bool { return tl.cap.ID == "forge.run.show" })
	page := pressing(t, m, "u")
	if page.mode != modeResult || page.current.ID != "forge.run.show" {
		t.Fatalf("the key left mode %v on %q, want the page of the run", page.mode, page.current.ID)
	}
	if want := "u act acts on what this page is about"; !strings.Contains(page.flash, want) {
		t.Errorf("the page says %q, want %q", page.flash, want)
	}
}
