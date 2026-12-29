package git

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-git/go-billy/v5"
	"github.com/go-git/go-billy/v5/osfs"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

// grow makes path size bytes long, as a sparse file where the filesystem
// keeps one: what planting one costs its writer.
func grow(t *testing.T, path string, size int64) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(size); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

// go-git reads a repository's config, index, HEAD and packed-refs whole, or
// decodes the whole of them into memory, on every capability, and nothing
// bounded them: a sparse config of three gigabytes, which costs no disk,
// cost one git.config 7.2 GiB, and a planted index cost git.status 9.2 GiB.
// Past its bound each is refused by name, before anything reads it, on the
// capabilities that read objects and on the ones that do not.
func TestAFileGoGitReadsWholeIsRefusedPastItsBound(t *testing.T) {
	for name, limit := range map[string]int64{
		"config": maxConfigBytes, "index": maxIndexBytes, "packed-refs": maxPackedRefsBytes, "HEAD": maxPointerBytes,
	} {
		t.Run(name, func(t *testing.T) {
			dir, repo := testRepo(t)
			commitFile(t, repo, dir, "a.txt", "v1\n", "initial")
			grow(t, filepath.Join(dir, ".git", name), limit+1)
			for capability, run := range map[string]plugin.Handler{"git.status": runStatus, "git.config": runConfig} {
				_, err := run(context.Background(), req(t, dir, nil))
				if code := errCode(err); code != "git.repository.toolarge" {
					t.Errorf("%s over a %s past its bound: %q, want git.repository.toolarge", capability, name, code)
				}
			}
		})
	}
}

// The index of a pack is read into memory whole, each time a repository is opened to read an
// object, and one that is sparse costs its writer nothing. They are held to a bound together,
// since a repository has as many as whoever wrote it likes.
func TestTheIndexesOfThePacksAreHeldToABoundTogether(t *testing.T) {
	for name, sizes := range map[string][]int64{
		"one": {maxPackIndexBytes + 1}, "many": {maxPackIndexBytes / 2, maxPackIndexBytes / 2, 2},
	} {
		t.Run(name, func(t *testing.T) {
			dir, repo := testRepo(t)
			commitFile(t, repo, dir, "a.txt", "v1\n", "initial")
			byGit(t, dir, "repack", "-q", "-a", "-d")
			pack := filepath.Join(dir, ".git", "objects", "pack")
			for i, size := range sizes {
				grow(t, filepath.Join(pack, "pack-"+strings.Repeat(string(rune('a'+i)), 40)+".idx"), size)
			}
			for _, r := range []plugin.Request{
				req(t, dir, nil).WithSurface(plugin.SurfaceCLI), guarded(t, dir, dir).WithSurface(plugin.SurfaceMCP),
			} {
				for capability, run := range map[string]plugin.Handler{"git.status": runStatus, "git.overview": runOverview} {
					_, err := run(context.Background(), r)
					if errCode(err) != "git.repository.toolarge" || !strings.Contains(err.Error(), "the indexes of its packs are ") {
						t.Errorf("%v: %s = %v, want the indexes refused", r.Surface(), capability, err)
					}
				}
			}
		})
	}
}

// Packs that cannot be listed are said to be that: every object in them was "not found".
func TestPacksThatMayNotBeReadAreNotLostObjects(t *testing.T) {
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "a.txt", "v1\n", "initial")
	byGit(t, dir, "repack", "-q", "-a", "-d")
	closed(t, filepath.Join(dir, ".git", "objects", "pack"))
	_, err := runStatus(context.Background(), req(t, dir, nil))
	if errCode(err) != "git.objects.unreadable" || !strings.HasSuffix(err.Error(), "reading objects/pack: permission denied") {
		t.Errorf("git.status = %v, want why the packs are not read", err)
	}
}

// And one is refused by the open as well, for one that has grown since it was listed, and
// says what size it is, by which go-git tells that the file cannot hold what it says it does.
func TestAnIndexOfAPackSaysItsSizeAndIsHeldToTheBound(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "objects/pack/pack-a.idx", "index")
	grow(t, filepath.Join(dir, "objects", "pack", "pack-b.idx"), maxPackIndexBytes+1)
	files := gitFiles(hostFilesAt(dir))
	if _, err := files.Open("objects/pack/pack-b.idx"); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Errorf("one past the bound = %v, want it refused", err)
	}
	f, err := files.Open("objects/pack/pack-a.idx")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	s, ok := f.(interface{ Stat() (os.FileInfo, error) })
	if !ok {
		t.Fatalf("a %T does not say its size", f)
	}
	if info, err := s.Stat(); err != nil || info.Size() != 5 {
		t.Errorf("its size = %v, %v, want 5", info, err)
	}
}

// A working tree's .gitmodules is read whole by go-git's status, and parsed
// as config, and it is a file any commit can carry: one made sparse at 768 MiB
// cost one git.status 2.9 GiB. Past the config's bound it is refused by name
// before anything reads it, and the open reads no further than the bound.
func TestAGitmodulesPastTheConfigsBoundIsRefused(t *testing.T) {
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "a.txt", "v1\n", "initial")
	writeFile(t, dir, ".gitmodules", "[submodule \"x\"]\n\tpath = x\n\turl = ../x\n")
	for capability, run := range map[string]plugin.Handler{"git.status": runStatus, "git.diff": runDiff} {
		if _, err := run(context.Background(), req(t, dir, nil)); err != nil {
			t.Fatalf("%s over a .gitmodules within its bound: %v", capability, err)
		}
	}

	worktree := regularFiles{Filesystem: osfs.New(dir)}
	f, err := worktree.Open(".gitmodules")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	grow(t, filepath.Join(dir, ".gitmodules"), maxConfigBytes+1)
	if _, err := io.ReadAll(f); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Errorf("a .gitmodules grown past its bound after the open was read: %v", err)
	}
	for capability, run := range map[string]plugin.Handler{"git.status": runStatus, "git.diff": runDiff} {
		_, err := run(context.Background(), req(t, dir, nil))
		if code := errCode(err); code != "git.repository.toolarge" || !strings.Contains(err.Error(), ".gitmodules") {
			t.Errorf("%s over a .gitmodules past its bound: %v, want git.repository.toolarge naming it", capability, err)
		}
	}
}

// Each line of a config is looked up among the sections before it, so a file well
// within its size, of forty thousand sections, cost seconds and one of the size
// minutes, .gitmodules among them, which any commit can carry. Past the bound it is
// refused by name, wherever it is read; a config of ten thousand branches is read.
func TestAConfigOfMoreSectionsThanThisReadsIsRefused(t *testing.T) {
	machineConfig(t, "")
	sections := func(n int) string { return strings.Repeat("[a \"b\"]\nx\n", n) }
	const many = 20_000
	for name, c := range map[string]struct {
		run          plugin.Handler
		before, code string
	}{
		".git/config": {runConfig, "[core]\n\tbare = false\n", "git.repository.toolarge"},
		".gitmodules": {runStatus, "", "git.repository.toolarge"},
		".git/more":   {runConfig, "", "git.config.failed"},
	} {
		dir, repo := testRepo(t)
		commitFile(t, repo, dir, "a.txt", "v1\n", "initial")
		if name == ".git/more" {
			writeFile(t, dir, ".git/config", "[core]\n\tbare = false\n[include]\n\tpath = more\n")
		}
		writeFile(t, dir, name, c.before+sections(many))
		_, err := c.run(context.Background(), req(t, dir, nil))
		if code := errCode(err); code != c.code || !strings.Contains(err.Error(), filepath.Base(name)) ||
			!strings.Contains(err.Error(), "more sections and lines than this reads of one file") {
			t.Errorf("%s of %d sections: %v, want %s naming it", name, many, err, c.code)
		}
	}

	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "a.txt", "v1\n", "initial")
	config, err := os.ReadFile(filepath.Join(dir, ".git", "config"))
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, ".git/config", string(config)+strings.Repeat("[branch \"b\"]\n\tremote = origin\n", 9_000))
	if _, err := runStatus(context.Background(), req(t, dir, nil)); err != nil {
		t.Errorf("a config of nine thousand branches: %v", err)
	}
}

// The open refuses the same files again and reads no further than the
// bound, whatever the file has become by the time it is read: the check
// before the open looks at a name, and a name can be swapped. A working
// tree's own file named config is somebody's file, and is read whole.
func TestAFileGoGitReadsWholeIsReadNoFurtherThanItsBound(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "config", "[core]\n")
	gitDir := regularFiles{Filesystem: osfs.New(dir), gitDir: true}
	f, err := gitDir.Open("config")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	grow(t, filepath.Join(dir, "config"), maxConfigBytes+10)
	if _, err := io.ReadAll(f); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Errorf("a config grown past its bound after the open was read: %v", err)
	}
	if _, err := gitDir.Open("config"); err == nil {
		t.Error("a config past its bound was opened")
	}

	worktree := regularFiles{Filesystem: osfs.New(dir)}
	g, err := worktree.Open("config")
	if err != nil {
		t.Fatalf("a working tree's file named config was refused: %v", err)
	}
	defer func() { _ = g.Close() }()
	if b, err := io.ReadAll(g); err != nil || int64(len(b)) != maxConfigBytes+10 {
		t.Errorf("a working tree's file named config was not read whole: %d bytes, %v", len(b), err)
	}
}

// The operator's own config files are read with the same reader, whole, and
// are held to the same bound.
func TestAMachineConfigPastTheBoundIsRefused(t *testing.T) {
	home := machineConfig(t, "")
	grow(t, filepath.Join(home, ".gitconfig"), maxConfigBytes+1)
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "a.txt", "v1\n", "initial")
	_, err := runConfig(context.Background(), req(t, dir, nil))
	if code := errCode(err); code != "git.config.failed" || !strings.Contains(err.Error(), "larger than") {
		t.Errorf("git.config over a ~/.gitconfig past the bound: %v, want git.config.failed saying why", err)
	}
}

// config.worktree is read whole too, and only where the repository's config
// asks git to read it, so its bound is met where it is read: a git.config
// fails naming it, and a repository whose config does not ask is not
// refused for it.
func TestAWorktreeConfigPastTheBoundFailsTheCallThatReadsIt(t *testing.T) {
	machineConfig(t, "")
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "a.txt", "v1\n", "initial")
	grow(t, filepath.Join(dir, ".git", "config.worktree"), maxConfigBytes+1)
	if _, err := runConfig(context.Background(), req(t, dir, nil)); err != nil {
		t.Fatalf("a config.worktree git does not read failed git.config: %v", err)
	}
	writeFile(t, dir, ".git/config", "[core]\n\trepositoryformatversion = 0\n\tbare = false\n"+
		"[extensions]\n\tworktreeConfig = true\n")
	_, err := runConfig(context.Background(), req(t, dir, nil))
	if code := errCode(err); code != "git.config.failed" || !strings.Contains(err.Error(), "larger than") {
		t.Errorf("git.config over a config.worktree past the bound: %v, want git.config.failed saying why", err)
	}
}

// nameSwappedBack is a filesystem whose look at any name finds regular, a
// regular file: what a caller who swapped a pipe in for the open, and the
// file back straight after it, leaves the name saying to a look that follows
// the open.
type nameSwappedBack struct {
	billy.Filesystem
	regular os.FileInfo
}

func (n nameSwappedBack) Stat(string) (os.FileInfo, error) { return n.regular, nil }

// What the repository's filesystem opened is judged by the open file's own
// Stat, not by a look at its name after the open: a pipe opened in HEAD's
// place, with the file put back before the look, was read as the file —
// non-blocking, and holding the call for as long as anything held the pipe's
// other end. Under a root the open file can say what it is (rootFile), and
// it is asked.
func TestWhatTheRepositorysFilesystemOpenedIsJudgedByTheOpenFile(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "real", "ref: refs/heads/main\n")
	if err := mkfifo(filepath.Join(dir, "HEAD")); err != nil {
		t.Fatal(err)
	}
	regular, err := os.Stat(filepath.Join(dir, "real"))
	if err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	under := rootFiles{dir: boundDir{path: dir, root: root}, files: &repoFiles{}}
	gitDir := regularFiles{Filesystem: nameSwappedBack{Filesystem: under, regular: regular}, gitDir: true}
	f, err := gitDir.Open("HEAD")
	if err == nil {
		_ = f.Close()
		t.Fatal("a pipe was opened as the regular file its name said it was after the open")
	}
	if !errors.Is(err, errNotAFile) {
		t.Errorf("err = %v, want errNotAFile", err)
	}
}
