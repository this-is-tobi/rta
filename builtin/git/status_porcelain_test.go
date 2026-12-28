package git

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/format/index"
)

// emptyBlob is the object `git add -N` records for a path it has not read yet.
var emptyBlob = plumbing.NewHash("e69de29bb2d1d6434b8b29ae775ad8c2e48c5391")

// `git add -N` records that a path will be added without adding its content,
// and `git status` shows it as " A": new, and not staged. go-git read the
// empty blob the index holds as the staged content of the file and the disk
// as a change to it, so the row said "AM", which says the whole file is part
// of the next commit.
func TestStatusShowsAnIntentToAddAsGitDoes(t *testing.T) {
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "a.txt", "one\n", "initial")
	writeFile(t, dir, "later.txt", "not staged yet\n")

	idx, err := repo.Storer.Index()
	if err != nil {
		t.Fatal(err)
	}
	idx.Version = 3
	idx.Entries = append(idx.Entries, &index.Entry{
		Name: "later.txt", Hash: emptyBlob, Mode: filemode.Regular, IntentToAdd: true,
	})
	sort.Slice(idx.Entries, func(i, j int) bool { return idx.Entries[i].Name < idx.Entries[j].Name })
	if err := repo.Storer.SetIndex(idx); err != nil {
		t.Fatal(err)
	}

	tbl := table(t, runStatus, req(t, dir, nil))
	if row := rowFor(t, tbl, "Path", "later.txt"); row[1] != " " || row[2] != "A" {
		t.Errorf("later.txt = %q %q, want staged blank and worktree A, as git prints \" A\"", row[1], row[2])
	}
}

// stageMove is `git mv from to` with the content edited by edit (nothing for a
// plain move): the new name added, the old one removed, both staged.
func stageMove(t *testing.T, dir string, repo *git.Repository, from, to, content string) {
	t.Helper()
	writeFile(t, dir, to, content)
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wt.Add(to); err != nil {
		t.Fatal(err)
	}
	if _, err := wt.Remove(from); err != nil {
		t.Fatal(err)
	}
}

// A `git mv` is one row in `git status`, "R old -> new". go-git has no rename
// detection, so it was a D and an unrelated A, which reads as a file lost and
// another gained. Only an identical blob is paired; the working-tree half of
// the new name stays its own, and a move that also edits the file is still the
// two rows it was, since pairing it takes a similarity score this table would
// have to defend.
func TestStatusPairsAStagedMoveIntoOneRename(t *testing.T) {
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "old.txt", "same content\n", "initial")
	commitFile(t, repo, dir, "keep.txt", "untouched\n", "second")
	stageMove(t, dir, repo, "old.txt", "sub/new.txt", "same content\n")
	writeFile(t, dir, "sub/new.txt", "same content\nand more\n")

	tbl := table(t, runStatus, req(t, dir, nil))
	if len(tbl.Rows) != 1 {
		t.Fatalf("rows = %v, want the one rename row", tbl.Rows)
	}
	if row := tbl.Rows[0]; row[0] != "old.txt -> sub/new.txt" || row[1] != "R" || row[2] != "M" {
		t.Errorf("row = %q, want `old.txt -> sub/new.txt` R M, as git prints it", row)
	}
	if tbl.Total != 1 {
		t.Errorf("total = %d, want 1", tbl.Total)
	}
}

func TestStatusKeepsAMoveWithEditsAsADeleteAndAnAdd(t *testing.T) {
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "old.txt", "some content\n", "initial")
	stageMove(t, dir, repo, "old.txt", "new.txt", "some other content\n")

	tbl := table(t, runStatus, req(t, dir, nil))
	if got := rowFor(t, tbl, "Path", "old.txt"); got[1] != "D" {
		t.Errorf("old.txt = %q, want D", got)
	}
	if got := rowFor(t, tbl, "Path", "new.txt"); got[1] != "A" {
		t.Errorf("new.txt = %q, want A", got)
	}
}

// Two files of one content, both moved: each pairs once, the one with the
// same file name first, as git prefers it.
func TestStatusPairsEachMovedCopyOnce(t *testing.T) {
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "a/x.txt", "twin\n", "first")
	commitFile(t, repo, dir, "b/y.txt", "twin\n", "second")
	stageMove(t, dir, repo, "a/x.txt", "c/y.txt", "twin\n")
	stageMove(t, dir, repo, "b/y.txt", "d/x.txt", "twin\n")

	tbl := table(t, runStatus, req(t, dir, nil))
	got := map[string]bool{}
	for _, row := range tbl.Rows {
		got[row[0]+"|"+row[1]] = true
	}
	for _, want := range []string{"b/y.txt -> c/y.txt|R", "a/x.txt -> d/x.txt|R"} {
		if !got[want] {
			t.Errorf("rows = %v, want %q", tbl.Rows, want)
		}
	}
}

// repoWithFilesTakenOut is a repository whose files were taken out of the index
// with `git rm --cached` and are still on disk, but for one of each other way a
// staged deletion comes about.
func repoWithFilesTakenOut(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	byGit(t, dir, "init", "-q", ".")
	for name, content := range map[string]string{
		"kept.txt": "kept\n", "edited.txt": "edited\n", "sub/deep/kept.txt": "deep\n", "out.log": "logged\n",
		"gone.txt": "gone\n", "moved.txt": "moved, and copied first\n", "file": "now a directory\n",
		"directory/file": "now a file\n", "stays.txt": "stays\n",
	} {
		writeFile(t, dir, name, content)
	}
	byGit(t, dir, "add", ".")
	byGit(t, dir, "commit", "-qm", "one")
	byGit(t, dir, "rm", "-rq", "--cached", ".")
	byGit(t, dir, "add", "stays.txt")
	writeFile(t, dir, "edited.txt", "edited\nsince\n")
	writeFile(t, dir, "out.log", "logged\nfor nobody to see\n")
	writeFile(t, dir, ".git/info/exclude", "*.log\n")
	writeFile(t, dir, "copied.txt", "moved, and copied first\n")
	byGit(t, dir, "add", "copied.txt")
	for _, name := range []string{"gone.txt", "file", "directory"} {
		if err := os.RemoveAll(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, dir, "file/inside", "new\n")
	writeFile(t, dir, "directory", "new\n")
	return dir
}

// `git rm --cached` with the file kept is a deletion the next commit makes and
// a file git no longer tracks, and git prints both: "D " and "??". go-git
// writes the second over the first, so a commit about to remove a file was
// listed as nothing but an untracked one, and as nothing at all where an ignore
// file covers it, which is why most files are taken out.
func TestAFileTakenOutOfTheIndexAndKeptIsDeletedAndUntracked(t *testing.T) {
	dir := repoWithFilesTakenOut(t)
	listedAsGit(t, dir)

	staged, untracked := 0, 0
	for _, line := range strings.Split(strings.TrimSpace(changedByGit(t, dir)), "\n") {
		if strings.HasPrefix(line, "??") {
			untracked++
		} else {
			staged++
		}
	}
	numbers := numbersOf(t, req(t, dir, nil))
	if got := numbers["staged"]; got != float64(staged) {
		t.Errorf("the overview counts %v staged, git lists %d", got, staged)
	}
	if got := numbers["untracked"]; got != float64(untracked) {
		t.Errorf("the overview counts %v untracked, git lists %d", got, untracked)
	}
}

// And the diff is what git's is, each file whole as it is deleted, and then the
// untracked file on disk, as the diff shows every untracked file. One git
// ignores is not shown for having been tracked once.
func TestTheDiffOfAFileTakenOutOfTheIndexIsItsDeletionAndTheFile(t *testing.T) {
	dir := repoWithFilesTakenOut(t)
	body := text(t, runDiff, req(t, dir, nil))
	if strings.Contains(body, "for nobody to see") {
		t.Errorf("the diff shows a file git ignores:\n%s", body)
	}
	var tracked, whole []string
	untracked := map[string]bool{"directory": true, "edited.txt": true, "file/inside": true, "kept.txt": true,
		"moved.txt": true, "sub/deep/kept.txt": true}
	for _, line := range strings.SplitAfter(numbered(body), "\n") {
		if fields := strings.Split(strings.TrimSpace(line), "\t"); len(fields) == 3 && fields[1] == "0" && untracked[fields[2]] {
			whole = append(whole, line)
			continue
		}
		tracked = append(tracked, line)
	}
	if got, want := strings.Join(tracked, ""), byGit(t, dir, "diff", "--no-renames", "--numstat", "HEAD"); got != want {
		t.Errorf("the diff changes\n%swhere git's changes\n%s", got, want)
	}
	if got, want := strings.Join(whole, ""), "1\t0\tdirectory\n2\t0\tedited.txt\n1\t0\tfile/inside\n1\t0\tkept.txt\n"+
		"1\t0\tmoved.txt\n1\t0\tsub/deep/kept.txt\n"; got != want {
		t.Errorf("the diff shows the untracked files as\n%swant\n%s", got, want)
	}
	if strings.Contains(body, "not diffed") {
		t.Errorf("the diff leaves a file out:\n%s", body)
	}
}

// What is refused for either change of such a file is said of the file once.
func TestAFileTakenOutOfTheIndexIsLeftOutOfTheDiffOnce(t *testing.T) {
	dir := repoWithFilesTakenOut(t)
	saved := maxDiffBytes
	maxDiffBytes = 1
	t.Cleanup(func() { maxDiffBytes = saved })
	if got := strings.Count(text(t, runDiff, req(t, dir, map[string]any{"file": filepath.Join(dir, "kept.txt")})), "kept.txt changed"); got != 1 {
		t.Errorf("a file too large to diff is named %d times, want once", got)
	}

	dir = t.TempDir()
	byGit(t, dir, "init", "-q", ".")
	stateAt(t, filepath.Join(dir, "state"), "kv.identity")
	byGit(t, dir, "add", ".")
	byGit(t, dir, "commit", "-qm", "one")
	byGit(t, dir, "rm", "-rq", "--cached", ".")
	body := text(t, runDiff, withBounds(t, dir, dir, nil))
	if got := strings.Count(body, "the path gate refuses it"); got != 1 || strings.Contains(body, stateSecret) {
		t.Errorf("the diff is\n%s\nwant the file the gate refuses named once and not shown", body)
	}
}

// A link's deletion shows the text HEAD has of it, so where the link on disk
// leads is not asked of the gate, as it is not for the link itself.
func TestALinkTakenOutOfTheIndexIsDeletedWhereverItLeads(t *testing.T) {
	dir := t.TempDir()
	away := t.TempDir()
	byGit(t, dir, "init", "-q", ".")
	if err := os.Symlink(away, filepath.Join(dir, "away")); err != nil {
		t.Fatal(err)
	}
	byGit(t, dir, "add", ".")
	byGit(t, dir, "commit", "-qm", "one")
	byGit(t, dir, "rm", "-q", "--cached", "away")
	writeFile(t, dir, ".git/info/exclude", "away\n")
	body := text(t, runDiff, withBounds(t, dir, dir, nil))
	if !strings.Contains(body, "deleted file mode 120000") || strings.Contains(body, "not diffed") {
		t.Errorf("the diff is\n%s\nwant the link deleted", body)
	}
}

// The execute bit is no change where core.fileMode is off, which git writes in
// a repository on a filesystem that keeps none, and where every file then had
// one: git.status listed the whole tree as modified, and git nothing of it.
func TestTheExecuteBitIsAsGitTrustsIt(t *testing.T) {
	for name, config := range map[string][]string{
		"off": {"core.fileMode=false"}, "off and on": {"core.fileMode=false", "core.fileMode=true"}, "not said": nil,
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			byGit(t, dir, "init", "-q", ".")
			byGit(t, dir, "config", "--unset", "core.fileMode")
			for _, f := range []string{"gained.sh", "sub/gained.sh", "lost.sh", "edited.sh", "crlf.txt", ".gitignore"} {
				writeFile(t, dir, f, "one\ntwo\n")
			}
			chmod := func(mode os.FileMode, files ...string) {
				for _, f := range files {
					if err := os.Chmod(filepath.Join(dir, f), mode); err != nil {
						t.Fatal(err)
					}
				}
			}
			chmod(0o755, "lost.sh")
			byGit(t, dir, "add", ".")
			byGit(t, dir, "commit", "-qm", "one")
			for _, c := range config {
				key, value, _ := strings.Cut(c, "=")
				byGit(t, dir, "config", "--add", key, value)
			}
			writeFile(t, dir, "edited.sh", "one\ntwo\nthree\n")
			writeFile(t, dir, "crlf.txt", "one\r\ntwo\r\n")
			writeFile(t, dir, ".git/info/attributes", "crlf.txt text\n")
			forgotten(t, dir, "crlf.txt")
			chmod(0o755, "gained.sh", "sub/gained.sh", "edited.sh", "crlf.txt", ".gitignore")
			chmod(0o644, "lost.sh")
			// The one file go-git is not shown as it is (restoreRootIgnore).
			touch(t, dir, ".gitignore")
			asGit(t, dir)
		})
	}
}

// A mode staged by hand, which is how one is changed where core.fileMode is off,
// is a change beside an edit of the file as it is alone. The diff kept the mode
// HEAD has there, so the lines of a script were shown and not that it had been
// made executable. What the index holds is asked for a file alone: one on disk
// where it holds a link has no bit staged, and one it does not hold has none.
func TestTheModeAFileIsStagedWithIsShownWhereTheDiskIsNotTrusted(t *testing.T) {
	const before, after = "one\ntwo\n", "one\ntwo\nthree\n"
	for _, trust := range []string{"false", "true"} {
		t.Run("core.fileMode="+trust, func(t *testing.T) {
			dir := t.TempDir()
			byGit(t, dir, "init", "-q", ".")
			byGit(t, dir, "config", "core.fileMode", trust)
			tracked := []string{"gained.sh", "lost.sh", "kept.sh", "linked.sh", "out.sh"}
			for _, f := range tracked {
				writeFile(t, dir, f, before)
			}
			byGit(t, dir, "add", ".")
			byGit(t, dir, "update-index", "--chmod=+x", "lost.sh", "kept.sh", "linked.sh", "out.sh")
			byGit(t, dir, "commit", "-qm", "one")

			writeFile(t, dir, "added.sh", before)
			byGit(t, dir, "add", "added.sh")
			byGit(t, dir, "update-index", "--chmod=+x", "gained.sh", "added.sh")
			byGit(t, dir, "update-index", "--chmod=-x", "lost.sh")
			blob := strings.TrimSpace(byGit(t, dir, "rev-parse", "HEAD:linked.sh"))
			byGit(t, dir, "update-index", "--cacheinfo", "120000,"+blob+",linked.sh")
			byGit(t, dir, "rm", "-q", "--cached", "out.sh")
			for _, f := range append(tracked, "added.sh") {
				writeFile(t, dir, f, after)
			}
			if err := os.Chmod(filepath.Join(dir, "kept.sh"), 0o755); err != nil {
				t.Fatal(err)
			}

			got := unhashed(text(t, runDiff, req(t, dir, nil)))
			// The one file git's diff leaves out, being untracked, and it is
			// added with the mode git would give it.
			untracked := "diff --git a/out.sh b/out.sh\nnew file mode 100644\nindex\n--- /dev/null\n+++ b/out.sh\n" +
				"@@ -0,0 +1,3 @@\n+one\n+two\n+three\n"
			if !strings.Contains(got, untracked) {
				t.Errorf("the diff does not add out.sh as a file with no bit:\n%s", got)
			}
			got = strings.Replace(got, untracked, "", 1)
			if want := unhashed(byGit(t, dir, "diff", "--no-renames", "HEAD")); got != want {
				t.Errorf("the diff is\n%swhere git's is\n%s", got, want)
			}
		})
	}
}

// unhashed is patch without the names of the blobs it is between, git giving one
// to a file on disk where rta has none to give.
func unhashed(patch string) string {
	return regexp.MustCompile(`(?m)^index [0-9a-f]+\.\.[0-9a-f]+`).ReplaceAllString(patch, "index")
}
