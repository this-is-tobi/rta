package frames

import (
	"io"
	"os"
	"syscall"
)

// Pair is the two ends of a new connection: rta's own, and the one to hand to the
// plugin as it is started, as its first extra file (exec.Cmd.ExtraFiles), which makes
// it Descriptor there. Close it here once the plugin has it: the connection ends when
// the last holder of an end closes it, and rta would be waiting for itself.
//
// **Neither may reach a process it was not made for.** rta starts several plugins at
// once, and one that was born with another's end could read its calls, credentials
// among them, and answer them. So both close on exec, set before anything else can be
// started (closedOnExec): macOS has no way to ask for it as they are made. And they are
// sockets for it, where two pipes would carry the same and no descriptors: Linux opens
// a pipe again for whoever finds it under /proc, and a socket for nobody.
func Pair() (ours *End, theirs *os.File, err error) {
	fds, err := closedOnExec()
	if err != nil {
		return nil, nil, os.NewSyscallError("socketpair", err)
	}
	// Ours alone: waiting on it goes through the runtime, so closing it ends a Read
	// and a Write under way. Theirs is left as other languages expect one.
	if err := syscall.SetNonblock(fds[0], true); err != nil {
		_ = syscall.Close(fds[0])
		_ = syscall.Close(fds[1])
		return nil, nil, os.NewSyscallError("setnonblock", err)
	}
	plugin := os.NewFile(uintptr(fds[0]), "plugin") //nolint:gosec // a descriptor the call above just gave
	theirs = os.NewFile(uintptr(fds[1]), "rta")     //nolint:gosec // and the other
	raw, err := plugin.SyscallConn()
	if err != nil {
		_ = plugin.Close()
		_ = theirs.Close()
		return nil, nil, err
	}
	return &End{file: plugin, raw: raw}, theirs, nil
}

// End is rta's own end of a pair.
//
// It reads as a file does but for one thing. A socket of this kind can carry open
// descriptors beside its bytes, and what a plugin sends of them arrives whether or not
// anybody asks: on macOS an ordinary read puts each into this process, where nothing
// knows of it, so nothing closes it and every program rta starts from then on is born
// with it. A plugin nobody has approved yet could fill rta's table that way, and pass
// an open file to a plugin that may not open it. So they are asked for, closed, and
// taken as what no plugin sends.
type End struct {
	file *os.File
	raw  syscall.RawConn
	// rights is where descriptors are received, larger than either system lets one
	// message carry.
	rights [4096]byte
}

func (e *End) Write(b []byte) (int, error) { return e.file.Write(b) }

// Close is not waited for either, and takes as long as discard may: what was sent and
// never read goes with the connection, descriptors among it.
func (e *End) Close() error {
	go func() { _ = e.file.Close() }()
	return nil
}

func (e *End) Read(b []byte) (int, error) {
	if len(b) == 0 {
		return 0, nil
	}
	var n int
	var sent []int
	var err error
	if closed := e.raw.Read(func(fd uintptr) bool {
		n, sent, err = e.receive(int(fd), b) //nolint:gosec // a descriptor
		return err != syscall.EAGAIN         //nolint:errorlint // the call's own errno
	}); closed != nil {
		return 0, closed
	}
	switch {
	case sent != nil:
		go discard(sent)
		return 0, &BrokenError{"sent descriptors along with its bytes"}
	case err != nil:
		return 0, os.NewSyscallError("recvmsg", err)
	case n == 0:
		return 0, io.EOF
	}
	return n, nil
}

// receive reads once without waiting, and gives what descriptors came with the bytes,
// which no program started from then on has. It gives nil only where none were sent: an
// empty list is of some that did not fit in this process.
func (e *End) receive(fd int, b []byte) (n int, sent []int, err error) {
	// macOS has no way to receive one that closes on exec, so none is started between.
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	for {
		var size, flags int
		n, size, flags, _, err = syscall.Recvmsg(fd, b, e.rights[:], 0)
		if err == syscall.EINTR { //nolint:errorlint // the call's own errno
			continue
		}
		if err != nil {
			return 0, nil, err
		}
		if size == 0 && flags&syscall.MSG_CTRUNC == 0 {
			return n, nil, nil
		}
		sent = []int{}
		messages, _ := syscall.ParseSocketControlMessage(e.rights[:size])
		for _, m := range messages {
			descriptors, _ := syscall.ParseUnixRights(&m)
			for _, d := range descriptors {
				syscall.CloseOnExec(d)
			}
			sent = append(sent, descriptors...)
		}
		return 0, sent, nil
	}
}

// discard closes descriptors a plugin chose.
//
// Never where anything waits for it, and least of all under the lock that every start
// of a program takes: a close may take as long as whoever made the descriptor said,
// where it is a socket with something left to send.
func discard(descriptors []int) {
	for _, d := range descriptors {
		_ = syscall.SetsockoptLinger(d, syscall.SOL_SOCKET, syscall.SO_LINGER, &syscall.Linger{})
		_ = syscall.Close(d)
	}
}

func closedOnExec() ([2]int, error) {
	// What os/exec holds for writing while it starts a process.
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		return fds, err
	}
	syscall.CloseOnExec(fds[0])
	syscall.CloseOnExec(fds[1])
	return fds, nil
}
