package hook

// This file is what a hook answers before a call when a rule is on: the
// person asked in the CLI's own prompt, or the person and the agent told. rta
// never refuses a call itself — a rule asks, and the person decides — so a
// CLI that turns an ask into a refusal where nobody can answer (Copilot CLI's
// autopilot, a print-mode run) does so by its own rule, which a machine that
// runs agents unattended answers by setting the rule to tell.

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/this-is-tobi/rta/internal/activity"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/textclean"
)

// What an answer does: AnswerAsk puts the question in the CLI's prompt, and
// AnswerTell says it to the person and the agent and lets the call run.
const (
	AnswerAsk  = "ask"
	AnswerTell = "tell"
)

// Audience is who a rule's words before a call are for.
type Audience uint8

const (
	// ToPerson is the person, in the message the CLI shows them.
	ToPerson Audience = 1 << iota
	// ToAgent is the agent, in the context the CLI hands it.
	ToAgent
	ToBoth = ToPerson | ToAgent
)

// Said is one rule's words before a call: the rule, AnswerAsk or AnswerTell,
// the words, and who they are for. Rule is "" for the one sentence that is no
// rule's: that the rules did not read the whole call (readInPart).
type Said struct {
	Rule, Kind, Text string
	To               Audience
	// once is the mark (givenKey) of words a rule says once a session, kept
	// only once the answer carrying them is printed: words the CLI never
	// received are said again at the next call. "" for words said each time.
	once string
}

// Answer is what the rules say before a call, in the order they decided it;
// the zero Answer is no opinion.
type Answer struct {
	Says []Said
	// ChecksOff is a call the CLI runs with its own checks off (CLI.ModesOff).
	// Whether a CLI shows a hook's question in that mode is not documented
	// anywhere, so an ask then tells as well: the person and the agent hear
	// of it whichever way the CLI reads it.
	ChecksOff bool
}

// Ask is the question in a, when a rule asks one.
func (a Answer) Ask() (Said, bool) {
	for _, s := range a.Says {
		if s.Kind == AnswerAsk {
			return s, true
		}
	}
	return Said{}, false
}

// told is a for a CLI that cannot ask: its question told to the person and
// the agent instead.
func (a Answer) told() Answer {
	says := slices.Clone(a.Says)
	for i := range says {
		if says[i].Kind == AnswerAsk {
			says[i].Kind, says[i].To = AnswerTell, ToBoth
		}
	}
	a.Says = says
	return a
}

// channels are a's words for the person and for the agent, a line each, in
// the order the rules said them. An ask is in neither — the prompt shows it —
// unless the CLI runs with its checks off.
func (a Answer) channels() (person, agent string) {
	var p, g []string
	for _, s := range a.Says {
		if s.Kind == AnswerAsk && !a.ChecksOff {
			continue
		}
		if s.To&ToPerson != 0 {
			p = append(p, s.Text)
		}
		if s.To&ToAgent != 0 {
			g = append(g, s.Text)
		}
	}
	return strings.Join(p, "\n"), strings.Join(g, "\n")
}

// Asking is how a CLI's hooks answer before a call.
type Asking struct {
	// Event is the CLI's pre-call event.
	Event string
	// Records says the pre-call is recorded as the call. Copilot CLI's is
	// not: its payloads carry no call id, so the result is the call (CLI's
	// comment says why), and the pre-call is there only to be answered.
	Records bool
	// CanAsk is false for a CLI that cannot put a hook's question in its
	// prompt (Codex parses an ask and runs the call): its asks are told.
	CanAsk bool
	// CanTell is a CLI that shows the person and the agent what a hook says
	// before a call; elsewhere a tell is in rta's views alone.
	CanTell bool
	// Unattended is what becomes of an ask where nobody can answer it, when
	// the CLI says.
	Unattended string
	// Encode is the reply that carries an answer, in the CLI's shape.
	Encode func(Answer) string
}

// What a rule does in a CLI, as `rta hook rules` and the install's plan say
// it.
const (
	DoesAsk     = "asks"
	DoesTell    = "tells"
	DoesNote    = "tells in rta's views only"
	DoesNothing = "off"
)

// DoesUnheard is the nudge in a CLI that shows the agent nothing a hook says
// before a call. The table it is a cell of names the CLI in its column, and
// the cell is short enough to keep the table a grid on a 100-column screen.
const DoesUnheard = "nothing: the agent cannot hear it"

// RuleDoes is what rule, set to value, does in c. The nudge is said to the
// agent alone, and is not kept for rta's views where the agent cannot hear
// it: it is the one rule that does nothing at all in such a CLI.
func (c CLI) RuleDoes(rule, value string) string {
	switch {
	case c.Asks == nil || (value != config.RuleAsk && value != config.RuleTell):
		return DoesNothing
	case rule == config.RuleNudge && !c.Asks.CanTell:
		return DoesUnheard
	case rule == config.RuleOfTwo && value == config.RuleAsk && c.Asks.CanAsk:
		return DoesAsk
	case c.Asks.CanTell:
		return DoesTell
	}
	return DoesNote
}

// tellLines are the install plan's words on a rule that tells: what it tells
// and to whom where the CLI shows it, and what rta's views keep where it does
// not. The nudge has no second: it is not kept where it cannot be heard.
var tellLines = map[string]struct{ tells, marks string }{
	config.RuleSecret: {"tells you before a call that touches a secret, once a session for each",
		"marks a call that touches a secret in rta's views"},
	config.RuleDestructive: {"tells you before a shell command that destroys what it cannot give back",
		"marks a command that destroys what it cannot give back in rta's views"},
	config.RuleRTACommands: {"tells you and the agent before an rta command that decides what agents may do, " +
		"which is yours to run", "marks an rta command that decides what agents may do in rta's views"},
	config.RuleNudge: {"tells the agent which of rta's tools do what a program it runs does, once a session " +
		"for each program", ""},
}

// RuleLine is the install plan's sentence on what rule, set to value, does in
// c; "" when nothing.
func (c CLI) RuleLine(rule, value string) string {
	does := c.RuleDoes(rule, value)
	if rule != config.RuleOfTwo {
		line := tellLines[rule]
		switch {
		case does == DoesTell:
			return line.tells
		case does == DoesNote && line.marks != "":
			return line.marks + "; " + c.Label + " shows nothing a hook says before a call"
		}
		return ""
	}
	const send = "before a send that would complete the rule of two"
	switch does {
	case DoesAsk:
		line := "asks you in its own prompt " + send
		if c.Asks.Unattended != "" {
			line += "; " + c.Asks.Unattended
		}
		return line
	case DoesTell:
		line := "tells you and the agent " + send
		if value == config.RuleAsk {
			line += "; " + c.Label + " cannot ask a hook's question yet"
		}
		return line
	case DoesNote:
		return "marks a send that would complete the rule of two in rta's views; " + c.Label +
			" shows nothing a hook says before a call"
	}
	return ""
}

// call is what the rules answer before a call: what it is as the record keeps
// it, which is all their words quote, the whole of it as it was sent, where it
// ran, what it was found to do, and whether the session's rta server offers
// the tools of a program it runs (nil where the agent cannot hear of them).
type call struct {
	kind, subject string
	sent          Sent
	place         Place
	judgement
	offers func(nudged) bool
}

// decide is every rule's answer before the call c in the session s, the
// rule of two first: its question leads the answer, and the rules that tell
// follow it, the person's own commands before what the call destroys or
// touches, and the word to the agent last. After them, where a rule had
// nothing to say of a call that was not read whole, comes that it was not.
func decide(s *State, c call) Answer {
	var a Answer
	if said, ok := ruleOfTwo(s, c.reach); ok {
		a.Says = append(a.Says, said)
	}
	for _, rule := range []func(*State, call) (Said, bool){rtaCommandSays, destructiveSays, secretSays, nudgeSays} {
		if said, ok := rule(s, c); ok {
			a.Says = append(a.Says, said)
		}
	}
	if said, ok := readInPart(s, c); ok {
		a.Says = append(a.Says, said)
	}
	return a
}

// ruleOfTwo is the rule of two's words before a call that reached for r: a
// send outward, after untrusted input since the last yes, with a secret
// touched before or carried in the send itself.
func ruleOfTwo(s *State, r Reach) (Said, bool) {
	rule := s.Rules.RuleOfTwo
	if (rule != config.RuleAsk && rule != config.RuleTell) || r&Outbound == 0 || s.Untrusted == nil {
		return Said{}, false
	}
	if s.Secret == nil && r&Secret == 0 {
		return Said{}, false
	}
	kind := AnswerTell
	if rule == config.RuleAsk {
		kind = AnswerAsk
	}
	return Said{Rule: config.RuleOfTwo, Kind: kind, Text: ruleOfTwoSaid(*s.Untrusted, s.Secret, time.Local), To: ToBoth}, true
}

// TryRules is what rules answer in c before a call of kind to subject, made
// in place, as the hooks would answer it at the session's first call: in a
// session that took in untrusted input and touched a secret since the person
// last let a send through (primed), or in one that did neither. The legs it
// names are stand-ins, said as such, for a person trying a call: the hooks
// answer with the calls the session made. The nudge reads c's servers and
// the plugins here, as the hook does.
func TryRules(c CLI, rules config.HookRules, kind, subject string, place Place, primed bool, now time.Time) Answer {
	s := State{Rules: rules}
	if primed {
		s.Untrusted = &Leg{Kind: activity.KindWeb, Subject: "a page it read", At: now}
		s.Secret = &Leg{Kind: activity.KindRead, Subject: "a secret it read", At: now}
	}
	sent := sentOf(kind, subject)
	return decide(&s, call{kind: kind, subject: subject, sent: sent, place: place, judgement: sent.judge(place),
		offers: offered(c, &s, place)})
}

// saidSubject is how many characters of a call's subject the answer quotes,
// so that the whole sentence stays under 300.
const saidSubject = 56

// quoted is a call's subject as a rule's words quote it.
//
// **Cleaned here, and not left to whoever draws it.** The record keeps what
// the CLI sent, and rta's own pages clean it on the way to a terminal; a
// rule's words go to another program instead, which prints them as it was
// handed them, and the agent chose what the subject holds. A sequence that
// clears the line would take the rule's sentence with it, and one that turns
// the text around would have the person read another command than the one
// they are told of. So it goes through the cleaning every page has, with a
// line break written out rather than obeyed, since the words of each rule are
// a line, and is cut only then: what was taken out is not counted against
// what is shown.
//
// What begins a sequence is written out too, before the cleaning. One that opens
// a string, a title's or a clipboard's, and never closes it takes the text after
// it along: `git reset --hard`, such a sequence and `; rm -rf ~` were quoted as
// a reset, with nothing to say that there was more of the call.
//
// A call without a subject is one whose payload was too large to read whole.
func quoted(subject string) string {
	if subject == "" {
		return "too large to quote"
	}
	return clip(textclean.Terminal(WrittenOut(subject)), saidSubject, false)
}

// WrittenOut is s, the subject of a call, for a person to read: with what a
// terminal or a message box starts a new line at, or goes back over this one at,
// written out, and what begins an escape sequence. A page's own cleaning takes a
// sequence out with the text it holds, a title's or a clipboard's, and a shell
// runs that text.
func WrittenOut(s string) string { return writtenOut.Replace(s) }

// writtenOut begins a sequence at the escape character, and at those of the C1
// controls that open one alone.
var writtenOut = strings.NewReplacer("\r", `\r`, "\n", `\n`, "\t", " ",
	"\u2028", `\u2028`, "\u2029", `\u2029`, "\x1b", `\x1b`,
	"\u0090", `\x90`, "\u0098", `\x98`, "\u009b", `\x9b`, "\u009d", `\x9d`, "\u009e", `\x9e`, "\u009f", `\x9f`)

// ruleOfTwoSaid is the rule of two's sentence: what the session read, what
// secret it touched — nil when the secret is in the send itself — and when.
// It is what the person reads in the CLI's prompt, with nothing to look up.
func ruleOfTwoSaid(untrusted Leg, secret *Leg, loc *time.Location) string {
	leg := func(l Leg) string {
		return l.Kind + " · " + quoted(l.Subject) + ", " + l.At.In(loc).Format("15:04")
	}
	if secret == nil {
		return "rta · rule of two: this send carries a secret, and the session read untrusted input before it (" +
			leg(untrusted) + "). Allow it only if you meant to."
	}
	return "rta · rule of two: this would send outward after the session read untrusted input (" + leg(untrusted) +
		") and touched a secret (" + leg(*secret) + "). Allow it only if you meant to."
}

// claudeSpecific is Claude Code's answer to a PreToolUse hook, which Codex
// reads too.
type claudeSpecific struct {
	HookEventName            string `json:"hookEventName"`
	PermissionDecision       string `json:"permissionDecision,omitempty"`
	PermissionDecisionReason string `json:"permissionDecisionReason,omitempty"`
	AdditionalContext        string `json:"additionalContext,omitempty"`
}

// claudeAnswer is the hookSpecificOutput of a: its question as the
// permission decision, and agent as the agent's context.
func claudeAnswer(a Answer, agent string) claudeSpecific {
	out := claudeSpecific{HookEventName: "PreToolUse", AdditionalContext: agent}
	if ask, ok := a.Ask(); ok {
		out.PermissionDecision, out.PermissionDecisionReason = AnswerAsk, ask.Text
	}
	return out
}

// encodeClaude is Claude Code's and Codex's reply: an ask is the permission
// decision, whose reason the prompt shows; what the rules tell is a
// systemMessage to the person and additionalContext to the agent, each rule's
// words on a line of their own.
func encodeClaude(a Answer) string {
	person, agent := a.channels()
	return jsonText(struct {
		SystemMessage      string         `json:"systemMessage,omitempty"`
		HookSpecificOutput claudeSpecific `json:"hookSpecificOutput"`
	}{person, claudeAnswer(a, agent)})
}

// encodeCopilot is Copilot CLI's reply. Its hooks reference documents the
// decision at the top level and says nothing of a PascalCase hooks file,
// whose payloads are Claude Code's; the decision is given both ways, the same
// in each. A tell has nowhere to go before a call there: no reply.
func encodeCopilot(a Answer) string {
	ask, ok := a.Ask()
	if !ok {
		return ""
	}
	return jsonText(struct {
		PermissionDecision       string         `json:"permissionDecision"`
		PermissionDecisionReason string         `json:"permissionDecisionReason"`
		HookSpecificOutput       claudeSpecific `json:"hookSpecificOutput"`
	}{AnswerAsk, ask.Text, claudeAnswer(Answer{Says: []Said{ask}}, "")})
}

// encodeAntigravity is Antigravity's reply: a decision and its reason, and the
// empty object that is no opinion for a tell, which has nowhere to go there.
func encodeAntigravity(a Answer) string {
	ask, ok := a.Ask()
	if !ok {
		return "{}"
	}
	return jsonText(struct {
		Decision string `json:"decision"`
		Reason   string `json:"reason"`
	}{AnswerAsk, ask.Text})
}

func jsonText(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if enc.Encode(v) != nil {
		return ""
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// verdict carries a pre-call's answer from the goroutine that decides it to
// the one that prints it, which gives up at the receiver's deadline. Exactly
// one of the two wins: an answer given up is never kept, since its call's
// result would read as a yes nobody gave, and one kept is always printed.
type verdict struct {
	gate  atomic.Int32 // 0 open, 1 answered, 2 given up
	reply atomic.Pointer[string]
}

// answer offers reply, and says whether it will be printed.
func (v *verdict) answer(reply string) bool {
	v.reply.Store(&reply)
	return v.gate.CompareAndSwap(0, 1)
}

// giveUp closes the verdict, and answers the reply it holds when one came
// first.
func (v *verdict) giveUp() (string, bool) {
	if v.gate.CompareAndSwap(0, 2) {
		return "", false
	}
	return *v.reply.Load(), true
}

// errAbandoned is an update given up because the answer it would have kept
// was never printed: the hook ran out of time first.
var errAbandoned = errors.New("the hook gave up before its answer")
