package mcp

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// slowServer serves a tool, slow, that is done when finish is called, to alice and bob.
func slowServer(t *testing.T) (endpoint string, server *sdk.Server, finish func()) {
	t.Helper()
	server, finish = slowTool()
	handler := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, nil)
	wall := auth.RequireBearerToken(aliceAndBob(), &auth.RequireBearerTokenOptions{AllowMissingExpiration: true})
	srv := httptest.NewServer(wall(limitSessions(server, handler)))
	t.Cleanup(srv.Close)
	t.Cleanup(finish)
	return srv.URL, server, finish
}

// slowTool is a server whose one tool is under way until finish is called.
func slowTool() (server *sdk.Server, finish func()) {
	over := make(chan struct{})
	finish = sync.OnceFunc(func() { close(over) })
	server = sdk.NewServer(&sdk.Implementation{Name: "slow", Version: "0"}, nil)
	sdk.AddTool(server, &sdk.Tool{Name: "slow"}, func(ctx context.Context, _ *sdk.CallToolRequest, _ struct{}) (*sdk.CallToolResult, any, error) {
		select {
		case <-over:
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		}
		return &sdk.CallToolResult{}, nil, nil
	})
	return server, finish
}

const initialize = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"c","version":"0"}}}`

// posted sends body as token and waits a while for the answer, as a client does that hangs
// up. It returns the status, 0 where none came.
func posted(t *testing.T, endpoint, token, session, body string) (status int, id string) {
	t.Helper()
	ctx, hangUp := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer hangUp()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if session != "" {
		req.Header.Set("Mcp-Session-Id", session)
	}
	res, err := authedClient(token).Do(req)
	if err != nil {
		return 0, ""
	}
	defer func() { _ = res.Body.Close() }()
	_, _ = io.Copy(io.Discard, res.Body)
	return res.StatusCode, res.Header.Get("Mcp-Session-Id")
}

func liveSessions(server *sdk.Server) (ids []string) {
	for ss := range server.Sessions() {
		ids = append(ids, ss.ID())
	}
	return ids
}

const callSlow = `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"slow","arguments":{}}}`

// Closing a session waits for its calls, and one that had left the count by then stayed
// open: a credential whose sessions each had a call under way held as many as it liked. It
// is refused one more instead, whatever it does to its sessions, and has room again once a
// call is done. Nobody else's are counted with them.
func TestASessionCountsUntilItIsGone(t *testing.T) {
	for what, open := range map[string]func(t *testing.T, endpoint string) (status int){
		"a call in a session": func(t *testing.T, endpoint string) int {
			status, id := posted(t, endpoint, aliceToken, "", initialize)
			if id != "" {
				_, _ = posted(t, endpoint, aliceToken, id, callSlow)
			}
			return status
		},
		"a call beside the initialize": func(t *testing.T, endpoint string) int {
			status, _ := posted(t, endpoint, aliceToken, "", "["+initialize+","+callSlow+"]")
			return status
		},
		"a session its client ended": func(t *testing.T, endpoint string) int {
			status, id := posted(t, endpoint, aliceToken, "", initialize)
			if id == "" {
				return status
			}
			_, _ = posted(t, endpoint, aliceToken, id, callSlow)
			ctx, hangUp := context.WithTimeout(t.Context(), 50*time.Millisecond)
			defer hangUp()
			req, err := http.NewRequestWithContext(ctx, http.MethodDelete, endpoint, nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Mcp-Session-Id", id)
			if res, err := authedClient(aliceToken).Do(req); err == nil {
				_ = res.Body.Close()
			}
			return status
		},
	} {
		t.Run(what, func(t *testing.T) {
			endpoint, server, finish := slowServer(t)
			var wg sync.WaitGroup
			for range 3 * maxSessions {
				wg.Go(func() { open(t, endpoint) })
			}
			wg.Wait()
			for end := time.Now().Add(20 * time.Second); open(t, endpoint) != http.StatusTooManyRequests; {
				if time.Now().After(end) {
					t.Fatal("alice is never refused a session")
				}
				time.Sleep(20 * time.Millisecond)
			}
			if n := len(liveSessions(server)); n != maxSessions {
				t.Errorf("one credential holds %d sessions, want the cap of %d", n, maxSessions)
			}
			if status, _ := posted(t, endpoint, bobToken, "", initialize); status != http.StatusOK {
				t.Errorf("bob's first session is answered %d for what alice holds", status)
			}
			finish()
			for end := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
				if status, _ := posted(t, endpoint, aliceToken, "", initialize); status == http.StatusOK {
					break
				}
				if time.Now().After(end) {
					t.Fatal("alice has no room for a session once her calls are done")
				}
			}
		})
	}
}

// A session that is gone is out of the count: however many a client has opened and ended,
// the one it still has is not closed for them.
func TestSessionsThatEndedAreNotCounted(t *testing.T) {
	endpoint, _, _ := slowServer(t)
	kept, err := openSession(t.Context(), t, endpoint, aliceToken)
	if err != nil {
		t.Fatal(err)
	}
	for range maxSessions + 1 {
		s, err := openSession(t.Context(), t, endpoint, aliceToken)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if err := kept.Ping(t.Context(), nil); err != nil {
		t.Errorf("the one session alice has open was closed for some that are gone: %v", err)
	}
}

// The session closed to make room is the oldest that nobody waits on: a call under way goes
// on and is answered, which may be half way through a change.
func TestACallUnderWayIsNotEndedForANewSession(t *testing.T) {
	endpoint, server, finish := slowServer(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	sessions := make([]*sdk.ClientSession, 0, maxSessions+2)
	open := func() {
		t.Helper()
		session, err := openSession(ctx, t, endpoint, aliceToken)
		if err != nil {
			t.Fatal(err)
		}
		sessions = append(sessions, session)
	}
	open()
	answered := make(chan error, 1)
	go func() {
		_, err := sessions[0].CallTool(ctx, &sdk.CallToolParams{Name: "slow"})
		answered <- err
	}()
	time.Sleep(200 * time.Millisecond)
	for range maxSessions + 1 {
		open()
	}
	for end := time.Now().Add(10 * time.Second); len(liveSessions(server)) > maxSessions && time.Now().Before(end); {
		time.Sleep(10 * time.Millisecond)
	}
	live := strings.Join(liveSessions(server), " ")
	for i, s := range sessions {
		if closed := i == 1 || i == 2; strings.Contains(live, s.ID()) == closed {
			t.Errorf("session %d of %d is closed: %v, want %v", i, len(sessions), !closed, closed)
		}
	}
	finish()
	if err := <-answered; err != nil {
		t.Errorf("the call under way in the oldest session was not answered: %v", err)
	}
	if err := sessions[0].Ping(ctx, nil); err != nil {
		t.Errorf("the session it was made in is gone: %v", err)
	}
}
