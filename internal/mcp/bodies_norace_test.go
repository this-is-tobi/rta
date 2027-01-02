//go:build !race

package mcp

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// shaped is JSON of as much of unit as one request may hold, each of it so many values.
func shaped(unit string, values int) string {
	n := min((maxRequestBody-1024)/len(unit), (maxValues-100)/values)
	return "[" + strings.TrimSuffix(strings.Repeat(unit, n), ",") + "]"
}

// What is reckoned for a request is what it takes, or near it, however its values are made:
// the chart gives a pod 256 MiB, and the limits are chosen for that.
func TestWhatIsReckonedForRequestsIsWhatTheyTake(t *testing.T) {
	arrived, answer, over := make(chan struct{}, 16), make(chan struct{}), make(chan struct{})
	server := sdk.NewServer(&sdk.Implementation{Name: "slow", Version: "0"}, nil)
	sdk.AddTool(server, &sdk.Tool{Name: "slow"}, func(_ context.Context, _ *sdk.CallToolRequest, in map[string]any) (*sdk.CallToolResult, any, error) {
		arrived <- struct{}{}
		select {
		case <-answer:
		case <-over:
		}
		runtime.KeepAlive(in)
		return &sdk.CallToolResult{}, nil, nil
	})
	bodies := newBodyLimit()
	srv := httptest.NewServer(anyoneWall(bodies.read(sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, nil))))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(over) })
	for what, x := range map[string]string{
		"a text":         textOf(maxRequestBody - 1024),
		"empty lists":    shaped("[],", 1),
		"lists in lists": shaped("[[[]]],", 3),
		"lists by name":  shaped(`{"":[]},`, 3),
		"objects":        shaped(`{"k":"v"},`, 3),
		"texts":          shaped(`"a",`, 1),
		"texts of some":  shaped(`"`+strings.Repeat("a", 37)+`",`, 1),
		"numbers":        shaped("0,", 1),
	} {
		_, _, opened := sentAs(t, srv.URL, "a", "", strings.NewReader(initialize))
		before, under, refused := heapHeld(), 0, make(chan string, 16)
		for id := 10; ; id++ {
			if under > 8 {
				t.Fatalf("%s: more than %d calls are under way", what, under)
			}
			call := fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":"slow","arguments":{"x":%s}}}`, id, x)
			go func() {
				status, words, _ := sentAs(t, srv.URL, "a", opened.Get("Mcp-Session-Id"), strings.NewReader(call))
				call = ""
				refused <- fmt.Sprint(status, " ", words)
			}()
			select {
			case <-arrived:
				under++
				continue
			case words := <-refused:
				if !strings.HasPrefix(words, "429 ") || under == 0 {
					t.Fatalf("%s: after %d calls one is answered %.300q", what, under, words)
				}
			}
			break
		}
		took := heapHeld() - before - int64(under*len(x))
		bodies.mu.Lock()
		reckoned := int64(bodies.held["a"])
		bodies.mu.Unlock()
		t.Logf("%-15s %2d calls take %d MiB, reckoned %d MiB", what, under, took>>20, reckoned>>20)
		if took > reckoned*5/4 {
			t.Errorf("%s: %d calls take %d MiB, and are reckoned as %d MiB", what, under, took>>20, reckoned>>20)
		}
		for range under {
			answer <- struct{}{}
			<-refused
		}
	}
}

// Nor is a request cheap because it is never whole: whoever has a token could leave as many
// of them a byte short as there are connections.
func TestUnfinishedRequestsDoNotFillTheMemory(t *testing.T) {
	addr := serveSlow(t)
	_, session := posted(t, "http://"+addr, aliceToken, "", initialize)
	before, most := heapHeld(), bytes.Repeat([]byte("a"), maxRequestBody-1)
	var sending sync.WaitGroup
	for range maxServedEach {
		c := dialled(t, addr, asAlice(session, maxRequestBody))
		sending.Go(func() {
			// Refused before it is all there, for most of them, which is the point.
			_ = c.SetWriteDeadline(time.Now().Add(5 * time.Second))
			_, _ = c.Write(most)
		})
	}
	sending.Wait()
	time.Sleep(200 * time.Millisecond)
	if held := heapHeld() - before - maxRequestBody; held > 20<<20 {
		t.Errorf("%d requests that are not whole hold %d MiB", maxServedEach, held>>20)
	}
}

// What a client says once its session is open is not what it is held to as long as it is.
func TestASessionKeepsNoMoreThanWhatOpenedIt(t *testing.T) {
	addr := serveSlow(t)
	long := textOf(maxRequestBody - 1024)
	before := heapHeld()
	for range maxSessions {
		_, _, opened := sentAs(t, "http://"+addr, aliceToken, "", strings.NewReader(strings.Replace(initialize, `"capabilities":{}`,
			`"capabilities":{"experimental":{"x":`+lists(maxOpeningValues-100)+`}}`, 1)))
		session := opened.Get("Mcp-Session-Id")
		if session == "" {
			t.Fatal("no session is opened")
		}
		for _, words := range []string{
			`{"jsonrpc":"2.0","method":"notifications/initialized","params":{"_meta":{"x":` + long + `}}}`,
			`{"jsonrpc":"2.0","id":2,"method":"logging/setLevel","params":{"level":` + long + `}}`,
		} {
			if status, said, _ := sentAs(t, "http://"+addr, aliceToken, session, strings.NewReader(words)); status >= 300 {
				t.Fatalf("answered %d %.200q", status, said)
			}
		}
	}
	if held := heapHeld() - before; held > 16<<20 {
		t.Errorf("%d sessions hold %d MiB", maxSessions, held>>20)
	} else {
		t.Logf("%d sessions hold %d KiB", maxSessions, held>>10)
	}
}

// Nor of a batch, of which each message was held as the last of them.
func TestASessionKeepsNothingOfABatch(t *testing.T) {
	addr := serveSlow(t)
	large := batch(20, `{"jsonrpc":"2.0","method":"notifications/progress","params":{"progressToken":1,"progress":1,"message":`+textOf(200<<10)+`}}`)
	before := heapHeld()
	for range 8 {
		_, session := posted(t, "http://"+addr, aliceToken, "", initialize)
		if status, said, _ := sentAs(t, "http://"+addr, aliceToken, session, strings.NewReader(large)); status >= 300 {
			t.Fatalf("answered %d %.200q", status, said)
		}
	}
	if held := heapHeld() - before; held > 8<<20 {
		t.Errorf("8 sessions hold %d MiB after a batch of 4", held>>20)
	}
}

// Every request is counted before it is known to be one, so that must cost next to nothing
// beside reading it, whatever is in it.
func TestValuesAreCountedInNoTime(t *testing.T) {
	for what, unit := range map[string]string{
		"lists": "[],", "depth": "[", "text": "a", "empty texts": `"",`, "escapes": `\\`, "quotes": `\"`, "words": "0 ", "one word": "0",
	} {
		body := []byte(strings.Repeat(unit, maxRequestBody/len(unit)))
		if what == "escapes" || what == "quotes" || what == "text" {
			body[0] = '"'
		}
		var c valueCount
		start := time.Now()
		for part := range slices.Chunk(body, bodyPart) {
			c.add(part)
		}
		if took := time.Since(start); took > 100*time.Millisecond {
			t.Errorf("%s: %d values of %d bytes are counted in %s", what, c.n, len(body), took)
		} else {
			t.Logf("%s: %s", what, took)
		}
	}
}
