package lock

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/lockdown"
	"github.com/this-is-tobi/rta/internal/passkey"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// An operator may be under several locks at once, the terminal's and each server's, so the
// list says which is which and what each holds, and a receipt says what still holds the key
// it was asked to let go: "its next call is judged by the ordinary gates again" was read of
// a key that is still refused.
func TestSeveralLocksOnOneOperatorAreToldApart(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	pub, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	whole, key := base64.StdEncoding.EncodeToString(pub), passkey.Fingerprint(pub)
	lockServer(t, "dana "+whole)
	run := func(id string, r plugin.Request) view.View {
		t.Helper()
		v, err := capByID(t, id).Run(context.Background(), r)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	onLab := func(more map[string]any) plugin.Request {
		more["server"], more["passphrase"] = "lab", "correct horse"
		return remoteReq(more)
	}
	dana := func() map[string]any { return map[string]any{"kind": "operator", "name": "dana"} }

	run("lock.add", req(dana()))
	if got := pairValue(t, run("lock.add", onLab(dana())), "effect"); !strings.HasPrefix(got, "its key "+key+" is refused on its next call, on every server there that enrolls it") {
		t.Errorf("the receipt of a lock on a key says %q", got)
	}
	locks, verr := lockdown.Load()
	if verr != nil || len(locks) != 2 {
		t.Fatalf("the locks are %+v, %v, want two", locks, verr)
	}
	if len(locks[1].Keys) != 1 || locks[1].Keys[0] != whole {
		t.Errorf("the lock holds %q, want the whole key %s", locks[1].Keys, whole)
	}
	through := locks[1].By + " through " + locks[1].Via
	for where, r := range map[string]plugin.Request{"here": req(nil), "on lab": onLab(map[string]any{})} {
		list := run("lock.list", r).(view.Table)
		if len(list.Columns) != 6 || list.Columns[5].Name != "Key" || len(list.Rows) != 2 {
			t.Fatalf("%s: the list is %+v", where, list)
		}
		if a, b := list.Rows[0], list.Rows[1]; a[3] != "command" || a[5] != "" || b[3] != through || b[5] != key {
			t.Errorf("%s: the two locks read %q", where, list.Rows)
		}
	}
	if got := suggestLockedNames(context.Background(), req(map[string]any{"kind": "operator"})); len(got) != 1 || got[0] != "dana" {
		t.Errorf("the names to lift are %q, want dana once", got)
	}

	v := run("lock.rm", onLab(dana()))
	if got, want := pairValue(t, v, "still locked"), "operator dana (by command) — `rta lock rm dana --kind operator` at that machine's terminal lifts it"; got != want {
		t.Errorf("lab's lock is lifted and what still holds dana is said as %q, want %q", got, want)
	}
	if got := pairValue(t, v, "effect"); !strings.Contains(got, "still refused") {
		t.Errorf("a key that is still refused is said to be free: %q", got)
	}

	// At the terminal the name takes them all, and says so.
	run("lock.add", onLab(dana()))
	if got := pairValue(t, run("lock.rm", req(dana())), "locks lifted"); got != "by command; by "+through+", key "+key {
		t.Errorf("two locks were lifted by one name, said as %q", got)
	}
	if locks, _ := lockdown.Load(); len(locks) != 0 {
		t.Errorf("the terminal left %+v", locks)
	}
}

// The terminal lifts by name, and another server may have locked the same key under the name
// its own roster gives it.
func TestAKeyLockedUnderAnotherNameIsSaidToBeHeldStill(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	newKey := func() string {
		pub, _, err := ed25519.GenerateKey(nil)
		if err != nil {
			t.Fatal(err)
		}
		return base64.StdEncoding.EncodeToString(pub)
	}
	dana, tobi := newKey(), newKey()
	place := func(name, via, key string) {
		t.Helper()
		l, verr := lockdown.Build("operator", name, "", "", "operator:oncall")
		if verr != nil {
			t.Fatal(verr)
		}
		l.Via, l.Keys = via, []string{key}
		if verr := lockdown.Add(l); verr != nil {
			t.Fatal(verr)
		}
	}
	place("dana", "https://prod.example/rta", dana)
	place("dee", "https://staging.example/rta", dana)
	place("tobi", "https://staging.example/rta", tobi)
	v, err := capByID(t, "lock.rm").Run(context.Background(), req(map[string]any{"kind": "operator", "name": "dana"}))
	if err != nil {
		t.Fatal(err)
	}
	if got := pairValue(t, v, "still locked"); !strings.Contains(got, "operator dee") || strings.Contains(got, "tobi") {
		t.Errorf("still locked = %q, want the lock on dee alone", got)
	}
	// A server says the same of a key it placed no lock on.
	if verr := notFound(lockdown.KindOperator, "dee", " on lab", "operator dana", ""); verr.Message != "operator dee is under no lock of its own on lab" ||
		verr.Hint != "still locked: operator dana" {
		t.Errorf("nothing to lift = %q (%q)", verr.Message, verr.Hint)
	}
}
