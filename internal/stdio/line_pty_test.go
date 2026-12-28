package stdio

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"
)

// lineOf reads the next line of the terminal as ReadLine does, giving up after a wait no
// test reaches.
func (p *ptyTerminal) lineOf(ctx context.Context) (string, error) {
	p.t.Helper()
	ctx, stop := context.WithTimeout(ctx, 20*time.Second)
	defer stop()
	return readLineWhile(ctx, p.terminal)
}

// One line a call, without its ending, edited as the terminal edits it.
func TestALineIsReadAsItWasTyped(t *testing.T) {
	p := newTerminal(t)
	p.write("yes\nnox\x7f\n")
	for _, want := range []string{"yes", "no"} {
		if got, err := p.lineOf(context.Background()); err != nil || got != want {
			t.Fatalf("read %q, %v, want %q", got, err, want)
		}
	}
}

// A question that is taken back stops waiting, and what is typed after it is the next
// one's: a read left behind on the terminal would have taken that line.
func TestAReadThatIsGivenUpTakesNoLine(t *testing.T) {
	p := newTerminal(t)
	ctx, giveUp := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := readLineWhile(ctx, p.terminal)
		done <- err
	}()
	// Once it waits, and not before it has begun.
	time.Sleep(2 * lineLook)
	giveUp()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("a read that was given up ended with %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the read went on after it was given up")
	}
	p.write("y\n")
	if got, err := p.lineOf(context.Background()); err != nil || got != "y" {
		t.Fatalf("the next read got %q, %v, want the line typed for it", got, err)
	}
}

// The key that ends the input ends the read, with whatever stands on the line before it.
func TestTheEndOfTheInputEndsTheRead(t *testing.T) {
	p := newTerminal(t)
	p.write("\x04")
	if got, err := p.lineOf(context.Background()); !errors.Is(err, io.EOF) || got != "" {
		t.Fatalf("read %q, %v, want the end of the input", got, err)
	}
	p.write("no\x04")
	if got, err := p.lineOf(context.Background()); err != nil || got != "no" {
		t.Fatalf("read %q, %v, want the line that was ended without a return", got, err)
	}
}

// What was typed before a question is no answer to it: not a line that waits to be read,
// and not the half of one whose return key comes after.
func TestWhatWasTypedIsDropped(t *testing.T) {
	for name, before := range map[string]string{"a line": "y\n", "two lines": "y\ny\n", "half a line": "y"} {
		t.Run(name, func(t *testing.T) {
			p := newTerminal(t)
			p.write(before)
			if err := dropTyped(p.terminal); err != nil {
				t.Fatal(err)
			}
			p.write("\n")
			if got, err := p.lineOf(context.Background()); err != nil || got != "" {
				t.Fatalf("read %q, %v, want the empty line that was typed after", got, err)
			}
		})
	}
}
