package agent

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/activity"
	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/internal/usage"
	"github.com/this-is-tobi/rta/pkg/view"
)

// withCauses is the hundred dollars of twentyAndEighty with what each row's conversations
// started with: two sessions of 40K and 50K, and three agents of 18K each. The agents' calls
// wrote half a million tokens again after a pause.
func withCauses() []usage.Row {
	rows := twentyAndEighty()
	rows[0].Causes = usage.Causes{FirstSent: 90_000, First: 90_000, Starts: 2}
	rows[1].Causes = usage.Causes{Carried: 10_000_000, FirstSent: 40_000, First: 54_000, Starts: 3, Resent: 500_000}
	return rows
}

// What the conversations started with and what a pause had them send again are parts of the
// cost like any other, at what their tokens were charged, and what is left of it stands beside
// them: they come to all of it.
func TestTheCostIsCutByCause(t *testing.T) {
	got, title := splitRows(roundPrices(), withCauses(), false)
	got = slices.DeleteFunc(got, func(r []string) bool { return r[0] != "cause" })
	want := [][]string{
		{"cause", "first prompt of a session, 45K", "—", "90K", "$0.90", "1%"},
		{"cause", "first prompt of a subagent, 18K", "—", "10M", "$10.50", "11%"},
		{"cause", "sent again after a pause", "—", "500K", "$6.25", "6%"},
		{"cause", "everything else", "—", "23M", "$82.35", "82%"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("rows:\n got %q\nwant %q", got, want)
	}
	if want := "What it went on — by caller, size of prompt, kind of token and cause"; title != want {
		t.Errorf("title %q, want %q", title, want)
	}
}

// A cause nothing was spent on has no row, and calls nobody looked at for one are said not to
// be recorded: an older rta counted them, or their CLI does not say.
func TestACauseIsOnlySaidOfTheCallsItIsKnownFor(t *testing.T) {
	rows := withCauses()
	rows[0].Causes, rows[1].Causes.Resent, rows[1].Causes.Starts = usage.Causes{}, 0, 0
	got, _ := splitRows(roundPrices(), rows, false)
	want := []string{"first prompt of a subagent $10.50 11%", "everything else $69.50 70%", "not recorded $20.00 20%"}
	if got := ofCut(got, "cause"); !slices.Equal(got, want) {
		t.Errorf("by cause %q, want %q", got, want)
	}
	unsaid := withCauses()
	unsaid[1].Caller = ""
	if got, _ := splitRows(roundPrices(), unsaid, false); !slices.Contains(ofCut(got, "cause"), "not recorded $80.00 80%") {
		t.Errorf("by cause %q, want the calls of nobody knows whom not recorded", ofCut(got, "cause"))
	}
	none, title := splitRows(roundPrices(), twentyAndEighty(), false)
	if got := ofCut(none, "cause"); len(got) != 0 || strings.Contains(title, "cause") {
		t.Errorf("with no cause known, %q under %q, want none", got, title)
	}
	own := usage.Row{Hour: rows[0].Hour, Key: usage.Key{CLI: "antigravity", Model: "gemini-none", Caller: usage.CallerSession},
		Counts: usage.Counts{Calls: 2, Input: 100, OwnUSD: 25, Causes: usage.Causes{Carried: 50}}}
	got, _ = splitRows(roundPrices(), append(withCauses(), own), false)
	if got := ofCut(got, "cause"); got[len(got)-1] != "not recorded $25.00 20%" {
		t.Errorf("by cause %q, want a cost that is the CLI's own figure not recorded, last", got)
	}
}

// Each cause is read whole wherever the page is, with its cost and its share.
func TestTheCausesFitTheScreen(t *testing.T) {
	s, ok := splitSection(spendFigures{prices: roundPrices()}, withCauses(), false)
	if !ok {
		t.Fatal("no section")
	}
	for _, width := range []int{60, 100, 160} {
		var out strings.Builder
		if err := cli.Render(&out, view.Sections{Items: []view.Section{s}}, cli.Options{Format: cli.Pretty, NoColor: true, Width: width}); err != nil {
			t.Fatal(err)
		}
		for _, want := range [][]string{{"first prompt of a session, 45K", "$0.90", "1%"}, {"first prompt of a subagent, 18K", "$10.50", "11%"}, {"sent again after a pause", "$6.25", "6%"}} {
			if !slices.ContainsFunc(strings.Split(out.String(), "\n"), func(l string) bool {
				return !slices.ContainsFunc(want, func(w string) bool { return !strings.Contains(l, w) })
			}) {
				t.Errorf("at %d columns no line says %q:\n%s", width, want, out.String())
			}
		}
	}
}

// A session's page says it of that session, from what its transcript says of each call.
func TestASessionsPageSaysWhatItsCostIsCausedBy(t *testing.T) {
	isolate(t)
	home, at := os.Getenv("HOME"), recent().Add(-3*time.Hour)
	recordActivity(t, hookEvent(at, "claude", "s1", activity.EventSessionStart, nil))
	reply := func(session, id string, after time.Duration, read, wrote int) {
		appendJSONL(t, filepath.Join(home, ".claude", "projects", "-work-app", session+".jsonl"), map[string]any{
			"type": "assistant", "isSidechain": false, "sessionId": session, "cwd": projectIn(t, home, "app"), "timestamp": stamp(at.Add(after)), "requestId": "req_" + id,
			"message": map[string]any{"id": "msg_" + id, "model": "claude-opus-5-5", "content": []any{}, "usage": map[string]any{
				"cache_read_input_tokens": read, "cache_creation_input_tokens": wrote, "cache_creation": map[string]any{"ephemeral_5m_input_tokens": wrote}}},
		})
	}
	reply("s1", "a", 0, 0, 40_000)
	reply("s1", "b", time.Minute, 40_000, 60_000)
	reply("s1", "c", time.Hour, 0, 100_000)
	reply("s2", "d", 0, 0, 90_000)
	tbl, ok := showSections(t, map[string]any{"session": "s1"})["split"].(view.Table)
	if !ok {
		t.Fatal("no split of the session's cost")
	}
	tokens := map[string]string{}
	for _, r := range tbl.Rows {
		if r[0] == "cause" {
			tokens[r[1]] = r[3]
		}
	}
	want := map[string]string{"first prompt of a session, 40K": "80K", "sent again after a pause": "60K", "everything else": "100K"}
	if !reflect.DeepEqual(tokens, want) {
		t.Errorf("by cause %v, want %v", tokens, want)
	}
}
