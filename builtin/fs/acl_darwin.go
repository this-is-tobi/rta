package fs

import (
	"context"
	"fmt"
	"os/exec"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// readLists fills in the access lists of steps. macOS gives them through a C library alone,
// as identifiers its directory service has the names for, and rta is built without C: `ls -e`
// prints them with the names, in the order it is asked (-f), and starts in a few milliseconds.
func readLists(ctx context.Context, root string, steps []step) error {
	args := []string{"-ldeqf", "--"}
	var asked []int
	for i, s := range steps {
		if s.leadsTo == "" {
			args, asked = append(args, root+s.path), append(asked, i)
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/ls", args...)
	cmd.Env = []string{"LC_ALL=C"}
	out, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("ls -e: %w", err)
	}
	lists, err := parseMacLists(string(out), len(asked))
	if err != nil {
		return err
	}
	for i, list := range lists {
		if list != nil {
			steps[asked[i]].list = list
		}
	}
	return nil
}

func keptFromAll(st *syscall.Stat_t) string {
	switch {
	case st.Flags&unix.SF_RESTRICTED != 0:
		return "macOS keeps it from everybody, root included (System Integrity Protection)"
	case st.Flags&(unix.UF_IMMUTABLE|unix.SF_IMMUTABLE) != 0:
		return "it is marked so that nobody changes it (chflags uchg or schg)"
	}
	return ""
}

func mountedHow(path string) (readOnly, noPrograms bool) {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return false, false
	}
	return st.Flags&unix.MNT_RDONLY != 0, st.Flags&unix.MNT_NOEXEC != 0
}
