package pluginhost

import (
	"os"
	"strconv"
)

// shownOf is what the kernel shows any program of this user of the environment
// pid was started with.
func shownOf(pid int) ([]byte, error) { return os.ReadFile("/proc/" + strconv.Itoa(pid) + "/environ") }
