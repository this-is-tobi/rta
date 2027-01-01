package mcp

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// pipe is a full one until somebody reads: a write to it returns once it is taken.
type pipe struct {
	read chan struct{}
	mu   sync.Mutex
	said strings.Builder
}

func (p *pipe) Write(b []byte) (int, error) {
	<-p.read
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.said.Write(b)
}

func (p *pipe) String() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.said.String()
}

// A call waited for good on the line it had for a log that nobody read, and took every later
// call that had one with it.
func TestALogThatNobodyReadsHoldsNobodyUpForLong(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &pipe{read: make(chan struct{})}
		log, began := Log(p), time.Now()
		fmt.Fprintln(log, "one")
		if took := time.Since(began); took != patience {
			t.Errorf("the line that met the full pipe took %s, want %s", took, patience)
		}
		for range 50 {
			fmt.Fprintln(log, "dropped")
		}
		fmt.Fprint(log, "a stack\nof two lines\n")
		if took := time.Since(began); took != patience {
			t.Errorf("the lines after it took %s more, want none", took-patience)
		}

		close(p.read)
		synctest.Wait()
		fmt.Fprintln(log, "two")
		want := "one\nrta: 52 lines left out here, since nobody was reading this log\ntwo\n"
		if got := p.String(); got != want {
			t.Errorf("the log says\n%swant\n%s", got, want)
		}
	})
}

// Several calls at once wait beside each other and not one after the other.
func TestCallsWaitForTheLogTogether(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &pipe{read: make(chan struct{})}
		log, began := Log(p), time.Now()
		var calls sync.WaitGroup
		for range 20 {
			calls.Go(func() { fmt.Fprintln(log, "a line") })
		}
		calls.Wait()
		if took := time.Since(began); took != patience {
			t.Errorf("20 calls took %s, want %s", took, patience)
		}
		close(p.read)
		synctest.Wait()
		if got, want := p.String(), "a line\nrta: 19 lines left out here, since nobody was reading this log\n"; got != want {
			t.Errorf("the log says\n%swant\n%s", got, want)
		}
	})
}

// A reader that is only late loses nothing, and a line is out before its Write returns.
func TestALogThatIsReadLateIsWhole(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &pipe{read: make(chan struct{})}
		log := Log(p)
		go func() {
			time.Sleep(patience - time.Millisecond)
			close(p.read)
		}()
		var want strings.Builder
		for i := range 100 {
			line := fmt.Sprintf("line %d\n", i)
			want.WriteString(line)
			_, _ = log.Write([]byte(line))
			if got := p.String(); got != want.String() {
				t.Fatalf("after line %d the log says\n%s", i, got)
			}
		}
	})
}

// A Write has the caller's bytes for as long as it runs, and the one that nobody takes runs on.
func TestALineIsKeptAsItWasWritten(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &pipe{read: make(chan struct{})}
		line := []byte("as it was\n")
		_, _ = Log(p).Write(line)
		copy(line, "OVERWRITE")
		close(p.read)
		synctest.Wait()
		if got := p.String(); got != "as it was\n" {
			t.Errorf("the log says %q", got)
		}
	})
}

// A line written to standard error past the log is one that a call can wait on for good.
func TestTheServerSaysNothingPastItsLog(t *testing.T) {
	files, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fset, read := token.NewFileSet(), 0
	for _, f := range files {
		if !strings.HasSuffix(f.Name(), ".go") || strings.HasSuffix(f.Name(), "_test.go") || f.Name() == "log.go" {
			continue
		}
		file, err := parser.ParseFile(fset, f.Name(), nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		read++
		ast.Inspect(file, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel.Name == "Stderr" {
				if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "os" {
					t.Errorf("%s: os.Stderr, which nobody may be reading: use Options.logf", fset.Position(sel.Pos()))
				}
			}
			return true
		})
	}
	if read < 10 {
		t.Errorf("read %d files: the package is not here", read)
	}
}
