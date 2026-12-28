package git

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A clone or a worktree kept inside a checkout and never added was listed file by file, and
// git.diff showed each. git lists it as the one thing it is, however much of a
// repository it is; and one that holds something the index has, or no repository at all,
// file by file. A change of git's about any of it is one this has to follow.
func TestAnUntrackedRepositoryIsOneRowAsInGit(t *testing.T) {
	// Every case runs git many times beside the others, and none is about the time.
	lowerStatusTime(t, time.Minute)
	type step = func(t *testing.T, dir string)
	write := func(name, content string) step {
		return func(t *testing.T, dir string) { writeFile(t, dir, name, content) }
	}
	commit := func(t *testing.T, dir string) {
		byGit(t, dir, "add", ".")
		byGit(t, dir, "commit", "-qm", "one")
	}
	// repository makes one of the directory called name, with one file.
	repository := func(name string) step {
		return func(t *testing.T, dir string) {
			writeFile(t, dir, name+"/f.txt", "one\n")
			byGit(t, filepath.Join(dir, name), "init", "-q")
			commit(t, filepath.Join(dir, name))
		}
	}
	move := func(from, to string) step {
		return func(t *testing.T, dir string) {
			if err := os.Rename(filepath.Join(dir, from), filepath.Join(dir, to)); err != nil {
				t.Fatal(err)
			}
		}
	}
	remove := func(name string) step {
		return func(t *testing.T, dir string) {
			if err := os.RemoveAll(filepath.Join(dir, name)); err != nil {
				t.Fatal(err)
			}
		}
	}
	link := func(to, name string) step {
		return func(t *testing.T, dir string) {
			if err := os.Symlink(to, filepath.Join(dir, name)); err != nil {
				t.Fatal(err)
			}
		}
	}
	mode := func(name string, m os.FileMode) step {
		return func(t *testing.T, dir string) {
			at := filepath.Join(dir, name)
			if err := os.Chmod(at, m); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(at, 0o755) }) //nolint:gosec // for the folder to be removed
		}
	}
	git := func(args ...string) step {
		return func(t *testing.T, dir string) { byGit(t, dir, args...) }
	}
	in := repository("in")
	for name, steps := range map[string][]step{
		"with a commit":                    {in},
		"with none":                        {write("in/f.txt", "one\n"), git("init", "-q", "in")},
		"with nothing in it":               {git("init", "-q", "in")},
		"a worktree":                       {git("worktree", "add", "-q", "in")},
		"whose .git is empty":              {in, remove("in/.git"), func(t *testing.T, dir string) { _ = os.Mkdir(filepath.Join(dir, "in/.git"), 0o755) }},
		"whose .git is a HEAD alone":       {write("in/f.txt", "one\n"), write("in/.git/HEAD", "ref: refs/heads/main\n")},
		"with no HEAD":                     {in, remove("in/.git/HEAD")},
		"whose HEAD is broken":             {in, write("in/.git/HEAD", "broken\n")},
		"whose HEAD is empty":              {in, write("in/.git/HEAD", "")},
		"whose HEAD is no branch":          {in, write("in/.git/HEAD", "ref: heads/main\n")},
		"whose HEAD has no space":          {in, write("in/.git/HEAD", "ref:refs/heads/main\n")},
		"whose HEAD has a tab":             {in, write("in/.git/HEAD", "ref:\t refs/heads/main\n")},
		"whose HEAD is a commit":           {in, write("in/.git/HEAD", strings.Repeat("1", 40)+"\n")},
		"whose HEAD is part of one":        {in, write("in/.git/HEAD", strings.Repeat("1", 39)+"\n")},
		"whose HEAD is a link to a branch": {in, remove("in/.git/HEAD"), link("refs/heads/main", "in/.git/HEAD")},
		"whose HEAD is a link to a file":   {in, move("in/.git/HEAD", "in/.git/H"), link("H", "in/.git/HEAD")},
		"with no refs":                     {in, remove("in/.git/refs")},
		"with no objects":                  {in, remove("in/.git/objects")},
		"whose objects are a file":         {in, remove("in/.git/objects"), write("in/.git/objects", "")},
		"whose .git is a path alone":       {in, move("in/.git", "../in.git"), write("in/.git", "../../in.git\n")},
		"that cannot be read":              {in, mode("in/.git", 0)},
		"whose .git leads to one":          {in, move("in/.git", "../in.git"), write("in/.git", "gitdir: ../../in.git\n")},
		"whose .git leads to one by link":  {in, move("in/.git", "../in.git"), link("../../in.git", "in/.git")},
		"whose .git leads nowhere":         {write("in/f.txt", "one\n"), write("in/.git", "gitdir: ../nowhere\n")},
		"whose .git leads nowhere by link": {write("in/f.txt", "one\n"), link("../nowhere", "in/.git")},
		"whose .git leads nowhere by a whole link": {write("in/f.txt", "one\n"), write("in/.git", "gitdir: ../near/nowhere\n"), func(t *testing.T, dir string) {
			link(dir, "near")(t, dir)
		}},
		"whose .git is too long":          {write("in/f.txt", "one\n"), write("in/.git", "gitdir: "+strings.Repeat("a", maxPointerBytes)+"\n")},
		"whose .git names a long path":    {write("in/f.txt", "one\n"), write("in/.git", "gitdir: "+strings.Repeat("/a", 2500)+"\n")},
		"whose .git has two lines":        {in, move("in/.git", "../in.git"), write("in/.git", "gitdir: ../../in.git\nmore\n")},
		"whose .git names nothing":        {write("in/f.txt", "one\n"), write("in/.git", "gitdir: \n")},
		"whose .git says nothing":         {write("in/f.txt", "one\n"), write("in/.git", "")},
		"whose .git cannot be read":       {write("in/f.txt", "one\n"), write("in/.git", "gitdir: ../nowhere\n"), mode("in/.git", 0)},
		"whose common directory is gone":  {git("worktree", "add", "-q", "in"), write(".git/worktrees/in/commondir", "../../../nowhere\n")},
		"ignored":                         {in, write(".gitignore", "in/\n")},
		"ignored by name":                 {in, write(".gitignore", "in\n")},
		"what is in it ignored":           {in, write(".gitignore", "in/*\n")},
		"which ignores what is in it":     {in, write("in/.gitignore", "*\n")},
		"its files ignored":               {in, write(".gitignore", "*.txt\n")},
		"in an untracked directory":       {repository("un/in")},
		"in one with a file":              {repository("un/in"), write("un/g.txt", "one\n")},
		"in an ignored one":               {repository("un/in"), write(".gitignore", "un/\n")},
		"with another in it":              {in, repository("in/deep")},
		"beside a name that begins as it": {write("in-a/f.txt", "one\n"), write("in.txt", "one\n"), commit, in},
		"with a file that is tracked":     {write("in/t.txt", "one\n"), commit, in},
		"with one tracked further down":   {write("in/deep/t.txt", "one\n"), commit, in, write("in/deep/u.txt", "one\n")},
		"with one tracked and gone":       {write("in/t.txt", "one\n"), commit, in, remove("in/t.txt")},
		"with one taken out of the index": {write("in/t.txt", "one\n"), commit, in, git("rm", "-q", "--cached", "in/t.txt")},
		"taken out of the index itself":   {in, commit, git("rm", "-q", "--cached", "in")},
		"bare":                            {git("init", "-q", "--bare", "in")},
		"bare, whose .git names nothing":  {git("init", "-q", "--bare", "in"), write("in/.git", "gitdir: \n")},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := filepath.Join(t.TempDir(), "top")
			writeFile(t, dir, "a.txt", "one\n")
			byGit(t, dir, "init", "-q")
			commit(t, dir)
			for _, step := range steps {
				step(t, dir)
			}
			want := changedByGit(t, dir)
			for from, r := range map[string]plugin.Request{"a terminal": req(t, dir, nil), "MCP": withBounds(t, filepath.Dir(dir), dir, nil)} {
				if got := porcelain(table(t, runStatus, r)); got != want {
					t.Errorf("from %s the status lists\n%swhere git lists\n%s", from, got, want)
				}
			}
			body := text(t, runDiff, req(t, dir, nil))
			for row := range strings.Lines(want) {
				path, untracked := strings.CutPrefix(strings.TrimSuffix(row, "\n"), "?? ")
				switch {
				case !untracked:
				case strings.HasSuffix(path, "/"):
					said := path + " changed, not diffed: it is a repository of its own, and not tracked\n"
					if !strings.HasPrefix(body, said) && !strings.Contains(body, "\n"+said) || strings.Contains(body, "b/"+path) && !strings.Contains(want, "D  "+path) {
						t.Errorf("the diff does not name %s, and no more of it:\n%s", path, body)
					}
				case !strings.Contains(body, path):
					t.Errorf("the diff does not show %s:\n%s", path, body)
				}
			}
			kv, err := runOverview(context.Background(), req(t, dir, nil))
			if err != nil {
				t.Fatal(err)
			}
			if n := strings.Count(want, "?? "); n > 0 != strings.Contains(pairValue(t, kv, "working tree"), fmt.Sprintf("%d untracked", n)) {
				t.Errorf("the overview says %q, where git lists\n%s", pairValue(t, kv, "working tree"), want)
			}
		})
	}
}

// A diff of one of its files, or of the directory, says why it shows nothing: `no
// changes` would be false of a file that is in no commit.
func TestADiffOfAFileInAnUntrackedRepositoryNamesTheRepository(t *testing.T) {
	dir := t.TempDir()
	byGit(t, dir, "init", "-q", ".")
	writeFile(t, dir, "in/f.txt", "one\n")
	byGit(t, filepath.Join(dir, "in"), "init", "-q", ".")
	// More than is read of them, which would be warned of if they were asked for.
	writeFile(t, dir, "in/.gitattributes", strings.Repeat("#", int(maxIgnoreBytes)+1))
	writeFile(t, dir, "in-a", "one\n")
	writeFile(t, dir, "in-a.txt", "one\n")
	for _, file := range []string{"in", "in/f.txt"} {
		txt, err := diffOf(t, map[string]any{"path": dir, "file": filepath.Join(dir, file)})
		if err != nil {
			t.Fatal(err)
		}
		if txt.Body != "in/ changed, not diffed: it is a repository of its own, and not tracked\n" || strings.Contains(fmt.Sprint(txt.Warnings), "attributes") {
			t.Errorf("the diff of %s is\n%s%v", file, txt.Body, txt.Warnings)
		}
	}
	if body := text(t, runDiff, req(t, dir, map[string]any{"file": filepath.Join(dir, "in-a.txt")})); strings.Contains(body, "in/") || strings.Contains(body, "b/in-a\n") {
		t.Errorf("the diff of another file names it, or a file its name begins as:\n%s", body)
	}
}

// Over MCP a .git that leads out of the roots, which a caller may write, is not looked
// into: the directory is listed whole, its files unnamed, whatever is there, and nothing
// says which.
func TestAnUntrackedRepositoryIsNotLookedForOutsideTheRoots(t *testing.T) {
	outside := secretRepo(t)
	for name, plant := range map[string]func(t *testing.T, in, to string){
		"by a file": func(t *testing.T, in, to string) { writeFile(t, in, ".git", "gitdir: "+to+"\n") },
		"by a link": func(t *testing.T, in, to string) {
			if err := os.Symlink(to, filepath.Join(in, ".git")); err != nil {
				t.Fatal(err)
			}
		},
		"by its common directory": func(t *testing.T, in, to string) {
			writeFile(t, in, ".git/HEAD", "ref: refs/heads/main\n")
			writeFile(t, in, ".git/commondir", to+"\n")
		},
		"by its objects": func(t *testing.T, in, to string) {
			writeFile(t, in, ".git/HEAD", "ref: refs/heads/main\n")
			writeFile(t, in, ".git/refs/heads/main", "")
			if err := os.Symlink(to, filepath.Join(in, ".git", "objects")); err != nil {
				t.Fatal(err)
			}
		},
	} {
		for _, to := range []string{filepath.Join(outside, ".git"), filepath.Join(outside, "nowhere")} {
			t.Run(name+" to "+filepath.Base(to), func(t *testing.T) {
				dir := t.TempDir()
				byGit(t, dir, "init", "-q", ".")
				writeFile(t, dir, "in/f.txt", "one\n")
				plant(t, filepath.Join(dir, "in"), to)
				for name, h := range map[string]plugin.Handler{"status": runStatus, "diff": runDiff} {
					v, err := h(context.Background(), withBounds(t, dir, dir, nil))
					if err != nil {
						t.Fatalf("%s: %v", name, err)
					}
					if said := fmt.Sprintf("%+v", v); !strings.Contains(said, "in/") || strings.Contains(said, "f.txt") || strings.Contains(said, outside) {
						t.Errorf("%s names what is in it, or where it leads, or nothing: %s", name, said)
					}
				}
			})
		}
	}
}

// Nor is a directory of rta's own state told from one that is not there, by a link to it in
// place of what a repository holds.
func TestAnUntrackedRepositoryTellsNothingOfTheStateOfRta(t *testing.T) {
	root := realPath(t.TempDir())
	data := filepath.Join(root, "data")
	stateAt(t, data, "keep")
	for _, name := range []string{"refs", "objects", "commondir", ""} {
		dir := filepath.Join(root, "top"+name)
		writeFile(t, dir, "in/f.txt", "one\n")
		byGit(t, dir, "init", "-q")
		byGit(t, filepath.Join(dir, "in"), "init", "-q")
		link := filepath.Join(dir, "in", ".git", name)
		if err := os.RemoveAll(link); err != nil {
			t.Fatal(err)
		}
		thing := filepath.Join(data, "thing"+name)
		// Not by the whole path, which is not followed from a root wherever it leads.
		to, err := filepath.Rel(filepath.Dir(link), thing)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(to, link); err != nil {
			t.Fatal(err)
		}
		status := func() string { return porcelain(table(t, runStatus, withBounds(t, root, dir, nil))) }
		without := status()
		if err := os.Mkdir(thing, 0o750); err != nil {
			t.Fatal(err)
		}
		if with := status(); with != without {
			t.Errorf("by its .git/%s: %q where the directory is there, and %q where it is not", name, with, without)
		}
	}
}

// A pipe in place of a file of the repository is read for as long as somebody writes to it,
// which no deadline ends.
func TestAPipeInAnUntrackedRepositoryIsNotReadFrom(t *testing.T) {
	for _, name := range []string{"HEAD", "commondir"} {
		dir := t.TempDir()
		writeFile(t, dir, "in/f.txt", "one\n")
		byGit(t, dir, "init", "-q")
		byGit(t, filepath.Join(dir, "in"), "init", "-q")
		pipe := filepath.Join(dir, "in", ".git", name)
		if err := os.RemoveAll(pipe); err != nil {
			t.Fatal(err)
		}
		if err := mkfifo(pipe); err != nil {
			t.Fatal(err)
		}
		writer, err := os.OpenFile(pipe, os.O_RDWR, 0)
		if err != nil {
			t.Fatal(err)
		}
		answered := make(chan error, 1)
		go func() {
			_, err := runStatus(context.Background(), withBounds(t, dir, dir, nil))
			answered <- err
		}()
		select {
		case err := <-answered:
			if err != nil {
				t.Errorf("%s: %v", name, err)
			}
		case <-time.After(20 * time.Second):
			t.Errorf("%s: the status still reads from the pipe", name)
		}
		_ = writer.Close()
	}
}

// A path no system opens is not put to the gate, which asks the disk about each part of it.
func TestAPathTooLongForAnySystemIsNotAskedOfTheGate(t *testing.T) {
	dir := realPath(t.TempDir())
	byGit(t, dir, "init", "-q")
	writeFile(t, dir, "in/f.txt", "one\n")
	long := dir + strings.Repeat("/a", maxNamedPath/2)
	for name, plant := range map[string]func(){
		".git": func() { writeFile(t, dir, "in/.git", "gitdir: "+long+"\n") },
		"commondir": func() {
			writeFile(t, dir, "in/.git", "gitdir: ../elsewhere\n")
			writeFile(t, dir, "elsewhere/HEAD", "ref: refs/heads/main\n")
			writeFile(t, dir, "elsewhere/commondir", long+"\n")
		},
	} {
		plant()
		longest := 0
		r := withBounds(t, dir, dir, nil)
		confine := r.Confine
		r = r.WithConfinement(func(field, path string) (string, *view.Error) {
			longest = max(longest, len(path))
			return confine(field, path)
		})
		if got := porcelain(table(t, runStatus, r)); !strings.Contains(got, "in/f.txt") || longest >= maxNamedPath {
			t.Errorf("by its %s: the gate is asked of %d bytes, and the status lists\n%s", name, longest, got)
		}
	}
}
