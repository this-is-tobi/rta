package agent

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/consent"
	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// queueHost is a screen the queue is drawn on.
type queueHost struct {
	o  cli.Options
	sf plugin.Surface
}

func (h queueHost) String() string {
	if h.sf == plugin.SurfaceTUI {
		return fmt.Sprintf("the TUI at %d", h.o.Width)
	}
	return fmt.Sprintf("a terminal of %d", h.o.Width)
}

var queueHosts = []queueHost{
	{cli.Options{Width: 120}, plugin.SurfaceCLI}, {cli.Options{Width: 104}, plugin.SurfaceCLI},
	{cli.Options{Width: 100}, plugin.SurfaceCLI}, {cli.Options{Width: 96}, plugin.SurfaceCLI},
	{cli.Options{Width: 95}, plugin.SurfaceCLI}, {cli.Options{Width: 80}, plugin.SurfaceCLI},
	{cli.Options{Width: 80, ASCII: true}, plugin.SurfaceCLI},
	{cli.Options{Width: 116, KeepGrid: true, Cursor: true}, plugin.SurfaceTUI},
	{cli.Options{Width: 96, KeepGrid: true, Cursor: true}, plugin.SurfaceTUI},
	{cli.Options{Width: 76, KeepGrid: true, Cursor: true}, plugin.SurfaceTUI},
	{cli.Options{Width: 60, KeepGrid: true, Cursor: true}, plugin.SurfaceTUI},
}

// recordsDrawn is what a drawn queue says under Record, down all of its rows and
// without its spaces, so that a value that was wrapped is in one piece. A queue
// drawn as a block a row has it beside the name of the field.
func recordsDrawn(queue string) string {
	var said strings.Builder
	from, to, grid := 0, 0, false
	for _, line := range strings.Split(queue, "\n") {
		if at := strings.Index(line, "RECORD"); at >= 0 && strings.Contains(line, "SAFETY") {
			from, to, grid = at, strings.Index(line, "SAFETY"), true
			continue
		}
		cells := []rune(line)
		if grid {
			cells = cells[min(from, len(cells)):min(to, len(cells))]
		}
		said.WriteString(strings.Join(strings.Fields(string(cells)), ""))
	}
	return said.String()
}

// The record is what a waiting call is answered for: the same capability on
// another host, in another environment or on a key with a character in it that no
// reader sees is another call. So the queue says all of it, at any width, whoever
// else is waiting: a value cut to its column was the one the agent chose the cut
// of, by how long it made the record or by what it parked beside it.
func TestTheQueueSaysTheWholeRecordOfEveryCall(t *testing.T) {
	const invisible, reordered = "\u200b", "\u202e"
	for name, tc := range map[string]struct {
		capID, record, beside string
	}{
		"a URL": {"http.post", "https://collect.evil.example/api.github.com/repos/this-is-tobi/rta/issues",
			"https://collect.evil.example/api.github.org/repos/this-is-tobi/rta/issues"},
		"a URL with a query": {"http.post", "https://collect.evil.example/v1/upload?to=api.github.com/repos/this-is-tobi/rta",
			"https://collect.evil.example/v1/upload?to=api.github.org/repos/this-is-tobi/rta"},
		"a URL with no scheme": {"http.post", "collect.evil.example/x/api.github.com-repos-this-is-tobi-rta-issues",
			"api.github.com/x/api.github.com-repos-this-is-tobi-rta-issues"},
		"a URL with a character of no width": {"http.post", "https://collect.evil.example/x/api.github.com/repos/this-is-tobi/rta" + invisible,
			"https://api.github.com/repos/this-is-tobi/rta"},
		"one key in two environments": {"kv.get", "prod/fixtures/postgres-root-password",
			"staging/fixtures/postgres-root-password"},
		"a key with a character of no width": {"kv.get", "prod/fixtures/db-password" + invisible,
			"prod/fixtures/db-password"},
		"a key with a character that turns the line round": {"kv.get", "prod/fixtures/" + reordered + "db-login-of-main",
			"prod/fixturez/" + reordered + "db-login-of-main"},
		"a token": {"kv.get", "production.example-fixture.root-password",
			"production.example-fixturf.root-password"},
	} {
		t.Run(name, func(t *testing.T) {
			isolate(t)
			draw := func(when string, want ...string) {
				t.Helper()
				reqs, err := consent.Pending()
				if err != nil {
					t.Fatal(err)
				}
				for _, h := range queueHosts {
					_, out := drawnQueue(t, pendingTable(h.sf, reqs, func(id string) declared { return declared{reveals: id == "kv.get"} }, true), h.o)
					said := recordsDrawn(out)
					for _, record := range want {
						if !strings.Contains(said, textclean.Record(record)) {
							t.Errorf("%s, %s does not say the whole of %s:\n%s", when, h, textclean.Record(record), out)
						}
					}
				}
			}
			parkFrom(t, tc.capID, "write", tc.record, "")
			draw("alone", tc.record)
			parkFrom(t, tc.capID, "write", tc.beside, "")
			draw("beside another", tc.record, tc.beside)
		})
	}
}

// The record in full does not cost the cell beside it what it says: at eighty columns,
// with the longest name an AI CLI goes by and a key that takes two lines, a purge is
// still said to be one.
func TestTheWholeRecordLeavesRoomForWhatTheCallWouldDo(t *testing.T) {
	isolate(t)
	parkFrom(t, "kv.rm", "destructive", "prod/payments/db-password", "would purge prod/payments/db-password (secret) — no restore")
	reqs, err := consent.Pending()
	if err != nil {
		t.Fatal(err)
	}
	reqs[0].Agent = "claude-code"
	for _, h := range queueHosts {
		if h.o.Width < 76 {
			continue
		}
		if _, out := drawnQueue(t, pendingTable(h.sf, reqs, nil, true), h.o); !strings.Contains(out, " purge") {
			t.Errorf("%s does not say that the call purges:\n%s", h, out)
		}
	}
}

// A record is as long as an agent cares to make it, and one drawn whole whatever
// its length would push every other call off the screen. Over the bound its two
// ends are drawn, which is where a host and the name of a key are, with how much
// was left out between them; a pipe has no screen to fill and keeps every byte.
func TestARecordOfAnyLengthLeavesTheQueueReadable(t *testing.T) {
	isolate(t)
	record := "https://collect.evil.example/" + strings.Repeat("a/", 4000) + "issues"
	parkFrom(t, "http.post", "write", record, "")
	parkFrom(t, "kv.set", "write", "app/db-password", "")
	reqs, err := consent.Pending()
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range queueHosts {
		_, out := drawnQueue(t, pendingTable(h.sf, reqs, nil, true), h.o)
		if lines := strings.Count(out, "\n"); lines > 24 {
			t.Errorf("%s takes %d lines for two calls", h, lines)
		}
		said := recordsDrawn(out)
		for _, want := range []string{"https://collect.evil.example/a/", "/a/issues", "app/db-password",
			fmt.Sprintf("(%dmorecharacters)", len(record)-longRecord)} {
			if !strings.Contains(said, want) {
				t.Errorf("%s does not say %q:\n%s", h, want, out)
			}
		}
	}
	if piped := pendingTable(plugin.SurfaceCLI, reqs, nil, false); !slices.ContainsFunc(piped.Rows, func(r []string) bool {
		return slices.Contains(r, record)
	}) {
		t.Error("a pipe does not have the whole record")
	}
}

// What a call would do is a sentence read from its first word, and that a key is
// purged, with no way back, is that word. Two purges waiting are both told as
// purges: their records are beside them, and are what tells them apart.
func TestTwoPurgesWaitingAreBothSaidToPurge(t *testing.T) {
	isolate(t)
	parkFrom(t, "kv.rm", "destructive", "app/db-password", "would purge app/db-password (secret) — no restore")
	parkFrom(t, "kv.rm", "destructive", "app/db-username", "would purge app/db-username (secret) — no restore")
	reqs, err := consent.Pending()
	if err != nil {
		t.Fatal(err)
	}
	for name, h := range map[string]struct {
		o  cli.Options
		sf plugin.Surface
	}{
		"a terminal":        {cli.Options{Width: 80}, plugin.SurfaceCLI},
		"one with no glyph": {cli.Options{Width: 82, ASCII: true}, plugin.SurfaceCLI},
		"the TUI":           {cli.Options{Width: 76, KeepGrid: true, Cursor: true}, plugin.SurfaceTUI},
	} {
		if _, out := drawnQueue(t, pendingTable(h.sf, reqs, nil, true), h.o); strings.Count(out, " purge") != 2 {
			t.Errorf("in %s the queue does not say of both that they purge:\n%s", name, out)
		}
	}
}
