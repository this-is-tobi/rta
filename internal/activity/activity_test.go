package activity

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func at(day, hour, minute int) time.Time {
	return time.Date(2026, time.December, day, hour, minute, 0, 0, time.Local)
}

func call(when time.Time, session, subject string) Event {
	return Event{V: 1, At: when, CLI: "claude", Session: session, Event: EventCall,
		Tool: "Bash", Kind: KindShell, Subject: subject}
}

func lines(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
}

func TestAppendWritesOneLinePerEventInTheDayFile(t *testing.T) {
	dir := t.TempDir()
	for _, e := range []Event{call(at(19, 10, 0), "s1", "ls"), call(at(19, 11, 0), "s1", "pwd")} {
		if err := Append(dir, e); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(Dir(dir), "2026-12-19.jsonl")
	got := lines(t, path)
	if len(got) != 2 {
		t.Fatalf("%d lines, want 2: %q", len(got), got)
	}
	var e Event
	if err := json.Unmarshal([]byte(got[1]), &e); err != nil || e.Subject != "pwd" || e.Session != "s1" {
		t.Fatalf("second line %q decodes to %+v (%v)", got[1], e, err)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Errorf("the day file is mode %04o, want 0600", info.Mode().Perm())
	}
	if info, _ := os.Stat(Dir(dir)); info.Mode().Perm() != 0o700 {
		t.Errorf("the directory is mode %04o, want 0700", info.Mode().Perm())
	}
}

func TestAppendDropsFieldsBeforeItWritesALineOverMaxLine(t *testing.T) {
	dir := t.TempDir()
	e := call(at(19, 10, 0), "s1", strings.Repeat("x", 5000))
	e.Title = "kept"
	if err := Append(dir, e); err != nil {
		t.Fatal(err)
	}
	got := lines(t, filepath.Join(Dir(dir), "2026-12-19.jsonl"))
	if len(got[0])+1 > MaxLine {
		t.Fatalf("a line of %d bytes was written, the most is %d", len(got[0])+1, MaxLine)
	}
	var back Event
	if err := json.Unmarshal([]byte(got[0]), &back); err != nil {
		t.Fatal(err)
	}
	if back.Subject != "" || back.Title != "kept" || back.Session != "s1" {
		t.Errorf("got %+v, want the subject dropped and everything else kept", back)
	}
}

// Every hook is its own process, and Claude Code runs the hooks of one call
// in parallel: two lines written at the same moment must both arrive whole.
func TestParallelAppendsNeverTearALine(t *testing.T) {
	dir := t.TempDir()
	var wg sync.WaitGroup
	for g := range 20 {
		wg.Go(func() {
			for i := range 50 {
				subject := fmt.Sprintf("%02d-%02d-", g, i) + strings.Repeat("y", 3000)
				if err := Append(dir, call(at(19, 12, 0), "s1", subject)); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	f, err := os.Open(filepath.Join(Dir(dir), "2026-12-19.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 2*MaxLine), 2*MaxLine)
	n := 0
	for sc.Scan() {
		// A hook that looks while another's bytes are landing sees a file that
		// does not end in a newline, and starts with one: a blank line.
		if len(sc.Bytes()) == 0 {
			continue
		}
		var e Event
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
			t.Fatalf("line %d is torn: %v", n+1, err)
		}
		n++
	}
	if n != 1000 {
		t.Fatalf("%d lines, want 1000", n)
	}
}

func TestReadSkipsAndCountsALineItCannotParse(t *testing.T) {
	dir := t.TempDir()
	if err := Append(dir, call(at(19, 10, 0), "s1", "ls")); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(Dir(dir), "2026-12-19.jsonl")
	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString("not json\n" + strings.Repeat("z", 100<<10) + "\n")
	f.Close()
	if err := Append(dir, call(at(19, 11, 0), "s1", "pwd")); err != nil {
		t.Fatal(err)
	}
	events, skipped, err := Read(dir, at(19, 0, 0), at(19, 23, 0))
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 || skipped != 2 {
		t.Fatalf("%d events and %d skipped, want 2 and 2", len(events), skipped)
	}
}

func TestReadSpansMidnight(t *testing.T) {
	dir := t.TempDir()
	for _, e := range []Event{call(at(20, 0, 10), "s1", "after"), call(at(19, 23, 50), "s1", "before"), call(at(19, 9, 0), "s0", "too early")} {
		if err := Append(dir, e); err != nil {
			t.Fatal(err)
		}
	}
	events, _, err := Read(dir, at(19, 23, 0), at(20, 1, 0))
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 || events[0].Subject != "before" || events[1].Subject != "after" {
		t.Fatalf("got %+v, want before then after", events)
	}
}

func TestReadSessionReadsTheLinesOfTheSessionsItNames(t *testing.T) {
	dir := t.TempDir()
	for _, e := range []Event{
		call(at(19, 23, 50), "s1-aaaa", "before midnight"),
		call(at(20, 0, 10), "s1-aaaa", "after midnight"),
		call(at(20, 0, 20), "s2-bbbb", "another session"),
		// A subject that spells the needle is inside a string, where its quotes
		// are escaped: it names no session.
		call(at(20, 0, 30), "s3-cccc", `"session":"s1-aaaa"`),
		call(at(20, 0, 40), `q"uote`, "an id with a quote in it"),
	} {
		if err := Append(dir, e); err != nil {
			t.Fatal(err)
		}
	}
	subjects := func(prefix string) []string {
		t.Helper()
		events, _, err := ReadSession(dir, prefix, at(19, 0, 0), at(20, 1, 0))
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, e := range events {
			out = append(out, e.Subject)
		}
		return out
	}
	if got := subjects("s1"); !slices.Equal(got, []string{"before midnight", "after midnight"}) {
		t.Errorf("s1 = %q, want its two calls across midnight", got)
	}
	if got := subjects("s"); len(got) != 4 {
		t.Errorf("s = %q, want the four calls of s1, s2 and s3", got)
	}
	if got := subjects(`q"u`); !slices.Equal(got, []string{"an id with a quote in it"}) {
		t.Errorf(`q"u = %q, want the call of the id with a quote`, got)
	}
	if got := subjects("nobody"); len(got) != 0 {
		t.Errorf("nobody = %q, want nothing", got)
	}
}

// A line cut before it named its session may have been any session's, so whoever
// reads one session is told of it. One that names another is that one's, and one
// that says it belongs to none is not lost.
func TestReadSessionCountsALineThatMayHaveBeenItsOwn(t *testing.T) {
	day := func(dir string, d int) string {
		return filepath.Join(Dir(dir), at(d, 0, 0).Format(dayLayout)+".jsonl")
	}
	for name, c := range map[string]struct {
		line string
		lost int
	}{
		"cut before another's line":            {`{"v":1,"at":"2026-12-20T00:05{"v":1,"at":"2026-12-20T00:05:00Z","cli":"claude","session":"s2-bbbb","event":"call"}`, 1},
		"cut before the session":               {`{"v":1,"at":"2026-12-20T00:05:00Z","cli":"claude","ev`, 1},
		"cut inside its name":                  {`{"v":1,"at":"2026-12-20T00:05:00Z","cli":"claude","session":"s1-a`, 1},
		"cut inside a name with a quote":       {`{"v":1,"at":"2026-12-20T00:05:00Z","cli":"claude","session":"s1\"`, 1},
		"cut after its name":                   {`{"v":1,"at":"2026-12-20T00:05:00Z","cli":"claude","session":"s1-aaaa","ev`, 1},
		"cut after another's":                  {`{"v":1,"at":"2026-12-20T00:05:00Z","cli":"claude","session":"s2-bbbb","ev`, 0},
		"no record of rta's":                   {`somebody wrote this`, 1},
		"longer than any of rta's":             {strings.Repeat("x", 2*longestRead), 1},
		"whole, of no session":                 {`{"v":1,"at":"2026-12-20T00:05:00Z","cli":"claude","event":"call"}`, 0},
		"whole, of another":                    {`{"v":1,"at":"2026-12-20T00:05:00Z","cli":"claude","session":"s2-bbbb","event":"call"}`, 0},
		"whole, of another with a quote in it": {`{"v":1,"at":"2026-12-20T00:05:00Z","cli":"claude","session":"s2\"b","event":"call"}`, 0},
	} {
		dir := t.TempDir()
		if err := Append(dir, call(at(20, 0, 10), "s1-aaaa", "a call")); err != nil {
			t.Fatal(err)
		}
		// The day before is another session's, and what it lost no line of this one.
		if err := os.WriteFile(day(dir, 19), []byte("somebody wrote this\n"+strings.Repeat("x", 2*longestRead)+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		f, err := os.OpenFile(day(dir, 20), os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.WriteString(c.line + "\n"); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		events, lost, err := ReadSession(dir, "s1-aaaa", at(19, 0, 0), at(20, 1, 0))
		if err != nil || len(events) != 1 || lost != c.lost {
			t.Errorf("%s: %d events, %d lost (%v), want 1 and %d", name, len(events), lost, err, c.lost)
		}
	}
}

func TestReadOfNoRecordIsNoEvents(t *testing.T) {
	events, skipped, err := Read(t.TempDir(), at(19, 0, 0), at(20, 0, 0))
	if err != nil || len(events) != 0 || skipped != 0 {
		t.Fatalf("got %v, %d, %v; want nothing and no error", events, skipped, err)
	}
}

func TestPruneDropsOldDaysThenTheOldestUnderTheSizeCap(t *testing.T) {
	dir := t.TempDir()
	for _, day := range []int{14, 16, 17, 18, 19} {
		for range 4 {
			if err := Append(dir, call(at(day, 10, 0), "s", strings.Repeat("p", 200))); err != nil {
				t.Fatal(err)
			}
		}
	}
	os.WriteFile(filepath.Join(Dir(dir), "notes.txt"), []byte("not ours"), 0o600)
	now := at(19, 12, 0)
	if err := Prune(dir, Retention{Keep: 3 * 24 * time.Hour, MaxBytes: 1 << 30}, now); err != nil {
		t.Fatal(err)
	}
	if got := dayFiles(t, dir); got != "2026-12-16 2026-12-17 2026-12-18 2026-12-19" {
		t.Fatalf("after keeping three days: %s", got)
	}
	if err := Prune(dir, Retention{Keep: 30 * 24 * time.Hour, MaxBytes: 1}, now); err != nil {
		t.Fatal(err)
	}
	if got := dayFiles(t, dir); got != "2026-12-19" {
		t.Fatalf("over the size cap, today's file is the one left: %s", got)
	}
	if _, err := os.Stat(filepath.Join(Dir(dir), "notes.txt")); err != nil {
		t.Errorf("a file that is not a day file was removed: %v", err)
	}
}

func dayFiles(t *testing.T, dir string) string {
	t.Helper()
	entries, err := os.ReadDir(Dir(dir))
	if err != nil {
		t.Fatal(err)
	}
	var days []string
	for _, e := range entries {
		if name, ok := strings.CutSuffix(e.Name(), ".jsonl"); ok {
			days = append(days, name)
		}
	}
	return strings.Join(days, " ")
}

func TestMeasureSaysHowFarBackTheRecordGoes(t *testing.T) {
	dir := t.TempDir()
	if ext, err := Measure(dir); err != nil || ext.Files != 0 || !ext.Oldest.IsZero() {
		t.Fatalf("an empty record measures %+v (%v)", ext, err)
	}
	for _, day := range []int{17, 19} {
		if err := Append(dir, call(at(day, 10, 0), "s", "ls")); err != nil {
			t.Fatal(err)
		}
	}
	ext, err := Measure(dir)
	if err != nil {
		t.Fatal(err)
	}
	if ext.Files != 2 || ext.Bytes == 0 || !ext.Oldest.Equal(at(17, 0, 0)) {
		t.Fatalf("got %+v, want two files back to the 17th", ext)
	}
}
