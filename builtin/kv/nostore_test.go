package kv

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// With no store, every place that can say what to do next says the same thing:
// `kv set` makes one, locked with a passphrase chosen there. They disagreed —
// status sent a person to `kv set`, doctor to `kv init --generate` — and a
// missing key said only "run the listing", which lists nothing.
func TestEveryNoStoreHintGivesTheSameNextStep(t *testing.T) {
	setup(t)
	ctx := context.Background()
	const step = "`rta kv set db-password` creates one, and asks you to lock it with a passphrase or a key file"

	_, err := runGet(ctx, cliReq(map[string]any{"key": "db-password"}))
	if ve := view.AsError(err, "x"); ve.Code != "kv.notfound" || ve.Hint != "no store yet — "+step {
		t.Errorf("a missing key with no store: %+v, want the hint %q", ve, "no store yet — "+step)
	}

	v, err := runStatus(ctx, cliReq(nil))
	if err != nil {
		t.Fatal(err)
	}
	var state string
	for _, p := range v.(view.KeyValue).Pairs {
		if p.Key == "state" {
			state = p.Value
		}
	}
	if want := "no store yet — " + strings.ReplaceAll(step, "db-password", "<key>"); state != want {
		t.Errorf("status = %q, want %q", state, want)
	}
	if got := NoStoreNext(plugin.SurfaceCLI, "db-password"); got != step {
		t.Errorf("NoStoreNext = %q, want %q", got, step)
	}

	_, err = runRekey(ctx, cliReq(map[string]any{"generate": true}))
	if ve := view.AsError(err, "x"); ve.Code != "kv.rekey.nostore" || !strings.Contains(ve.Hint, "creates one, and asks you to lock it with a passphrase or a key file") {
		t.Errorf("rekey with no store: %+v", ve)
	}
	// A re-key is a choice of lock, so it is also told how to make the store
	// the key-file way it was reaching for.
	if ve := view.AsError(err, "x"); !strings.HasPrefix(ve.Hint, "`rta kv init --generate` makes one locked to a key — or ") {
		t.Errorf("rekey with no store leaves out the key: %q", ve.Hint)
	}

	_, err = runInit(ctx, cliReq(nil))
	if ve := view.AsError(err, "x"); ve.Code != "kv.init.nokey" || !strings.Contains(ve.Hint, "or skip init: `rta kv set <key>` creates one") {
		t.Errorf("init naming no key: %+v, want the way that needs no init", ve)
	}

	l, err := runList(ctx, cliReq(nil))
	if err != nil {
		t.Fatal(err)
	}
	if got := l.(view.Table).Empty; !strings.HasPrefix(got, "No keys stored yet — `rta kv set <key>` creates one") {
		t.Errorf("an empty listing with no store = %q", got)
	}
}

// A person at a terminal is asked for the value, so the call they are shown does
// not put one on the command line, where shell history keeps it; an agent has no
// prompt, and gives its value as an argument.
func TestNoStoreRecipientsShowsACallThatKeepsTheValueOffTheCommandLine(t *testing.T) {
	setup(t)
	for sf, want := range map[plugin.Surface]string{
		plugin.SurfaceCLI: "rta kv set <key> ",
		plugin.SurfaceMCP: `kv_set {"key":"<key>","value":"<value>"}`,
	} {
		v, err := runRecipients(context.Background(), cliReq(nil).WithSurface(sf))
		if err != nil {
			t.Fatal(err)
		}
		got := v.(view.Table).Empty
		if !strings.Contains(got, want) || !strings.Contains(got, "a passphrase or a key file, as you choose when it asks") ||
			(sf == plugin.SurfaceCLI && strings.Contains(got, "<value>")) {
			t.Errorf("%s: %q, want it to contain %q (and, at a terminal, no value)", sf, got, want)
		}
	}
}

// Once a store exists the listing is the way on, and an empty store says so in
// the words it always had.
func TestAnEmptyStoreIsNotAMissingOne(t *testing.T) {
	setup(t)
	text(t, runSet, map[string]any{"key": "k", "value": "v"}, false)
	text(t, runRemove, map[string]any{"key": "k", "purge": true}, false)

	_, err := runGet(context.Background(), cliReq(map[string]any{"key": "k", "passphrase": "correct horse battery staple"}))
	if ve := view.AsError(err, "x"); ve.Hint != "`rta kv list` lists every key" {
		t.Errorf("hint = %q", ve.Hint)
	}
	if got := emptyList(plugin.SurfaceCLI, 0, 0, "", "", ""); got != "No keys stored yet — `rta kv set` adds one" {
		t.Errorf("an empty store: %q", got)
	}
}

// Over MCP the agent is told what it can call, never a command line or a lock to
// choose: which lock the store gets is the operator's.
func TestNoStoreNextToAnAgentNamesOnlyItsTool(t *testing.T) {
	got := NoStoreNext(plugin.SurfaceMCP, "db")
	if got != "the `kv_set` tool creates it the first time it runs" {
		t.Errorf("NoStoreNext over MCP = %q", got)
	}
	if tui := NoStoreNext(plugin.SurfaceTUI, "db"); strings.Contains(tui, "rta ") || !strings.Contains(tui, "kv.set key=db") {
		t.Errorf("NoStoreNext in the TUI = %q, want its own names", tui)
	}
}

// Every page that says whether a profile can be used asks this one question of
// the references it maps, so the list, the card, doctor and the TUI's pane
// cannot grade one profile four ways. A reference into the store is unreadable
// where there is no store and nothing exported answers for it — and the
// variable is the default instance's alone: a labeled instance reads none, so
// its reference is read whatever is exported (profile.Bind).
func TestAReferenceIsUnreadableOnlyWhereNoStoreAndNoVariableCanAnswer(t *testing.T) {
	dir := setup(t)
	profile := config.Profile{Plugins: map[string]config.Connection{
		"db": {Secrets: map[string]string{"password": "kv:db-password", "user": "kv:db-user"}},
		"db/analytics": {Secrets: map[string]string{
			"password": "kv:analytics-password", "token": "kube:apps/db/token"}},
	}}
	sorted := func(entries []string) []string { slices.Sort(entries); return entries }

	if got, want := sorted(UnreadableEntries("staging", profile)),
		[]string{"analytics-password", "db-password", "db-user"}; !slices.Equal(got, want) {
		t.Errorf("with no store, the unreadable entries are %v, want %v", got, want)
	}

	t.Setenv("RTA_PROFILE_STAGING_PASSWORD", "from-the-environment")
	if got, want := sorted(UnreadableEntries("staging", profile)),
		[]string{"analytics-password", "db-user"}; !slices.Equal(got, want) {
		t.Errorf("an exported password answers for the default instance's only: %v, want %v", got, want)
	}
	if RefUnreadable(config.SecretRef{Scheme: "kv", Ref: "x"}, true) || RefUnreadable(config.SecretRef{Scheme: "kube", Ref: "x"}, false) {
		t.Error("a reference the environment answers for, or one that is not the store's, was called unreadable")
	}

	if err := os.WriteFile(filepath.Join(dir, "kv.age"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := UnreadableEntries("staging", profile); got != nil {
		t.Errorf("with a store the answer is not this question's to give, and it says %v", got)
	}
}

// One sentence for every page, in the words of the surface that says it.
func TestTheNoStoreSentenceIsSpelledForTheSurfaceThatSaysIt(t *testing.T) {
	entries := []string{"db-password", "db-user"}
	for sf, want := range map[plugin.Surface]string{
		plugin.SurfaceCLI: "2 credentials come from the store (db-password, db-user), and there is no store on this machine yet — `rta kv set db-password` creates it",
		plugin.SurfaceTUI: "2 credentials come from the store (db-password, db-user), and there is no store on this machine yet — `kv.set key=db-password` creates it",
	} {
		if got := NoStoreReason(sf, entries); got != want {
			t.Errorf("%v: %q, want %q", sf, got, want)
		}
	}
}

// On a screen, where there is no store the page and its tile name the key that
// makes one, which both of them answer.
func TestAPageAboutNoStoreNamesTheKeyThatMakesOne(t *testing.T) {
	setup(t)
	for h, want := range map[string]string{"kv.overview": "select it, press a to add", "kv.status": "press a to add the first key"} {
		c := capabilityOf(t, h)
		if !slices.ContainsFunc(c.Actions, func(a plugin.Action) bool { return a.Key == "a" && a.Target == "kv.set" }) {
			t.Fatalf("premise: %s adds an entry with a", h)
		}
		v, err := c.Run(context.Background(), plugin.NewRequest(nil, false, false).WithSurface(plugin.SurfaceTUI))
		if err != nil {
			t.Fatal(err)
		}
		if raw := fmt.Sprintf("%+v", v); !strings.Contains(raw, want) {
			t.Errorf("%s: %s", h, raw)
		}
	}
}

// The list answers a on a screen, so an empty one names that key and not a call to go
// and type; at a terminal and to an agent it is the command.
func TestAnEmptyListOnAScreenNamesItsKey(t *testing.T) {
	setup(t)
	empty := func(sf plugin.Surface) string {
		t.Helper()
		v, err := runList(context.Background(), req(nil, false).WithSurface(sf))
		if err != nil {
			t.Fatal(err)
		}
		return v.(view.Table).Empty
	}
	if got := empty(plugin.SurfaceTUI); got != "No keys stored yet — press a to add the first key, and choose the passphrase or the key file that locks it" {
		t.Errorf("with no store: %q", got)
	}
	set(t, "k", "v")
	text(t, runRemove, map[string]any{"key": "k", "purge": true}, false)
	if got := empty(plugin.SurfaceTUI); got != "No keys stored yet — press a to add one" {
		t.Errorf("with a store that is empty: %q", got)
	}
	if got := empty(plugin.SurfaceCLI); got != "No keys stored yet — `rta kv set` adds one" {
		t.Errorf("at a terminal: %q", got)
	}
	// A tree and an environment have no such key.
	for name, h := range map[string]plugin.Handler{"tree": runTree, "env": runEnv} {
		v, err := h(context.Background(), req(nil, false).WithSurface(plugin.SurfaceTUI))
		if err != nil {
			t.Fatal(err)
		}
		if said := fmt.Sprintf("%+v", v); strings.Contains(said, "press a") || !strings.Contains(said, "No keys stored yet") {
			t.Errorf("kv.%s: %s", name, said)
		}
	}
}
