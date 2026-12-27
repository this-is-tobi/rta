package agent

import (
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/activity"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/usage"
	"github.com/this-is-tobi/rta/pkg/view"
)

// roundPrices prices demo-model at figures a test can add up by hand.
func roundPrices() usage.Prices {
	at := func(v float64) *float64 { return &v }
	return usage.NewPrices(map[string]config.Price{"demo-model": {
		Input: at(10), CacheWrite: at(12.5), CacheWrite1h: at(20), CacheRead: at(1), Output: at(50),
	}})
}

// twentyAndEighty is a hundred dollars of calls: twenty the session made itself with short
// prompts, and eighty an agent of its made with long ones.
func twentyAndEighty() []usage.Row {
	hour := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
	return []usage.Row{
		{Hour: hour, Key: usage.Key{CLI: "claude", Model: "demo-model", Session: "s1", Caller: usage.CallerSession, Prompt: usage.PromptTo100K},
			Counts: usage.Counts{Calls: 10, Input: 1_000_000, Output: 200_000}},
		{Hour: hour, Key: usage.Key{CLI: "claude", Model: "demo-model", Session: "s1", Caller: usage.CallerSubagent, Prompt: usage.PromptTo500K},
			Counts: usage.Counts{Calls: 30, Read: 30_000_000, Write5m: 1_600_000, Write1h: 500_000, Output: 400_000}},
	}
}

// splitRows is the section's rows as they are read, and its title, "" for no section.
func splitRows(prices usage.Prices, rows []usage.Row, detail bool) ([][]string, string) {
	s, ok := splitSection(spendFigures{prices: prices}, rows, detail)
	if !ok {
		return nil, ""
	}
	return s.View.(view.Table).Rows, s.Title
}

// The cost is cut three ways, each of which adds up to all of it: who made the calls, how
// large their prompts were, and what kind of token they were for. The parts of a cut are in
// an order of their own and not by cost, so that a part stays in its place from one look at
// the page to the next.
func TestTheCostIsCutByCallerPromptAndKindOfToken(t *testing.T) {
	got, title := splitRows(roundPrices(), twentyAndEighty(), false)
	want := [][]string{
		{"caller", "the session itself", "10", "1.2M", "$20.00", "20%"},
		{"caller", "subagents", "30", "33M", "$80.00", "80%"},
		{"prompt", "up to 100K tokens", "10", "1.2M", "$20.00", "20%"},
		{"prompt", "200K to 500K tokens", "30", "33M", "$80.00", "80%"},
		{"tokens", "input", "—", "1M", "$10.00", "10%"},
		{"tokens", "cache write", "—", "2.1M", "$30.00", "30%"},
		{"tokens", "cache read", "—", "30M", "$30.00", "30%"},
		{"tokens", "output", "—", "600K", "$30.00", "30%"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("rows:\n got %q\nwant %q", got, want)
	}
	if want := "What it went on — by caller, size of prompt and kind of token"; title != want {
		t.Errorf("title %q, want %q", title, want)
	}
}

// inProjects is a call for each of dollars, each in a project of its own: a costs the first
// of them, b the second.
func inProjects(dollars ...int64) []usage.Row {
	var rows []usage.Row
	for i, d := range dollars {
		r := twentyAndEighty()[0]
		r.Project, r.Counts = "/work/"+string(rune('a'+i)), usage.Counts{Calls: 1, Input: d * 100_000}
		rows = append(rows, r)
	}
	return rows
}

// ofCut is the part, the cost and the share of each row that cuts by by.
func ofCut(rows [][]string, by string) []string {
	var out []string
	for _, r := range rows {
		if r[0] == by {
			out = append(out, r[1]+" "+r[4]+" "+r[5])
		}
	}
	return out
}

// Which project the cost went to stands first, since it is what --project takes. The names are
// not known beforehand as the other cuts' parts are, so these go by cost, and what the first five
// leave is one row: a sixth is shown and not said to be "1 other".
func TestTheCostIsCutByProject(t *testing.T) {
	elsewhere := inProjects(10, 30)
	elsewhere[0].Project = "/other/b"
	unnamed := inProjects(10, 20, 70)
	unnamed[2].Project = ""
	for name, c := range map[string]struct {
		rows   []usage.Row
		detail bool
		want   []string
	}{
		"dearest first":           {inProjects(20, 80), false, []string{"b $80.00 80%", "a $20.00 20%"}},
		"as dear, by name":        {inProjects(50, 50), false, []string{"a $50.00 50%", "b $50.00 50%"}},
		"six":                     {inProjects(30, 25, 20, 15, 6, 4), false, []string{"a $30.00 30%", "b $25.00 25%", "c $20.00 20%", "d $15.00 15%", "e $6.00 6%", "f $4.00 4%"}},
		"seven":                   {inProjects(30, 25, 20, 10, 8, 4, 3), false, []string{"a $30.00 30%", "b $25.00 25%", "c $20.00 20%", "d $10.00 10%", "e $8.00 8%", "2 others $7.00 7%"}},
		"seven, in detail":        {inProjects(30, 25, 20, 10, 8, 4, 3), true, []string{"a $30.00 30%", "b $25.00 25%", "c $20.00 20%", "d $10.00 10%", "e $8.00 8%", "2 others $7.00 7%"}},
		"one":                     {inProjects(100), false, nil},
		"two of one name are one": {elsewhere, false, nil},
		"some in none":            {unnamed, false, []string{"b $20.00 20%", "a $10.00 10%", "not recorded $70.00 70%"}},
	} {
		t.Run(name, func(t *testing.T) {
			got, title := splitRows(roundPrices(), c.rows, c.detail)
			if cut := ofCut(got, "project"); !slices.Equal(cut, c.want) {
				t.Errorf("by project:\n got %q\nwant %q", cut, c.want)
			}
			if len(c.want) > 0 && got[0][0] != "project" {
				t.Errorf("the first cut is by %s", got[0][0])
			}
			if says := strings.HasPrefix(title, "What it went on — by project, caller, "); says != (len(c.want) > 0) {
				t.Errorf("the title is %q", title)
			}
		})
	}
}

// A program reads the figures and not their drawing.
func TestTheCutsCarryTheirFigures(t *testing.T) {
	s, ok := splitSection(spendFigures{prices: roundPrices()}, twentyAndEighty(), false)
	if !ok {
		t.Fatal("no section")
	}
	tbl := s.View.(view.Table)
	at := func(col string) int {
		return slices.IndexFunc(tbl.Columns, func(c view.Column) bool { return c.Name == col })
	}
	for col, want := range map[string]string{"Calls": "30", "Tokens": "32500000", "Cost": "80", "Share": "80"} {
		if got := fmt.Sprint(tbl.Values[1][at(col)]); got != want {
			t.Errorf("%s of the subagents is %v, want %v", col, got, want)
		}
	}
	if kind := tbl.Columns[at("Share")].Kind; kind != view.KindPercent {
		t.Errorf("the share is a column of kind %q: nothing is filling up, so it takes no grade", kind)
	}
}

// What a CLI does not say of its calls is said to be missing, last in its cut, and never
// counted as something else's: Antigravity hands over a cost and no more.
func TestACostNobodySplitIsSaidToBeMissing(t *testing.T) {
	own := usage.Row{Hour: time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC), Key: usage.Key{CLI: "antigravity", Model: "gemini-none"},
		Counts: usage.Counts{Calls: 2, Input: 100, OwnUSD: 25}}
	got, _ := splitRows(roundPrices(), append(twentyAndEighty(), own), false)
	for _, by := range []string{"caller", "prompt", "tokens"} {
		var last []string
		for _, r := range got {
			if r[0] == by {
				last = r
			}
		}
		if last == nil || last[1] != "not recorded" || last[4] != "$25.00" || last[5] != "20%" {
			t.Errorf("the last part by %s is %q, want $25.00 not recorded, 20%% of it all", by, last)
		}
	}
	later := twentyAndEighty()
	later[1].Caller = "a word of a later rta's"
	if got, _ := splitRows(roundPrices(), later, false); !slices.Equal(got[1], []string{"caller", "not recorded", "30", "33M", "$80.00", "80%"}) {
		t.Errorf("a caller this rta has no word for is %q, want it not recorded", got[1])
	}
	if got, _ := splitRows(roundPrices(), []usage.Row{own}, false); got != nil {
		t.Errorf("a cost nothing is known of is cut as %q, want no section", got)
	}
}

// A cut nothing is known for is left out, and the others stay: calls counted before rta
// kept who made them still say what kind of token they were for.
func TestACutNothingIsKnownForIsLeftOut(t *testing.T) {
	rows := twentyAndEighty()
	for i := range rows {
		rows[i].Caller, rows[i].Prompt = "", ""
	}
	got, _ := splitRows(roundPrices(), rows, false)
	for _, r := range got {
		if r[0] != "tokens" {
			t.Errorf("a row %q, want only the kinds of token", r)
		}
	}
	if len(got) != 4 {
		t.Errorf("%d rows %q, want the four kinds", len(got), got)
	}
}

// The parts add up to the total Spend says over its table, so a model it shows "—" for is in
// neither, and the title says which one is missing.
func TestTheCutsLeaveOutWhatTheTotalLeavesOut(t *testing.T) {
	rows := twentyAndEighty()
	unknown := rows[1]
	unknown.Model = "claude-unreleased-9"
	got, title := splitRows(roundPrices(), append(rows, unknown), false)
	if want, _ := splitRows(roundPrices(), rows, false); !reflect.DeepEqual(got, want) {
		t.Errorf("with a model that has no price:\n got %q\nwant %q", got, want)
	}
	if want := ", without claude-unreleased-9, which has no price"; !strings.HasSuffix(title, want) {
		t.Errorf("title %q, want it to end %q", title, want)
	}
	if got, _ := splitRows(roundPrices(), []usage.Row{unknown}, false); got != nil {
		t.Errorf("calls with no price are cut as %q, want no section", got)
	}
	free := usage.NewPrices(map[string]config.Price{"demo-model": {Input: new(float64), Output: new(float64)}})
	if got, _ := splitRows(free, twentyAndEighty(), false); got != nil {
		t.Errorf("a cost of nothing is cut as %q, want no section", got)
	}
}

// A search is paid for on top of the tokens, and a share too small to round to one percent is
// not shown as none.
func TestASearchIsAKindOfItsOwn(t *testing.T) {
	row := usage.Row{Hour: time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC), Key: usage.Key{CLI: "claude", Model: "claude-opus-5-5"},
		Counts: usage.Counts{Calls: 1, Output: 1_000_000, Searches: 1}}
	got, _ := splitRows(usage.NewPrices(nil), []usage.Row{row}, false)
	if len(got) != 2 || !slices.Equal(got[1], []string{"tokens", "web searches", "—", "—", "$0.01", "<1%"}) {
		t.Errorf("rows %q, want the output and then the search", got)
	}
}

// Spend stays a row for each CLI and model: who made the calls and how large their prompts
// were are the next section's.
func TestSpendIsNotSplitByCallerOrPrompt(t *testing.T) {
	for _, detail := range []bool{false, true} {
		sec := spendSection(spendFigures{tally: usage.New(), prices: roundPrices()}, twentyAndEighty(), time.Time{}, detail, time.Now())
		if rows := sec.View.(view.Table).Rows; len(rows) != 1 {
			t.Errorf("detail %v: %d rows %q, want one", detail, len(rows), rows)
		}
	}
}

// One session's page cuts its own cost the same way, from what the CLI wrote: that is where
// a person who saw it cost more than the others looks for why.
func TestASessionsPageSaysWhatItsCostWentOn(t *testing.T) {
	isolate(t)
	home, at := os.Getenv("HOME"), recent()
	recordActivity(t, hookEvent(at, "claude", "s1", activity.EventSessionStart, nil))
	claudeReplyIn(t, home, "s1", at, "a", "claude-opus-5-5", map[string]any{"input_tokens": 1000, "cache_read_input_tokens": 149_000, "output_tokens": 50})
	claudeReplyIn(t, home, "s2", at, "b", "claude-opus-5-5", map[string]any{"input_tokens": 1000, "output_tokens": 50})
	tbl, ok := showSections(t, map[string]any{"session": "s1"})["split"].(view.Table)
	if !ok {
		t.Fatal("no split of the session's cost")
	}
	if row := rowWith(t, tbl, "By", "prompt"); row["Part"] != "100K to 200K tokens" || row["Share"] != "100%" || row["Calls"] != "1" {
		t.Errorf("by prompt %v, want the session's one call and nobody else's", row)
	}
}
