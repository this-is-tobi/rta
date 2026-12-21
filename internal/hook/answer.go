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
	"strings"
	"sync/atomic"
	"time"

	"github.com/this-is-tobi/rta/internal/activity"
	"github.com/this-is-tobi/rta/internal/config"
)

// RuleOfTwo is the rule's name, as the config, the command line and the record
// spell it.
const RuleOfTwo = "rule_of_two"

// What an answer does: AnswerAsk puts the question in the CLI's prompt, and
// AnswerTell says it to the person and the agent and lets the call run.
const (
	AnswerAsk  = "ask"
	AnswerTell = "tell"
)

// Answer is a rule's answer before a call; the zero Answer is no opinion.
type Answer struct {
	Rule, Kind, Said string
	// ChecksOff is a call the CLI runs with its own checks off (CLI.ModesOff).
	// Whether a CLI shows a hook's question in that mode is not documented
	// anywhere, so an ask then tells as well: the person and the agent hear
	// of it whichever way the CLI reads it.
	ChecksOff bool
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

// RuleDoes is what rule, a rule's setting, does in c.
func (c CLI) RuleDoes(rule string) string {
	switch {
	case c.Asks == nil || (rule != config.RuleAsk && rule != config.RuleTell):
		return DoesNothing
	case rule == config.RuleAsk && c.Asks.CanAsk:
		return DoesAsk
	case c.Asks.CanTell:
		return DoesTell
	}
	return DoesNote
}

// RuleLine is the install plan's sentence on what the rule of two, set to
// rule, does in c; "" when nothing.
func (c CLI) RuleLine(rule string) string {
	const send = "before a send that would complete the rule of two"
	switch c.RuleDoes(rule) {
	case DoesAsk:
		line := "asks you in its own prompt " + send
		if c.Asks.Unattended != "" {
			line += "; " + c.Asks.Unattended
		}
		return line
	case DoesTell:
		line := "tells you and the agent " + send
		if rule == config.RuleAsk {
			line += "; " + c.Label + " cannot ask a hook's question yet"
		}
		return line
	case DoesNote:
		return "marks a send that would complete the rule of two in rta's views; " + c.Label +
			" shows nothing a hook says before a call"
	}
	return ""
}

// decideRuleOfTwo is the rule of two's answer before a call that reached for
// r: a send outward, after untrusted input since the last yes, with a secret
// touched before or carried in the send itself.
func decideRuleOfTwo(s State, r Reach) Answer {
	if (s.RuleOfTwo != config.RuleAsk && s.RuleOfTwo != config.RuleTell) || r&Outbound == 0 || s.Untrusted == nil {
		return Answer{}
	}
	if s.Secret == nil && r&Secret == 0 {
		return Answer{}
	}
	kind := AnswerTell
	if s.RuleOfTwo == config.RuleAsk {
		kind = AnswerAsk
	}
	return Answer{Rule: RuleOfTwo, Kind: kind, Said: ruleOfTwoSaid(*s.Untrusted, s.Secret, time.Local)}
}

// TryRuleOfTwo is what the rule of two, set to rule, answers before a call
// that reaches r: in a session that took in untrusted input and touched a
// secret since the person last let a send through (primed), or in one that
// did neither. The legs it names are stand-ins, said as such, for a person
// trying a call: the hooks answer with the calls the session made.
func TryRuleOfTwo(rule string, r Reach, primed bool, now time.Time) Answer {
	s := State{RuleOfTwo: rule}
	if primed {
		s.Untrusted = &Leg{Kind: activity.KindWeb, Subject: "a page it read", At: now}
		s.Secret = &Leg{Kind: activity.KindRead, Subject: "a secret it read", At: now}
	}
	return decideRuleOfTwo(s, r)
}

// saidSubject is how many characters of a call's subject the answer quotes,
// so that the whole sentence stays under 300.
const saidSubject = 56

// ruleOfTwoSaid is the rule of two's sentence: what the session read, what
// secret it touched — nil when the secret is in the send itself — and when.
// It is what the person reads in the CLI's prompt, with nothing to look up.
func ruleOfTwoSaid(untrusted Leg, secret *Leg, loc *time.Location) string {
	leg := func(l Leg) string {
		return l.Kind + " · " + clip(l.Subject, saidSubject, false) + ", " + l.At.In(loc).Format("15:04")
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

func claudeAnswer(a Answer) claudeSpecific {
	out := claudeSpecific{HookEventName: "PreToolUse"}
	if a.Kind == AnswerAsk {
		out.PermissionDecision, out.PermissionDecisionReason = AnswerAsk, a.Said
	}
	if a.Kind == AnswerTell || a.ChecksOff {
		out.AdditionalContext = a.Said
	}
	return out
}

// encodeClaude is Claude Code's and Codex's reply: an ask is the permission
// decision, whose reason the prompt shows; a tell is a systemMessage to the
// person and additionalContext to the agent.
func encodeClaude(a Answer) string {
	out := struct {
		SystemMessage      string         `json:"systemMessage,omitempty"`
		HookSpecificOutput claudeSpecific `json:"hookSpecificOutput"`
	}{HookSpecificOutput: claudeAnswer(a)}
	if a.Kind == AnswerTell || a.ChecksOff {
		out.SystemMessage = a.Said
	}
	return jsonText(out)
}

// encodeCopilot is Copilot CLI's reply. Its hooks reference documents the
// decision at the top level and says nothing of a PascalCase hooks file,
// whose payloads are Claude Code's; the decision is given both ways, the same
// in each. A tell has nowhere to go before a call there: no reply.
func encodeCopilot(a Answer) string {
	if a.Kind != AnswerAsk {
		return ""
	}
	return jsonText(struct {
		PermissionDecision       string         `json:"permissionDecision"`
		PermissionDecisionReason string         `json:"permissionDecisionReason"`
		HookSpecificOutput       claudeSpecific `json:"hookSpecificOutput"`
	}{AnswerAsk, a.Said, claudeAnswer(Answer{Kind: AnswerAsk, Said: a.Said})})
}

// encodeAntigravity is Antigravity's reply: a decision and its reason, and the
// empty object that is no opinion for a tell, which has nowhere to go there.
func encodeAntigravity(a Answer) string {
	if a.Kind != AnswerAsk {
		return "{}"
	}
	return jsonText(struct {
		Decision string `json:"decision"`
		Reason   string `json:"reason"`
	}{AnswerAsk, a.Said})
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
