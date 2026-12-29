package grant

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/this-is-tobi/rta/internal/consent"
	core "github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/lockdown"
	"github.com/this-is-tobi/rta/internal/mcp"
	operatorid "github.com/this-is-tobi/rta/internal/operator"
	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// issuingLab is remoteLab as one that issues grants for lab-agent and shows its operators the
// queue, saying what those let on as letsOn has it.
func issuingLab(t *testing.T, letsOn func(core.Grant, func(string, string) bool) (string, func(context.Context) (string, []view.Error))) {
	t.Helper()
	remoteLabAs(t, mcp.OperatorConfig{Agent: "lab-agent", Consent: true,
		Prepare: PrepareRemote("lab-agent", catalog, builtIn, noneRefused), LetsOn: letsOn})
}

func allowOnLab(t *testing.T, dry bool) view.Text {
	t.Helper()
	v, err := guardCap(t, "grant.allow").Run(context.Background(), plugin.NewRequest(map[string]any{
		"target": "kv.get", "scope": "db-password", "agent": "lab-agent", "server": "lab", "passphrase": "correct horse",
	}, dry, true).WithSurface(plugin.SurfaceTUI))
	if err != nil {
		t.Fatal(err)
	}
	return v.(view.Text)
}

func noLock(string, string) bool { return false }

// Issuing a grant on a server is the answer to the call that waits there, as it is here, and
// nobody was told: neither before they signed nor after. Only the calls the grant covers are
// named, whatever else waits on that machine.
func TestAServerSaysWhichWaitingCallsTheGrantLetsOn(t *testing.T) {
	setup(t)
	issuingLab(t, LetsOnRemote(catalog, builtIn, noneRefused))
	name := "lab-agent's kv.get db-password (request " + served(t, waitingFor("lab-agent", "kv.get", "db-password")) + ")"
	others := []string{
		parked(t, waitingFor("prod-agent", "kv.get", "db-password")),
		parked(t, waitingFor("lab-agent", "kv.get", "api-token")),
	}
	draft, receipt := allowOnLab(t, true), allowOnLab(t, false)
	if want := "\nplugin build: built in\n"; !strings.Contains(draft.Body, want) || !strings.HasSuffix(draft.Body, "\n1 waiting call would go on:\n  "+name) {
		t.Errorf("a dry run says\n%s\nwant the call that waits under the rest", draft.Body)
	}
	if !strings.HasPrefix(receipt.Body, "lab-agent on lab may call kv.get on db-password for 15m") || !strings.Contains(receipt.Body, "1 call that this covers no longer waits") || len(receipt.Warnings) != 0 {
		t.Errorf("the receipt says\n%s\n%+v", receipt.Body, receipt.Warnings)
	}
	for _, id := range others {
		if strings.Contains(draft.Body+receipt.Body, id) {
			t.Errorf("a call that the grant does not cover is named:\n%s\n%s", draft.Body, receipt.Body)
		}
		if _, waits := consent.Find(id); !waits {
			t.Errorf("request %s, which the grant does not cover, no longer waits", id)
		}
	}
}

// Under the sentence, as the receipt of a grant issued here has them, and a call that is stuck
// is a warning of the answer there too. The footer of the interface holds a line: what became
// of the calls follows the sentence on it, and a page has the whole.
//
// At any time of day: an end that falls on the next one is written with its weekday, which is as
// much less room in the footer.
func TestTheReceiptOfAServerSaysItWhereTheLocalOneDoes(t *testing.T) {
	for _, at := range []struct{ hour, minute int }{{12, 0}, {23, 59}, {0, 1}} {
		t.Run(fmt.Sprintf("%02d:%02d", at.hour, at.minute), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				y, m, d := time.Now().Date()
				time.Sleep(time.Until(time.Date(y, m, d+1, at.hour, at.minute, 0, 0, time.Local)))
				receiptOfAServerSaysItWhereTheLocalOneDoes(t)
			})
		})
	}
}

func receiptOfAServerSaysItWhereTheLocalOneDoes(t *testing.T) {
	t.Helper()
	const head, call = "1 of 2 calls that this covers no longer waits", "\n  lab-agent's kv.get token (request 1)"
	stays := []view.Error{{Code: "grant.still.waiting", Message: "1 call should have gone on", Hint: "start it again", Advisory: true}}
	now := time.Now()
	g := core.Grant{Target: "kv.get", Scope: "token", Agent: "lab-agent", Issued: now, Expires: now.Add(15 * time.Minute)}
	for name, c := range map[string]struct {
		on     plugin.Surface
		said   string
		warned []view.Error
		notes  []string
		ends   string
	}{
		"nothing waited":           {plugin.SurfaceCLI, "", nil, []string{"note: one"}, ")\nnote: one"},
		"at a terminal":            {plugin.SurfaceCLI, head + ":" + call, nil, []string{"note: one"}, ")\n" + head + ":" + call + "\nnote: one"},
		"with one left":            {plugin.SurfaceCLI, head + ":" + call, stays, nil, ")\n" + head + ":" + call},
		"in the footer":            {plugin.SurfaceTUI, head + ":" + call, nil, nil, ") · " + head},
		"in the footer with none":  {plugin.SurfaceTUI, "", nil, nil, ")"},
		"on the page of a warning": {plugin.SurfaceTUI, head + ":" + call, stays, nil, ")\n" + head + ":" + call},
	} {
		got := issuedText(c.on, "lab", operatorid.IssueOutcome{Grant: g, GoesOn: c.said, Warnings: c.warned}, c.notes)
		if !strings.HasPrefix(got.Body, "lab-agent on lab may call kv.get on token for 15m (until ") || !strings.HasSuffix(got.Body, c.ends) {
			t.Errorf("%s it says\n%s\nwant it to end with\n%s", name, got.Body, c.ends)
		}
		if !reflect.DeepEqual(got.Warnings, c.warned) {
			t.Errorf("%s it warns %+v, want %+v", name, got.Warnings, c.warned)
		}
	}
	// What the server notes of its draft is a warning there, as a note on a grant issued here is:
	// as more lines of the receipt it was "grant.allow done", and nothing said what was noted.
	// An answer that warns is a page, so the calls are named under its sentence.
	noted := issuedText(plugin.SurfaceTUI, "lab", operatorid.IssueOutcome{Grant: g, GoesOn: head + ":" + call}, []string{"note: one", "two"})
	if !strings.HasSuffix(noted.Body, ")\n"+head+":"+call) {
		t.Errorf("with notes the page says %q", noted.Body)
	}
	if want := []view.Error{{Code: "grant.note", Message: "one", Advisory: true}, {Code: "grant.note", Message: "two", Advisory: true}}; !reflect.DeepEqual(noted.Warnings, want) {
		t.Errorf("with notes it warns %+v, want %+v", noted.Warnings, want)
	}
	g.Scope = strings.Repeat("long/", 30) + "key"
	got := issuedText(plugin.SurfaceTUI, "lab", operatorid.IssueOutcome{Grant: g, GoesOn: head + ":" + call}, nil).Body
	if !strings.HasPrefix(got, "1 grant issued to lab-agent on lab for 15m (until ") || !strings.HasSuffix(got, ") · "+head) || len(got) > barHolds {
		t.Errorf("of a long record the footer says %q", got)
	}
}

// What a server says of its queue is another machine's text, and in it are the records and the
// arguments an agent chose. On a terminal it is drawn as everything a server sends is.
func TestWhatAServerSaysOfItsQueueCarriesNoControlSequence(t *testing.T) {
	setup(t)
	const says, ctrl = "1 call no longer waits:\n  lab-agent's kv.get ", "\x1b]52;c;aGk=\x07\x1b[2A\r"
	issuingLab(t, func(core.Grant, func(string, string) bool) (string, func(context.Context) (string, []view.Error)) {
		return says + ctrl + "drafted", func(context.Context) (string, []view.Error) {
			return says + ctrl + "issued", []view.Error{{Code: "grant.still.waiting", Message: "it waits " + ctrl + "still", Hint: "start " + ctrl + "it again", Advisory: true}}
		}
	})
	for word, v := range map[string]view.Text{"drafted": allowOnLab(t, true), "issued": allowOnLab(t, false)} {
		var drawn bytes.Buffer
		if err := cli.Render(&drawn, v, cli.Options{Format: cli.Pretty, NoColor: true}); err != nil {
			t.Fatal(err)
		}
		for _, w := range v.Warnings {
			if err := cli.RenderWarning(&drawn, &w, cli.Options{NoColor: true}); err != nil {
				t.Fatal(err)
			}
		}
		if got := drawn.String(); !strings.Contains(got, word) || strings.ContainsAny(got, "\x1b\a\r") {
			t.Errorf("%s is drawn as %q", word, got)
		}
	}
}

// A call that should have gone on and is stuck: what to do about it is on that machine, where
// connecting the client again leaves a server that listens as it was.
func TestAServerSaysWhatIsStuckOnIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		setup(t)
		id := parked(t, waitingFor("lab-agent", "kv.get", "db-password"))
		g := core.Grant{Target: "kv.get", Agent: "lab-agent", Issued: time.Now(), Expires: time.Now().Add(time.Hour)}
		would, after := LetsOnRemote(catalog, builtIn, noneRefused)(g, noLock)
		if want := "1 waiting call would go on:\n  lab-agent's kv.get db-password (request " + id + ")"; would != want {
			t.Errorf("before the grant it says %q, want %q", would, want)
		}
		if verr := core.Issue(g, true); verr != nil {
			t.Fatal(verr)
		}
		began := time.Now()
		said, stuck := after(context.Background())
		if said != "" || len(stuck) != 1 || stuck[0].Code != "grant.still.waiting" || !strings.Contains(stuck[0].Message, id) || !stuck[0].Advisory ||
			!strings.Contains(stuck[0].Hint, "start that server again") || !strings.Contains(stuck[0].Hint, "on that machine") {
			t.Errorf("of a call that stays it says %q and warns %+v", said, stuck)
		}
		if took := time.Since(began); took != lookFor {
			t.Errorf("it looked for %s, want %s", took, lookFor)
		}
	})
}

// A grant that the team's policy forbids is refused as a draft, as it is here before the
// passphrase: a dry run showed one that would be issued, and a run signed it to be refused.
func TestAServerDraftsNoGrantThatItsPolicyForbids(t *testing.T) {
	setup(t)
	prepare := PrepareRemote("lab-agent", catalog, builtIn, noneRefused)
	spec := operatorid.IssueSpec{Target: "kv.get", Agent: "lab-agent"}
	if _, verr := prepare(spec, "alice"); verr != nil {
		t.Fatalf("with no policy: %v", verr)
	}
	withPolicy(t, "never: [kv.get]\n")
	if p, verr := prepare(spec, "alice"); verr == nil || verr.Code != "grant.policy.refused" {
		t.Errorf("it drafts %+v, %v, want grant.policy.refused", p.Grant, verr)
	}
}

// A server goes on holding a lock whose file somebody deleted, which is what a lock is kept in
// memory for. A call it holds was said to go on by the file alone, and then to be stuck, with
// starting the server again as what to do: that is what forgets the lock.
func TestACallThatTheServerHoldsLockedIsNotSaidToGoOn(t *testing.T) {
	setup(t)
	issuingLab(t, LetsOnRemote(catalog, builtIn, noneRefused))
	parked(t, waitingFor("lab-agent", "kv.get", "db-password"))
	base, verr := operatorid.ServerURL("lab")
	if verr != nil {
		t.Fatal(verr)
	}
	signer, verr := operatorid.Unlock("correct horse")
	if verr != nil {
		t.Fatal(verr)
	}
	client := operatorid.Client{URL: base, Signer: signer}
	if draft := allowOnLab(t, true); !strings.Contains(draft.Body, "would go on") {
		t.Fatalf("with no lock a dry run says\n%s", draft.Body)
	}
	lock := operatorid.LockSpec{Kind: string(lockdown.KindAgent), Name: "lab-agent"}
	if verr := client.Call(t.Context(), operatorid.VerbLockAdd, lock, nil); verr != nil {
		t.Fatal(verr)
	}
	for _, file := range []string{"there", "gone"} {
		if file == "gone" {
			// The server has read the lock by now, as it does at every call it is asked for.
			if draft := allowOnLab(t, true); strings.Contains(draft.Body, "would go on") {
				t.Fatalf("under a lock a dry run says\n%s", draft.Body)
			}
			if err := os.Remove(lockdown.Path()); err != nil {
				t.Fatal(err)
			}
		}
		if draft := allowOnLab(t, true); strings.Contains(draft.Body, "would go on") {
			t.Errorf("with the lock file %s a dry run says\n%s", file, draft.Body)
		}
		receipt := allowOnLab(t, false)
		// The second is issued over the first, which is a note of its own.
		receipt.Warnings = slices.DeleteFunc(receipt.Warnings, func(w view.Error) bool { return strings.HasPrefix(w.Message, "replaces ") })
		if strings.Contains(receipt.Body, "waits") || len(receipt.Warnings) != 0 {
			t.Errorf("with the lock file %s the receipt says\n%s\n%+v", file, receipt.Body, receipt.Warnings)
		}
	}
}
