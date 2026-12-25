package grant

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

// leftBehind is the lock of a process that died with it, long ago by its date.
func leftBehind(t *testing.T) (path string) {
	t.Helper()
	path = Path() + ".lock"
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	return path
}

// The lock left behind tells a caller that waits from one that does not, however little: it
// goes to whoever stays long enough to be sure of it.
func TestReserveAtOnceWaitsForNoLock(t *testing.T) {
	setup(t)
	c := plugin.Capability{ID: "kv.get", Safety: plugin.Write, Scope: "key"}
	values := map[string]any{"key": "k"}
	issue(t, Grant{Target: "kv.get", Scope: "k", MaxUses: 1})
	path := leftBehind(t)
	if _, _, verr := ReserveAtOnce(c, values, Caller{}); verr == nil || verr.Code != "core.grant.lock" {
		t.Fatalf("answered %v while the grants are in use, want core.grant.lock", verr)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, covering, verr := ReserveAtOnce(c, values, Caller{}); verr != nil || len(covering) != 1 {
		t.Fatalf("answered %v, %v once they are free", covering, verr)
	}
	if _, _, verr := ReserveAtOnce(c, values, Caller{}); verr == nil || verr.Code != "core.grant.required" {
		t.Errorf("answered %v with the one use spent", verr)
	}
}

func TestUnlockedSaysWhetherTheGrantsAreInUse(t *testing.T) {
	setup(t)
	release, verr := acquireLock()
	if verr != nil {
		t.Fatal(verr)
	}
	if Unlocked() {
		t.Error("the grants are in use, and free to be written")
	}
	release()
	if !Unlocked() {
		t.Error("nobody has the grants, and they are in use")
	}
	if left, _ := filepath.Glob(Path() + ".lock*"); len(left) != 0 {
		t.Errorf("asking left %v behind", left)
	}

	// Nobody else may come by to take it away, and a call that waits only ever asks.
	lease := lockStale
	lockStale = 100 * time.Millisecond
	t.Cleanup(func() { lockStale = lease })
	leftBehind(t)
	if !Unlocked() {
		t.Error("a lock that nobody holds keeps the grants from everybody who only asks")
	}
}

// Two writes can share a time, or a size, and the file of the second can have the number of
// the first: each alone tells a write from none.
func TestStampTellsOneWriteFromAnother(t *testing.T) {
	at := time.Now().Add(-time.Hour).Truncate(time.Second)
	write := func(t *testing.T, path, body string, at time.Time) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	for name, change := range map[string]func(*testing.T){
		"another time":   func(t *testing.T) { write(t, Path(), "[1]", at.Add(time.Second)) },
		"another length": func(t *testing.T) { write(t, Path(), "[12]", at) },
		"another file": func(t *testing.T) {
			write(t, Path()+".new", "[2]", at)
			if err := os.Rename(Path()+".new", Path()); err != nil {
				t.Fatal(err)
			}
		},
		"no file": func(t *testing.T) {
			if err := os.Remove(Path()); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			setup(t)
			write(t, Path(), "[1]", at)
			before := Stamp()
			if again := Stamp(); again != before {
				t.Fatalf("%q and then %q with nothing written", before, again)
			}
			change(t)
			if after := Stamp(); after == before {
				t.Errorf("%q before and after", after)
			}
		})
	}
}
