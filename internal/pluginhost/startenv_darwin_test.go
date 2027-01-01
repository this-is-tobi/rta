package pluginhost

import "golang.org/x/sys/unix"

// shownOf is what the kernel shows any program of this user of the arguments and
// the environment pid was started with.
func shownOf(pid int) ([]byte, error) { return unix.SysctlRaw("kern.procargs2", pid) }
