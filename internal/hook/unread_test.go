package hook

import (
	"os"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/activity"
	"github.com/this-is-tobi/rta/internal/config"
)

// broken is a configuration whose rules cannot be read: the rule is there, and
// a line further on does not parse.
const broken = "hooks:\n  rules:\n    rule_of_two: ask\n  keep: [\n"

func (s *ruled) write(text string) {
	s.t.Helper()
	if err := os.WriteFile(s.cfg, []byte(text), 0o600); err != nil {
		s.t.Fatal(err)
	}
}

// toldPerson is what reply tells the person before a call that goes on: nothing
// of it reaches the agent, and it decides nothing.
func toldPerson(t *testing.T, reply string) string {
	t.Helper()
	if reply == "" {
		return ""
	}
	inner := specific(t, reply)
	if inner["permissionDecision"] != nil || inner["additionalContext"] != nil {
		t.Errorf("the reply %q is more than a word to the person", reply)
	}
	said, _ := decoded(t, reply)["systemMessage"].(string)
	return said
}

// A session that starts over a configuration that does not read has no rule on,
// and its CLI shows the person so where it can: before its first call, once
// however the file goes on not reading, and again when it was mended and broke
// again.
func TestTheClientSaysOnceThatTheRulesAreNotRead(t *testing.T) {
	for _, cli := range []string{"claude", "codex"} {
		t.Run(cli, func(t *testing.T) {
			s := ruleSession(t, cli, "ask")
			s.write(broken)
			said := toldPerson(t, s.call("Read", envFile))
			if !strings.Contains(said, "does not read") || !strings.Contains(said, "none of rta's rules") ||
				!strings.Contains(said, "rta config check") || len(said) > 300 {
				t.Errorf("before its first call it says %q", said)
			}
			if again := s.call("Read", envFile); again != "" {
				t.Errorf("before the next it says %q, want nothing", again)
			}
			s.write(broken + "# and another line\n")
			if again := s.call("Read", envFile); again != "" {
				t.Errorf("over other bytes that do not read either it says %q, want nothing", again)
			}
			s.setRule("ask")
			if reply := s.call("Read", envFile); reply != "" {
				t.Errorf("mended, it says %q before a call no rule fires on", reply)
			}
			s.write(broken)
			if said := toldPerson(t, s.call("Read", envFile)); !strings.Contains(said, "does not read") {
				t.Errorf("broken again, it says %q", said)
			}
			if told := s.events(activity.EventTell); len(told) != 0 {
				t.Errorf("recorded %+v, want nothing: it is no rule's word on a call", told)
			}
		})
	}
}

// Copilot CLI and Antigravity show a person nothing a hook says but a question,
// and this is none: they are answered as before any other call, and `rta hook
// status` is where it is said.
func TestAClientThatShowsNothingIsAnsweredAsBefore(t *testing.T) {
	for _, cli := range []string{"copilot", "antigravity"} {
		s := ruleSession(t, cli, "ask")
		s.write(broken)
		c, _ := Find(cli)
		if reply := s.pre("Read", envFile, true); reply != c.Reply {
			t.Errorf("%s is answered %q, want %q", cli, reply, c.Reply)
		}
	}
}

// A session that read the rules before the file broke goes on with them, and
// says that it does.
func TestASessionKeepsTheRulesItReadAndSaysSo(t *testing.T) {
	s := ruleSession(t, "claude", "ask")
	s.call("WebFetch", page)
	s.call("Read", envFile)
	s.write(broken)
	reply := s.pre("Bash", deploy, true)
	said, _ := decoded(t, reply)["systemMessage"].(string)
	if specific(t, reply)["permissionDecision"] != "ask" || !strings.Contains(said, "goes on with the rules it read before") ||
		strings.Contains(said, "none of rta's rules is on in this session") {
		t.Errorf("answered %q, want the question and that the rules are the ones it read", reply)
	}
	if again := decoded(t, s.pre("Bash", deploy, true)); again["systemMessage"] != nil {
		t.Errorf("the next says it again: %v", again)
	}
}

// A session that read a file with no rule on has none to go on with, and one that a rule was
// taken out for has none either: neither is told that it goes on with some, which the person
// who has just written the first rule, and a typo beside it, would take for that one.
func TestASessionWithNoRuleOnIsNotToldThatItGoesOnWithSome(t *testing.T) {
	for label, before := range map[string][]string{
		"no file":                    nil,
		"a file with no rule in it":  {"log: warn\n"},
		"a rule that is off":         {"hooks:\n  rules:\n    rule_of_two: off\n"},
		"a rule that was turned off": {"hooks:\n  rules:\n    rule_of_two: ask\n", "hooks:\n  rules:\n    rule_of_two: off\n"},
	} {
		t.Run(label, func(t *testing.T) {
			s := ruleSession(t, "claude", "")
			for _, text := range before {
				s.write(text)
				if said := s.call("Read", envFile); said != "" {
					t.Fatalf("over a file that reads it says %q", said)
				}
			}
			if before == nil {
				s.call("Read", envFile)
			}
			s.write(broken)
			said := toldPerson(t, s.call("Read", envFile))
			if !strings.Contains(said, "does not read. No rule of rta's was on when this session last read it, so none is now") || len(said) > 300 {
				t.Errorf("it says %q", said)
			}
		})
	}
}

// A file that is there and cannot be opened is one that does not read.
func TestAConfigurationThatCannotBeOpenedIsSaidToo(t *testing.T) {
	s := ruleSession(t, "claude", "")
	if err := os.Mkdir(s.cfg, 0o700); err != nil {
		t.Fatal(err)
	}
	if said := toldPerson(t, s.call("Read", envFile)); !strings.Contains(said, "does not read") {
		t.Errorf("it says %q", said)
	}
	if again := s.call("Read", envFile); again != "" {
		t.Errorf("before the next it says %q, want nothing", again)
	}
}

// The parse is most of what the hook before a call may spend, and a file that
// does not read is parsed once a session and not at every call.
func TestAConfigurationThatDoesNotReadIsParsedOnce(t *testing.T) {
	ruleSession(t, "claude", "ask")
	print, ok := config.Fingerprint()
	if !ok {
		t.Fatal("no fingerprint of a file that reads")
	}
	// The mark is of bytes that do read, so that a parse would show in the rules.
	s := State{Unread: print}
	readRules(&s)
	if s.Rules.AnyOn() || s.Print != "" {
		t.Errorf("the bytes that did not read were parsed again: %+v", s)
	}
}
