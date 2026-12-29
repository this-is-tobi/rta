package git

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/go-git/go-billy/v5/osfs"

	"github.com/this-is-tobi/rta/pkg/view"
)

// besideARepository is a repository with a file changed since its commit, and with another
// repository in it, which nothing declares and which has a change of its own.
func besideARepository(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	byGit(t, dir, "init", "-q", "--template=", ".")
	writeFile(t, dir, "lib/in.txt", "one\n")
	byGit(t, dir, "init", "-q", "--template=", "lib")
	byGit(t, filepath.Join(dir, "lib"), "add", ".")
	byGit(t, filepath.Join(dir, "lib"), "commit", "-qm", "one")
	writeFile(t, dir, "a/f.txt", "one\n")
	byGit(t, dir, "add", ".")
	byGit(t, dir, "commit", "-qm", "one")
	writeFile(t, dir, "a/f.txt", "two\n")
	writeFile(t, dir, "lib/in.txt", "two\n")
	return dir
}

// go-git fails for each of these, or refuses the repository, and git answers. Read from a
// copy each, whose files are none of those the index has the times of, at a terminal and then
// over MCP, where the working tree is another filesystem.
func TestWhatGitPassesOverFailsNoStatus(t *testing.T) {
	const lib = "[submodule \"lib\"]\n\tpath = lib\n"
	const everythingOfLib = lib + "\tignore = all\n"
	from, elsewhere := besideARepository(t), filepath.Join(t.TempDir(), "declares")
	if err := os.WriteFile(elsewhere, []byte(lib), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, make := range map[string]func(dir string) error{
		".gitmodules, a link out of it": func(dir string) error {
			return os.Symlink(elsewhere, filepath.Join(dir, ".gitmodules"))
		},
		".gitmodules, a link to one": func(dir string) error {
			writeFile(t, dir, "declares", lib)
			return os.Symlink("declares", filepath.Join(dir, ".gitmodules"))
		},
		".gitmodules, a link to more than is read of one": func(dir string) error {
			writeFile(t, dir, "large", lib+strings.Repeat("[a]\nb = c\n", 10_001))
			return os.Symlink("large", filepath.Join(dir, ".gitmodules"))
		},
		".gitmodules, a directory": func(dir string) error {
			writeFile(t, dir, ".gitmodules/in.txt", "one\n")
			return nil
		},
		".gitmodules, a section with no name in it": func(dir string) error {
			writeFile(t, dir, ".gitmodules", "[submodule \"\"]\n\tpath = a\n\tignore = all\n"+everythingOfLib)
			return nil
		},
		".gitmodules, no config, where there is no submodule": func(dir string) error {
			writeFile(t, dir, ".gitmodules", "[submodule \"lib\n")
			byGit(t, dir, "rm", "-q", "--cached", "lib")
			byGit(t, dir, "commit", "-qm", "no lib")
			return os.RemoveAll(filepath.Join(dir, "lib"))
		},
		".gitmodules, tracked and as it was": func(dir string) error {
			writeFile(t, dir, ".gitmodules", everythingOfLib)
			byGit(t, dir, "add", ".gitmodules")
			writeFile(t, dir, ".gitmodules", everythingOfLib)
			return nil
		},
		"a submodule with no name in the config": func(dir string) error {
			byGit(t, dir, "config", "diff.renames", "false")
			at := filepath.Join(dir, ".git", "config")
			content, err := os.ReadFile(at)
			if err != nil {
				return err
			}
			return os.WriteFile(at, append(content, "[submodule \"\"]\n\tignore = all\n[submodule \"x\"]\n\tactive\n"...), 0o600)
		},
	} {
		dir := filepath.Join(t.TempDir(), "r")
		if err := os.CopyFS(dir, os.DirFS(from)); err != nil {
			t.Fatal(err)
		}
		if err := make(dir); err != nil {
			t.Fatal(err)
		}
		want := changedByGit(t, dir)
		if got, err := runStatus(context.Background(), req(t, dir, nil)); err != nil {
			t.Errorf("%s: %v", name, err)
		} else if got := porcelain(got.(view.Table)); got != want || !strings.Contains(got, " M a/f.txt\n") {
			t.Errorf("%s: the status is\n%swhere git's is\n%s", name, got, want)
		}
		if body := text(t, runDiff, mcpReq(t, dir, dir)); !strings.Contains(body, "\n-one\n+two\n") {
			t.Errorf("%s: the diff is\n%s", name, body)
		}
	}
	writeFile(t, from, ".gitmodules", "[submodule \"lib\n")
	if err := failure(runStatus(context.Background(), req(t, from, nil))); err == nil || !strings.Contains(err.Error(), ".gitmodules: 1:") {
		t.Errorf("the status with a submodule and a .gitmodules that is no config says %v, where git fails", err)
	}
}

// go-git refuses these names for what they are on Windows, and git lists them. A directory of
// one failed the status, and a commit with one in it the diff of the commit.
func TestANameThatIsAnotherOnWindowsIsReadAsGitReadsIt(t *testing.T) {
	names := []string{`\`, `c\d`, `c\..\d`, "git~1", "GIT~1.", ".git ", ".git.x", "aux", "x:y", standInStart + "61", "plain"}
	dir := t.TempDir()
	byGit(t, dir, "init", "-q", ".")
	byGit(t, dir, "config", "core.protectNTFS", "false")
	put := func(content string, files ...string) {
		for _, name := range names {
			for _, f := range files {
				writeFile(t, dir, fmt.Sprintf(f, name), content)
			}
		}
	}
	link := func() {
		for _, name := range names {
			at := filepath.Join(dir, name, "link")
			if err := os.Remove(at); err != nil && !errors.Is(err, os.ErrNotExist) {
				t.Fatal(err)
			}
			if err := os.Symlink("f.txt", at); err != nil {
				t.Fatal(err)
			}
		}
	}
	put("one\n", "%s/f.txt", "%s/deep/f.txt", "%s/gone.txt", "file/%s")
	link()
	byGit(t, dir, "add", ".")
	byGit(t, dir, "commit", "-qm", "one")
	put("two\n", "%s/f.txt", "file/%s")
	byGit(t, dir, "commit", "-qam", "two")

	put("three\n", "%s/f.txt", "file/%s", "%s/staged.txt")
	byGit(t, dir, "add", ".")
	for _, name := range names {
		byGit(t, dir, "rm", "-q", "--cached", name+"/gone.txt")
	}
	put("four\n", "%s/f.txt", "%s/new.txt", "new/%s/f.txt")
	// Written again as they were, for which they are read.
	put("one\n", "%s/deep/f.txt")
	link()
	put("*.log\n", "new/%s/.gitignore")
	put("five\n", "new/%s/a.log")
	listedAsGit(t, dir)
	if t1 := table(t, runStatus, req(t, dir, nil)); len(t1.Warnings) != 0 {
		t.Errorf("the status warns of %+v", t1.Warnings)
	}
	of := func(body, side string) (paths []string) {
		for line := range strings.Lines(body) {
			if path, ok := strings.CutPrefix(line, side); ok {
				paths = append(paths, strings.TrimSpace(path))
			}
		}
		slices.Sort(paths)
		return paths
	}
	var want []string
	for _, name := range names {
		want = append(want, strings.TrimSpace(name+"/f.txt"), strings.TrimSpace("file/"+name))
	}
	slices.Sort(want)
	for _, side := range []string{"--- a/", "+++ b/"} {
		if got := of(text(t, runDiff, req(t, dir, map[string]any{"commit": "HEAD"})), side); !slices.Equal(got, want) {
			t.Errorf("the diff of the commit is, by %q, of\n%q\nwant\n%q", side, got, want)
		}
	}
	if got := of(text(t, runDiff, req(t, dir, nil)), "+++ b/"); len(got) != 7*len(names) {
		t.Errorf("the diff of the working tree is of %d files:\n%q\nwant the %d the status lists", len(got), got, 7*len(names))
	}
}

// go-git's own filesystem read nothing through a directory that is a link, and this one, which
// takes its place, does not either: git does not follow one, which may lead anywhere.
func TestAWorkingTreeIsReadThroughNoLink(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "there/deep/f.txt", "one\n")
	if err := errors.Join(os.Symlink("there", filepath.Join(dir, "link")), os.Symlink("f.txt", filepath.Join(dir, "there", "deep", "last"))); err != nil {
		t.Fatal(err)
	}
	tree := treeFiles{osfs.New(dir)}
	for name, read := range map[string]func(at string) error{
		"open":     func(at string) error { _, err := tree.Open(at + "/deep/f.txt"); return err },
		"stat":     func(at string) error { _, err := tree.Stat(at + "/deep/f.txt"); return err },
		"lstat":    func(at string) error { _, err := tree.Lstat(at + "/deep/f.txt"); return err },
		"readlink": func(at string) error { _, err := tree.Readlink(at + "/deep/last"); return err },
		"readdir":  func(at string) error { _, err := tree.ReadDir(at + "/deep"); return err },
	} {
		if err := read("there"); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if err := read("link"); err == nil || !strings.Contains(err.Error(), "link is a symbolic link") {
			t.Errorf("%s through a link: %v", name, err)
		}
	}
	if _, err := tree.Lstat("link"); err != nil {
		t.Errorf("the link itself: %v", err)
	}
	if _, err := tree.Lstat("none/f.txt"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("in a directory that is not there: %v", err)
	}
}

// One ref whose file holds no commit, as a machine that stops while git writes it leaves it,
// failed the listing of every other branch, and one that holds something else was listed as a
// branch. git names each it passes over, and so is it here.
func TestARefThatHoldsNoCommitIsPassedOverAndNamed(t *testing.T) {
	dir := t.TempDir()
	byGit(t, dir, "init", "-q", "-b", "main", ".")
	byGit(t, dir, "commit", "-q", "--allow-empty", "-m", "one")
	at := strings.TrimSpace(byGit(t, dir, "rev-parse", "HEAD"))
	for _, ref := range []string{"heads/kept", "heads/packed", "heads/packed-only", "remotes/origin/main"} {
		byGit(t, dir, "update-ref", "refs/"+ref, at)
	}
	byGit(t, dir, "pack-refs", "--all")
	byGit(t, dir, "symbolic-ref", "refs/heads/other", "refs/heads/kept")
	for name, holds := range map[string]string{
		"heads/kept": at, "heads/deep/empty": "", "heads/packed": "", "heads/words": "no commit, and longer than the name of one is\n",
		"heads/short": at[:12] + "\n", "remotes/origin/empty": "",
	} {
		writeFile(t, dir, ".git/refs/"+name, holds)
	}
	if err := os.Symlink("kept", filepath.Join(dir, ".git", "refs", "heads", "linked")); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ all, broken, git string }{
		{"", "4 branches are not listed, since no commit is written in their files: refs/heads/deep/empty, refs/heads/packed, refs/heads/short, refs/heads/words", "refs/heads"},
		{"all", "5 branches are not listed, since no commit is written in their files: refs/heads/deep/empty, refs/heads/packed, refs/heads/short, refs/heads/words, refs/remotes/origin/empty", ""},
	} {
		tbl := table(t, runBranches, req(t, dir, map[string]any{"all": c.all != ""}))
		var got strings.Builder
		for _, row := range tbl.Rows {
			got.WriteString(strings.TrimPrefix(row[0], "remotes/") + "\n")
		}
		if want := byGit(t, dir, "for-each-ref", "--format=%(refname:short)", "refs/heads", "refs/"+cmp.Or(c.all, "heads")); c.all == "" && got.String() != want {
			t.Errorf("the branches are\n%swhere git's are\n%s", got.String(), want)
		}
		if c.all != "" && !strings.HasSuffix(got.String(), "\norigin/main\n") {
			t.Errorf("with those of the remotes, the branches are\n%s", got.String())
		}
		if len(tbl.Warnings) != 1 || tbl.Warnings[0].Code != "git.branches.broken" || tbl.Warnings[0].Message != c.broken {
			t.Errorf("it warns of %+v, want %s", tbl.Warnings, c.broken)
		}
	}
	byGit(t, dir, "remote", "add", "origin", "https://example.com/r.git")
	if row := rowFor(t, table(t, runRemotes, req(t, dir, nil)), "Remote", "origin"); row[3] != "1" {
		t.Errorf("the remote is %v, want the one branch of it that holds a commit", row)
	}
	// And the one that is checked out, for which `git branch` answers nothing at all.
	writeFile(t, dir, ".git/refs/heads/main", "")
	if tbl := table(t, runBranches, req(t, dir, nil)); len(tbl.Rows) != 4 || !strings.Contains(tbl.Warnings[0].Message, ", refs/heads/main, ") {
		t.Errorf("without the one that is checked out: %v, %+v", tbl.Rows, tbl.Warnings)
	}
}

// gcfg, which reads config for go-git, refuses a file with a subsection of nothing, whose
// keys git tells apart from the section's own, and one with a subsection after a dot, as git
// wrote them once. A value that goes on after a backslash it gives with the end of the line in it.
func TestConfigIsReadAsGitReadsIt(t *testing.T) {
	machineConfig(t, "")
	for name, config := range map[string]string{
		"a submodule":               "[submodule \"\"]\n\tactive = true\n",
		"in capitals, and indented": "  [Submodule\t \"\"] ; one\n\tActive = true\n[alias]\n\tx = y\n",
		"with no value":             "[submodule \"\"]\n\tactive\n[core]\n\thooksPath = hooks\n[core \"\"]\n\thooksPath\n",
		"one after the other":       "[a \"\"]\r\n\tx = 1\r\n[b \"\"]\r\n[c \"\"]\r\n\tx = 3\r\n",
		"the core's":                "[core \"\"]\n\thooksPath = elsewhere\n\trepositoryFormatVersion = 7\n",
		"an extension":              "[extensions \"\"]\n\tnone = such\n",
		"an include":                "[include \"\"]\n\tpath = no-such-file\n",
		"a branch and a remote":     "[branch \"\"]\n\tmerge = refs/heads/main\n[remote \"\"]\n\turl = here\n",
		"in a value":                "[alias]\n\tx = \"a \\\n[submodule \\\"\\\"]\"\n\ty = a \\\n[submodule \"\"]\n",
		"after a backslash":         "[alias]\n\tx = a\\\\\n[submodule \"\"]\n\ty = b\n",
		"after a comment":           "# as before \\\n[submodule \"\"]\n\ty = b ; and \\\n[b \"\"]\n\tx = 1\n",
		"after a dot":               "[branch.main]\n\tremote = origin\n[Diff.Tool.X]\n\tcmd = y\n\tprompt\n",
		"nothing after a dot":       "[core.]\n\thooksPath = elsewhere\n",
		"after a dot in a value":    "[alias]\n\tx = a \\\n[branch.main]\n",
		"a dot and quotes":          "[Diff.Tool \"X \\\"y\"]\n\tcmd = z\n[Diff.Tool \"\"]\n\tcmd = w\n",
		"a key beside its header":   "[alias] x = 1 \\\n 2\n[a.b] [branch \"\"] y = 3 # [c]\n[d] ; [e] z = 4\n[f]\t\r\n\tg = 5\n",
		"a value on two lines":      "[alias]\n\tx = !echo one \\\n    two \\\r\n  three # \\\n\ty = b\n",
		"one in quotes":             "[alias]\n\tx = \"a # \\\n; b\" \\\n c\n\ty = b\n",
		"one that begins on two":    "[alias]\n\tx = \\\n   \\\n  a\n\ty = \\\n\n\tz = \"\\\n  a\"\n",
		"one that ends on two":      "[alias]\n\tx = a  \\\n\n\ty = b \\\n # c\n\tz = \\\"\\\n#\n",
		"one that ends with a file": "[alias]\n\tx = a \\",
	} {
		dir := withConfig(t, "[core]\n\trepositoryformatversion = 0\n"+config)
		var got []string
		for _, row := range table(t, runConfig, req(t, dir, nil)).Rows {
			if row[0] == "local" {
				// As it is written here, where git has all but the subsection in lower case.
				first, last := strings.Index(row[1], "."), strings.LastIndex(row[1], ".")
				got = append(got, strings.ToLower(row[1][:first])+row[1][first:last]+strings.ToLower(row[1][last:])+"="+row[2])
			}
		}
		var want []string
		for entry := range strings.SplitSeq(strings.TrimSuffix(byGit(t, dir, "config", "--list", "--local", "-z"), "\x00"), "\x00") {
			key, value, _ := strings.Cut(entry, "\n")
			want = append(want, key+"="+value)
		}
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%s: the config is\n%q\nwhere git's is\n%q", name, got, want)
		}
		for capability, code := range codes(t, dir) {
			if code != "" {
				t.Errorf("%s: %s = %s, want an answer", name, capability, code)
			}
		}
	}
}

// What git refuses is refused, and by the line it is on.
func TestAConfigGitRefusesIsRefused(t *testing.T) {
	machineConfig(t, "")
	for name, c := range map[string]struct{ config, line string }{
		"a name on two lines":                {"[a]\n\tx \\\n = 1\n", "6:"},
		"a quote that does not end":          {"[a]\n\tx = \"b\n\ty = 1\n", "6:"},
		"one, after lines that go on":        {"[a]\n\tx = b \\\n c \\\n d\n\tz = 1\n\ty = \"b\n", "10:"},
		"one, after a noted header":          {"[a] # b\n[c]\n\ty = \"b\n", "7:"},
		"one, after a header go-git refuses": {"[a.b]\n\tx = 1\n[c]\n\ty = \"b\n", "8:"},
		"a dot before the name":              {"[.a.]\n\tx = 1\n[a_b]\n", "5:"},
	} {
		dir := withConfig(t, "[core]\n\trepositoryformatversion = 0\n"+c.config)
		if out, err := exec.Command("git", "-C", dir, "config", "--list", "--local").CombinedOutput(); err == nil {
			t.Fatalf("%s: git reads it: %s", name, out)
		}
		_, err := runConfig(t.Context(), req(t, dir, nil))
		if err == nil || !strings.Contains(err.Error(), " "+c.line) {
			t.Errorf("%s: %v, want a refusal of line %s", name, err, c.line)
		}
	}
}

// A byte order mark, which some editors write, comes before the header of the first section.
func TestAConfigWithAByteOrderMarkIsRead(t *testing.T) {
	machineConfig(t, "")
	dir := withConfig(t, "")
	writeFile(t, dir, ".git/config", "\ufeff[core] bare = false\n[a.b]\n\tx = 1\n")
	if out := byGit(t, dir, "config", "a.b.x"); strings.TrimSpace(out) != "1" {
		t.Fatalf("git reads %q", out)
	}
	for capability, code := range codes(t, dir) {
		if code != "" {
			t.Errorf("%s = %s, want an answer", capability, code)
		}
	}
}

// Where the working tree is, is a value as well, and the one the path gate judges by.
func TestAWorkingTreeNamedOnTwoLinesIsTheOneGitHas(t *testing.T) {
	machineConfig(t, "")
	elsewhere := t.TempDir()
	at := len(elsewhere) - 2
	for _, end := range []string{"\n", "\r\n"} {
		dir := withConfig(t, "[core]\n\trepositoryformatversion = 0\n\tworktree = "+elsewhere[:at]+"\\"+end+elsewhere[at:]+"\n")
		repo, done, verr := openRepo(t.Context(), req(t, dir, nil))
		if verr != nil {
			t.Fatal(verr)
		}
		if got := configuredWorktree(repo); got != elsewhere {
			t.Errorf("the working tree is %q, want %q", got, elsewhere)
		}
		done()
	}
}

// A listing asks for the refs of its repository for each branch that tracks nothing, and with
// a few hundred of those spent seconds on reading the same files again.
func TestTheRefsAreReadOnceForAListing(t *testing.T) {
	dir, repo := testRepo(t)
	at := commitFile(t, repo, dir, "a.txt", "v1\n", "initial").String()
	writeFile(t, dir, ".git/refs/remotes/origin/one", at)
	all := refsOnce(repo)
	if name, _ := upstreamOf(all, nil, "one"); name != "origin/one" {
		t.Errorf("the branch one tracks %q, want origin/one", name)
	}
	writeFile(t, dir, ".git/refs/remotes/origin/two", at)
	if name, _ := upstreamOf(all, nil, "two"); name != "" {
		t.Errorf("the refs were read again: the branch two tracks %q", name)
	}
	if name, _ := upstreamOf(refsOnce(repo), nil, "two"); name != "origin/two" {
		t.Errorf("read anew, the branch two tracks %q, want origin/two", name)
	}
}
