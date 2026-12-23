package agent

import (
	"slices"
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

// neededGrant is one grant that refusals of the last hour ask for: what
// `grant.allow` would be given to answer them.
type neededGrant struct {
	capID, record, agent, profile string
}

// mostNeeded is how many of them the page lists. The agent decides how many
// records its calls name, and the page goes on after this list.
const mostNeeded = 20

// grantsNeeded is what the refusals ask for, the newest asked first, each grant
// once and with the time of the last call that lacked it. A call naming several
// records wants a grant on each, less the ones a standing grant covers.
//
// unlisted is how many are not among them because the record cannot be handed on:
// the entry was too long to keep it (agentlog.Entry.RecordsOmitted), or it is too
// long for a cell to hold as a value. A row for one would name no record, and the
// grant a row naming none asks for covers every record there is.
func grantsNeeded(refused []agentlog.Entry, standing []grant.Grant, now time.Time) (needed []neededGrant, asked []time.Time, unlisted int) {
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
				needed, asked = append(needed, g), append(asked, e.At)
			}
		}
	}
	return needed, asked, unlisted
}

// neededTable is grantsNeeded as a list, the counterpart of the queue for the
// calls that were refused rather than parked: each row is what `a` fills
// `grant.allow` from.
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
			{Name: "Last Asked", Kind: view.KindTimestamp, Priority: 1},
		},
		Total: len(needed),
		Empty: "no refusal of the last hour is still waiting on a grant",
	}
	if profiled {
		t.Columns = slices.Insert(t.Columns, 3, view.Column{Name: "Profile", Kind: view.KindName})
	}
	for i, g := range needed[:min(len(needed), mostNeeded)] {
		record := namedOrDash(g.record)
		if g.record != "" {
			record.Text = grant.ShownRecord(g.record, dashed(""))
			if screen {
				record.Text = clipRecord(record.Text)
			}
		}
		row := []view.Cell{view.Plain(g.capID), record, namedOrDash(g.agent), view.Time(format.Ago(asked[i]), asked[i])}
		if profiled {
			row = slices.Insert(row, 3, namedOrDash(g.profile))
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

// namedOrDash is a name as a cell, or a dash that hands on nothing.
func namedOrDash(name string) view.Cell {
	if name == "" {
		return view.Plain(dashed(""))
	}
	return view.Name(name)
}
