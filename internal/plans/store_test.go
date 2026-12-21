package plans

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/activity"
)

func pct(v float64) *float64 { return &v }

func claudeSnapshot(root string, at time.Time, five float64) Snapshot {
	return Snapshot{CLI: "claude", Root: root, Source: SourceStatusLine, At: at, Windows: []Window{
		{Name: "five_hour", Label: "5h", Used: pct(five), Resets: at.Add(2 * time.Hour)},
		{Name: "seven_day", Label: "week", Used: pct(18), Resets: at.Add(72 * time.Hour)},
	}}
}

func TestSaveWritesOnlyAChangedSnapshot(t *testing.T) {
	dir := t.TempDir()
	at := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	s := claudeSnapshot("", at, 23.5)
	if changed, err := Save(dir, s, at); err != nil || !changed {
		t.Fatalf("first save: changed %v, err %v", changed, err)
	}
	again := s
	again.At = at.Add(10 * time.Second)
	if changed, err := Save(dir, again, again.At); err != nil || changed {
		t.Errorf("the same figures ten seconds later: changed %v, err %v; want no write", changed, err)
	}
	later := s
	later.At = at.Add(2 * time.Minute)
	if changed, _ := Save(dir, later, later.At); !changed {
		t.Error("the same figures two minutes later were not written: the snapshot's age would grow while the CLI keeps confirming it")
	}
	moved := claudeSnapshot("", at.Add(2*time.Minute+time.Second), 24)
	if changed, _ := Save(dir, moved, moved.At); !changed {
		t.Error("a window that moved from 23.5% to 24% was not written")
	}
	got, err := Load(dir)
	if err != nil || len(got) != 1 || *got[0].Windows[0].Used != 24 {
		t.Fatalf("load %+v, err %v", got, err)
	}
}

func TestLoadReturnsEverySnapshot(t *testing.T) {
	dir := t.TempDir()
	at := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	for _, s := range []Snapshot{
		{CLI: "antigravity", Source: SourceStatusLine, At: at},
		claudeSnapshot("/x/.claude-work", at, 10),
		claudeSnapshot("", at, 20),
	} {
		if _, err := Save(dir, s, at); err != nil {
			t.Fatal(err)
		}
	}
	got, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, s := range got {
		keys = append(keys, s.CLI+":"+s.Root)
	}
	if want := "antigravity: claude: claude:/x/.claude-work"; strings.Join(keys, " ") != want {
		t.Errorf("snapshots %q, want %q", strings.Join(keys, " "), want)
	}
}

func TestSnapshotFileIsTheOwnersAlone(t *testing.T) {
	dir := t.TempDir()
	at := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	if _, err := Save(dir, claudeSnapshot("", at, 1), at); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(activity.StateDir(dir))
	if err != nil || len(entries) != 1 {
		t.Fatalf("state dir %v, err %v", entries, err)
	}
	if name := entries[0].Name(); !strings.HasPrefix(name, "plan-claude-") || filepath.Ext(name) != ".json" {
		t.Errorf("file %q, want plan-claude-<digest>.json", name)
	}
	info, _ := entries[0].Info()
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, want 0600", info.Mode().Perm())
	}
}

func TestAWindowTheCLIDropsAfterItsResetStaysAsResetSince(t *testing.T) {
	dir := t.TempDir()
	at := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	if _, err := Save(dir, claudeSnapshot("", at, 95), at); err != nil {
		t.Fatal(err)
	}
	// Three hours on, the five-hour window has reset and Claude Code no
	// longer sends it.
	now := at.Add(3 * time.Hour)
	next := Snapshot{CLI: "claude", Source: SourceStatusLine, At: now, Windows: []Window{
		{Name: "seven_day", Label: "week", Used: pct(19), Resets: at.Add(72 * time.Hour)},
	}}
	if _, err := Save(dir, next, now); err != nil {
		t.Fatal(err)
	}
	got, err := Load(dir)
	if err != nil || len(got) != 1 {
		t.Fatalf("load %+v, err %v", got, err)
	}
	byName := map[string]Window{}
	for _, w := range got[0].Windows {
		byName[w.Name] = w
	}
	five, ok := byName["five_hour"]
	if !ok {
		t.Fatal("the five-hour window was forgotten: the views could no longer say it reset")
	}
	if five.StateAt(now) != StateResetSince {
		t.Errorf("five-hour state %v, want reset since", five.StateAt(now))
	}
	if week := byName["seven_day"]; week.Used == nil || *week.Used != 19 {
		t.Errorf("seven-day %+v, want the new 19%%", week)
	}
}

func TestAWindowTheCLIStopsSendingBeforeItsResetIsDropped(t *testing.T) {
	dir := t.TempDir()
	at := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	if _, err := Save(dir, claudeSnapshot("", at, 40), at); err != nil {
		t.Fatal(err)
	}
	// An hour on, before either reset, the payload carries no windows: the
	// person moved to an API key, and an old figure would be a guess.
	now := at.Add(time.Hour)
	if _, err := Save(dir, Snapshot{CLI: "claude", Source: SourceStatusLine, At: now}, now); err != nil {
		t.Fatal(err)
	}
	got, _ := Load(dir)
	if len(got) != 1 || len(got[0].Windows) != 0 {
		t.Errorf("snapshot %+v, want no windows", got)
	}
}

// sessionSnapshot is what one session's status line saves: the windows are
// the account's, but each session's payload carries them as of its own last
// answer.
func sessionSnapshot(session string, at time.Time, windows ...Window) Snapshot {
	return Snapshot{CLI: "claude", Source: SourceStatusLine, Session: session, At: at, Windows: windows}
}

func TestAnIdleSessionsOlderFiguresDoNotReplaceFresherOnes(t *testing.T) {
	dir := t.TempDir()
	at := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	five, week := at.Add(2*time.Hour), at.Add(72*time.Hour)
	if _, err := Save(dir, sessionSnapshot("busy", at,
		Window{Name: "five_hour", Label: "5h", Used: pct(60), Resets: five},
		Window{Name: "seven_day", Label: "week", Used: pct(30), Resets: week}), at); err != nil {
		t.Fatal(err)
	}
	// Ten minutes on, a session left open since its last answer an hour ago
	// draws its line again: its figures are the same windows' as they were
	// then, lower than the busy session's, and one from the period before.
	later := at.Add(10 * time.Minute)
	changed, err := Save(dir, sessionSnapshot("idle", later,
		Window{Name: "five_hour", Label: "5h", Used: pct(40), Resets: five.Add(30 * time.Second)},
		Window{Name: "seven_day", Label: "week", Used: pct(97), Resets: week.Add(-7 * 24 * time.Hour)}), later)
	if err != nil || changed {
		t.Errorf("the idle session's figures: changed %v, err %v; want no write", changed, err)
	}
	got, _ := Load(dir)
	if len(got) != 1 || len(got[0].Windows) != 2 || *got[0].Windows[0].Used != 60 || *got[0].Windows[1].Used != 30 ||
		!got[0].At.Equal(at) || got[0].Session != "busy" {
		t.Errorf("snapshot %+v, want the busy session's, seen at %v", got, at)
	}
}

func TestALaterPeriodReplacesTheLastOnesFigures(t *testing.T) {
	dir := t.TempDir()
	at := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	if _, err := Save(dir, sessionSnapshot("a", at, Window{Name: "five_hour", Used: pct(90), Resets: at.Add(time.Hour)}), at); err != nil {
		t.Fatal(err)
	}
	later := at.Add(2 * time.Hour)
	if changed, _ := Save(dir, sessionSnapshot("b", later, Window{Name: "five_hour", Used: pct(5), Resets: at.Add(6 * time.Hour)}), later); !changed {
		t.Error("the new period's 5% was not written over the last one's 90%")
	}
	got, _ := Load(dir)
	if len(got) != 1 || *got[0].Windows[0].Used != 5 || got[0].Session != "b" {
		t.Errorf("snapshot %+v, want the new period's 5%%", got)
	}
}

func TestOnlyTheSessionThatReportedAWindowDropsIt(t *testing.T) {
	dir := t.TempDir()
	at := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	five := Window{Name: "five_hour", Used: pct(50), Resets: at.Add(2 * time.Hour)}
	week := Window{Name: "seven_day", Used: pct(20), Resets: at.Add(72 * time.Hour)}
	if _, err := Save(dir, sessionSnapshot("a", at, five, week), at); err != nil {
		t.Fatal(err)
	}
	// Another session's payload lacks the five-hour window: it may only be
	// older than the one that sent it, which says nothing of the window now.
	next := at.Add(2 * time.Minute)
	if _, err := Save(dir, sessionSnapshot("b", next, week), next); err != nil {
		t.Fatal(err)
	}
	if got, _ := Load(dir); len(got) != 1 || len(got[0].Windows) != 2 {
		t.Fatalf("snapshot %+v, want the five-hour window kept", got)
	}
	// The session that sent it stops sending it: the CLI stopped metering it.
	last := at.Add(4 * time.Minute)
	if _, err := Save(dir, sessionSnapshot("a", last, week), last); err != nil {
		t.Fatal(err)
	}
	if got, _ := Load(dir); len(got) != 1 || len(got[0].Windows) != 1 || got[0].Windows[0].Name != "seven_day" {
		t.Errorf("snapshot %+v, want the five-hour window dropped", got)
	}
}

func TestParallelSavesLeaveAReadableSnapshot(t *testing.T) {
	dir := t.TempDir()
	at := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	path := snapshotPath(dir, "claude", "")
	// The views read the snapshot while status lines write it: a reader must
	// never meet a file half written.
	done, torn := make(chan struct{}), make(chan string, 1)
	go func() {
		for {
			select {
			case <-done:
				close(torn)
				return
			default:
			}
			if data, err := os.ReadFile(path); err == nil && !json.Valid(data) {
				torn <- string(data)
				<-done
				close(torn)
				return
			}
		}
	}()
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// Each save a little more used than the last, so that each is
			// newer than what it finds and is written.
			for j := range 25 {
				_, _ = Save(dir, claudeSnapshot("", at, float64(j)*4+float64(i)/100), at)
			}
		}()
	}
	wg.Wait()
	close(done)
	if data, ok := <-torn; ok {
		t.Errorf("a reader met a half-written snapshot: %q", data)
	}
	got, err := Load(dir)
	if err != nil || len(got) != 1 || len(got[0].Windows) != 2 {
		t.Fatalf("load after parallel saves: %+v, err %v", got, err)
	}
}
