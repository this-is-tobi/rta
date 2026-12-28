package stdio

import "golang.org/x/sys/unix"

const (
	ioctlGetTermios = unix.TCGETS
	ioctlSetTermios = unix.TCSETS
	// vdisable is Linux's _POSIX_VDISABLE, what a key switched off holds.
	vdisable = 0
)

// dropTyped is tcflush(fd, TCIFLUSH).
func dropTyped(fd int) error { return unix.IoctlSetInt(fd, unix.TCFLSH, unix.TCIFLUSH) }
