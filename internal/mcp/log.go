package mcp

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
)

// patience is how long a line of the server's log waits for whoever reads it: as long as a
// busy machine may keep a reader from its pipe, and short beside the deadline a client gives
// the call that the time is taken from.
const patience = time.Second

// Log is w for what a server says while it runs: a line waits for its reader, but not for good.
//
// **Under a client, standard error is a pipe, and the client may never read it.** A pipe holds
// 16 to 64 KB, and the write that finds it full waits for a reader. Every line here is written
// in the middle of a call, so that call was never answered, nor was any that had something to
// say after it, and the server could not end either, since closing a session waits for its
// calls.
//
// Waited for, and not handed to a queue: a line is out before the call goes on, in its place
// between the others, and an exit has nothing left to write. Only a reader that took nothing
// for the whole of patience is waited for no more. What comes then is dropped until it reads
// again, and the log says how much that was where it is missing. What a call did is in the
// record of agent calls, which is a file and waits for nobody.
//
// Every line of one server goes through the same Log, or each would wait for itself.
func Log(w io.Writer) io.Writer { return &serverLog{w: w} }

type serverLog struct {
	w io.Writer

	mu sync.Mutex
	// over is closed at the end of the write under way, and nil when there is none.
	over chan struct{}
	// unread is whether that write has had its time and nobody took it.
	unread bool
	// lost is how many lines were dropped since the log last said so.
	lost int
}

// Write hands p on, and never fails: there is nothing a call could do about its log.
func (l *serverLog) Write(p []byte) (int, error) {
	enough, stop := context.WithTimeout(context.Background(), patience)
	defer stop()
	over := l.begin(p, enough.Done())
	if over == nil {
		return len(p), nil
	}
	// It may outlast this Write, and whoever called that has the bytes back then.
	go func(line []byte) {
		_, _ = l.w.Write(line)
		l.end()
	}(bytes.Clone(p))
	select {
	case <-over:
	case <-enough.Done():
		l.mu.Lock()
		if l.over == over {
			l.unread = true
		}
		l.mu.Unlock()
	}
	return len(p), nil
}

// begin waits for the write under way to end, until enough, and answers with what the one that
// is to follow closes, or nil where p is dropped.
func (l *serverLog) begin(p []byte, enough <-chan struct{}) (over chan struct{}) {
	late := false
	for {
		l.mu.Lock()
		if l.over == nil {
			l.over = make(chan struct{})
			defer l.mu.Unlock()
			return l.over
		}
		if late || l.unread {
			l.unread = true
			l.lost += max(1, bytes.Count(p, []byte("\n")))
			l.mu.Unlock()
			return nil
		}
		before := l.over
		l.mu.Unlock()
		select {
		case <-before:
		case <-enough:
			late = true
		}
	}
}

// end is the end of a write that was taken, and says first what was dropped meanwhile.
func (l *serverLog) end() {
	for {
		l.mu.Lock()
		lost := l.lost
		l.lost = 0
		if lost == 0 {
			close(l.over)
			l.over, l.unread = nil, false
			l.mu.Unlock()
			return
		}
		l.mu.Unlock()
		_, _ = fmt.Fprintf(l.w, "rta: %s left out here, since nobody was reading this log\n",
			format.Count(lost, "line", "lines"))
	}
}

// logf writes a line to the server's log.
func (o Options) logf(line string, args ...any) {
	w := o.Stderr
	if w == nil {
		w = os.Stderr
	}
	fmt.Fprintf(w, "rta: "+line+"\n", args...)
}
