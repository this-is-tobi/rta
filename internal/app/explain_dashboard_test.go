package app

import (
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/render/tui"
)

// The card says what the landing screen does with a capability: whether it
// runs unasked, why not when it does not, and at what pace once somebody
// names it. Three declaration facts on three lines added up to that, and
// none of them was on the card by that name.
func TestExplainCardSaysWhatTheDashboardDoesWithIt(t *testing.T) {
	reg, _ := NewRegistry()
	card := func(id string) string {
		c, ok := reg.Capability(id)
		if !ok {
			t.Fatalf("no capability %s", id)
		}
		kv := cardOf(reg, c)
		return pairValue(kv, "dashboard")
	}

	// Declared pace, declined automatic run.
	if got := card("eol.watch"); !strings.Contains(got, "declines to run unasked") || !strings.Contains(got, "every 2h") {
		t.Errorf("eol.watch: %q, want the refusal and the two-hour pace", got)
	}
	// Declined, and at the pace of the API it asks: it lists a cluster and then
	// asks endoflife.date once per product, so a thirty-second tile was a
	// beacon on a public host.
	if got := card("audit.kube.eol"); !strings.Contains(got, "declines to run unasked") || !strings.Contains(got, "every 2h") {
		t.Errorf("audit.kube.eol: %q, want the refusal and the two-hour pace", got)
	}
	// The other four only list the operator's own cluster, at a pace that
	// keeps a tile from re-listing it every half minute.
	if got := card("audit.kube.rbac"); !strings.Contains(got, "every 10m") {
		t.Errorf("audit.kube.rbac: %q, want the ten-minute pace", got)
	}
	// Declined, at the host's own pace: it reads this machine.
	if got := card("sys.load"); !strings.Contains(got, "every 5s") {
		t.Errorf("sys.load: %q", got)
	}
	// Needs an input nothing defaults.
	if got := card("cert.expiry"); !strings.Contains(got, "needs to be told what to look at") {
		t.Errorf("cert.expiry: %q", got)
	}
	// Never: a tile runs with no confirmation.
	if got := card("note.rm"); !strings.Contains(got, "never a tile") {
		t.Errorf("note.rm: %q", got)
	}
	// The one the automatic dashboard actually picks for its plugin.
	for _, p := range reg.Plugins() {
		if p.Name != "sys" {
			continue
		}
		id, ok := tui.TileFor(reg, p)
		if !ok {
			t.Fatal("sys has no automatic tile")
		}
		if got := card(id); !strings.Contains(got, "automatic tile") {
			t.Errorf("%s: %q, want it named as sys's automatic tile", id, got)
		}
		// Another previewable sys capability is a tile only when added.
		for _, c := range p.Capabilities {
			if c.ID != id && tui.Unasked(c) == "" {
				if got := card(c.ID); !strings.Contains(got, "when added") || !strings.Contains(got, id) {
					t.Errorf("%s: %q, want it offered when added and the automatic pick cited", c.ID, got)
				}
				break
			}
		}
	}
}

// debug.ansi reads its text from a pipe when a CLI call leaves it out, and a
// tile has no pipe: `rta dashboard add debug.ansi` wrote a tile answering "no
// text to explain" on every refresh, and the card offered that very command.
// The add is refused unless --with states the text, and the card says so, as
// it says what the pipe is for.
func TestATileIsToldToStateAPipedInput(t *testing.T) {
	reg, err := NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	run := session(t, reg)
	_, errOut, err := run("dashboard", "add", "debug.ansi", "--dry-run")
	if err == nil || !strings.Contains(errOut, "core.dashboard.needs") || !strings.Contains(errOut, "--with input=") {
		t.Errorf("err = %v, output %q; want core.dashboard.needs hinting --with input=", err, errOut)
	}
	if _, errOut, err := run("dashboard", "add", "debug.ansi", "--with", "input=x", "--dry-run"); err != nil {
		t.Errorf("a tile stating its text was refused: %v, %q", err, errOut)
	}
	c, ok := reg.Capability("debug.ansi")
	if !ok {
		t.Fatal("no debug.ansi")
	}
	kv := cardOf(reg, c)
	if got := pairValue(kv, "dashboard"); !strings.Contains(got, "`rta dashboard add debug.ansi --with input=…`") {
		t.Errorf("dashboard row = %q, want the add it takes", got)
	}
	if got := pairValue(kv, "input:input"); !strings.Contains(got, "pipe") || !strings.Contains(got, "required") {
		t.Errorf("input row = %q, want the pipe and where it is required", got)
	}
}

func TestPaceReadsAsAPersonWritesIt(t *testing.T) {
	cases := map[string]string{"2h": "2h", "90m": "90m", "1h30m": "90m", "45s": "45s"}
	for in, want := range cases {
		d, err := time.ParseDuration(in)
		if err != nil {
			t.Fatal(err)
		}
		if got := pace(d); got != want {
			t.Errorf("pace(%s) = %q, want %q", in, got, want)
		}
	}
}

// The card keeps the class every gate reads, and says beside it when the
// capability hands back the value itself: "safety write" alone told a reader
// that kv.get changes the store.
func TestTheCardSaysWhenACapabilityRevealsTheValue(t *testing.T) {
	reg, _ := NewRegistry()
	get, ok := reg.Capability("kv.get")
	if !ok {
		t.Fatal("no kv.get")
	}
	card := cardOf(reg, get)
	if got := pairValue(card, "safety"); got != "write" {
		t.Errorf("kv.get safety = %q, want the class the gates read, write", got)
	}
	if got := pairValue(card, "reveals"); !strings.Contains(got, "stored value itself") {
		t.Errorf("kv.get reveals = %q, want it to say the value comes back", got)
	}
	list, _ := reg.Capability("kv.list")
	if got := pairValue(cardOf(reg, list), "reveals"); got != "" {
		t.Errorf("kv.list reveals = %q, want no such row", got)
	}
}

// A plugin has one automatic tile or none. gen has none, its overview being left off the
// landing screen, and the cards of its passwords, its tokens and its UUIDs each said that
// they were the one.
func TestOneCapabilityOfAPluginAtMostIsCalledItsAutomaticTile(t *testing.T) {
	reg, _ := NewRegistry()
	for _, p := range reg.Plugins() {
		picked, _ := tui.TileFor(reg, p)
		for _, c := range p.Capabilities {
			got := pairValue(cardOf(reg, c), "dashboard")
			if strings.Contains(got, "this plugin's automatic tile") != (c.ID == picked) {
				t.Errorf("%s: %q, and the automatic tile of %s is %q", c.ID, got, p.Name, picked)
			}
		}
	}
	c, _ := reg.Capability("gen.password")
	if got, want := pairValue(cardOf(reg, c), "dashboard"), "the automatic dashboard leaves gen.overview out: "; !strings.Contains(got, want) {
		t.Errorf("gen.password: %q, want %q in it", got, want)
	}
}
