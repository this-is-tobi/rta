package mcp

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/lockdown"
	"github.com/this-is-tobi/rta/internal/operator"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A roster is one server's, and so are its labels: two servers of one account may both
// know a `tobi`, who are two people, and may know one person under two labels. These
// tests run staging and prod over one lock file, with a `tobi` on each whose keys differ,
// and one key that prod calls dana and staging dee.
type twoServers struct {
	t                       *testing.T
	staging, prod           string
	contractor, stagingTobi operator.Signer
	oncall, prodTobi, dana  operator.Signer
}

func newTwoServers(t *testing.T) *twoServers {
	t.Helper()
	s := &twoServers{t: t}
	enroll := func(label string) (operator.Signer, string) {
		t.Setenv("RTA_DATA_DIR", t.TempDir())
		signer, _ := enrolled(t, label)
		line, verr := operator.RosterLine(label)
		if verr != nil {
			t.Fatal(verr)
		}
		return signer, line + "\n"
	}
	roster := func(lines ...string) operator.Roster {
		path := t.TempDir() + "/operators"
		if err := os.WriteFile(path, []byte(strings.Join(lines, "")), 0o600); err != nil {
			t.Fatal(err)
		}
		r, _, err := operator.LoadRoster(path)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	var contractor, stagingTobi, oncall, prodTobi, dana string
	s.contractor, contractor = enroll("contractor")
	s.stagingTobi, stagingTobi = enroll("tobi")
	s.oncall, oncall = enroll("oncall")
	s.prodTobi, prodTobi = enroll("tobi")
	s.dana, dana = enroll("dana")
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	s.staging = startOperatorWith(t, OperatorConfig{Agent: "staging",
		Roster: roster(contractor, stagingTobi, "dee"+strings.TrimPrefix(dana, "dana"))})
	s.prod = startOperatorWith(t, OperatorConfig{Agent: "prod", Roster: roster(oncall, prodTobi, dana)})
	return s
}

func (s *twoServers) call(by operator.Signer, addr, verb, payload string) (int, []byte) {
	s.t.Helper()
	return postEnvelope(s.t, addr, by.Sign("http://"+addr, fetchChallenge(s.t, addr), verb, []byte(payload)))
}

// done is call, where the server is to do what it is asked.
func (s *twoServers) done(by operator.Signer, addr, verb, payload string) string {
	s.t.Helper()
	status, body := s.call(by, addr, verb, payload)
	if status != http.StatusOK {
		s.t.Fatalf("%s %s: %d %s", verb, payload, status, body)
	}
	return string(body)
}

// frozen is the refusal a locked key is answered with, and nil for a key that works.
func (s *twoServers) frozen(by operator.Signer, addr string) *view.Error {
	s.t.Helper()
	status, body := s.call(by, addr, operator.VerbStatus, "")
	if status == http.StatusOK {
		return nil
	}
	var refused struct{ Error view.Error }
	if err := json.Unmarshal(body, &refused); err != nil || refused.Error.Code != "core.lock.operator" {
		s.t.Fatalf("a key that is not locked is refused: %d %s", status, body)
	}
	return &refused.Error
}

// terminal places a lock on the operator label as `rta lock add` does.
func (s *twoServers) terminal(label string) {
	s.t.Helper()
	l, verr := lockdown.Build("operator", label, "at the terminal", "", "terminal")
	if verr != nil {
		s.t.Fatal(verr)
	}
	if verr := lockdown.Add(l); verr != nil {
		s.t.Fatal(verr)
	}
}

// keyOf is the public key a signer's roster line has, whole.
func keyOf(t *testing.T, s operator.Signer) string {
	t.Helper()
	_, key, ok := strings.Cut(s.RosterLine("x"), " ")
	if !ok {
		t.Fatal("the roster line has no key")
	}
	return key
}

const onTobi = `{"kind":"operator","name":"tobi"}`

func TestALockOnAnOperatorIsAnotherServersToLiftNorToFeel(t *testing.T) {
	s := newTwoServers(t)
	s.done(s.oncall, s.prod, operator.VerbLockAdd, onTobi)
	if s.frozen(s.prodTobi, s.prod) == nil {
		t.Fatal("prod's tobi is not held by the lock prod placed")
	}
	if verr := s.frozen(s.stagingTobi, s.staging); verr != nil {
		t.Errorf("staging's tobi, who has another key, is held by prod's lock: %v", verr)
	}

	// Staging's operators are not told of it, and may not end it.
	if body := s.done(s.contractor, s.staging, operator.VerbLockList, ""); strings.Contains(body, "tobi") {
		t.Errorf("staging lists prod's lock on another key: %s", body)
	}
	if _, body := s.call(s.contractor, s.staging, operator.VerbLockRm, onTobi); errCode(t, body) != "core.operator.lock.scope" {
		t.Errorf("staging answers a lift of prod's lock with %s", body)
	}
	if s.frozen(s.prodTobi, s.prod) == nil {
		t.Error("prod's tobi was let go through staging")
	}

	// Its own lock on its own tobi stands beside that one, and goes by itself.
	s.done(s.contractor, s.staging, operator.VerbLockAdd, onTobi)
	if s.frozen(s.stagingTobi, s.staging) == nil {
		t.Error("staging's tobi is not held by the lock staging placed")
	}
	if body := s.done(s.contractor, s.staging, operator.VerbLockRm, onTobi); !strings.Contains(body, `"removed":true`) || strings.Contains(body, "standing") {
		t.Errorf("staging lifts its own lock: %s", body)
	}
	if verr := s.frozen(s.stagingTobi, s.staging); verr != nil {
		t.Errorf("staging's tobi is still held: %v", verr)
	}
	if s.frozen(s.prodTobi, s.prod) == nil {
		t.Error("staging lifted prod's lock with its own")
	}

	// And staging's lock leaves prod's tobi alone.
	s.done(s.oncall, s.prod, operator.VerbLockRm, onTobi)
	s.done(s.contractor, s.staging, operator.VerbLockAdd, onTobi)
	if verr := s.frozen(s.prodTobi, s.prod); verr != nil {
		t.Errorf("prod's tobi is held by the lock staging placed on its own: %v", verr)
	}
}

// A key that is reported stolen is stolen everywhere, whatever each server calls it.
func TestALockOnAnOperatorHoldsItsKeyOnEveryServerThatEnrollsIt(t *testing.T) {
	s := newTwoServers(t)
	s.done(s.oncall, s.prod, operator.VerbLockAdd, `{"kind":"operator","name":"dana","note":"key reported stolen"}`)
	there, here := s.frozen(s.dana, s.staging), s.frozen(s.dana, s.prod)
	if there == nil || here == nil {
		t.Fatalf("held on staging: %v, on prod: %v, want both", there, here)
	}
	if !strings.Contains(there.Message, "key reported stolen") {
		t.Errorf("staging does not say why: %v", there)
	}
	// Who may lift it is prod's to say, and staging sends to the terminal.
	if want := "`rta lock rm dana --kind operator --server <name>`"; !strings.Contains(here.Hint, want) {
		t.Errorf("prod's hint does not name %s: %s", want, here.Hint)
	}
	if want := "`rta lock rm dana --kind operator`"; !strings.Contains(there.Hint, want) || strings.Contains(there.Hint, "--server") {
		t.Errorf("staging's hint is not %s at the machine: %s", want, there.Hint)
	}
	if body := s.done(s.contractor, s.staging, operator.VerbLockList, ""); !strings.Contains(body, `"name":"dana"`) {
		t.Errorf("staging does not list a lock that holds a key it enrolls: %s", body)
	}
	if _, body := s.call(s.contractor, s.staging, operator.VerbLockRm, `{"kind":"operator","name":"dana"}`); errCode(t, body) != "core.operator.lock.scope" {
		t.Errorf("staging answers a lift of it with %s", body)
	}
	// Nor does staging call dee free, on whom it placed nothing, and its own lock on dee is
	// a second one on the same key.
	if body := s.done(s.contractor, s.staging, operator.VerbLockRm, `{"kind":"operator","name":"dee"}`); !strings.Contains(body, `"removed":false`) || !strings.Contains(body, `"standing"`) {
		t.Errorf("staging has no lock on dee, and does not say that dana's holds the key: %s", body)
	}
	s.done(s.contractor, s.staging, operator.VerbLockAdd, `{"kind":"operator","name":"dee"}`)
	body := s.done(s.contractor, s.staging, operator.VerbLockRm, `{"kind":"operator","name":"dee"}`)
	if !strings.Contains(body, `"standing":[{"kind":"operator","name":"dana"`) {
		t.Errorf("staging lifted its lock on dee and does not say that dana's holds the key: %s", body)
	}
	s.done(s.oncall, s.prod, operator.VerbLockRm, `{"kind":"operator","name":"dana"}`)
	if there, here := s.frozen(s.dana, s.staging), s.frozen(s.dana, s.prod); there != nil || here != nil {
		t.Errorf("lifted through prod, and still held on staging: %v, on prod: %v", there, here)
	}
}

// The terminal has a label and no roster to read a key from, so its lock is on whoever
// carries the label, on every server, and is lifted where it was placed.
func TestATerminalsLockOnALabelHoldsItOnEveryServerAndIsLiftedThere(t *testing.T) {
	s := newTwoServers(t)
	s.terminal("tobi")
	for _, at := range []struct {
		addr       string
		tobi, full operator.Signer
	}{{s.staging, s.stagingTobi, s.contractor}, {s.prod, s.prodTobi, s.oncall}} {
		held := s.frozen(at.tobi, at.addr)
		if held == nil {
			t.Fatal("a tobi is not held by the terminal's lock")
		}
		if strings.Contains(held.Hint, "--server") {
			t.Errorf("the refusal sends to an operator who may not lift it: %s", held.Hint)
		}
		if body := s.done(at.full, at.addr, operator.VerbLockList, ""); !strings.Contains(body, `"name":"tobi"`) {
			t.Errorf("a lock that holds here is not listed: %s", body)
		}
		if _, body := s.call(at.full, at.addr, operator.VerbLockRm, onTobi); errCode(t, body) != "core.operator.lock.scope" {
			t.Errorf("the terminal's lock is lifted through a server: %s", body)
		}
		// A lock of the server's own goes beside it, and lifting that one says what is left.
		s.done(at.full, at.addr, operator.VerbLockAdd, onTobi)
		if body := s.done(at.full, at.addr, operator.VerbLockRm, onTobi); !strings.Contains(body, `"removed":true`) || !strings.Contains(body, `"note":"at the terminal"`) {
			t.Errorf("the server's lock is lifted and the terminal's is not said to stand: %s", body)
		}
		if s.frozen(at.tobi, at.addr) == nil {
			t.Error("the terminal's lock went with the server's")
		}
	}
	// The terminal lifts them all by the name.
	s.done(s.oncall, s.prod, operator.VerbLockAdd, onTobi)
	s.done(s.contractor, s.staging, operator.VerbLockAdd, onTobi)
	if _, _, verr := lockdown.Remove(lockdown.KindOperator, "tobi"); verr != nil {
		t.Fatal(verr)
	}
	if a, b := s.frozen(s.stagingTobi, s.staging), s.frozen(s.prodTobi, s.prod); a != nil || b != nil {
		t.Errorf("lifted at the terminal, and still held: %v, %v", a, b)
	}
}

// The terminal's lock on a label is no reason to let go of the key a server locked under it,
// which another server may enroll under another label: the two stand beside each other.
func TestATerminalsLockLeavesTheKeysThatServersHold(t *testing.T) {
	s := newTwoServers(t)
	s.done(s.oncall, s.prod, operator.VerbLockAdd, `{"kind":"operator","name":"dana"}`)
	s.terminal("dana")
	if here, there := s.frozen(s.dana, s.prod), s.frozen(s.dana, s.staging); here == nil || there == nil {
		t.Errorf("after the terminal's lock, held on prod: %v, on staging: %v, want both", here, there)
	}
	// The terminal lifts what is under the name, wherever it was placed.
	if lifted, _, verr := lockdown.Remove(lockdown.KindOperator, "dana"); verr != nil || len(lifted) != 2 {
		t.Errorf("the terminal lifted %+v, %v, want both", lifted, verr)
	}
	if here, there := s.frozen(s.dana, s.prod), s.frozen(s.dana, s.staging); here != nil || there != nil {
		t.Errorf("lifted at the terminal, and held on prod: %v, on staging: %v", here, there)
	}
}

// Locks written before they held a key name a label alone, and go on holding it on every
// server: read as holding nobody, an upgrade would have let every locked operator go.
func TestALockWithNoKeyInItHoldsTheLabel(t *testing.T) {
	s := newTwoServers(t)
	l, verr := lockdown.Build("operator", "tobi", "", "", "operator:oncall")
	if verr != nil {
		t.Fatal(verr)
	}
	l.Via = "http://" + s.prod
	if verr := lockdown.Add(l); verr != nil {
		t.Fatal(verr)
	}
	if s.frozen(s.prodTobi, s.prod) == nil || s.frozen(s.stagingTobi, s.staging) == nil {
		t.Error("a lock on the label alone does not hold it on both servers")
	}
	if body := s.done(s.contractor, s.staging, operator.VerbLockList, ""); !strings.Contains(body, `"name":"tobi"`) {
		t.Errorf("a lock that holds here is not listed: %s", body)
	}
	if _, body := s.call(s.contractor, s.staging, operator.VerbLockRm, onTobi); errCode(t, body) != "core.operator.lock.scope" {
		t.Errorf("staging answers a lift of prod's lock with %s", body)
	}
	s.done(s.oncall, s.prod, operator.VerbLockRm, onTobi)
	if s.frozen(s.prodTobi, s.prod) != nil {
		t.Error("prod could not lift the lock it placed")
	}
}

// The key is the server's to fill, from its roster: one the client sends is not read.
func TestAClientDoesNotSayWhichKeyALockHolds(t *testing.T) {
	s := newTwoServers(t)
	s.done(s.oncall, s.prod, operator.VerbLockAdd,
		`{"kind":"operator","name":"tobi","keys":["`+keyOf(t, s.stagingTobi)+`"]}`)
	locks, verr := lockdown.Load()
	if verr != nil || len(locks) != 1 || len(locks[0].Keys) != 1 || locks[0].Keys[0] != keyOf(t, s.prodTobi) {
		t.Errorf("the lock holds %+v, %v, want prod's tobi's key %s", locks, verr, keyOf(t, s.prodTobi))
	}
	if _, body := s.call(s.contractor, s.staging, operator.VerbLockAdd, `{"kind":"operator","name":"oncall"}`); errCode(t, body) != "core.operator.lock.scope" {
		t.Errorf("staging placed a lock on a label its roster does not have: %s", body)
	}
}

// What the lock file refuses a call that was under way when its key was locked is the
// refusal the key gets from then on, and not a fault of the server.
func TestACallUnderWayWhenItsKeyIsLockedChangesNoLock(t *testing.T) {
	s := newTwoServers(t)
	const on = `{"kind":"operator","name":"contractor"}`
	s.done(s.stagingTobi, s.staging, operator.VerbLockAdd, on)
	h := &operatorHandler{cfg: OperatorConfig{Agent: "staging", URL: "http://" + s.staging}}
	id := operator.Identity{Label: "contractor", Key: keyOf(t, s.contractor), Role: operator.RoleFull}
	for verb, payload := range map[string]string{
		operator.VerbLockRm:  on,
		operator.VerbLockAdd: `{"kind":"agent","name":"staging"}`,
	} {
		_, verr := h.dispatch(operator.Envelope{Verb: verb, Payload: []byte(payload)}, id)
		if verr == nil || verr.Code != "core.lock.operator" || !strings.Contains(verr.Hint, "another full operator lifts it") {
			t.Errorf("%s answered %v, want what a locked key is told", verb, verr)
			continue
		}
		if got := statusFor(verr.Code); got != http.StatusForbidden {
			t.Errorf("%s: status %d, want 403", verb, got)
		}
	}
	if s.frozen(s.contractor, s.staging) == nil {
		t.Error("the key is free again")
	}
}
