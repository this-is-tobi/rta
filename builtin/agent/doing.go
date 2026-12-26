package agent

// This file is the overview's rows on the CLI sessions that are running now:
// one each, keyed by its project, with what the session was last heard doing.

import (
	"strings"
	"time"

	"github.com/this-is-tobi/rta/internal/activity"
	"github.com/this-is-tobi/rta/internal/hook"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/view"
)

const (
	// doingSessions is how many sessions the compact answer has a row for. The
	// row above them counts every live one, and the page lists them.
	doingSessions = 3
	// doingLine is how long a row of the compact answer gets: a shell command is
	// kept to hundreds of characters, and a glance needs its start. A tile cuts
	// it again, at its own width.
	doingLine = 72
	// doingKey is as wide as "waiting on you", the widest key a tile has beside
	// these, so that a long project name does not take the values' room.
	doingKey = 14
)

// doingRows are a row per live session, those at work before those that wait
// for a prompt, each in the order it was given.
func doingRows(tile, detail bool, live []activity.Session, projects projectNames, now time.Time) []activityRow {
	var working, idle []activity.Session
	clis := map[string]bool{}
	for _, s := range live {
		clis[s.CLI] = true
		if awaitsPrompt(s.Timeline[len(s.Timeline)-1]) {
			idle = append(idle, s)
		} else {
			working = append(working, s)
		}
	}
	rows := make([]activityRow, 0, len(live))
	for i, s := range append(working, idle...) {
		key := "one session"
		if p := projects.of(s.Cwd); p != "" {
			key = "in " + p
		}
		who := labelOf(s.CLI)
		if tile {
			key, who = format.Clip(key, doingKey), ""
			if len(clis) > 1 {
				who = shortLabelOf(s.CLI)
			}
		}
		value := doingOf(s, who, tile, now)
		if !detail {
			value = format.Clip(value, doingLine)
		}
		rows = append(rows, activityRow{Pair: view.Pair{Key: key, Value: value}, quiet: i >= doingSessions, spare: spareSession})
	}
	return rows
}

// awaitsPrompt is whether e, the last thing a session reported, leaves it with
// nothing to do until the person says more.
func awaitsPrompt(e activity.Entry) bool {
	return e.Event == activity.EventTurnEnd || e.Event == activity.EventSessionStart
}

// doingOf is what a session is at, from the last thing its CLI reported: the
// state, how long it has been that, and what it is about, in that order, since a
// tile cuts a line from its end. who, when it is not empty, names the CLI. A turn
// that is over is said in the words of a sentence where there is room for one, its
// age at the end, and on a tile in the order of the others.
//
// It says "running" of a call that waits at the CLI's own prompt too: no hook
// tells the two apart before the call has a result.
//
// Every line leads with a word or a number that is no verdict (view.GradeOf), or with
// "running", which has no colour: "failed" and "edited" would colour the tile for a grep that
// found nothing and a file that was saved.
func doingOf(s activity.Session, who string, tile bool, now time.Time) string {
	e := s.Timeline[len(s.Timeline)-1]
	if who != "" {
		who = " in " + who
	}
	ago := format.RelativeAt(e.At, now)
	span := " " + strings.TrimSuffix(ago, " ago")
	switch e.Event {
	case activity.EventPrompt:
		return "thinking" + span + who
	case activity.EventTurnEnd, activity.EventSessionStart:
		how := "finished"
		switch {
		case e.Event == activity.EventSessionStart:
			how = "started"
		case e.Reason == activity.ReasonInterrupt:
			how = "stopped"
		}
		if tile {
			return "your turn" + span + who + " · " + how
		}
		return "your turn" + who + " · " + how + " " + ago
	}
	state := "running" + span
	switch {
	case e.Event == activity.EventSubagentEnd:
		state = ago
	case e.Event == activity.EventCall && !e.Unanswered():
		state = format.RelativeAt(e.Ended, now)
	}
	if what := whatOf(e); what != "" {
		return state + who + " · " + what
	}
	return state + who
}

// whatOf is what a call or a subagent is about: a command as it was typed, and
// before any other subject the word for what is done to it. A call rta knows no
// subject of is its tool's name.
func whatOf(e activity.Entry) string {
	if e.Event != activity.EventCall {
		return strings.TrimSpace("subagent " + hook.WrittenOut(e.Agent))
	}
	if e.Subject == "" {
		return hook.WrittenOut(e.Tool)
	}
	return whatIsDone[e.Kind] + hook.WrittenOut(e.Subject)
}

// whatIsDone is the word before a call's subject, for the kinds whose subject
// is a thing and not already what is done to it.
var whatIsDone = map[string]string{
	activity.KindRead:   "read ",
	activity.KindEdit:   "edit ",
	activity.KindSearch: "search ",
	activity.KindWeb:    "fetch ",
	activity.KindAgent:  "subagent ",
}
