package git

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// A file added with the content of two that were deleted, under a name like neither or
// with another mode, was in the commit's diff under no name at all: go-git's rename
// detection took it for renamed and paired it with nothing. Nothing said so.
func TestACommitsDiffShowsAFileWithTheContentOfTwoDeletedOnes(t *testing.T) {
	for name, c := range map[string]struct {
		added, mode string
	}{
		"under a name like neither": {"zzz", "100644"},
		"with another mode":         {"new/one.sh", "100755"},
		"as a link":                 {"zzz", "120000"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			byGit(t, dir, "init", "-q", ".")
			writeFile(t, dir, "a/one.sh", "same")
			writeFile(t, dir, "b/two.sh", "same")
			writeFile(t, dir, "kept", "same")
			byGit(t, dir, "add", ".")
			byGit(t, dir, "commit", "-qm", "one")
			blob := strings.TrimSpace(byGit(t, dir, "rev-parse", ":kept"))
			byGit(t, dir, "rm", "-q", "a/one.sh", "b/two.sh")
			byGit(t, dir, "update-index", "--add", "--cacheinfo", c.mode+","+blob+","+c.added)
			byGit(t, dir, "commit", "-qm", "two")
			files := func(patch string) string {
				each := strings.Split(unhashed(patch), "diff --git ")
				slices.Sort(each)
				return strings.Join(each, "")
			}
			got := files(text(t, runDiff, req(t, dir, map[string]any{"commit": "HEAD"})))
			want := files(strings.ReplaceAll(byGit(t, dir, "show", "--format=", "-M", "HEAD"), "similarity index 100%\n", ""))
			if got != want {
				t.Errorf("the diff is\n%swhere git's is\n%s", got, want)
			}
		})
	}
}

// What a commit did to each file, over trees made at random of a few contents held many
// times, empty ones among them: each path git names is named, and as git names it. No two
// contents are alike, so what is renamed is renamed whole.
func TestACommitsFilesAreRenamedAsGitRenamesThem(t *testing.T) {
	seed := rand.Uint64()
	rnd := rand.New(rand.NewPCG(seed, 0)) //nolint:gosec // trees for a test
	contents := []string{"", "one", strings.Repeat("a line of the second\n", 9), strings.Repeat("0123456789", 20)}
	var stream strings.Builder
	commit := func(at int, names ...string) {
		fmt.Fprintf(&stream, "commit refs/heads/random\ncommitter t <t@example.com> %d +0000\ndata 0\n\ndeleteall\n", 1700000000+at)
		for _, name := range names {
			fmt.Fprintf(&stream, "M 100644 inline %s\ndata 4\nsame\n", name)
		}
	}
	// What chance seldom makes: the ones left after one is taken by its name keep their
	// order, and a name is looked for among the first hundred alone.
	hundred := make([]string, 101)
	for i := range hundred {
		hundred[i] = fmt.Sprintf("many/%03d", i)
	}
	commit(0, "a/p", "b/q", "c/r")
	commit(1, "n/r", "z")
	commit(2, hundred...)
	commit(3, "other/100")
	const commits = 300
	for i := range commits {
		commit(4 + i)
		for range rnd.IntN(14) {
			dir := []string{"", "", "a/", "b/", "a/b/", "x/"}[rnd.IntN(6)]
			base := []string{"x", "y", "a", "one.go", "two.go", "one.md"}[rnd.IntN(6)]
			mode := []string{"100644", "100644", "100644", "100755", "120000"}[rnd.IntN(5)]
			content := contents[rnd.IntN(len(contents))]
			if mode == "120000" && content == "" {
				continue // no link leads nowhere at all
			}
			fmt.Fprintf(&stream, "M %s inline %s%s\ndata %d\n%s\n", mode, dir, base, len(content), content)
		}
	}
	dir := t.TempDir()
	byGit(t, dir, "init", "-q", ".")
	load := exec.Command("git", "-C", dir, "fast-import", "--quiet")
	load.Stdin = strings.NewReader(stream.String())
	if out, err := load.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	repo, done, verr := openRepo(context.Background(), req(t, dir, nil))
	if verr != nil {
		t.Fatal(verr)
	}
	defer done()
	for _, said := range strings.Split(byGit(t, dir, "log", "--format=commit %H", "--name-status", "-M", "random"), "commit ")[1:] {
		hash, rows, _ := strings.Cut(said, "\n")
		want := strings.Fields(strings.ReplaceAll(strings.TrimSpace(rows), "\t", ":"))
		commit, err := object.GetCommit(repo.Storer, plumbing.NewHash(hash))
		if err != nil {
			t.Fatal(err)
		}
		tree, err := commit.Tree()
		if err != nil {
			t.Fatal(err)
		}
		var from *object.Tree
		if parent, err := commit.Parent(0); err == nil {
			if from, err = parent.Tree(); err != nil {
				t.Fatal(err)
			}
		}
		changes, err := object.DiffTreeWithOptions(t.Context(), from, tree, nil)
		if err != nil {
			t.Fatal(err)
		}
		found, byHash := detectRenames(changes)
		var got []string
		for _, c := range found {
			was, is := c.From, c.To
			switch {
			case was.Name == "":
				got = append(got, "A:"+is.Name)
			case is.Name == "":
				got = append(got, "D:"+was.Name)
			case was.Name != is.Name:
				got = append(got, "R100:"+was.Name+":"+is.Name)
			case kindOf(was.TreeEntry.Mode) != kindOf(is.TreeEntry.Mode):
				got = append(got, "T:"+is.Name)
			default:
				got = append(got, "M:"+is.Name)
			}
		}
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) || byHash != "" {
			t.Fatalf("seed %d, commit %s, %q: it is\n%s\nwhere git says\n%s", seed, hash, byHash,
				strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
}

// The same missed rename was a line blamed on the commit that moved the file.
func TestABlameFollowsAFileWithTheContentOfTwoDeletedOnes(t *testing.T) {
	dir := t.TempDir()
	byGit(t, dir, "init", "-q", ".")
	writeFile(t, dir, "a/one.txt", "one\ntwo\n")
	writeFile(t, dir, "b/two.txt", "one\ntwo\n")
	byGit(t, dir, "add", ".")
	byGit(t, dir, "commit", "-qm", "one")
	byGit(t, dir, "rm", "-qr", "a", "b")
	writeFile(t, dir, "zzz", "one\ntwo\n")
	byGit(t, dir, "add", ".")
	byGit(t, dir, "commit", "-qm", "two")
	want := strings.TrimSpace(byGit(t, dir, "rev-parse", "HEAD~1"))
	// Whole, since what --abbrev=6 gives is six digits to one git and seven to another.
	if theirs := byGit(t, dir, "blame", "--root", "-l", "-s", "zzz"); strings.Count(theirs, want) != 2 {
		t.Fatalf("git blames the lines otherwise:\n%s", theirs)
	}
	if got := hashesOf(table(t, runBlame, req(t, dir, map[string]any{"file": dir + "/zzz"}))); !slices.Equal(got, []string{want[:7], want[:7]}) {
		t.Errorf("the lines are blamed on %v, want %s", got, want)
	}
}

// go-git compares regular files alone for similar content, and a script that was moved and
// edited was one deleted and another added, each of its lines blamed on the commit that
// moved it.
func TestAFileThatIsRunIsFollowedWhereItIsMovedAndEdited(t *testing.T) {
	lines := strings.Repeat("a line\n", 9)
	for name, modes := range map[string][2]string{
		"run before and after": {"+x", "+x"},
		"run before alone":     {"+x", "-x"},
		"run after alone":      {"-x", "+x"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			byGit(t, dir, "init", "-q", ".")
			writeFile(t, dir, "one.sh", lines)
			byGit(t, dir, "add", ".")
			byGit(t, dir, "update-index", "--chmod="+modes[0], "one.sh")
			byGit(t, dir, "commit", "-qm", "one")
			byGit(t, dir, "rm", "-q", "--cached", "one.sh")
			writeFile(t, dir, "two.sh", lines+"more\n")
			byGit(t, dir, "add", "two.sh")
			byGit(t, dir, "update-index", "--chmod="+modes[1], "two.sh")
			byGit(t, dir, "commit", "-qm", "two")

			var theirs strings.Builder
			for line := range strings.Lines(byGit(t, dir, "show", "--format=", "-M", "HEAD")) {
				if !strings.HasPrefix(line, "similarity index ") {
					theirs.WriteString(line)
				}
			}
			if got, want := unhashed(text(t, runDiff, req(t, dir, map[string]any{"commit": "HEAD"}))), unhashed(theirs.String()); got != want {
				t.Errorf("the diff is\n%swhere git's is\n%s", got, want)
			}
			var want []string
			for line := range strings.Lines(byGit(t, dir, "blame", "--root", "-s", "-l", "HEAD", "--", "two.sh")) {
				want = append(want, line[:7])
			}
			if got := hashesOf(table(t, runBlame, req(t, dir, map[string]any{"file": dir + "/two.sh"}))); !slices.Equal(got, want) {
				t.Errorf("the lines are blamed on\n%v, and by git on\n%v", got, want)
			}
		})
	}
}

// go-git goes into no directory whose name holds a control character, and a blame that
// looked for a rename beside one failed with "directory not found". No path is in its
// answer, so it goes on there, as git does, out of such a directory and into one.
func TestABlameGoesOnBesideANameThatHoldsAControlCharacter(t *testing.T) {
	const bad = "bad\x1b[31mred"
	lines := strings.Repeat("a line\n", 9)
	for name, c := range map[string]struct {
		was, is string // the file blamed, before and after the commit that moves it
		moved   string // and what it holds after
		and     func(t *testing.T, dir string)
	}{
		"which moved": {was: "one.txt", is: "two.txt", moved: lines, and: func(t *testing.T, dir string) { byGit(t, dir, "mv", "sub", "other") }},
		"which was removed, the file edited": {was: "one.txt", is: "two.txt", moved: lines + "more\n", and: func(t *testing.T, dir string) {
			byGit(t, dir, "rm", "-qr", "sub")
		}},
		"which is a file's, the file edited": {was: "one.txt", is: "two.txt", moved: lines + "more\n", and: func(t *testing.T, dir string) {
			byGit(t, dir, "rm", "-qr", bad+".txt")
		}},
		"which it was in":             {was: "sub/" + bad + "/one.txt", is: "two.txt", moved: lines},
		"which it was in, and edited": {was: "sub/" + bad + "/one.txt", is: "two.txt", moved: lines + "more\n"},
		"which it is in":              {was: "one.txt", is: "sub/" + bad + "/two.txt", moved: lines + "more\n"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			byGit(t, dir, "init", "-q", ".")
			writeFile(t, dir, c.was, lines)
			writeFile(t, dir, "sub/"+bad+"/a.txt", "unlike\n")
			writeFile(t, dir, bad+".txt", "unlike that\n")
			byGit(t, dir, "add", ".")
			byGit(t, dir, "commit", "-qm", "one")
			byGit(t, dir, "mv", c.was, c.is)
			writeFile(t, dir, c.is, c.moved)
			if c.and != nil {
				c.and(t, dir)
			}
			byGit(t, dir, "add", ".")
			byGit(t, dir, "commit", "-qm", "two")
			var want []string
			for line := range strings.Lines(byGit(t, dir, "blame", "--root", "-s", "-l", c.is)) {
				want = append(want, line[:7])
			}
			if want[0] == strings.TrimSpace(byGit(t, dir, "rev-parse", "--short=7", "HEAD")) {
				t.Fatalf("git finds no rename: %v", want)
			}
			if got := hashesOf(table(t, runBlame, req(t, dir, map[string]any{"file": dir + "/" + c.is}))); !slices.Equal(got, want) {
				t.Errorf("the lines are blamed on\n%v, and by git on\n%v", got, want)
			}
		})
	}
}

// Nor is a directory that both commits have the same looked into for a rename: one the
// repository has lost, with nothing of the file in it, is none of the blame's business.
func TestABlameGoesOnBesideALostDirectoryNothingChangedIn(t *testing.T) {
	dir := t.TempDir()
	byGit(t, dir, "init", "-q", ".")
	writeFile(t, dir, "one.txt", "one\n")
	writeFile(t, dir, "sub/a.txt", "unlike\n")
	byGit(t, dir, "add", ".")
	byGit(t, dir, "commit", "-qm", "one")
	byGit(t, dir, "mv", "one.txt", "two.txt")
	byGit(t, dir, "commit", "-qm", "two")
	loses(t, dir, "HEAD:sub")
	want := strings.TrimSpace(byGit(t, dir, "rev-parse", "--short=7", "HEAD~1"))
	if theirs := byGit(t, dir, "blame", "--root", "-s", "-l", "HEAD", "--", "two.txt"); !strings.HasPrefix(theirs, want) {
		t.Fatalf("git blames the line otherwise:\n%s", theirs)
	}
	if got := hashesOf(table(t, runBlame, req(t, dir, map[string]any{"file": dir + "/two.txt"}))); !slices.Equal(got, []string{want}) {
		t.Errorf("the line is blamed on %v, want %s", got, want)
	}
}
