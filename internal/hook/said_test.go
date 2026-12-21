package hook

import (
	"fmt"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/config"
)

// One answer carries every rule's words, each where it is meant to be heard:
// the ask in the prompt, what is for the person in the message they read,
// and what is for the agent in its context.
func TestClaudeMergesEveryRulesWords(t *testing.T) {
	a := Answer{Says: []Said{
		{Rule: config.RuleOfTwo, Kind: AnswerAsk, Text: "Q", To: ToBoth},
		{Rule: config.RuleSecret, Kind: AnswerTell, Text: "S", To: ToPerson},
		{Rule: config.RuleDestructive, Kind: AnswerTell, Text: "D", To: ToPerson},
		{Rule: config.RuleNudge, Kind: AnswerTell, Text: "N", To: ToAgent},
		{Rule: config.RuleRTACommands, Kind: AnswerTell, Text: "R", To: ToBoth},
	}}
	reply := encodeClaude(a)
	inner := specific(t, reply)
	if inner["permissionDecision"] != "ask" || inner["permissionDecisionReason"] != "Q" {
		t.Fatalf("the ask is not the decision: %s", reply)
	}
	if got := decoded(t, reply)["systemMessage"]; got != "S\nD\nR" {
		t.Errorf("the person reads %q, want the secret, destructive and rta command words", got)
	}
	if got := inner["additionalContext"]; got != "N\nR" {
		t.Errorf("the agent reads %q, want the nudge and the rta command words", got)
	}

	a.ChecksOff = true
	reply = encodeClaude(a)
	if got := decoded(t, reply)["systemMessage"]; got != "Q\nS\nD\nR" {
		t.Errorf("with the checks off, the person reads %q, want the ask's words first", got)
	}
	if got := specific(t, reply)["additionalContext"]; got != "Q\nN\nR" {
		t.Errorf("with the checks off, the agent reads %q, want the ask's words first", got)
	}

	if reply := encodeClaude(Answer{Says: []Said{{Rule: config.RuleNudge, Kind: AnswerTell, Text: "N", To: ToAgent}}}); decoded(t, reply)["systemMessage"] != nil {
		t.Errorf("a word for the agent alone reached the person: %s", reply)
	}
}

// Copilot CLI and Antigravity show nothing a hook says before a call but its
// question: a tell there is in rta's views alone.
func TestCopilotAndAntigravityCarryOnlyTheAsk(t *testing.T) {
	tells := Answer{Says: []Said{{Rule: config.RuleSecret, Kind: AnswerTell, Text: "S", To: ToPerson}}}
	if got := encodeCopilot(tells); got != "" {
		t.Errorf("Copilot CLI was answered %q for a tell", got)
	}
	if got := encodeAntigravity(tells); got != "{}" {
		t.Errorf("Antigravity was answered %q for a tell", got)
	}
	asks := Answer{Says: append([]Said{{Rule: config.RuleOfTwo, Kind: AnswerAsk, Text: "Q", To: ToBoth}}, tells.Says...)}
	if m := decoded(t, encodeCopilot(asks)); m["permissionDecision"] != "ask" || m["permissionDecisionReason"] != "Q" {
		t.Errorf("Copilot CLI's ask: %v", m)
	}
	if m := decoded(t, encodeAntigravity(asks)); m["decision"] != "ask" || m["reason"] != "Q" {
		t.Errorf("Antigravity's ask: %v", m)
	}
}

// What was said once a session is kept for the session, newest first, up to
// a bound no session reaches by telling: one that does is told again of its
// oldest.
func TestGivenKeepsTheNewest(t *testing.T) {
	var s State
	for i := range maxGiven + 44 {
		s.give(givenKey(config.RuleSecret, fmt.Sprint(i)), stateNoon.Add(time.Duration(i)*time.Second))
	}
	if len(s.Given) != maxGiven {
		t.Fatalf("%d marks kept, want %d", len(s.Given), maxGiven)
	}
	if s.wasGiven(config.RuleSecret, "0") || !s.wasGiven(config.RuleSecret, fmt.Sprint(maxGiven+43)) {
		t.Error("the oldest mark was kept, or the newest dropped")
	}
	if s.wasGiven(config.RuleNudge, fmt.Sprint(maxGiven+43)) {
		t.Error("a mark of one rule counts for another")
	}
}
