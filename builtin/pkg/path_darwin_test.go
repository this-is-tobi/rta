package pkg

import (
	"testing"

	"golang.org/x/sys/unix"

	"github.com/this-is-tobi/rta/pkg/view"
)

// **A folder the system lets nobody write is nobody's way in, whatever its mode says.** macOS
// keeps one of its own at 0777 above a folder it puts on everybody's $PATH, and every Mac's page
// opened with a failure nobody could do anything about.
func TestAFolderTheSystemKeepsFromEverybody(t *testing.T) {
	h := newHost(t, "darwin")
	dir := h.folder("f", 0o777)
	h.sets("f")
	status := func() string { return h.page(false)["folders"].(view.Table).Rows[0][3] }
	if got, want := status(), "fail — every account can write in "+dir; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if err := unix.Chflags(dir, unix.UF_IMMUTABLE); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = unix.Chflags(dir, 0) })
	if got := status(); got != "ok" {
		t.Errorf("a folder nobody can write is %q, want ok", got)
	}
}
