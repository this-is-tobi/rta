package theme

import (
	"math/rand/v2"
	"strings"
	"testing"
)

func TestAVerdictEndsAtTheFirstSeparator(t *testing.T) {
	for _, c := range []struct{ value, verdict string }{
		{"ok", "ok"},
		{"ok — 61% of 1.0 TB", "ok"},
		{"warn — 29.8/32.0 GiB", "warn"},
		{"WARN soon · Dec 24", "WARN soon"},
		{"could not be read", "could not be read"},
		{"could not be read — forbidden", "could not be read"},
		{"ready, 3 of 3", "ready"},
		{"ERROR: connection refused", "ERROR"},
		{"failed (exit 2)", "failed"},
		// The first of them wins, whichever it is.
		{"ok (3 pods) — steady", "ok"},
		{"ok — steady (3 pods)", "ok"},
		// One that begins before another ends is still the first.
		{"ok, — steady", "ok"},
		// A line break ends one, and the breaks and spaces a value opens with are
		// not the end of it.
		{"failed\nhealth check timed out", "failed"},
		{"\n  failed — late", "\n  failed"},
		// The comma of a phrase ClassifyStatus reads whole ends nothing.
		{"answered, and refused — 403", "answered, and refused"},
		{"Answered, and refused", "Answered, and refused"},
		{"answered, and did not accept this credential — expired", "answered, and did not accept this credential"},
		{"answered, and waited", "answered"},
		// A separator is the whole of what is written, so a colon or a dash
		// inside a word ends nothing.
		{"Init:CrashLoopBackOff", "Init:CrashLoopBackOff"},
		{"open-webui", "open-webui"},
		{"", ""},
		{", ok", ""},
	} {
		verdict, rest := SplitVerdict(c.value)
		if verdict != c.verdict || verdict+rest != c.value {
			t.Errorf("SplitVerdict(%q) = %q, %q, want the verdict %q", c.value, verdict, rest, c.verdict)
		}
	}
	for _, sep := range verdictEnds {
		if verdict, _ := SplitVerdict("ok" + sep + "then more"); verdict != "ok" {
			t.Errorf("%q ends no verdict, and %q is all of one", sep, verdict)
		}
	}
}

// Nothing is lost or added, whatever the value is, and the verdict holds no
// separator of its own.
func TestASplitVerdictIsTheWholeValue(t *testing.T) {
	pieces := []string{"ok", "warn", " ", "—", "·", ",", ":", "(", ")", " — ", " · ", ", ", ": ", " (", "é", "\n", "%", "answered, and refused"}
	r := rand.New(rand.NewPCG(1, 2))
	for range 20000 {
		var b strings.Builder
		for range r.IntN(8) {
			b.WriteString(pieces[r.IntN(len(pieces))])
		}
		s := b.String()
		verdict, rest := SplitVerdict(s)
		if verdict+rest != s {
			t.Fatalf("SplitVerdict(%q) = %q + %q", s, verdict, rest)
		}
		if again, more := SplitVerdict(verdict); again != verdict || more != "" {
			t.Fatalf("SplitVerdict(%q) left %q in a verdict", s, more)
		}
	}
}
