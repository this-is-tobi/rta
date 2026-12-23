package agentlog

import (
	"testing"
	"time"
)

// A tile asks for the verdict every few seconds, and a walk reads the whole record.
func TestAVerdictIsReusedForAsLongAsItIsAskedToBe(t *testing.T) {
	isolate(t)
	if err := Append(Entry{Cap: "sys.cpu", Outcome: Ran, Auth: Open}); err != nil {
		t.Fatal(err)
	}
	walks := 0
	saved := verifyWalk
	t.Cleanup(func() { verifyWalk = saved })
	verifyWalk = func() { walks++ }
	ask := func(age time.Duration, wantWalks int, wantBroken int64, when string) {
		t.Helper()
		rep, err := VerifyWithin(age)
		if err != nil {
			t.Fatal(err)
		}
		if walks != wantWalks || rep.Broken != wantBroken {
			t.Errorf("%s: %d walks and broken at %d, want %d and %d", when, walks, rep.Broken, wantWalks, wantBroken)
		}
	}
	older := func(d time.Duration) {
		lastVerdict.Lock()
		defer lastVerdict.Unlock()
		lastVerdict.at = lastVerdict.at.Add(-d)
	}

	ask(time.Hour, 1, 0, "the first time")
	ask(time.Hour, 1, 0, "asked again")
	appendRaw(t, `{"seq":2,"at":"2026-08-28T00:00:00Z","capability":"kv.get","outcome":"ran","auth":"open","prev":"","seal":"beef"}`+"\n")
	ask(time.Hour, 1, 0, "within the hour, whatever happened since")
	older(2 * time.Hour)
	ask(time.Hour, 2, 2, "after it")
	ask(time.Hour, 2, 2, "a break asked again")
	older(2 * brokenKept)
	ask(time.Hour, 3, 2, "a break, which is looked at again sooner than a record that was whole")

	// Another record is another verdict: a test, or a server told of another directory.
	isolate(t)
	ask(time.Hour, 3, 0, "a record with nothing in it")
}
