// Package waitline is the one line a command at a terminal shows while it has
// nothing to show yet.
//
// A read of a cluster, a registry or a package manager takes seconds, and all of
// that time the terminal said nothing: nobody could tell a slow service from a
// command that hung. The line says that the command runs, for how long, and how
// to leave it. It is erased before the answer, so what stays on the screen is
// what stayed there before.
//
// **It gives way to whoever else writes there.** The line has no line break behind
// it, so anything written after it would go on from its words, and the next second
// would erase what a person is being asked. A prompt says that it is open
// (internal/shutdown, which holds the line for it), and a built-in that writes to
// standard error on its own says so here first (Yield, Hold).
//
// A leaf, for the reason internal/shutdown is one: those are all over the program.
package waitline

import (
	"context"
	"io"
	"sync"
	"time"
)

// Quiet is how long a command runs before the line is drawn, and how long the line
// stays away after somebody else wrote. Most commands are over by then, and a line
// that shows for a moment is a flicker and no news.
const Quiet = 1500 * time.Millisecond

// erase puts the cursor at the start of its line and clears that line.
const erase = "\r\x1b[K"

// Line is what is drawn, and where.
type Line struct {
	// Out is the terminal, which is standard error: the answer is another stream's.
	Out io.Writer
	// Say is the line after waited, a whole number of seconds. "" draws nothing. It has to
	// fit the terminal's width, since only the row the cursor is on can be erased.
	Say func(waited time.Duration) string
	// Free is whether the terminal is this program's to draw on. It is asked each time:
	// a program that rta started may be asking for a password there, by a way of its own.
	Free func() bool
}

var (
	mu   sync.Mutex
	held int
	now  *waiting
)

type waiting struct {
	Line
	since time.Time
	drawn bool
}

// Start draws the line once Quiet has passed and then each second, until stop is
// called or ctx is cancelled: whoever pressed ctrl-c has been heard, and the
// terminal is left clear for what the command says to that.
//
// stop returns with the line erased, so the answer may be written then. It may be
// called more than once. One line runs at a time, and a second Start is no line at
// all: the first one speaks for the command.
func (l Line) Start(ctx context.Context) (stop func()) {
	mu.Lock()
	defer mu.Unlock()
	if now != nil {
		return func() {}
	}
	w := &waiting{Line: l, since: time.Now()}
	now = w
	done, ended := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(ended)
		w.run(ctx, done)
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			close(done)
			<-ended
			mu.Lock()
			defer mu.Unlock()
			w.clear()
			now = nil
		})
	}
}

func (w *waiting) run(ctx context.Context, done <-chan struct{}) {
	for {
		next := time.NewTimer(w.draw())
		select {
		case <-next.C:
			continue
		case <-done:
		case <-ctx.Done():
			mu.Lock()
			w.clear()
			mu.Unlock()
		}
		next.Stop()
		return
	}
}

// draw draws the line where it is due, and says when to look again.
func (w *waiting) draw() (again time.Duration) {
	mu.Lock()
	defer mu.Unlock()
	if held > 0 || !w.Free() {
		// What somebody took to answer is not what the command took.
		w.since = time.Now()
		return Quiet
	}
	waited := time.Since(w.since)
	if waited < Quiet {
		return Quiet - waited
	}
	if said := w.Say(waited.Truncate(time.Second)); said != "" {
		_, _ = io.WriteString(w.Out, "\r"+said+"\x1b[K")
		w.drawn = true
	}
	return time.Second - waited%time.Second
}

func (w *waiting) clear() {
	if w.drawn {
		_, _ = io.WriteString(w.Out, erase)
		w.drawn = false
	}
}

// Yield takes the line away for somebody who is about to write on the terminal. It
// comes back when the command goes on for another while without a word.
func Yield() {
	mu.Lock()
	defer mu.Unlock()
	yield()
}

func yield() {
	if now != nil {
		now.clear()
		now.since = time.Now()
	}
}

// Hold is Yield until release is called: for a prompt, which waits for its answer, and
// for a program that writes as it goes.
func Hold() (release func()) {
	mu.Lock()
	defer mu.Unlock()
	yield()
	held++
	var once sync.Once
	return func() {
		once.Do(func() {
			mu.Lock()
			defer mu.Unlock()
			held--
			yield()
		})
	}
}
