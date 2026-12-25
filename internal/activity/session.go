package activity

import (
	"slices"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/internal/inorder"
)

// Session is one CLI session as its hooks reported it: who, where, when, and
// what it did, in order.
type Session struct {
	CLI, Via, ID string
	// Cwd and Model are the latest reported; Modes each permission mode the CLI
	// reported, once, in the order it first did.
	Cwd, Model    string
	Modes         []string
	Started, Last time.Time
	Ended         bool
	Turns, Calls  int
	// Failed counts the calls that failed, and Untold the ones whose CLI did
	// not say how they went (OutcomeEnded), which are not known to be either.
	Failed, Untold int
	Kinds          map[string]int
	// History is where the CLI writes its own history of the session, as it last
	// said.
	History  string
	Timeline []Entry
}

// Entry is one line of a session's timeline: a prompt, a call with how it
// ended, a turn's or the session's end, a subagent.
type Entry struct {
	At                                         time.Time
	Event, Tool, Kind, Subject, Title, Outcome string
	Agent, Reason                              string
	// Call is the CLI's id for the call, and Cwd, Model and Mode where and how it
	// ran, which a session keeps the latest of.
	Call, Cwd, Model, Mode string
	// Touched is what the call did, in the hook's words (Event.Touched): the
	// call's own, or its result's when the call was recorded without.
	Touched string
	// Answers are what the rules said before the call, one per rule that
	// answered, in the order the hook gave them.
	Answers []Answered
	Millis  int64
	// Ended is when a call's result came, zero while none has: the moment rta's
	// own record of a call to it is written, which is what joins the two
	// (builtin/agent). Millis says how long the CLI timed it, and not every CLI
	// does.
	Ended time.Time
}

// Answered is one rule's answer before a call: the rule's name, EventAsk or
// EventTell, and its words.
type Answered struct{ Rule, Kind, Said string }

// Asked says whether a rule asked the person about the call.
func (e Entry) Asked() bool {
	return slices.ContainsFunc(e.Answers, func(a Answered) bool { return a.Kind == EventAsk })
}

// ToldBy are the rules that told of the call, in the order they answered.
func (e Entry) ToldBy() []string {
	var out []string
	for _, a := range e.Answers {
		if a.Kind == EventTell {
			out = append(out, a.Rule)
		}
	}
	return out
}

// Unanswered says that no result came for the call: it was declined at its CLI's
// own prompt, cut short, or still runs. One an interrupt stopped is among them
// until its result says more: that it is over is known, and not that it ever ran.
func (e Entry) Unanswered() bool { return e.Event == EventCall && e.Ended.IsZero() }

// ReadInPart says the hook did not read the call to its end, so that Touched is
// what it found before that.
func (e Entry) ReadInPart() bool {
	return slices.Contains(strings.Fields(e.Touched), TouchedInPart)
}

// Told says whether rule told of the call.
func (e Entry) Told(rule string) bool { return slices.Contains(e.ToldBy(), rule) }

// liveFor is how long after it last spoke a session that never reported its
// end still counts as running.
const liveFor = 10 * time.Minute

// Live reports whether the session is still running: it has not ended and it
// spoke within the last ten minutes. A CLI killed without its end hook is
// closed by the silence.
func (s Session) Live(now time.Time) bool { return !s.Ended && now.Sub(s.Last) < liveFor }

// Sessions groups events by CLI and session, newest first. A call and the
// result with its id are one entry, at the call's time; a result with no call
// before it is an entry of its own (Copilot CLI reports no call id, and rta
// records only its results); a call never answered is left without an
// outcome unless an interrupt ended the turn it was made in. The rules' answers before a call
// are that call's: by its id, or, from Copilot CLI, which names none, they
// stand for the call — those of one moment, tool and subject being one
// call's — and the next result of the same tool and subject is its outcome.
// What the call touched is part of that likeness: the subject is a line, and
// two scripts that start alike are two calls.
// One whose call never ran stays a call with no outcome. A prompt reported
// before each model call (ReasonEachCall) that repeats the open turn's words is
// that turn's, neither counted nor shown again. An event that names no session
// belongs to none and is left out.
func Sessions(events []Event) []Session {
	type building struct {
		s    *Session
		open map[string]int // call id → index in the timeline
		// asked are the calls a rule answered with no id to find them by, by
		// what they are like (likeness), until a result of the same is theirs.
		asked map[string]int
		// words are the open turn's prompt title, and inTurn whether a turn
		// is open: a prompt seen and no turn end since.
		words  string
		inTurn bool
		// turn is where in the timeline the open turn begins, after the last
		// prompt or turn's end.
		turn int
	}
	byKey := map[string]*building{}
	var order []*building
	for _, e := range events {
		if e.Session == "" {
			continue
		}
		key := e.CLI + "\x00" + e.Session
		b := byKey[key]
		if b == nil {
			b = &building{s: &Session{CLI: e.CLI, Via: e.Via, ID: e.Session, Started: e.At, Kinds: map[string]int{}},
				open: map[string]int{}, asked: map[string]int{}}
			byKey[key] = b
			order = append(order, b)
		}
		s := b.s
		if e.At.Before(s.Started) {
			s.Started = e.At
		}
		if e.At.After(s.Last) {
			s.Last = e.At
		}
		if e.Cwd != "" {
			s.Cwd = e.Cwd
		}
		if e.Model != "" {
			s.Model = e.Model
		}
		if e.Mode != "" && !slices.Contains(s.Modes, e.Mode) {
			s.Modes = append(s.Modes, e.Mode)
		}
		if e.History != "" {
			s.History = e.History
		}
		// Resumed: a CLI carries on under the id the session had. A result or a
		// turn's end after it is the end's own, whose hook was the faster one.
		switch e.Event {
		case EventSessionStart, EventPrompt, EventCall:
			s.Ended = false
		}
		entry := Entry{At: e.At, Event: e.Event, Tool: e.Tool, Kind: e.Kind, Subject: e.Subject,
			Title: e.Title, Outcome: e.Outcome, Agent: e.Agent, Reason: e.Reason, Millis: e.Millis, Touched: e.Touched,
			Call: e.Call, Cwd: e.Cwd, Model: e.Model, Mode: e.Mode}
		switch e.Event {
		case EventPrompt:
			// The words decide with the open turn, so that a turn whose end
			// never arrived is not taken for the next one. With titles off
			// both are "", and the open turn alone decides.
			if e.Reason == ReasonEachCall && b.inTurn && e.Title == b.words {
				continue
			}
			s.Turns++
			b.words, b.inTurn, b.turn = e.Title, true, len(s.Timeline)
		case EventCall:
			entry.Outcome = ""
			if e.Call != "" {
				b.open[e.Call] = len(s.Timeline)
			}
		case EventAsk, EventTell:
			answer := Answered{Rule: e.Reason, Kind: e.Event, Said: e.Said}
			if i, ok := b.open[e.Call]; ok && e.Call != "" {
				s.Timeline[i].Answers = append(s.Timeline[i].Answers, answer)
				continue
			}
			// Copilot CLI's answers of one pre-call share its moment, its tool
			// and its subject: they are one call, which an earlier answer of
			// the same call at another moment is not.
			if i, ok := b.asked[likeness(e)]; ok && e.Call == "" && s.Timeline[i].At.Equal(e.At) {
				s.Timeline[i].Answers = append(s.Timeline[i].Answers, answer)
				continue
			}
			entry.Event, entry.Outcome, entry.Reason = EventCall, "", ""
			entry.Answers = []Answered{answer}
			if e.Call != "" {
				b.open[e.Call] = len(s.Timeline)
			} else {
				b.asked[likeness(e)] = len(s.Timeline)
			}
		case EventResult:
			i, ok := b.open[e.Call]
			if e.Call == "" {
				i, ok = b.asked[likeness(e)]
				delete(b.asked, likeness(e))
			}
			if ok {
				if s.Timeline[i].Outcome != OutcomeStopped {
					s.Timeline[i].Outcome = e.Outcome
				}
				s.Timeline[i].Millis = e.Millis
				s.Timeline[i].Ended = e.At
				if s.Timeline[i].Touched == "" {
					s.Timeline[i].Touched = e.Touched
				}
				delete(b.open, e.Call)
				continue
			}
			entry.Event, entry.Ended = EventCall, e.At
		case EventTurnEnd:
			b.inTurn = false
			if e.Reason == ReasonInterrupt {
				// Left open: the hook of a call's result can be slower than the
				// interrupt's, and what it says is still that call's. One of an
				// earlier turn was over before the interrupt, declined most often.
				for _, i := range b.open {
					if i >= b.turn {
						s.Timeline[i].Outcome = OutcomeStopped
					}
				}
			}
			b.turn = len(s.Timeline)
		case EventSessionEnd:
			s.Ended = true
		}
		s.Timeline = append(s.Timeline, entry)
	}
	out := make([]Session, 0, len(order))
	for _, b := range order {
		for _, entry := range b.s.Timeline {
			if entry.Event != EventCall {
				continue
			}
			b.s.Calls++
			b.s.Kinds[entry.Kind]++
			switch entry.Outcome {
			case OutcomeFailed:
				b.s.Failed++
			case OutcomeEnded:
				b.s.Untold++
			}
		}
		out = append(out, *b.s)
	}
	inorder.By(out, func(a, b Session) int { return b.Started.Compare(a.Started) })
	return out
}

// likeness is what an answer and the result of its call are paired by where
// the CLI names no call.
func likeness(e Event) string { return e.Tool + "\x00" + e.Subject + "\x00" + e.Touched }
