package tui

import (
	"fmt"
	"reflect"
	"time"

	"github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The runs the screen starts by itself, a tile's and a live page's, from the moment they
// start to the moment they come back.

// runsOut is those that have not come back, by the question they were started for: while
// one is out, no second one is started for the same question.
//
// Their deadline (refreshTimeout) does not end them. It ends the context they run under,
// and a handler that waits on something which takes no context, a statfs or a readdir on
// a share whose server has gone, comes back when that does and not before. The dashboard
// went by the deadline, gave up on such a run and started the next one on top of it: a
// goroutine and a thread more, blocked in the same place, every half minute for as long
// as the screen stood.
//
// One for the whole session, behind a pointer that every tile shares: it is about what
// this process has running, which is the same whichever copy of the model is asked, and
// it has to outlive the tile that started a run. Read and written by the update loop
// alone.
type runsOut struct {
	out map[question]outRun
	// came is the questions a run has come back for, which are not kept waiting by what
	// others left behind (inTheWay).
	came map[question]bool
	// left is how often questions with a run out have stopped being asked (leave).
	left int
	// said is what the live page on screen was last told of them, to be taken off it when
	// it is no longer so (pageBack).
	said string
}

// outRun is one run that has not come back.
type outRun struct {
	// id is the capability it runs, and since when it was started.
	id    string
	since time.Time
	// filled is what the connection it runs against was resolved to. A question states
	// its connection's references and not what they hold, so a credential changed in the
	// store is the same question and another answer.
	filled map[string]any
	// left is 0 while something on the screen asks for its answer, and which time it was
	// (runsOut.left) that nothing did any more.
	left int
}

// overdueAfter is how long a run is out before it is taken for one that does not come
// back: its deadline, and the time to come back and say that this was why.
func overdueAfter() time.Duration { return refreshTimeout + tileRefreshInterval }

// late says the run has been out for that long.
func (o outRun) late(now time.Time) bool { return now.Sub(o.since) >= overdueAfter() }

// tooManyLeft is how many times over the runs of a capability can be left behind, by a
// switch or an edit that made the screen ask something else, before a question of it that
// was never answered is not started on top of them.
//
// By the time and not by the run: nine panels of a cluster that has gone are nine runs
// and one thing that went wrong, and the environment switched to next is not to be kept
// from answering by them.
//
// **And only by the runs that are overdue**, since one that is slow is not one that is
// stuck. Counted from the moment they were left, three quick switches past services that
// take their time would keep the environment that answers from being asked until those had
// given up, with nothing on the screen to say why.
//
// So it is no limit on how many can be out. Whoever goes past ten environments that hang
// before the first of them is overdue has left ten runs standing, and each question that
// was answered once can leave one of its own (inTheWay). What it stops is the number
// growing, from then on, with everything new that is asked.
const tooManyLeft = 3

func newRunsOut() *runsOut {
	return &runsOut{out: map[question]outRun{}, came: map[question]bool{}}
}

// started records a run of capability id for q.
func (r *runsOut) started(q question, id string, filled map[string]any, now time.Time) {
	if r != nil {
		r.out[q] = outRun{id: id, since: now, filled: filled}
	}
}

// back lets go of the run for q that was started at since, and says whether it was out.
func (r *runsOut) back(q question, since time.Time) bool {
	if r == nil {
		return false
	}
	if run, out := r.out[q]; !out || !run.since.Equal(since) {
		return false
	}
	delete(r.out, q)
	r.came[q] = true
	return true
}

// run is the run that is out for q.
func (r *runsOut) run(q question) (outRun, bool) {
	if r == nil {
		return outRun{}, false
	}
	run, out := r.out[q]
	return run, out
}

// sameBind says the run was given what filled holds, and so answers what one started with
// it now would.
func (o outRun) sameBind(filled map[string]any) bool {
	return len(o.filled) == 0 && len(filled) == 0 || reflect.DeepEqual(o.filled, filled)
}

// leave marks the runs whose question is no longer asked, all of them as one time that
// happened, and takes the mark off those asked again: the tiles', or the live pages',
// each of which knows nothing of what the other asks.
func (r *runsOut) leave(page bool, asked func(question) bool) {
	r.left++
	for q, run := range r.out {
		switch {
		case q.page != page:
			continue
		case asked(q):
			run.left = 0
		case run.left == 0:
			run.left = r.left
		}
		r.out[q] = run
	}
}

// inTheWay is the runs of capability id that q is not started on top of: those left behind
// that are overdue, when they were left often enough (tooManyLeft), and none otherwise.
//
// None at all for a question whose own runs come back. The others say that something of
// this capability does not, and it has shown that what it asks does: a tile answered at
// every pace is not to be stopped and drawn as a failure by three environments that have
// nothing to do with it. Should it hang in its turn, its own run is the one it waits for.
func (r *runsOut) inTheWay(q question, id string, now time.Time) []outRun {
	if r == nil || r.came[q] {
		return nil
	}
	var runs []outRun
	times := map[int]bool{}
	for _, run := range r.out {
		if run.id == id && run.left > 0 && run.late(now) {
			runs = append(runs, run)
			times[run.left] = true
		}
	}
	if len(times) < tooManyLeft {
		return nil
	}
	return runs
}

// The codes of what stands in for an answer nothing has given: the run for it is still
// out, or none is started because of others that are.
const (
	runOutCode = "tui.refresh.out"
	notRunCode = "tui.refresh.held"
)

// overdue is why the question has no new answer, once what is in its way is overdue, and
// nil until then: a run that is merely slow says nothing, as it never did.
//
// What there is to say is first in each of them and the capability after it: they are told
// on a line that the screen cuts at its edge, and the name can take a third of it.
func (r *runsOut) overdue(q question, id string, now time.Time) *view.Error {
	if run, out := r.run(q); out {
		if !run.late(now) {
			return nil
		}
		return view.Errorf(runOutCode, "no answer yet from %s: its run has not come back", id).
			WithHint("it is not run again until that run does — enter opens it on its own screen")
	}
	runs := r.inTheWay(q, id, now)
	if len(runs) == 0 {
		return nil
	}
	// One is enough when each was left at a time of its own and there is none to spare.
	enough := "one of them does"
	if len(runs) > tooManyLeft {
		enough = "enough of them do"
	}
	return view.Errorf(notRunCode, "not run: %d earlier runs of %s have not come back", len(runs), id).
		WithHint("it is run once " + enough + " — enter opens it on its own screen")
}

// missed is how a failure is put beside the answer that is still drawn, whole and in the
// one or two words a narrow tile has room for: that the refresh failed, or that there has
// been none.
func missed(code string) (whole, short string) {
	switch code {
	case runOutCode:
		return "no answer yet", "no answer"
	case notRunCode:
		return "not run", "not run"
	}
	return "refresh failed", "failed"
}

// waitsOnRuns says the tile, once those that could be were started (refreshTiles), is
// waiting for a run that is out: for the answer of its own, or for one to be over before
// it can be started. Not one that is not to be run, whatever is out, nor one that has just
// been told why there is no connection to run it against.
func (t tile) waitsOnRuns(now time.Time) bool {
	if !t.inFlight {
		return t.due(now)
	}
	run, out := t.runs.run(t.asks)
	return out && run.since.Equal(t.lastFired)
}

// sayOverdue puts it on each tile that waits for a run which is overdue, over the last
// answer the tile gave where there is one. It is told as a failure is, through the same
// door (landTile), and the tile goes on waiting.
func (m *Model) sayOverdue(now time.Time) {
	for i, t := range m.tiles {
		if !t.waitsOnRuns(now) {
			continue
		}
		if why := m.runs.overdue(t.asks, t.cap.ID, now); why != nil {
			m.landTile(i, nil, why)
		}
	}
}

// free says a tile that is due may be started, with what its connection was resolved to,
// and has it wait for the run that is out when there is one.
//
// That run is the tile's own answer when it was given the same: the tile left the screen
// and came back, or its environment was switched away from and to again, and asking once
// more would have a slow service answer twice for one tile. Given something else, a
// credential since changed, it is about what the connection no longer is. The tile then
// takes nothing from it and is asked anew as soon as it is back, being due.
func (t *tile) free(filled map[string]any, now time.Time) bool {
	run, out := t.runs.run(t.asks)
	switch {
	case !out:
		return len(t.runs.inTheWay(t.asks, t.cap.ID, now)) == 0
	case run.sameBind(filled):
		t.lastFired, t.inFlight = run.since, true
	default:
		t.lastFired = time.Time{}
	}
	return false
}

// shareRuns gives the tiles the runs of the screen, and marks those that none of them
// asks for any more.
func (m *Model) shareRuns(tiles []tile) {
	if m.runs == nil {
		m.runs = newRunsOut()
	}
	asked := map[question]bool{}
	for i := range tiles {
		tiles[i].runs = m.runs
		asked[tiles[i].asks] = true
	}
	m.runs.leave(false, func(q question) bool { return asked[q] })
}

// pageAsks is the question a live page refreshes. A page is not the tile of the same
// inputs, which is asked for less (Detailed), and neither waits for the other.
//
// Whose answer it asks for is settled as it is for its run (pickedConn): what the picker of
// its form names, or the environment that is on by now, whether or not the dashboard has
// seen it switched. A connection stated for this session alone is in no file, and is
// stamped as it is held.
//
// The inputs are the ones that read the same, as a tile's are (rawKey), whether the config
// states them or a form gave them back. Stamped here and not written out, since what is
// typed in a form can be a credential, and which questions were answered is remembered
// (runsOut.came).
func (m *Model) pageAsks(c plugin.Capability, values map[string]any) question {
	pick, picked, on := "", false, ""
	if plugin.Profilable(c) {
		pick, picked = pickOf(values)
	}
	if !picked {
		on = profile.Active()
	}
	adHoc := isAdHocPick(pick)
	if adHoc {
		pick = ""
	}
	of := m.subjectOf(c, pick, on, m.readStated())
	if adHoc {
		of.conn = profile.ConnStamp(profile.AdHocName, m.adHoc[plugin.Namespace(c.ID)])
	}
	inputs := profile.ValuesStamp(c.ID, map[string]any{"inputs": fmt.Sprint(values)})
	return question{page: true, tile: inputs, of: of}
}

// pageBack lets go of the refresh of a live page that msg is, wherever the reader is by
// now, and of the line that said it was overdue.
func (m *Model) pageBack(msg resultMsg) {
	if m.runs.back(msg.asks, msg.fired) && m.flash == m.runs.said {
		m.flash = ""
	}
}

// sayPageOverdue puts it on the live page, whose rows stay: in the footer, as a refresh
// that could not be sent is told (refreshInPlace).
func (m *Model) sayPageOverdue(asks question, id string, now time.Time) {
	if why := m.runs.overdue(asks, id, now); why != nil {
		m.refuse(why.Message)
		m.runs.said = why.Message
	}
}

// pageMay says the refresh a live page asks for may be started, the pages before it being
// left behind by it.
func (r *runsOut) pageMay(asks question, id string, now time.Time) bool {
	if r == nil {
		return true
	}
	r.leave(true, func(q question) bool { return q == asks })
	_, out := r.run(asks)
	return !out && len(r.inTheWay(asks, id, now)) == 0
}
