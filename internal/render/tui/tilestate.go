package tui

import (
	"cmp"
	"fmt"
	"maps"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/clock"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/lastanswer"
	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/internal/render/measure"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// What a tile says about its own state, read from what it returned.

// quietSentence is what a tile draws instead of an error when it asked about "here"
// and here has nothing to ask about (view.Error.Absent), muted, as an empty notebook's
// is. The full error, with its hint, is what enter opens.
//
// git.overview is the case that made it: the landing screen is opened from wherever the
// shell happens to be, which is usually not a repository, and the first thing a newcomer
// saw was a red ERROR badge and a hint about bare repositories on a tile they never
// asked for.
//
// The error's author says the sentence and the screen decides who hears it. A tile that
// was given inputs, or that a profile gives a connection, asked about something in
// particular, and a particular directory that is not a repository is a mistake worth a
// badge.
func quietSentence(t tile) (string, bool) {
	if t.err == nil || t.err.Absent == "" || len(t.values) > 0 || t.asks.of.conn != "" {
		return "", false
	}
	return oneLine(textclean.Terminal(t.err.Absent)), true
}

// pausedAs is the error a tile draws: its own, or — once its credential has been
// refused credentialRefusals times in a row and it is no longer run — the same
// error under the sentence that says why it has stopped and the key that asks
// again. Said in the failed tile's own vocabulary, with the refusal beside it,
// because a tile that stopped on its own and said nothing would look like one
// that was fine, and the person has to know which credential it was.
func pausedAs(t tile) *view.Error {
	if !t.paused() {
		return t.err
	}
	hint := "r asks again once it is fixed"
	if t.err.Hint != "" {
		hint = t.err.Hint + " — " + hint
	}
	return &view.Error{Code: t.err.Code, Message: "paused — credentials refused: " + t.err.Message, Hint: hint}
}

// slowLaunch is the pace from which a tile is not run when the TUI opens: a
// capability that declares an hour or more between runs (Refresh) is saying
// that its answer moves by the hour and that a run costs something somebody
// else answers for, an OSV lookup per dependency, a handshake per host, a
// kubectl audit. The pace used to bound a running TUI and never a launch, so
// each start spent every tile's budget at once.
const slowLaunch = plugin.SlowPace

// deferSlowLaunches marks the tiles that wait out their first pace, from now, or
// until r. It is called once, as the TUI opens: a tile that joins the dashboard
// later was asked for by somebody who is looking at it, and is run.
//
// By what the capability declares and not by the pace the tile ends up with: a
// configuration that slows a cheap tile to an hour has not made its run costly,
// and an empty tile for an hour would be the price of having said so.
//
// Not one whose answers are kept (plugin.Capability.Keep): what it said last, and when,
// is on the disk, so it is run by its pace whatever was opened and closed meanwhile, and
// the first launch of all is the one that finds nothing there. Where nothing can be
// written every launch is that one, and the tile waits like the others.
//
// Nor one that runs on demand, which waits for no pace: r, which runs a tile that was left
// for its first one, would be offered on it.
func deferSlowLaunches(tiles []tile, now time.Time) {
	for i, t := range tiles {
		if !t.search && !t.onDemand && t.cap.Run != nil && t.cap.Refresh >= slowLaunch && (!t.cap.Keep || !lastanswer.Usable()) {
			tiles[i].notBefore = now.Add(t.pace())
		}
	}
}

// keptUnder is what the last answer of a tile of c is kept under between two starts: the
// question it asks, without the count that tells two tiles asking the same apart, which one
// answer serves, and what gave the answer.
//
// **Another build is asked again.** An upgrade is where a wrong answer is put right, and the
// tile went on showing the wrong one until its pace had passed, a day for some.
//
// **So is a plugin whose login was agreed to or taken back.** What it read with the login is
// not what it reads without, and a dashboard opened after `rta logout` showed it.
func (m Model) keptUnder(c plugin.Capability, q question, cfg config.Config) string {
	ns := plugin.Namespace(c.ID)
	origin, _ := m.reg.Origin(ns)
	build, logins := origin.Digest, ""
	if !origin.External() {
		build = m.version
	}
	if program, _ := plugin.LoginProgram(ns); program != "" {
		logins = fmt.Sprintf("%q", cfg.Logins)
	}
	return fmt.Sprintf("%q %q %q %q %q %q", q.tile, q.of.env, q.of.conn, q.of.section, build, logins)
}

// recall gives each tile that has nothing to show the answer an earlier run of the TUI kept
// for the question it asks, and the timing that goes with it: the tile is due when its pace
// has passed since that run, and not since this launch.
func (m *Model) recall(tiles []tile, now time.Time) {
	raw := maps.Clone(m.tileRaw)
	for i := range tiles {
		t := &tiles[i]
		if !t.cap.Keep || t.cap.Run == nil || t.withRefused != nil || t.answered() || !t.lastFired.IsZero() {
			continue
		}
		v, at, ok := lastanswer.Read(t.keptAs, now)
		if !ok {
			continue
		}
		t.lastFired, t.from = at, t.asks.of
		t.view = view.MapStrings(v, textclean.Terminal)
		r := answeredWith(returned{from: t.from}, v, nil, at)
		r.recalled = true
		if raw == nil {
			raw = map[string]returned{}
		}
		raw[rawKey(*t)] = r
	}
	m.tileRaw = raw
}

// deferred is whether this tile has been left unrun at launch and its first pace
// has not yet elapsed.
func (t tile) deferred(now time.Time) bool {
	return t.lastFired.IsZero() && !clock.Reached(t.notBefore, now)
}

// answered is whether the tile has something to show for a run, the answer or why there
// is none. One that runs on demand has all it is ever going to show from the start.
func (t tile) answered() bool { return t.view != nil || t.err != nil || t.onDemand }

// settled is whether the tile shows all it is going to until something asks it again:
// it has answered, or it was left unrun and says so.
func (t tile) settled() bool { return t.answered() || t.deferred(time.Now()) }

// notRunYet is what a deferred tile says, in the voice of a tile with nothing to
// report: muted, since nothing is wrong, and naming the key that runs it.
const notRunYet = "not run yet — r runs it"

// waitsFor is what a tile with no answer says in inner cells: that it is on its
// way, or that nothing has asked.
func (t tile) waitsFor(inner int) string {
	if t.deferred(time.Now()) {
		return measure.Wordwrap(notRunYet, max(inner, 1), "")
	}
	return "loading…"
}

// keptAnswer is the answer a tile is drawn from instead of its latest run: the
// last good one while the runs fail, or the latest one once it has gone old.
// Either way it is drawn dimmed, with when it was current.
//
// A tile used to be overwritten by every answer, success or failure, so a
// backend that went away turned every tile into an error badge with no word of
// when it had last been fine, and a run that took a minute left the old rows
// unchanged, looking current, for that minute. What the tile knew is still worth
// reading; what is wrong is that it cannot be told from what is true now.
type keptAnswer struct {
	view view.View
	at   time.Time
	// failed says the latest run failed, as against merely being long ago, and why is
	// the code it failed with.
	failed bool
	why    string
	// from names the environment that gave the answer, when that is not the one the
	// tile is about now (keptFromAnother), and is "" for an answer of this one.
	from string
}

// keptFromAnother is what a tile is drawn from while the answer it holds is another
// environment's: what it was drawn from under that one, or nothing where that was an
// error, which is then what is drawn (drawAnswer).
//
// The header names the new environment from the keypress on, and the answer takes the
// bind and then the run to come, so for that long the previous one's figures stood
// under a name that was not theirs. They are still worth more than an empty tile, and
// their lines are drawn as they were, so that nothing under the tile moves twice.
func (t tile) keptFromAnother() *keptAnswer {
	return &keptAnswer{view: t.current().view, from: cmp.Or(t.from.env, baseName)}
}

// baseName is what an answer is said to be from when no environment was switched on.
const baseName = "base"

// nameForms is the name of an environment in the forms a head or a line may have room
// for: whole, then cut in the middle, since what tells two environments of one project
// apart is at one of the ends, and then the least that says which it is.
func nameForms(name string) [3]string {
	name = textclean.Terminal(name)
	return [3]string{name, cli.Shorten(name, fromCells, cli.ShapeMiddle, false), cli.Shorten(name, profileEnd, cli.ShapeMiddle, false)}
}

// fromAnother is whether what the tile is drawn from is another environment's. What it
// says is wrong is then nothing that is wrong here.
func (t tile) fromAnother() bool { return t.kept != nil && t.kept.from != "" }

// keepAnswer is what the tile is drawn from, when that is not its latest answer,
// given the raw record of its answers and now.
//
// **Old is twice the pace**, not once: a run takes a while, and a tile whose
// next answer is on its way is not yet stale. A paused tile keeps its pause
// wording and nothing else, since what it has to say is that the credential was
// refused; and a failure with no good answer before it is drawn as it is, the
// error and its hint, which is the only thing the tile knows.
func keepAnswer(t tile, r returned, now time.Time) *keptAnswer {
	if t.search || t.cap.Run == nil || t.paused() {
		return nil
	}
	switch {
	case t.err != nil:
		if _, quiet := quietSentence(t); quiet || r.good == nil {
			return nil
		}
		return &keptAnswer{view: r.good, at: r.goodAt, failed: true, why: t.err.Code}
	case t.view != nil && !r.at.IsZero() && clock.Since(r.at, now) > 2*t.pace():
		return &keptAnswer{view: t.view, at: r.at}
	}
	return nil
}

// says is the panel's right-hand side for a kept answer, in its forms from the
// fullest, `as of 14:02 · refresh failed`, to the briefer ones a tile a third of a
// screen wide can hold, and the least there is to say, which is that the refresh
// failed or that there is no answer to it (missed). The time carries its day when it
// is not today's, since yesterday's 14:02 is not.
//
// An answer of another environment says whose it is and not when, since no time makes it
// this one's. The least it says is the name alone.
func (k keptAnswer) says(now time.Time) (forms [3]string, least string) {
	if k.from != "" {
		name := nameForms(k.from)
		return [3]string{"from " + name[0], "from " + name[1]}, name[2]
	}
	stamp := format.ClockAt(k.at, now)
	if k.failed {
		whole, short := missed(k.why)
		return [3]string{"as of " + stamp + " · " + whole, "as of " + stamp + " · " + short, stamp + " · " + short}, short
	}
	return [3]string{"as of " + stamp, stamp}, stamp
}

// fromCells is what the name of an environment is cut to where it does not fit whole: the
// most that leaves an id as long as `pg.overview` whole beside it on a tile a third of a
// screen wide.
const fromCells = 14

// dimmed is a tile body with its colours taken off and the muted one put on: an
// answer that is not current does not get to be green.
//
// An empty line is left empty. Coloured, it is an escape sequence, so the
// newline a table's body ends in was no longer the end drawAnswer trims off,
// and the tile was drawn a line taller from the moment its answer was kept.
func dimmed(body string) string {
	lines := strings.Split(body, "\n")
	for i, line := range lines {
		if line = ansi.Strip(line); line != "" {
			line = theme.Subtle.Render(line)
		}
		lines[i] = line
	}
	return strings.Join(lines, "\n")
}

// waitingKey is the label of the line agent.overview puts a count of parked
// calls under. The dashboard reads the number off it rather than asking the
// agent plugin, which it knows nothing else about; TestTheAgentTilesWaitingLineIsTheOneTheDashboardReads
// holds the two spellings together.
const waitingKey = "waiting on you"

// grade is how much a tile's answer asks for attention, which is the one thing
// worth carrying out of a tile that is not drawn: a section folded to its header
// still has to say that something inside it is wrong.
//
// It is the worst of the facts the answer gives (gradedFacts), so what colours a
// border, what a head says and what a header counts cannot disagree.
type grade int

const (
	// gradeNone is an answer that grades nothing: a list of facts, a chart, a table
	// with no status or usage column. Not the same as fine, and never drawn as
	// "ok": a header that called a section ok because its tiles had nothing graded
	// to say would be claiming what no tile said.
	gradeNone grade = iota
	gradeGood
	gradeWarn
	gradeBad
)

// kind is the theme's name for a grade, to ask how the `status:` setting draws it.
func (g grade) kind() view.Grade {
	switch g {
	case gradeGood:
		return view.GradeOK
	case gradeWarn:
		return view.GradeWarn
	case gradeBad:
		return view.GradeFail
	}
	return view.GradePlain
}

// gradeOf maps the theme's classification onto the three that count.
func gradeOf(k view.Grade) grade {
	switch k {
	case view.GradeOK:
		return gradeGood
	case view.GradeWarn:
		return gradeWarn
	case view.GradeFail:
		return gradeBad
	}
	return gradeNone
}

// tileGrade is the worst a tile says about itself, and whether it has said
// anything yet. An error is bad, except the ones the panel itself draws as a
// quiet sentence (quietSentence): a tile that has nothing to say from here is not a
// tile with a problem. A tile that has not answered is not graded; the header
// says it is still loading instead, and so it does of one that has only another
// environment's answer. One that runs on demand has nothing to say of anything, and is
// waited for by nobody.
func tileGrade(t tile) (g grade, answered bool) {
	switch {
	case t.onDemand:
		return gradeNone, true
	case t.fromAnother():
		return gradeNone, false
	case t.err != nil, t.view != nil:
		return t.reading().grade, true
	case t.deferred(time.Now()):
		// It has said all it will until it is run, and a header that read it as
		// still loading would say so for the hour.
		return gradeNone, true
	}
	return gradeNone, false
}

// waitingCalls is how many calls the tile says are parked waiting for an
// answer, 0 for a tile that says none, says nothing about it, or cannot read
// the queue — "unreadable — …" is not a count, and a badge for it would be the
// dashboard asserting what the tile did not.
func waitingCalls(v view.View) int {
	kv, ok := v.(view.KeyValue)
	if !ok {
		return 0
	}
	for _, p := range kv.Pairs {
		if p.Key != waitingKey {
			continue
		}
		if n, _ := callsIn(p.Value); n > 0 {
			return n
		}
	}
	return 0
}

// callsIn is the count a value of that line leads with, 0 for one that has none,
// and what the value says after it: "2, 1m20s left — w". The count ends at the
// comma, at a space or with the value, and at nothing else, so that a word that
// begins with a figure is not one.
func callsIn(value string) (count int, says string) {
	end := strings.IndexAny(value, ", ")
	if end < 0 {
		end = len(value)
	}
	if n, err := strconv.Atoi(value[:end]); err == nil && n > 0 {
		return n, value[end:]
	}
	return 0, ""
}
