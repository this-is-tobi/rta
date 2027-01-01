package pluginhost

import "golang.org/x/sys/unix"

// startEnd is the address right behind the variables this process was started with:
// that of the path it was started by, which Linux puts there. 0 where it is not known,
// and then nothing is found (blankStart).
func startEnd() uintptr {
	said, err := unix.Auxv()
	if err != nil {
		return 0
	}
	for _, entry := range said {
		if entry[0] == unix.AT_EXECFN {
			return entry[1]
		}
	}
	return 0
}
