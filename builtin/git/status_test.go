package git

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-billy/v5/osfs"
	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/index"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func TestStatusReportsCleanRepoAsEmpty(t *testing.T) {
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "a.txt", "hello\n", "initial")

	tbl := table(t, runStatus, req(t, dir, nil))
	if len(tbl.Rows) != 0 {
		t.Errorf("rows = %v, want none — nothing changed since the last commit", tbl.Rows)
	}
}

func TestStatusDistinguishesUntrackedModifiedAndStaged(t *testing.T) {
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "tracked.txt", "v1\n", "initial")
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}

	// Untracked: never added.
	writeFile(t, dir, "new.txt", "brand new\n")

	// Modified, unstaged: on disk but not re-added.
	writeFile(t, dir, "tracked.txt", "v2\n")

	// Staged: added but not committed.
	writeFile(t, dir, "staged.txt", "staged content\n")
	if _, err := wt.Add("staged.txt"); err != nil {
		t.Fatal(err)
	}

	tbl := table(t, runStatus, req(t, dir, nil))
	if got := rowFor(t, tbl, "Path", "new.txt"); got[2] != "?" {
		t.Errorf("new.txt worktree status = %q, want untracked (?)", got[2])
	}
	if got := rowFor(t, tbl, "Path", "tracked.txt"); got[2] != "M" {
		t.Errorf("tracked.txt worktree status = %q, want modified (M)", got[2])
	}
	if got := rowFor(t, tbl, "Path", "staged.txt"); got[1] != "A" {
		t.Errorf("staged.txt staged status = %q, want added (A)", got[1])
	}
	if tbl.Total != len(tbl.Rows) {
		t.Errorf("Total = %d, want %d", tbl.Total, len(tbl.Rows))
	}
}

func TestStatusOnANonRepositoryFailsWithAClearError(t *testing.T) {
	dir := t.TempDir()
	_, err := runStatus(context.Background(), req(t, dir, nil))
	if err == nil {
		t.Fatal("expected an error opening a non-repository")
	}
}

// A path whose kind changed is T, as git reports it, where go-git has only
// M: a file that became a symbolic link, a link that became a file, and a
// link a named pipe took the place of, which git counts as a file. A file a
// pipe took the place of is M in git too. Judged by a lstat, and the pipe is
// never opened: open(2) on one with no writer waits for one.
func TestStatusReportsAChangeOfKindAsGitDoes(t *testing.T) {
	dir, repo := testRepo(t)
	for _, name := range []string{"file-to-link", "file-to-pipe", "staged"} {
		writeFile(t, dir, name, name+"\n")
	}
	for _, name := range []string{"link-to-file", "link-to-pipe"} {
		if err := os.Symlink("staged", filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	kinds := []string{"file-to-link", "file-to-pipe", "staged", "link-to-file", "link-to-pipe"}
	for _, name := range kinds {
		if _, err := wt.Add(name); err != nil {
			t.Fatal(err)
		}
	}
	commitFile(t, repo, dir, "keep", "keep\n", "initial")
	for _, name := range kinds {
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("keep", filepath.Join(dir, "file-to-link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("keep", filepath.Join(dir, "staged")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, "link-to-file", "now a file\n")
	for _, name := range []string{"file-to-pipe", "link-to-pipe"} {
		if err := mkfifo(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := wt.Add("staged"); err != nil {
		t.Fatal(err)
	}

	done := make(chan []string, 1)
	go func() {
		var got []string
		for _, r := range table(t, runStatus, req(t, dir, nil)).Rows {
			got = append(got, r[1]+r[2]+" "+r[0])
		}
		done <- got
	}()
	select {
	case got := <-done:
		want := []string{" T file-to-link", " M file-to-pipe", " T link-to-file", " T link-to-pipe", "T  staged"}
		if strings.Join(got, "; ") != strings.Join(want, "; ") {
			t.Errorf("status = %q, want %q, as git status --porcelain reports it", got, want)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the status is waiting on a named pipe")
	}
}

// A merge that stopped on conflicts leaves the paths it could not decide with
// up to three entries in the index, one per side, and git lists them under
// "Unmerged paths" by which sides exist: UU, AA, UD, DU. go-git has no such
// state and reported every one as an edit on both sides, so a repository in
// the middle of a failed merge read as a few modified files.
func TestStatusReportsUnmergedPathsAsGitDoes(t *testing.T) {
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "plain.txt", "v1\n", "initial")
	idx, err := repo.Storer.Index()
	if err != nil {
		t.Fatal(err)
	}
	blob := plumbing.NewHash(strings.Repeat("ab", 20))
	for name, stages := range map[string][]index.Stage{
		"both-modified.txt":   {index.AncestorMode, index.OurMode, index.TheirMode},
		"both-added.txt":      {index.OurMode, index.TheirMode},
		"deleted-by-them.txt": {index.AncestorMode, index.OurMode},
		"deleted-by-us.txt":   {index.AncestorMode, index.TheirMode},
	} {
		writeFile(t, dir, name, "<<<<<<<\n")
		for _, stage := range stages {
			idx.Entries = append(idx.Entries, &index.Entry{Name: name, Hash: blob, Mode: 0o100644, Stage: stage})
		}
	}
	if err := repo.Storer.SetIndex(idx); err != nil {
		t.Fatal(err)
	}

	var got []string
	for _, r := range table(t, runStatus, req(t, dir, nil)).Rows {
		got = append(got, r[1]+r[2]+" "+r[0])
	}
	want := []string{"AA both-added.txt", "UU both-modified.txt", "UD deleted-by-them.txt", "DU deleted-by-us.txt"}
	if strings.Join(got, "; ") != strings.Join(want, "; ") {
		t.Errorf("status = %q, want %q, as git status --porcelain reports it", got, want)
	}

	v, err := runOverview(context.Background(), req(t, dir, nil))
	if err != nil {
		t.Fatal(err)
	}
	if got := kvValue(t, v.(view.KeyValue), "working tree"); got != "warn — 4 unmerged" {
		t.Errorf("working tree = %q, want the four unmerged paths counted once and as what they are", got)
	}
}

// Git takes an escape character in a file name, and a reader shown one would
// see it with the escape taken out, as a name no file has. go-git's tree reader
// refused it until it stopped, so one such file anywhere in HEAD stopped
// git.status and git.diff whole, with "from: invalid path ...: contains control
// character": which side "from" was, and what to do about it, left for the
// reader. A path that would be shown is refused by rta now, named, escaped, and
// with the way out.
func TestAPathWithAControlCharacterIsNamedAndTheWayOutSaid(t *testing.T) {
	dir := editedControlNamedRepo(t)
	for name, run := range map[string]plugin.Handler{"status": runStatus, "diff": runDiff} {
		_, err := run(context.Background(), req(t, dir, nil))
		if err == nil {
			t.Errorf("%s: read a repository its reader refuses", name)
			continue
		}
		verr := view.AsError(err, "test")
		if verr.Code != "git.path.control" || !strings.Contains(verr.Message, `"bad\x1b[31mred.txt"`) ||
			strings.Contains(verr.Message, "from:") || !strings.Contains(verr.Hint, "git mv") {
			t.Errorf("%s: %q (hint %q), want the path named, escaped, and the way out said", name, verr.Message, verr.Hint)
		}
	}
}

// `git mv` renames what git tracks and refuses the rest, and `git ls-files`
// does not list it: for an untracked file the way out is a plain mv.
func TestAnUntrackedPathWithAControlCharacterIsRenamedWithoutGit(t *testing.T) {
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "a.txt", "v1\n", "initial")
	writeFile(t, dir, "new"+string(rune(0x1b))+"[31m.txt", "x\n")
	for name, run := range map[string]plugin.Handler{"status": runStatus, "diff": runDiff} {
		_, err := run(context.Background(), req(t, dir, nil))
		verr := view.AsError(err, "test")
		if verr == nil || verr.Code != "git.path.control" || !strings.Contains(verr.Hint, "`mv` renames it") ||
			strings.Contains(verr.Hint, "git mv") || strings.Contains(verr.Hint, "ls-files") {
			t.Errorf("%s: %+v, want a hint git's own commands are not in the way of", name, verr)
		}
	}
}

// A hint is a promise: what it says is done here, and the status then reads. A
// name is in HEAD until a commit takes it out, so `git mv` alone was followed by
// the same refusal and the same hint, for a path that was no longer there.
func TestAPathWithAControlCharacterReadsOnceItsHintIsFollowed(t *testing.T) {
	const bad = "bad\x1b[31mred.txt"
	rename := func(t *testing.T, dir string) {
		if err := os.Rename(filepath.Join(dir, bad), filepath.Join(dir, "good.txt")); err != nil {
			t.Fatal(err)
		}
	}
	for name, c := range map[string]struct {
		staged func(t *testing.T, dir string)
		hint   string
		follow func(t *testing.T, dir string)
	}{
		"edited": {
			func(*testing.T, string) {}, "`git mv` renames it, and this reads once that is committed",
			func(t *testing.T, dir string) { byGit(t, dir, "mv", bad, "good.txt") },
		},
		"renamed": {
			func(t *testing.T, dir string) { byGit(t, dir, "mv", bad, "good.txt") },
			"`git status` shows the path, and this reads once its deletion is committed",
			func(*testing.T, string) {},
		},
		"taken out of the index and kept": {
			func(t *testing.T, dir string) { byGit(t, dir, "rm", "-q", "--cached", bad) },
			"`mv` renames the file, and this reads once its deletion is committed", rename,
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := editedControlNamedRepo(t)
			c.staged(t, dir)
			_, err := runStatus(context.Background(), req(t, dir, nil))
			if verr := view.AsError(err, "test"); verr == nil || verr.Code != "git.path.control" || !strings.Contains(verr.Hint, c.hint) {
				t.Fatalf("%+v, want a hint that says %q", verr, c.hint)
			}
			c.follow(t, dir)
			byGit(t, dir, "commit", "-qm", "as the hint has it")
			table(t, runStatus, req(t, dir, nil))
		})
	}
}

// No rename changes a commit. The hint for one names the command that shows the
// path, and the way to read what else the commit did.
func TestACommitWithAControlCharacterInAPathIsNotToldToRenameIt(t *testing.T) {
	const bad = "bad\x1b[31mred.txt"
	dir := editedControlNamedRepo(t)
	writeFile(t, dir, "good.txt", "beside it\n")
	byGit(t, dir, "add", ".")
	byGit(t, dir, "commit", "-qm", "two")
	hash := strings.TrimSpace(byGit(t, dir, "rev-parse", "--short=7", "HEAD"))

	_, err := runDiff(context.Background(), req(t, dir, map[string]any{"commit": "HEAD"}))
	verr := view.AsError(err, "test")
	if verr == nil || verr.Code != "git.path.control" || !strings.Contains(verr.Message, strconv.Quote(bad)) {
		t.Fatalf("%+v, want the path refused by its name", verr)
	}
	if strings.Contains(verr.Hint, "mv") || !strings.Contains(verr.Hint, "`git show "+hash+"` shows the path") ||
		!strings.Contains(verr.Hint, "`file`") {
		t.Errorf("the hint is %q, want what can be done of a commit", verr.Hint)
	}
	if shown := byGit(t, dir, "show", hash); !strings.Contains(shown, `"b/bad\033[31mred.txt"`) {
		t.Errorf("git shows the path otherwise than the hint has it:\n%s", shown)
	}
	body := text(t, runDiff, req(t, dir, map[string]any{"commit": "HEAD", "file": filepath.Join(dir, "good.txt")}))
	if !strings.Contains(body, "+beside it") {
		t.Errorf("narrowed to another file, the diff is\n%s", body)
	}
	// Nor where the commit moved it, which go-git reads both names to tell: neither may
	// be read by such a name, and the call was refused narrowed too.
	byGit(t, dir, "mv", bad, "worse"+bad)
	writeFile(t, dir, "worse"+bad, "another\n")
	writeFile(t, dir, "good.txt", "beside that\n")
	byGit(t, dir, "commit", "-qam", "three")
	body = text(t, runDiff, req(t, dir, map[string]any{"commit": "HEAD", "file": filepath.Join(dir, "good.txt")}))
	if !strings.Contains(body, "+beside that") {
		t.Errorf("narrowed to another file, the diff is\n%s", body)
	}
}

// controlNamedDirectory is a repository whose one commit has a file beside a directory
// whose name holds a control character, itself in one called sub, where the file next to
// it is one a directory is sorted after and a file before.
func controlNamedDirectory(t *testing.T, name string) string {
	t.Helper()
	dir := t.TempDir()
	byGit(t, dir, "init", "-q", ".")
	writeFile(t, dir, "sub/"+name+"/a.txt", "one\n")
	writeFile(t, dir, "sub/"+name+".txt", "one\n")
	writeFile(t, dir, "good.txt", "one\n")
	byGit(t, dir, "add", ".")
	byGit(t, dir, "commit", "-qm", "one")
	return dir
}

// go-git looks a directory up by its name to go into it, and answered "directory not
// found" for one of such a name. It is refused as a file of such a name is, and what the
// hint says is done here.
func TestADirectoryNamedWithAControlCharacterReadsOnceItsHintIsFollowed(t *testing.T) {
	const bad = "bad\x1b[31mred"
	dir := controlNamedDirectory(t, bad)
	refused := func(run plugin.Handler, hint string) {
		t.Helper()
		v, err := run(context.Background(), req(t, dir, nil))
		verr := view.AsError(err, "test")
		if verr == nil || verr.Code != "git.path.control" || !strings.Contains(verr.Message, strconv.Quote("sub/"+bad)) || !strings.Contains(verr.Hint, hint) {
			t.Fatalf("%v and %+v, want the directory refused by its name and a hint that says %q", v, verr, hint)
		}
	}
	for _, run := range []plugin.Handler{runStatus, runDiff} {
		refused(run, "`git ls-files` shows the path, `git mv` renames it, and this reads once that is committed")
	}
	byGit(t, dir, "mv", "sub/"+bad, "sub/good")
	for _, run := range []plugin.Handler{runStatus, runDiff} {
		refused(run, "`git status` shows the path, and this reads once its deletion is committed")
	}
	byGit(t, dir, "commit", "-qm", "as the hint has it")
	table(t, runStatus, req(t, dir, nil))
}

// `git mv` renames nothing git does not track, and an untracked directory of such a name was
// refused with that for a way out. It is in nobody's way where git ignores it.
func TestAnUntrackedDirectoryNamedWithAControlCharacterIsRenamedWithoutGit(t *testing.T) {
	const bad = "bad\x1b[31mred"
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "sub/a.txt", "one\n", "initial")
	writeFile(t, dir, "sub/"+bad+"/new.txt", "one\n")
	for name, run := range map[string]plugin.Handler{"status": runStatus, "diff": runDiff} {
		v, err := run(context.Background(), req(t, dir, nil))
		verr := view.AsError(err, "test")
		if verr == nil || verr.Code != "git.path.control" || !strings.Contains(verr.Message, strconv.Quote("sub/"+bad+"/")) ||
			!strings.Contains(verr.Hint, "`git status` shows the path and `mv` renames it, after which this reads") {
			t.Errorf("%s: %v and %+v, want the directory refused by its name, and what renames it", name, v, verr)
		}
	}
	writeFile(t, dir, ".git/info/exclude", "bad*/\n")
	if got := porcelain(table(t, runStatus, req(t, dir, nil))); got != "" {
		t.Errorf("ignored, it is listed:\n%s", got)
	}
	writeFile(t, dir, ".git/info/exclude", "")
	if err := os.Rename(filepath.Join(dir, "sub", bad), filepath.Join(dir, "sub", "good")); err != nil {
		t.Fatal(err)
	}
	if got := porcelain(table(t, runStatus, req(t, dir, nil))); got != "?? sub/good/new.txt\n" {
		t.Errorf("once the hint is followed, the status lists\n%s", got)
	}
}

// A commit is refused for one it changed something in, whether or not it still has it, and
// for no other; and is read narrowed to what else it changed, but not to a file in it.
func TestACommitIsRefusedForADirectoryNamedWithAControlCharacter(t *testing.T) {
	const bad = "bad\x1b[31mred"
	for name, change := range map[string]func(t *testing.T, dir string){
		"with a file edited": func(t *testing.T, dir string) { writeFile(t, dir, "sub/"+bad+"/a.txt", "two\n") },
		"removed":            func(t *testing.T, dir string) { byGit(t, dir, "rm", "-qr", "sub/"+bad) },
		"at the root": func(t *testing.T, dir string) {
			byGit(t, dir, "mv", "sub/"+bad, bad)
			byGit(t, dir, "commit", "-qm", "moved")
			writeFile(t, dir, bad+"/a.txt", "two\n")
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := controlNamedDirectory(t, bad)
			change(t, dir)
			writeFile(t, dir, "good.txt", "two\n")
			writeFile(t, dir, "new.txt", "one\n")
			byGit(t, dir, "add", ".")
			byGit(t, dir, "commit", "-qm", "two")
			hash := strings.TrimSpace(byGit(t, dir, "rev-parse", "--short=7", "HEAD"))
			in, hint := "sub/"+bad, "`git show "+hash+"` shows the path, and `file` narrows this"
			if name == "at the root" {
				in = bad
			}
			for _, file := range []string{"", in, in + "/a.txt"} {
				narrow := map[string]any{"commit": "HEAD"}
				if file != "" {
					narrow["file"] = filepath.Join(dir, file)
				}
				v, err := runDiff(context.Background(), req(t, dir, narrow))
				if verr := view.AsError(err, "test"); verr == nil || verr.Code != "git.path.control" ||
					!strings.Contains(verr.Message, strconv.Quote(in)) || !strings.Contains(verr.Hint, hint) {
					t.Errorf("narrowed to %q: %v and %+v, want the directory refused by its name", file, v, verr)
				}
			}
			body := text(t, runDiff, req(t, dir, map[string]any{"commit": "HEAD", "file": filepath.Join(dir, "good.txt")}))
			if !strings.HasSuffix(body, "\n-one\n+two\n") {
				t.Errorf("narrowed to another file, the diff is\n%s", body)
			}
			writeFile(t, dir, "good.txt", "three\n")
			byGit(t, dir, "commit", "-qm", "three", "good.txt")
			if body := text(t, runDiff, req(t, dir, map[string]any{"commit": "HEAD"})); !strings.HasSuffix(body, "\n-two\n+three\n") {
				t.Errorf("the diff of a commit that changed nothing in it is\n%s", body)
			}
		})
	}
}

// lowerStatusTime holds one status to d.
func lowerStatusTime(t *testing.T, d time.Duration) {
	t.Helper()
	saved := statusTime
	statusTime = d
	t.Cleanup(func() { statusTime = saved })
}

// go-git's status costs what the working tree holds, and nothing bounded it:
// a hundred thousand rewritten files cost one git.status 7 s. Each call that is
// about the working tree's status is refused once its time has run out,
// naming what it had read, rather than answered with the part it had: that
// would read as a cleaner tree than the one there. A commit's diff reads no
// working tree, and is not held to it. The overview is about more than the tree,
// and says the rest (TestATreePastItsTimeLeavesTheRestOfTheOverview).
func TestAStatusPastItsTimeIsRefused(t *testing.T) {
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "a.txt", "v1\n", "initial")
	writeFile(t, dir, "a.txt", "v2\n")
	writeFile(t, dir, "new.txt", "new\n")
	lowerStatusTime(t, -time.Second)
	for name, run := range map[string]func() error{
		"git.status": func() error { _, err := runStatus(context.Background(), req(t, dir, nil)); return err },
		"git.diff":   func() error { _, err := runDiff(context.Background(), req(t, dir, nil)); return err },
	} {
		err := run()
		var verr *view.Error
		if !errors.As(err, &verr) || verr.Code != "git.status.timeout" {
			t.Errorf("%s past its time = %v, want git.status.timeout", name, err)
			continue
		}
		if !strings.Contains(verr.Message, dir) || !strings.Contains(verr.Message, "had listed 0 directories") ||
			!strings.Contains(verr.Hint, "git status") {
			t.Errorf("%s refusal = %+v, want the working tree, what it had read, and git status named", name, verr)
		}
	}
	if body := text(t, runDiff, req(t, dir, map[string]any{"commit": "master"})); !strings.Contains(body, "+v1") {
		t.Errorf("a commit's diff was held to the status's time:\n%s", body)
	}
}

// A tree too slow to read took the whole overview with it: which branch it is,
// what that tracks, what is half done and what is stashed, none of which costs
// what the tree does, and all of which a person with a tree that size looks for.
// The line of the tree says it could not be read, with no count on it that would
// read as a cleaner tree than the one there, and the verdict warns.
func TestATreePastItsTimeLeavesTheRestOfTheOverview(t *testing.T) {
	dir, _ := drifted(t)
	writeFile(t, dir, "a.txt", "v2\n")
	stashed(t, dir, time.Hour)
	lowerStatusTime(t, -time.Second)
	for _, r := range []plugin.Request{req(t, dir, nil), withBounds(t, dir, dir, nil), req(t, dir, nil).WithSurface(plugin.SurfaceTUI)} {
		v, err := runOverview(context.Background(), r)
		if err != nil {
			t.Fatalf("%v: %v", r.Surface(), err)
		}
		pairs, tree, reason := v.(view.KeyValue).Pairs, "working tree", " — "
		if r.Surface() == plugin.SurfaceTUI {
			tree, reason = "tree", ""
		}
		got := valueIn(t, pairs, tree)
		if !strings.HasPrefix(got, "could not be read"+reason) || view.GradeOf(got) != view.GradeWarn {
			t.Errorf("%v: %s = %q", r.Surface(), tree, got)
		}
		if reason == "" && got != "could not be read" {
			t.Errorf("%v: %s = %q, want the reason left to the page", r.Surface(), tree, got)
		}
		if got := pairs[0].Value; got != "warn — "+tree+" could not be read" {
			t.Errorf("%v: status = %q", r.Surface(), got)
		}
		for _, key := range []string{"branch", "tracking", "stash"} {
			valueIn(t, pairs, key)
		}
		if said := fmt.Sprint(pairs); strings.Contains(said, "modified") || strings.Contains(said, "clean") {
			t.Errorf("%v: the overview counts a tree it did not read: %s", r.Surface(), said)
		}
		if r.Surface() == plugin.SurfaceMCP && strings.Contains(fmt.Sprint(v), dir) {
			t.Errorf("over MCP the answer says where the repository is: %v", v)
		}
	}

	v, err := runOverview(context.Background(), req(t, dir, map[string]any{"detail": true}))
	if err != nil {
		t.Fatal(err)
	}
	page := v.(view.Sections)
	ids := make([]string, len(page.Items))
	for i, s := range page.Items {
		ids[i] = s.ID
	}
	if want := []string{"summary", "log", "branches", "remotes"}; !slices.Equal(ids, want) {
		t.Errorf("sections = %v, want %v", ids, want)
	}
	if len(page.Warnings) != 1 || page.Warnings[0].Code != "git.status.timeout" {
		t.Errorf("warnings = %+v, want the refusal of the section that is not there", page.Warnings)
	}
}

// What a merge left is trouble that was read, and says more than what was not.
func TestAnOperationOutranksATreeThatCouldNotBeRead(t *testing.T) {
	dir, _ := midway(t, false, map[string]string{"MERGE_HEAD": "x\n"})
	lowerStatusTime(t, -time.Second)
	if got := overviewValue(t, dir, "status"); got != "warn — merge in progress" {
		t.Errorf("status = %q", got)
	}
}

// A caller that has stopped waiting is answered nothing, where a tree that is slow
// is one line of an answer.
func TestAnOverviewTheCallerCancelledAnswersNothing(t *testing.T) {
	dir, _ := drifted(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Plugin().Capability("git.overview").Run(ctx, req(t, dir, nil)); errCode(err) != "git.overview.cancelled" {
		t.Errorf("a cancelled overview = %v, want git.overview.cancelled", err)
	}
}

// A caller that has stopped waiting gets no status either.
func TestAStatusTheCallerCancelledAnswersNothing(t *testing.T) {
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "a.txt", "v1\n", "initial")
	writeFile(t, dir, "a.txt", "v2\n")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Plugin().Capability("git.status").Run(ctx, req(t, dir, nil)); errCode(err) != "git.status.cancelled" {
		t.Errorf("a cancelled status = %v, want git.status.cancelled", err)
	}
}

// Once the time has run out, nothing of the working tree is read: each
// listing, open, stat and link go-git asks for fails, which ends its walk.
func TestTheStatusFilesReadNothingPastTheTime(t *testing.T) {
	dir, _ := testRepo(t)
	writeFile(t, dir, "a.txt", "a\n")
	budget := &statusBudget{ctx: context.Background(), deadline: time.Now().Add(-time.Second)}
	fs := statusFiles{Filesystem: osfs.New(dir), budget: budget}
	_, openErr := fs.Open("a.txt")
	_, dirErr := fs.ReadDir("")
	_, lstatErr := fs.Lstat("a.txt")
	_, statErr := fs.Stat("a.txt")
	_, linkErr := fs.Readlink("a.txt")
	for op, err := range map[string]error{
		"open": openErr, "readdir": dirErr, "lstat": lstatErr, "stat": statErr, "readlink": linkErr,
	} {
		if !errors.Is(err, errStatusTime) {
			t.Errorf("%s past the time = %v, want it refused", op, err)
		}
	}
}

// A file opened before the time ran out is read no further once it has: go-git
// hashes a file whose timestamp moved whole, and one sparse file of 8 GiB
// held a status for 8.5 s with no listing or open between.
func TestAFileTheStatusOpenedIsReadNoFurtherPastTheTime(t *testing.T) {
	dir, _ := testRepo(t)
	writeFile(t, dir, "a.txt", strings.Repeat("a", 64<<10))
	budget := &statusBudget{ctx: context.Background(), deadline: time.Now().Add(time.Hour)}
	f, err := statusFiles{Filesystem: osfs.New(dir), budget: budget}.Open("a.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	buf := make([]byte, 32<<10)
	if n, err := f.Read(buf); err != nil || n == 0 {
		t.Fatalf("read within the time = %d, %v", n, err)
	}
	budget.deadline = time.Now().Add(-time.Second)
	if _, err := f.Read(buf); !errors.Is(err, errStatusTime) {
		t.Errorf("read past the time = %v, want it refused", err)
	}
	if verr := budget.refusal(dir); verr == nil || verr.Code != "git.status.timeout" {
		t.Errorf("refusal = %+v, want git.status.timeout", verr)
	}
}

// The working tree's own .gitignore, which go-git's comparison was handed `*`
// for, is hashed again from the disk to put that right, and that read is held
// to the time too: a tracked .gitignore of 4 GB, touched, held a status 2 s
// past it. Past the time it is left modified, and the status refused.
func TestTheRootIgnoreFileIsHashedNoFurtherPastTheTime(t *testing.T) {
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, ".gitignore", "*.log\n", "initial")
	idx, err := repo.Storer.Index()
	if err != nil {
		t.Fatal(err)
	}
	modified := func() git.Status {
		status := git.Status{}
		status.File(".gitignore").Staging, status.File(".gitignore").Worktree = git.Unmodified, git.Modified
		return status
	}
	status := modified()
	budget := &statusBudget{ctx: context.Background(), deadline: time.Now().Add(time.Hour)}
	if restoreHanded(osfs.New(dir), idx, status, budget); len(status) != 0 {
		t.Errorf("within the time, status = %v, want the .gitignore git records put right", status)
	}
	status = modified()
	budget.deadline = time.Now().Add(-time.Second)
	if restoreHanded(osfs.New(dir), idx, status, budget); status.File(".gitignore").Worktree != git.Modified {
		t.Errorf("past the time, status = %v, want the .gitignore left as the comparison saw it", status)
	}
	if verr := budget.refusal(dir); verr == nil || verr.Code != "git.status.timeout" {
		t.Errorf("refusal = %+v, want git.status.timeout", verr)
	}
}

// The matching of untracked files against ignore patterns costs the files
// times the patterns, and ten thousand of each cost 30 s within the bounds:
// it stops where the time runs out, and the refusal says how far it got.
func TestTheIgnoreMatchingStopsAtTheTime(t *testing.T) {
	dir, _ := testRepo(t)
	writeFile(t, dir, ".gitignore", strings.Repeat("*a*a*a*a*a*a*a*b\n", 1000))
	status := git.Status{}
	for _, name := range []string{"x1", "x2", "x3"} {
		status.File(name).Worktree = git.Untracked
	}
	budget := &statusBudget{ctx: context.Background(), deadline: time.Now().Add(time.Hour)}
	read := newIgnoresRead(nil, false, osfs.New(dir), budget)
	read.dir("")
	budget.deadline = time.Now().Add(-time.Second)
	read.dropIgnored(status)
	if len(status) != 3 {
		t.Errorf("status = %v, want every path left as it was", status)
	}
	verr := budget.refusal(dir)
	if verr == nil || verr.Code != "git.status.timeout" ||
		!strings.Contains(verr.Message, "matched 0 of its 3 untracked files against the ignore patterns") {
		t.Errorf("refusal = %+v, want how far the matching got", verr)
	}
	if lastMatch([]ignoreFile{read.files[".gitignore"]}, "aaaaaaaab", "aaaaaaaab", false, false, budget) != nil {
		t.Error("a pattern matched once the time had run out")
	}
}
