package agent

import (
	"context"
	"strconv"
	"strings"

	"github.com/this-is-tobi/rta/builtin/internal/agentcall"
	"github.com/this-is-tobi/rta/builtin/internal/compact"
	"github.com/this-is-tobi/rta/builtin/internal/timefmt"
	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// One call of the record, by its number: `agent log 323`.
//
// The list keeps a call to a line, which leaves out what was asked with, the
// code and the sentence, and the way to those was `--detail`: every field of
// every call listed, to read one. The number is the record's own (`seq`), the one
// the chain's breaks are named by and a shipper's cursor counts in, so a call has
// one name wherever it is spoken of.
//
// An input of `agent.log` and not a capability beside it, because it is the same
// record asked a narrower question, and `agent.show` is taken by a call that is
// waiting for an answer.

// runLogEntry is the page of the call numbered seq.
//
// The filters hold beside the number as they hold beside each other, and are not
// refused with it: a row's action fills the inputs that share a column's name, so
// a call opened from the list arrives with its own agent and session as filters.
func runLogEntry(seq int64, f logFilter, req plugin.Request) (view.View, error) {
	found, err := agentlog.ReadAfter(seq-1, 1)
	if err != nil {
		return nil, view.Errorf("agent.log.unreadable", "%v", err)
	}
	if len(found) == 0 || found[0].Seq != seq {
		return nil, noSuchCall(seq, len(found) > 0, req.Surface())
	}
	if !f.keeps(found[0]) {
		return nil, view.Errorf("agent.log.filtered", "call %d is in the record and does not match the filters given with it", seq).
			WithHint("`" + req.Surface().Call("agent.log", plugin.Arg{Name: "seq", Value: seq, Positional: true}) + "` alone shows it").
			WithInput("seq")
	}
	return entryPage(found[0], compact.For(req)), nil
}

// noSuchCall says why the record has no call numbered seq, which are three pieces
// of news: it was never written, it was let go of or cut off with everything
// before it, or it is gone from between two that are there. The last is what the
// chain is for, so it is sent to what reads the chain.
func noSuchCall(seq int64, later bool, sf plugin.Surface) error {
	lists := sf.CapabilityName("agent.log") + " lists the calls it holds"
	checks := sf.CapabilityWith("agent.log", "detail") + " checks the record and says what is gone from it"
	if !later {
		newest, err := agentlog.Read(1)
		if err != nil || len(newest) == 0 {
			return view.Errorf("agent.log.unknown", "there is no call %d — no call has arrived over MCP yet", seq).
				WithInput("seq")
		}
		return view.Errorf("agent.log.unknown", "there is no call %d — the newest is %d", seq, newest[0].Seq).
			WithHint(lists).WithInput("seq")
	}
	oldest, err := agentlog.ReadAfter(0, 1)
	if err == nil && len(oldest) > 0 && oldest[0].Seq > seq {
		return view.Errorf("agent.log.unknown", "call %d is not in the record any more, which starts at %d", seq, oldest[0].Seq).
			WithHint(checks).WithInput("seq")
	}
	return view.Errorf("agent.log.missing", "call %d is missing from the record, which holds calls before it and after it", seq).
		WithHint(checks).WithInput("seq")
}

// entryPage is e as a page: every field under its own name for a program, and for
// a person what became of the call first, then the fields it has.
//
// A person is not shown the outcome and the reveal by themselves, since the result
// is the two in words, nor a field the call left empty. What it was asked with is
// whole for both, an argument to a line for a person: the list clips it to a
// cell's width in every format, and this page is where the rest of it is.
func entryPage(e agentlog.Entry, terse bool) view.KeyValue {
	var page view.KeyValue
	between := " "
	if terse {
		between = "\n"
	}
	if terse {
		page.Pairs = append(page.Pairs, view.Pair{Key: "result", Value: resultPhrase(e)})
	}
	for _, c := range logColumns([]agentlog.Entry{e}, false, true) {
		// A field is graded where its column is in the list: what an agent asked with
		// is no verdict, whatever it begins with.
		add := func(value string) {
			p := view.Pair{Key: c.Name, Value: value}
			if c.Kind != view.KindStatus {
				p.Status = view.StatusPlain
			}
			page.Pairs = append(page.Pairs, p)
		}
		value := c.cell(e, "")
		if c.Name == "arguments" {
			value = strings.Join(argsGiven(e.Args), between)
		}
		if !terse {
			add(value)
			continue
		}
		switch c.Name {
		case "outcome", "revealed":
			continue
		case "at":
			value = e.At.In(timefmt.Zone()).Format("2006-01-02 15:04:05") + " (" + format.Ago(e.At) + ")"
		}
		if value != "" && value != dashed("") {
			add(value)
		}
	}
	return page
}

// suggestCalls offers the newest calls first, each with what it was and what
// became of it: a number alone says nothing to choose by.
func suggestCalls(context.Context, plugin.Request) []string {
	entries, err := agentlog.Read(30)
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(entries))
	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		out = append(out, strconv.FormatInt(e.Seq, 10)+"\t"+agentcall.Named(e.Cap, e.Records)+" · "+resultPhrase(e)+", "+format.Ago(e.At))
	}
	return out
}
