package kv

import "golang.org/x/sys/unix"

func readMachineID() string {
	id, err := unix.Sysctl("kern.uuid")
	if err != nil {
		return ""
	}
	return id
}
