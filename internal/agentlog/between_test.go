package agentlog

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// The window must answer exactly what filtering the whole record answers,
// across a rotation, with entries at its edges.
func TestBetweenKeepsItsWindowAcrossSegments(t *testing.T) {
	isolate(t)
	small(t, 4<<10, 20)
	now := time.Now().UTC().Truncate(time.Second)
	const total = 40
	for i := 0; i < total; i++ {
		at := now.Add(-time.Duration(total-i) * 10 * time.Minute)
		write(t, Entry{At: at, Cap: "kv.get", Tool: "kv_get", Session: fmt.Sprintf("s%d", i%3),
			Client: "claude-code 2.1.345", Outcome: Ran, Auth: Standing, Revealed: i%2 == 0,
			Records: []string{fmt.Sprintf("db/key-%d", i)}, Args: map[string]any{"pad": strings.Repeat("x", 40+i*7)}})
	}
	if files, _ := Segments(); len(files) < 2 {
		t.Fatalf("the record is one segment, a rotation was meant to be crossed: %v", files)
	}
	all, err := Read(0)
	if err != nil {
		t.Fatal(err)
	}
	from, to := now.Add(-5*time.Hour), now.Add(-2*time.Hour)
	var want []Entry
	for _, e := range all {
		if !e.At.Before(from) && !e.At.After(to) {
			want = append(want, e)
		}
	}
	got, err := Between(from, to)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) {
		t.Fatalf("Between kept %d calls, the record holds %d in the window", len(got), len(want))
	}
	for i, b := range got {
		e := want[i]
		if !b.At.Equal(e.At) || b.Cap != e.Cap || b.Tool != e.Tool || b.Session != e.Session ||
			b.Client != e.Client || b.Outcome != e.Outcome || b.Auth != e.Auth || b.Revealed != e.Revealed ||
			!slices.Equal(b.Records, e.Records) {
			t.Fatalf("call %d is %+v, the record says %+v", i, b, e)
		}
	}
}

// Only a call that handed the agent a stored value is kept, whatever its
// arguments say: a key named revealed is not the field.
func TestRevealedBetweenKeepsOnlyTheCallsThatRevealed(t *testing.T) {
	isolate(t)
	now := time.Now().UTC().Truncate(time.Second)
	write(t,
		Entry{At: now.Add(-3 * time.Hour), Cap: "kv.get", Tool: "kv_get", Outcome: Ran, Auth: Standing, Revealed: true},
		Entry{At: now.Add(-50 * time.Minute), Cap: "kv.get", Tool: "kv_get", Outcome: Ran, Auth: Standing, Revealed: true},
		Entry{At: now.Add(-40 * time.Minute), Cap: "note.add", Tool: "note_add", Outcome: Ran, Auth: Standing,
			Args: map[string]any{"revealed": true}},
		Entry{At: now.Add(-30 * time.Minute), Cap: "kv.get", Tool: "kv_get", Outcome: Refused, Auth: Blocked},
	)
	got, err := RevealedBetween(now.Add(-time.Hour), now)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Tool != "kv_get" || !got[0].At.Equal(now.Add(-50*time.Minute)) {
		t.Fatalf("kept %+v, want the one kv_get that revealed within the hour", got)
	}
}

// A line that does not parse is skipped, as Read skips it; Verify is what
// reports it. So is one that parses and says no time, which no call rta
// recorded does, even in a window that starts at the beginning of time.
func TestBetweenSkipsACorruptLine(t *testing.T) {
	isolate(t)
	now := time.Now().UTC().Truncate(time.Second)
	write(t, Entry{At: now.Add(-2 * time.Minute), Cap: "sys.cpu", Tool: "sys_cpu", Outcome: Ran, Auth: Open})
	appendRaw(t, `{"seq":2,"at":"`+now.Add(-time.Minute).Format(time.RFC3339)+`","capability":"sys.mem",`+"\n")
	appendRaw(t, `{"seq":3,"capability":"sys.load","outcome":"ran","auth":"open"}`+"\n")
	for _, from := range []time.Time{now.Add(-time.Hour), {}} {
		got, err := Between(from, now)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || got[0].Cap != "sys.cpu" {
			t.Fatalf("from %v kept %+v, want the one entry that parses with a time", from, got)
		}
	}
}

// A line rta did not write in its own field order is read whole, not passed
// over for lacking the prefix the fast path reads its time from — and kept
// only when that time is inside the window. The entry after it keeps its
// segment in the window, so the line is judged by its own time and not
// skipped with the segment.
func TestBetweenReadsALineWithoutTheUsualPrefix(t *testing.T) {
	isolate(t)
	now := time.Now().UTC().Truncate(time.Second)
	write(t, Entry{At: now.Add(-2 * time.Minute), Cap: "sys.cpu", Tool: "sys_cpu", Outcome: Ran, Auth: Open})
	at := now.Add(-time.Minute).Format(time.RFC3339)
	appendRaw(t, `{"capability":"sys.mem","tool":"sys_mem","outcome":"ran","auth":"open","at":"`+at+`","seq":2}`+"\n")
	write(t, Entry{At: now.Add(-10 * time.Second), Cap: "sys.load", Tool: "sys_load", Outcome: Ran, Auth: Open})
	got, err := Between(now.Add(-time.Hour), now)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[1].Tool != "sys_mem" {
		t.Fatalf("kept %+v, want all three entries", got)
	}
	got, err = Between(now.Add(-30*time.Second), now)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Tool != "sys_load" {
		t.Fatalf("a window after the first two kept %+v, want sys_load alone", got)
	}
	got, err = Between(now.Add(-time.Hour), now.Add(-90*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Tool != "sys_cpu" {
		t.Fatalf("a window before the last two kept %+v, want sys_cpu alone", got)
	}
}

func appendRaw(t *testing.T, line string) {
	t.Helper()
	f, err := os.OpenFile(Path(), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if _, err := f.WriteString(line); err != nil {
		t.Fatal(err)
	}
}
