//go:build !race

package mcp

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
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

// heavyCalls are calls of many_look that hold as much as they may beside what the tool is told, by
// what it is in.
func heavyCalls() map[string]func(id int) string {
	call := `{"jsonrpc":"2.0","id":%s,"method":"tools/call","params":{%s"name":"many_look","arguments":{"at":"x"}}}`
	long := strings.Repeat("x", 3<<20)
	return map[string]func(id int) string{
		"values in _meta": func(id int) string {
			return fmt.Sprintf(call, fmt.Sprint(id), `"_meta":{"x":`+lists(maxValues-100)+`},`)
		},
		"an unknown member": func(id int) string { return fmt.Sprintf(call, fmt.Sprint(id), `"junk":"`+long+`",`) },
		"white space":       func(id int) string { return fmt.Sprintf(call, fmt.Sprint(id), strings.Repeat(" ", len(long))) },
		"the id":            func(id int) string { return fmt.Sprintf(call, `"`+long+fmt.Sprint(id)+`"`, "") },
	}
}

// And a client that hangs up on its calls has its memory for other requests back, while the calls
// go on with what they were sent.
func TestCallsLeftByTheirClientDoNotFillTheMemory(t *testing.T) {
	for what, call := range heavyCalls() {
		t.Run(what, func(t *testing.T) {
			room, in, letGo := waitingRoom(t)
			t.Setenv("RTA_DATA_DIR", t.TempDir())
			addr := serveOf(t, NewServer(registryOf(t, room), "test", Options{Remote: true}), letGo)
			_, session := posted(t, "http://"+addr, aliceToken, "", initialize)
			before := heapHeld()
			for id := range 20 {
				sent := call(id + 10)
				c, was := dialled(t, addr, asAlice(session, len(sent))+sent), in.Load()
				// Hung up on once it has begun, or waits to be refused, which is no reason to keep it.
				for n, end := 0, time.Now().Add(200*time.Millisecond); n == 0 && in.Load() == was && time.Now().Before(end); {
					_ = c.SetReadDeadline(time.Now().Add(5 * time.Millisecond))
					n, _ = c.Read(make([]byte, 1))
				}
				_ = c.Close()
			}
			areUnderWay(t, in, before)
		})
	}
}

// Over stdio its calls wait as well, and are held with what they came with.
func TestCallsOverStdioDoNotFillTheMemory(t *testing.T) {
	for what, call := range heavyCalls() {
		t.Run(what, func(t *testing.T) {
			room, in, letGo := waitingRoom(t)
			t.Setenv("RTA_DATA_DIR", t.TempDir())
			server := NewServer(registryOf(t, room), "test", Options{})
			r, w := io.Pipe()
			done := make(chan error, 1)
			go func() {
				done <- Run(context.Background(), server, &sdk.IOTransport{Reader: LimitRequests(r), Writer: unread{io.Discard}}, 0, nil)
			}()
			t.Cleanup(func() { letGo(); _ = w.Close(); <-done })
			_, _ = io.WriteString(w, initialize+"\n"+`{"jsonrpc":"2.0","method":"notifications/initialized"}`+"\n")
			before := heapHeld()
			for id := range 20 {
				_, _ = io.WriteString(w, call(id+10)+"\n")
			}
			areUnderWay(t, in, before)
		})
	}
}

// areUnderWay fails where the calls that are in go on holding more than one client may. Others are
// still read, or refused, when the last of them has been sent.
func areUnderWay(t *testing.T, in *atomic.Int64, before int64) {
	t.Helper()
	until(t, "a call is under way", func() bool { return in.Load() > 0 })
	held := heapHeld() - before
	for end := time.Now().Add(5 * time.Second); held > maxHeld/2 && time.Now().Before(end); held = heapHeld() - before {
		time.Sleep(50 * time.Millisecond)
	}
	if held > maxHeld/2 {
		t.Errorf("%d calls under way hold %d MiB", in.Load(), held>>20)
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
