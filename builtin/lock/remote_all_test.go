package lock

import (
	"context"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/lockdown"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The lock on every agent goes over the operator channel as the name `*`, which
// is what any server that knows the row already stores, and a window in days goes
// as the hours a server that has not learned days yet reads.
func TestTheLockOnEveryAgentCanBePlacedListedAndLiftedOnARemoteServer(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	lockServer(t)
	ctx := context.Background()

	v, err := capByID(t, "lock.add").Run(ctx, remoteReq(map[string]any{
		"all": true, "ttl": "1d", "server": "lab", "passphrase": "correct horse",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if got := pairValue(t, v, "locked"); got != "every agent on lab" {
		t.Errorf("locked = %q", got)
	}
	locks, verr := lockdown.Load()
	if verr != nil || len(locks) != 1 || locks[0].Name != lockdown.Everyone || locks[0].Kind != lockdown.KindAgent {
		t.Fatalf("the server's store: %+v, %v", locks, verr)
	}
	if left := time.Until(locks[0].Expires); left < 23*time.Hour || left > 25*time.Hour {
		t.Errorf("1d reached the server as a window of %v", left)
	}

	v, err = capByID(t, "lock.list").Run(ctx, remoteReq(map[string]any{"server": "lab", "passphrase": "correct horse"}))
	if err != nil {
		t.Fatal(err)
	}
	if table := v.(view.Table); len(table.Rows) != 1 || len(table.Warnings) != 1 || table.Warnings[0].Code != "lock.everyone" {
		t.Errorf("remote list = %+v", v)
	} else if want := "`lock.rm all server=lab` lifts it, and locks on single agents stay"; table.Warnings[0].Hint != want {
		t.Errorf("the list on lab says %q, want %q", table.Warnings[0].Hint, want)
	}

	v, err = capByID(t, "lock.rm").Run(ctx, remoteReq(map[string]any{
		"all": true, "server": "lab", "passphrase": "correct horse",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if got := pairValue(t, v, "unlocked"); got != "every agent on lab" {
		t.Errorf("unlocked = %q", got)
	}
	if locks, _ := lockdown.Load(); len(locks) != 0 {
		t.Errorf("the lock survived a remote rm --all: %+v", locks)
	}
}

// The list of another machine's locks and the receipt of one placed there name the command
// that lifts it there: without the server it is this machine's lock file the command reads,
// where the lock is not. A lock on every agent is lifted over the channel only through the
// server that placed it, so for one placed at that machine the command is for its terminal.
func TestARemoteLockIsLiftedOnItsOwnServer(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	lockServer(t)
	ctx := context.Background()
	v, err := capByID(t, "lock.add").Run(ctx, remoteReq(map[string]any{
		"name": "claude", "server": "lab", "passphrase": "correct horse",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := pairValue(t, v, "until"), "somebody runs `lock.rm name=claude server=lab`"; got != want {
		t.Errorf("until = %q, want %q", got, want)
	}
	l, verr := lockdown.Build("agent", lockdown.Everyone, "", "", "terminal")
	if verr != nil {
		t.Fatal(verr)
	}
	if verr := lockdown.Add(l); verr != nil {
		t.Fatal(verr)
	}
	v, err = capByID(t, "lock.list").Run(ctx, remoteReq(map[string]any{"server": "lab", "passphrase": "correct horse"}))
	if err != nil {
		t.Fatal(err)
	}
	warned := v.(view.Table).Warnings
	if want := "`rta lock rm --all` at that machine's terminal lifts it, and locks on single agents stay"; len(warned) != 1 || warned[0].Hint != want {
		t.Errorf("the list on lab says %+v, want %q", warned, want)
	}
}
