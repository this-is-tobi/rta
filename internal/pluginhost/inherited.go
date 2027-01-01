package pluginhost

import (
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/this-is-tobi/rta/internal/paths"
)

// mostShut is the first descriptor a plugin is not simply started without, and is
// kept from every program rta starts instead. A shell hands on single digits, 63 and
// below for `<(command)`, and 255 for itself; each number up to the highest one costs
// an entry and a close at every start, and the highest may be a billion.
const mostShut = 1024

// onlyWith is the files a plugin is started with beyond the first three: theirs, those
// of the numbers kept, and none where this process holds another that it was itself
// started with. Whoever starts the plugin closes them when it has.
//
// A descriptor outlives the check of the open that made it, so the sandbox has no say
// in one a plugin is born with: `rta ... 9<~/.ssh/id_ed25519` would be a key no rule
// keeps from it, and `<(command)` the output of a program that was meant for rta. Go
// marks what it opens itself to close in every program it starts; what is not marked
// came from whoever started rta.
//
// Shut in the plugin and not marked here, because rta starts and becomes programs of
// the operator's own, which are to have what they were given: `rta kv exec` its
// command, and a kubectl the KUBECONFIG that names one.
func onlyWith(theirs *os.File, kept []int) []*os.File {
	files := []*os.File{theirs}
	for _, fd := range descriptors("/dev/fd") {
		flags, err := unix.FcntlInt(uintptr(fd), unix.F_GETFD, 0)
		if err != nil || flags&unix.FD_CLOEXEC != 0 {
			continue
		}
		if fd >= mostShut {
			unix.CloseOnExec(fd)
			continue
		}
		// No file at a number is that number closed in the program (os.ProcAttr).
		for len(files) <= fd-3 {
			files = append(files, nil)
		}
		// Another descriptor of the same file, since an os.File closes its own. And
		// never in the place of theirs, where a plugin speaks to rta.
		if fd > 3 && slices.Contains(kept, fd) {
			if same, err := unix.FcntlInt(uintptr(fd), unix.F_DUPFD_CLOEXEC, 0); err == nil {
				files[fd-3] = os.NewFile(uintptr(same), fmt.Sprintf("/dev/fd/%d", fd))
			}
		}
	}
	return files
}

// named is the descriptors that args, the arguments of a command line, name as a file:
// /dev/fd/N or /proc/self/fd/N, as an argument or behind the = of one. A shell writes
// `--file <(pg_dump app)` so, and it is the plugin that opens what an input names.
//
// An operator who types that hands the file to the command they type. It goes to the
// process that does the call and to no other (live): a plugin that is asked what it
// declares may be one that nobody approved.
//
// None that rta reads for itself: `rta mcp serve --http --token-file /dev/fd/9` names the
// tokens of its callers, which no plugin may read by any other name (paths.OwnFiles).
func named(args []string) []int {
	var found []int
	for _, arg := range args {
		path := arg[strings.LastIndexByte(arg, '=')+1:]
		number, ok := strings.CutPrefix(path, "/dev/fd/")
		if !ok {
			number, ok = strings.CutPrefix(path, "/proc/self/fd/")
		}
		if fd, err := strconv.Atoi(number); ok && err == nil && fd > 2 && strconv.Itoa(fd) == number && !slices.Contains(paths.OwnFiles(), path) {
			found = append(found, fd)
		}
	}
	return found
}

// descriptors is the descriptors of this process past the first three, as dir lists
// them, which may be too many: where it cannot be read, as in a container with no
// /proc, every number a plugin is started without is one.
func descriptors(dir string) []int {
	var found []int
	entries, err := os.ReadDir(dir)
	for _, e := range entries {
		if fd, err := strconv.Atoi(e.Name()); err == nil && fd > 2 {
			found = append(found, fd)
		}
	}
	if err == nil && len(found) > 0 {
		return found
	}
	for fd := 3; fd < mostShut; fd++ {
		found = append(found, fd)
	}
	return found
}
