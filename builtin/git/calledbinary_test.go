package git

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// patchLines is a patch without the lines that name its contents, which git and
// rta abbreviate each in its own way.
func patchLines(body string) string {
	var out strings.Builder
	for _, line := range strings.SplitAfter(body, "\n") {
		if !strings.HasPrefix(line, "index ") && !strings.HasPrefix(line, "similarity index ") {
			out.WriteString(line)
		}
	}
	return out.String()
}

// binaryByAttributes is a repository with a change of each kind a patch has a
// shape for, staged but for two, read under attributes and config. No file in it
// holds a byte that would have git take it for binary.
func binaryByAttributes(t *testing.T, attributes string, config ...string) string {
	t.Helper()
	dir := t.TempDir()
	byGit(t, dir, "init", "-q", ".")
	for _, name := range []string{"edited.txt", "gone.txt", "mode.txt", "staged.txt", "moved.txt", "sub/edited.txt", "other.md"} {
		writeFile(t, dir, name, "one\ntwo\nthree\nof "+name+"\n")
	}
	link := func(to string) {
		_ = os.Remove(filepath.Join(dir, "link.txt"))
		if err := os.Symlink(to, filepath.Join(dir, "link.txt")); err != nil {
			t.Fatal(err)
		}
	}
	link("other.md")
	byGit(t, dir, "add", ".")
	byGit(t, dir, "commit", "-qm", "one")
	writeFile(t, dir, ".gitattributes", attributes)
	for _, c := range config {
		key, value, _ := strings.Cut(c, "=")
		byGit(t, dir, "config", key, value)
	}
	for _, name := range []string{"edited.txt", "staged.txt", "sub/edited.txt", "other.md"} {
		writeFile(t, dir, name, "one\n2\nthree\nof "+name+"\n")
	}
	writeFile(t, dir, "empty.txt", "")
	writeFile(t, dir, "new.txt", "new\n")
	link("edited.txt")
	if err := os.Chmod(filepath.Join(dir, "mode.txt"), 0o755); err != nil {
		t.Fatal(err)
	}
	byGit(t, dir, "rm", "-q", "gone.txt")
	byGit(t, dir, "mv", "moved.txt", "moved.md")
	writeFile(t, dir, "moved.md", "one\ntwo\n3\nof moved.txt\n")
	byGit(t, dir, "add", ".")
	writeFile(t, dir, "edited.txt", "one\n2\nthree\nof edited.txt\nand more\n")
	writeFile(t, dir, "sub/edited.txt", "1\n2\nthree\nof sub/edited.txt\n")
	return dir
}

// A lock file marked `-diff`, or one a repository calls binary, is a line in
// git's diff and was a page of ours: each patch is the one git writes, whether
// the change is in the working tree, staged, or in a commit.
func TestAFileItsAttributesCallBinaryIsDiffedAsGitDiffsIt(t *testing.T) {
	ran := filepath.Join(t.TempDir(), "ran")
	for name, c := range map[string]struct {
		attributes string
		config     []string
	}{
		"nothing":            {},
		"-diff":              {attributes: "*.txt -diff\n"},
		"-diff for all":      {attributes: "* -diff\n"},
		"binary":             {attributes: "*.txt binary\n"},
		"-diff put back":     {attributes: "*.txt -diff\nedited.txt !diff\n"},
		"diff over -diff":    {attributes: "*.txt -diff\nsub/*.txt diff\n"},
		"diff":               {attributes: "*.txt diff\n"},
		"a driver of git's":  {attributes: "*.txt diff=java\n"},
		"a driver that runs": {attributes: "*.txt diff=x\n", config: []string{"diff.x.command=touch " + ran, "diff.x.textconv=touch " + ran}},
	} {
		t.Run(name, func(t *testing.T) {
			dir := binaryByAttributes(t, c.attributes, c.config...)
			compare := func(got, want string) {
				t.Helper()
				if got, want = patchLines(got), patchLines(want); got != want {
					t.Errorf("the diff is\n%s\nwhere git's is\n%s", got, want)
				}
			}
			plain := []string{"--no-ext-diff", "--no-textconv", "--no-color"}
			tree := func() {
				t.Helper()
				compare(text(t, runDiff, req(t, dir, nil)), byGit(t, dir, append([]string{"diff", "--no-renames", "HEAD"}, plain...)...))
			}
			commit := func() {
				t.Helper()
				compare(text(t, runDiff, req(t, dir, map[string]any{"commit": "HEAD"})),
					byGit(t, dir, append([]string{"show", "--format="}, plain...)...))
			}
			// Gone from the disk, the attributes are the index's for the working
			// tree, and nobody's for a commit, which git shows without an index.
			away := func() {
				t.Helper()
				if err := os.Remove(filepath.Join(dir, ".gitattributes")); err != nil {
					t.Fatal(err)
				}
			}
			tree()
			away()
			tree()
			writeFile(t, dir, ".gitattributes", c.attributes)
			byGit(t, dir, "commit", "-qam", "two")
			commit()
			away()
			commit()
			if _, err := os.Lstat(ran); err == nil {
				t.Error("a program a config names was run")
			}
		})
	}
}

// git reads the attributes of a commit's files where they are now: in the
// working tree, and in a bare repository only in its own file.
func TestTheAttributesOfABareRepositorysCommitAreItsOwn(t *testing.T) {
	src := binaryByAttributes(t, "*.txt -diff\n")
	byGit(t, src, "commit", "-qam", "two")
	dir := filepath.Join(t.TempDir(), "bare.git")
	byGit(t, src, "clone", "-q", "--bare", ".", dir)
	for _, attributes := range []string{"", "edited.txt binary\n"} {
		writeFile(t, dir, "info/attributes", attributes)
		got := patchLines(text(t, runDiff, req(t, dir, map[string]any{"commit": "HEAD"})))
		if want := patchLines(byGit(t, dir, "show", "--format=")); got != want {
			t.Errorf("under %q the diff is\n%s\nwhere git's is\n%s", attributes, got, want)
		}
	}
}

// What was not read of the attributes is said where a patch depends on it: a
// file they call binary is then shown by its lines.
func TestADiffSaysWhichAttributesItDidNotRead(t *testing.T) {
	dir := binaryByAttributes(t, "*.txt -diff\n")
	byGit(t, dir, "commit", "-qam", "two")
	commit := map[string]any{"commit": "HEAD"}

	saved := maxIgnorePatterns
	maxIgnorePatterns = 0
	t.Cleanup(func() { maxIgnorePatterns = saved })
	if body := text(t, runDiff, req(t, dir, commit)); !strings.Contains(body, "1 attribute file not applied, so a file it calls binary may be shown by its lines: .gitattributes (") {
		t.Errorf("a file past the bounds is not said:\n%s", body)
	}
	writeFile(t, dir, "edited.txt", "more\n")
	if body := text(t, runDiff, req(t, dir, nil)); !strings.Contains(body, ", and one it calls binary shown by its lines: .gitattributes (") {
		t.Errorf("a file past the bounds is not said of the working tree:\n%s", body)
	}
	maxIgnorePatterns = saved

	lowerStatusTime(t, -time.Second)
	if body := text(t, runDiff, req(t, dir, commit)); !strings.Contains(body, "+2\n") || !strings.Contains(body, "the attribute files were not all read in time") {
		t.Errorf("attributes past their time are not said:\n%s", body)
	}
}
