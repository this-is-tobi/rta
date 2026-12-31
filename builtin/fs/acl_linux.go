package fs

import (
	"context"
	"errors"
	"syscall"

	"golang.org/x/sys/unix"
)

// readLists fills in the access lists of steps, which Linux keeps in an attribute anybody who
// gets to the file may read.
func readLists(_ context.Context, root string, steps []step) error {
	// The largest an attribute can be.
	buf := make([]byte, 64<<10)
	for i, s := range steps {
		if s.leadsTo != "" {
			continue
		}
		n, err := unix.Getxattr(root+s.path, "system.posix_acl_access", buf)
		switch {
		// None is set, or the filesystem has none.
		case errors.Is(err, unix.ENODATA), errors.Is(err, unix.ENOTSUP):
			continue
		case err != nil:
			return err
		}
		list, err := parsePosixList(buf[:n])
		if err != nil {
			return err
		}
		if list != nil {
			steps[i].list = list
		}
	}
	return nil
}

// keptFromAll is "" here: whether a file is marked immutable is told by an open file alone, and
// nothing on the way is opened.
func keptFromAll(*syscall.Stat_t) string { return "" }

func mountedHow(path string) (readOnly, noPrograms bool) {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return false, false
	}
	return st.Flags&unix.ST_RDONLY != 0, st.Flags&unix.ST_NOEXEC != 0
}
