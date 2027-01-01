package grant

import (
	"os"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/atomicfile"
)

func TestAGrantTakenBackNoLongerStandsForACallOnItsWay(t *testing.T) {
	through := Grant{Target: "pg.query", Profile: "staging", ProfilePin: "pin", Agent: "claude", MaxUses: 1}
	by := Caller{Agent: "claude", Profile: "staging", Pin: "pin"}
	for name, tc := range map[string]struct {
		meanwhile func(t *testing.T)
		active    string
		want      bool
	}{
		"nothing happened":                {func(*testing.T) {}, "", false},
		"its environment was switched on": {func(*testing.T) {}, "staging", false},
		"another environment was":         {func(*testing.T) {}, "prod", true},
		"revoked":                         {func(t *testing.T) { leave(t) }, "", true},
		"revoked, and another one is there": {func(t *testing.T) {
			leave(t)
			issue(t, Grant{Target: "pg.other", Profile: "staging", ProfilePin: "pin", Agent: "claude"})
		}, "", true},
		"issued again": {func(t *testing.T) { leave(t); issue(t, through) }, "", false},
		"its end came": {func(t *testing.T) {
			over := through
			over.Issued, over.Expires = time.Now(), time.Now().Add(50*time.Millisecond)
			leave(t)
			issue(t, over)
			time.Sleep(time.Until(over.Expires))
		}, "", true},
		"the grants can no longer be read": {func(t *testing.T) { garble(t) }, "", true},
	} {
		t.Run(name, func(t *testing.T) {
			setup(t)
			held := through
			held.Issued = time.Now().Add(-time.Minute)
			// Used up by the call itself, which takes nothing back.
			held.Uses = 1
			issue(t, held)
			tc.meanwhile(t)
			by.Active = tc.active
			if got := Withdrawn([]Grant{held}, by); got != tc.want {
				t.Errorf("withdrawn: %v, want %v", got, tc.want)
			}
		})
	}
	if Withdrawn(nil, by) {
		t.Error("a call that no grant let through has none to lose")
	}
}

// leave is the grants with nothing in them, as revoking the last one leaves them.
func leave(t *testing.T) {
	t.Helper()
	if verr := Save(nil); verr != nil {
		t.Fatal(verr)
	}
}

func garble(t *testing.T) {
	t.Helper()
	if _, err := os.Stat(Path()); err != nil {
		t.Fatal(err)
	}
	if err := atomicfile.Write(Path(), []byte("not a store of grants"), 0o600); err != nil {
		t.Fatal(err)
	}
}
