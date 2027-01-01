package pluginhost

import "golang.org/x/sys/unix"

// startEnd is the address behind all that this process was started with, which is the top
// of its stack: the variables, and then strings of macOS's own. 0 where it is not known,
// and then nothing is found (blankStart).
func startEnd() uintptr {
	top, err := unix.SysctlUint64("kern.usrstack64")
	if err != nil {
		return 0
	}
	return uintptr(top)
}
