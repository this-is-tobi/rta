package agentlog

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// halfALine is the start of a line rta was writing when the disk filled or the
// process was killed: no seal, no newline.
const halfALine = `{"seq":9,"at":"2026-12-19T10:00:00Z","capability":"sys.cp`

func addTo(t *testing.T, path, data string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, werr := f.WriteString(data)
	if cerr := f.Close(); werr != nil || cerr != nil {
		t.Fatal(werr, cerr)
	}
}

// An entry written on the end of a cut line was lost with it while the mark
// moved on to that entry, so the entry after it found the mark ahead of the
// record: a full disk, reported for good as entries removed from the end.
func TestALineCutShortIsNotReportedAsARemovedEntry(t *testing.T) {
	isolate(t)
	write(t, Entry{Cap: "sys.cpu", Outcome: Ran, Auth: Open}, Entry{Cap: "sys.cpu", Outcome: Ran, Auth: Open})
	addTo(t, Path(), halfALine)
	write(t, Entry{Cap: "kv.get", Outcome: Ran, Auth: Live}, Entry{Cap: "sys.mem", Outcome: Ran, Auth: Open})

	rep, err := Verify()
	if err != nil {
		t.Fatal(err)
	}
	if rep.Broken != 0 || rep.Entries != 4 || rep.Last != 4 {
		t.Errorf("a line cut short left %d entries to %d, broken at %d (%s); want all four and a whole chain",
			rep.Entries, rep.Last, rep.Broken, rep.Why)
	}
	got, err := Read(0)
	if err != nil || len(got) != 4 || got[2].Cap != "kv.get" || got[2].Cut != 0 || got[3].Cut != 0 {
		t.Errorf("read %+v (%v), want the call made after the cut line and no entry said to be removed", got, err)
	}
}

// Cut after the entry and before its newline, the entry is whole and sealed,
// and the next one chains to it on a line of its own.
func TestAnEntryThatLostOnlyItsNewlineIsFollowedAndKept(t *testing.T) {
	isolate(t)
	write(t, Entry{Cap: "sys.cpu", Outcome: Ran, Auth: Open}, Entry{Cap: "kv.get", Outcome: Ran, Auth: Live})
	info, err := os.Stat(Path())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(Path(), info.Size()-1); err != nil {
		t.Fatal(err)
	}
	write(t, Entry{Cap: "sys.mem", Outcome: Ran, Auth: Open})
	rep, err := Verify()
	if err != nil || rep.Broken != 0 || rep.Entries != 3 {
		t.Errorf("verified %+v (%v), want three entries and a whole chain", rep, err)
	}
}

// What the newline must not buy anybody: an entry that was sealed, counted by
// the mark and then cut is a removed entry, and the call written after it still
// says so, now in an entry that can be read.
func TestCuttingASealedEntryShortIsStillARemoval(t *testing.T) {
	isolate(t)
	write(t, Entry{Cap: "sys.cpu", Outcome: Ran, Auth: Open}, Entry{Cap: "kv.get", Outcome: Ran, Auth: Live})
	info, err := os.Stat(Path())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(Path(), info.Size()-10); err != nil {
		t.Fatal(err)
	}
	write(t, Entry{Cap: "sys.mem", Outcome: Ran, Auth: Open})
	rep, err := Verify()
	if err != nil {
		t.Fatal(err)
	}
	if rep.Broken != 2 || !strings.Contains(rep.Why, "1 entry had been removed from the end") {
		t.Errorf("a sealed entry cut short reads as %+v, want entry 2 to say one was removed", rep)
	}
	got, _ := Read(0)
	if len(got) != 2 || got[1].Cap != "sys.mem" || got[1].Cut != 2 {
		t.Errorf("read %+v, want the call after the cut, naming the mark it found", got)
	}
}

// A retirement record lost to the cut line before it is rta's own retention
// read as somebody's deletion, since the segment it vouched for is gone.
func TestARetirementAfterALineCutShortIsKept(t *testing.T) {
	isolate(t)
	small(t, 1<<10, 2)
	fill(t, 4)
	addTo(t, retiredPath(), `{"seq":2,"seal":"ab`)
	fill(t, 26)
	rep, err := Verify()
	if err != nil {
		t.Fatal(err)
	}
	if rep.Broken != 0 || rep.Retired == 0 {
		t.Fatalf("verified %+v, want a whole chain that says what was retired", rep)
	}
	raw, err := os.ReadFile(retiredPath())
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.Split(bytes.TrimSuffix(raw, []byte("\n")), []byte("\n"))
	var first anchor
	if err := json.Unmarshal(lines[1], &first); err != nil || first.File != "agent-log.00001.jsonl" {
		t.Errorf("the line after the cut one is %q (%v), want the first segment's retirement", lines[1], err)
	}
}

// The first line of a file has no entry before it in that file, and one cut
// short there left a file that held nothing: every call after it was refused
// its row, and every granted write with it, until a person moved the file.
func TestARecordWhoseFirstLineWasCutShortGoesOn(t *testing.T) {
	t.Run("of a file begun after a roll", func(t *testing.T) {
		isolate(t)
		small(t, 1<<10, 40)
		fill(t, 5)
		if err := os.Rename(Path(), segmentPath(40)); err != nil {
			t.Fatal(err)
		}
		addTo(t, Path(), halfALine)
		if err := Writable(); err != nil {
			t.Fatalf("the record is not writable: %v", err)
		}
		fill(t, 2)
		rep, err := Verify()
		if err != nil || rep.Broken != 0 || rep.Entries != 7 || len(rep.MarkLost) != 0 {
			t.Errorf("verified %+v (%v), want seven entries, a whole chain and a mark that was never lost", rep, err)
		}
	})
	t.Run("of the record", func(t *testing.T) {
		isolate(t)
		if _, err := keyForTest(); err != nil {
			t.Fatal(err)
		}
		addTo(t, Path(), halfALine)
		if err := Writable(); err != nil {
			t.Fatalf("the record is not writable: %v", err)
		}
		fill(t, 2)
		rep, err := Verify()
		if err != nil || rep.Broken != 0 || rep.Entries != 2 {
			t.Errorf("verified %+v (%v), want two entries and a whole chain", rep, err)
		}
		// Nothing here says that no entry was in the file: a record emptied of
		// its entries and of its mark looks the same, and this is its trace.
		if len(rep.MarkLost) != 1 || rep.MarkLost[0] != 1 {
			t.Errorf("mark lost at %v, want the first entry to say nothing vouched for what came before it", rep.MarkLost)
		}
	})
}

// And a file whose entries were there and cannot be read any more is not a line
// cut short: the mark counted them.
func TestAFileOfTheRecordWithItsEntriesGoneIsNotWrittenOver(t *testing.T) {
	for name, spoil := range map[string]func(t *testing.T){
		"the mark counts them": func(*testing.T) {},
		"the mark does not verify": func(t *testing.T) {
			body, _ := json.Marshal(head{Seq: 0, At: time.Now().UTC(), MAC: strings.Repeat("cd", 32)})
			if err := os.WriteFile(headPath(), body, 0o600); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			isolate(t)
			fill(t, 3)
			if err := os.WriteFile(Path(), []byte("not a record\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			spoil(t)
			if err := Append(Entry{Cap: "sys.cpu", Outcome: Ran, Auth: Open}); err == nil || !strings.Contains(err.Error(), "holds no readable entry") {
				t.Errorf("Append = %v, want it refused because the file's entries are gone", err)
			}
			if err := Writable(); err == nil {
				t.Error("a record whose entries are gone was called writable")
			}
		})
	}
}

// The last rows asked for were the last lines, so a line that is not an entry
// took a row's place and the row was made up from the segment before: "the last
// call" was one from before the roll, and a longer list had a hole in it.
func TestTheNewestRowsAreTheNewestPastALineThatDoesNotRead(t *testing.T) {
	isolate(t)
	small(t, 1<<10, 40)
	fill(t, 5)
	if err := os.Rename(Path(), segmentPath(40)); err != nil {
		t.Fatal(err)
	}
	fill(t, 2)
	for _, spoiled := range []struct{ how, with string }{
		{"one", halfALine},
		{"more of them than are read at first", strings.Repeat("\n"+halfALine, tailWindow/len(halfALine)+1)},
	} {
		addTo(t, Path(), spoiled.with)
		for limit, want := range map[int]string{1: "[7]", 2: "[6 7]", 3: "[5 6 7]"} {
			got, err := Read(limit)
			if err != nil || fmt.Sprint(seqs(got)) != want {
				t.Errorf("past %s, Read(%d) = %v (%v), want %s", spoiled.how, limit, seqs(got), err, want)
			}
		}
	}
}
