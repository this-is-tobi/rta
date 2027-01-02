package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// anyoneWall is a bearer wall that takes each token for the name of whoever sent it.
func anyoneWall(next http.Handler) http.Handler {
	return auth.RequireBearerToken(func(_ context.Context, token string, _ *http.Request) (*auth.TokenInfo, error) {
		return &auth.TokenInfo{UserID: token}, nil
	}, &auth.RequireBearerTokenOptions{AllowMissingExpiration: true})(next)
}

// sentAs posts body as who, in a session or not, and returns the answer.
func sentAs(t *testing.T, url, who, session string, body io.Reader) (status int, words string, header http.Header) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url, body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if session != "" {
		req.Header.Set("Mcp-Session-Id", session)
	}
	res, err := authedClient(who).Do(req)
	if err != nil {
		t.Errorf("%s is not answered: %v", who, err)
		return 0, "", nil
	}
	defer func() { _ = res.Body.Close() }()
	said, err := io.ReadAll(res.Body)
	if err != nil {
		t.Errorf("%s is not answered: %v", who, err)
	}
	return res.StatusCode, string(said), res.Header
}

// lists is a JSON list of n values, itself one of them, in two bytes and a comma each.
func lists(n int) string { return "[" + strings.TrimSuffix(strings.Repeat("[],", n-1), ",") + "]" }

// textOf is a JSON text of n bytes, full of what would be values outside of one.
func textOf(n int) string {
	const line = `a,b;[1,{2}],\\,\"x\",: `
	s := strings.Repeat(line, n/len(line)+1)[:n-2]
	return `"` + strings.TrimRight(s, `\`) + strings.Repeat(" ", len(s)-len(strings.TrimRight(s, `\`))) + `"`
}

// What a request costs is not its bytes alone: lists in lists are two hundred bytes each for
// the two they are sent as, and what opens a session is kept until that ends.
func TestARequestIsHeldToWhatItMayHold(t *testing.T) {
	srv := httptest.NewServer(anyoneWall(newBodyLimit().read(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(w, r.Body)
	}))))
	t.Cleanup(srv.Close)
	for _, c := range []struct {
		what, session, body string
		refused             string
	}{
		{"a call as long as one may be", "s", textOf(maxRequestBody), ""},
		{"a call of a byte more", "s", textOf(maxRequestBody + 1), "a request is 4.0 MiB at most"},
		{"a call of as many values as one may have", "s", lists(maxValues), ""},
		{"a call of a value more", "s", lists(maxValues + 1), "a request holds 100000 JSON values at most"},
		{"an opening as long as one may be", "", textOf(maxOpening), ""},
		{"an opening of a byte more", "", textOf(maxOpening + 1), "a request that names no session is 64.0 KiB at most"},
		{"an opening of as many values as one may have", "", lists(maxOpeningValues), ""},
		{"an opening of a value more", "", lists(maxOpeningValues + 1), "a request that names no session holds 2000 JSON values at most"},
		{"nothing", "s", "", ""},
	} {
		for how, body := range map[string]io.Reader{
			"its length said":     strings.NewReader(c.body),
			"its length not said": io.MultiReader(strings.NewReader(c.body)),
		} {
			status, words, _ := sentAs(t, srv.URL, "a", c.session, body)
			switch {
			case c.refused == "" && (status != http.StatusOK || words != c.body):
				t.Errorf("%s, %s: answered %d with %d bytes, want it read as it was sent", c.what, how, status, len(words))
			case c.refused != "" && (status != http.StatusRequestEntityTooLarge || !strings.HasPrefix(words, c.refused) ||
				!strings.Contains(words, "send less at once")):
				t.Errorf("%s, %s: answered %d %.200q, want it refused in words", c.what, how, status, words)
			}
		}
	}
}

// A client that is hung up on while it sends is told that the connection broke, and not that
// it sends too much.
func TestAClientThatIsStillSendingHearsWhyItIsRefused(t *testing.T) {
	addr := behindTheWall(t, 8, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	c := dialled(t, addr, "")
	answers := bufio.NewReader(c)
	for _, r := range []struct{ length, want int }{
		{3 * maxRequestBody, http.StatusRequestEntityTooLarge}, {10, http.StatusOK},
	} {
		if _, err := io.WriteString(c, asAlice("s", r.length)+textOf(r.length)); err != nil {
			t.Fatalf("hung up on before it had sent its %d bytes: %v", r.length, err)
		}
		_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
		res, err := http.ReadResponse(answers, nil)
		if err != nil {
			t.Fatalf("%d bytes are not answered: %v", r.length, err)
		}
		_, _ = io.Copy(io.Discard, res.Body)
		if res.StatusCode != r.want {
			t.Errorf("%d bytes are answered %s, want %d", r.length, res.Status, r.want)
		}
	}
}

// What is dropped is not held: a request that was refused takes nothing from the next, however
// long the rest of it is on its way.
func TestARefusedRequestTakesNoMemoryFromTheNext(t *testing.T) {
	addr := behindTheWall(t, 8, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	tooMany := lists(maxValues + maxValues/5)
	_ = dialled(t, addr, asAlice("s", len(tooMany)+10)+tooMany)
	time.Sleep(100 * time.Millisecond)
	if status, words, _ := sentAs(t, "http://"+addr, aliceToken, "s", strings.NewReader(`{"a":`+lists(maxValues-2)+`}`)); status != http.StatusOK {
		t.Errorf("a request beside one that is refused is answered %d %q", status, words)
	}
}

// Nor is its connection one of a stranger, which goes first when the listener is full.
func TestAClientThatIsStillSendingIsNoStranger(t *testing.T) {
	addr := behindTheWall(t, 3, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	c := dialled(t, addr, asAlice("s", 10)+textOf(10)[:5])
	time.Sleep(50 * time.Millisecond)
	for range 10 {
		_ = dialled(t, addr, "GET")
	}
	time.Sleep(50 * time.Millisecond)
	_, _ = io.WriteString(c, textOf(10)[5:])
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	if res, err := http.ReadResponse(bufio.NewReader(c), nil); err != nil || res.StatusCode != http.StatusOK {
		t.Errorf("a client that was sending while strangers came is not answered: %v", err)
	}
}

// The count is that of a JSON reader, wherever the parts of the text are cut.
func TestValuesAreCountedAsJSONHasThem(t *testing.T) {
	for _, text := range []string{
		`null`, ` "" `, `-1.5e+3`, `[]`, `[ ]`, `{}`, `[1,2,3]`, `{"a":1,"b":[true,false , null]}`,
		`{"a\"b":"c\\","d\\\"[":"]{,:"}`, "[\n\t1\r\n,\n\"x y\"]", `{"":{"":{"":[[[0]]]}}}`, `"[1,2,3]"`, `"\u005b\u0022"`,
	} {
		want := 0
		for dec := json.NewDecoder(strings.NewReader(text)); ; {
			token, err := dec.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatalf("%s: %v", text, err)
			}
			if token != json.Delim(']') && token != json.Delim('}') {
				want++
			}
		}
		for cut := range len(text) + 1 {
			var c valueCount
			if got := c.add([]byte(text[:cut])) + c.add([]byte(text[cut:])); got != want || c.n != want {
				t.Errorf("%s cut at %d has %d values, want %d", text, cut, got, want)
			}
			var list []json.RawMessage
			_ = json.Unmarshal([]byte(text), &list)
			if c.listed != len(list) {
				t.Errorf("%s cut at %d is a list of %d, want %d", text, cut, c.listed, len(list))
			}
		}
	}
}

// The first text of a body is the one that is read, so what follows does not make it less.
func TestWhatFollowsAMessageTakesNothingOffIt(t *testing.T) {
	message := `{"id":"` + strings.Repeat("i", 100) + `","params":{"a":[1,2,3]}}`
	weightOf := func(text string) load {
		b := heldBody{size: int64(len(text))}
		b.count.add([]byte(text))
		return b.weight()
	}
	for _, first := range []string{message, batch(2, message)} {
		alone := weightOf(first)
		for _, more := range []string{"[]", " [1,2]", "{}", "1"} {
			if with := weightOf(first + more); with.bytes < alone.bytes || with.values < alone.values {
				t.Errorf("%.20s… counts for %+v, and for %+v with %q after it", first, alone, with, more)
			}
		}
	}
}

// batch is a request of n messages in one.
func batch(n int, message string) string {
	return "[" + strings.TrimSuffix(strings.Repeat(message+",", n), ",") + "]"
}

// A batch is that many requests, and refused as they would be, with what there is to do.
func TestABatchIsAsManyRequestsAsItHasMessages(t *testing.T) {
	arrived, answer := make(chan struct{}), make(chan struct{})
	first := sync.OnceFunc(func() { close(arrived); <-answer })
	addr := behindTheWall(t, 8, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		select {
		case <-arrived:
		default:
			first()
		}
	}))
	answered := sync.OnceFunc(func() { close(answer) })
	t.Cleanup(answered)
	sixty := batch(60, callSlow)
	_ = dialled(t, addr, asAlice("s", len(sixty))+sixty)
	select {
	case <-arrived:
	case <-time.After(10 * time.Second):
		t.Fatal("a batch of 60 is not under way")
	}
	for _, c := range []struct {
		messages, want int
		words, again   string
	}{
		{5, http.StatusTooManyRequests, "60 requests under way, and 5 more are past", "1"},
		{maxServedEach + 1, http.StatusRequestEntityTooLarge, "send fewer at once", ""},
	} {
		status, words, header := sentAs(t, "http://"+addr, aliceToken, "s", strings.NewReader(batch(c.messages, callSlow)))
		if status != c.want || !strings.Contains(words, c.words) || header.Get("Retry-After") != c.again {
			t.Errorf("a batch of %d beside one of 60 is answered %d %q, to be sent again after %q", c.messages, status, words, header.Get("Retry-After"))
		}
	}
	answered()
}

// The pings have an id of their own each time, which a client that has seen nothing of them
// cannot have under way, and are as many as it takes for a queue that held the whole batch.
func TestASessionIsPingedAfterALargeRequest(t *testing.T) {
	for what, c := range map[string]struct {
		body  string
		pings int
	}{
		"small":              {callSlow, 0},
		"large":              {textOf(keptAtMost + 1), 2},
		"a batch":            {batch(20, textOf(1000)), 40},
		"with no length":     {textOf(maxOpening + 1), 2},
		"with no session":    {textOf(keptAtMost + 1), 0},
		"as large as it may": {textOf(keptAtMost), 0},
	} {
		var seen []string
		handler := newBodyLimit().read(letGo(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			words, _ := io.ReadAll(r.Body)
			seen = append(seen, string(words))
		})))
		ids := map[string]bool{}
		for range 2 {
			seen = nil
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(c.body))
			if what == "with no length" {
				req.ContentLength = -1
			}
			if what != "with no session" {
				req.Header.Set("Mcp-Session-Id", "s")
			}
			handler.ServeHTTP(httptest.NewRecorder(), req)
			if len(seen) != 1+c.pings || seen[0] != c.body {
				t.Fatalf("%s: followed by %d pings, want %d", what, len(seen)-1, c.pings)
			}
			for _, words := range seen[1:] {
				var ping struct{ ID, Method string }
				if err := json.Unmarshal([]byte(words), &ping); err != nil || ping.Method != "ping" || len(ping.ID) < 20 {
					t.Errorf("%s: followed by %q, %v", what, words, err)
				}
				ids[ping.ID] = true
			}
		}
		if c.pings > 0 && len(ids) != 2 {
			t.Errorf("%s: two requests are followed by pings of %d ids", what, len(ids))
		}
	}
}

// Requests are held until they are answered, so a few at the limit of one are the memory of
// a pod: together they have a limit too, of which one credential leaves some to the others.
func TestRequestsUnderWayShareTheMemory(t *testing.T) {
	arrived, answer := make(chan struct{}, 64), make(chan struct{})
	answered := sync.OnceFunc(func() { close(answer) })
	srv := httptest.NewServer(anyoneWall(newBodyLimit().read(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		arrived <- struct{}{}
		<-answer
	}))))
	t.Cleanup(srv.Close)
	t.Cleanup(answered)
	type told struct {
		status int
		words  string
		header http.Header
	}
	full := textOf(maxRequestBody)
	answers := make(chan told, 64)
	send := func(who, body string) told {
		go func() {
			status, words, header := sentAs(t, srv.URL, who, "s", strings.NewReader(body))
			answers <- told{status, words, header}
		}()
		select {
		case <-arrived:
			return told{}
		case got := <-answers:
			return got
		}
	}
	held := 0
	for _, c := range []struct {
		who  string
		want []int // the answers to one after the other, 0 for one that is under way
	}{
		{"a", []int{0, 0, 429}},
		{"b", []int{0, 429}},
		{"c", []int{0, 429}},
		{"d", []int{503}},
	} {
		for i, want := range c.want {
			got := send(c.who, full)
			if got.status != want {
				t.Fatalf("request %d of %s is answered %d %q, want %d", i+1, c.who, got.status, got.words, want)
			}
			if want == 0 {
				held++
				continue
			}
			if got.header.Get("Retry-After") == "" || !strings.Contains(got.words, "send less at once") {
				t.Errorf("%s is refused with %q, which does not say what to do", c.who, got.words)
			}
		}
	}
	// A call as they mostly are finds room beside all of these, whoever makes it.
	for _, who := range []string{"a", "d"} {
		if got := send(who, callSlow); who == "d" && got.status != 0 {
			t.Errorf("a small call of %s is answered %d %q", who, got.status, got.words)
		} else if got.status == 0 {
			held++
		}
	}
	answered()
	for range held {
		if got := <-answers; got.status != http.StatusOK {
			t.Errorf("a request under way is answered %d %q", got.status, got.words)
		}
	}
	got := send("d", full)
	if got.status == 0 {
		got = <-answers
	}
	if got.status != http.StatusOK {
		t.Errorf("with every other answered, one of d is answered %d %q", got.status, got.words)
	}
}

// A request at both of its limits is let in where there is no other of its credential:
// told to wait, its client would do so for good.
func TestARequestAtItsLimitsFits(t *testing.T) {
	if cost := byteCosts*(maxRequestBody+bodyPart) + valueCosts*maxValues; cost > maxHeld/2 {
		t.Errorf("one request can take %d, and a credential has %d", cost, maxHeld/2)
	}
}

// serveSlow is a whole server with a tool that is under way until the test ends.
func serveSlow(t *testing.T) (addr string) {
	t.Helper()
	server, finish := slowTool()
	return serveOf(t, server, finish)
}

// serveOf serves server to alice and bob until the test is over, when finish ends its calls.
func serveOf(t *testing.T, server *sdk.Server, finish func()) (addr string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Serve(ctx, server, ln, RemoteOptions{Verifier: aliceAndBob()}) }()
	t.Cleanup(func() { finish(); stop(); <-done })
	return ln.Addr().String()
}

// asAlice is the head of a request to post length bytes, as it is sent.
func asAlice(session string, length int) string {
	if session != "" {
		session = "Mcp-Session-Id: " + session + "\r\n"
	}
	return strings.Replace(getAs(aliceToken), "GET / HTTP/1.1\r\n", "POST / HTTP/1.1\r\n"+session+"Content-Type: application/json\r\n"+
		"Accept: application/json, text/event-stream\r\nContent-Length: "+fmt.Sprint(length)+"\r\n", 1)
}

// A client whose request is on its way for long, over a bad line say, has no place that
// another of the same credential waits for: neither one of the requests under way nor a
// session.
func TestARequestThatHasNotComeHoldsNoPlace(t *testing.T) {
	addr := serveSlow(t)
	_, session := posted(t, "http://"+addr, aliceToken, "", initialize)
	for i := range maxServedEach + maxSessions {
		in := session
		if i >= maxServedEach {
			in = ""
		}
		_ = dialled(t, addr, asAlice(in, len(initialize))+initialize[:40])
	}
	time.Sleep(200 * time.Millisecond)
	for range maxSessions {
		if status, _ := posted(t, "http://"+addr, aliceToken, "", initialize); status != http.StatusOK {
			t.Errorf("a client is answered %d for the unfinished requests of another", status)
		}
	}
}

// The listener's own limit on requests is the server's too, and a call is one of them.
func TestServeLimitsTheRequestsOfOneCredential(t *testing.T) {
	addr := serveSlow(t)
	_, session := posted(t, "http://"+addr, aliceToken, "", initialize)
	call := func(id int) {
		words := strings.Replace(callSlow, `"id":2`, fmt.Sprintf(`"id":%d`, id), 1)
		_ = dialled(t, addr, asAlice(session, len(words))+words)
	}
	for id := range maxServedEach {
		call(100 + id)
	}
	for id, end := 200, time.Now().Add(5*time.Second); ; id++ {
		status, words, _ := sentAs(t, "http://"+addr, aliceToken, session, strings.NewReader(`{"jsonrpc":"2.0","id":3,"method":"ping"}`))
		if status == http.StatusTooManyRequests {
			if !strings.Contains(words, "wait for one to be answered") {
				t.Errorf("refused with %q", words)
			}
			return
		}
		if time.Now().After(end) {
			t.Fatalf("alice has %d requests under way, and one more is answered %d", maxServedEach, status)
		}
		// This one may have had the place of a call that came after it.
		call(id)
		time.Sleep(10 * time.Millisecond)
	}
}

func TestAnAnswerDoesNotRepeatALongAddress(t *testing.T) {
	addr := serveSlow(t)
	_, session := posted(t, "http://"+addr, aliceToken, "", initialize)
	_, words, _ := sentAs(t, "http://"+addr, aliceToken, session, strings.NewReader(
		`{"jsonrpc":"2.0","id":3,"method":"resources/read","params":{"uri":"`+strings.Repeat("<", 10_000)+`"}}`))
	if !strings.Contains(words, "not found") || len(words) > 2000 {
		t.Errorf("answered with %d bytes: %.200s", len(words), words)
	}
}

// A level that is none was kept for as long as the session, however long it was.
func TestALogLevelIsOneOfTheProtocols(t *testing.T) {
	addr := serveSlow(t)
	_, session := posted(t, "http://"+addr, aliceToken, "", initialize)
	set := func(level string) string {
		_, words, _ := sentAs(t, "http://"+addr, aliceToken, session, strings.NewReader(
			`{"jsonrpc":"2.0","id":3,"method":"logging/setLevel","params":{"level":"`+level+`"}}`))
		return words
	}
	if words := set("loud"); !strings.Contains(words, "no such log level") || !strings.Contains(words, "emergency") {
		t.Errorf("a level that is none is answered %q", words)
	}
	for _, level := range logLevels {
		if words := set(level); strings.Contains(words, "error") {
			t.Errorf("level %s is answered %q", level, words)
		}
	}
}
