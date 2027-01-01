package pluginhost

import (
	"os"
	"slices"
	"strings"
	"unsafe"
)

// BlankStartEnvironment overwrites, in this process's own memory, the values of
// the variables rta was started with and a plugin is not given (handedOver).
//
// The kernel shows every program of the same user the environment another one
// was started with, and it reads it from that program's memory: `sysctl
// kern.procargs2` on macOS, /proc/<pid>/environ on Linux. A plugin is a child
// of rta, so it would find there all that the filter in env.go holds back. No rule
// of the macOS sandbox stops that read. On Linux HardenSelf does for a process
// without privilege, and this is what holds for one that has some.
//
// Nothing of rta loses a value by it. Go copies the environment as it starts,
// so os.Getenv, os.Environ and the programs rta starts go on as before. What
// the C library of macOS reads by itself is among the variables a plugin is
// given too (TZ, LC_*, TMPDIR), or its resolver's (resolverEnv), and those are
// left alone.
//
// It is called once, by main, before anything is started and before anything
// changes os.Args or the environment. Other programs of the user are out of its
// reach: the shell or the client that started rta shows what it was started
// with as it did before.
func BlankStartEnvironment() { blankStart(os.Args, os.Environ(), startEnd()) }

// resolverEnv is what the resolver of macOS reads by itself, from that memory: the
// domains a name is looked up in, its options and the names it has others for. They are
// no plugin's to be given and no secret, and blanked, rta would find other hosts.
var resolverEnv = []string{"LOCALDOMAIN", "RES_OPTIONS", "HOSTALIASES"}

// mostGiven is more than either system passes to a program, its arguments and its
// environment together: 6 MiB on Linux, 1 MiB on macOS.
const mostGiven = 8 << 20

// blankStart is BlankStartEnvironment for the arguments and the environment this
// process was started with and the address that memory ends before (startEnd), and
// reports whether it found them.
//
// Go has no name for that memory. It lies behind the arguments, though, which
// os.Args points into where the environment is a copy: both systems put the
// strings of the one right behind those of the other, each with a zero at its
// end. So they are walked from there, and each is the next that Go has, or one that
// Go has dropped: an empty one, or one whose name an earlier one had, and nobody is
// given the value of that. Anything else ends the walk, and no byte is written
// unless all that Go has were found before it. Arguments that somebody replaced are
// elsewhere, and nothing is read there.
//
// The checks a race build makes of pointers are off in here and in textAt: they
// hold one to the Go allocation it came from, and this memory is none.
//
//go:nocheckptr
func blankStart(args, environ []string, end uintptr) bool {
	if len(args) == 0 {
		return false
	}
	last := args[len(args)-1]
	at := unsafe.Add(unsafe.Pointer(unsafe.StringData(last)), len(last)) //nolint:gosec // only read, and compared, until all of it matched
	if left := end - uintptr(at); left == 0 || left > mostGiven || *(*byte)(at) != 0 {
		return false
	}
	at = unsafe.Add(at, 1)
	var values [][]byte
	seen := map[string]bool{}
walk:
	for uintptr(at) < end {
		entry := textAt(at, end)
		name, value, named := strings.Cut(entry, "=")
		again := named && seen[name]
		switch {
		case len(environ) > 0 && entry == environ[0]:
			environ = environ[1:]
		case entry == "", again:
		default:
			break walk
		}
		if again || named && !handedOver(name) && !slices.Contains(resolverEnv, name) {
			values = append(values, unsafe.Slice((*byte)(unsafe.Add(at, len(name)+1)), len(value))) //nolint:gosec // within the entry that textAt just read
		}
		if named {
			seen[name] = true
		}
		at = unsafe.Add(at, len(entry)+1)
	}
	if len(environ) > 0 {
		return false
	}
	for _, value := range values {
		clear(value)
	}
	return true
}

// textAt is the string at p, which lies before end, without the zero behind it.
//
//go:nocheckptr
func textAt(p unsafe.Pointer, end uintptr) string {
	n := 0
	for uintptr(p)+uintptr(n) < end && *(*byte)(unsafe.Add(p, n)) != 0 {
		n++
	}
	return unsafe.String((*byte)(p), n) //nolint:gosec // the bytes that were just read
}
