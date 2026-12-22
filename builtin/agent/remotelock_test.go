package agent

import (
	"context"
	"testing"

	"github.com/this-is-tobi/rta/internal/lockdown"
	"github.com/this-is-tobi/rta/internal/operator"
)

// An approval sent to another machine is refused there by a lock as one given at that
// machine is, and read "approved" here with nothing to say why the agent was refused. The
// answer carries the locks the server holds the call to, each with the command that lifts
// it: over the channel where the server lets its operators lift that one, and at the
// machine's own terminal where it does not.
func TestARemoteApprovalNamesTheLocksThatHoldTheCall(t *testing.T) {
	const until = "so the call is refused anyway until "
	for name, c := range map[string]struct {
		place func(t *testing.T)
		want  string
	}{
		"none":               {func(*testing.T) {}, ""},
		"another credential": {func(t *testing.T) { freeze(t, "credential", "alice-laptop") }, ""},
		"the server's own agent": {
			func(t *testing.T) { freeze(t, "agent", "lab") },
			"agent lab is locked, " + until + "`lock.rm name=lab server=lab`",
		},
		"a credential locked at that machine, and the agent": {
			func(t *testing.T) { freeze(t, "credential", "ci-bot"); freeze(t, "agent", "lab") },
			"agent lab and credential ci-bot are locked, " + until +
				"`lock.rm name=lab server=lab` and `rta lock rm ci-bot --kind credential` at that machine's terminal",
		},
		"a credential locked over the channel": {
			func(t *testing.T) {
				base, verr := operator.ServerURL("lab")
				if verr != nil {
					t.Fatal(verr)
				}
				l, verr := lockdown.Build("credential", "ci-bot", "", "", "operator:tobi")
				if verr != nil {
					t.Fatal(verr)
				}
				l.Via = base
				if verr := lockdown.Add(l); verr != nil {
					t.Fatal(verr)
				}
			},
			"credential ci-bot is locked, " + until + "`lock.rm name=ci-bot kind=credential server=lab`",
		},
	} {
		for id, want := range map[string]string{"agent.approve": c.want, "agent.deny": ""} {
			t.Run(name+", "+id, func(t *testing.T) {
				t.Setenv("RTA_DATA_DIR", t.TempDir())
				consentServer(t)
				c.place(t)
				parked := parkAs(t, "lab", "ci-bot")
				v, err := remoteCap(t, id).Run(context.Background(),
					remoteReq(map[string]any{"id": parked.ID, "server": "lab", "passphrase": "correct horse"}))
				if err != nil {
					t.Fatal(err)
				}
				if got := warned(t, v).Message; got != want {
					t.Errorf("the answer warns %q, want %q", got, want)
				}
			})
		}
	}
}
