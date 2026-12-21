package agent

import (
	"slices"
	"testing"

	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A call that handed the agent a stored value says so where the eye is, and a
// refusal of the same capability does not: the phrase is for what happened.
func TestACallThatRevealedAValueSaysSoInItsResult(t *testing.T) {
	ran := agentlog.Entry{Cap: "kv.get", Outcome: agentlog.Ran, Auth: agentlog.Standing, Revealed: true}
	if got, want := resultPhrase(ran), "revealed · by grant"; got != want {
		t.Errorf("a revealing call reads %q, want %q", got, want)
	}
	approved := ran
	approved.Auth = agentlog.Live
	if got, want := resultPhrase(approved), "revealed · you approved"; got != want {
		t.Errorf("a revealing call approved live reads %q, want %q", got, want)
	}
	plain := ran
	plain.Revealed = false
	if got := resultPhrase(plain); got != "ran · by grant" {
		t.Errorf("a call that revealed nothing reads %q", got)
	}
}

// On the record of what agents did, the rows that matter are the calls the
// boundary did not make and the ones that handed over a value: the result
// column grades them by its first word, a refusal and a reveal in the colour of
// what wants a look, a failure in the colour of what broke, and a call that ran
// in none, so that the exceptions stand out from it.
func TestTheLogsResultColumnGradesRefusalsAndReveals(t *testing.T) {
	var result logColumn
	for _, c := range logColumns(nil, true, false) {
		if c.Name == "result" {
			result = c
		}
	}
	if result.Kind != view.KindStatus {
		t.Fatalf("the result column is of kind %q, want a status the renderer grades", result.Kind)
	}
	for _, tc := range []struct {
		e    agentlog.Entry
		want theme.StatusKind
	}{
		{agentlog.Entry{Outcome: agentlog.Refused, Code: "core.grant.required"}, theme.StatusWarn},
		{agentlog.Entry{Outcome: agentlog.Refused, Code: "core.consent.expired"}, theme.StatusWarn},
		{agentlog.Entry{Outcome: agentlog.Refused}, theme.StatusWarn},
		{agentlog.Entry{Outcome: agentlog.Ran, Auth: agentlog.Standing, Revealed: true}, theme.StatusWarn},
		{agentlog.Entry{Outcome: agentlog.Failed, Code: "sys.host.read"}, theme.StatusBad},
		{agentlog.Entry{Outcome: agentlog.Ran}, theme.StatusNeutral},
		{agentlog.Entry{Outcome: agentlog.Ran, Auth: agentlog.Live}, theme.StatusNeutral},
	} {
		cell := result.cell(tc.e, "")
		if got := theme.ClassifyStatus(cell); got != tc.want {
			t.Errorf("%q is graded %v, want %v", cell, got, tc.want)
		}
	}
}

// The filter keeps what handed an agent a value and nothing else, and it keeps
// a scattered subset of the record, so the read is widened for it as for a
// refusal filter.
func TestTheRevealedFilterKeepsOnlyTheCallsThatRevealed(t *testing.T) {
	f := logFilter{revealed: true}
	if !f.picks() || !f.any() {
		t.Fatal("the revealed filter is not a pick of the record")
	}
	if !f.keeps(agentlog.Entry{Seq: 1, Outcome: agentlog.Ran, Revealed: true}) {
		t.Error("a call that revealed was dropped")
	}
	if f.keeps(agentlog.Entry{Seq: 2, Outcome: agentlog.Ran}) {
		t.Error("a call that revealed nothing was kept")
	}
}

// The column is in the full table whatever the rows hold, as every column of
// it is, so that a shipper finds the same fields in every batch.
func TestTheRevealedColumnIsInTheFullTableWhateverTheRowsHold(t *testing.T) {
	quiet := []agentlog.Entry{{Cap: "sys.cpu", Outcome: agentlog.Ran}}
	loud := append(slices.Clone(quiet), agentlog.Entry{Cap: "kv.get", Outcome: agentlog.Ran, Revealed: true})
	revealed := func(rows []agentlog.Entry) (col logColumn, ok bool) {
		for _, c := range logColumns(rows, false, true) {
			if c.Name == "revealed" {
				return c, true
			}
		}
		return logColumn{}, false
	}
	if _, ok := revealed(quiet); !ok {
		t.Error("a record with no reveal in it has no revealed column")
	}
	col, ok := revealed(loud)
	if !ok {
		t.Fatal("a record with a reveal in it has no revealed column")
	}
	if got := col.cell(loud[1], ""); got != "yes" {
		t.Errorf("the revealing row reads %q", got)
	}
	if got := col.cell(loud[0], ""); got != "no" {
		t.Errorf("the other row reads %q, want no: a yes-or-no field says no", got)
	}
}

// **A shipped row spells nothing one way, and its seq is a number.** The
// recipe's `jq -c '.records[]'` met "—" in credential and role, "" in profile
// and "-" in revealed, and a seq of "1" to cast before it could compare.
func TestAShippedRowSpellsNothingOneWayAndItsSeqIsANumber(t *testing.T) {
	rows := []agentlog.Entry{{Seq: 7, Cap: "sys.cpu", Outcome: agentlog.Ran}}
	for _, c := range logColumns(rows, false, true) {
		got := c.cell(rows[0], "")
		switch c.Name {
		case "seq":
			if c.Kind != view.KindNumber || got != "7" {
				t.Errorf("seq is %q of kind %q, want 7 as a number", got, c.Kind)
			}
		case "credential", "role", "profile":
			if got != "—" {
				t.Errorf("%s with nothing set reads %q, want the em dash every field of nothing uses", c.Name, got)
			}
		}
	}
}
