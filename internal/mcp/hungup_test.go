package mcp

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/this-is-tobi/rta/internal/agentlog"
)

// byHand is a client of the HTTP listener that posts what a test gives it: one that hangs up on
// its calls, which the SDK's tells the server of, and one of the revision that had batches.
type byHand struct{ url, token, session string }

const byHandRevision = "2025-03-26"

func newByHand(t *testing.T, url, token string) *byHand {
	t.Helper()
	c := &byHand{url: url, token: token}
	res, err := c.post(t.Context(), openingOf(byHandRevision))
	if err != nil {
		t.Fatal(err)
	}
	said, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if c.session = res.Header.Get("Mcp-Session-Id"); c.session == "" {
		t.Fatalf("no session is opened: %s, %s", res.Status, said)
	}
	res, err = c.post(t.Context(), `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	return c
}

func (c *byHand) post(ctx context.Context, body string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if c.session != "" {
		req.Header.Set("Mcp-Session-Id", c.session)
		req.Header.Set("Mcp-Protocol-Version", byHandRevision)
	}
	return authedClient(c.token).Do(req)
}

// said is what a request is answered, which has to come while other calls are under way.
func (c *byHand) said(t *testing.T, body string) string {
	t.Helper()
	ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
	defer stop()
	res, err := c.post(ctx, body)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	all, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(all)
}

func openingOf(revision string) string {
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":%q,"capabilities":{},`+
		`"clientInfo":{"name":"by-hand","version":"0"}}}`, revision)
}

func callOf(id int, tool string) string {
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":%q}}`, id, tool)
}

// The process ends once Serve has returned, and the rows that had not been written with it. No
// connection waits for the calls of a client that hung up.
func TestServeReturnsOnceTheRowsThatWaitAreWritten(t *testing.T) {
	for name, tc := range map[string]struct {
		end  func(stop func(), ln net.Listener)
		want string
	}{
		"it is asked to stop": {func(stop func(), _ net.Listener) { stop() }, ""},
		"its listener breaks": {func(_ func(), ln net.Listener) { _ = ln.Close() }, "closed network connection"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("RTA_DATA_DIR", t.TempDir())
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			ctx, stop := context.WithCancel(context.Background())
			defer stop()
			const holders, sent = 3, refusedQueue + 3
			tokens := map[string]string{}
			for i := range holders {
				tokens[fmt.Sprintf("holder-%d-0123456789abcdef", i)] = fmt.Sprint("holder-", i)
			}
			server := NewServer(testRegistry(t), "test", Options{Remote: true, Shutdown: ctx,
				refusals: newBackoff(0, time.Hour, time.Hour, time.Hour)})
			done := make(chan error, 1)
			go func() {
				done <- Serve(ctx, server, ln, RemoteOptions{Verifier: StaticTokenVerifier(tokens), Stop: stop})
			}()

			calls, hangUp := context.WithCancel(context.Background())
			defer hangUp()
			var over atomic.Int64
			for token := range tokens {
				c := newByHand(t, "http://"+ln.Addr().String(), token)
				for i := range sent {
					go func() {
						if res, err := c.post(calls, callOf(2+i, "no_such_tool")); err == nil {
							_, _ = io.Copy(io.Discard, res.Body)
							_ = res.Body.Close()
						}
						over.Add(1)
					}()
				}
			}
			// Once the ones past the line are answered, the others have their place in it.
			until(t, "the ones past the line are answered", func() bool { return over.Load() == holders*(sent-refusedQueue-1) })
			hangUp()
			until(t, "the client has hung up", func() bool { return over.Load() == holders*sent })
			http.DefaultTransport.(*http.Transport).CloseIdleConnections()
			if _, n := spokenFor(t); n == holders*sent {
				t.Fatal("no row waits any more, so this proves nothing")
			}
			tc.end(stop, ln)
			select {
			case err := <-done:
				if (err == nil) != (tc.want == "") || err != nil && !strings.Contains(err.Error(), tc.want) {
					t.Errorf("Serve: %v", err)
				}
			case <-time.After(15 * time.Second):
				t.Fatal("Serve never returned")
			}
			if rows, n := spokenFor(t); n != holders*sent {
				t.Errorf("%d rows for %d calls are written as Serve returns, want all of the %d refused", rows, n, holders*sent)
			}
		})
	}
}

// spokenFor is how many rows the record has, and how many calls they are for.
func spokenFor(t *testing.T) (rows, calls int) {
	t.Helper()
	entries, err := agentlog.Read(0)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		calls += max(1, e.Calls)
	}
	return len(entries), calls
}

// answersTo counts what a server on stdio writes, until nobody reads it.
type answersTo struct {
	lines  atomic.Int64
	broken atomic.Bool
	unread func()
}

func (a *answersTo) Write(p []byte) (int, error) {
	if a.broken.Load() {
		a.unread()
		return 0, io.ErrClosedPipe
	}
	a.lines.Add(1)
	return len(p), nil
}

func (*answersTo) Close() error { return nil }

// The same of the server with one client, whichever way it ends.
func TestRunReturnsOnceTheRowsThatWaitAreWritten(t *testing.T) {
	for name, tc := range map[string]struct {
		end  func(stop func(), client io.WriteCloser, out *answersTo)
		more int
	}{
		"it is asked to stop": {func(stop func(), _ io.WriteCloser, _ *answersTo) { stop() }, 0},
		"its client hangs up": {func(_ func(), client io.WriteCloser, _ *answersTo) { _ = client.Close() }, 0},
		"nobody reads its answers": {func(_ func(), client io.WriteCloser, out *answersTo) {
			out.broken.Store(true)
			_, _ = io.WriteString(client, callOf(99, "no_such_tool")+"\n")
		}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("RTA_DATA_DIR", t.TempDir())
			asked, stop := context.WithCancel(context.Background())
			defer stop()
			ctx, unread := context.WithCancel(asked)
			defer unread()
			input, client := io.Pipe()
			defer func() { _ = client.Close() }()
			out := &answersTo{unread: unread}
			server := NewServer(testRegistry(t), "test", Options{Agent: "claude", Shutdown: asked,
				refusals: newBackoff(0, time.Hour, time.Hour, time.Hour)})
			done := make(chan error, 1)
			go func() { done <- Run(ctx, server, &sdk.IOTransport{Reader: input, Writer: out}, 0, io.Discard) }()
			const sent = refusedQueue + 3
			lines := []string{openingOf(byHandRevision), `{"jsonrpc":"2.0","method":"notifications/initialized"}`}
			for i := range sent {
				lines = append(lines, callOf(2+i, "no_such_tool"))
			}
			for _, line := range lines {
				if _, err := io.WriteString(client, line+"\n"); err != nil {
					t.Fatal(err)
				}
			}
			until(t, "the ones past the line are answered", func() bool { return out.lines.Load() == 1+sent-refusedQueue-1 })
			tc.end(stop, client, out)
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("Run did not return")
			}
			if rows, n := spokenFor(t); n != sent+tc.more {
				t.Errorf("%d rows for %d calls are written as Run returns, want all of the %d refused", rows, n, sent+tc.more)
			}
		})
	}
}
