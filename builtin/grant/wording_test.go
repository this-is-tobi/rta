package grant

import (
	"context"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/policy"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// `rta grant allow <tab>` offered grant.allow and the agent namespace —
// human-only, never a tool, and refused as needless by the very command
// the completion was filling in.
func TestCompletionOffersOnlyWhatAGrantCanCover(t *testing.T) {
	cat := func() []plugin.Capability {
		return []plugin.Capability{
			{ID: "sys.host", Summary: "host", Safety: plugin.Read},
			{ID: "grant.allow", Summary: "allow", Safety: plugin.Write, HumanOnly: true},
			{ID: "agent.approve", Summary: "answer", Safety: plugin.Write, HumanOnly: true},
			{ID: "kv.get", Summary: "reveal", Safety: plugin.Write},
		}
	}
	var target plugin.Field
	for _, c := range Plugin(cat, builtIn, noneRefused).Capabilities {
		if c.ID != "grant.allow" {
			continue
		}
		for _, f := range c.Inputs {
			if f.Name == "target" {
				target = f
			}
		}
	}
	if target.Suggest == nil {
		t.Fatal("the target completes nothing")
	}
	offered := strings.Join(target.Suggest(context.Background(), req(nil)), "\n")
	for _, want := range []string{"kv.get\t", "kv\tevery gated"} {
		if !strings.Contains(offered, want) {
			t.Errorf("completion lacks %q:\n%s", want, offered)
		}
	}
	for _, refused := range []string{"grant.allow", "agent.approve", "agent\t", "grant\t", "sys.host"} {
		if strings.Contains(offered, refused) {
			t.Errorf("completion offers %q, which a grant cannot cover:\n%s", refused, offered)
		}
	}
}

// The note on grants a ceiling holds back names the policy files after a
// dash, and ends at the word policy when no file is known: it ended at the
// dash, with nothing after it.
func TestTheSuppressedNoteNamesThePolicyOnlyWhenItKnowsOne(t *testing.T) {
	setup(t)
	t.Chdir(t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("RTA_POLICY", "")
	if got := suppressedNote(plugin.SurfaceCLI, 1); !strings.Contains(got, "suppressed by your team's policy\n") {
		t.Errorf("with no policy file the note reads %q, want it to end at the word policy", got)
	}
	withPolicy(t, "max-ttl: 1h\n")
	if got := suppressedNote(plugin.SurfaceCLI, 1); !strings.Contains(got, "your team's policy — ") ||
		!strings.Contains(got, policy.RepoFile+"\n") {
		t.Errorf("with a policy file the note reads %q, want the file named after the dash", got)
	}
}

// The key and the line both began with the word: "guard  guard  off".
func TestTheGuardStatusDoesNotRepeatItsOwnKey(t *testing.T) {
	setup(t)
	v, err := guardCap(t, "grant.guard.status").Run(context.Background(), req(nil))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range v.(view.KeyValue).Pairs {
		if p.Key == "guard" && strings.HasPrefix(p.Value, "guard") {
			t.Fatalf("guard = %q, repeats the key", p.Value)
		}
	}
}

// "agents may call kv.get, as agent claude" named the agent twice and the
// wrong one first; the agent is the sentence's subject.
func TestTheAgentIsTheSubjectOfTheAllowMessage(t *testing.T) {
	setup(t)
	v := run(t, allowH, map[string]any{"target": "kv.get", "agent": "claude", "ttl": "30m"})
	body := v.(view.Text).Body
	if !strings.HasPrefix(body, "claude may call kv.get for 30m") || strings.Contains(body, "as agent") {
		t.Fatalf("allow said %q", body)
	}
}

// A use is spent when the call runs, and a call that fails inside the
// capability has run: a mistyped key burns a `--max-uses 1` grant. The help
// and the description said "successful calls", which promised the opposite to
// the person for whom 1 is the shape of a value read exactly once.
func TestMaxUsesSaysThatACallThatRunsAndFailsStillCounts(t *testing.T) {
	seen := 0
	for _, c := range Plugin(func() []plugin.Capability { return nil }, builtIn, noneRefused).Capabilities {
		for _, f := range c.Inputs {
			if f.Name != "max-uses" {
				continue
			}
			seen++
			if strings.Contains(f.Help, "successful") || !strings.Contains(f.Help, "failures included") {
				t.Errorf("%s describes max-uses as %q, want it to say a failed call still counts", c.ID, f.Help)
			}
		}
		if c.ID == "grant.allow" && (strings.Contains(c.Description, "successful") ||
			!strings.Contains(c.Description, "whether or not the capability then succeeds")) {
			t.Errorf("grant.allow's description does not say a failed call spends its use:\n%s", c.Description)
		}
	}
	if seen < 2 {
		t.Fatalf("found %d max-uses inputs, want grant.allow's and the bundle's", seen)
	}
}
