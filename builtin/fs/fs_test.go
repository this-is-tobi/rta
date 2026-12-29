package fs

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// tree builds a fixture on disk. Sizes are stated in the map, so a test can
// say what it expects rather than measuring what it happened to write.
func fixture(t *testing.T, files map[string]int) string {
	t.Helper()
	root := t.TempDir()
	for name, size := range files {
		full := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, make([]byte, size), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func run(t *testing.T, h plugin.Handler, values map[string]any) view.View {
	t.Helper()
	v, err := h(context.Background(), plugin.NewRequest(values, false, false))
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	return v
}

func rowFor(t *testing.T, tbl view.Table, name string) []string {
	t.Helper()
	for _, r := range tbl.Rows {
		if len(r) > 0 && r[0] == name {
			return r
		}
	}
	t.Fatalf("no row for %q in %v", name, tbl.Rows)
	return nil
}

func TestUsageRanksBiggestFirstAndSumsDirectories(t *testing.T) {
	root := fixture(t, map[string]int{
		"small.txt":       10,
		"big/one.bin":     3000,
		"big/two.bin":     2000,
		"medium/only.bin": 1000,
	})
	tbl, ok := run(t, runUsage, map[string]any{"path": root, "limit": 20, "apparent": true}).(view.Table)
	if !ok {
		t.Fatal("usage did not return a table")
	}
	var names []string
	for _, r := range tbl.Rows {
		names = append(names, r[0])
	}
	want := []string{"big/", "medium/", "small.txt"}
	if len(names) != len(want) {
		t.Fatalf("entries = %v, want %v", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Errorf("entry %d = %q, want %q (order: %v)", i, names[i], want[i], names)
		}
	}
	// A directory reports everything beneath it, not its own inode size.
	if got := rowFor(t, tbl, "big/"); !strings.Contains(got[1], "4.9 KiB") {
		t.Errorf("big/ size = %q, want the sum of its files", got[1])
	}
	if got := rowFor(t, tbl, "big/")[3]; got != "2" {
		t.Errorf("big/ file count = %q, want 2", got)
	}
}

// The share column is of what was scanned, which is what the reader is
// looking at — not of the disk, which they did not ask about.
func TestUsageSharesAreOfTheScannedTotal(t *testing.T) {
	root := fixture(t, map[string]int{"a.bin": 750, "b.bin": 250})
	tbl := run(t, runUsage, map[string]any{"path": root, "limit": 20, "apparent": true}).(view.Table)
	if got := rowFor(t, tbl, "a.bin")[2]; got != "75.0%" {
		t.Errorf("a.bin share = %q, want 75.0%%", got)
	}
	if got := rowFor(t, tbl, "b.bin")[2]; got != "25.0%" {
		t.Errorf("b.bin share = %q, want 25.0%%", got)
	}
}

// An empty directory has a zero total, and a percentage of zero is a division
// by zero — the arithmetic that turns a listing into a crash.
//
// It also says so to a person: an empty grid on a screen reads as a scan
// that failed, and the table carries the sentence drawn in its place.
func TestUsageOfAnEmptyDirectory(t *testing.T) {
	dir := t.TempDir()
	v := run(t, runUsage, map[string]any{"path": dir, "limit": 20})
	tbl, ok := v.(view.Table)
	if !ok || len(tbl.Rows) != 0 || tbl.Empty != dir+" is empty." {
		t.Errorf("an empty directory answered %#v, want a table with no rows and a sentence saying so", v)
	}
	page, _ := run(t, runUsage, map[string]any{"path": dir, "limit": 20, "detail": true}).(view.Sections)
	said := false
	for _, s := range page.Items {
		if tbl, ok := s.View.(view.Table); ok && s.ID == "entries" {
			said = tbl.Empty == dir+" is empty."
		}
	}
	if !said {
		t.Errorf("the detail page's ranking of an empty directory does not say it is empty: %#v", page)
	}
	// And one holding only empty files, where the total is zero but there is
	// something to show.
	root := fixture(t, map[string]int{"empty.txt": 0})
	tbl = run(t, runUsage, map[string]any{"path": root, "limit": 20}).(view.Table)
	if got := rowFor(t, tbl, "empty.txt")[2]; got != "" {
		t.Errorf("share of a zero total rendered as %q", got)
	}
}

// An empty directory is still a table to anything that parses it. It was
// answered with a sentence, which every format carried: -o json handed
// `jq '.rows[]'` a text view with no rows to iterate, and -o csv refused
// the text view and exited 2, where the empty table prints its header.
func TestAnEmptyDirectoryIsATableToAParser(t *testing.T) {
	v := run(t, runUsage, map[string]any{"path": t.TempDir(), "limit": 20})

	var out bytes.Buffer
	if err := cli.Render(&out, v, cli.Options{Format: cli.JSON}); err != nil {
		t.Fatalf("json: %v", err)
	}
	var env struct {
		Type string     `json:"type"`
		Rows [][]string `json:"rows"`
	}
	if err := json.Unmarshal(out.Bytes(), &env); err != nil || env.Type != "table" || env.Rows == nil || len(env.Rows) != 0 {
		t.Errorf("json = %s (%v); want a table whose rows are an empty array", out.String(), err)
	}

	out.Reset()
	if err := cli.Render(&out, v, cli.Options{Format: cli.CSV}); err != nil {
		t.Fatalf("csv: %v", err)
	}
	if got := strings.TrimSpace(out.String()); got != "Entry,Size,Share,Files" {
		t.Errorf("csv = %q, want the header row alone", got)
	}
}

// limit bounds what is shown, and Total has to keep reporting what exists —
// otherwise the reader takes the top 3 for the whole directory.
func TestUsageLimitDoesNotHideThatItLimited(t *testing.T) {
	root := fixture(t, map[string]int{"a": 5, "b": 4, "c": 3, "d": 2, "e": 1})
	tbl := run(t, runUsage, map[string]any{"path": root, "limit": 2}).(view.Table)
	if len(tbl.Rows) != 2 {
		t.Errorf("limit ignored: %d rows", len(tbl.Rows))
	}
	if tbl.Total != 5 {
		t.Errorf("Total = %d, want 5 — the reader must see that it was truncated", tbl.Total)
	}
}

// A symlink pointing at its own ancestor makes a naive walk run forever. This
// is the test that would hang rather than fail, which is why the walk uses
// Lstat and never follows one.
func TestUsageDoesNotFollowSymlinksIntoALoop(t *testing.T) {
	root := fixture(t, map[string]int{"real/file.bin": 100})
	if err := os.Symlink(root, filepath.Join(root, "real", "loop")); err != nil {
		t.Fatal(err)
	}
	tbl := run(t, runUsage, map[string]any{"path": root, "limit": 20}).(view.Table)
	if len(tbl.Rows) == 0 {
		t.Fatal("no entries")
	}
	// The link counts as its own small entry, never as a second copy of the
	// tree it points at.
	if got := rowFor(t, tbl, "real/")[1]; strings.Contains(got, "MiB") || strings.Contains(got, "GiB") {
		t.Errorf("the symlink was followed: real/ measured %q", got)
	}
}

func TestUsageRefusesAFileAndSaysWhatToDoInstead(t *testing.T) {
	root := fixture(t, map[string]int{"a.txt": 1})
	_, err := runUsage(context.Background(),
		plugin.NewRequest(map[string]any{"path": filepath.Join(root, "a.txt")}, false, false))
	if err == nil {
		t.Fatal("a file was measured as a directory")
	}
	var verr *view.Error
	if !asViewError(err, &verr) {
		t.Fatalf("error is not a view.Error: %T", err)
	}
	if verr.Hint == "" {
		t.Error("the error should say what to do instead")
	}
	// The capability it sends the reader to is named as the reader calls it:
	// an agent has the fs_hash tool, and no "fs hash" to run.
	_, err = runUsage(context.Background(), plugin.NewRequest(
		map[string]any{"path": filepath.Join(root, "a.txt")}, false, false).WithSurface(plugin.SurfaceMCP))
	if !asViewError(err, &verr) || !strings.Contains(verr.Hint, "the `fs_hash` tool") {
		t.Errorf("over MCP the hint = %v, want it naming the fs_hash tool", err)
	}
}

func TestUsageOnAMissingPath(t *testing.T) {
	_, err := runUsage(context.Background(),
		plugin.NewRequest(map[string]any{"path": filepath.Join(t.TempDir(), "nope")}, false, false))
	if err == nil {
		t.Fatal("a missing path was scanned")
	}
	if !strings.Contains(err.Error(), "no such path") {
		t.Errorf("error should name the problem plainly: %v", err)
	}
	// An agent reads the refusal and has no terminal to look for itself: what
	// to change is in the answer, as it is for every other refusal.
	if verr := view.AsError(err, "test"); verr.Hint == "" {
		t.Errorf("a missing path is refused with nothing to change: %+v", verr)
	}
}

func TestUsageDetailIsASectionedPage(t *testing.T) {
	root := fixture(t, map[string]int{"big/one.bin": 3000, "small.txt": 10})
	page, ok := run(t, runUsage, map[string]any{
		"path": root, "limit": 20, "detail": true,
	}).(view.Sections)
	if !ok {
		t.Fatal("detail did not return a page")
	}
	var titles []string
	for _, item := range page.Items {
		titles = append(titles, item.Title)
	}
	for _, want := range []string{"summary", "biggest entries", "largest files anywhere beneath"} {
		found := false
		for _, got := range titles {
			if got == want {
				found = true
			}
		}
		if !found {
			t.Errorf("no %q section; got %v", want, titles)
		}
	}
}

// A name the filesystem holds is drawn quoted where it does not read as
// itself, and handed to a program as it is: a script that reads the values
// gets a name it can open, and the drawing names no file. A directory's slash
// is the drawing's, not the name's.
func TestUsageHandsAProgramEachNameAsItIs(t *testing.T) {
	root := fixture(t, map[string]int{" padded": 10, "odd dir /inner.bin": 3000})
	page := run(t, runUsage, map[string]any{"path": root, "limit": 20, "detail": true}).(view.Sections)
	tables := map[string]view.Table{}
	for _, item := range page.Items {
		if tbl, ok := item.View.(view.Table); ok {
			tables[item.Title] = tbl
		}
	}
	for _, c := range []struct{ table, drawn, name string }{
		{"biggest entries", `" padded"`, " padded"},
		{"biggest entries", `"odd dir "/`, "odd dir "},
		{"largest files anywhere beneath", `" padded"`, " padded"},
		{"largest files anywhere beneath", "odd dir /inner.bin", "odd dir /inner.bin"},
	} {
		tbl := tables[c.table]
		if len(tbl.Columns) == 0 || tbl.Columns[0].Kind != view.KindName {
			t.Errorf("%s: the first column is not one of names: %+v", c.table, tbl.Columns)
		}
		found := false
		for i, r := range tbl.Rows {
			if r[0] != c.drawn {
				continue
			}
			found = true
			if got := tbl.Value(i, 0); got != c.name {
				t.Errorf("%s: the row drawn %s is valued %q, want %q", c.table, c.drawn, got, c.name)
			}
		}
		if !found {
			t.Errorf("%s: no row draws %s: %q", c.table, c.drawn, tbl.Rows)
		}
	}
}

// One of something reads as one.
//
// `rta fs tree <dir> --depth 1` printed "1 entries" against a directory it
// stopped at — proven at a prompt, not deduced. These counts are computed at
// the moment of printing, so they land on one as readily as on five, and
// every one of them sits on a line a person is reading in order to decide
// whether to believe the tool's arithmetic. The vocabulary in pkg/format is
// there so that no caller has to decide again how to say it.
func TestACountOfOneIsSingularInTreeAndUsage(t *testing.T) {
	root := fixture(t, map[string]int{"sub/only.txt": 3})

	tr := run(t, runTree, map[string]any{"path": root, "depth": 1, "limit": 12}).(view.Tree)
	var stopped string
	for _, n := range tr.Roots[0].Children {
		if n.Label == "sub/" {
			stopped = n.Detail
		}
	}
	if stopped != "1 entry" {
		t.Errorf("a directory holding one entry, not descended into, reads %q", stopped)
	}

	page := run(t, runUsage, map[string]any{"path": root, "limit": 20, "detail": true}).(view.Sections)
	var contents string
	for _, item := range page.Items {
		if kv, ok := item.View.(view.KeyValue); ok {
			for _, p := range kv.Pairs {
				if p.Key == "contents" {
					contents = p.Value
				}
			}
		}
	}
	if contents != "1 entry · 1 file beneath · 1 directory" {
		t.Errorf("a tree of one directory holding one file reads %q", contents)
	}
}

func TestTreeShowsDirectoriesFirstThenNames(t *testing.T) {
	root := fixture(t, map[string]int{
		"zeta.txt": 1, "alpha.txt": 1, "zdir/x": 1, "adir/y": 1,
	})
	tr, ok := run(t, runTree, map[string]any{"path": root, "depth": 1, "limit": 12}).(view.Tree)
	if !ok {
		t.Fatal("tree did not return a Tree")
	}
	if len(tr.Roots) != 1 {
		t.Fatalf("want one root, got %d", len(tr.Roots))
	}
	var labels []string
	for _, n := range tr.Roots[0].Children {
		labels = append(labels, n.Label)
	}
	want := []string{"adir/", "zdir/", "alpha.txt", "zeta.txt"}
	if len(labels) != len(want) {
		t.Fatalf("children = %v, want %v", labels, want)
	}
	for i := range want {
		if labels[i] != want[i] {
			t.Errorf("child %d = %q, want %q (%v)", i, labels[i], want[i], labels)
		}
	}
}

// A negative depth is refused, and 0 still means no limit.
//
// The depth declared no bound, so -1 was taken and read as no limit — the
// same as 0, by way of a check that happened to fail the same way — while
// `rta explain`, the MCP schema and a dashboard tile's check all said any
// integer would do.
func TestUsageDepthIsZeroOrMore(t *testing.T) {
	var usage plugin.Capability
	for _, c := range Plugin().Capabilities {
		if c.ID == "fs.usage" {
			usage = c
		}
	}
	guarded := registry.GuardInputs(usage)
	call := func(depth int) error {
		in := plugin.Resolve(usage, plugin.Inputs{Caller: map[string]any{"path": t.TempDir(), "depth": depth}})
		_, err := guarded(context.Background(), plugin.NewRequest(in, false, false))
		return err
	}
	if err := call(-1); err == nil || view.AsError(err, "test").Code != "core.input.range" ||
		!strings.Contains(err.Error(), "at least 0") {
		t.Errorf("depth -1: err = %v, want core.input.range naming at least 0", err)
	}
	if err := call(0); err != nil {
		t.Errorf("depth 0, no limit, was refused: %v", err)
	}
}

// A branch that stopped listing looks exactly like an empty directory, and
// that is a lie about the filesystem.
func TestTreeSaysWhatItIsNotShowing(t *testing.T) {
	files := map[string]int{}
	for _, n := range []string{"a", "b", "c", "d", "e"} {
		files["many/"+n] = 1
	}
	files[".hidden"] = 1
	root := fixture(t, files)

	tr := run(t, runTree, map[string]any{"path": root, "depth": 1, "limit": 12}).(view.Tree)
	details := map[string]string{}
	for _, n := range tr.Roots[0].Children {
		details[n.Label] = n.Detail
	}
	// Not descending is not the same as being empty.
	if !strings.Contains(details["many/"], "5 entries") {
		t.Errorf("a directory below the depth limit did not say how much it holds: %v", details)
	}
	if !strings.Contains(details["…"], "hidden") {
		t.Errorf("hidden entries were dropped without saying so: %v", details)
	}

	// And per-directory truncation.
	tr = run(t, runTree, map[string]any{"path": root, "depth": 2, "limit": 2}).(view.Tree)
	var found bool
	for _, n := range tr.Roots[0].Children {
		if n.Label == "many/" {
			for _, c := range n.Children {
				if c.Label == "…" && strings.Contains(c.Detail, "more") {
					found = true
				}
			}
		}
	}
	if !found {
		t.Error("a truncated directory did not say how many entries it hid")
	}
}

// `fs tree -o json` had a child named "…" for each branch that was cut, and an
// entry really named that was the same label: dropped with them it would make
// a file disappear from the answer an agent reads, so the marker is told from
// the name by the name being shown quoted, and the cut is said in the warnings.
func TestTreeEncodesWhatItCutAsWarningsAndKeepsAnEntryNamedLikeTheMarker(t *testing.T) {
	files := map[string]int{".hidden": 1, "…": 3}
	for _, n := range []string{"a", "b", "c"} {
		files["many/"+n] = 1
	}
	root := fixture(t, files)

	data, err := view.Marshal(view.Envelope{View: run(t, runTree, map[string]any{"path": root, "depth": 2, "limit": 2})})
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Roots []struct {
			Children []struct {
				Label    string `json:"label"`
				Children []struct {
					Label string `json:"label"`
				} `json:"children"`
			} `json:"children"`
		} `json:"roots"`
		Warnings []struct{ Code, Message string } `json:"warnings"`
	}
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	var top []string
	for _, c := range m.Roots[0].Children {
		top = append(top, c.Label)
		for _, g := range c.Children {
			if g.Label == view.CutLabel {
				t.Errorf("%s has a cut marker among its entries: %s", c.Label, data)
			}
		}
	}
	if !slices.Contains(top, `"…"`) {
		t.Errorf("the entry named like the marker is gone or unquoted: %q\n%s", top, data)
	}
	var said []string
	for _, w := range m.Warnings {
		if w.Code != "core.tree.cut" {
			t.Errorf("warning %+v", w)
		}
		said = append(said, w.Message)
	}
	if len(said) != 2 || !strings.HasSuffix(said[0], "many/: 1 more") || !strings.HasSuffix(said[1], ": 1 hidden (--all)") {
		t.Errorf("warnings = %q, want the branch cut at its limit and the hidden one", said)
	}
}

func TestTreeShowsSymlinkTargetsWithoutFollowingThem(t *testing.T) {
	root := fixture(t, map[string]int{"real/deep/file.bin": 10})
	if err := os.Symlink(filepath.Join(root, "real"), filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	tr := run(t, runTree, map[string]any{"path": root, "depth": 3, "limit": 12}).(view.Tree)
	for _, n := range tr.Roots[0].Children {
		if n.Label != "link" {
			continue
		}
		if !strings.HasPrefix(n.Detail, "→ ") {
			t.Errorf("symlink detail = %q, want its target", n.Detail)
		}
		if len(n.Children) != 0 {
			t.Errorf("the symlink was descended into: %+v", n.Children)
		}
		return
	}
	t.Error("no link entry in the tree")
}

// depth 0 or negative would otherwise mean "show nothing", which reads as an
// empty directory.
func TestTreeDepthIsAtLeastOne(t *testing.T) {
	root := fixture(t, map[string]int{"a.txt": 1})
	for _, depth := range []int{0, -1} {
		tr := run(t, runTree, map[string]any{"path": root, "depth": depth, "limit": 12}).(view.Tree)
		if len(tr.Roots[0].Children) == 0 {
			t.Errorf("depth %d showed nothing at all", depth)
		}
	}
}

func TestHashMatchesAndSaysSo(t *testing.T) {
	root := fixture(t, map[string]int{"f.bin": 0})
	path := filepath.Join(root, "f.bin")
	if err := os.WriteFile(path, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("hello"))
	want := hex.EncodeToString(sum[:])

	kv := run(t, runHash, map[string]any{"path": path, "algo": "sha256"}).(view.KeyValue)
	if got := pairValue(kv, "sha256"); got != want {
		t.Errorf("sha256 = %q, want %q", got, want)
	}

	// The comparison is the point: two hex strings are what people are bad at.
	for _, spelling := range []string{
		want, strings.ToUpper(want), "sha256:" + want, "  " + want + "  ",
		want + "  f.bin", "*" + want,
		// A pasted shasum line whose filename holds a colon was cut at that
		// colon, and a correct checksum reported "NO".
		want + "  report:v2.txt", want + " *report:v2.txt",
		"sha256: " + want, "SHA256:" + want + "  report:v2.txt",
	} {
		kv = run(t, runHash, map[string]any{"path": path, "algo": "sha256", "expect": spelling}).(view.KeyValue)
		if got := pairValue(kv, "match"); !strings.HasPrefix(got, "yes") {
			t.Errorf("expect %q did not match: %q", spelling, got)
		}
	}
}

// A file that is not the one described is an error, not a row reading NO
// beside exit 0: `rta fs hash f --expect $SUM && install f` ran the install
// on the file it had just found was not the one described. Both checksums are
// in the message, which is all a reader has to compare.
func TestAMismatchIsAnErrorCarryingBothChecksums(t *testing.T) {
	root := fixture(t, map[string]int{"f.bin": 0})
	path := filepath.Join(root, "f.bin")
	if err := os.WriteFile(path, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("hello"))
	have := hex.EncodeToString(sum[:])
	other := strings.Repeat("0", 64)

	_, err := runHash(context.Background(), plugin.NewRequest(
		map[string]any{"path": path, "algo": "sha256", "expect": "sha256:" + strings.ToUpper(other)}, false, false))
	verr := view.AsError(err, "x")
	if err == nil || verr.Code != "fs.hash.mismatch" {
		t.Fatalf("a wrong checksum: %v, want fs.hash.mismatch", err)
	}
	for _, want := range []string{have, other, "sha256"} {
		if !strings.Contains(verr.Message, want) {
			t.Errorf("message %q does not hold %q", verr.Message, want)
		}
	}
}

// A checksum no digest of the algorithm can be is refused, not compared. A
// sha512 sum given to the default sha256 came back "NO — this is not the
// described file", the verdict that sends somebody to re-download a file that
// is fine, or to distrust a release that is.
func TestAChecksumOfAnotherLengthIsRefusedNotCompared(t *testing.T) {
	root := fixture(t, map[string]int{"f.bin": 4})
	path := filepath.Join(root, "f.bin")
	for _, c := range []struct {
		algo, expect, message, hint string
	}{
		{"sha256", strings.Repeat("a", 128), "128 hex digits, where a sha256 is 64", "--algo sha512"},
		{"sha256", strings.Repeat("a", 40), "40 hex digits, where a sha256 is 64", "--algo sha1"},
		{"sha512", "sha256:" + strings.Repeat("a", 64), "64 hex digits, where a sha512 is 128", "--algo sha256"},
		{"sha256", strings.Repeat("a", 63), "63 hex digits, where a sha256 is 64", "cut short"},
		{"md5", strings.Repeat("a", 32) + "g", "", "takes the checksum itself"},
	} {
		_, err := runHash(context.Background(), plugin.NewRequest(
			map[string]any{"path": path, "algo": c.algo, "expect": c.expect}, false, false))
		if err == nil {
			t.Errorf("%s given %q: compared", c.algo, c.expect)
			continue
		}
		verr := view.AsError(err, "x")
		if verr.Code != "fs.hash.expect" || !strings.Contains(verr.Message, c.message) ||
			!strings.Contains(verr.Hint, c.hint) {
			t.Errorf("%s given %q: %v (hint %q), want fs.hash.expect saying %q and %q",
				c.algo, c.expect, err, verr.Hint, c.message, c.hint)
		}
	}
}

// An expect holding no checksum — "sha256:$SUM" with SUM unset — was skipped,
// leaving a hash and no verdict where a script was checking for one. It is
// refused, naming the input.
func TestAnExpectWithNoChecksumInItIsRefused(t *testing.T) {
	root := fixture(t, map[string]int{"f.bin": 4})
	path := filepath.Join(root, "f.bin")
	for _, spelling := range []string{"sha256:", " sha256: ", "*"} {
		_, err := runHash(context.Background(), plugin.NewRequest(
			map[string]any{"path": path, "algo": "sha256", "expect": spelling}, false, false))
		ve := view.AsError(err, "x")
		if err == nil || ve.Code != "fs.hash.expect" || !strings.Contains(ve.Hint, "--expect") {
			t.Errorf("expect %q: want fs.hash.expect naming --expect, got %v", spelling, err)
		}
	}
	// No expect at all is a plain hash, as it always was.
	kv := run(t, runHash, map[string]any{"path": path, "algo": "sha256", "expect": "  "}).(view.KeyValue)
	if pairValue(kv, "match") != "" {
		t.Errorf("a blank expect was compared: %+v", kv)
	}
}

// sha1 and md5 are offered because projects still publish them, and the
// output has to say what they are worth.
func TestWeakHashesCarryTheirCaveat(t *testing.T) {
	root := fixture(t, map[string]int{"f.bin": 4})
	path := filepath.Join(root, "f.bin")
	for algo, weak := range map[string]bool{"md5": true, "sha1": true, "sha256": false, "sha512": false} {
		kv := run(t, runHash, map[string]any{"path": path, "algo": algo}).(view.KeyValue)
		note := pairValue(kv, "note")
		if weak && note == "" {
			t.Errorf("%s carries no caveat", algo)
		}
		if !weak && note != "" {
			t.Errorf("%s should need no caveat, got %q", algo, note)
		}
	}
}

// A pipe says of itself that it holds nothing: `cat file | rta fs hash /dev/stdin` had the
// right checksum beside 0 B.
func TestTheSizeOfAHashIsWhatWasHashed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pipe")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	go func() { _ = os.WriteFile(path, []byte("hello"), 0) }()
	v, err := runHash(t.Context(), plugin.NewRequest(map[string]any{"path": path, "algo": "sha256"}, false, false).WithSurface(plugin.SurfaceCLI))
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("hello"))
	if kv := v.(view.KeyValue); pairValue(kv, "size") != "5 B" || pairValue(kv, "sha256") != hex.EncodeToString(sum[:]) {
		t.Errorf("five bytes through a pipe: %v", kv.Pairs)
	}
}

func TestHashRejectsUnknownAlgorithmsAndDirectories(t *testing.T) {
	root := fixture(t, map[string]int{"f.bin": 1})
	_, err := runHash(context.Background(), plugin.NewRequest(
		map[string]any{"path": filepath.Join(root, "f.bin"), "algo": "sha3"}, false, false))
	if err == nil {
		t.Error("an unknown algorithm was accepted")
	} else if !strings.Contains(err.Error(), "sha3") {
		t.Errorf("the error should name what was rejected: %v", err)
	}

	if _, err := runHash(context.Background(),
		plugin.NewRequest(map[string]any{"path": root, "algo": "sha256"}, false, false)); err == nil {
		t.Error("a directory was hashed")
	}
	_, err = runHash(context.Background(), plugin.NewRequest(
		map[string]any{"path": root, "algo": "sha256"}, false, false).WithSurface(plugin.SurfaceTUI))
	if verr := view.AsError(err, "fs.test"); !strings.Contains(verr.Hint, "`fs.usage` measures a directory") {
		t.Errorf("in the TUI the hint = %q, want it naming fs.usage as the TUI lists it", verr.Hint)
	}
}

func TestHumanBytes(t *testing.T) {
	cases := map[int64]string{
		0: "0 B", 1: "1 B", 1023: "1023 B", 1024: "1.0 KiB",
		1536: "1.5 KiB", 1048576: "1.0 MiB", 1073741824: "1.0 GiB",
	}
	for n, want := range cases {
		if got := humanBytes(n); got != want {
			t.Errorf("humanBytes(%d) = %q, want %q", n, got, want)
		}
	}
	// A very large size must not run off the end of the unit table.
	if got := humanBytes(1 << 62); strings.Contains(got, "%!") || got == "" {
		t.Errorf("humanBytes(1<<62) = %q", got)
	}
}

func pairValue(kv view.KeyValue, key string) string {
	for _, p := range kv.Pairs {
		if p.Key == key {
			return p.Value
		}
	}
	return ""
}

func asViewError(err error, target **view.Error) bool {
	if v, ok := err.(*view.Error); ok {
		*target = v
		return true
	}
	return false
}

// fs.tree is the fs dashboard tile (fs.usage carries NoPreview), so this is
// the page opening that tile lands on. Before it existed, fs was the only
// plugin whose tile expanded into exactly what the tile already showed.
func TestTreeDetailIsAComposedPage(t *testing.T) {
	files := map[string]int{}
	for _, n := range []string{"a", "b", "c", "d", "e"} {
		files["many/"+n] = 1
	}
	files[".hidden"] = 1
	files["deep/down/far.txt"] = 1
	// Four visible entries at the root against --limit 2, so the trim is real
	// rather than assumed: the first version of this test counted two and
	// truncated nothing.
	files["loose1.txt"] = 1
	files["loose2.txt"] = 1
	root := fixture(t, files)

	v := run(t, runTree, map[string]any{"path": root, "depth": 1, "limit": 2, "detail": true})
	page, ok := v.(view.Sections)
	if !ok {
		t.Fatalf("detail returned %T, want view.Sections", v)
	}
	keys := map[string]view.View{}
	for _, s := range page.Items {
		keys[s.Key()] = s.View
	}
	// Addressed by section id, which is what Section.Key() returns when one
	// is set — the stable handle, kebab-case like every other identifier in
	// rta, as opposed to the title, which is prose and free to change.
	for _, want := range []string{"summary", "tree", "not-shown"} {
		if _, ok := keys[want]; !ok {
			t.Errorf("no %q section: %v", want, page.Items)
		}
	}
	if _, ok := keys["tree"].(view.Tree); !ok {
		t.Errorf("the tree section holds %T, not the tree", keys["tree"])
	}

	// The point of the section: every bound in one place. Scattered through
	// the branches they happened in, these are what a reader has to find and
	// recognise before concluding the tree is complete — and the markers for
	// depth, --limit and dotfiles look nothing alike.
	missing, ok := keys["not-shown"].(view.KeyValue)
	if !ok {
		t.Fatalf("not-shown holds %T, want KeyValue", keys["not-shown"])
	}
	got := map[string]string{}
	for _, p := range missing.Pairs {
		got[p.Key] = p.Value
	}
	for _, want := range []string{"below depth", "past limit", "hidden"} {
		if got[want] == "" {
			t.Errorf("no %q entry: %v", want, got)
		}
	}
	// depth 1 stops at both directories; limit 2 trims the third entry.
	if !strings.Contains(got["below depth"], "2 directories") {
		t.Errorf("below depth = %q, want both stopped directories counted", got["below depth"])
	}
	if !strings.Contains(got["hidden"], "1 dotfile") {
		t.Errorf("hidden = %q, want the one dotfile counted", got["hidden"])
	}
}

// "complete" and "this build forgot to count" must not render identically.
func TestTreeDetailSaysSoWhenNothingIsHidden(t *testing.T) {
	root := fixture(t, map[string]int{"a.txt": 1, "sub/b.txt": 1})
	page := run(t, runTree, map[string]any{
		"path": root, "depth": 5, "limit": 100, "detail": true,
	}).(view.Sections)
	for _, s := range page.Items {
		if s.Key() != "not-shown" {
			continue
		}
		txt, ok := s.View.(view.Text)
		if !ok {
			t.Fatalf("not shown holds %T, want a Text saying the tree is complete", s.View)
		}
		if !strings.Contains(txt.Body, "Nothing") {
			t.Errorf("not shown = %q", txt.Body)
		}
		return
	}
	t.Error("a complete tree omitted the section entirely, which reads as an unfinished page")
}

// The tree's detail page answers the other half of the question.
//
// Every other detail page in the catalogue is composed from what sibling
// capabilities already return (plugin.Page), and this one was not: it showed
// the walk it had just done and stopped. The reason recorded in the code was
// that fs.usage is a recursive scan carrying NoPreview — which conflated two
// different things. NoPreview means do not run me *unprompted*, because the
// dashboard refreshes on a timer. A detail page is the opposite case:
// somebody pressed enter.
//
// The objection underneath it was real and is answered by passing the bound
// rather than dropping the section, which is what this test pins: the
// composed scan gets this request's own --depth, so it walks the same shape
// the tree just walked instead of starting an unbounded scan from a keypress.
func TestTreeDetailComposesUsageWithinTheSameBound(t *testing.T) {
	root := t.TempDir()
	// deep/ sits below --depth 1, so an unbounded scan would count it and a
	// correctly bounded one would not.
	deep := filepath.Join(root, "shallow", "deep")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "top.bin"), make([]byte, 4096), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(deep, "buried.bin"), make([]byte, 1<<20), 0o644); err != nil {
		t.Fatal(err)
	}

	v := run(t, runTree, map[string]any{"path": root, "depth": 1, "limit": 12, "detail": true})
	secs, ok := v.(view.Sections)
	if !ok {
		t.Fatalf("detail view is %T, not sections", v)
	}
	var largest view.View
	ids := make([]string, 0, len(secs.Items))
	for _, s := range secs.Items {
		ids = append(ids, s.ID)
		if s.ID == "largest" {
			largest = s.View
		}
	}
	if largest == nil {
		t.Fatalf("no `largest` section: the page is %v", ids)
	}
	tbl, ok := largest.(view.Table)
	if !ok {
		t.Fatalf("largest section is %T, want a table", largest)
	}
	if len(tbl.Rows) == 0 {
		t.Fatal("the largest-entries section is empty")
	}

	// Bounded: at --depth 1 the scan must not have descended into shallow/
	// to find the 1 MiB file, so shallow/ is reported at the size of what
	// the bound let it see rather than at 1 MiB.
	for _, row := range tbl.Rows {
		if strings.HasPrefix(row[0], "shallow") && strings.Contains(row[1], "MiB") {
			t.Errorf("the composed scan ignored --depth: %v", row)
		}
	}
}

// A scan bounded by a depth says what the bound left out of its sizes. Nothing
// did: at the tree's default of two levels, its detail page ranked
// node_modules/ by its first two levels, a few hundred kilobytes of the
// gigabyte under it, as if that were all it held, and `fs usage --depth 1`
// sized every directory by its own files with nothing to say so.
func TestAUsageBoundedByDepthSaysWhatItLeftOut(t *testing.T) {
	root := fixture(t, map[string]int{
		"top.bin": 10, "shallow/a.bin": 10, "shallow/deep/buried.bin": 1 << 20, "other/x/y/z.bin": 1,
	})
	depthWarning := func(warnings []view.Error) *view.Error {
		for i := range warnings {
			if warnings[i].Code == "fs.usage.depth" {
				return &warnings[i]
			}
		}
		return nil
	}

	tbl := run(t, runUsage, map[string]any{"path": root, "depth": 1, "limit": 20}).(view.Table)
	w := depthWarning(tbl.Warnings)
	if w == nil {
		t.Fatalf("a scan cut at depth 1 said nothing of it: %+v", tbl.Warnings)
	}
	if !strings.Contains(w.Message, "2 directories") || !strings.Contains(w.Hint, "--depth 0") {
		t.Errorf("warning = %+v, want the two directories left out and the depth that measures them", w)
	}
	if all := run(t, runUsage, map[string]any{"path": root, "depth": 0, "limit": 20}).(view.Table); depthWarning(all.Warnings) != nil {
		t.Errorf("a scan with no bound warned of one: %+v", all.Warnings)
	}

	page := run(t, runUsage, map[string]any{"path": root, "depth": 1, "limit": 20, "detail": true}).(view.Sections)
	if summary := page.Items[0].View.(view.KeyValue); !slices.ContainsFunc(summary.Pairs, func(p view.Pair) bool {
		return p.Key == "below depth" && strings.Contains(p.Value, "2 directories")
	}) {
		t.Errorf("the detail summary does not say what the depth left out: %+v", summary.Pairs)
	}

	tree := run(t, runTree, map[string]any{"path": root, "depth": 1, "limit": 12, "detail": true}).(view.Sections)
	for _, s := range tree.Items {
		if s.ID != "largest" {
			continue
		}
		if depthWarning(s.View.(view.Table).Warnings) == nil {
			t.Errorf("the tree's largest entries do not say their sizes stop at its depth: %+v", s.View)
		}
		return
	}
	t.Error("the tree's detail page has no largest section")
}

// blinded makes one subdirectory unreadable and returns the fixture root.
func blinded(t *testing.T, files map[string]int, dir string) string {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("file modes do not deny the owner here")
	}
	root := fixture(t, files)
	blind := filepath.Join(root, dir)
	if err := os.Chmod(blind, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(blind, 0o755) })
	return root
}

// **A share is a share of what was counted, and the compact table never said
// which.** The detail page has reported `skipped` all along; the table
// somebody actually looks at presented "this directory is 95% of the tree"
// as a percentage of a total that silently left out every subtree it could
// not read.
func TestUsageSaysWhenItCouldNotCountEverything(t *testing.T) {
	root := blinded(t, map[string]int{
		"visible/a.bin": 4096,
		"locked/b.bin":  4096,
	}, "locked")

	tbl := run(t, runUsage, map[string]any{"path": root}).(view.Table)
	if len(tbl.Warnings) == 0 {
		t.Fatalf("a subtree that could not be counted left no trace: %+v", tbl.Rows)
	}
	if tbl.Warnings[0].Code != "fs.usage.partial" {
		t.Errorf("code = %q, want fs.usage.partial", tbl.Warnings[0].Code)
	}
	// A fully readable tree says nothing extra, or the caveat stops being
	// worth reading.
	clean := run(t, runUsage, map[string]any{
		"path": fixture(t, map[string]int{"a/b.bin": 512}),
	}).(view.Table)
	if len(clean.Warnings) != 0 {
		t.Errorf("a readable tree warned anyway: %+v", clean.Warnings)
	}
}

// **"I could not count these" is not "there are none".**
//
// At the --depth boundary the tree reports how many entries are inside a
// directory it did not descend into — precisely because not descending is
// not the same as being empty. An unreadable one counted as 0 and so got no
// detail at all, rendering as a bare `name/`: exactly how an empty directory
// renders, which is the confusion the count exists to remove.
func TestTreeMarksADirectoryItCouldNotCountAtTheDepthBoundary(t *testing.T) {
	root := blinded(t, map[string]int{"locked/deep/a.bin": 16}, "locked")

	v := run(t, runTree, map[string]any{"path": root, "depth": 1})
	var detail string
	for _, n := range v.(view.Tree).Roots[0].Children {
		if strings.HasPrefix(n.Label, "locked") {
			detail = n.Detail
		}
	}
	if detail == "" {
		t.Fatal("a directory whose contents could not be counted rendered as an empty one")
	}
	if !strings.Contains(detail, "unreadable") {
		t.Errorf("detail = %q, want it to say the directory could not be read", detail)
	}
}

// A directory the walk could not open says why beside its name, as one it
// could not list always had: a bare "unreadable" read as though the reason
// were not known.
func TestTreeSaysWhyADirectoryCouldNotBeOpened(t *testing.T) {
	root := blinded(t, map[string]int{"locked/deep/a.bin": 16}, "locked")

	v := run(t, runTree, map[string]any{"path": root, "depth": 3})
	for _, n := range v.(view.Tree).Roots[0].Children {
		if strings.HasPrefix(n.Label, "locked") && n.Detail != "unreadable: permission denied" {
			t.Errorf("detail = %q, want it to say why the directory could not be read", n.Detail)
		}
	}
}

// **A walk the deadline cut short is not a tree.** children returns nil on
// cancellation with no marker of its own, so a timeout partway through
// produced a normally-shaped, apparently complete view of a directory
// nobody finished reading. fs.usage has made this check since it was
// written; this is the same check on the other walk.
func TestTreeRefusesAWalkThatWasCancelled(t *testing.T) {
	root := fixture(t, map[string]int{"a/b/c.bin": 16})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := runTree(ctx, plugin.NewRequest(map[string]any{"path": root, "depth": 3}, false, false))
	if err == nil {
		t.Fatal("a cancelled walk returned a tree as though it were complete")
	}
	if code := view.AsError(err, "").Code; code != "fs.tree.cancelled" {
		t.Errorf("code = %q, want fs.tree.cancelled", code)
	}
}

// A path the operating system will not let rta read is not a refused credential:
// `.denied` is what a dashboard tile stops asking on, and a tile on a directory
// that a chmod makes readable has to see it. Said as unreadable, the word the
// tree uses for a directory it could not open.
func TestAPathTheOSRefusesIsUnreadableAndNotARefusedCredential(t *testing.T) {
	denied := &os.PathError{Op: "open", Path: "/var/log/secure", Err: os.ErrPermission}
	for _, code := range []string{"fs.tree", "fs.hash", "fs.usage"} {
		verr := pathError(code, "/var/log/secure", denied)
		if verr.Code != code+".unreadable" {
			t.Errorf("%s: code = %q, want %s.unreadable", code, verr.Code, code)
		}
		if verr.CredentialRefused() {
			t.Errorf("%s: a file the OS refused is read as a refused credential", verr.Code)
		}
	}
}

// fs.usage walks a tree on every run: 0.46 s for 100,000 files, and a home
// directory is more. A tile of it ran at the pace a read of this machine gets,
// every five seconds, which is a core kept busy to say what changes by the hour.
// The pace is a floor, so a tile that states a faster one is held to it.
func TestUsageDeclaresAPaceFloor(t *testing.T) {
	for _, c := range Plugin().Capabilities {
		if c.ID != "fs.usage" {
			continue
		}
		if c.Pace() != 5*time.Minute {
			t.Errorf("fs.usage runs on a tile every %s, want 5m0s", c.Pace())
		}
		if got, cut := plugin.ClampPace(c, 5*time.Second); got != 5*time.Minute || !cut {
			t.Errorf("a tile asking for 5s runs every %s (cut %v), want the floor of 5m0s", got, cut)
		}
		return
	}
	t.Error("fs.usage is not declared")
}
