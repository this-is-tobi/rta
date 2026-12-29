package agent

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// overviewPage is agent.overview's own page as the TUI opens it.
func overviewPage(t *testing.T) []view.Section {
	t.Helper()
	page, ok := overviewOn(t, plugin.SurfaceTUI, map[string]any{"detail": true}).(view.Sections)
	if !ok {
		t.Fatal("the overview's detail is not a page of sections")
	}
	return page.Items
}

// neededGrants is the page's list of the grants the refusals ask for.
func neededGrants(t *testing.T) view.Table {
	t.Helper()
	for _, s := range overviewPage(t) {
		if s.ID == needsGrantSection {
			tbl, ok := s.View.(view.Table)
			if !ok {
				t.Fatalf("%s holds a %s, want the list", needsGrantSection, view.TypeOf(s.View))
			}
			return tbl
		}
	}
	t.Fatalf("the page has no section %q", needsGrantSection)
	return view.Table{}
}

func headings(tbl view.Table) []string {
	out := make([]string, len(tbl.Columns))
	for i, c := range tbl.Columns {
		out[i] = c.Name
	}
	return out
}

// What asks something of a person comes before what only informs: the calls that
// wait, on a clock, then the refusals only a grant would answer. The queue was the
// last section of the page, under the record's path and size.
func TestThePageOpensOnWhatAsksForAnAnswer(t *testing.T) {
	isolate(t)
	var ids, titles []string
	for _, s := range overviewPage(t) {
		ids, titles = append(ids, s.ID), append(titles, s.Title)
	}
	if want := []string{"activity", waitingSection, needsGrantSection, "connected", "record"}; !slices.Equal(ids, want) {
		t.Errorf("the page's sections are %q, want %q", ids, want)
	}
	if want := []string{"Activity", "Waiting on you", "Needs your grant", "Connected now", "The record"}; !slices.Equal(titles, want) {
		t.Errorf("the page's titles are %q, want %q", titles, want)
	}
}

// One row for each grant that would answer a refusal, the newest asked first and numbered
// by the last call that lacked it: a call refused twice wants one grant, a call naming two
// records wants one on each, and a record a standing grant covers wants none.
func TestARowForEachGrantTheRefusalsAskFor(t *testing.T) {
	isolate(t)
	now := time.Now()
	if verr := grant.Issue(grant.Grant{Target: "kv.rename", Agent: "claude", Scope: "app/db",
		Issued: now, Expires: now.Add(time.Hour)}, true); verr != nil {
		t.Fatal(verr)
	}
	onProd := refusedForAGrant("kv.get", "wifi")
	onProd.Profile, onProd.Agent = "prod", "copilot"
	appendAll(t,
		refusedForAGrant("note.rm", "2"),
		refusedForAGrant("kv.rename", "app/db", "app/db-old"),
		onProd,
		refusedForAGrant("note.rm", "2"),
	)
	tbl := neededGrants(t)
	if want := []string{"Capability", "Record", "Agent", "Profile", "Call", "Last Asked"}; !slices.Equal(headings(tbl), want) {
		t.Fatalf("columns %q, want %q", headings(tbl), want)
	}
	// How long ago is left to the clock: a busy machine takes a second to get here.
	want := [][]string{
		{"note.rm", "2", "claude", "", "4"},
		{"kv.get", "wifi", "copilot", "prod", "3"},
		{"kv.rename", "app/db-old", "claude", "", "2"},
	}
	asked := func(row, want []string) bool {
		last := len(row) - 1
		return slices.Equal(row[:last], want) && (row[last] == "just now" || strings.HasSuffix(row[last], " ago"))
	}
	if !slices.EqualFunc(tbl.Rows, want, asked) {
		t.Errorf("rows\n%q\nwant\n%q", tbl.Rows, want)
	}
	if tbl.Total != len(want) {
		t.Errorf("total %d, want %d", tbl.Total, len(want))
	}
}

// "`agent.log` with the refused box lists them" stood on the page over a list of them, ten lines
// further down, whose key issues the grant. The line says where they are and what acts there,
// and sends one to the record only from where they are not listed.
func TestTheLineOfTheRefusalsPointsAtTheListUnderIt(t *testing.T) {
	const (
		refusal   = "warn — 1 refused: note.rm 2; "
		inThePage = refusal + "below, a allows one"
		atAShell  = refusal + "below, `rta grant allow --from <call>` allows one"
		inTheLog  = refusal + "`rta agent log --refused` lists them"
	)
	line := func(t *testing.T, sf plugin.Surface, detail bool) string {
		t.Helper()
		v, key := overviewOn(t, sf, map[string]any{"detail": detail}), "needs your grant"
		if page, ok := v.(view.Sections); ok {
			v = page.Items[0].View
		} else if sf == plugin.SurfaceTUI {
			key = tileKeys[key]
		}
		return overviewPair(t, v, key)
	}
	isolate(t)
	appendAll(t, refusedForAGrant("note.rm", "2"))
	for _, c := range []struct {
		sf     plugin.Surface
		detail bool
		want   string
	}{
		{plugin.SurfaceTUI, true, inThePage},
		{plugin.SurfaceTUI, false, "warn — 1 refused"},
		{plugin.SurfaceCLI, true, atAShell},
		{plugin.SurfaceCLI, false, inTheLog},
	} {
		if got := line(t, c.sf, c.detail); got != c.want {
			t.Errorf("on %v with detail %v it says %q, want %q", c.sf, c.detail, got, c.want)
		}
	}
	// A record too long for a row is not below: the section says how many, and has nothing for
	// the key to act on.
	isolate(t)
	appendAll(t, refusedForAGrant("note.rm", strings.Repeat("r", 5000)))
	if tbl := neededGrants(t); len(tbl.Rows) != 0 {
		t.Fatalf("the list has %d rows", len(tbl.Rows))
	}
	if got := line(t, plugin.SurfaceTUI, true); !strings.HasSuffix(got, "`agent.log` with the refused box lists them") {
		t.Errorf("with none of them below it says %q", got)
	}
}

// The profile has a column where a call named one, and with none the four cells
// that every row fills.
func TestThePageNamesAProfileOnlyWhereACallDid(t *testing.T) {
	isolate(t)
	appendAll(t, refusedForAGrant("note.rm", "2"))
	if got, want := headings(neededGrants(t)), []string{"Capability", "Record", "Agent", "Call", "Last Asked"}; !slices.Equal(got, want) {
		t.Errorf("columns %q, want %q", got, want)
	}
}

// Nothing left to answer is a sentence, and still a table for what parses the page.
func TestWithNoRefusalLeftTheSectionSaysSo(t *testing.T) {
	isolate(t)
	appendAll(t, refusedForAGrant("note.rm", "2"),
		agentlog.Entry{Cap: "note.rm", Agent: "claude", Records: []string{"2"}, Outcome: agentlog.Ran, Auth: agentlog.Live})
	tbl := neededGrants(t)
	if len(tbl.Rows) != 0 || !strings.Contains(tbl.Empty, "last hour") {
		t.Errorf("%d rows and %q, want none and a sentence", len(tbl.Rows), tbl.Empty)
	}
}

// The record is the agent's to write and is what a grant would be issued on, so it
// is drawn as the queue draws one, every character that would not show named, and
// the row hands on the record itself and never its drawing.
func TestAnAgentsWordsAreDrawnAndHandedOnApart(t *testing.T) {
	isolate(t)
	hidden := "prod/db" + string(rune(0x200b))
	long := "https://example.com/" + strings.Repeat("a", 400) + "/end"
	odd := refusedForAGrant("kv.get", hidden)
	odd.Profile = "prod" + string(rune(0x202e))
	appendAll(t, odd, refusedForAGrant("http.get", long), refusedForAGrant("kv.get", "—"), refusedForAGrant("kv.get", "prod/"))
	tbl := neededGrants(t)
	record, profile := slices.Index(headings(tbl), "Record"), slices.Index(headings(tbl), "Profile")
	want := []struct{ drawn, held string }{
		{"prod/", "prod/"},
		{`"—"`, "—"},
		{clipRecord(long), long},
		{`"prod/db\u200b"`, hidden},
	}
	if len(tbl.Rows) != len(want) {
		t.Fatalf("%d rows, want %d: %q", len(tbl.Rows), len(want), tbl.Rows)
	}
	for i, w := range want {
		if got := tbl.Rows[i][record]; got != w.drawn {
			t.Errorf("row %d draws the record as %q, want %q", i, got, w.drawn)
		}
		if got := tbl.Value(i, record); got != w.held {
			t.Errorf("row %d hands on %q, want the record itself %q", i, got, w.held)
		}
	}
	if got := tbl.Rows[3][profile]; got != `"prod\u202e"` {
		t.Errorf("the profile is drawn %q, want its hidden character named", got)
	}
	if !tbl.Columns[record].Whole {
		t.Error("the record can be cut to its column, and it is what the grant is issued on")
	}
	for _, c := range tbl.Columns {
		if c.Kind == view.KindStatus {
			t.Errorf("%s is graded by its words, and an agent writes some of them", c.Name)
		}
	}
}

// A server given no name has none here: what its client calls itself is nobody's to
// issue a grant to, and nothing else on the page is.
func TestAServerWithNoNameHasNoneAndNotWhatItsClientSays(t *testing.T) {
	isolate(t)
	unnamed := refusedForAGrant("note.rm", "2")
	unnamed.Agent, unnamed.Client = "", "claude-ai 0.1.0"
	appendAll(t, unnamed)
	tbl := neededGrants(t)
	agent := slices.Index(headings(tbl), "Agent")
	if got := tbl.Rows[0][agent]; got != "" || tbl.Value(0, agent) != "" {
		t.Errorf("the agent is %q valued %q, want an empty cell that hands on nothing", got, tbl.Value(0, agent))
	}
}

// A record too long for the file is not in it, and one too long for a cell cannot
// be handed on. A row for either would open a grant naming no record, which covers
// every one, so the list leaves them out and says how many it did.
func TestARefusalWhoseRecordCannotBeHandedOnIsCountedAndNotListed(t *testing.T) {
	isolate(t)
	appendAll(t,
		refusedForAGrant("note.rm", "2"),
		refusedForAGrant("http.get", "https://example.com/"+strings.Repeat("a", 20<<10)),
		refusedForAGrant("http.get", "https://example.com/"+strings.Repeat("b", 6<<10)),
	)
	tbl := neededGrants(t)
	if len(tbl.Rows) != 1 || tbl.Rows[0][0] != "note.rm" {
		t.Fatalf("rows %.80q, want the one whose record can be handed on", tbl.Rows)
	}
	if len(tbl.Warnings) != 1 || !tbl.Warnings[0].Advisory || !strings.HasPrefix(tbl.Warnings[0].Message, "2 more ") {
		t.Errorf("warnings %+v, want the two left out counted", tbl.Warnings)
	}
}

// How many calls an hour holds is the agent's to decide, and the sections under
// this one are read too: the newest few are listed, and how many there are is said.
func TestTheListOfNeededGrantsIsBounded(t *testing.T) {
	isolate(t)
	for i := range mostNeeded + 5 {
		appendAll(t, refusedForAGrant("note.rm", fmt.Sprint(i)))
	}
	tbl := neededGrants(t)
	if len(tbl.Rows) != mostNeeded || tbl.Total != mostNeeded+5 {
		t.Fatalf("%d rows of %d, want the newest %d of %d", len(tbl.Rows), tbl.Total, mostNeeded, mostNeeded+5)
	}
	if got := tbl.Rows[0][1]; got != fmt.Sprint(mostNeeded+4) {
		t.Errorf("the first row is record %s, want the newest asked", got)
	}
}

// The waiting rows answer the keys the queue's rows answer, declared alike, so that
// the two cannot come to mean two things: showing and denying run at once, and
// approving does not. A grant from the list beside them never runs at once either.
func TestThePagesRowsAnswerAsTheQueuesDo(t *testing.T) {
	queue, page := map[string]plugin.Action{}, map[string]plugin.Action{}
	for _, a := range capability(t, "agent.pending").Actions {
		queue[a.Key] = a
	}
	var allow *plugin.Action
	for _, a := range capability(t, "agent.overview").Actions {
		switch a.Section {
		case waitingSection:
			page[a.Key] = a
		case needsGrantSection:
			allow = &a
		}
	}
	for _, key := range []string{"enter", "a", "d"} {
		got, want := page[key], queue[key]
		got.Section = ""
		if got.Target != want.Target || got.Label != want.Label || got.Bare != want.Bare || got.Source != want.Source {
			t.Errorf("%s on a waiting row is %+v, want what the queue has: %+v", key, got, want)
		}
	}
	if len(page) != 3 {
		t.Errorf("the waiting rows bind %d keys, want the queue's enter, a and d", len(page))
	}
	if allow == nil || allow.Key != "a" || allow.Target != "grant.allow" || allow.Bare || allow.Source != plugin.ActionRow ||
		allow.Seed["from"] != "call" || allow.Seed["scope"] != "record" {
		t.Errorf("a on a needed grant is %+v, want the grant of the call it numbers, on its record", allow)
	}
}
