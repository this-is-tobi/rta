package hook

// This file is the rules that tell before a call and never ask: what each
// fires on, who hears it, how often, and its words. Each sentence names the
// call it is about, as the record shapes it, and stays under 300 characters.

import (
	"github.com/this-is-tobi/rta/internal/activity"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/pkg/format"
)

// secretSays is the secret rule's words before a call that touches a secret,
// said to the person once a session for each file or command: what the
// agent read stays in its context, and hearing it again at every read would
// say nothing new. A call to rta's own server is never one — what rta
// reveals is its gates' decision, and its record keeps it.
func secretSays(s *State, c call) (Said, bool) {
	if s.Rules.Secret != config.RuleTell || c.rtas || c.reach&Secret == 0 || s.wasGiven(config.RuleSecret, c.subject) {
		return Said{}, false
	}
	return Said{Rule: config.RuleSecret, Kind: AnswerTell, To: ToPerson, Text: secretSaid(c.kind, c.subject),
		once: givenKey(config.RuleSecret, c.subject)}, true
}

func secretSaid(kind, subject string) string {
	return "rta · secret: this call touches a secret (" + kind + " · " + clip(subject, saidSubject, false) +
		"); what it shows the agent stays in its context for the rest of the session."
}

// rtaCommandSays is the rta_commands rule's words before a shell call to a
// command that decides what agents may do (rtaCommands), said to the person
// and the agent each time.
func rtaCommandSays(s *State, c call) (Said, bool) {
	if s.Rules.RTACommands != config.RuleTell || c.kind != activity.KindShell {
		return Said{}, false
	}
	command := rtaCommandOf(c.subject)
	if command == "" {
		return Said{}, false
	}
	return Said{Rule: config.RuleRTACommands, Kind: AnswerTell, To: ToBoth, Text: rtaCommandSaid(command, c.subject)}, true
}

// destructiveSays is the destructive rule's words before a shell call that
// destroys what cannot be given back (destructiveRules), said to the person
// each time: the agent has already chosen to run it, and the person is who
// can still stop it or knows to look.
func destructiveSays(s *State, c call) (Said, bool) {
	if s.Rules.Destructive != config.RuleTell || c.kind != activity.KindShell {
		return Said{}, false
	}
	does := c.place.destructiveOf(c.subject)
	if len(does) == 0 {
		return Said{}, false
	}
	return Said{Rule: config.RuleDestructive, Kind: AnswerTell, To: ToPerson, Text: destructiveSaid(does, c.subject)}, true
}

func destructiveSaid(does []string, subject string) string {
	return "rta · destructive: this " + format.And(does) + " (shell · " + clip(subject, saidSubject, false) + ")."
}

func rtaCommandSaid(command, subject string) string {
	return "rta · rta command: `" + command + "` decides what agents may do, so it is the person's to run, " +
		"not an agent's (shell · " + clip(subject, saidSubject, false) + ")."
}
