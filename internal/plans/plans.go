// Package plans is how much of each AI CLI's plan is used, and when it comes
// back: the five-hour and weekly windows a subscription is metered in.
//
// rta does not count this itself, because it cannot. The plan is shared with
// everything else the person runs on it — the desktop app, the IDE, the web,
// another machine — so a figure rta added up from this machine's sessions
// would be a confident undercount. The figures here are the vendor's own, as
// each CLI hands them on: Claude Code and Antigravity to their status line
// command (status.go), Codex in its session history (codex.go). Where a CLI
// hands on none, the views say the figure is unknown rather than estimate it.
//
// A figure is only as fresh as the last time the CLI said it, which is why a
// Snapshot carries when it was seen and a Window when it resets: a window
// past its reset is shown as reset, never as the full one it was.
package plans

import "time"

// Window is one metered span of a plan: Claude Code's five hours, Codex's
// week, an Antigravity quota bucket.
type Window struct {
	// Name is the CLI's own for it (five_hour, primary, gemini-weekly), and
	// Label the short one the views print (5h, week, weekly).
	Name  string `json:"name"`
	Label string `json:"label"`
	// Used is the percentage of the window used, which Codex documents can
	// exceed 100; nil when the CLI gives an amount instead.
	Used *float64 `json:"used,omitempty"`
	// Left is what remains, for a window the CLI measures by an amount and not
	// by a share (an Antigravity bucket with remaining_amount).
	Left *float64 `json:"left,omitempty"`
	// Resets is when the window starts over; zero when the CLI does not say.
	Resets time.Time `json:"resets,omitzero"`
	// Minutes is the window's length, when the CLI says it (Codex).
	Minutes int `json:"minutes,omitempty"`
	// Session is the CLI's id for the session whose payload the figure came
	// from: only that session's payload lacking the window says the CLI
	// stopped metering it (Save).
	Session string `json:"session,omitempty"`
}

// WindowState is what a saved window still says at a given moment.
type WindowState int

const (
	// StateCurrent is a window whose figure still holds.
	StateCurrent WindowState = iota
	// StateResetSince is a window that has started over since its figure was
	// seen: what is used now is unknown, and at most what was used since.
	StateResetSince
)

// StateAt is what w says at now: a window past its reset no longer says how
// much of it is used.
func (w Window) StateAt(now time.Time) WindowState {
	if !w.Resets.IsZero() && !now.Before(w.Resets) {
		return StateResetSince
	}
	return StateCurrent
}

// Clock is when a window resets, as a person reads it at now, in now's zone:
// the time alone today, the weekday and the time within the week, and the
// date beyond. A bare time for another day would read as today's, and a
// weekday a week out as today's weekday. The status line and the views say
// it alike, so that the reset a person reads in their CLI is the one rta's
// pages show.
func Clock(at, now time.Time) string {
	at = at.In(now.Location())
	y, m, d := at.Date()
	ny, nm, nd := now.Date()
	switch {
	case y == ny && m == nm && d == nd:
		return at.Format("15:04")
	case at.Sub(now) < 7*24*time.Hour && at.Weekday() != now.Weekday():
		return at.Format("Mon 15:04")
	}
	return at.Format("Jan 2")
}

// Where a snapshot's figures came from.
const (
	SourceStatusLine = "status line"
	SourceHistory    = "history"
)

// Reading is what one status line payload says, before it is kept: the plan's
// windows and what the line itself shows beside them.
type Reading struct {
	// Model is the name the CLI shows for the model, cleaned for a terminal.
	Model string `json:"model,omitempty"`
	// Session is the CLI's id for the session that sent the payload.
	Session string `json:"session,omitempty"`
	// Context is the share of the context window in use, when the CLI says.
	Context *float64 `json:"context,omitempty"`
	// Cost is the CLI's own estimate of the session's cost at list price, in
	// dollars. Both CLIs document it as an estimate, and the line says so.
	Cost *float64 `json:"cost,omitempty"`
	// Width is the terminal's width in columns when the payload carries it
	// (Antigravity); 0 when it does not.
	Width int `json:"width,omitempty"`
	// Plan is the plan's name when the CLI says it (Antigravity's plan_tier).
	Plan    string   `json:"plan,omitempty"`
	Windows []Window `json:"windows,omitempty"`
	// In and Out are the tokens the session took and gave so far, and Cwd
	// where it runs, for a CLI whose history rta has no other way to count
	// (Antigravity, which keeps it in a database of its own): RecordTotals
	// keeps them. A CLI whose transcripts rta reads leaves them nil, or its
	// tokens would be counted twice.
	In  *int64 `json:"in,omitempty"`
	Out *int64 `json:"out,omitempty"`
	Cwd string `json:"cwd,omitempty"`
}

// Snapshot is the latest of a CLI's plan figures, as kept.
type Snapshot struct {
	V   int    `json:"v"`
	CLI string `json:"cli"`
	// Root is the CLI's configuration directory the figures are for, its
	// default or the one an environment variable names (CLAUDE_CONFIG_DIR,
	// CODEX_HOME): a second account in its own directory has its own plan,
	// and its figures are not the first one's. Codex leaves it to its caller,
	// which knows the directory it named.
	Root   string `json:"root,omitempty"`
	Source string `json:"source"`
	// Session is the session whose payload last changed the figures; the
	// windows are the account's, not that session's.
	Session string    `json:"session,omitempty"`
	Plan    string    `json:"plan,omitempty"`
	At      time.Time `json:"at"`
	Windows []Window  `json:"windows,omitempty"`
}
