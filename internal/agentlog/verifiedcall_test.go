package agentlog

import (
	"os"
	"strings"
	"testing"
)

// The call and the verdict are of one reading: a command that acts on what an entry
// says has to know that the record it was read from held.
func TestACallIsReadWithTheVerdictOnItsRecord(t *testing.T) {
	isolate(t)
	write(t,
		Entry{Cap: "sys.cpu", Outcome: Ran, Auth: Open},
		Entry{Cap: "kv.get", Records: []string{"db"}, Agent: "claude", Outcome: Refused, Auth: Blocked, Code: "core.grant.required"},
		Entry{Cap: "kv.get", Records: []string{"db"}, Agent: "claude", Outcome: Ran, Auth: Standing})

	e, found, rep, err := VerifiedCall(2)
	if err != nil || !found || rep.Broken != 0 || rep.Entries != 3 {
		t.Fatalf("VerifiedCall(2) = found %v, %+v, %v; want the call out of a record of 3 that holds", found, rep, err)
	}
	if e.Seq != 2 || e.Cap != "kv.get" || e.Outcome != Refused || len(e.Records) != 1 || e.Records[0] != "db" {
		t.Errorf("call 2 is %+v", e)
	}
	if _, found, rep, err := VerifiedCall(4); found || err != nil || rep.Broken != 0 {
		t.Errorf("a number past the end: found %v, %+v, %v", found, rep, err)
	}
}

// An entry before the break is handed over with the break: which entries of an edited
// record are to be believed is not for the reader of one of them to work out.
func TestACallOfABrokenRecordIsHandedOverAsOne(t *testing.T) {
	isolate(t)
	for range 4 {
		write(t, Entry{Cap: "kv.get", Records: []string{"db"}, Agent: "claude", Outcome: Refused, Auth: Blocked, Code: "core.grant.required"})
	}
	whole, err := os.ReadFile(Path())
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.SplitAfter(strings.TrimSuffix(string(whole), "\n"), "\n")
	edited := strings.Join(lines[:2], "") + strings.Replace(lines[2], `"db"`, `"prod"`, 1) + lines[3]
	if err := os.WriteFile(Path(), []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, seq := range []int64{1, 3, 4} {
		if _, found, rep, err := VerifiedCall(seq); err != nil || !found || rep.Broken != 3 {
			t.Errorf("VerifiedCall(%d) = found %v, broken at %d, %v; want the call, and the break at 3 said with it", seq, found, rep.Broken, err)
		}
	}
	// Cut short: the entries that are left all check out, and the record does not.
	if err := os.WriteFile(Path(), []byte(strings.Join(lines[:2], "")), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, found, rep, _ := VerifiedCall(1); !found || rep.Broken == 0 {
		t.Errorf("a record cut short: found %v, broken at %d; want it said broken", found, rep.Broken)
	}
}

// An entry that left its arguments out says so, whether or not the records went with them.
func TestAnEntrySaysThatItsArgumentsWereLeftOut(t *testing.T) {
	isolate(t)
	long := strings.Repeat("x", 17000)
	write(t,
		Entry{Cap: "net.send", Records: []string{"10.0.0.7"}, Args: map[string]any{"data": "hello"}, Outcome: Refused, Auth: Blocked},
		Entry{Cap: "net.send", Records: []string{"10.0.0.7"}, Args: map[string]any{"data": long}, Outcome: Refused, Auth: Blocked},
		Entry{Cap: "kv.get", Records: []string{long}, Args: map[string]any{"key": long}, Outcome: Refused, Auth: Blocked},
		Entry{Cap: "sys.cpu", Outcome: Ran, Auth: Open})
	for seq, want := range map[int64][2]bool{1: {false, false}, 2: {true, false}, 3: {true, true}, 4: {false, false}} {
		e, found, _, err := VerifiedCall(seq)
		if err != nil || !found {
			t.Fatalf("call %d: found %v, %v", seq, found, err)
		}
		if got := [2]bool{e.ArgsOmitted(), e.RecordsOmitted()}; got != want {
			t.Errorf("call %d left its arguments and its records out: %v, want %v", seq, got, want)
		}
	}
}
