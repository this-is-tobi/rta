package agent

import (
	"slices"
	"strconv"
	"time"

	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The sections of the overview's page whose rows the TUI answers keys on, which
// the overview's actions name.
const (
	waitingSection    = "waiting"
	needsGrantSection = "needs-grant"
)

// neededGrant is one grant that refusals of the last hour ask for: what a grant that
// answers them names.
type neededGrant struct {
	capID, record, agent, profile string
}

// mostNeeded is how many of them the page lists. The agent decides how many
// records its calls name, and the page goes on after this list.
const mostNeeded = 20

// grantsNeeded is what the refusals ask for, the newest asked first, each grant
// once and with the last call that lacked it. A call naming several
// records wants a grant on each, less the ones a standing grant covers.
//
// unlisted is how many are not among them because the record cannot be handed on:
// the entry was too long to keep it (agentlog.Entry.RecordsOmitted), or it is too
// long for a cell to hold as a value. A row for one would name no record, and the
// grant a row naming none asks for covers every record there is.
func grantsNeeded(refused []agentlog.Entry, standing []grant.Grant, now time.Time) (needed []neededGrant, asked []agentlog.Entry, unlisted int) {
	for _, e := range slices.Backward(refused) {
		if e.RecordsOmitted() {
			unlisted++
			continue
		}
		records := e.Records
		if len(records) == 0 {
			records = []string{""}
		}
		for _, record := range records {
			if recordCovered(e, record, standing, now) {
				continue
			}
			if record != "" && !view.ValueOK(view.KindName, record) {
				unlisted++
				continue
			}
			g := neededGrant{capID: e.Cap, record: record, agent: e.Agent, profile: e.Profile}
			if !slices.Contains(needed, g) {
				needed, asked = append(needed, g), append(asked, e)
			}
		}
	}
	return needed, asked, unlisted
}

// neededTable is grantsNeeded as a list, the counterpart of the queue for the
// calls that were refused rather than parked. `a` on a row issues the grant of the call
// it numbers, on the row's record alone (grant.allow's `from`): the number, because a
// call is held there to what its cells do not say, such as whether its record is whole
// and whether the record it is in verifies.
//
// The record, the agent and the profile are names (view.KindName), so that what a
// row hands on is the one the call named and what it draws is that name with
// nothing hidden in it: an agent writes the first and chooses the last. A dash is
// a call that named none, and for the agent a server started without a name —
// never the name its client gives itself, which nothing checks and no grant is
// issued to. The record is never cut to its column, for the queue's reason.
func neededTable(sf plugin.Surface, refused []agentlog.Entry, standing []grant.Grant, now time.Time, screen bool) view.Table {
	needed, asked, unlisted := grantsNeeded(refused, standing, now)
	profiled := slices.ContainsFunc(needed, func(g neededGrant) bool { return g.profile != "" })
	t := view.Table{
		Columns: []view.Column{
			{Name: "Capability", Role: view.RoleTitle},
			{Name: "Record", Kind: view.KindName, Whole: true},
			{Name: "Agent", Kind: view.KindName, Whole: true},
			{Name: "Call", Kind: view.KindNumber, Role: view.RoleID, Priority: 2},
			{Name: "Last Asked", Kind: view.KindTimestamp, Priority: 1},
		},
		Total: len(needed),
		Empty: "no refusal of the last hour is still waiting on a grant",
	}
	if profiled {
		t.Columns = slices.Insert(t.Columns, 3, view.Column{Name: "Profile", Kind: view.KindName})
	}
	for i, g := range needed[:min(len(needed), mostNeeded)] {
		record := nameCell(g.record)
		if g.record != "" {
			record.Text = grant.ShownRecord(g.record, "")
			if screen {
				record.Text = clipRecord(record.Text)
			}
		}
		row := []view.Cell{view.Plain(g.capID), record, nameCell(g.agent),
			view.Plain(strconv.FormatInt(asked[i].Seq, 10)), view.Time(format.Ago(asked[i].At), asked[i].At)}
		if profiled {
			row = slices.Insert(row, 3, nameCell(g.profile))
		}
		t.Add(row...)
	}
	if unlisted > 0 {
		t.Warnings = append(t.Warnings, view.Error{Code: "agent.overview.unlisted", Advisory: true,
			Message: format.CountOf(unlisted, "more call") + " named a record too long to list here; " +
				sf.CapabilityWith("agent.log", "refused") + " has them"})
	}
	return t
}

// allowsBelow is where the page has the refusals it counts, and what issues the grant one of
// them lacked: the list a few lines further down, and the key its rows answer or, where nothing
// answers a key, the call that takes the number each of them has.
func allowsBelow(sf plugin.Surface) string {
	if sf == plugin.SurfaceTUI {
		return "below, a allows one"
	}
	return "below, `" + sf.Call("grant.allow", plugin.Arg{Name: "from", Value: plugin.Placeholder("call")}) + "` allows one"
}

// nameCell is a name as a cell, and an empty one for none, which would be drawn as a pair
// of quotation marks.
func nameCell(name string) view.Cell {
	if name == "" {
		return view.Plain("")
	}
	return view.Name(name)
}
