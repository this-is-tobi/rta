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
// reveals is its gates' decision, and its record keeps it — since it is not
// judged (Sent.judge).
func secretSays(s *State, c call) (Said, bool) {
	if s.Rules.Secret != config.RuleTell || c.reach&Secret == 0 {
		return Said{}, false
	}
	what := c.sent.mark(c.place)
	if s.wasGiven(config.RuleSecret, what) {
		return Said{}, false
	}
	return Said{Rule: config.RuleSecret, Kind: AnswerTell, To: ToPerson, Text: secretSaid(c.kind, c.subject),
		once: givenKey(config.RuleSecret, what)}, true
}

func secretSaid(kind, subject string) string {
	return "rta · secret: this call touches a secret (" + kind + " · " + quoted(subject) +
		"); what it shows the agent stays in its context for the rest of the session."
}

// rtaCommandSays is the rta_commands rule's words before a shell call to a
// command that decides what agents may do (rtaCommands), said to the person
// and the agent each time.
func rtaCommandSays(s *State, c call) (Said, bool) {
	if s.Rules.RTACommands != config.RuleTell || c.kind != activity.KindShell {
		return Said{}, false
	}
	command := rtaCommandOf(c.commands)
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
	if len(c.destroys) == 0 {
		return Said{}, false
	}
	return Said{Rule: config.RuleDestructive, Kind: AnswerTell, To: ToPerson, Text: destructiveSaid(c.destroys, c.subject)}, true
}

// readInPart is what the person is told of a call the rules did not read to its
// end, where a rule that is on found nothing in what was read: its silence
// means less than it does elsewhere. A rule that did find something has said
// so, and one that nothing in the rest could set off — the rule of two in a
// session that took in no untrusted input, a shell's rules on a file — has
// nothing to leave open.
//
// The agent is not told. It wrote the call, and hearing where the reading
// stops is worth nothing to one that means well.
func readInPart(s *State, c call) (Said, bool) {
	if !c.partial {
		return Said{}, false
	}
	sends := s.Untrusted != nil && (c.reach&Outbound == 0 || s.Secret == nil && c.reach&Secret == 0)
	inShell := c.kind == activity.KindShell
	open := s.Rules.Secret == config.RuleTell && c.reach&Secret == 0 ||
		(s.Rules.RuleOfTwo == config.RuleAsk || s.Rules.RuleOfTwo == config.RuleTell) && sends ||
		s.Rules.Destructive == config.RuleTell && inShell && len(c.destroys) == 0 ||
		s.Rules.RTACommands == config.RuleTell && inShell && rtaCommandOf(c.commands) == ""
	if !open {
		return Said{}, false
	}
	return Said{Kind: AnswerTell, To: ToPerson, Text: readInPartSaid(c.kind, c.subject)}, true
}

func readInPartSaid(kind, subject string) string {
	return "rta · read in part: the rules did not follow this call to its end (" + kind + " · " + quoted(subject) +
		"), so what they do not mention may still be in it."
}

// rulesUnread is what the person is told before a call of a session whose
// configuration does not read: a rule they set to hear from says nothing, and its
// silence reads as nothing to say. Once, however the file changes while it goes
// on not reading, and again when it was mended and broke once more (readRules).
//
// Not the agent, which needs no word that nothing watches its calls.
func rulesUnread(s *State) (Said, bool) {
	if _, told := s.Given[rulesUnreadMark]; told || s.Unread == "" {
		return Said{}, false
	}
	return Said{Kind: AnswerTell, To: ToPerson, Text: rulesUnreadSaid(s), once: rulesUnreadMark}, true
}

// rulesUnreadMark is the mark of rulesUnread's words, in the place of a rule's.
const rulesUnreadMark = "rules unread"

// rulesUnreadSaid is by what s had read before the file stopped reading: nothing, rules, or a
// file with none of them on, which a session does not go on with rules from.
func rulesUnreadSaid(s *State) string {
	what := "your configuration does not read, so none of rta's rules is on in this session"
	switch {
	case s.Rules.AnyOn():
		what = "your configuration does not read any more, so this session goes on with the rules it read before, " +
			"and a new one has none"
	case s.Print != "":
		what = "your configuration does not read. No rule of rta's was on when this session last read it, " +
			"so none is now"
	}
	return "rta · rules: " + what + ". `rta config check` says why."
}

func destructiveSaid(does []string, subject string) string {
	return "rta · destructive: this " + format.And(does) + " (shell · " + quoted(subject) + ")."
}

func rtaCommandSaid(command, subject string) string {
	return "rta · rta command: `" + command + "` decides what agents may do, so it is the person's to run, " +
		"not an agent's (shell · " + quoted(subject) + ")."
}
