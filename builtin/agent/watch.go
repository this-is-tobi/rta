package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/signal"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/this-is-tobi/rta/builtin/internal/agentcall"
	"github.com/this-is-tobi/rta/internal/clock"
	"github.com/this-is-tobi/rta/internal/consent"
	"github.com/this-is-tobi/rta/internal/inorder"
	"github.com/this-is-tobi/rta/internal/lockdown"
	"github.com/this-is-tobi/rta/internal/notify"
	operatorid "github.com/this-is-tobi/rta/internal/operator"
	"github.com/this-is-tobi/rta/internal/shutdown"
	"github.com/this-is-tobi/rta/internal/stdio"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Watch stays at a terminal and puts to the person each call that waits on one remote
// server, under one unlock of the operator key.
//
// Every look at that queue and every answer costs the passphrase otherwise, and nothing says
// that a call waits there: a server rings its own desktop, and a call that nobody sees within
// its minute and a half is refused.
//
// **The key is unlocked for as long as this runs and not a moment longer.** It is in the
// memory of a process the person sees, started for this and closed by them or by For, and
// goes with it: no other command finds it, on disk or behind a socket. So the bound is of the
// process and there is nothing to lock again. While it is open, whatever can type into its
// terminal can answer as the operator, which is why For has a ceiling.
//
// Each call is still shown and answered by itself, over the digest of what was shown. There
// is no yes for several.
type Watch struct {
	Server string
	// For is how long it stays open, a laptop's sleep included (internal/clock).
	For time.Duration
	// Notify rings the desktop too, and not the terminal alone.
	Notify bool
	// Show draws the whole of a call whose card cuts it, where the questions are put.
	Show func(view.View)
}

// console is the terminal a watch asks at, apart so that a test can be the person.
type console struct {
	out io.Writer
	// read is the next line typed, for as long as the context lasts, and drop forgets what
	// was typed and is not read.
	read func(context.Context) (string, error)
	drop func() error
	now  func() time.Time
}

// Variables so that a test need not wait: how often the queue is looked at, how long a card
// is up before it can be answered, how long where it took the place of one that went, and how
// often the clock is looked at.
var (
	watchEvery  = 3 * time.Second
	watchSettle = 500 * time.Millisecond
	watchTaken  = 2 * time.Second
	watchTick   = time.Second
)

// watchMost is how many calls a server may list. One keeps consent.MaxParked, and a release
// with room for more is still far from this: what lists as many is not a queue, and naming
// each entry of it to the person is all that a watch would do until its end.
//
// watchNotes is how many notes wait for a question to be over, and watchWide how many
// characters one has: enough for an error with what to do about it.
const (
	watchMost  = 64
	watchNotes = 20
	watchWide  = 600
)

// Run asks for the passphrase and watches until the person closes it, For is over or the
// server refuses. What it returns is the receipt.
func (w Watch) Run(ctx context.Context) (view.View, *view.Error) {
	client, verr := openRemote(plugin.NewRequest(nil, false, false).WithSurface(plugin.SurfaceCLI), w.Server)
	if verr != nil {
		return nil, verr
	}
	return w.at(ctx, client, console{out: os.Stderr, read: stdio.ReadLine, drop: stdio.DropTyped, now: time.Now})
}

func (w Watch) at(ctx context.Context, client operatorid.Client, at console) (view.View, *view.Error) {
	ctx, stop := context.WithCancel(ctx)
	first := lookAt(ctx, client)
	if first.verr != nil {
		stop()
		return nil, first.verr
	}
	s := &watching{Watch: w, console: at, client: client, looks: make(chan look),
		seen: map[string]bool{}, settled: map[string]bool{}, named: map[string]bool{},
		unsure: map[string]time.Time{}}
	s.began = s.now()
	s.until = s.began.Add(w.For)
	s.client.Still = s.over
	// A process that ctrl+z puts aside does not look at the clock, and would hold the key for
	// as long as it is forgotten there. Not given back: the process ends with the watch.
	signal.Ignore(syscall.SIGTSTP)
	defer func() { stop(); s.finish() }()
	s.say(fmt.Sprintf("Watching %s until %s. ctrl+c closes it, and nothing stays unlocked.\n", w.Server, format.ClockAt(s.until, s.began)))
	if verr := s.take(ctx, first); verr != nil {
		return nil, verr
	}
	s.beside.Go(func() { s.poll(ctx) })
	s.beside.Go(func() { s.alarm(ctx, stop) })
	for end := false; !end && !s.ended(ctx); {
		var verr *view.Error
		if len(s.waiting) > 0 {
			end, verr = s.ask(ctx, s.waiting[0])
		} else {
			_, _, verr = s.next(ctx, nil)
		}
		if verr != nil {
			return nil, verr
		}
	}
	if s.over() != nil {
		s.note("closed after " + format.Duration(s.For) + ", so that the key does not stay unlocked")
	}
	return s.receipt(), nil
}

// over is why nothing is signed any more, once the time of the watch is up.
//
// **Asked between the challenge and the signature too** (operatorid.Client.Still). A server
// takes as long as it likes over a challenge and a laptop may sleep in between, and an answer
// that was typed in time went out an hour after the end.
func (s *watching) over() *view.Error {
	if !clock.Reached(s.until, s.now()) {
		return nil
	}
	return view.Errorf("agent.watch.over", "the watch of %s is over", s.Server)
}

// ended is whether the watch has come to its end or was closed.
func (s *watching) ended(ctx context.Context) bool { return ctx.Err() != nil || s.over() != nil }

// alarm looks at the clock, and stops what is under way once the time is up: a question, a
// look, or an answer that a server does not get on with.
func (s *watching) alarm(ctx context.Context, stop context.CancelFunc) {
	for s.over() == nil {
		select {
		case <-ctx.Done():
			return
		case <-time.After(watchTick):
		}
	}
	stop()
}

// finish waits for what runs beside the questions, which ctx has ended, and not for a desktop
// that does not take its notification back: a ctrl+c has three seconds to be heard
// (internal/app's signalGrace).
func (s *watching) finish() {
	done := make(chan struct{})
	go func() { s.beside.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
	}
}

// look is one look at a server's queue.
type look struct {
	// began is when it was asked for: the list is no older than that, and may be no newer.
	began time.Time
	list  operatorid.ConsentList
	verr  *view.Error
}

func lookAt(ctx context.Context, client operatorid.Client) (l look) {
	l.began = time.Now()
	l.verr = client.Call(ctx, operatorid.VerbConsentList, nil, &l.list)
	return l
}

// watching is a Watch that runs.
type watching struct {
	Watch
	console
	client       operatorid.Client
	looks        chan look
	began, until time.Time

	// waiting is what the last look found that nobody has answered here, the one that runs
	// out first ahead.
	waiting []consent.Request
	// seen are the ids that were waiting before, settled those that are not asked about again
	// (answered, left, refused, or gone), and named those that cannot be answered and were
	// said to be. Each of what the last look listed and of no other: a server that names new
	// ones on every look would fill the memory of a watch that is open for hours.
	seen, settled, named map[string]bool
	// unsure is when an answer to an id may have gone astray. A look that was on its way by
	// then lists the call as it was before the answer.
	unsure map[string]time.Time
	// away is that the last look did not reach the server.
	away                   bool
	came, approved, denied int

	// asking holds a note back until the question it would be written into is over, and
	// unsaid counts those that there were too many of.
	asking bool
	later  []string
	unsaid int
	// taken is that the card before this one was taken away under the person's hands.
	taken bool

	// quiet takes the notification that is up away, and rung counts them.
	quiet context.CancelFunc
	rung  int
	// beside is what runs beside the questions, none of which outlives the watch.
	beside sync.WaitGroup
}

// poll looks at the queue until ctx ends.
func (s *watching) poll(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(watchEvery):
		}
		select {
		case <-ctx.Done():
			return
		case s.looks <- lookAt(ctx, s.client):
		}
	}
}

// happened is what a watch waited for.
type happened int

const (
	looked happened = iota
	typed
	closed
)

// line is what the person typed, or why there is none.
type line struct {
	text string
	err  error
}

// next waits for one thing to happen: another look, a line on typing, or the end.
//
// The end comes before the line: a laptop that slept with a card up wakes with it long past,
// and what is typed at it then answers nothing.
func (s *watching) next(ctx context.Context, typing <-chan line) (got line, what happened, verr *view.Error) {
	var l look
	select {
	case <-ctx.Done():
	case got = <-typing:
		what = typed
	case l = <-s.looks:
	}
	switch {
	case s.ended(ctx):
		return line{}, closed, nil
	case what == looked:
		return line{}, looked, s.take(ctx, l)
	}
	return got, typed, nil
}

// unheard are the failures that say nothing of the operator or the call: the way to the
// server broke, or something in front of it answered. Any other is the server's own word.
var unheard = []string{"core.operator.unreachable", "core.operator.protocol", "core.operator.unanswered"}

// take is what a look changes. A server that is away is said once and looked for again, since
// a watch that ends with nobody at the screen is the one that misses the next call. A refusal
// ends it: the server records every one, and answers no later look otherwise.
func (s *watching) take(ctx context.Context, l look) *view.Error {
	if l.verr != nil {
		if !slices.Contains(unheard, l.verr.Code) {
			return l.verr
		}
		if !s.away && ctx.Err() == nil {
			s.note(l.verr.Message + " — trying again")
		}
		s.away = true
		return nil
	}
	if s.away {
		s.away = false
		s.note(s.Server + " answers again")
	}
	if n := len(l.list.Waiting) + len(l.list.Tampered); n > watchMost {
		return view.Errorf("agent.watch.flood", "%s lists %d calls that wait, where an rta server keeps %d at most", s.Server, n, consent.MaxParked).
			WithHint("whatever wrote them there is not a person's to answer one by one: look at that machine before you answer anything of it")
	}
	s.forget(l.list)
	if bad := s.unnamed(l.list.Tampered); len(bad) > 0 {
		s.note(tamperedNote(bad, s.Server, plugin.SurfaceCLI.CapabilityName("audit.doctor")))
	}
	s.waiting = s.waiting[:0]
	fresh := false
	for _, r := range l.list.Waiting {
		if s.settled[r.ID] || l.began.Before(s.unsure[r.ID]) {
			continue
		}
		if _, verr := boundDigest(r, s.Server); verr != nil {
			if len(s.unnamed([]string{r.ID})) > 0 {
				s.fault(verr)
			}
			continue
		}
		if !s.seen[r.ID] {
			s.seen[r.ID], fresh = true, true
			s.came++
		}
		s.waiting = append(s.waiting, r)
	}
	inorder.By(s.waiting, func(a, b consent.Request) int { return a.Deadline.Compare(b.Deadline) })
	switch {
	case fresh:
		s.ring(ctx)
	case len(s.waiting) == 0:
		s.hush()
	}
	return nil
}

// forget drops what is known of the ids that list has no more.
func (s *watching) forget(list operatorid.ConsentList) {
	listed := map[string]bool{}
	for _, r := range list.Waiting {
		listed[r.ID] = true
	}
	for _, id := range list.Tampered {
		listed[id] = true
	}
	for _, known := range []map[string]bool{s.seen, s.settled, s.named} {
		maps.DeleteFunc(known, func(id string, _ bool) bool { return !listed[id] })
	}
	maps.DeleteFunc(s.unsure, func(id string, _ time.Time) bool { return !listed[id] })
}

// unnamed is those of ids that were not said to be unanswerable, which they are from here on.
func (s *watching) unnamed(ids []string) (fresh []string) {
	for _, id := range ids {
		if !s.named[id] {
			s.named[id] = true
			fresh = append(fresh, id)
		}
	}
	return fresh
}

// ring says that a call came in, one note for all that wait.
//
// The note names the server as this machine does and nothing the server sent: it is read on a
// lock screen, and what an agent wrote stays in the terminal, which cleans it (ringDoorbell in
// internal/mcp has the reasons).
func (s *watching) ring(ctx context.Context) {
	fmt.Fprint(s.out, "\a")
	if !s.Notify {
		return
	}
	s.hush()
	ctx, s.quiet = context.WithCancel(ctx)
	s.rung++
	note := notify.Note{
		Title: "rta — an agent is waiting",
		Body:  "a call on " + s.Server + " needs your answer, in the terminal that watches it",
		TTL:   time.Until(s.waiting[0].Deadline),
		// Apart from the one before it, which is still being taken away.
		Group: fmt.Sprintf("rta-watch-%d-%d", os.Getpid(), s.rung),
	}
	s.beside.Go(func() { _ = notify.Ring(ctx, note) })
}

// hush takes the notification away.
func (s *watching) hush() {
	if s.quiet != nil {
		s.quiet()
		s.quiet = nil
	}
}

const watchPrompt = "  y approve once · n deny · s show the whole call · Enter leave it waiting: "

// ask puts r to the person until it is answered, left, or waits no longer. end is that the
// watch is over.
func (s *watching) ask(ctx context.Context, r consent.Request) (end bool, verr *view.Error) {
	s.asking = true
	defer func() { s.asking = false; s.catchUp() }()
	s.say("\n" + s.card(r))
	for {
		got, what, verr := s.question(ctx, r)
		switch {
		case verr != nil || what == closed:
			return true, verr
		case what == looked:
			// One the last look did not have at all may have been missed by it, and is
			// asked about again if it comes back. One that is another call by now is not.
			if slices.ContainsFunc(s.waiting, func(w consent.Request) bool { return w.ID == r.ID }) {
				s.settle(r)
			}
			s.taken = true
			s.note(agentcall.Named(r.Cap, r.Scopes) + " waits no longer: it ran out, somebody else answered it, or the agent gave it up")
			return false, nil
		case errors.Is(got.err, io.EOF):
			return true, nil
		case got.err != nil:
			return true, view.Errorf("agent.watch.read", "reading your answer: %v", got.err)
		}
		switch strings.ToLower(strings.TrimSpace(got.text)) {
		case "y", "yes":
			s.answer(ctx, r, true)
			return false, nil
		case "n", "no":
			s.answer(ctx, r, false)
			return false, nil
		case "":
			s.settle(r)
			s.note("left waiting: `" + plugin.SurfaceCLI.Call("agent.approve", plugin.Arg{Name: "id", Value: r.ID, Positional: true},
				plugin.Arg{Name: "server", Value: s.Server}) + "` still answers it, until it runs out")
			return false, nil
		case "s", "show":
			s.Show(showView(plugin.SurfaceCLI, r, false, s.Server, true))
			// Again, since the page ends in what an agent wrote: as many empty lines as
			// the screen has rows, and a card of its own, would stand over the question.
			s.say("\n" + s.card(r))
		}
	}
}

// card is the call as `agent approve` shows it, with how long it still waits and how many
// wait behind it.
func (s *watching) card(r consent.Request) string {
	card := cardWith(r, false, false, s.Server, "`s` below")
	if left := time.Until(r.Deadline); left > 0 {
		card += cardRow("runs out", "in "+format.Left(left)) + "\n"
	}
	if n := len(s.waiting) - 1; n > 0 {
		card += cardRow("behind it", format.Count(n, "more call waits", "more calls wait")) + "\n"
	}
	return card
}

// question asks once, and returns with the line that was typed, or once r waits no longer
// (looked) or the watch is over (closed).
//
// **Nothing typed before the card was up answers it.** A yes to the card before this one, sent
// twice, or a word meant for another window would approve a call nobody has read: so the card
// stands for a moment, and what is on the line by then is forgotten. It stands for longer
// where the card before it was taken away, which an agent can do that gives one call up for
// another as the person reaches for y.
func (s *watching) question(ctx context.Context, r consent.Request) (got line, what happened, verr *view.Error) {
	stands := watchSettle
	if s.taken {
		stands, s.taken = watchTaken, false
	}
	select {
	case <-ctx.Done():
		return line{}, closed, nil
	case <-time.After(stands):
	}
	if err := s.drop(); err != nil {
		return line{}, closed, view.Errorf("agent.watch.read", "clearing what was typed before the question: %v", err)
	}
	defer shutdown.PromptingWithContext()()
	fmt.Fprint(s.out, onRows(watchPrompt))
	reading, giveUp := context.WithCancel(ctx)
	defer giveUp()
	typing := make(chan line, 1)
	go func() {
		defer close(typing)
		text, err := s.read(reading)
		typing <- line{text, err}
	}()
	for {
		got, what, verr = s.next(ctx, typing)
		if verr == nil && what == looked && s.waits(r) {
			continue
		}
		if what != typed {
			// The read ends before the next question's begins, and a line it brought is
			// for a call that is not there, or came too late (next).
			giveUp()
			for range typing {
			}
		}
		if what != typed || got.err != nil {
			fmt.Fprintln(s.out)
		}
		return got, what, verr
	}
}

// waits is whether r is still what the server has under its id.
func (s *watching) waits(r consent.Request) bool {
	return slices.ContainsFunc(s.waiting, func(w consent.Request) bool { return w.ID == r.ID && w.Digest == r.Digest })
}

// settle takes r off what is asked about, for good.
func (s *watching) settle(r consent.Request) {
	s.settled[r.ID] = true
	s.unask(r)
}

// unask takes r off what is asked about until a look finds it waiting.
func (s *watching) unask(r consent.Request) {
	s.waiting = slices.DeleteFunc(s.waiting, func(w consent.Request) bool { return w.ID == r.ID })
	if len(s.waiting) == 0 {
		s.hush()
	}
}

// answer sends the person's answer and says what became of it. One that may not have arrived
// is asked about again once a later look finds that the call still waits; one the server refuses
// would be refused again; and one that the end overtook is said not to have gone out.
func (s *watching) answer(ctx context.Context, r consent.Request, allow bool) {
	digest, verr := boundDigest(r, s.Server)
	var out operatorid.AnswerOutcome
	if verr == nil {
		verr = s.client.Call(ctx, operatorid.VerbConsentAnswer, operatorid.AnswerSpec{ID: r.ID, Digest: digest, Allow: allow}, &out)
	}
	if verr != nil {
		if verr.Code == "agent.watch.over" || verr.Code == "core.operator.unreachable" && s.ended(ctx) {
			s.note("your answer to " + agentcall.Named(r.Cap, r.Scopes) + " was not sent, since the watch was closed first: the call waits on, until it runs out")
			return
		}
		s.fault(verr)
		if slices.Contains(unheard, verr.Code) {
			s.unsure[r.ID] = time.Now()
			s.unask(r)
		} else {
			s.settle(r)
		}
		return
	}
	s.settle(r)
	what := agentcall.Named(out.Cap, out.Scopes)
	if !allow {
		s.denied++
		s.note("denied " + what + ", on " + s.Server)
		return
	}
	s.approved++
	s.note("approved " + what + once + ", on " + s.Server)
	there := func(l lockdown.Lock) string { return l.LiftOn(plugin.SurfaceCLI, s.Server, s.client.URL) }
	for _, w := range lockedWarnings(plugin.SurfaceCLI, out.Locks, there) {
		s.note(w.Message)
	}
}

// receipt is what a watch that ended says it did.
func (s *watching) receipt() view.View {
	calls := func(n int) string { return format.Count(n, "call", "calls") }
	return view.KeyValue{Pairs: []view.Pair{
		{Key: "watched", Value: s.Server},
		{Key: "approved", Value: calls(s.approved)},
		{Key: "denied", Value: calls(s.denied)},
		{Key: "not answered", Value: calls(s.came - s.approved - s.denied)},
	}}
}

// say writes text where the questions are put: cleaned, since most of it is what a server or
// an agent sent, and on the rows of the terminal.
func (s *watching) say(text string) { fmt.Fprint(s.out, onRows(textclean.Terminal(text))) }

// note says text on a line of its own with the time before it, since a person comes back to
// this screen to read what happened: at once, or after the question that is open.
//
// One line whatever a server put in it, or a line of its text would begin where a note does.
func (s *watching) note(text string) {
	text = format.Clip(strings.NewReplacer("\r", " ", "\n", " ").Replace(text), watchWide)
	s.later = append(s.later, s.now().Local().Format("15:04")+"  "+text+"\n")
	if len(s.later) > watchNotes {
		s.later = s.later[1:]
		s.unsaid++
	}
	if !s.asking {
		s.catchUp()
	}
}

// catchUp says the notes that waited for a question to be over, the last of them where there
// are too many to read.
func (s *watching) catchUp() {
	if s.unsaid > 0 {
		s.say("       " + format.Count(s.unsaid, "earlier note is", "earlier notes are") + " left out\n")
	}
	for _, note := range s.later {
		s.say(note)
	}
	s.later, s.unsaid = nil, 0
}

// fault is note for what went wrong, with what to do about it.
func (s *watching) fault(verr *view.Error) {
	text := verr.Message
	if verr.Hint != "" {
		text += " — " + verr.Hint
	}
	s.note(text)
}
