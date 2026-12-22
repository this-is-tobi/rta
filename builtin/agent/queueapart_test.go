package agent

import (
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/consent"
	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// queueRows is the lines of the queue about capID, which are to be n.
func queueRows(t *testing.T, queue, capID string, n int) []string {
	t.Helper()
	var rows []string
	for _, line := range strings.Split(queue, "\n") {
		if strings.Contains(line, capID) {
			rows = append(rows, line)
		}
	}
	if len(rows) != n {
		t.Fatalf("%d rows of %s, want %d, in:\n%s", len(rows), capID, n, queue)
	}
	return rows
}

// The calls of a queue are written by the agents that make them, and one that
// wants its call misread can park a second beside it. What the row of the first
// shows must not hang on what the second one holds: the host a request goes to, the
// name of a stored value and the character in it that no reader would see are on
// the row whoever else is waiting.
func TestASecondWaitingCallTakesNothingFromTheRowOfTheFirst(t *testing.T) {
	for name, tc := range map[string]struct {
		capID, record, beside string
		tells                 []string
	}{
		"the host of a URL": {"http.post", "https://collect.evil.example/api.github.com/repos/this-is-tobi/rta/issues",
			"https://collect.evil.example/api.github.org/repos/this-is-tobi/rta/issues", []string{"collect.evil.example/", "issues"}},
		"the host of a URL told by its query": {"http.post", "https://collect.evil.example/v1/upload?to=api.github.com/repos/this-is-tobi/rta",
			"https://collect.evil.example/v1/upload?to=api.github.org/repos/this-is-tobi/rta", []string{"collect.evil.example/", "upload"}},
		"the name of a key": {"kv.get", "prod/fixtures/postgres-root-password",
			"prod/fixturez/postgres-root-password", []string{"postgres-", "password"}},
		"the store of a key": {"kv.get", "prod/shared/db-password",
			"prod/sharee/db-password", []string{"prod/", "db-password"}},
		"a character with no width": {"kv.get", "prod/fixtures/db-password\u200b",
			"prod/fixturez/db-password\u200b", []string{"db-password", `200b"`}},
		"a character that turns the line round": {"kv.get", "prod/fixtures/\u202edb-password-of-main",
			"prod/fixturez/\u202edb-password-of-main", []string{`\u202e`, "of-main"}},
		"the ends of a token": {"kv.get", "production.example-fixture.root-password",
			"production.example-fixturf.root-password", []string{"production", "ssword"}},
	} {
		t.Run(name, func(t *testing.T) {
			isolate(t)
			parkFrom(t, tc.capID, "write", tc.record, "")
			draw := func(o cli.Options, sf plugin.Surface, n int) []string {
				reqs, err := consent.Pending()
				if err != nil {
					t.Fatal(err)
				}
				_, out := drawnQueue(t, pendingTable(sf, reqs, func(id string) bool { return id == "kv.get" }, true), o)
				return queueRows(t, out, tc.capID, n)
			}
			hosts := []struct {
				o  cli.Options
				sf plugin.Surface
			}{
				{cli.Options{Width: 120}, plugin.SurfaceCLI}, {cli.Options{Width: 100}, plugin.SurfaceCLI},
				{cli.Options{Width: 80}, plugin.SurfaceCLI}, {cli.Options{Width: 80, ASCII: true}, plugin.SurfaceCLI},
				{cli.Options{Width: 76, KeepGrid: true, Cursor: true}, plugin.SurfaceTUI},
				{cli.Options{Width: 60, KeepGrid: true, Cursor: true}, plugin.SurfaceTUI},
			}
			alone := make([]string, len(hosts))
			for i, h := range hosts {
				alone[i] = draw(h.o, h.sf, 1)[0]
			}
			parkFrom(t, tc.capID, "write", tc.beside, "")
			said := 0
			for i, h := range hosts {
				beside := draw(h.o, h.sf, 2)
				for _, part := range tc.tells {
					if !strings.Contains(alone[i], part) {
						continue
					}
					said++
					for _, row := range beside {
						if !strings.Contains(row, part) {
							t.Errorf("at %d the row alone says %q, and one of two waiting does not:\n%s\n%s", h.o.Width, part, alone[i], row)
						}
					}
				}
			}
			if said < len(tc.tells) {
				t.Errorf("the row alone hardly says %q, so this proves nothing:\n%s", tc.tells, strings.Join(alone, "\n"))
			}
		})
	}
}

// What a call would do is a sentence read from its first word, and that a key is
// purged, with no way back, is in the first two. Two purges waiting are both told
// as purges: their records are beside them, and are what tells them apart.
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
		if _, out := drawnQueue(t, pendingTable(h.sf, reqs, nil, true), h.o); strings.Count(out, "would purge") != 2 {
			t.Errorf("in %s the queue does not say of both that they purge:\n%s", name, out)
		}
	}
}
