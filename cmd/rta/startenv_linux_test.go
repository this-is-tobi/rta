package main_test

import (
	"os"
	"strconv"
)

// shownOf is what the kernel shows a program of this user of the environment pid
// was started with: nothing, unless that program may read any process.
func shownOf(pid int) ([]byte, error) { return os.ReadFile("/proc/" + strconv.Itoa(pid) + "/environ") }
