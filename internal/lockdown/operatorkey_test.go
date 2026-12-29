package lockdown

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/seal"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// aKey is a public key as a roster has it, made for the test.
func aKey(t *testing.T) string {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(pub)
}

// through is a lock on an operator as a server places one: from its own roster, on the
// key it has under the label.
func through(t *testing.T, url, label, note string, keys ...string) Lock {
	t.Helper()
	l, verr := Build("operator", label, note, "", "operator:oncall")
	if verr != nil {
		t.Fatal(verr)
	}
	l.Via, l.Keys = url, keys
	if verr := Add(l); verr != nil {
		t.Fatal(verr)
	}
	return l
}

const (
	prodURL    = "https://prod.example/rta"
	stagingURL = "https://staging.example/rta"
)

// notes is the note of every lock on file, which is what these tests know one by.
func notes(t *testing.T) []string {
	t.Helper()
	locks, verr := Load()
	if verr != nil {
		t.Fatal(verr)
	}
	out := []string{}
	for _, l := range locks {
		out = append(out, l.Note)
	}
	return out
}

func wantNotes(t *testing.T, when string, want ...string) {
	t.Helper()
	if got := notes(t); !reflect.DeepEqual(got, append([]string{}, want...)) {
		t.Errorf("%s: the locks are %q, want %q", when, got, want)
	}
}

// A lock that has a key holds that key and nobody else of the name, and one that has
// none holds whoever carries the label.
func TestALockOnAnOperatorHoldsTheKeyItNames(t *testing.T) {
	theirs, another := aKey(t), aKey(t)
	for _, c := range []struct {
		name, label, key string
		keys             []string
		held             bool
	}{
		{"the key under its label", "tobi", theirs, []string{theirs}, true},
		{"the key under another label", "dee", theirs, []string{theirs}, true},
		{"another key under the label", "tobi", another, []string{theirs}, false},
		{"no key asked of a lock that has one", "tobi", "", []string{theirs}, false},
		{"the label, and no key in the lock", "tobi", another, nil, true},
		{"another label, and no key in the lock", "dee", another, nil, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			fresh(t)
			through(t, prodURL, "tobi", "", c.keys...)
			if l, _ := NewPin().Frozen(KindOperator, c.label, c.key); (l != nil) != c.held {
				t.Errorf("held = %v, want %v", l != nil, c.held)
			}
		})
	}
	// The key is an operator's alone: on another kind it would be a lock that holds nobody.
	if l := (Lock{Kind: KindAgent, Name: "claude", Keys: []string{theirs}}); !l.holds(KindAgent, "claude", "") {
		t.Error("a lock on an agent stopped holding it for a key beside it")
	}
}

// A fingerprint is short enough to search a key for, so two keys may share one, and what a
// lock holds is told by the whole key.
func TestTwoKeysOfOneFingerprintAreTwoKeys(t *testing.T) {
	fresh(t)
	was := fingerprint
	fingerprint = func(ed25519.PublicKey) string { return "0a1b2c3d" }
	t.Cleanup(func() { fingerprint = was })
	theirs, another := aKey(t), aKey(t)
	l := through(t, prodURL, "tobi", "", theirs)
	if other := (Lock{Keys: []string{another}}); l.Fingerprints() != other.Fingerprints() {
		t.Fatalf("shown as %q and %q, want one fingerprint", l.Fingerprints(), other.Fingerprints())
	}
	if got := l.Label(); got != "tobi (operator key 0a1b2c3d)" {
		t.Errorf("the lock is on %q in a sentence, want its key by the fingerprint", got)
	}
	if held, _ := NewPin().Frozen(KindOperator, "tobi", theirs); held == nil {
		t.Error("the key in the lock is not held")
	}
	if held, _ := NewPin().Frozen(KindOperator, "tobi", another); held != nil {
		t.Error("another key of the same fingerprint is held")
	}
}

// Another machine's answer says what it likes in a key, and is shown on a terminal.
func TestAKeyThatIsNotOneIsNotShown(t *testing.T) {
	if got := (Lock{Keys: []string{"0a1b2c3d\x1b[2J"}}).Fingerprints(); got != "unreadable" {
		t.Errorf("a key that is not one is shown as %q", got)
	}
}

// The terminal's lock on a label and each server's on the key it has under it are locks of
// their own: each place replaces the one it placed, and the terminal lifts all of them.
func TestLocksOnAnOperatorStandBesideEachOther(t *testing.T) {
	fresh(t)
	prodKey, stagingKey := aKey(t), aKey(t)
	mustAdd(t, "operator", "tobi", "terminal", "")
	through(t, prodURL, "tobi", "prod", prodKey)
	through(t, stagingURL, "tobi", "staging", stagingKey)
	wantNotes(t, "one of each", "terminal", "prod", "staging")
	through(t, prodURL, "tobi", "prod again", prodKey)
	wantNotes(t, "prod's placed again", "terminal", "staging", "prod again")

	lifted, left, verr := RemoveAs(Asker{May: func(l Lock) bool { return l.Via == stagingURL }}, KindOperator, "tobi")
	if verr != nil || len(lifted) != 1 || lifted[0].Note != "staging" || len(left) != 2 {
		t.Errorf("lifting staging's answered %+v and %+v, %v", lifted, left, verr)
	}
	wantNotes(t, "staging's lifted", "terminal", "prod again")

	// The terminal's again: its own row alone, with the note and the window it has now.
	placed := mustAdd(t, "operator", "tobi", "terminal again", "2h")
	wantNotes(t, "the terminal's placed again", "prod again", "terminal again")
	if locks, _ := Load(); len(locks) != 2 || !locks[1].Expires.Equal(placed.Expires) || !locks[1].At.Equal(placed.At) || len(locks[0].Keys) != 1 {
		t.Errorf("the locks are %+v, want the terminal's as it was placed last, and prod's with its key", locks)
	}
	through(t, prodURL, "tobi", "prod", prodKey)
	lifted, left, verr = Remove(KindOperator, "tobi")
	if verr != nil || len(lifted) != 2 || len(left) != 0 {
		t.Errorf("lifting at the terminal answered %+v and %+v, %v", lifted, left, verr)
	}
	wantNotes(t, "lifted at the terminal")
}

// Where a server may lift a lock is where its operators are told to: an operator's through
// the server that placed it alone, as a machine-wide one, and its own agent's in any case.
func TestALockOnAnOperatorIsLiftedWhereItWasPlaced(t *testing.T) {
	for _, c := range []struct {
		l    Lock
		want string
	}{
		{Lock{Kind: KindOperator, Name: "tobi", Via: prodURL}, "`rta lock rm tobi --kind operator --server prod`"},
		{Lock{Kind: KindOperator, Name: "tobi", Via: stagingURL}, "`rta lock rm tobi --kind operator` at that machine's terminal"},
		{Lock{Kind: KindOperator, Name: "tobi"}, "`rta lock rm tobi --kind operator` at that machine's terminal"},
		{Lock{Kind: KindAgent, Name: "claude"}, "`rta lock rm claude --server prod`"},
	} {
		if got := c.l.LiftOn(plugin.SurfaceCLI, "prod", prodURL); got != c.want {
			t.Errorf("%+v is lifted with %s, want %s", c.l, got, c.want)
		}
	}
}

// A file written before a lock had a key in it verifies, byte for byte what that rta sealed,
// and a key in a row is under the seal as the rest of the row is.
func TestAFileWrittenWithoutKeysVerifies(t *testing.T) {
	fresh(t)
	key, verr := sealKey(true)
	if verr != nil {
		t.Fatal(verr)
	}
	write := func(rows, sealed string) {
		t.Helper()
		doc, err := json.Marshal(map[string]any{"seal": seal.MAC(key, []byte(sealed)), "locks": json.RawMessage(rows)})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(Path(), doc, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const row = `"kind":"operator","name":"tobi","by":"operator:oncall","via":"https://prod.example/rta"`
	const at = `,"at":"2026-01-02T03:04:05Z","expires":"0001-01-01T00:00:00Z"}]`
	theirs := aKey(t)
	old := `[{` + row + at
	write(old, old)
	if l, alarm := NewPin().Frozen(KindOperator, "tobi", theirs); l == nil || l.Held() || alarm != "" {
		t.Errorf("a file of an older rta holds %+v, %q", l, alarm)
	}
	keyed := `[{` + row + `,"keys":["` + theirs + `"]` + at
	write(keyed, keyed)
	if locks, verr := Load(); verr != nil || len(locks) != 1 {
		t.Errorf("a file with a key in it: %+v, %v", locks, verr)
	}
	write(keyed, old)
	if _, verr := Load(); verr == nil || verr.Code != "core.lock.forged" {
		t.Errorf("a key somebody wrote into a row: %v, want core.lock.forged", verr)
	}
}

// A lock whose key is not one would hold nobody and read as if it held somebody. Skipped, it
// would be a lock that went without a word, so the file is one that cannot be read, seal or no
// seal: nothing is let through, and nothing is written over it.
func TestAKeyThatIsNotOneIsAFileThatCannotBeRead(t *testing.T) {
	for _, bad := range []string{"", "0a1b2c3d", aKey(t) + "=", aKey(t)[4:], aKey(t) + "\n"} {
		fresh(t)
		mustAdd(t, "agent", "claude", "", "")
		if verr := mutate(func(stored []Lock) ([]Lock, bool) {
			return append(stored, Lock{Kind: KindOperator, Name: "tobi", Via: prodURL, Keys: []string{aKey(t), bad}, At: time.Now()}), true
		}); verr != nil {
			t.Fatal(verr)
		}
		before, _ := os.ReadFile(Path())
		if _, verr := Load(); verr == nil || verr.Code != "core.lock.read" || verr.Hint == "" {
			t.Errorf("a lock on the key %q is read as %v, want core.lock.read and what to do", bad, verr)
		}
		if l, alarm := NewPin().Frozen(KindOperator, "dana", aKey(t)); !held(l) || alarm == "" {
			t.Errorf("a server that cannot read its locks answers %+v, %q", l, alarm)
		}
		if _, _, verr := Remove(KindAgent, "claude"); verr == nil {
			t.Error("a file that cannot be read was written over")
		}
		if after, _ := os.ReadFile(Path()); string(after) != string(before) {
			t.Error("the file changed")
		}
	}
}

// A lock placed again lets go nobody the one before it held. A roster that gives a label a
// new key makes the next lock on it one on that key, and the old key is the one that was
// locked first, for a reason, and that another server may still enroll. So is whoever has
// the label, for a lock written before it held a key.
func TestALockPlacedAgainLetsNoKeyGo(t *testing.T) {
	was, is := aKey(t), aKey(t)
	for _, c := range []struct {
		name          string
		first, second []string
		want          []string
	}{
		{"the same key", []string{was}, []string{was}, []string{"second"}},
		{"another key", []string{was}, []string{is}, []string{"first", "second"}},
		{"the label, and then a key", nil, []string{is}, []string{"first", "second"}},
		{"a key, and then the label", []string{was}, nil, []string{"first", "second"}},
		{"the label again", nil, nil, []string{"second"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			fresh(t)
			through(t, prodURL, "tobi", "first", c.first...)
			through(t, prodURL, "tobi", "second", c.second...)
			wantNotes(t, "placed again", c.want...)
			if lifted, left, verr := Remove(KindOperator, "tobi"); verr != nil || len(lifted) != len(c.want) || len(left) != 0 {
				t.Errorf("one lift took %d and left %d, %v, want all of them gone", len(lifted), len(left), verr)
			}
		})
	}
}

// A change of the locks waits for the file, and the lock that stops whoever asked for it
// may be placed in the meantime. It is refused then, whatever it was allowed when it was
// sent: a stolen key lifted the lock on itself with calls that were already under way.
func TestALockedOperatorChangesNoLock(t *testing.T) {
	key, other := aKey(t), aKey(t)
	for _, c := range []struct {
		name string
		lock func(t *testing.T)
		free bool
	}{
		{"its key, through a server", func(t *testing.T) { through(t, prodURL, "contractor", "stolen", key) }, false},
		{"its key, under another label", func(t *testing.T) { through(t, prodURL, "dee", "stolen", key) }, false},
		{"its label, at the terminal", func(t *testing.T) { mustAdd(t, "operator", "contractor", "stolen", "") }, false},
		{"its label, on another's key", func(t *testing.T) { through(t, prodURL, "contractor", "stolen", other) }, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			fresh(t)
			c.lock(t)
			before, _ := os.ReadFile(Path())
			asker := Asker{Label: "contractor", Key: key, May: func(Lock) bool { return true },
				Refused: func(l Lock) *view.Error { return view.Errorf("test.locked", "%s", l.Note) }}
			brief, verr := Build("operator", "contractor", "", "1s", "operator:contractor")
			if verr != nil {
				t.Fatal(verr)
			}
			brief.Via, brief.Keys = prodURL, []string{key}
			_, _, lifting := RemoveAs(asker, KindOperator, "contractor")
			_, placing := AddAs(asker, brief)
			if c.free {
				if placing != nil || lifting != nil {
					t.Errorf("a key no lock is on is refused: %v, %v", placing, lifting)
				}
				return
			}
			for what, verr := range map[string]*view.Error{"placing": placing, "lifting": lifting} {
				if verr == nil || verr.Code != "test.locked" || verr.Message != "stolen" {
					t.Errorf("%s answered %v, want what a locked operator is told", what, verr)
				}
			}
			if after, _ := os.ReadFile(Path()); string(after) != string(before) {
				t.Errorf("the locks changed:\n%s\nwere\n%s", after, before)
			}
		})
	}
}
