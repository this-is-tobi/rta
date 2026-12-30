package grant

import (
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/builtin/internal/agentcall"
	"github.com/this-is-tobi/rta/internal/charset"
	"github.com/this-is-tobi/rta/internal/consent"
	core "github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/lockdown"
	profiles "github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/internal/stdio"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/internal/waitline"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// GoingOn is the calls that wait for an answer and that grants let on: as far as can be told
// before those are written (goOn), and as far as can be seen once they stand (After).
type GoingOn struct {
	// from is what they were read from, and issuing the grants, for who learns that not all of
	// those stand, or that the call they were issued beside was not answered.
	from    queue
	issuing []core.Grant
	calls   []waits
	// but is the request of the call that is answered with the grants, which they wait beside,
	// "" for none.
	but string
	// told is the request of the call whose waiting whoever asks tells of by itself, looking for
	// it once more, "" for none: said here as well, it could be gone by that look.
	told string
	// total is how many calls that is, and more whether it is only as many as are counted.
	total int
	more  bool
	// uses is how many of the calls the grants have uses for, and atOnce how many of those
	// they have the pace for now. pace is what the others are held to, and paced says that it
	// is what keeps identical calls from going on.
	uses, atOnce int
	pace         string
	paced        bool
	// grants is what stands once they are issued, with nothing spent.
	grants []core.Grant
	// said is the lines that name the calls, and bar what the footer of the TUI has room for
	// beside whom the grant is to. Both are "" for none.
	said, bar string
}

// queue is what waits for an answer and what stands, before any of the grants is written: a call
// is off the queue a moment after one that lets it on is. at is when that was: a call is held to
// its deadline by it and not by when somebody asks, since it can be past it and have gone on.
type queue struct {
	reg      registryView
	at       time.Time
	waiting  []consent.Request
	standing []core.Grant
	// locked is whether a lock holds the calls of an agent, or of the credential one came with.
	locked func(agent, credential string) bool
}

// waits is one request of them, and the call as a line names it.
type waits struct {
	id, name string
	// calls is how many calls wait on the request, which are identical, and room how many of
	// them the grants let on when it goes.
	//
	// **One request, and not one call.** The first of them that goes on settles the question
	// for all, and each of the others asks the gate for itself at that moment and is refused
	// where that has no room (internal/mcp). So a grant with no limit runs every one of them,
	// and none is left to follow at the pace.
	calls, room int
	// spend is core.Spend for one of the calls.
	spend func([]core.Grant) (left, covering []core.Grant, lets bool)
}

// roomIn is how many of the calls grants let on one after the other, and what that leaves.
func (w waits) roomIn(grants []core.Grant) (int, []core.Grant) {
	for n := range w.calls {
		left, _, lets := w.spend(grants)
		if !lets {
			return n, grants
		}
		grants = left
	}
	return w.calls, grants
}

// wideCall is how many cells the call of a line may take. The records in it are the agent's to
// make long, and the request, which is what tells one call from another, comes after them.
const wideCall = 60

// waitsAs is q, a call of c, for the list of the calls that grants let on, and more whether
// there are more of it than are counted. Of the call that is answered it is the others that are
// identical to it, since the answer runs one: none where it is alone.
//
// What it was called with stands in where it names no record, and also of a call that has a
// preview, which this list does not show: two of them were otherwise the same line but for the
// number of the request. After that number, since the arguments are the agent's and the longest.
func waitsAs(q consent.Request, c plugin.Capability, answered bool) (w waits, more bool) {
	n, more := q.Count()
	what, alone := "identical call", 1
	if answered {
		what, alone = "more identical call", 0
		if !more {
			n--
		}
	}
	identical := ""
	if n > alone {
		identical = ", " + howMany(n, more, what)
	}
	whose := ""
	if who := q.Who(); who != "" {
		whose = who + "'s "
	}
	with := q
	with.Preview = ""
	given := with.Given(c.Inputs)
	if given != "" {
		given = " with " + given
	}
	name := whose + textclean.CutCells(agentcall.Named(q.Cap, q.Scopes), wideCall) + " (request " + q.ID + identical + ")" + given
	return waits{id: q.ID, name: name, calls: n}, more
}

// howMany is n of noun, or more than that.
func howMany(n int, more bool, noun string) string {
	if more {
		return strconv.Itoa(n) + "+ " + format.PluralOf(2, noun)
	}
	return format.CountOf(n, noun)
}

// Said is the lines that say how many of the calls go on and name them, "" for none.
func (g GoingOn) Said() string { return g.said }

// InBar is how many of them wait no longer, for the footer of the TUI: "" before anybody
// looked (After), and where none is gone.
func (g GoingOn) InBar() string { return g.bar }

// WouldGoOn is registryView.goOn for who is about to issue grants beside the answer to a call,
// answered being its request. RoleWouldGoOn is that for the grants of the role req names,
// AllowWouldGoOn for the grant that grant.allow makes of req, and Missed.WouldGoOn for those
// it makes for a refused call: none where issuing it would be refused, which the run says
// itself.
func WouldGoOn(catalog func() []plugin.Capability, artifact func(string) (string, bool), refused RefusedBy, answered string, issuing []core.Grant) GoingOn {
	return registryView{catalog, artifact, refused}.goOn(answered, issuing...)
}

func AllowWouldGoOn(req plugin.Request, catalog func() []plugin.Capability, artifact func(string) (string, bool), refused RefusedBy) GoingOn {
	agent, verr := resolveAgent(req.Surface(), req.String("agent"))
	if verr != nil || req.String("server") != "" || req.Int("from") != 0 {
		return GoingOn{}
	}
	g, _, verr := buildGrant(req.Surface(), catalog, artifact, refused, specOf(req, agent), "")
	if verr != nil || core.CheckCeiling(g.Target, g.Scope, g.Profile) != nil {
		return GoingOn{}
	}
	return WouldGoOn(catalog, artifact, refused, "", []core.Grant{g})
}

func (m Missed) WouldGoOn(req plugin.Request, catalog func() []plugin.Capability, artifact func(string) (string, bool), refused RefusedBy) GoingOn {
	grants, _, verr := Answer(req.Surface(), catalog, artifact, refused, m.Asked, m.terms(req), "")
	if verr != nil {
		return GoingOn{}
	}
	return WouldGoOn(catalog, artifact, refused, "", grants)
}

func RoleWouldGoOn(req plugin.Request, catalog func() []plugin.Capability, artifact func(string) (string, bool), refused RefusedBy, answered string) GoingOn {
	iss, verr := planIssue(req, catalog)
	if verr != nil {
		return GoingOn{}
	}
	grants, _, verr := iss.build(req.Surface(), catalog, artifact, refused, "")
	if verr != nil {
		return GoingOn{}
	}
	return WouldGoOn(catalog, artifact, refused, answered, grants)
}

// LetsOnRemote is GoingOn for the operator channel, wired like PrepareRemote and with what that
// is given: Said of the calls that wait on this machine for a grant that is not issued yet, and
// what After makes of them once it is. Of a grant that is within the team's ceiling, which both
// verbs that ask have held it to by then.
//
// locked is the server's own word on whether it holds a call to a lock, and not the lock file's:
// a server remembers one whose file is gone. By the file such a call was said to go on and then
// to be stuck, and starting the server again, which is what is said to do about that, is what
// makes it forget the lock.
func LetsOnRemote(catalog func() []plugin.Capability, artifact func(string) (string, bool), refused RefusedBy) func(core.Grant, func(string, string) bool) (string, func(context.Context) (string, []view.Error)) {
	return func(g core.Grant, locked func(string, string) bool) (string, func(context.Context) (string, []view.Error)) {
		goesOn := registryView{catalog, artifact, refused}.goOnBut(locked, "", g)
		return goesOn.Said(), func(ctx context.Context) (string, []view.Error) {
			went, stuck := goesOn.After(ctx)
			// Read at another machine, whose `rta doctor` knows nothing of this one. And a server
			// that listens is the one it was when a client connects to it again.
			for i := range stuck {
				stuck[i].Hint = "the server that holds it goes by the plugins and the guard it started with: start that server again, " +
					"or reconnect the client where that is what starts it. `rta doctor` on that machine names a server that runs another build of rta"
			}
			return went.Said(), stuck
		}
	}
}

// goOn says which of the calls that wait for an answer are let through by grants. A server
// asks its gate again for a call that waits as soon as a grant is written (internal/mcp), so
// for that call issuing the grant is the answer, and whoever issues it has to be told so
// before they do.
//
// By the gate's own arithmetic (core.Spend), one call after the other: two that wait on a
// grant with one use are one that goes on, and which of the two is the first to ask. A pace is
// not a number of uses. The calls it has no room for now go on behind the others for as long
// as they wait, so what there are uses for is counted apart, by the grants without their pace.
//
// but is the request the grants are issued beside the answer to, which lets one call on.
func (r registryView) goOn(but string, issuing ...core.Grant) GoingOn {
	locks := lockdown.NewPin()
	return r.goOnBut(func(agent, credential string) bool {
		held, _ := locks.Covering(agent, credential)
		return len(held) > 0
	}, but, issuing...)
}

// goOnBut is goOn, and locked says which of the calls a lock holds: none of those goes on.
func (r registryView) goOnBut(locked func(agent, credential string) bool, but string, issuing ...core.Grant) GoingOn {
	waiting, err := consent.Pending()
	if err != nil || len(waiting) == 0 {
		return GoingOn{}
	}
	standing, verr := core.Load()
	if verr != nil {
		return GoingOn{}
	}
	return queue{r, time.Now(), waiting, standing, locked}.goOn(but, issuing)
}

func (r queue) goOn(but string, issuing []core.Grant) GoingOn {
	g := GoingOn{from: r, issuing: issuing, but: but}
	if len(r.waiting) == 0 {
		return g
	}
	// What issuing them leaves: each takes the place of the one it is equivalent to.
	grants := slices.Concat(slices.DeleteFunc(slices.Clone(r.standing), func(o core.Grant) bool { return among(issuing, o) }), issuing)
	g.grants = grants
	left, unpaced, active := grants, withoutPace(grants), profiles.Fence()
	var paces []string
	for _, q := range r.waiting {
		c := r.reg.capability(q.Cap)
		w, more := waitsAs(q, c, q.ID == but)
		if w.calls == 0 || c.ID == "" || r.locked(q.Agent, q.Credential) || !r.at.Before(q.Deadline) {
			continue
		}
		digest, _ := r.reg.artifact(core.Namespace(q.Cap))
		by := core.Caller{Agent: q.Agent, Profile: q.Profile, Pin: q.Pin, Digest: digest, Active: active}
		records := Asked{Records: q.Scopes}.records()
		w.spend = func(from []core.Grant) (left, covering []core.Grant, lets bool) {
			return core.Spend(c, q.Args, records, from, by)
		}
		_, covering, lets := w.spend(grants)
		if !lets || !slices.ContainsFunc(covering, func(o core.Grant) bool { return among(issuing, o) }) {
			continue
		}
		w.room, left = w.roomIn(left)
		inTime := w
		inTime.calls = max(w.room, 1)
		n, rest := inTime.roomIn(unpaced)
		if _, _, unheld := w.spend(rest); w.room > 0 && w.room < w.calls && unheld {
			g.paced = true
		}
		unpaced = rest
		g.calls, g.total, g.more = append(g.calls, w), g.total+w.calls, g.more || more
		g.uses, g.atOnce = g.uses+n, g.atOnce+w.room
		for _, o := range covering {
			if pace := fmt.Sprintf("%d per %s", o.RateMax, o.RateWindow); o.RateMax > 0 && !slices.Contains(paces, pace) {
				paces = append(paces, pace)
			}
		}
	}
	if len(g.calls) == 0 {
		return g
	}
	switch len(paces) {
	case 0:
	case 1:
		g.pace = paces[0]
	default:
		g.pace = "as the pace of each grant allows"
	}
	g.said = lines(g.count(g.atOnce, "waiting call")+" would go on"+g.others(g.atOnce), g.calls)
	return g
}

// withoutPace is grants with their number of uses and no pace.
func withoutPace(grants []core.Grant) []core.Grant {
	out := slices.Clone(grants)
	for i := range out {
		out[i].RateMax, out[i].RateWindow = 0, ""
	}
	return out
}

// count is n of the calls as what they are, "2 waiting calls" or "1 of 4 waiting calls".
func (g GoingOn) count(n int, what string) string {
	if g.but != "" {
		what = "other " + what
	}
	all := howMany(g.total, g.more, what)
	if n < g.total {
		return fmt.Sprintf("%d of %s", n, all)
	}
	return all
}

// others is what keeps the rest of the calls once n of them went on, "" for nothing: the pace,
// which they can follow at or which has no room for more, or that there are uses for no more.
func (g GoingOn) others(n int) string {
	switch {
	case n < g.uses && g.pace != "":
		return fmt.Sprintf("; %d more can follow, %s", g.uses-n, g.pace)
	case n == g.uses && n < g.total && g.paced:
		return ", which is all there is room for, " + g.pace
	case n == g.uses && n < g.total:
		return ", which is all there are uses for"
	}
	return ""
}

// lines is head over the first of calls, a line for each since what is in one is as long as
// the agent made it, and how many more there are.
func lines(head string, calls []waits) string {
	const most = 3
	out := []string{head + ":"}
	for _, c := range calls[:min(len(calls), most)] {
		out = append(out, "  "+c.name)
	}
	if more := len(calls) - most; more > 0 {
		out = append(out, "  and "+strconv.Itoa(more)+" more")
	}
	return strings.Join(out, "\n")
}

// BeforePassphrase writes said to the terminal a passphrase is about to be asked for at, which
// is the last place to stop. On its rows (textclean.Rows), as the question of a waiting call
// is, since the records in it are an agent's.
func BeforePassphrase(w io.Writer, said string) {
	if said == "" {
		return
	}
	cols, _ := stdio.QuestionSize()
	waitline.Yield()
	fmt.Fprintln(w, textclean.Rows(charset.Shown(os.Getenv, textclean.Terminal(said)), cols, charset.ASCIIOnly(os.Getenv)))
}

const (
	// lookFor is how long After looks at the queue for the calls to leave it: ten looks of the
	// server that holds one, which asks its gate within one of them.
	lookFor   = 10 * consent.PollEvery
	lookEvery = consent.PollEvery / 4
)

// After is g once the grants stand: of the calls that are gone from the queue that they no
// longer wait, and of those that should be and are not a warning, with what to do.
//
// **Looked at, since goOn is another process's arithmetic.** The server that holds a call
// decides by the build of the plugin and the guard it started with, and a receipt that went by
// this machine's alone said "goes on now" of a call that ran out its time. A call that is gone
// may also have been given up by its client in between, so it is said to wait no longer and
// not to have run, which the agent record says.
//
// One that is left should have gone where the grants have had room for it at every look, by what
// is left of them then: which of the calls take the uses is not known before they do.
//
// Back soon when none that is left has room. ctx ends it for whoever reads no answer any
// more. Never under the lock of the queue, which each of the calls has to take.
func (g GoingOn) After(ctx context.Context) (GoingOn, []view.Error) {
	still, stay := g.calls, g.calls
	var full time.Time
	for end := time.Now().Add(lookFor); len(still) > 0; {
		waiting, err := consent.Pending()
		if err != nil {
			return GoingOn{}, nil
		}
		still, stay = waitingOf(still, waiting), waitingOf(stay, waiting)
		now := time.Now()
		if full.IsZero() {
			if stay = haveRoom(stay); len(stay) == 0 {
				full = now
			}
		} else if _, _, room := g.without(still); room >= g.atOnce || now.Sub(full) >= consent.PollEvery {
			// A call is off the queue a moment after its use is spent, as long as others hold
			// the lock of it. So there is one more look at least, and there are more while the
			// calls that are gone do not account for the uses.
			break
		}
		if len(still) == 0 || !now.Before(end) {
			break
		}
		select {
		case <-ctx.Done():
			return GoingOn{}, nil
		case <-time.After(lookEvery):
		}
	}
	left, gone, room := g.without(still)
	stuck := g.stuck(stay, still)
	g.calls = left
	g.said, g.bar = "", ""
	if gone > 0 {
		no, others := format.Plural(gone, "no longer waits", "no longer wait"), ""
		g.bar = " · " + g.count(gone, "call") + " " + no
		if room < gone {
			others = fmt.Sprintf("; there was room for %d of them", room)
			g.bar += fmt.Sprintf(", room for %d", room)
		}
		if len(stay) == 0 && (room == gone || room < g.uses) {
			others += g.others(room)
		}
		g.said = lines(g.count(gone, "call")+" that this covers "+no+others, left)
	}
	return g, stuck
}

// without is the requests of g that are not among still, how many calls that is, and how many of
// them the grants had room for: of these alone, and not as goOn has it, since they did not go in
// the order of the queue.
func (g GoingOn) without(still []waits) (left []waits, gone, room int) {
	left = slices.DeleteFunc(slices.Clone(g.calls), func(c waits) bool {
		return slices.ContainsFunc(still, func(o waits) bool { return o.id == c.id })
	})
	grants := g.grants
	for _, c := range left {
		n, rest := c.roomIn(grants)
		gone, room, grants = gone+c.calls, room+max(n, 1), rest
	}
	return left, gone, min(room, max(g.uses, 1))
}

// ofIssued is After for a refusal that leaves issued standing, the first of the grants, where
// writing the next failed: the lines to put under its message, "" for none.
//
// By those alone, and by the queue as it was before the first of them. What they let on can be
// gone from it by the time the next one fails, and a call that wants one that was not written
// waits as before. Nor is any call answered then, so the one that they were issued beside is one
// of those that wait, and nothing else tells the person that it went on.
//
// A call that should have gone on and still waits is not spoken of: it is in the queue for
// whoever looks, and a refusal has one hint, which is how to take back what stands.
func (g GoingOn) ofIssued(ctx context.Context, issued []core.Grant) string {
	went, _ := g.from.goOn("", issued).After(ctx)
	return went.under()
}

// Unanswered is ofIssued for an answer that could not be written once all the grants beside it
// stood. "" too where the call it was the answer to is the only one that is gone, which that
// refusal says itself.
//
// With that call among them otherwise, and not as the others beside it: it takes a use as each of
// them does, and of identical calls with a use for one nobody knows which of them had it.
//
// The others that should have gone on and still wait are named here, as on the receipt: every
// grant that was asked for stands, so nothing is issued again whose receipt would name them.
//
// unwritten says that the call was there to be answered and that writing the answer is what failed.
// What was in the way of that can be in theirs, since each of them is taken off the same queue, and
// they go on by themselves once it is not. So the client is to be connected again only where a
// server is known to be the reason (behind): with one that is fine, that only ends the calls.
func (g GoingOn) Unanswered(ctx context.Context, unwritten bool) string {
	all := g.from.goOn("", g.issuing)
	all.told = g.but
	went, stuck := all.After(ctx)
	said := went.under()
	if len(went.calls) == 1 && went.calls[0].id == g.but && went.calls[0].calls == 1 {
		said = ""
	}
	for _, w := range stuck {
		said += "\n" + w.Message
		if !unwritten || behind(g.issuing) {
			said += " — " + w.Hint
		}
	}
	return said
}

// under is Said for under a message.
func (g GoingOn) under() string {
	if g.said == "" {
		return ""
	}
	return "\n" + g.said
}

// waitingOf is which of calls are among waiting.
func waitingOf(calls []waits, waiting []consent.Request) []waits {
	return slices.DeleteFunc(slices.Clone(calls), func(c waits) bool {
		return !slices.ContainsFunc(waiting, func(q consent.Request) bool { return q.ID == c.id })
	})
}

// haveRoom is which of calls the grants that stand let on now, one after the other: none where
// those cannot be read.
func haveRoom(calls []waits) []waits {
	grants, verr := core.Load()
	if verr != nil {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(calls), func(c waits) bool {
		left, _, lets := c.spend(grants)
		grants = left
		return !lets
	})
}

// stuck is the warning about the calls that should have gone on and still wait, none for none:
// stay of them, and any of still can be one of those that did not.
//
// A warning and not a line of the receipt: the TUI opens an answer that has one as a page, and
// its footer has room for one line.
func (g GoingOn) stuck(stay, still []waits) []view.Error {
	told := func(c waits) bool { return c.id == g.told }
	stay, still = slices.DeleteFunc(slices.Clone(stay), told), slices.DeleteFunc(slices.Clone(still), told)
	if len(stay) == 0 {
		return nil
	}
	n := 0
	for _, c := range stay {
		n += max(c.room, 1)
	}
	what, sep, names := "call", ": ", make([]string, len(still))
	if g.but != "" {
		what = "other call"
	}
	if len(stay) < len(still) {
		sep = ", among "
	}
	for i, c := range still {
		names[i] = c.name
	}
	verr := view.Errorf("grant.still.waiting", "%s should have gone on with this and still %s%s%s",
		format.CountOf(n, what), format.Plural(n, "waits", "wait"), sep, few(names)).
		WithHint("reconnect the client that asked: its server goes by the plugins and the guard it started with. " +
			"`rta doctor` names a server that runs another build of rta")
	// All that was asked for is done, and it is about what a server makes of it.
	verr.Advisory = true
	return []view.Error{*verr}
}

// among reports whether g is one of grants, by what tells one grant from another.
func among(grants []core.Grant, g core.Grant) bool {
	return slices.ContainsFunc(grants, func(o core.Grant) bool {
		return o.Target == g.Target && o.Scope == g.Scope && o.Profile == g.Profile && o.Agent == g.Agent
	})
}
