package git

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func TestDiffCommitShowsWhatThatCommitChanged(t *testing.T) {
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "a.txt", "line one\n", "first")
	commitFile(t, repo, dir, "a.txt", "line one\nline two\n", "second")

	body := text(t, runDiff, req(t, dir, map[string]any{"commit": "master"}))
	if !strings.Contains(body, "+line two") {
		t.Errorf("diff does not show the added line:\n%s", body)
	}
	if !strings.Contains(body, "a.txt") {
		t.Errorf("diff does not name the changed file:\n%s", body)
	}
}

// A name go-git would not check out is a name like any other to a diff, which
// writes nothing. The lookup of HEAD's version went through go-git's, which
// refuses `git~1` (the 8.3 short name NTFS gives a `.git`) and answered the
// refusal as "HEAD has nothing there", so a file git has no objection to, once
// edited, was diffed as a new one, whole, with no hash for what it was.
func TestAFileNamedLikeAnNTFSShortNameIsDiffedAsTheEditItIs(t *testing.T) {
	dir, repo := testRepo(t)
	commitUnchecked(t, repo, "git~1", "one\n")
	writeFile(t, dir, "git~1", "one\ntwo\n")

	body := text(t, runDiff, req(t, dir, nil))
	for _, want := range []string{"--- a/git~1", "+two", " one"} {
		if !strings.Contains(body, want) {
			t.Errorf("diff lacks %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "new file") || strings.Contains(body, "+one") {
		t.Errorf("an edit of a committed file is diffed as a new one:\n%s", body)
	}
}

// A change of mode is a change, shown as git shows it: the two mode lines and
// no hunk. The status lists the path, and the diff said nothing of it, so a
// script that gained its execute bit, or lost it, was a change the answer to
// "what changed in them" left out. A new executable file is added as one, and
// a repository whose filesystem keeps no such bit (core.fileMode off) shows
// no mode change at all, as git shows none.
func TestDiffShowsAChangeOfMode(t *testing.T) {
	machineConfig(t, "")
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "run.sh", "#!/bin/sh\n", "first")
	if err := os.Chmod(filepath.Join(dir, "run.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, "tool.sh", "#!/bin/sh\n")
	if err := os.Chmod(filepath.Join(dir, "tool.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wt.Add("tool.sh"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, "empty.txt", "")

	body := text(t, runDiff, req(t, dir, nil))
	for _, want := range []string{
		"diff --git a/empty.txt b/empty.txt\nnew file mode 100644\n",
		"diff --git a/run.sh b/run.sh\nold mode 100644\nnew mode 100755\n",
		"diff --git a/tool.sh b/tool.sh\nnew file mode 100755\n",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the diff does not hold %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "--- a/run.sh") {
		t.Errorf("a change of mode alone has hunk headers:\n%s", body)
	}

	cfg, err := repo.Config()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Raw.Section("core").SetOption("filemode", "false")
	if err := repo.Storer.SetConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if body := text(t, runDiff, req(t, dir, nil)); strings.Contains(body, "old mode") {
		t.Errorf("with core.fileMode off the diff still shows a change of mode:\n%s", body)
	}
}

// The root commit is diffed against the empty tree, every file it holds
// shown added, as `git show` does.
//
// It answered a sentence saying it had no parent to diff against, so every
// format carried prose where a patch goes: `rta git diff --commit <root> >
// root.patch` wrote the sentence into the patch, and -o json handed it to a
// script as the diff of the one commit that changed the most.
func TestDiffOnTheRootCommitShowsEveryFileAdded(t *testing.T) {
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "a.txt", "v1\n", "root")

	body := text(t, runDiff, req(t, dir, map[string]any{"commit": "master"}))
	for _, want := range []string{"diff --git a/a.txt b/a.txt", "new file mode", "+v1"} {
		if !strings.Contains(body, want) {
			t.Errorf("root commit's diff has no %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "root commit") {
		t.Errorf("root commit's diff is prose, not a patch: %q", body)
	}
}

// A revision that names no commit says what is wrong with it, not the
// library's sentinel: HEAD~99 was "does not name a commit: EOF", the marker
// of the walk back through the parents running out.
func TestDiffOfARevisionThatNamesNoCommitSaysWhy(t *testing.T) {
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "a.txt", "v1\n", "first")
	commitFile(t, repo, dir, "a.txt", "v2\n", "second")

	for spec, want := range map[string]string{
		"HEAD~99": "counts back past the first commit",
		"HEAD^2":  "names a parent that commit does not have",
		"nosuch":  "no branch, tag or commit here goes by that name",
	} {
		_, err := runDiff(context.Background(), req(t, dir, map[string]any{"commit": spec}))
		verr := view.AsError(err, "x")
		if err == nil || verr.Code != "git.diff.unresolved" || !strings.Contains(verr.Message, want) ||
			strings.Contains(verr.Message, "EOF") || strings.Contains(verr.Message, "reference not found") {
			t.Errorf("%s: %v, want git.diff.unresolved saying %q", spec, err, want)
		}
	}
}

// A revision that matches nothing is handed on to what lists the ones that
// exist, spelled for whoever asked: a tool for an agent, a command for a person.
func TestDiffOfARevisionThatNamesNoCommitSaysWhereToLook(t *testing.T) {
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "a.txt", "v1\n", "first")

	for sf, want := range map[plugin.Surface]string{
		plugin.SurfaceMCP: "the `git_log` tool lists the commits and the `git_branches` tool the branches",
		plugin.SurfaceCLI: "`rta git log` lists the commits and `rta git branches` the branches",
	} {
		_, err := runDiff(context.Background(), req(t, dir, map[string]any{"commit": "nosuch"}).WithSurface(sf))
		if verr := view.AsError(err, "x"); err == nil || verr.Hint != want {
			t.Errorf("over %q: %v, want the hint %q", sf, err, want)
		}
	}
}

// A commit whose patch is empty answers an empty patch, and says why only to
// a person: the sentence was the body, so `rta git diff --commit <empty> >
// x.patch` wrote it into the patch.
func TestDiffOfACommitThatChangedNothingIsAnEmptyPatch(t *testing.T) {
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "a.txt", "v1\n", "first")
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	empty, err := wt.Commit("nothing", &git.CommitOptions{Author: signature(), AllowEmptyCommits: true})
	if err != nil {
		t.Fatal(err)
	}

	v, err := runDiff(context.Background(), req(t, dir, map[string]any{"commit": empty.String()}))
	if err != nil {
		t.Fatal(err)
	}
	txt, ok := v.(view.Text)
	if !ok || txt.Body != "" || !strings.Contains(txt.Empty, "changed nothing this can show") ||
		!strings.Contains(txt.Empty, shortHash(empty)) {
		t.Errorf("empty commit's diff = %#v, want an empty body and the sentence beside it", v)
	}
}

// A commit that only changes a file's mode is a patch, not the sentence: the
// sentence named a mode change as something go-git renders no patch for, and
// it renders one, `old mode` and `new mode`, as `git show` does.
func TestDiffOfAModeOnlyCommitIsAPatch(t *testing.T) {
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "run.sh", "echo hi\n", "first")
	if err := os.Chmod(filepath.Join(dir, "run.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wt.Add("run.sh"); err != nil {
		t.Fatal(err)
	}
	mode, err := wt.Commit("executable", &git.CommitOptions{Author: signature()})
	if err != nil {
		t.Fatal(err)
	}

	body := text(t, runDiff, req(t, dir, map[string]any{"commit": mode.String()}))
	if !strings.Contains(body, "old mode 100644") || !strings.Contains(body, "new mode 100755") {
		t.Errorf("mode-only commit's diff = %q, want the mode change", body)
	}
}

func TestDiffWorktreeShowsUncommittedChanges(t *testing.T) {
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "a.txt", "line one\n", "initial")
	writeFile(t, dir, "a.txt", "line one\nline two\n")

	body := text(t, runDiff, req(t, dir, nil))
	if !strings.Contains(body, "+line two") {
		t.Errorf("diff does not show the uncommitted addition:\n%s", body)
	}
}

// The files come in the order git prints them in, every time. The diff was
// built in the status map's iteration order, which Go randomises, so one
// working tree answered in a different order on every call.
func TestDiffWorktreeListsItsFilesInPathOrder(t *testing.T) {
	dir, repo := testRepo(t)
	names := []string{"a.txt", "b.txt", "b/c.txt", "d.txt", "e.txt", "f.txt", "g.txt", "h.txt"}
	for _, n := range names {
		commitFile(t, repo, dir, n, "v1\n", "add "+n)
		writeFile(t, dir, n, "v1\nv2\n")
	}

	var want []string
	for _, n := range names {
		want = append(want, "diff --git a/"+n+" b/"+n)
	}
	for range 5 {
		var got []string
		for _, line := range strings.Split(text(t, runDiff, req(t, dir, nil)), "\n") {
			if strings.HasPrefix(line, "diff --git ") {
				got = append(got, line)
			}
		}
		if strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Fatalf("files in the diff:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
}

// A clean tree's diff is an empty patch, and says so only to a person.
//
// The sentence was the body, so every format carried it: `rta git diff >
// x.patch` wrote "no uncommitted changes" into the patch, and -o json handed
// a script that sentence as the diff.
func TestDiffWorktreeOnACleanRepoIsAnEmptyPatch(t *testing.T) {
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "a.txt", "v1\n", "initial")

	v, err := runDiff(context.Background(), req(t, dir, nil))
	if err != nil {
		t.Fatal(err)
	}
	txt, ok := v.(view.Text)
	if !ok || txt.Body != "" || txt.Empty != "no uncommitted changes" {
		t.Errorf("clean diff = %#v, want an empty body and the sentence beside it", v)
	}
}

func TestDiffWorktreeShowsANewUntrackedFileAsEntirelyAdded(t *testing.T) {
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "a.txt", "v1\n", "initial")
	writeFile(t, dir, "new.txt", "brand new content\n")

	body := text(t, runDiff, req(t, dir, nil))
	if !strings.Contains(body, "+brand new content") {
		t.Errorf("diff does not show the new file's content as added:\n%s", body)
	}
	if !strings.Contains(body, "new file mode") {
		t.Errorf("diff does not mark new.txt as a new file:\n%s", body)
	}
}

func TestDiffWorktreeShowsADeletedFile(t *testing.T) {
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "a.txt", "will be deleted\n", "initial")
	if err := os.Remove(filepath.Join(dir, "a.txt")); err != nil {
		t.Fatal(err)
	}

	body := text(t, runDiff, req(t, dir, nil))
	if !strings.Contains(body, "-will be deleted") {
		t.Errorf("diff does not show the deleted content:\n%s", body)
	}
	if !strings.Contains(body, "deleted file mode") {
		t.Errorf("diff does not mark a.txt as deleted:\n%s", body)
	}
}

// symlink makes a link at name, relative to dir, holding target as its text.
func symlink(t *testing.T, dir, target, name string) {
	t.Helper()
	full := filepath.Join(dir, name)
	_ = os.Remove(full)
	if err := os.Symlink(target, full); err != nil {
		t.Fatal(err)
	}
}

// git stops at a symlink on the way to a path: a tracked notes/a.txt whose
// directory became a link to other/ is deleted, as go-git's status says too.
// The diff read through the link instead, and showed other/a.txt's content
// as the change to notes/a.txt.
func TestDiffWorktreeDoesNotReadBehindADirectoryThatBecameALink(t *testing.T) {
	outside := t.TempDir()
	writeFile(t, outside, "a.txt", "outside the repository\n")
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "notes/a.txt", "tracked\n", "notes")
	writeFile(t, dir, "other/a.txt", "other content\n")
	relink := func(t *testing.T, target string) {
		t.Helper()
		if err := os.RemoveAll(filepath.Join(dir, "notes")); err != nil {
			t.Fatal(err)
		}
		symlink(t, dir, target, "notes")
	}

	for name, r := range map[string]plugin.Request{
		"unconfined": req(t, dir, nil),
		"confined":   guarded(t, dir, dir),
	} {
		t.Run(name, func(t *testing.T) {
			relink(t, "other")
			body := text(t, runDiff, r)
			_, notes, _ := strings.Cut(body, "diff --git a/notes/a.txt b/notes/a.txt\n")
			notes, _, _ = strings.Cut(notes, "diff --git")
			if !strings.HasPrefix(notes, "deleted file mode 100644\n") || !strings.Contains(notes, "-tracked") {
				t.Errorf("notes/a.txt is not shown deleted, as git shows it:\n%s", body)
			}
			if strings.Contains(notes, "+other content") {
				t.Errorf("the diff read behind the link:\n%s", body)
			}
		})
	}

	// A link out of the root: whatever the gate makes of the path it leads
	// through, nothing behind it is read.
	relink(t, outside)
	if body := text(t, runDiff, guarded(t, dir, dir)); strings.Contains(body, "outside the repository") {
		t.Errorf("the diff read behind a link out of the root:\n%s", body)
	}
}

// git stores and diffs a symlink as the text it holds. The worktree diff read
// through one instead: a link retargeted from one file to another showed the
// second file's contents where git shows its name.
func TestDiffWorktreeShowsASymlinkByItsText(t *testing.T) {
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "a.txt", "contents of a\n", "a")
	commitFile(t, repo, dir, "b.txt", "contents of b\n", "b")
	symlink(t, dir, "a.txt", "link")
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wt.Add("link"); err != nil {
		t.Fatal(err)
	}
	if _, err := wt.Commit("link", &git.CommitOptions{Author: signature()}); err != nil {
		t.Fatal(err)
	}
	symlink(t, dir, "b.txt", "link")

	body := text(t, runDiff, req(t, dir, nil))
	for _, want := range []string{"-a.txt", "+b.txt", "120000"} {
		if !strings.Contains(body, want) {
			t.Errorf("the retargeted link's diff has no %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "contents of") {
		t.Errorf("the diff read through the link:\n%s", body)
	}
}

// A named pipe in the working tree is named, not opened. go-git's status
// lists one as untracked, and the diff opened it to read it: open(2) on a
// pipe with no writer blocks until one comes, which no context can
// interrupt, so git_diff never answered and each call held an OS thread for
// good. git does not track a pipe at all.
func TestDiffWorktreeNamesANamedPipeRatherThanWaitingOnIt(t *testing.T) {
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "a.txt", "v1\n", "initial")
	writeFile(t, dir, "a.txt", "v2\n")
	if err := mkfifo(filepath.Join(dir, "pipe")); err != nil {
		t.Fatal(err)
	}

	type answer struct {
		v   view.View
		err error
	}
	done := make(chan answer, 1)
	go func() {
		v, err := runDiff(context.Background(), req(t, dir, nil))
		done <- answer{v, err}
	}()
	select {
	case a := <-done:
		if a.err != nil {
			t.Fatal(a.err)
		}
		body := a.v.(view.Text).Body
		if !strings.Contains(body, "+v2") {
			t.Errorf("the change beside the pipe is missing:\n%s", body)
		}
		if !strings.Contains(body, "pipe changed, not diffed: a named pipe") {
			t.Errorf("the pipe is not named in the diff:\n%s", body)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the diff is waiting on a named pipe in the working tree")
	}
}

// One entry a diff cannot read through never costs the rest of it. An
// untracked link to a directory — bazel-out, a `current` pointing at a
// release — failed the whole diff, and so did one leading out of the
// repository, for files git diffs as one line each.
func TestDiffWorktreeShowsEveryOtherChangeBesideALinkItCannotFollow(t *testing.T) {
	outside := t.TempDir()
	writeFile(t, outside, "id_secret", "outside the repository\n")
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "a.txt", "v1\n", "initial")
	writeFile(t, dir, "a.txt", "v2\n")
	writeFile(t, dir, "d/f", "in d\n")
	symlink(t, dir, "d", "dirlink")
	symlink(t, dir, filepath.Join(outside, "id_secret"), "outlink")

	for name, r := range map[string]plugin.Request{
		"unconfined": req(t, dir, nil),
		"confined":   guarded(t, dir, dir),
	} {
		t.Run(name, func(t *testing.T) {
			body := text(t, runDiff, r)
			for _, want := range []string{"+v2", "+d\n", "+" + filepath.Join(outside, "id_secret")} {
				if !strings.Contains(body, want) {
					t.Errorf("the diff has no %q:\n%s", want, body)
				}
			}
			if strings.Contains(body, "outside the repository") {
				t.Errorf("the diff read through a link out of the repository:\n%s", body)
			}
		})
	}
}

// The line that names the two contents of a file was 95 cells, which an 80-column
// terminal broke in three between a patch's first line and the rest of it. git
// abbreviates them, and still applies the patch it wrote: a file added, changed
// and removed, and by the names of the contents where the text no longer fits.
// It takes a file it cannot show, whose whole names are all there is of the
// change, by those names alone.
func TestAPatchAbbreviatesTheNamesOfItsContentsAndStillApplies(t *testing.T) {
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "changed.txt", "one\ntwo\nthree\n", "changed")
	commitFile(t, repo, dir, "removed.txt", "gone\n", "removed")
	commitFile(t, repo, dir, "binary.dat", "a\x00b", "binary")
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wt.Remove("removed.txt"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, "added.txt", "new\n")
	writeFile(t, dir, "binary.dat", "a\x00c")
	for _, name := range []string{"added.txt", "binary.dat"} {
		if _, err := wt.Add(name); err != nil {
			t.Fatal(err)
		}
	}
	hash := commitFile(t, repo, dir, "changed.txt", "one\n2\nthree\n", "every kind of change")
	parent := hash.String() + "~1"

	body := text(t, runDiff, req(t, dir, map[string]any{"commit": hash.String()}))
	short := regexp.MustCompile(`^index [0-9a-f]{12}\.\.[0-9a-f]{12}( [0-7]{6})?$`)
	whole := regexp.MustCompile(`^index [0-9a-f]{40}\.\.[0-9a-f]{40}( [0-7]{6})?$`)
	file, seen := "", 0
	for line := range strings.Lines(body) {
		line = strings.TrimSuffix(line, "\n")
		if name, ok := strings.CutPrefix(line, "diff --git a/"); ok {
			file, _, _ = strings.Cut(name, " b/")
		}
		if !strings.HasPrefix(line, "index ") {
			continue
		}
		seen++
		if want := map[bool]*regexp.Regexp{true: whole, false: short}[file == "binary.dat"]; !want.MatchString(line) {
			t.Errorf("%s: %q, want %s", file, line, want)
		}
	}
	if seen != 4 {
		t.Fatalf("%d index lines, want one for each of the four files:\n%s", seen, body)
	}

	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git to apply the patch with")
	}
	patch := filepath.Join(t.TempDir(), "x.patch")
	if err := os.WriteFile(patch, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
		}
	}
	git("checkout", "-q", "--detach", parent)
	git("apply", "--index", patch)
	git("diff", "--cached", "--quiet", hash.String())
}

// A line of a file is its own, whatever it spells: only the header of a patch is
// abbreviated.
func TestALineThatReadsAsAnIndexLineIsLeftAsItIs(t *testing.T) {
	dir, repo := testRepo(t)
	line := "index " + strings.Repeat("a", 40) + ".." + strings.Repeat("b", 40) + " 100644\n"
	hash := commitFile(t, repo, dir, "a.patch", line, "a patch kept as a file")
	if body := text(t, runDiff, req(t, dir, map[string]any{"commit": hash.String()})); !strings.Contains(body, "\n+"+line) {
		t.Errorf("the file's own line is not in its patch:\n%s", body)
	}
}

// A submodule moved in the working tree is named by the commits it moved
// between, as a commit's diff names one and as git does, rather than as a
// directory where a file was.
func TestDiffWorktreeNamesAMovedSubmoduleByItsCommits(t *testing.T) {
	was := plumbing.NewHash("1111111111111111111111111111111111111111")
	now := plumbing.NewHash("2222222222222222222222222222222222222222")
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "a.txt", "a\n", "initial")

	idx, err := repo.Storer.Index()
	if err != nil {
		t.Fatal(err)
	}
	link := idx.Add("lib")
	link.Mode, link.Hash = filemode.Submodule, was
	if err := repo.Storer.SetIndex(idx); err != nil {
		t.Fatal(err)
	}
	commitFile(t, repo, dir, ".gitmodules",
		"[submodule \"lib\"]\n\tpath = lib\n\turl = https://example.invalid/lib.git\n", "lib at its first commit")
	cfg, err := repo.Config()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Submodules["lib"] = &config.Submodule{Name: "lib", Path: "lib", URL: "https://example.invalid/lib.git"}
	if err := repo.SetConfig(cfg); err != nil {
		t.Fatal(err)
	}
	module, err := git.PlainInit(filepath.Join(dir, ".git", "modules", "lib"), true)
	if err != nil {
		t.Fatal(err)
	}
	if err := module.Storer.SetReference(plumbing.NewHashReference("refs/heads/master", now)); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, "lib/.git", "gitdir: ../.git/modules/lib\n")

	body := text(t, runDiff, req(t, dir, nil))
	if !strings.Contains(body, "submodule lib 1111111 -> 2222222\n") {
		t.Errorf("the moved submodule is not named by its commits:\n%s", body)
	}
	if strings.Contains(body, "not diffed") {
		t.Errorf("the submodule is named as a file the diff could not read:\n%s", body)
	}
}

// A submodule only the index records, where the disk has no directory for one, is
// no side of a diff against HEAD: what is, is the file HEAD has and the one on
// disk. The status lists each of the three, and the diff said nothing of them.
func TestDiffShowsAFileWhereOnlyTheIndexHasASubmodule(t *testing.T) {
	dir := t.TempDir()
	byGit(t, dir, "init", "-q", ".")
	writeFile(t, dir, "edited.txt", "one\n")
	writeFile(t, dir, "removed.txt", "one\n")
	byGit(t, dir, "add", ".")
	byGit(t, dir, "commit", "-qm", "one")
	at := strings.TrimSpace(byGit(t, dir, "rev-parse", "HEAD"))
	for _, f := range []string{"added.txt", "edited.txt", "removed.txt"} {
		byGit(t, dir, "update-index", "--add", "--cacheinfo", "160000,"+at+","+f)
	}
	writeFile(t, dir, "added.txt", "two\n")
	writeFile(t, dir, "edited.txt", "two\n")
	if err := os.Remove(filepath.Join(dir, "removed.txt")); err != nil {
		t.Fatal(err)
	}
	if got, want := unhashed(text(t, runDiff, req(t, dir, nil))), unhashed(byGit(t, dir, "diff", "--no-renames", "HEAD")); got != want {
		t.Errorf("the diff is\n%swhere git's is\n%s", got, want)
	}
}

// One HEAD records whose directory is gone is a submodule removed, and one the
// index alone records, with its checkout on disk, a submodule added.
func TestDiffNamesASubmoduleRemovedAndOneAdded(t *testing.T) {
	parent, lib := checkoutWithSubmodule(t)
	at := strings.TrimSpace(byGit(t, lib, "rev-parse", "HEAD"))
	aside := filepath.Join(t.TempDir(), "lib")
	if err := os.Rename(lib, aside); err != nil {
		t.Fatal(err)
	}
	if got, want := text(t, runDiff, req(t, parent, nil)), "submodule lib removed, was "+at[:7]+"\n"; got != want {
		t.Errorf("the diff is\n%swant\n%s", got, want)
	}
	if err := os.Rename(aside, lib); err != nil {
		t.Fatal(err)
	}
	byGit(t, parent, "update-index", "--force-remove", "lib")
	byGit(t, parent, "commit", "-qm", "without lib")
	byGit(t, parent, "update-index", "--add", "--cacheinfo", "160000,"+at+",lib")
	if got, want := text(t, runDiff, req(t, parent, nil)), "submodule lib added at "+at[:7]+"\n"; got != want {
		t.Errorf("the diff is\n%swant\n%s", got, want)
	}
}

// asBumps is a patch git made with each submodule in it named as git.diff names one,
// after the files.
func asBumps(t *testing.T, patch string) string {
	t.Helper()
	var files, bumps strings.Builder
	for _, part := range strings.SplitAfter(strings.ReplaceAll(patch, "\ndiff --git ", "\n\x00diff --git "), "\x00") {
		part = strings.TrimSuffix(part, "\x00")
		if !strings.Contains(part, "Subproject commit ") {
			files.WriteString(part)
			continue
		}
		name, _, _ := strings.Cut(strings.TrimPrefix(part, "diff --git a/"), " ")
		var side [2]plumbing.Hash
		for i, sign := range []string{"\n-", "\n+"} {
			if _, after, found := strings.Cut(part, sign+"Subproject commit "); found {
				side[i] = plumbing.NewHash(after[:40])
			}
		}
		dirty := ""
		if strings.HasSuffix(strings.TrimSpace(part), "-dirty") {
			dirty = "-dirty"
		}
		bumps.WriteString(submoduleLine(name, side[0], side[1]) + dirty + "\n")
	}
	if files.Len() > 0 && bumps.Len() > 0 {
		files.WriteString("\n")
	}
	return files.String() + bumps.String()
}

// A directory with no checkout in it is a submodule at the commit the index records,
// as one is that was cloned and never initialised, and a file HEAD has where the
// submodule is now is deleted. The diff said nothing of a file replaced so, nor of a
// submodule added or moved in the index alone, and of one checked out in place of a
// file, not that the file went.
func TestDiffShowsASubmoduleWithNoCheckoutAsTheIndexHasIt(t *testing.T) {
	parent, lib := checkoutWithSubmodule(t)
	writeFile(t, parent, "replaced.txt", "one\n")
	writeFile(t, parent, "checkedout.txt", "two\n")
	byGit(t, parent, "add", ".")
	byGit(t, parent, "update-index", "--add", "--cacheinfo", "160000,"+strings.Repeat("3", 40)+",unlinked")
	byGit(t, parent, "commit", "-qm", "files")
	at := strings.TrimSpace(byGit(t, parent, "rev-parse", "HEAD"))
	if err := os.RemoveAll(lib); err != nil {
		t.Fatal(err)
	}
	byGit(t, parent, "rm", "-q", "replaced.txt", "checkedout.txt")
	for _, dir := range []string{"lib", "replaced.txt", "added"} {
		if err := os.Mkdir(filepath.Join(parent, dir), 0o755); err != nil {
			t.Fatal(err)
		}
		byGit(t, parent, "update-index", "--add", "--cacheinfo", "160000,"+at+","+dir)
	}
	// And one the index has a file for, over a directory, is no submodule any more.
	blob := strings.TrimSpace(byGit(t, parent, "rev-parse", "HEAD:replaced.txt"))
	byGit(t, parent, "update-index", "--cacheinfo", "100644,"+blob+",unlinked")
	if err := os.Mkdir(filepath.Join(parent, "unlinked"), 0o755); err != nil {
		t.Fatal(err)
	}
	byGit(t, parent, "-c", "protocol.file.allow=always", "submodule", "--quiet", "add",
		filepath.Join(filepath.Dir(parent), "origin"), "checkedout.txt")

	got := unhashed(text(t, runDiff, req(t, parent, nil)))
	if want := asBumps(t, unhashed(byGit(t, parent, "diff", "--no-renames", "HEAD"))); got != want || strings.Count(want, "\nsubmodule ") != 5 {
		t.Errorf("the diff is\n%swhere git's is\n%s", got, want)
	}
}

// A repository with no commit yet has files to diff all the same, and what was
// staged of them is read from it, in a directory or not: git.diff read it through
// the tree of a HEAD that is not there, and panicked.
func TestDiffShowsWhatIsStagedBeforeTheFirstCommit(t *testing.T) {
	dir := t.TempDir()
	byGit(t, dir, "init", "-q", ".")
	for _, f := range []string{"a.txt", "sub/b.txt", "sub/edited.txt"} {
		writeFile(t, dir, f, "one\n")
	}
	byGit(t, dir, "add", ".")
	writeFile(t, dir, "sub/edited.txt", "one\ntwo\n")
	const nothing = "4b825dc642cb6eb9a060e54bf8d69288fbee4904" // the tree of no files, which git knows without holding it
	if got, want := unhashed(text(t, runDiff, req(t, dir, nil))), unhashed(byGit(t, dir, "diff", "--no-renames", nothing)); got != want {
		t.Errorf("the diff is\n%swhere git's is\n%s", got, want)
	}
}

// linksToldAsUnder is a confined request whose surface tells a link's target
// as the MCP bridge tells it: as written where it names a place under root,
// and as leading outside otherwise (plugin.Request.LinkTarget).
func linksToldAsUnder(t *testing.T, root, path string) plugin.Request {
	t.Helper()
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	return guarded(t, root, path).WithSurface(plugin.SurfaceMCP).
		WithLinkTargets(func(dir, target string) string {
			if rel, err := filepath.Rel(resolved, against(dir, target)); err == nil && !climbsOut(rel) {
				return target
			}
			return "a path outside this server's roots"
		})
}

// A link's text is a name, and the worktree diff showed it whatever it named:
// a link inside the root holding a path outside it told an agent confined to
// the root a name outside it, which fs.tree withholds. Over MCP a link whose
// target names a place outside the roots is named, not shown; one naming a
// place under them is diffed by its text, as it is at a terminal.
func TestDiffWorktreeShowsALinkByItsTextOnlyWhereTheCallerMayReadTheName(t *testing.T) {
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret-project-name")
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "a.txt", "a\n", "initial")
	symlink(t, dir, "a.txt", "tracked")
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wt.Add("tracked"); err != nil {
		t.Fatal(err)
	}
	if _, err := wt.Commit("link", &git.CommitOptions{Author: signature()}); err != nil {
		t.Fatal(err)
	}
	symlink(t, dir, secret, "tracked")
	symlink(t, dir, secret, "untracked")
	symlink(t, dir, "a.txt", "inside")

	body := text(t, runDiff, linksToldAsUnder(t, dir, dir))
	if strings.Contains(body, "secret-project-name") {
		t.Errorf("the diff told a name outside the roots:\n%s", body)
	}
	for _, want := range []string{
		"tracked changed, not diffed: a symbolic link to a path outside this server's roots",
		"untracked changed, not diffed: a symbolic link to a path outside this server's roots",
		"+a.txt",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the diff has no %q:\n%s", want, body)
		}
	}
	if body := text(t, runDiff, req(t, dir, nil)); !strings.Contains(body, "+"+secret) {
		t.Errorf("at a terminal, the diff does not show the link's text:\n%s", body)
	}
}

// A patch is told from prose by what it is said to be, whichever way it was asked for.
func TestAPatchIsSaidToBeOne(t *testing.T) {
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "a.txt", "line one\n", "initial")
	writeFile(t, dir, "a.txt", "line two\n")
	for _, values := range []map[string]any{nil, {"commit": "HEAD"}} {
		v, err := runDiff(context.Background(), req(t, dir, values))
		if err != nil {
			t.Fatal(err)
		}
		if got := v.(view.Text).Syntax; got != "diff" {
			t.Errorf("the patch for %v is said to be in %q", values, got)
		}
	}
}
