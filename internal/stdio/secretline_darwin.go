package stdio

import "golang.org/x/sys/unix"

const (
	ioctlGetTermios = unix.TIOCGETA
	ioctlSetTermios = unix.TIOCSETA
	// vdisable is macOS's _POSIX_VDISABLE, what a key switched off holds.
	vdisable = 0xff
)

// dropTyped is tcflush(fd, TCIFLUSH), whose argument is the side to flush: FREAD, 1.
func dropTyped(fd int) error { return unix.IoctlSetPointerInt(fd, unix.TIOCFLUSH, 1) }
