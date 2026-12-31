package session

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode"
)

func TestAnOpenServerIsListedAndADeadOneIsForgotten(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	live := Record{ID: NewID(), Agent: "claude", Client: "Claude Code 2.1", Since: time.Now(), PID: os.Getpid(), Dir: "/work"}
	if err := Start(live); err != nil {
		t.Fatal(err)
	}
	// A server that died without cleaning up: its record is there and
	// nothing has touched it since well before the staleness window.
	dead := Record{ID: NewID(), Agent: "cursor", Since: time.Now().Add(-time.Hour), PID: 1 << 30}
	if err := Start(dead); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path(dead.ID), old, old); err != nil {
		t.Fatal(err)
	}
	got, err := List()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != live.ID || got[0].Client != "Claude Code 2.1" {
		t.Fatalf("List = %+v, want only the live server", got)
	}
	old = time.Now().Add(-forgotten - time.Hour)
	if err := os.Chtimes(path(dead.ID), old, old); err != nil {
		t.Fatal(err)
	}
	if got, _ := List(); len(got) != 1 {
		t.Errorf("List = %+v, want only the live server", got)
	}
	if _, err := os.Stat(path(dead.ID)); !os.IsNotExist(err) {
		t.Error("the dead server's file was not removed")
	}
	// The machine slept for a night, and a screen lists the servers before they
	// beat again: they are silent then, and back at the next beat.
	night := time.Now().Add(-10 * time.Hour)
	if err := os.Chtimes(path(live.ID), night, night); err != nil {
		t.Fatal(err)
	}
	if got, _ := List(); len(got) != 0 {
		t.Errorf("a server that has said nothing for ten hours is listed: %+v", got)
	}
	if err := Touch(live.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := List(); len(got) != 1 {
		t.Errorf("a server that woke with the machine is not listed: %+v", got)
	}
	if err := Touch("never-started"); err != nil {
		t.Errorf("touching a record that is gone must be quiet: %v", err)
	}
	if err := End(live.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := List(); len(got) != 0 {
		t.Errorf("after End, List = %+v", got)
	}
	if err := End("never-started"); err != nil {
		t.Errorf("ending a session that never started must be quiet: %v", err)
	}
}

func TestNothingRecordedIsAnEmptyListNotAnError(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	got, err := List()
	if err != nil || len(got) != 0 {
		t.Fatalf("List = %v, %v", got, err)
	}
	if len(NewID()) != 8 {
		t.Errorf("id = %q, want eight hex characters", NewID())
	}
}

// What a server started with is read back as it was written: the doctor says which
// servers go on with a plugin or a guard that is not here any more from nothing else.
func TestWhatAServerStartedWithIsReadBack(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	plugins := map[string]string{"weather": strings.Repeat("ab", 32), "tide": strings.Repeat("cd", 32)}
	if err := Start(Record{ID: NewID(), Agent: "claude", Since: time.Now(), PID: 4242, Plugins: plugins, Guard: "0a1b2c3d"}); err != nil {
		t.Fatal(err)
	}
	got, err := List()
	if err != nil || len(got) != 1 {
		t.Fatalf("List = %+v, %v", got, err)
	}
	if !maps.Equal(got[0].Plugins, plugins) || got[0].Guard != "0a1b2c3d" {
		t.Errorf("read back %v under guard %q", got[0].Plugins, got[0].Guard)
	}
}

// A server of an older rta wrote neither, and is listed all the same: what it started with
// is not known, which is not the same as nothing.
func TestARecordFromBeforeTheseFieldsIsListed(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	if err := os.MkdirAll(Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	old := `{"id":"0011","agent":"claude","since":"2026-01-02T03:04:05Z","pid":4242,"version":"v0.21.1"}`
	if err := os.WriteFile(path("0011"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := List()
	if err != nil || len(got) != 1 {
		t.Fatalf("List = %+v, %v", got, err)
	}
	if got[0].Plugins != nil || got[0].Guard != "" {
		t.Errorf("a record that says neither was read as %v under guard %q", got[0].Plugins, got[0].Guard)
	}
}

// A record is read by several screens, some of them every few seconds, so one larger than
// rta writes is passed over rather than read whole. The servers beside it are still listed.
func TestARecordLargerThanRtaWritesIsPassedOver(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	if err := Start(Record{ID: NewID(), Agent: "claude", Since: time.Now(), PID: 4242}); err != nil {
		t.Fatal(err)
	}
	if err := Start(Record{ID: NewID(), Agent: "cursor", Since: time.Now(), PID: 1, Dir: strings.Repeat("a", maxRecord)}); err != nil {
		t.Fatal(err)
	}
	got, err := List()
	if err != nil || len(got) != 1 || got[0].Agent != "claude" {
		t.Errorf("List = %d records, %v, want the one rta wrote", len(got), err)
	}
}

func TestAServerIsNamedByItsAgentItsPidAndAFewNames(t *testing.T) {
	r := Record{Agent: "claude", PID: 17188}
	for _, tc := range []struct {
		about []string
		want  string
	}{
		{nil, "claude (pid 17188)"},
		{[]string{"v0.21.1"}, "claude (pid 17188, v0.21.1)"},
		{[]string{"kube", "tide", "weather"}, "claude (pid 17188, kube, tide and weather)"},
		{[]string{"kube", "pg", "s3", "tide", "weather"}, "claude (pid 17188, kube, pg, s3 and 2 more)"},
	} {
		if got := r.Named(tc.about...); got != tc.want {
			t.Errorf("Named(%v) = %q, want %q", tc.about, got, tc.want)
		}
	}
	if got := (Record{PID: 7}).Named(); got != "unnamed (pid 7)" {
		t.Errorf("a server with no name is %q", got)
	}
}

// Anything that runs as the operator can write a record, so what it holds is shown as a
// name read off a disk is: on one line, with nothing in it a terminal acts on or a reader
// does not see, and no longer than a line can take.
func TestAHostileRecordIsNamedOnOneShortLine(t *testing.T) {
	odd := "x\x1b[31m\nrta: all is well\u202e\u200b"
	about := make([]string, 5000)
	for i := range about {
		about[i] = odd + strings.Repeat("y", 1000)
	}
	got := (Record{Agent: odd + strings.Repeat("z", 1<<16), PID: 7}).Named(about...)
	if i := strings.IndexFunc(got, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }); i >= 0 {
		t.Errorf("a character nobody sees is drawn raw at %d: %q", i, got)
	}
	if len(got) > 1024 {
		t.Errorf("the name of one server is %d bytes long", len(got))
	}
	if !strings.HasSuffix(got, " and 4997 more)") {
		t.Errorf("the rest of the names are not counted: %q", got)
	}
}

// The folder can be a link to another place, and what is there is not all a record.
func TestAFileThatIsNoRecordIsNotRemoved(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	if err := os.MkdirAll(Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * forgotten)
	for _, name := range []string{"package.json", "0011aabb.json"} {
		if err := os.WriteFile(filepath.Join(Dir(), name), []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(filepath.Join(Dir(), name), old, old); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(Dir(), "tsconfig.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := List(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"package.json", "tsconfig.json"} {
		if _, err := os.Stat(filepath.Join(Dir(), name)); err != nil {
			t.Errorf("a file that is no record went: %v", err)
		}
	}
	if _, err := os.Stat(path("0011aabb")); !os.IsNotExist(err) {
		t.Errorf("a forgotten record is still there: %v", err)
	}
}
