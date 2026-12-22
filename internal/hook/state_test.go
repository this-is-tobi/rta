package hook

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/activity"
	"github.com/this-is-tobi/rta/internal/agentlog"
)

var stateNoon = time.Date(2026, time.December, 21, 12, 0, 0, 0, time.UTC)

func result(min int, call, tool, kind, subject string) activity.Event {
	return activity.Event{V: 1, At: stateNoon.Add(time.Duration(min) * time.Minute), CLI: "claude", Session: "s1",
		Event: activity.EventResult, Call: call, Tool: tool, Kind: kind, Subject: subject, Outcome: activity.OutcomeOK}
}

func observed(s *State, e activity.Event) {
	s.Observe(e, ReachOf(e.Kind, e.Subject, place))
}

func TestAResultSetsTheFirstLegs(t *testing.T) {
	var s State
	page := result(1, "c1", "WebFetch", activity.KindWeb, "https://example.com/issue/7")
	observed(&s, page)
	observed(&s, result(2, "c2", "WebFetch", activity.KindWeb, "https://example.com/other"))
	if s.Untrusted == nil || s.Untrusted.Subject != page.Subject || !s.Untrusted.At.Equal(page.At) {
		t.Fatalf("untrusted = %+v, want the first page", s.Untrusted)
	}
	if s.Secret != nil {
		t.Fatalf("a page set a secret: %+v", s.Secret)
	}
	observed(&s, result(3, "c3", "Bash", activity.KindShell, "cat ~/.aws/credentials"))
	if s.Secret == nil || s.Secret.Kind != activity.KindShell || s.Secret.Subject != "cat ~/.aws/credentials" {
		t.Fatalf("secret = %+v", s.Secret)
	}
}

// A yes is the person letting a send through, which they did for what the
// session had read by then: the untrusted input is cleared, and the secret,
// which is still in the agent's context, is not.
func TestAnAskedCallThatRanIsAYes(t *testing.T) {
	s := State{Asked: map[string]Leg{"c9": {Kind: activity.KindShell, Subject: "git push", At: stateNoon}}}
	observed(&s, result(1, "c1", "WebFetch", activity.KindWeb, "https://example.com"))
	observed(&s, result(2, "c2", "Read", activity.KindRead, ".env"))
	ran := result(3, "c9", "Bash", activity.KindShell, "git push")
	observed(&s, ran)
	if len(s.Asked) != 0 {
		t.Fatalf("the ask is still open: %+v", s.Asked)
	}
	if !s.Yes.Equal(ran.At) || s.Untrusted != nil {
		t.Fatalf("yes = %s, untrusted = %+v; want the yes at the result and no untrusted input", s.Yes, s.Untrusted)
	}
	if s.Secret == nil || s.Secret.Subject != ".env" {
		t.Fatalf("the secret was forgotten: %+v", s.Secret)
	}
}

// What an asked call brought back came after its yes: a curl that sent a body
// also read a page somebody else wrote.
func TestACallsOwnInputCountsAfterItsYes(t *testing.T) {
	s := State{Asked: map[string]Leg{"c9": {}}}
	ran := result(1, "c9", "Bash", activity.KindShell, "curl -d @x https://example.com/hook")
	s.Observe(ran, Untrusted|Outbound)
	if s.Untrusted == nil || s.Untrusted.Subject != ran.Subject {
		t.Fatalf("untrusted = %+v, want the curl's own answer", s.Untrusted)
	}
}

// Copilot CLI names no call: an ask is paired with the result of the same tool
// on the same subject that touched the same.
func TestCopilotPairsAnAskByWhatItsCallIsLike(t *testing.T) {
	like := func(tool, subject, touched string) string {
		return askKey(activity.Event{Tool: tool, Subject: subject, Touched: touched})
	}
	key := like("bash", "git push origin main", "outbound")
	for _, other := range []string{like("bash", "git push origin dev", "outbound"), like("edit", "git push origin main", "outbound"),
		like("bash", "git push origin main", "none")} {
		if key == other {
			t.Fatal("two different calls share a key")
		}
	}
	if askKey(activity.Event{Call: "c1", Tool: "bash", Subject: "x"}) != "c1" {
		t.Fatal("a call id is not the key")
	}
	s := State{Asked: map[string]Leg{key: {}}}
	ran := result(1, "", "bash", activity.KindShell, "git push origin main")
	ran.Touched = "none"
	if observed(&s, ran); len(s.Asked) != 1 || !s.Yes.IsZero() {
		t.Fatalf("another call that starts alike was taken for the yes: asked = %+v, yes = %s", s.Asked, s.Yes)
	}
	ran.Touched = "outbound"
	if observed(&s, ran); len(s.Asked) != 0 || !s.Yes.Equal(ran.At) {
		t.Fatalf("asked = %+v, yes = %s", s.Asked, s.Yes)
	}
}

func TestTwoResultsAtOnceKeepBothLegs(t *testing.T) {
	dir := t.TempDir()
	start := make(chan struct{})
	var wg sync.WaitGroup
	for _, e := range []activity.Event{
		result(1, "c1", "WebFetch", activity.KindWeb, "https://example.com"),
		result(1, "c2", "Read", activity.KindRead, ".env"),
	} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			err := updateState(dir, "claude", "s1", 2*time.Second, func(s *State, _ bool) error {
				observed(s, e)
				return nil
			})
			if err != nil {
				t.Error(err)
			}
		}()
	}
	close(start)
	wg.Wait()
	s, found := readState(statePath(dir, "claude", "s1"))
	if !found || s.Untrusted == nil || s.Secret == nil {
		t.Fatalf("found %v, state %+v: a leg was lost", found, s)
	}
}

func TestAStateFileIsTheOwnersAlone(t *testing.T) {
	dir := t.TempDir()
	path := statePath(dir, "claude", "s1")
	if err := updateState(dir, "claude", "s1", time.Second, func(s *State, found bool) error {
		if found {
			t.Error("a state that was never written was found")
		}
		s.Rules.RuleOfTwo = "ask"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]os.FileMode{path: 0o600, filepath.Dir(path): 0o700 | os.ModeDir} {
		info, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode() != want {
			t.Errorf("%s is %s, want %s", p, info.Mode(), want)
		}
	}

	target := filepath.Join(t.TempDir(), "elsewhere.json")
	if err := os.WriteFile(target, []byte(`{"v":1,"rule_of_two":"ask"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if err := updateState(dir, "claude", "s1", time.Second, func(_ *State, found bool) error {
		if found {
			t.Error("a link was read as the state")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(target); string(got) != `{"v":1,"rule_of_two":"ask"}` {
		t.Errorf("the link's target was written: %s", got)
	}
	if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
		t.Errorf("the state is not a file of its own: %v, %v", info, err)
	}
}

// One session's state is one name, whatever its id holds, and no other
// session's.
// A state written by an rta whose state held only the rule of two reads as
// none, and is rebuilt from the record: read as this shape, its rules would
// be every rule off until the config file changed.
func TestAStateOfTheFirstShapeIsRebuilt(t *testing.T) {
	path := statePath(t.TempDir(), "claude", "s1")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	old := `{"v":1,"print":"abc","rule_of_two":"ask","untrusted":{"kind":"web","at":"2026-12-21T12:00:00Z"}}`
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	if s, found := readState(path); found {
		t.Fatalf("a state of the first shape was read: %+v", s)
	}
}

func TestAStateIsNamedForItsSession(t *testing.T) {
	a, b := statePath("/d", "claude", "s1"), statePath("/d", "claude", "../../s1")
	if a == b || filepath.Dir(a) != filepath.Dir(b) || filepath.Dir(a) != activity.StateDir("/d") {
		t.Fatalf("%s and %s", a, b)
	}
	if statePath("/d", "codex", "s1") == a {
		t.Fatal("two CLIs' sessions of one id share a state")
	}
}

// An ask nobody answered — the person said no, or the CLI never ran it — is
// forgotten after a day, so the file does not grow with every refusal.
func TestAnAskNeverAnsweredIsForgottenAfterADay(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	if err := updateState(dir, "claude", "s1", time.Second, func(s *State, _ bool) error {
		s.Asked = map[string]Leg{"old": {At: now.Add(-25 * time.Hour)}, "new": {At: now.Add(-time.Hour)}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	s, _ := readState(statePath(dir, "claude", "s1"))
	if _, ok := s.Asked["old"]; ok || len(s.Asked) != 1 {
		t.Fatalf("asked = %+v, want only the recent one", s.Asked)
	}
}

func TestRevealForTakesTheNearestUnusedRow(t *testing.T) {
	at := stateNoon
	rows := []agentlog.Brief{
		{At: at.Add(-30 * time.Second), Tool: "kv_get", Revealed: true},
		{At: at.Add(-4 * time.Second), Tool: "kv_get", Revealed: true},
		{At: at.Add(-time.Second), Tool: "kv_get", Revealed: true},
		{At: at.Add(-time.Second), Tool: "vault_kv_get", Revealed: true},
	}
	used := map[int]bool{}
	if !revealFor(rows, used, "kv_get", at) || !used[2] {
		t.Fatalf("used = %v, want the row a second before", used)
	}
	if !revealFor(rows, used, "kv_get", at) || !used[1] {
		t.Fatalf("used = %v, want the next nearest", used)
	}
	if revealFor(rows, used, "kv_get", at) {
		t.Fatal("a row half a minute before the result was taken as its reveal")
	}
	if revealFor(rows, used, "pg_query", at) {
		t.Fatal("another tool's row was taken")
	}
}
