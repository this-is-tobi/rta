package fs

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

// **What is worked out from a mode and a list is what the kernel does with them.** Asked here
// of the account the test runs as, which macOS holds to a list although it owns the file; for
// every other account the same rules are all there is.
func TestTheRulesAreTheKernels(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root is held to no list")
	}
	me := self()
	mine, group := "user:"+me.name, "group:"+groupName(os.Getegid())
	h := newTree(t)
	h.looker = looker{root: h.root, self: me, owner: ownerName, group: groupName, lists: readLists, mounted: mountedHow}
	var paths []string
	for i, c := range []struct {
		mode fs.FileMode
		// list are entries in their order, the first one deciding.
		list []string
	}{
		{0o644, nil},
		{0o077, nil},
		{0o000, []string{mine + " allow read"}},
		{0o777, []string{mine + " deny write"}},
		{0o000, []string{group + " allow read,execute"}},
		{0o777, []string{"group:everyone deny read"}},
		{0o000, []string{mine + " deny read", group + " allow read,write"}},
		{0o000, []string{mine + " allow read", "group:everyone deny read,write"}},
		{0o777, []string{"group:everyone deny delete,append"}},
		{0o777, []string{"user:root deny read,write,execute"}},
		{fs.ModeDir, []string{mine + " allow list,search"}},
		{fs.ModeDir | 0o777, []string{"group:everyone deny add_file"}},
		{fs.ModeDir | 0o777, []string{mine + " deny list,search,add_file,file_inherit,directory_inherit,only_inherit"}},
	} {
		path := fmt.Sprintf("/%d", i)
		if c.mode.IsDir() {
			h.folder(path, c.mode)
		} else {
			h.file(path, c.mode)
		}
		for n, entry := range c.list {
			if out, err := exec.Command("/bin/chmod", "+a#", fmt.Sprint(n), entry, h.root+path).CombinedOutput(); err != nil {
				t.Fatalf("%s on %s: %v: %s", entry, path, err, out)
			}
		}
		t.Cleanup(func() { _ = exec.Command("/bin/chmod", "-N", h.root+path).Run() })
		paths = append(paths, path+" "+c.mode.String()+" "+strings.Join(c.list, "; "))
	}
	for _, about := range paths {
		path, _, _ := strings.Cut(about, " ")
		way, err := h.walk(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := readLists(context.Background(), h.root, way); err != nil {
			t.Fatal(err)
		}
		for _, want := range []right{mayRead, mayWrite, mayRun} {
			ok, why := h.decide(way[len(way)-1], me, want)
			if kernel := unix.Access(h.root+path, uint32(want)); ok != (kernel == nil) {
				t.Errorf("%s, right %d: %q, and the kernel says %v", about, want, why, kernel)
			}
		}
	}
}

// The way to a file is not in the order of the alphabet, which is the one ls has of its own.
func TestAListIsOfTheFolderItIsOn(t *testing.T) {
	h := newTree(t)
	h.folder("/a", 0o755)
	h.file("/a/file", 0o644)
	h.folder("/z", 0o755)
	h.link("/a/file", "/z/link")
	if out, err := exec.Command("/bin/chmod", "+a", "group:everyone allow list", h.root+"/z").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	way, err := h.walk("/z/link")
	if err != nil {
		t.Fatal(err)
	}
	if err := readLists(context.Background(), h.root, way); err != nil {
		t.Fatal(err)
	}
	for _, s := range way {
		if listed := s.list != nil; listed != (s.path == "/z") {
			t.Errorf("%s: has a list is %v", s.path, listed)
		}
	}
}

// A file marked immutable is written by nobody, root included, and its mode says nothing of it.
func TestAFileThatIsMarkedImmutable(t *testing.T) {
	h := newTree(t)
	h.file("/f", 0o666)
	if err := unix.Chflags(h.root+"/f", unix.UF_IMMUTABLE); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = unix.Chflags(h.root+"/f", 0) })
	lines, _ := h.asks("/f", account{name: "root"})
	if want := "no — it is marked so that nobody changes it (chflags uchg or schg)"; lines["write"] != want || lines["read"] != "yes — root may" {
		t.Errorf("read %q and write %q, want the second %q", lines["read"], lines["write"], want)
	}
}
