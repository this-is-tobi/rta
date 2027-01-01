package mcp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// A client has its session once the answer to its initialize is written, which
// is before the handler that wrote it returns and the cap counts the session. On
// a loaded machine a credential's next session opened, and was counted, before
// the one ahead of it was, and the cap closed the second session it had opened
// and kept the first: TestACredentialHoldsAtMostItsCapOfSessions failed so on
// two runners of one CI run. Here the first session is counted only once the
// others have opened, every time.
func TestTheCapClosesTheFirstSessionOpenedWhenItIsCountedLast(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	server := NewServer(testRegistry(t), "test", Options{})
	handler := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, nil)
	held, release := atomic.Bool{}, make(chan struct{})
	countedLate := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		handler.ServeHTTP(w, req)
		// What opens a session is the initialize the client falls back to, the
		// one answered with the session's ID, and not the server/discover it
		// asks first.
		opened := req.Header.Get("Mcp-Session-Id") == "" && w.Header().Get("Mcp-Session-Id") != ""
		if opened && held.CompareAndSwap(false, true) {
			<-release
		}
	})
	verifier := StaticTokenVerifier(map[string]string{"tok-a-0123456789abcdef": "alice"})
	wall := &auth.RequireBearerTokenOptions{AllowMissingExpiration: true}
	srv := httptest.NewServer(auth.RequireBearerToken(verifier, wall)(limitSessions(server, countedLate)))
	t.Cleanup(srv.Close)
	let := sync.OnceFunc(func() { close(release) })
	t.Cleanup(let)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	sessions := make([]*sdk.ClientSession, 0, maxSessions+1)
	for range maxSessions + 1 {
		session, err := openSession(ctx, t, srv.URL, "tok-a-0123456789abcdef")
		if err != nil {
			t.Fatal(err)
		}
		sessions = append(sessions, session)
	}
	let()

	alive := answeringOnceCapped(ctx, sessions)
	if alive[0] {
		t.Error("the session opened first still answers")
	}
	for i, answers := range alive[1:] {
		if !answers {
			t.Errorf("session %d of %d, opened after the first, was closed", i+2, len(sessions))
		}
	}
}

// Every session a burst of openings leaves is one the cap counts. Counted once they were
// open, those of a burst were over the cap until the last was counted, and one whose
// opening read which sessions were live before its turn to count came was never counted,
// nor closed. Those that find no place are refused, and the next ones to come have theirs.
func TestABurstOfSessionsOnOneCredentialHoldsToTheCap(t *testing.T) {
	endpoint, server, _ := slowServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	burst := 16 * maxSessions
	opened := make([]*sdk.ClientSession, burst, burst+maxSessions)
	var most atomic.Int32
	var wg sync.WaitGroup
	for i := range opened {
		// One the cap refuses, or closes before its client is done connecting, fails to
		// connect, which is the cap at work.
		wg.Go(func() {
			opened[i], _ = openSession(ctx, t, endpoint, aliceToken)
			n := int32(len(liveSessions(server)))
			for was := most.Load(); n > was && !most.CompareAndSwap(was, n); was = most.Load() {
			}
		})
	}
	wg.Wait()
	if n := most.Load(); n == 0 || n > maxSessions {
		t.Errorf("a burst of %d held up to %d sessions, over the cap of %d", burst, n, maxSessions)
	}
	for range maxSessions {
		session, err := openSession(ctx, t, endpoint, aliceToken)
		if err != nil {
			t.Fatalf("a session asked for after the burst is not opened: %v", err)
		}
		opened = append(opened, session)
	}
	newest := opened[burst:]
	if alive := answeringOnceCapped(ctx, newest); count(alive) != maxSessions {
		t.Errorf("%d of the newest %d sessions answer", count(alive), maxSessions)
	}
	if n := len(liveSessions(server)); n != maxSessions {
		t.Errorf("%d sessions are open after a burst of %d, want the cap of %d", n, burst, maxSessions)
	}
}

// openSession connects a client to the listener at endpoint with token, and
// closes it when the test ends.
func openSession(ctx context.Context, t *testing.T, endpoint, token string) (*sdk.ClientSession, error) {
	client := sdk.NewClient(&sdk.Implementation{Name: "test-client", Version: "0"}, nil)
	session, err := client.Connect(ctx, &sdk.StreamableClientTransport{Endpoint: endpoint, HTTPClient: authedClient(token)}, nil)
	if err != nil {
		return nil, err
	}
	t.Cleanup(func() { _ = session.Close() })
	return session, nil
}

// answeringOnceCapped says which of sessions answer a ping, once no more than
// the cap of them do or ten seconds have passed. The cap closes a session after
// the newest one's client already has its answer, so the first ping can come
// before it does.
func answeringOnceCapped(ctx context.Context, sessions []*sdk.ClientSession) []bool {
	deadline := time.Now().Add(10 * time.Second)
	for {
		alive := make([]bool, len(sessions))
		for i, s := range sessions {
			alive[i] = s.Ping(ctx, nil) == nil
		}
		if count(alive) <= maxSessions || time.Now().After(deadline) {
			return alive
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func count(alive []bool) int {
	n := 0
	for _, answers := range alive {
		if answers {
			n++
		}
	}
	return n
}
