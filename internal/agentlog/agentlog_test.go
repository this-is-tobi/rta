package agentlog

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/this-is-tobi/rta/internal/seal"
)

// isolate points the data directory at a fresh temp dir, so a test never
// reads or writes the machine's real ledger.
//
// It also clears the missed counter, which is a package-level global and
// therefore outlives the temp directory by a long way. A test that makes an
// append fail on purpose leaves the count behind, and the *next* test to
// write a successful entry stamps that count onto it — so a burst of 300
// calls that were all recorded correctly reported twenty of them lost,
// because an unrelated test earlier in the shuffle had deliberately broken
// twenty appends. The counter working exactly as designed, and the isolation
// missing. Found by -shuffle, which is what it is for.
func isolate(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("RTA_DATA_DIR", dir)
	missed.Store(0)
	return dir
}

// keyForTest reads the ledger key the way the package does, for the tests
// that have to write a legitimate record of their own.
func keyForTest() ([]byte, error) { return seal.Key(keyFile, true) }

func write(t *testing.T, entries ...Entry) {
	t.Helper()
	for _, e := range entries {
		if err := Append(e); err != nil {
			t.Fatalf("Append: %v", err)
		}
	}
}

func TestTheLedgerChainsWhatItRecords(t *testing.T) {
	isolate(t)
	write(t,
		Entry{Cap: "sys.cpu", Outcome: Ran, Auth: Open},
		Entry{Cap: "kv.get", Args: map[string]any{"key": "db"}, Outcome: Refused, Auth: Blocked, Reason: "core.grant.required: no active grant"},
		Entry{Cap: "kv.get", Args: map[string]any{"key": "db"}, Outcome: Ran, Auth: Live},
	)
	got, err := Read(0)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("read %d entries, wrote 3", len(got))
	}
	for i, e := range got {
		if e.Seq != int64(i+1) {
			t.Fatalf("entry %d has seq %d", i, e.Seq)
		}
		if e.Seal == "" {
			t.Fatalf("entry %d carries no seal", e.Seq)
		}
		if i > 0 && e.Prev != got[i-1].Seal {
			t.Fatalf("entry %d does not follow its predecessor", e.Seq)
		}
	}
	if got[0].Prev != "" {
		t.Fatal("the first entry claims a predecessor")
	}
	rep, err := Verify()
	if err != nil {
		t.Fatal(err)
	}
	if rep.Broken != 0 {
		t.Fatalf("a freshly written chain reports broken at %d: %s", rep.Broken, rep.Why)
	}
	if rep.Entries != 3 {
		t.Fatalf("Verify counted %d entries", rep.Entries)
	}
}

func TestAnEditedLineIsVisible(t *testing.T) {
	isolate(t)
	write(t,
		Entry{Cap: "sys.cpu", Outcome: Ran, Auth: Open},
		Entry{Cap: "kv.get", Outcome: Refused, Auth: Blocked, Reason: "no grant"},
		Entry{Cap: "sys.mem", Outcome: Ran, Auth: Open},
	)
	// The tamper worth catching: rewriting a refusal into something
	// harmless, in place, keeping the seals.
	raw, err := os.ReadFile(Path())
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	var e Entry
	if err := json.Unmarshal([]byte(lines[1]), &e); err != nil {
		t.Fatal(err)
	}
	e.Outcome, e.Reason = Ran, ""
	edited, _ := json.Marshal(e)
	lines[1] = string(edited)
	if err := os.WriteFile(Path(), []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	rep, err := Verify()
	if err != nil {
		t.Fatal(err)
	}
	if rep.Broken != 2 {
		t.Fatalf("Verify reported broken=%d, want the edited entry 2 (%s)", rep.Broken, rep.Why)
	}
	if !strings.Contains(rep.Why, "seal") {
		t.Fatalf("why = %q, want it to name the seal", rep.Why)
	}
}

func TestARemovedLineIsVisible(t *testing.T) {
	isolate(t)
	write(t,
		Entry{Cap: "sys.cpu", Outcome: Ran, Auth: Open},
		Entry{Cap: "kv.get", Outcome: Refused, Auth: Blocked},
		Entry{Cap: "sys.mem", Outcome: Ran, Auth: Open},
	)
	raw, _ := os.ReadFile(Path())
	lines := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	// Drop the middle entry entirely — the cover-up a plain per-line MAC
	// would not notice.
	kept := append([]string{lines[0]}, lines[2])
	if err := os.WriteFile(Path(), []byte(strings.Join(kept, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	rep, err := Verify()
	if err != nil {
		t.Fatal(err)
	}
	if rep.Broken == 0 {
		t.Fatal("a deleted entry left the chain looking whole")
	}
}

func TestAForgedEntryDoesNotVerify(t *testing.T) {
	isolate(t)
	write(t, Entry{Cap: "sys.cpu", Outcome: Ran, Auth: Open})
	last, err := Read(1)
	if err != nil || len(last) != 1 {
		t.Fatalf("read: %v", err)
	}
	// The write-only attacker: appends a flattering line
	// without being able to read the key.
	forged := Entry{
		Seq: 2, At: time.Now().UTC().Truncate(time.Second),
		Cap: "kv.get", Outcome: Ran, Auth: Open,
		Prev: last[0].Seal, Seal: strings.Repeat("ab", 32),
	}
	line, _ := json.Marshal(forged)
	f, err := os.OpenFile(Path(), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	f.Write(append(line, '\n'))
	f.Close()

	rep, err := Verify()
	if err != nil {
		t.Fatal(err)
	}
	if rep.Broken != 2 {
		t.Fatalf("a forged entry verified (broken=%d)", rep.Broken)
	}
}

func TestAppendingContinuesAnExistingChain(t *testing.T) {
	isolate(t)
	write(t, Entry{Cap: "sys.cpu", Outcome: Ran, Auth: Open})
	// A second process appending later reads the tail rather than the whole
	// file, which is the path that has to keep the chain intact.
	write(t, Entry{Cap: "sys.mem", Outcome: Ran, Auth: Open})
	rep, err := Verify()
	if err != nil {
		t.Fatal(err)
	}
	if rep.Broken != 0 || rep.Entries != 2 {
		t.Fatalf("chain broken at %d with %d entries", rep.Broken, rep.Entries)
	}
}

func TestVerifyRefusesALedgerWithNoKey(t *testing.T) {
	dir := isolate(t)
	write(t, Entry{Cap: "sys.cpu", Outcome: Ran, Auth: Open})
	// A ledger with no key beside it was not written by this rta — and
	// generating a fresh key to check it against would turn "unforgeable"
	// into "regenerate and accept".
	if err := os.Remove(filepath.Join(dir, keyFile)); err != nil {
		t.Fatal(err)
	}
	if _, err := Verify(); err == nil {
		t.Fatal("a keyless ledger verified")
	}
}

func TestReadLimitsToTheMostRecent(t *testing.T) {
	isolate(t)
	for i := 0; i < 10; i++ {
		write(t, Entry{Cap: "sys.cpu", Outcome: Ran, Auth: Open})
	}
	got, err := Read(3)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("Read(3) returned %d", len(got))
	}
	if got[2].Seq != 10 {
		t.Fatalf("Read(3) ended at seq %d, want the newest", got[2].Seq)
	}
}

func TestAnEnormousEntryIsTruncatedNotDropped(t *testing.T) {
	isolate(t)
	write(t, Entry{
		Cap:     "http.post",
		Args:    map[string]any{"body": strings.Repeat("x", maxLine*2)},
		Outcome: Ran, Auth: Open,
	})
	got, err := Read(0)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("the call was dropped rather than recorded: %d entries", len(got))
	}
	if _, ok := got[0].Args["…"]; !ok {
		t.Fatalf("args were not summarised: %v", got[0].Args)
	}
	rep, err := Verify()
	if err != nil || rep.Broken != 0 {
		t.Fatalf("a truncated entry broke the chain: %v %+v", err, rep)
	}
}

// A record is kept as the call spelled it and written with nothing a reader
// would not see: a zero-width space, a direction override, a tag character,
// a no-break space, a variation selector and DEL each stand in the file as a
// JSON escape, read back as themselves, and the chain verifies across them
// and across the line written before, which has no records at all.
func TestARecordIsKeptExactlyAndWrittenWithNothingUnseenRaw(t *testing.T) {
	isolate(t)
	write(t, Entry{Cap: "kv.get", Args: map[string]any{"key": "prod/db"}, Outcome: Refused, Auth: Blocked})
	unseen := []rune{0x200b, 0x202e, 0xe0041, 0xa0, 0xfe0f, 0x7f, 0x3164}
	records := make([]string, 0, len(unseen))
	for _, r := range unseen {
		records = append(records, "prod/db"+string(r))
	}
	write(t, Entry{Cap: "kv.get", Records: records, Outcome: Refused, Auth: Blocked})

	raw, err := os.ReadFile(Path())
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range unseen {
		if strings.ContainsRune(string(raw), r) {
			t.Errorf("U+%04X stands raw in the file:\n%s", r, raw)
		}
	}
	// Each as JSON writes one, a surrogate pair past the Basic Multilingual
	// Plane, so the escape reads back as the character and nothing else.
	for _, r := range unseen {
		esc := fmt.Sprintf("\\u%04x", r)
		if hi, lo := utf16.EncodeRune(r); hi != utf8.RuneError {
			esc = fmt.Sprintf("\\u%04x\\u%04x", hi, lo)
		}
		if !strings.Contains(string(raw), esc) {
			t.Errorf("the file does not hold %s:\n%s", esc, raw)
		}
	}
	got, err := Read(0)
	if err != nil || len(got) != 2 {
		t.Fatalf("read = %d entries, %v", len(got), err)
	}
	if got[0].Records != nil {
		t.Errorf("a call recorded without records reads back %q", got[0].Records)
	}
	if !slices.Equal(got[1].Records, records) {
		t.Errorf("records read back %q, want %q", got[1].Records, records)
	}
	rep, err := Verify()
	if err != nil || rep.Broken != 0 {
		t.Fatalf("a record written with escapes broke the chain: %v %+v", err, rep)
	}
}

// Records beside enormous arguments stay, since they are the records the
// call named, and are never clipped: past a field's bound they go with the
// arguments, and the note says so.
func TestAnEnormousEntryKeepsItsRecordsWhileTheyFit(t *testing.T) {
	isolate(t)
	huge := strings.Repeat("x", maxLine*2)
	write(t,
		Entry{Cap: "kv.set", Records: []string{"prod/db"}, Args: map[string]any{"value": huge}, Outcome: Ran, Auth: Standing},
		Entry{Cap: "kv.set", Records: []string{huge}, Args: map[string]any{"key": huge}, Outcome: Ran, Auth: Standing},
	)
	got, err := Read(0)
	if err != nil || len(got) != 2 {
		t.Fatalf("read = %d entries, %v", len(got), err)
	}
	if !slices.Equal(got[0].Records, []string{"prod/db"}) || got[0].Args["…"] == nil {
		t.Errorf("a small record beside enormous arguments: records %q, args %v", got[0].Records, got[0].Args)
	}
	if got[1].Records != nil || !strings.Contains(fmt.Sprint(got[1].Args["…"]), "arguments and records") {
		t.Errorf("an enormous record: records %d, args %v", len(got[1].Records), got[1].Args)
	}
	if rep, err := Verify(); err != nil || rep.Broken != 0 {
		t.Fatalf("bounded entries broke the chain: %v %+v", err, rep)
	}
}

func TestAMissingLedgerIsNotAnError(t *testing.T) {
	isolate(t)
	got, err := Read(10)
	if err != nil || len(got) != 0 {
		t.Fatalf("Read on a fresh machine: %v %d", err, len(got))
	}
	rep, err := Verify()
	if err != nil || rep.Entries != 0 || rep.Broken != 0 {
		t.Fatalf("Verify on a fresh machine: %v %+v", err, rep)
	}
}

// One oversized row used to end the record: a refusal that echoed a 3 MB
// argument wrote a 3 MB line, the tail reader found no line end in its
// window, and every append after it failed. Every string is bounded now,
// and a row written before that is read past rather than fatal.
func TestAnOversizedRowIsBoundedAndAnOldOneIsReadPast(t *testing.T) {
	isolate(t)
	huge := strings.Repeat("A", 3<<20)
	if err := Append(Entry{Cap: "fs.hash", Outcome: Failed, Auth: Open, Reason: huge, Args: map[string]any{"path": huge}}); err != nil {
		t.Fatal(err)
	}
	if err := Append(Entry{Cap: "sys.cpu", Outcome: Ran, Auth: Open}); err != nil {
		t.Fatalf("the append after an oversized one failed: %v", err)
	}
	got, err := Read(0)
	if err != nil || len(got) != 2 {
		t.Fatalf("read = %d entries, %v", len(got), err)
	}
	if len(got[0].Reason) > maxField+4 || got[0].Args["…"] == nil {
		t.Errorf("row was not bounded: reason %d bytes, args %v", len(got[0].Reason), got[0].Args)
	}
	rep, verr := Verify()
	if verr != nil || rep.Broken != 0 {
		t.Fatalf("a bounded record must verify: %+v %v", rep, verr)
	}

	// A record with a raw oversized line from before the bound: the next
	// append and every reader get past it.
	isolate(t)
	if err := Append(Entry{Cap: "sys.cpu", Outcome: Ran, Auth: Open}); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(Path(), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(f, `{"seq":2,"at":"2026-08-28T00:00:00Z","capability":"fs.hash","outcome":"failed","auth":"open","reason":"%s","prev":"x","seal":"y"}`+"\n", strings.Repeat("B", 200<<10))
	f.Close()
	if err := Append(Entry{Cap: "sys.mem", Outcome: Ran, Auth: Open}); err != nil {
		t.Fatalf("append after a raw oversized line: %v", err)
	}
	if got, err := Read(0); err != nil || len(got) != 3 {
		t.Fatalf("read past the oversized line = %d, %v", len(got), err)
	}
	if _, verr := Verify(); verr != nil {
		t.Fatalf("verify must read past the oversized line: %v", verr)
	}
}

func TestReadAfterWalksForwardFromTheCursor(t *testing.T) {
	isolate(t)
	for i := 0; i < 12; i++ {
		if err := Append(Entry{Cap: "sys.cpu", Outcome: Ran, Auth: Open}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := ReadAfter(2, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 5 || got[0].Seq != 3 || got[4].Seq != 7 {
		t.Fatalf("ReadAfter(2, 5) = %v, want seq 3..7", seqList(got))
	}
	if got, _ := ReadAfter(12, 5); len(got) != 0 {
		t.Errorf("past the end = %v", seqList(got))
	}
	if got, _ := ReadAfter(0, 0); len(got) != 12 {
		t.Errorf("no limit = %d entries", len(got))
	}
}

func TestRecentIsBoundedByTimeNotCount(t *testing.T) {
	isolate(t)
	old := time.Now().Add(-2 * time.Hour)
	for i := 0; i < 3; i++ {
		if err := Append(Entry{Cap: "sys.cpu", Outcome: Ran, Auth: Open, At: old}); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 4; i++ {
		if err := Append(Entry{Cap: "sys.mem", Outcome: Ran, Auth: Open}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := Recent(time.Now().Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 || got[0].Seq != 4 {
		t.Fatalf("Recent = %v, want the four recent ones", seqList(got))
	}
}

func seqList(es []Entry) []int64 {
	out := make([]int64, 0, len(es))
	for _, e := range es {
		out = append(out, e.Seq)
	}
	return out
}

// A lost end mark is admitted in the next entry, permanently, rather than
// healed in silence. Truncating the record and removing the mark used to
// read as whole after one more call; the admission now says where the
// end stopped being vouched for.
func TestALostMarkIsAdmittedInTheNextEntry(t *testing.T) {
	isolate(t)
	for i := 0; i < 5; i++ {
		if err := Append(Entry{Cap: "sys.cpu", Outcome: Ran, Auth: Open}); err != nil {
			t.Fatal(err)
		}
	}
	// Truncate to three entries and take the mark with it.
	body, _ := os.ReadFile(Path())
	lines := strings.SplitAfter(string(body), "\n")
	if err := os.WriteFile(Path(), []byte(strings.Join(lines[:3], "")), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(headPath()); err != nil {
		t.Fatal(err)
	}
	if err := Append(Entry{Cap: "sys.mem", Outcome: Ran, Auth: Open}); err != nil {
		t.Fatal(err)
	}
	rep, verr := Verify()
	if verr != nil {
		t.Fatal(verr)
	}
	if rep.Broken != 0 {
		t.Fatalf("the healed record must verify: %+v", rep)
	}
	if len(rep.MarkLost) != 1 || rep.MarkLost[0] != 4 {
		t.Fatalf("the admission is missing or misplaced: %v", rep.MarkLost)
	}
	got, _ := Read(0)
	if len(got) != 4 || !got[3].MarkLost {
		t.Fatalf("entry 4 does not carry the admission: %+v", got)
	}
}

// A key is minted for a record that has none, never over one that exists,
// and a key that is present but empty is named with the next step.
func TestAKeyIsNeverMintedOverAnExistingRecord(t *testing.T) {
	isolate(t)
	if err := Append(Entry{Cap: "sys.cpu", Outcome: Ran, Auth: Open}); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(seal.Path(keyFile)); err != nil {
		t.Fatal(err)
	}
	err := Append(Entry{Cap: "sys.mem", Outcome: Ran, Auth: Open})
	if err == nil || !strings.Contains(err.Error(), "will not mint") {
		t.Fatalf("a fresh key was minted over a record: %v", err)
	}
	if err := os.WriteFile(seal.Path(keyFile), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	err = Append(Entry{Cap: "sys.mem", Outcome: Ran, Auth: Open})
	if err == nil || !strings.Contains(err.Error(), seal.Path(keyFile)) {
		t.Fatalf("an empty key is not named by its path: %v", err)
	}
}

// The record is every one of its files. With the record rolled, removing the
// key and the active file left segments, the end mark and anchors behind, and
// a new key was minted over them: the old segments read as not rta's, the old
// mark was overwritten, and the record verified whole from a new entry 1.
func TestAKeyIsNeverMintedOverWhatIsLeftOfARolledRecord(t *testing.T) {
	isolate(t)
	small(t, 1<<10, 40)
	fill(t, 12)
	files, _ := Segments()
	if len(files) < 2 {
		t.Fatalf("the record did not roll, so this test proves nothing: %v", files)
	}
	mark, err := os.ReadFile(headPath())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{seal.Path(keyFile), Path()} {
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
	}
	err = Append(Entry{Cap: "sys.mem", Outcome: Ran, Auth: Open})
	if err == nil || !strings.Contains(err.Error(), "will not mint") || !strings.Contains(err.Error(), "every agent-log* file") {
		t.Fatalf("a fresh key was minted over a rolled record: %v", err)
	}
	if _, err := os.Stat(seal.Path(keyFile)); !os.IsNotExist(err) {
		t.Fatalf("a key was written anyway: %v", err)
	}
	if now, _ := os.ReadFile(headPath()); string(now) != string(mark) {
		t.Fatal("the old end mark was rewritten")
	}

	// And with every piece moved aside, a new record starts.
	dir := filepath.Dir(Path())
	entries, _ := os.ReadDir(dir)
	for _, de := range entries {
		if strings.HasPrefix(de.Name(), "agent-log") {
			if err := os.Remove(filepath.Join(dir, de.Name())); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := Append(Entry{Cap: "sys.mem", Outcome: Ran, Auth: Open}); err != nil {
		t.Fatalf("an empty directory did not start a record: %v", err)
	}
}

// Clip bounds a field of an entry in bytes, on a character boundary, and marks
// the cut: a byte-slice through a multi-byte character would put invalid UTF-8
// into a sealed file, where it stays. It walked back one character at a time
// from the end, 1.1 ms for a field of a mebibyte cut to 200 bytes, and is
// format.Head with a mark.
func TestClipCutsOnACharacterAndMarksTheCut(t *testing.T) {
	for _, tc := range []struct {
		in   string
		n    int
		want string
	}{
		{"short", 10, "short"},
		{"exactly", 7, "exactly"},
		{"abcdef", 3, "abc…"},
		{"aéb", 2, "a…"},
		{"日本語", 4, "日…"},
		{"abc", 0, "…"},
	} {
		if got := Clip(tc.in, tc.n); got != tc.want {
			t.Errorf("Clip(%q, %d) = %q, want %q", tc.in, tc.n, got, tc.want)
		}
	}
	long := strings.Repeat("é", 1<<19)
	if got := Clip(long, 201); !utf8.ValidString(got) || len(got) > 201+len("…") {
		t.Errorf("a mebibyte cut to 201 bytes came back as %d bytes, valid %v", len(got), utf8.ValidString(got))
	}
}

// A record too long for its line is left out of it, and the entry then reads as one of
// a call that named none. What says otherwise is asked of the entry, since a grant for
// a call that named none covers every record.
func TestAnEntrySaysItsRecordsWereLeftOut(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	long := strings.Repeat("x", maxLine*2)
	for _, e := range []Entry{
		{Cap: "http.get", Records: []string{long}, Outcome: Refused},
		{Cap: "note.add", Records: []string{"kept"}, Args: map[string]any{"body": long}, Outcome: Refused},
		{Cap: "note.add", Args: map[string]any{"body": long}, Outcome: Refused},
		{Cap: "sys.cpu", Outcome: Ran},
	} {
		if err := Append(e); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := Read(10)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []bool{true, false, false, false} {
		if got := entries[i].RecordsOmitted(); got != want {
			t.Errorf("entry %d, naming %d records, says its records were left out: %v, want %v", i, len(entries[i].Records), got, want)
		}
	}
}
