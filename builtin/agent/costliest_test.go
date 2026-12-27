package agent

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/activity"
	"github.com/this-is-tobi/rta/internal/usage"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// noon is when the calls below were made, and evening when the page is read.
var (
	noon    = time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	evening = noon.Add(7*time.Hour + 20*time.Minute)
)

// ofSession is one call of session, at noon and some hours, that costs dollars.
func ofSession(session, project string, hours int, dollars int64) usage.Row {
	r := twentyAndEighty()[0]
	r.Hour, r.Session, r.Project = noon.Add(time.Duration(hours)*time.Hour), session, "/work/"+project
	r.Counts = usage.Counts{Calls: 1, Input: dollars * 100_000}
	return r
}

func costliestTable(t *testing.T, rows []usage.Row, detail bool) (view.Table, string) {
	t.Helper()
	s, ok := costliest(spendFigures{prices: roundPrices()}, rows, evening, detail)
	if !ok {
		return view.Table{}, ""
	}
	if s.ID != costliestSection {
		t.Errorf("the section is %q", s.ID)
	}
	return s.View.(view.Table), s.Title
}

// A few sessions are most of what a week costs, and Spend says which models and not which of
// them. A session is all its calls, in the project most of its cost went to.
func TestThePageNamesTheSessionsThatCostTheMost(t *testing.T) {
	got, title := costliestTable(t, []usage.Row{
		ofSession("aaaaaaaa-1", "shop", 0, 10),
		ofSession("bbbbbbbb-2", "shop", 1, 25), ofSession("bbbbbbbb-2", "site", 4, 45),
		ofSession("cccccccc-3", "tools", 7, 20),
	}, false)
	want := [][]string{
		{"bbbbbbbb", "Claude Code", "site", "2", "7M", "$70.00", "70%", "3h ago"},
		{"cccccccc", "Claude Code", "tools", "1", "2M", "$20.00", "20%", "this hour"},
		{"aaaaaaaa", "Claude Code", "shop", "1", "1M", "$10.00", "10%", "7h ago"},
	}
	if !reflect.DeepEqual(got.Rows, want) {
		t.Errorf("rows:\n got %q\nwant %q", got.Rows, want)
	}
	if got.Total != 3 || title != "Sessions that cost the most" {
		t.Errorf("%d sessions under %q", got.Total, title)
	}
	var names []string
	for _, c := range got.Columns {
		names = append(names, c.Name)
	}
	if want := []string{"Session", "CLI", "Project", "Calls", "Tokens", "Cost", "Share", "Last Call"}; !slices.Equal(names, want) {
		t.Errorf("columns %q, want %q", names, want)
	}
}

// Five are shown and how many there are is said, ten in detail and by their whole ids: two
// that start alike are told apart wherever they are shown.
func TestTheSessionsShownAreTheFirstOfThem(t *testing.T) {
	var rows []usage.Row
	for i := range 25 {
		rows = append(rows, ofSession(strings.Repeat(string(rune('a'+i)), 10), "shop", 0, int64(100-i)))
	}
	if got, _ := costliestTable(t, rows, false); len(got.Rows) != 5 || got.Total != 25 || got.Rows[0][0] != "aaaaaaaa" || got.Rows[4][0] != "eeeeeeee" {
		t.Errorf("%d of %d: %q", len(got.Rows), got.Total, got.Rows)
	}
	if got, _ := costliestTable(t, rows, true); len(got.Rows) != 10 || got.Total != 25 || got.Rows[0][0] != "aaaaaaaaaa" {
		t.Errorf("in detail %d of %d: %q", len(got.Rows), got.Total, got.Rows)
	}
	alike := []usage.Row{ofSession("aaaaaaaa-1", "shop", 0, 10), ofSession("aaaaaaaa-2", "shop", 0, 10)}
	if got, _ := costliestTable(t, alike, false); len(got.Rows) != 2 || got.Rows[0][0] != "aaaaaaaa-1" || got.Rows[1][0] != "aaaaaaaa-2" {
		t.Errorf("two that start alike: %q", got.Rows)
	}
}

// The shares are of what Spend adds up: a cost no session is known for is a part of it that no
// row has, and a model with no price is out of both.
func TestTheSharesOfTheSessionsAreOfTheWholeSpend(t *testing.T) {
	nobodys, unpriced := ofSession("", "shop", 0, 60), ofSession("dddddddd-4", "shop", 0, 500)
	unpriced.Model = "gemini-none"
	got, title := costliestTable(t, []usage.Row{ofSession("aaaaaaaa-1", "shop", 0, 40), nobodys, unpriced}, false)
	if len(got.Rows) != 1 || got.Total != 1 || got.Rows[0][0] != "aaaaaaaa" || got.Rows[0][6] != "40%" {
		t.Errorf("rows %q of %d, want the one session at 40%%", got.Rows, got.Total)
	}
	if !strings.HasSuffix(title, ", without gemini-none, which has no price") {
		t.Errorf("title %q", title)
	}
	if _, title := costliestTable(t, []usage.Row{nobodys}, false); title != "" {
		t.Errorf("a section %q with no session to name", title)
	}
}

// Enter on a row of the page opens that session, and nothing on the page's other tables.
func TestEnterOpensASessionThatCostTheMost(t *testing.T) {
	actions := capability(t, "agent.usage").Actions
	if len(actions) != 1 {
		t.Fatalf("actions %+v", actions)
	}
	if a := actions[0]; a.Key != "enter" || a.Target != "agent.session.show" || a.Source != plugin.ActionRow || !a.Bare || a.Section != costliestSection {
		t.Errorf("enter is %+v", a)
	}
	home, at := planHome(t), recent()
	claudeReplyIn(t, home, "0a1b2c3d-dear", at, "a", "claude-opus-5-5", map[string]any{"input_tokens": 90_000, "output_tokens": 50})
	claudeReplyIn(t, home, "4e5f6a7b-cheap", at, "b", "claude-opus-5-5", map[string]any{"input_tokens": 1000, "output_tokens": 50})
	tbl, ok := usagePageSections(t, nil)[costliestSection].(view.Table)
	if !ok || len(tbl.Rows) != 2 || tbl.Columns[0].Role != view.RoleID || tbl.Rows[0][0] != "0a1b2c3d" {
		t.Fatalf("the sessions are %+v", tbl)
	}

	// No hook reported it, so there is nothing to say of what it did, and what its CLI's own
	// history says of it is what the row was opened for.
	page := showSections(t, map[string]any{"session": tbl.Rows[0][0]})
	head, _ := page["session"].(view.Text)
	hour := at.Truncate(time.Hour)
	if want := "Claude Code in app · " + format.ClockAt(hour, time.Now()) + ", to the hour\n"; !strings.HasPrefix(head.Body, want) {
		t.Errorf("the head is %q, want it to start %q", head.Body, want)
	}
	if !strings.Contains(head.Body, "the hooks' record holds nothing of it") {
		t.Errorf("the head is %q", head.Body)
	}
	if models, ok := page["usage-models"].(view.Table); !ok || len(models.Rows) != 1 || models.Rows[0][1] != "90K" {
		t.Errorf("by model %+v, want the session's own call", page["usage-models"])
	}
	for _, id := range []string{"did", timelineSection} {
		if page[id] != nil {
			t.Errorf("section %s of a session nobody reported: %+v", id, page[id])
		}
	}
}

// A session is opened from the CLI's history only by a name that is one session's: another is
// refused as before, and one the hooks reported is shown with all they said of it.
func TestASessionIsReadFromTheHistoryOnlyWhenTheRecordHasNone(t *testing.T) {
	home, at := planHome(t), recent()
	for _, id := range []string{"0a1b2c3d-one", "0a1b2c3d-two", "4e5f6a7b-told", "7c8d", "7c8d-longer"} {
		claudeReplyIn(t, home, id, at, id, "claude-opus-5-5", map[string]any{"input_tokens": 1000, "output_tokens": 50})
	}
	recordActivity(t, hookEvent(at, "claude", "4e5f6a7b-told", activity.EventSessionStart, nil))

	for name, refused := range map[string]bool{"0a1b2c3d": true, "zzzz": true, "0a1b2c3d-one": false, "0a1b2c3d-t": false, "7c8d": false} {
		_, err := run(t, "agent.session.show", map[string]any{"session": name})
		if refused != (err != nil) || err != nil && codeOfErr(t, err) != codeSessionNotFound {
			t.Errorf("%s: %v", name, err)
		}
	}
	if page := showSections(t, map[string]any{"session": "4e5f6a7b"}); page["did"] == nil || page["usage"] == nil {
		t.Errorf("the session the hooks reported lacks a part: %+v", page)
	}
}

// A time alone is today's, so one that ends a session begun on another day says which day. The
// hours are its own, whatever else the history holds.
func TestASessionOfTheHistorySaysWhenItEnded(t *testing.T) {
	home, now := planHome(t), time.Now()
	last := recent()
	claudeReplyIn(t, home, "0a1b2c3d", last.AddDate(0, 0, -2), "a", "claude-opus-5-5", map[string]any{"input_tokens": 1000})
	claudeReplyIn(t, home, "0a1b2c3d", last, "b", "claude-opus-5-5", map[string]any{"input_tokens": 1000})
	claudeReplyIn(t, home, "4e5f6a7b", last.AddDate(0, 0, -4), "c", "claude-opus-5-5", map[string]any{"input_tokens": 1000})
	head := showSections(t, map[string]any{"session": "0a1b"})["session"].(view.Text).Body
	from, to := last.AddDate(0, 0, -2).Truncate(time.Hour), last.Truncate(time.Hour).Local()
	if want := " · " + format.ClockAt(from, now) + " to " + to.Format("Jan 2 15:04") + ", to the hour\n"; !strings.Contains(head, want) {
		t.Errorf("the head is %q, want %q in it", head, want)
	}
}
