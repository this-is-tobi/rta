package grant

import (
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/this-is-tobi/rta/pkg/view"
)

// Whoever holds the grants issues several without a wait before each, and what another process
// writes comes after the last of them and is lost by none.
func TestGrantsAreIssuedUnderOneWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		setup(t)
		at := func(scope, note string) Grant {
			now := time.Now()
			return Grant{Target: "kv.get", Scope: scope, Note: note, Issued: now, Expires: now.Add(time.Hour)}
		}
		if verr := Issue(at("a", "before"), true); verr != nil {
			t.Fatal(verr)
		}
		held, verr := Hold()
		if verr != nil {
			t.Fatal(verr)
		}
		theirs := make(chan *view.Error, 1)
		go func() { theirs <- Issue(at("c", "another process"), true) }()
		synctest.Wait()

		began := time.Now()
		if old, verr := held.Issue(at("a", "after")); verr != nil || old == nil || old.Note != "before" {
			t.Errorf("issued over %+v, %v, want over the one before", old, verr)
		}
		if old, verr := held.Issue(at("b", "after")); verr != nil || old != nil {
			t.Errorf("issued over %+v, %v, want over none", old, verr)
		}
		if took := time.Since(began); took != 0 {
			t.Errorf("two grants took %s with the grants held", took)
		}
		if grants, _ := Load(); len(grants) != 2 {
			t.Errorf("%d grants stand with the grants held, want the two issued under it", len(grants))
		}
		held.Release()
		held.Release()
		if verr := <-theirs; verr != nil {
			t.Fatal(verr)
		}
		if grants, _ := Load(); len(grants) != 3 {
			t.Errorf("%d grants stand, want all three", len(grants))
		}

		// Let go, it is as if there were none: a grant is not written without the lock.
		others, verr := Hold()
		if verr != nil {
			t.Fatal(verr)
		}
		defer others.Release()
		for name, h := range map[string]*Held{"let go": held, "none": nil} {
			if _, verr := h.Issue(at("d", name)); verr == nil || verr.Code != "core.grant.lock" {
				t.Errorf("%s: answered %v while another process has the grants, want core.grant.lock", name, verr)
			}
		}
	})
}

// Grants that stay in use say that nothing was done, and a directory nobody can write says what
// is to be done about that.
func TestTheGrantsThatCannotBeHeldSayWhatToDo(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		setup(t)
		held, verr := Hold()
		if verr != nil {
			t.Fatal(verr)
		}
		defer held.Release()
		if _, verr := Hold(); verr == nil || verr.Code != "core.grant.lock" || verr.Hint != "nothing was issued, so it can be run again as it was" {
			t.Errorf("in use: %+v", verr)
		}
	})
	if os.Geteuid() == 0 {
		t.Skip("root can write a directory whatever its mode")
	}
	dir := filepath.Join(t.TempDir(), "ro")
	if err := os.Mkdir(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RTA_DATA_DIR", dir)
	_, want := acquireLock()
	if _, verr := Hold(); verr == nil || verr.Code != "core.dir.unwritable" || verr.Hint != want.Hint {
		t.Errorf("a directory that cannot be written: %+v, want %+v", verr, want)
	}
}
