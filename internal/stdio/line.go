package stdio

import (
	"context"
	"errors"
	"io"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// ReadLine reads the next line a person types at the real standard input, without its
// ending, for as long as ctx lasts: a question that is taken back while it waits returns
// ctx's error at once.
//
// **It leaves nothing behind that reads the terminal.** A read on a terminal does not
// return when a context ends, so a question raced against one has to leave its read
// blocked, and that read takes the next line typed. A command that asks once and exits may
// (internal/app's readLineOrDone); one that asks again would lose the answer to its next
// question, or give it to this one. So the terminal is read only once it has a line.
//
// The terminal's own discipline edits the line and hands it over at its return key, and ^D
// on an empty line is io.EOF, as the terminal hanging up is.
func ReadLine(ctx context.Context) (string, error) { return readLineWhile(ctx, int(Real().Fd())) }

// DropTyped forgets what was typed at the real standard input and is not read yet, the half
// of a line that waits for its return key among it: for a question that nothing typed
// before it was shown may answer.
func DropTyped() error { return dropTyped(int(Real().Fd())) }

// lineLook is how long one look at the terminal waits for a line, and so how late a read
// that was given up returns.
const lineLook = 100 * time.Millisecond

func readLineWhile(ctx context.Context, fd int) (string, error) {
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		ready, err := readable(fd, lineLook)
		if err != nil {
			return "", err
		}
		if !ready {
			continue
		}
		// More than a terminal holds of one line, so that a read is a whole one.
		buf := make([]byte, 8192)
		n, err := unix.Read(fd, buf)
		switch {
		case errors.Is(err, unix.EINTR), errors.Is(err, unix.EAGAIN):
			continue
		case err != nil:
			return "", err
		case n <= 0:
			return "", io.EOF
		}
		return strings.TrimRight(string(buf[:n]), "\r\n"), nil
	}
}

// readable waits for fd to have something to read, and no longer than wait.
//
// select and not poll, which macOS answers for /dev/tty with an error.
func readable(fd int, wait time.Duration) (bool, error) {
	if fd < 0 || fd >= unix.FD_SETSIZE {
		return false, unix.EBADF
	}
	var set unix.FdSet
	set.Set(fd)
	left := unix.NsecToTimeval(wait.Nanoseconds())
	n, err := unix.Select(fd+1, &set, nil, nil, &left)
	// The runtime's own signals end a select early, which is no answer.
	if errors.Is(err, unix.EINTR) {
		return false, nil
	}
	return n > 0, err
}
