package fs

import (
	"context"
	"errors"
	"testing"

	"golang.org/x/sys/unix"
)

// A list is read from where the kernel keeps it, and a file without one has none.
func TestAListIsReadFromItsAttribute(t *testing.T) {
	h := newTree(t)
	h.file("/with", 0o640)
	h.file("/without", 0o640)
	raw := posix("owner::rw-", "u:mate:rw-", "group::r--", "mask::rw-", "other::---")
	if err := unix.Setxattr(h.root+"/with", "system.posix_acl_access", raw, 0); errors.Is(err, unix.ENOTSUP) {
		t.Skip("the temporary folder is on a filesystem without access lists")
	} else if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{"/with": "rw-", "/without": "---"} {
		way, err := h.walk(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := readLists(context.Background(), h.root, way); err != nil {
			t.Fatal(err)
		}
		last := way[len(way)-1]
		last.uid = owner
		if got := rightsOf(last, who(mate)); got != want {
			t.Errorf("%s: an account its list names may %s, want %s", path, got, want)
		}
		if listed := last.list != nil; listed != (path == "/with") {
			t.Errorf("%s: has a list is %v", path, listed)
		}
	}
}
