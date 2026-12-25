package consent

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"
)

const takerEnv = "RTA_TEST_TAKES_APPROVALS"

// Another process that waits on questions already parked, as a second server of
// the same data directory would. It is ready once it has read them, starts when
// its input is closed, and says which approvals it took.
func TestTakerHelperProcess(t *testing.T) {
	ids := os.Getenv(takerEnv)
	if ids == "" {
		t.Skip("a helper of the test below")
	}
	var waiting []*Parked
	for id := range strings.SplitSeq(ids, ",") {
		r, ok := load(id)
		if !ok {
			fmt.Println("lost", id)
			os.Exit(3)
		}
		p := &Parked{Request: r}
		p.question = &question{request: r, callers: []*Parked{p}}
		waiting = append(waiting, p)
	}
	fmt.Println("ready")
	_, _ = io.Copy(io.Discard, os.Stdin)
	var wg sync.WaitGroup
	for _, p := range waiting {
		wg.Go(func() {
			if a := p.Wait(context.Background()); a.Allowed {
				fmt.Println("took", p.Request.ID)
			}
		})
	}
	wg.Wait()
}

// readyWriter closes ready at the first thing written to it, and keeps it all. The
// buffer is not embedded: its ReadFrom would be what the copy calls, and not Write.
type readyWriter struct {
	said  bytes.Buffer
	once  sync.Once
	ready chan struct{}
}

func (w *readyWriter) Write(b []byte) (int, error) {
	w.once.Do(func() { close(w.ready) })
	return w.said.Write(b)
}

// Nothing in memory is shared between two servers, so what stands between them and
// running one approval twice is on the disk.
func TestOneApprovalIsTakenOnceByAllTheProcessesOfADataDirectory(t *testing.T) {
	isolate(t)
	var ids []string
	next := distinct()
	// A second, since the processes that lose wait it out: an answer that is there
	// by the deadline is still collected after it.
	for range MaxParked {
		ids = append(ids, ask(t, next(), time.Second).Request.ID)
	}
	var starts []io.Closer
	var takers []*exec.Cmd
	var outs []*readyWriter
	for range 4 {
		cmd := exec.Command(os.Args[0], "-test.run=^TestTakerHelperProcess$")
		cmd.Env = append(os.Environ(), takerEnv+"="+strings.Join(ids, ","))
		out := &readyWriter{ready: make(chan struct{})}
		cmd.Stdout, cmd.Stderr = out, os.Stderr
		in, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cmd.Process.Kill() })
		starts, takers, outs = append(starts, in), append(takers, cmd), append(outs, out)
	}
	for _, out := range outs {
		select {
		case <-out.ready:
		case <-time.After(30 * time.Second):
			t.Fatal("a process never read the queue")
		}
	}
	for _, id := range ids {
		if err := Decide(id, true, "test"); err != nil {
			t.Fatal(err)
		}
	}
	for _, in := range starts {
		_ = in.Close()
	}
	took := map[string]int{}
	for i, cmd := range takers {
		if err := cmd.Wait(); err != nil {
			t.Fatalf("process %d: %v\n%s", i, err, outs[i].said.String())
		}
		for line := range strings.Lines(outs[i].said.String()) {
			if id, ok := strings.CutPrefix(strings.TrimSpace(line), "took "); ok {
				took[id]++
			}
		}
	}
	for _, id := range ids {
		if took[id] != 1 {
			t.Errorf("the approval of %s was taken %d times by four processes, want once", id, took[id])
		}
	}
}

// The one that finds the question gone lost it to a call that is running, however
// sure it was a moment before that the approval was its own.
func TestAnApprovalAnotherProcessTookFirstIsSpentHere(t *testing.T) {
	isolate(t)
	here := ask(t, aCall(), time.Minute)
	there := &Parked{Request: here.Request}
	there.question = &question{request: here.Request, callers: []*Parked{there}}
	if a := there.take("test", false); !a.Allowed {
		t.Fatalf("the first to take the approval got %+v", a)
	}
	if a := here.take("test", false); a.Allowed || !a.Spent {
		t.Fatalf("the second to take it got %+v, want it spent", a)
	}
}

// An approval that cannot be taken cannot be known to be used once, so it runs
// nothing and says what stopped it.
func TestAnApprovalThatCannotBeTakenRunsNothing(t *testing.T) {
	blocked := func(t *testing.T, path string) {
		t.Helper()
		if err := os.MkdirAll(path+"/in-the-way", 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for name, stop := range map[string]func(*testing.T, Request){
		"the question cannot be removed": func(t *testing.T, r Request) {
			if err := os.Remove(requestPath(r.ID)); err != nil {
				t.Fatal(err)
			}
			blocked(t, requestPath(r.ID))
		},
		"the queue's lock cannot be had": func(t *testing.T, _ Request) { blocked(t, Dir()+".lock") },
	} {
		t.Run(name, func(t *testing.T) {
			isolate(t)
			p := ask(t, aCall(), time.Second)
			if err := Decide(p.Request.ID, true, "test"); err != nil {
				t.Fatal(err)
			}
			stop(t, p.Request)
			if a := p.Wait(t.Context()); a.Allowed || a.Err == nil {
				t.Fatalf("got %+v, want nothing allowed and the error said", a)
			}
		})
	}
}
