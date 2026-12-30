package lastanswer

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/paths"
	"github.com/this-is-tobi/rta/pkg/view"
)

func ownData(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "data")
	t.Setenv("RTA_DATA_DIR", dir)
	return dir
}

func watched() view.View {
	return view.Table{
		Columns: []view.Column{{Name: "product"}, {Name: "ends"}},
		Rows:    [][]string{{"nodejs", "2027-04-30"}},
		Total:   1,
	}
}

func TestAnAnswerIsReadBackWithWhenItWasGiven(t *testing.T) {
	ownData(t)
	now := time.Now()
	Write("eol.watch", watched(), now.Add(-time.Hour))

	got, at, ok := Read("eol.watch", now)
	if !ok || !reflect.DeepEqual(got, watched()) {
		t.Fatalf("read back %#v, %v", got, ok)
	}
	if !at.Equal(now.Add(-time.Hour)) {
		t.Errorf("given at %v, want %v", at, now.Add(-time.Hour))
	}
	if _, _, ok := Read("eol.watch of another profile", now); ok {
		t.Error("an answer was given to another question")
	}
}

// What is on disk is the operator's alone, like the rest of the data directory.
func TestAnAnswerIsTheOwnersAlone(t *testing.T) {
	dir := ownData(t)
	Write("eol.watch", watched(), time.Now())
	for path, want := range map[string]os.FileMode{
		filepath.Join(dir, folder):                      0o700,
		filepath.Join(dir, folder, nameOf("eol.watch")): 0o600,
	} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != want {
			t.Errorf("%s is %o, want %o", path, got, want)
		}
	}
}

// The question names profiles and what a tile was given, and a file name is read by
// whoever lists the directory.
func TestTheNameOfAFileSaysNothingOfTheQuestion(t *testing.T) {
	if name := nameOf("eol.watch@production"); strings.Contains(name, "production") || strings.Contains(name, "eol") {
		t.Errorf("the file is called %s", name)
	}
}

// **A masked value is not written.** The capability that declares Keep says its answer
// may be on disk, and a column it masks on every screen is one it did not mean.
func TestAMaskedValueIsNotWritten(t *testing.T) {
	dir := ownData(t)
	Write("q", view.KeyValue{Pairs: []view.Pair{{Key: "token", Value: "hunter2"}}, Redacted: []string{"token"}}, time.Now())
	raw, err := os.ReadFile(filepath.Join(dir, folder, nameOf("q")))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "hunter2") {
		t.Error("the masked value is in the file")
	}
}

// Every refusal is a miss: the tile is then run, or says it was not.
func TestWhatRtaDidNotWriteIsNoAnswer(t *testing.T) {
	now := time.Now()
	for name, spoil := range map[string]func(t *testing.T, path string){
		"changed": func(t *testing.T, path string) {
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			rewrite(t, path, []byte(strings.Replace(string(raw), "nodejs", "nodejz", 1)))
		},
		"cut short": func(t *testing.T, path string) {
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			rewrite(t, path, raw[:20])
		},
		"moved to another question": func(t *testing.T, path string) {
			raw, err := os.ReadFile(filepath.Join(filepath.Dir(path), nameOf("other")))
			if err != nil {
				t.Fatal(err)
			}
			rewrite(t, path, raw)
		},
		"the key is gone": func(t *testing.T, _ string) {
			if err := os.Remove(filepath.Join(paths.Data(), keyFile)); err != nil {
				t.Fatal(err)
			}
		},
		"no file": func(t *testing.T, path string) {
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := ownData(t)
			Write("q", watched(), now)
			Write("other", watched(), now)
			if _, _, ok := Read("q", now); !ok {
				t.Fatal("the fixture reads nothing")
			}
			spoil(t, filepath.Join(dir, folder, nameOf("q")))
			if v, _, ok := Read("q", now); ok {
				t.Errorf("read %#v", v)
			}
		})
	}
}

func rewrite(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// An answer from tomorrow is a clock that was put back, and nothing can say how old it is;
// one of last month is no answer any more.
func TestAnAnswerOutOfItsTimeIsNoAnswer(t *testing.T) {
	ownData(t)
	now := time.Now()
	for name, at := range map[string]time.Time{"from the future": now.Add(time.Hour), "too old": now.Add(-keptFor - time.Hour)} {
		Write("q", watched(), at)
		if _, _, ok := Read("q", now); ok {
			t.Errorf("%s: read", name)
		}
	}
}

func TestOldAnswersLeaveTheDisk(t *testing.T) {
	dir := ownData(t)
	Write("gone", watched(), time.Now())
	old := time.Now().Add(-keptFor - time.Hour)
	if err := os.Chtimes(filepath.Join(dir, folder, nameOf("gone")), old, old); err != nil {
		t.Fatal(err)
	}
	Write("new", watched(), time.Now())
	if _, err := os.Stat(filepath.Join(dir, folder, nameOf("gone"))); !os.IsNotExist(err) {
		t.Errorf("the old answer is still there: %v", err)
	}
	if _, _, ok := Read("new", time.Now()); !ok {
		t.Error("the new answer went with it")
	}
}

func TestAnAnswerTooLargeToKeepIsNotKept(t *testing.T) {
	ownData(t)
	big := view.Text{Body: strings.Repeat("x", maxAnswer+1)}
	Write("q", watched(), time.Now())
	Write("q", big, time.Now())
	if v, _, ok := Read("q", time.Now()); ok {
		t.Errorf("the tile would show %.40s, which is not its last answer", fmt.Sprint(v))
	}
}

// The TUI runs a kept tile when it opens because what it finds bounds how often that is.
// A data directory that cannot be written bounds nothing.
func TestAFolderThatCannotBeWrittenIsSaid(t *testing.T) {
	dir := ownData(t)
	if !Usable() {
		t.Error("a data directory rta can make is not usable")
	}
	if err := os.RemoveAll(filepath.Join(dir, folder)); err != nil {
		t.Fatal(err)
	}
	rewrite(t, filepath.Join(dir, folder), []byte("in the way"))
	if Usable() {
		t.Error("a file in the way of the folder is usable")
	}
}

// The folder can be a link, to another disk or by somebody else's hand, and what is old
// there is not all rta's.
func TestWhatRtaDidNotWriteIsNotRemovedForBeingOld(t *testing.T) {
	data, theirs := ownData(t), t.TempDir()
	if err := os.MkdirAll(data, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(theirs, filepath.Join(data, folder)); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-keptFor - time.Hour)
	unfinished := "." + nameOf("gone") + "-1234.tmp"
	for _, name := range []string{"thesis.txt", "notes.pb", ".notes.pb-1.tmp", nameOf("gone"), unfinished} {
		path := filepath.Join(theirs, name)
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}
	Write("new", watched(), time.Now())
	var left []string
	entries, err := os.ReadDir(theirs)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		left = append(left, e.Name())
	}
	want := []string{".notes.pb-1.tmp", nameOf("new"), "notes.pb", "thesis.txt"}
	slices.Sort(want)
	if !slices.Equal(left, want) {
		t.Errorf("the folder holds %q, want %q", left, want)
	}
}
