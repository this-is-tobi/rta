package git

import (
	"context"
	"errors"
	iofs "io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/go-git/go-billy/v5"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

// comeAndGo makes files beside the ones in dir and takes them away again, until the test
// is over, as a build, an editor and git itself do.
func comeAndGo(t *testing.T, dir string) {
	t.Helper()
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			name := filepath.Join(dir, "tmp-"+string(rune('a'+i%26)))
			if err := os.WriteFile(name, nil, 0o600); err != nil {
				t.Error(err)
				return
			}
			if err := os.Remove(name); err != nil {
				t.Error(err)
				return
			}
		}
	}()
	t.Cleanup(func() {
		close(stop)
		<-stopped
	})
}

// **A status beside a build said that every file of the project was deleted.** A listing is
// the names of a directory and then each one's information, and one that has gone by then
// failed the whole of it as a directory that is not there, which go-git reads as one with
// nothing in it.
func TestAFileThatGoesWhileItIsListedTakesNoOtherWithIt(t *testing.T) {
	dir, repo := testRepo(t)
	for i := range 200 {
		writeFile(t, dir, "f"+string(rune('a'+i/26))+string(rune('a'+i%26))+".txt", "x\n")
	}
	commitFile(t, repo, dir, ".gitignore", "tmp-*\n", "initial")
	byGit(t, dir, "add", "-A")
	byGit(t, dir, "commit", "-q", "-m", "files")
	comeAndGo(t, dir)
	for _, r := range []plugin.Request{
		req(t, dir, nil).WithSurface(plugin.SurfaceCLI), guarded(t, dir, dir).WithSurface(plugin.SurfaceMCP),
	} {
		for range 25 {
			if tbl := table(t, runStatus, r); len(tbl.Rows) != 0 {
				t.Fatalf("%v: %d files changed in a tree nobody touched, the first %v", r.Surface(), len(tbl.Rows), tbl.Rows[0])
			}
		}
	}
}

// goneOnce is a filesystem whose listing fails as one of a directory that held an entry
// which has gone.
type goneOnce struct{ billy.Filesystem }

func (goneOnce) ReadDir(name string) ([]os.FileInfo, error) {
	return nil, &iofs.PathError{Op: "lstat", Path: name + "/gone", Err: iofs.ErrNotExist}
}

// What is still there is listed, in the order any listing has, and a directory that is not
// there is still not there.
func TestAListingIsOfWhatIsStillThere(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "sub/b.txt", "b\n")
	writeFile(t, dir, "sub/a.txt", "a\n")
	files := hostFilesAt(dir)
	files.Filesystem = goneOnce(files)

	infos, err := files.ReadDir("sub")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, info := range infos {
		names = append(names, info.Name())
	}
	if want := []string{"a.txt", "b.txt"}; !slices.Equal(names, want) {
		t.Errorf("listed %v, want %v", names, want)
	}
	if _, err := files.ReadDir("nowhere"); !errors.Is(err, iofs.ErrNotExist) {
		t.Errorf("a directory that is not there = %v, want it not there", err)
	}
}

// A link that leads out of the directory lists nothing of where it leads, as before.
func TestAListingThroughALinkStaysInTheDirectory(t *testing.T) {
	outside, dir := t.TempDir(), t.TempDir()
	writeFile(t, outside, "secret.txt", "s\n")
	if err := os.Symlink(outside, filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	if infos, err := hostFilesAt(dir).ReadDir("link"); err == nil {
		t.Errorf("listed %d entries of a directory outside", len(infos))
	}
}

// The files of a directory opened from another are listed in the same way: the store of a
// submodule and of a worktree is opened so.
func TestAListingBelowIsOfWhatIsStillThereToo(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "below/sub/a.txt", "a\n")
	below, err := hostFilesAt(dir).Chroot("below")
	if err != nil {
		t.Fatal(err)
	}
	files, ok := below.(hostFiles)
	if !ok {
		t.Fatalf("below is a %T", below)
	}
	files.Filesystem = goneOnce(files)
	if infos, err := files.ReadDir("sub"); err != nil || len(infos) != 1 || infos[0].Name() != "a.txt" {
		t.Errorf("listed %v, %v, want a.txt alone", infos, err)
	}
}

// A lock git left behind when it was stopped, or holds while it writes, is no branch to
// it, and nor is a file somebody's file manager put there. Read as one, an empty lock
// failed git.branches until it was taken away, and one with a commit in it was a branch.
func TestWhatIsBesideTheRefsAndNoRefIsNotReadAsOne(t *testing.T) {
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "a.txt", "v1\n", "initial")
	byGit(t, dir, "branch", "other")
	byGit(t, dir, "update-ref", "refs/remotes/origin/main", "HEAD")
	head := byGit(t, dir, "rev-parse", "HEAD")
	for name, content := range map[string]string{
		"refs/heads/other.lock": "", "refs/heads/new.lock": head, "refs/heads/.DS_Store": "\x00\x01",
		"refs/remotes/origin/HEAD.lock": "", "refs/heads/dir.lock/in": head,
	} {
		writeFile(t, dir, ".git/"+name, content)
	}
	for _, r := range []plugin.Request{
		req(t, dir, nil).WithSurface(plugin.SurfaceCLI), guarded(t, dir, dir).WithSurface(plugin.SurfaceMCP),
	} {
		tbl := table(t, runBranches, r)
		var names []string
		for _, row := range tbl.Rows {
			names = append(names, row[0])
		}
		slices.Sort(names)
		want := strings.Fields(byGit(t, dir, "for-each-ref", "--format=%(refname:short)", "refs/heads"))
		if !slices.Equal(names, want) {
			t.Errorf("%v: the branches are %v, git's %v", r.Surface(), names, want)
		}
		if _, err := runOverview(context.Background(), r); err != nil {
			t.Errorf("%v: the overview: %v", r.Surface(), err)
		}
	}
}

// A ref with nothing in it, as a machine that lost its power may leave one, is a fault to
// say, by the name of the file that has it.
func TestAnEmptyRefIsNamed(t *testing.T) {
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "a.txt", "v1\n", "initial")
	writeFile(t, dir, ".git/refs/heads/broken", "")
	_, err := runBranches(context.Background(), req(t, dir, nil))
	if err == nil || !strings.Contains(err.Error(), "refs/heads/broken") || !strings.Contains(err.Error(), "empty") {
		t.Errorf("git.branches = %v, want the empty ref named", err)
	}
}

// goneOnceOpened is a filesystem whose files are taken away as they are opened, before
// they are looked at by name.
type goneOnceOpened struct{ billy.Filesystem }

func (f goneOnceOpened) OpenFile(name string, flag int, perm os.FileMode) (billy.File, error) {
	file, err := f.Filesystem.OpenFile(name, flag, perm)
	if err == nil {
		err = f.Remove(name)
	}
	return file, err
}

// A branch deleted while the others are read is one that is not there, which go-git passes
// over only where the error says so itself.
func TestAFileThatGoesAsItIsOpenedIsNotThere(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "refs/heads/a", "x\n")
	_, err := regularFiles{Filesystem: goneOnceOpened{hostFilesAt(dir)}, gitDir: true}.Open("refs/heads/a")
	if !os.IsNotExist(err) {
		t.Errorf("a file taken away as it was opened = %v, want it not there", err)
	}
}

// goneEntry is an entry of a listing that has gone since.
type goneEntry struct{ os.DirEntry }

func (goneEntry) Info() (os.FileInfo, error) {
	return nil, &iofs.PathError{Op: "lstat", Path: "gone", Err: iofs.ErrNotExist}
}

// deniedEntry is one whose information may not be read.
type deniedEntry struct{ os.DirEntry }

func (deniedEntry) Info() (os.FileInfo, error) {
	return nil, &iofs.PathError{Op: "lstat", Path: "denied", Err: iofs.ErrPermission}
}

// An entry that cannot be described for any other reason is not one that has gone.
func TestOnlyWhatHasGoneIsLeftOutOfAListing(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.txt", "a\n")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	infos, err := infosOf([]os.DirEntry{goneEntry{}, entries[0]})
	if err != nil || len(infos) != 1 || infos[0].Name() != "a.txt" {
		t.Errorf("infosOf = %v, %v, want a.txt alone", infos, err)
	}
	if _, err := infosOf([]os.DirEntry{deniedEntry{}, entries[0]}); !errors.Is(err, iofs.ErrPermission) {
		t.Errorf("an entry that may not be read = %v, want why", err)
	}
}
