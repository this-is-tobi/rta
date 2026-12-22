package agentlog

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

// Count is the number Calls returns, read without decoding a line: over every
// segment, past blank lines, and through an entry longer than its buffer. A
// line that does not parse is the one difference, counted as the line it is.
func TestCountIsWhatCallsCountsWithoutDecoding(t *testing.T) {
	isolate(t)
	small(t, 2<<10, 20)
	for i := 0; i < 24; i++ {
		write(t, Entry{Cap: "sys.cpu", Outcome: Ran, Auth: Open, Args: map[string]any{"pad": strings.Repeat("x", 100)}})
	}
	write(t, Entry{Cap: "sys.cpu", Outcome: Ran, Auth: Open, Args: map[string]any{"pad": strings.Repeat("y", 200<<10)}})
	files, err := Segments()
	if err != nil || len(files) < 2 {
		t.Fatalf("want a record over several segments, got %v, %v", files, err)
	}
	f, err := os.OpenFile(files[0], os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, werr := f.WriteString("\n  \nnot json at all\n")
	if cerr := f.Close(); werr != nil || cerr != nil {
		t.Fatal(werr, cerr)
	}

	calls, err := Calls(func(Call) {})
	if err != nil {
		t.Fatal(err)
	}
	n, err := Count()
	if err != nil {
		t.Fatal(err)
	}
	if calls != 25 || n != calls+1 {
		t.Errorf("Count = %d and Calls = %d, want 26 lines holding 25 calls", n, calls)
	}
}

// Calls is what Read(0) was used for by a counter: the same labels, in the
// same order, over every segment, with a line that does not parse skipped
// rather than ending the walk.
func TestCallsSeesWhatReadSees(t *testing.T) {
	isolate(t)
	small(t, 2<<10, 20)
	for i := 0; i < 24; i++ {
		write(t, Entry{Cap: "sys.cpu", Agent: []string{"a", "b"}[i%2], Outcome: []Outcome{Ran, Refused, Failed}[i%3],
			Auth: Open, Args: map[string]any{"pad": strings.Repeat("x", 100)}})
	}
	files, err := Segments()
	if err != nil || len(files) < 2 {
		t.Fatalf("want a record over several segments, got %v, %v", files, err)
	}
	f, err := os.OpenFile(files[0], os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, werr := f.WriteString("not json at all\n\n")
	if cerr := f.Close(); werr != nil || cerr != nil {
		t.Fatal(werr, cerr)
	}

	entries, err := Read(0)
	if err != nil {
		t.Fatal(err)
	}
	var got []Call
	n, err := Calls(func(c Call) { got = append(got, c) })
	if err != nil {
		t.Fatal(err)
	}
	if n != len(entries) || len(got) != len(entries) {
		t.Fatalf("Calls saw %d (returned %d), Read saw %d", len(got), n, len(entries))
	}
	for i, e := range entries {
		if want := (Call{e.Cap, e.Agent, e.Outcome, e.Auth}); got[i] != want {
			t.Fatalf("call %d = %+v, want %+v", i, got[i], want)
		}
	}
}

// What Calls is for: counting a record without holding it. The control is
// Read(0), which does hold it, so the measurement can be seen to tell the two
// apart; the claim is that the live heap at the last entry of the walk has not
// grown with the record. Counted in bytes the collector reports as live after
// a collection, never in time, so a loaded machine cannot fail it.
//
// **After two collections, never one.** A sync.Pool hands what it holds to a
// victim cache at one collection and drops it at the next, so a pooled buffer
// is live after the first and gone after the second. encoding/json pools the
// buffer of the largest value it has encoded, and every write below takes that
// buffer out and puts it back. Measured after one collection, a 6 MiB one that
// TestAnOversizedRowIsBoundedAndAnOldOneIsReadPast had left was live in before
// and freed by the time held was read: the record held, and the live heap 4
// MiB smaller. The control failed on CI whenever the shuffle ran that test
// first on the same processor. A buffer is pooled here on purpose, so a
// measure that counts one fails on every run and not on one in a hundred.
func TestCallsKeepsNothingOfTheRecordItWalks(t *testing.T) {
	isolate(t)
	const total = 400
	pad := strings.Repeat("x", 4<<10)
	for i := 0; i < total; i++ {
		write(t, Entry{Cap: "sys.cpu", Outcome: Ran, Auth: Open, Args: map[string]any{"pad": pad}})
	}
	live := func() int64 {
		runtime.GC()
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return int64(m.HeapAlloc)
	}

	// A pooled buffer, left where a measure taken after one collection would
	// count it in before and not in held, on any number of processors.
	if _, err := json.Marshal(strings.Repeat("x", 6<<20)); err != nil {
		t.Fatal(err)
	}
	before := live()
	entries, err := Read(0)
	if err != nil || len(entries) != total {
		t.Fatalf("Read(0) = %d entries, %v", len(entries), err)
	}
	held := live() - before
	runtime.KeepAlive(entries)
	if held < total*(4<<10)/2 {
		t.Fatalf("holding the record grew the live heap by %d bytes: the control cannot tell holding from not holding", held)
	}

	before = live()
	var during int64
	seen := 0
	if _, err := Calls(func(Call) {
		if seen++; seen == total {
			during = live() - before
		}
	}); err != nil || seen != total {
		t.Fatalf("Calls saw %d, %v", seen, err)
	}
	t.Logf("live heap: holding the record %d bytes, walking it %d", held, during)
	if during > held/4 {
		t.Errorf("the live heap had grown by %d bytes by the last entry, against %d for holding the record: Calls is keeping what it walks", during, held)
	}
}

// A scrape reports the counts and the verdict side by side, so they are of one
// record: an entry written after the record was fixed for the walk is in
// neither, where two walks counted it and did not verify it.
func TestTheCountsAndTheVerdictAreOfTheSameEntries(t *testing.T) {
	isolate(t)
	for i := range 5 {
		if err := Append(Entry{Cap: "kv.get", Agent: fmt.Sprintf("agent-%d", i%2), Outcome: Ran, Auth: Open}); err != nil {
			t.Fatal(err)
		}
	}
	saved := verifyWalk
	t.Cleanup(func() { verifyWalk = saved })
	verifyWalk = func() {
		if err := Append(Entry{Cap: "kv.list", Agent: "late", Outcome: Ran, Auth: Open}); err != nil {
			t.Error(err)
		}
	}
	counts := map[Call]int{}
	rep, n, err := VerifyCalls(func(c Call) { counts[c]++ })
	if err != nil || rep.Broken != 0 {
		t.Fatalf("VerifyCalls = %+v, %v; want a whole record", rep, err)
	}
	if n != 5 || rep.Entries != 5 {
		t.Errorf("counted %d entries and verified %d, want 5 of each", n, rep.Entries)
	}
	want := map[Call]int{
		{Cap: "kv.get", Agent: "agent-0", Outcome: Ran, Auth: Open}: 3,
		{Cap: "kv.get", Agent: "agent-1", Outcome: Ran, Auth: Open}: 2,
	}
	if !maps.Equal(counts, want) {
		t.Errorf("counted %v, want %v", counts, want)
	}
}

// The verdict stops at the first break and the counts do not: what a broken
// record still holds is counted to its end, as Calls counts it, and the
// verdict is the one Verify gives.
func TestABrokenRecordIsStillCountedToItsEnd(t *testing.T) {
	isolate(t)
	for range 6 {
		if err := Append(Entry{Cap: "kv.get", Agent: "a", Outcome: Ran, Auth: Open}); err != nil {
			t.Fatal(err)
		}
	}
	whole, err := os.ReadFile(Path())
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.SplitAfter(strings.TrimSuffix(string(whole), "\n"), "\n")
	for name, broken := range map[string]string{
		"an entry edited":             strings.Join(lines[:2], "") + strings.Replace(lines[2], "kv.get", "kv.rmm", 1) + strings.Join(lines[3:], ""),
		"an entry taken out":          strings.Join(lines[:2], "") + strings.Join(lines[3:], ""),
		"the first entry taken out":   strings.Join(lines[1:], ""),
		"the last entry taken out":    strings.Join(lines[:5], ""),
		"a line that is not an entry": strings.Join(lines[:2], "") + "{ not json\n" + strings.Join(lines[2:], ""),
	} {
		if err := os.WriteFile(Path(), []byte(broken), 0o600); err != nil {
			t.Fatal(err)
		}
		wantRep, err := Verify()
		if err != nil {
			t.Fatal(err)
		}
		wantCounts, counts := map[Call]int{}, map[Call]int{}
		wantN, err := Calls(func(c Call) { wantCounts[c]++ })
		if err != nil {
			t.Fatal(err)
		}
		rep, n, err := VerifyCalls(func(c Call) { counts[c]++ })
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(rep, wantRep) {
			t.Errorf("%s: the verdict is %+v, want Verify's %+v", name, rep, wantRep)
		}
		if n != wantN || !maps.Equal(counts, wantCounts) {
			t.Errorf("%s: counted %d entries %v, want the %d %v that Calls counts", name, n, counts, wantN, wantCounts)
		}
	}
}
