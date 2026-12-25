package agent

import (
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/builtin/internal/compact"
	"github.com/this-is-tobi/rta/internal/consent"
	"github.com/this-is-tobi/rta/internal/lockdown"
	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// parkWith is the removal of a note that a server running as "gateway" was sent with
// credential, waiting.
func parkWith(t *testing.T, credential string) consent.Request {
	t.Helper()
	return parkAs(t, "gateway", credential)
}

// parkAs is the same removal, sent to a server running as agent.
func parkAs(t *testing.T, agent, credential string) consent.Request {
	t.Helper()
	p, err := consent.Ask(consent.Call{
		Cap: "note.rm", Safety: "destructive", Scopes: []string{"3"}, Agent: agent, Credential: credential,
		Args: map[string]any{"id": "3"}, Preview: "would remove note 3: postgres 17 upgrade runbook", Why: "no active grant for note_rm",
	}, 10*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p.Request
}

// One server can answer several credentials under one name, and the same call from two of
// them was two rows with nothing to tell them apart. The answer is a decision about who
// asked as much as about what.
func TestTheQueueSaysWhichCredentialAsked(t *testing.T) {
	isolate(t)
	parkWith(t, "alice-laptop")
	parkWith(t, "ci-bot")
	defer compact.Pretend(true)()
	queue := pendingOf(t, revealCatalog(false))
	for width, want := range map[int]string{
		120: "ID AGENT CREDENTIAL CAPABILITY RECORD SAFETY WOULD DO EXPIRES IN",
		80:  "ID CREDENTIAL CAPABILITY RECORD SAFETY WOULD DO",
	} {
		head, out := drawnQueue(t, queue, cli.Options{Width: width})
		if head != want {
			t.Errorf("at %d columns the queue is headed %q, want %q:\n%s", width, head, want, out)
		}
		for _, name := range []string{"alice-laptop", "ci-bot", "remove note"} {
			if !strings.Contains(out, name) {
				t.Errorf("at %d columns the queue does not say %q:\n%s", width, name, out)
			}
		}
	}
}

// The agent is a word every row repeats only where one server asked. Two servers that answer
// the same credential, or one beside the servers of this machine, are told apart by it, and
// neither the column that names the agent nor a sentence in its place may go.
func TestTheQueueKeepsTheAgentsThatDiffer(t *testing.T) {
	for name, calls := range map[string][][2]string{
		"one credential on two servers":         {{"prod", "alice"}, {"staging", "alice"}},
		"a hosted server beside two over stdio": {{"gateway", "alice"}, {"claude", ""}, {"cursor", ""}},
	} {
		t.Run(name, func(t *testing.T) {
			isolate(t)
			for _, call := range calls {
				parkAs(t, call[0], call[1])
			}
			defer compact.Pretend(true)()
			queue := pendingOf(t, revealCatalog(false))
			for _, width := range []int{80, 100, 120} {
				head, out := drawnQueue(t, queue, cli.Options{Width: width})
				if !strings.HasPrefix(head, "ID AGENT CREDENTIAL CAPABILITY ") {
					t.Errorf("at %d columns the queue is headed %q:\n%s", width, head, out)
				}
				for _, call := range calls {
					if !strings.Contains(out, call[0]) {
						t.Errorf("at %d columns nothing says %s asked:\n%s", width, call[0], out)
					}
				}
			}
		})
	}
}

// The names a gateway checks tokens for are long and differ in the middle, and so are the
// names of the servers of one platform: cut to one row they are one name twice, on the screen
// that says whom the answer is to.
func TestTheQueueNeverCutsWhoAsked(t *testing.T) {
	for head, calls := range map[string][][2]string{
		"CREDENTIAL": {
			{"gateway", "system:serviceaccount:team-alpha:orbit-api-deployer"},
			{"gateway", "system:serviceaccount:team-bravo:orbit-api-deployer"},
		},
		"AGENT": {{"rta-mcp-prod-gateway", "alice-laptop"}, {"rta-mcp-stag-gateway", "alice-laptop"}},
	} {
		isolate(t)
		for _, call := range calls {
			parkAs(t, call[0], call[1])
		}
		defer compact.Pretend(true)()
		queue := pendingOf(t, revealCatalog(false))
		for width := 60; width <= 160; width++ {
			_, out := drawnQueue(t, queue, cli.Options{Width: width})
			read := columnRead(out, head)
			for _, call := range calls {
				name := call[map[string]int{"AGENT": 0, "CREDENTIAL": 1}[head]]
				if !strings.Contains(read, name) && !strings.Contains(out, name) {
					t.Errorf("at %d columns the queue does not have the whole of %s, but %q:\n%s", width, name, read, out)
				}
			}
		}
	}
}

// columnRead is what a drawn table says in the column under head, its rows joined.
func columnRead(out, head string) string {
	lines := strings.Split(out, "\n")
	from := strings.Index(lines[0], head)
	if from < 0 { // a list of records, which has a line for each value
		return ""
	}
	to := from + len(head)
	for to < len(lines[0]) && lines[0][to] == ' ' {
		to++
	}
	var b strings.Builder
	for _, line := range lines[1:] {
		cells := []rune(line)
		if len(cells) > from {
			b.WriteString(strings.TrimSpace(string(cells[from:min(to, len(cells))])))
		}
	}
	return b.String()
}

// A server with one client has no credential to name, and no column for it.
func TestTheQueueHasNoCredentialColumnWithoutACredential(t *testing.T) {
	isolate(t)
	parkWith(t, "")
	for _, col := range pendingOf(t, revealCatalog(false)).Columns {
		if col.Name == "Credential" {
			t.Fatal("the queue has a column for a credential no call came with")
		}
	}
}

func TestThePageAndTheCardOfACallSayWhichCredentialAsked(t *testing.T) {
	isolate(t)
	r := parkWith(t, "ci-bot")
	v, err := run(t, "agent.show", map[string]any{"id": r.ID})
	if err != nil {
		t.Fatal(err)
	}
	said := map[string]string{}
	for _, item := range v.(view.Sections).Items {
		if kv, ok := item.View.(view.KeyValue); ok {
			for _, p := range kv.Pairs {
				said[p.Key] = p.Value
			}
		}
	}
	if said["agent"] != "gateway" || said["credential"] != "ci-bot" {
		t.Errorf("the page says agent %q and credential %q", said["agent"], said["credential"])
	}
	if card := allowCard(r, false, false, ""); !strings.Contains(card, "note.rm 3 — gateway (ci-bot) asked ") {
		t.Errorf("the card does not say who asked:\n%s", card)
	}
	parkWith(t, "alice-laptop")
	_, err = run(t, "agent.approve", nil)
	if err == nil || !strings.Contains(err.Error(), "(gateway (ci-bot), ") || !strings.Contains(err.Error(), "(gateway (alice-laptop), ") {
		t.Errorf("the list to choose from does not say who asked: %v", err)
	}
}

// A grant names an agent, and every credential the server answers is that agent: a yes that
// issues one goes beyond the person whose name is on the card.
func TestTheQuestionSaysAGrantIsForEveryCredentialOfTheServer(t *testing.T) {
	r := consent.Request{Cap: "kv.get", Scopes: []string{"db-password"}, Agent: "gateway", Credential: "ci-bot"}
	for _, c := range []struct{ role, ttl, want string }{
		{"", "", "Approve once?"},
		{"", "15m", "Approve this call, and keep allowing kv.get db-password, whatever else it is called with and whichever credential gateway is called with, for 15m?"},
		{"dev", "", "Approve this call, and issue the role dev to gateway, whichever credential it is called with?"},
	} {
		if got := approveQuestion(r, c.role, c.ttl); got != c.want {
			t.Errorf("role %q ttl %q: %q, want %q", c.role, c.ttl, got, c.want)
		}
	}
}

// The bridge holds a call to a lock on its credential as to one on its agent, so an approval
// that releases nothing says which of the two it was.
func TestApprovingForALockedCredentialNamesItsLock(t *testing.T) {
	isolate(t)
	freeze(t, "credential", "ci-bot")
	for credential, want := range map[string]string{
		"ci-bot":       "credential ci-bot is locked, so the call is refused anyway until `rta lock rm ci-bot --kind credential`",
		"alice-laptop": "",
	} {
		v, err := run(t, "agent.approve", map[string]any{"id": parkWith(t, credential).ID})
		if err != nil {
			t.Fatal(err)
		}
		if got := warned(t, v).Message; got != want {
			t.Errorf("for %s the answer warns %q, want %q", credential, got, want)
		}
	}
}

// A call is held to each lock on whoever sent it, so lifting the one an approval names and
// asking again ended at the next one. All of them are named, with the command of each.
func TestApprovingNamesEveryLockTheCallIsHeldTo(t *testing.T) {
	for want, agents := range map[string][]string{
		"agent gateway and credential ci-bot are locked, so the call is refused anyway until " +
			"`rta lock rm gateway` and `rta lock rm ci-bot --kind credential`": {"gateway"},
		"agent gateway, every agent and credential ci-bot are locked, so the call is refused anyway until " +
			"`rta lock rm gateway`, `rta lock rm --all` and `rta lock rm ci-bot --kind credential`": {"gateway", lockdown.Everyone},
	} {
		isolate(t)
		freeze(t, "credential", "ci-bot")
		for _, agent := range agents {
			freezeAgent(t, agent)
		}
		v, err := run(t, "agent.approve", map[string]any{"id": parkWith(t, "ci-bot").ID})
		if err != nil {
			t.Fatal(err)
		}
		if got := warned(t, v).Message; got != want {
			t.Errorf("the answer warns %q, want %q", got, want)
		}
	}
}

// A shell offers the ids of the waiting calls to a person who has to pick one, and the same
// call from two credentials was offered twice in the same words. A call to a server that was
// given no name says what it always said.
func TestCompletingARequestSaysWhoAsked(t *testing.T) {
	isolate(t)
	want := map[string]string{
		parkWith(t, "alice-laptop").ID: "note.rm 3  (gateway (alice-laptop), ",
		parkWith(t, "ci-bot").ID:       "note.rm 3  (gateway (ci-bot), ",
		parkAs(t, "claude", "").ID:     "note.rm 3  (claude, ",
	}
	unnamed := parkAs(t, "", "").ID
	offered := suggestPending(nil)(t.Context(), plugin.Request{})
	if len(offered) != len(want)+1 {
		t.Fatalf("%d calls are offered, want %d:\n%s", len(offered), len(want)+1, strings.Join(offered, "\n"))
	}
	for _, entry := range offered {
		id, said, _ := strings.Cut(entry, "\t")
		if id == unnamed {
			if said != "note.rm 3" {
				t.Errorf("a call that named nobody is offered as %q", said)
			}
			continue
		}
		if !strings.HasPrefix(said, want[id]) {
			t.Errorf("a call is offered as %q, want it to start with %q", said, want[id])
		}
	}
}
