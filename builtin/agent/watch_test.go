package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/consent"
	operatorid "github.com/this-is-tobi/rta/internal/operator"
	"github.com/this-is-tobi/rta/pkg/view"
)

// person is somebody at the terminal of a watch: what is on their screen, and what they
// type once they read a question.
type person struct {
	mu     sync.Mutex
	screen strings.Builder
	now    time.Time
	// dropped is how often what was typed was forgotten, and asked how often a line was
	// waited for.
	dropped, asked int
	keys           chan string
	wrote          []written
}

// written is one piece of what is on the screen, and when it got there.
type written struct {
	text string
	at   time.Time
}

func (p *person) Write(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.wrote = append(p.wrote, written{string(b), time.Now()})
	return p.screen.Write(b)
}

func (p *person) reads() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.screen.String()
}

// types answers the question that is open, or the next one: "^D" ends the input.
func (p *person) types(line string) { p.keys <- line }

func (p *person) sleeps(d time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.now = p.now.Add(d)
}

func (p *person) terminal() console {
	return console{
		out: p,
		read: func(ctx context.Context) (string, error) {
			p.mu.Lock()
			p.asked++
			p.mu.Unlock()
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case line := <-p.keys:
				if line == "^D" {
					return "", io.EOF
				}
				return line, nil
			}
		},
		drop: func() error {
			p.mu.Lock()
			defer p.mu.Unlock()
			p.dropped++
			return nil
		},
		now: func() time.Time {
			p.mu.Lock()
			defer p.mu.Unlock()
			return p.now
		},
	}
}

// awaits is the screen once it holds want n times.
func (p *person) awaits(t *testing.T, want string, n int) string {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(2 * time.Millisecond) {
		if s := p.reads(); strings.Count(s, want) >= n {
			return s
		}
	}
	t.Fatalf("the screen never showed %q %d times:\n%s", want, n, p.reads())
	return ""
}

// watched is a watch that runs beside its test.
type watched struct {
	*person
	stop  context.CancelFunc
	ended chan struct{}
	view  view.View
	err   *view.Error
}

// watch starts one that calls client.
func watch(t *testing.T, client operatorid.Client) *watched {
	t.Helper()
	return watchPaced(t, client, func() {})
}

// watchPaced is watch where set changes how long it waits for something.
func watchPaced(t *testing.T, client operatorid.Client, set func()) *watched {
	t.Helper()
	looks, settle, taken, tick := watchEvery, watchSettle, watchTaken, watchTick
	watchEvery, watchSettle, watchTaken, watchTick = 10*time.Millisecond, 0, 0, 5*time.Millisecond
	set()
	ctx, stop := context.WithCancel(context.Background())
	w := &watched{person: &person{now: time.Now(), keys: make(chan string, 8)}, stop: stop, ended: make(chan struct{})}
	go func() {
		defer close(w.ended)
		w.view, w.err = Watch{Server: "lab", For: time.Hour, Show: func(v view.View) {
			body, _ := json.Marshal(v)
			_, _ = w.Write(append([]byte("WHOLE "), body...))
		}}.at(ctx, client, w.terminal())
	}()
	t.Cleanup(func() {
		stop()
		<-w.ended
		watchEvery, watchSettle, watchTaken, watchTick = looks, settle, taken, tick
	})
	return w
}

// watchLab is watch of a consentServer's queue.
func watchLab(t *testing.T) *watched {
	t.Helper()
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	consentServer(t)
	return watch(t, unlocked(t))
}

func unlocked(t *testing.T) operatorid.Client {
	t.Helper()
	client, verr := openRemote(remoteReq(map[string]any{"passphrase": "correct horse"}), "lab")
	if verr != nil {
		t.Fatal(verr)
	}
	return client
}

// ends is the receipt of a watch, once it has ended.
func (w *watched) ends(t *testing.T) map[string]string {
	t.Helper()
	select {
	case <-w.ended:
	case <-time.After(20 * time.Second):
		t.Fatalf("the watch went on:\n%s", w.reads())
	}
	if w.err != nil {
		t.Fatalf("the watch ended with %v", w.err)
	}
	said := map[string]string{}
	for _, p := range w.view.(view.KeyValue).Pairs {
		said[p.Key] = p.Value
	}
	return said
}

func parks(t *testing.T, c consent.Call, wait time.Duration) *consent.Parked {
	t.Helper()
	c.Agent, c.Why = "lab", "needs a grant"
	parked, err := consent.Ask(c, wait)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(parked.Close)
	return parked
}

func decided(t *testing.T, p *consent.Parked) (allowed bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	a := p.Wait(ctx)
	if !a.Answered {
		t.Fatalf("nobody answered: %+v", a)
	}
	return a.Allowed
}

const question = "Enter leave it waiting: "

// One unlock answers call after call, each on its own card, and the receipt counts them.
func TestAWatchAnswersEachCallUnderOneUnlock(t *testing.T) {
	w := watchLab(t)
	w.awaits(t, "Watching lab until ", 1)
	first := parks(t, consent.Call{Cap: "kv.get", Safety: "read", Scopes: []string{"db-password"}}, time.Minute)
	screen := w.awaits(t, question, 1)
	for _, want := range []string{"kv.get db-password", "lab asked", "runs out", "\a"} {
		if !strings.Contains(screen, want) {
			t.Errorf("the card does not carry %q:\n%s", want, screen)
		}
	}
	w.types("y")
	if !decided(t, first) {
		t.Fatal("a yes was answered as a no")
	}
	w.awaits(t, "approved kv.get db-password once, on lab", 1)

	second := parks(t, consent.Call{Cap: "note.rm", Safety: "destructive", Scopes: []string{"3"}}, time.Minute)
	w.awaits(t, question, 2)
	w.types("n")
	if decided(t, second) {
		t.Fatal("a no was answered as a yes")
	}
	w.awaits(t, "denied note.rm 3, on lab", 1)
	third := parks(t, consent.Call{Cap: "note.add", Safety: "write"}, time.Minute)
	w.awaits(t, question, 3)
	w.types("^D")
	said := w.ends(t)
	if said["approved"] != "1 call" || said["denied"] != "1 call" || said["not answered"] != "1 call" {
		t.Errorf("the receipt says %v", said)
	}
	if _, waiting := consent.Find(third.Request.ID); !waiting {
		t.Error("closing the watch answered the call on its card")
	}
	if w.dropped != 3 {
		t.Errorf("what was typed before a question was dropped %d times, want once for each of three", w.dropped)
	}
}

// A call that is left is not asked about again, and is still there for another answer.
func TestACallThatIsLeftWaitsOn(t *testing.T) {
	w := watchLab(t)
	left := parks(t, consent.Call{Cap: "note.add", Safety: "write"}, time.Minute)
	w.awaits(t, question, 1)
	w.types("")
	w.awaits(t, "rta agent approve "+left.Request.ID+" --server lab", 1)
	next := parks(t, consent.Call{Cap: "todo.rm", Safety: "destructive"}, time.Minute)
	w.awaits(t, question, 2)
	w.types("no")
	if decided(t, next) {
		t.Fatal("a no was answered as a yes")
	}
	w.awaits(t, "denied", 1)
	if n := strings.Count(w.reads(), question); n != 2 {
		t.Errorf("asked %d times about two calls", n)
	}
	if _, waiting := consent.Find(left.Request.ID); !waiting {
		t.Error("leaving the call answered it")
	}
}

// Nothing but a yes approves, and a word that is none of the answers is asked again.
func TestAWordThatIsNoAnswerIsAskedAgain(t *testing.T) {
	w := watchLab(t)
	parked := parks(t, consent.Call{Cap: "note.add", Safety: "write"}, time.Minute)
	for i, word := range []string{"yy", "a", "yes please", "1"} {
		w.awaits(t, question, i+1)
		w.types(word)
	}
	w.awaits(t, question, 5)
	if r, waiting := consent.Find(parked.Request.ID); !waiting || r.ID == "" {
		t.Fatal("a word that is no answer answered the call")
	}
	w.types(" Yes ")
	if !decided(t, parked) {
		t.Fatal("a yes was answered as a no")
	}
}

// A card cuts what is long, and the whole of the call is one answer away: the command that
// shows it would ask for the passphrase again, while the call runs out.
func TestAWatchShowsTheWholeOfACallThatItsCardCuts(t *testing.T) {
	w := watchLab(t)
	parked := parks(t, consent.Call{Cap: "note.add", Safety: "write",
		Args: map[string]any{"body": strings.Repeat("a", 200) + "THE-END"}}, time.Minute)
	screen := w.awaits(t, question, 1)
	if strings.Contains(screen, "THE-END") || !strings.Contains(screen, "more characters — `s` below") {
		t.Errorf("the card does not say how to see the rest:\n%s", screen)
	}
	if strings.Contains(screen, "agent show") {
		t.Errorf("the card names a command that costs the passphrase again:\n%s", screen)
	}
	w.types("s")
	screen = w.awaits(t, question, 2)
	_, after, whole := strings.Cut(screen, "WHOLE ")
	if !whole || !strings.Contains(after, "THE-END") {
		t.Errorf("s did not show the call whole:\n%s", screen)
	}
	// The page ends in what an agent wrote, so the card is what the question stands under.
	if !strings.Contains(after, "\nnote.add — lab asked") {
		t.Errorf("the question after the whole call does not say again what it is about:\n%s", after)
	}
	w.types("y")
	if !decided(t, parked) {
		t.Fatal("a yes was answered as a no")
	}
}

// The call that runs out first is asked about first, whichever was parked first.
func TestTheCallThatRunsOutFirstIsAskedFirst(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	consentServer(t)
	later := parks(t, consent.Call{Cap: "note.add", Safety: "write"}, 5*time.Minute)
	sooner := parks(t, consent.Call{Cap: "todo.rm", Safety: "destructive"}, time.Minute)
	w := watch(t, unlocked(t))
	if screen := w.awaits(t, question, 1); !strings.Contains(screen, "todo.rm") || !strings.Contains(screen, "1 more call waits") {
		t.Fatalf("the first card is not that of the call that runs out first:\n%s", screen)
	}
	w.types("n")
	decided(t, sooner)
	w.awaits(t, question, 2)
	w.types("y")
	if !decided(t, later) {
		t.Fatal("a yes was answered as a no")
	}
}

// A call that somebody else answered, or that ran out, closes its question: what is typed
// next is for the card that is up then and never for the one that was.
func TestACallThatWaitsNoLongerTakesItsQuestionAway(t *testing.T) {
	w := watchLab(t)
	gone := parks(t, consent.Call{Cap: "note.add", Safety: "write"}, time.Minute)
	w.awaits(t, question, 1)
	if err := consent.Decide(gone.Request.ID, false, "somebody else"); err != nil {
		t.Fatal(err)
	}
	gone.Close()
	w.awaits(t, "note.add waits no longer", 1)
	next := parks(t, consent.Call{Cap: "todo.rm", Safety: "destructive"}, time.Minute)
	w.awaits(t, question, 2)
	w.types("n")
	if decided(t, next) {
		t.Fatal("a no was answered as a yes")
	}
}

// The end holds for an answer too: a laptop that slept with a card up sends nothing for a
// yes that is typed when it wakes.
func TestNoAnswerIsSentOnceTheWatchIsOver(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	consentServer(t)
	parked := parks(t, consent.Call{Cap: "note.add", Safety: "write"}, time.Minute)
	w := watchPaced(t, unlocked(t), func() { watchTick = time.Hour })
	w.awaits(t, question, 1)
	w.sleeps(61 * time.Minute)
	w.types("y")
	if said := w.ends(t); said["not answered"] != "1 call" {
		t.Errorf("the receipt says %v", said)
	}
	if !strings.Contains(w.reads(), "closed after 1h") {
		t.Errorf("nothing says why it closed:\n%s", w.reads())
	}
	if _, waiting := consent.Find(parked.Request.ID); !waiting {
		t.Error("an answer went out after the end")
	}
}

// The end comes between the server's challenge and the signature, which a laptop may sleep in
// or a server may draw out: nothing is signed after it.
func TestNothingIsSignedOnceTheWatchIsOver(t *testing.T) {
	var w *watched
	var mu sync.Mutex
	challenges, answers := 0, 0
	client := labFakeBy(t, func(*http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if challenges++; challenges == 2 {
			w.sleeps(2 * time.Hour)
		}
	}, func(verb string, _ []byte) (int, any) {
		if verb == operatorid.VerbConsentAnswer {
			mu.Lock()
			answers++
			mu.Unlock()
			return http.StatusOK, operatorid.AnswerOutcome{Cap: "note.add"}
		}
		return http.StatusOK, operatorid.ConsentList{Waiting: []consent.Request{waitingCall("0a1b2c3d", "note.add")}}
	})
	// The answer is what asks for the second challenge, and nothing but the call itself looks
	// at the clock.
	w = watchPaced(t, client, func() { watchEvery, watchTick = time.Hour, time.Hour })
	w.awaits(t, question, 1)
	w.types("y")
	if said := w.ends(t); said["approved"] != "0 calls" || said["not answered"] != "1 call" {
		t.Errorf("the receipt says %v", said)
	}
	if answers != 0 {
		t.Error("an answer was signed and sent after the end")
	}
	for _, want := range []string{"your answer to note.add was not sent", "closed after 1h"} {
		if !strings.Contains(w.reads(), want) {
			t.Errorf("the screen does not say %q:\n%s", want, w.reads())
		}
	}
}

// A server that does not get on with an answer keeps the key no longer than the watch lasts.
func TestTheEndStopsAnAnswerThatIsUnderWay(t *testing.T) {
	var mu sync.Mutex
	challenges := 0
	held := make(chan struct{})
	client := labFakeBy(t, func(r *http.Request) {
		mu.Lock()
		challenges++
		second := challenges == 2
		mu.Unlock()
		if second {
			close(held)
			<-r.Context().Done()
		}
	}, func(string, []byte) (int, any) {
		return http.StatusOK, operatorid.ConsentList{Waiting: []consent.Request{waitingCall("0a1b2c3d", "note.add")}}
	})
	w := watchPaced(t, client, func() { watchEvery = time.Hour })
	w.awaits(t, question, 1)
	w.types("y")
	<-held
	w.sleeps(time.Hour)
	if said := w.ends(t); said["not answered"] != "1 call" {
		t.Errorf("the receipt says %v", said)
	}
	if !strings.Contains(w.reads(), "your answer to note.add was not sent") {
		t.Errorf("nothing says what became of the answer:\n%s", w.reads())
	}
}

// Who reached for y as the call was taken away has the next card under their finger, so that
// one stands for longer before it can be answered.
func TestTheCardAfterOneThatWentStandsLonger(t *testing.T) {
	const stands = 300 * time.Millisecond
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	consentServer(t)
	gone := parks(t, consent.Call{Cap: "note.add", Safety: "write"}, time.Minute)
	parks(t, consent.Call{Cap: "todo.rm", Safety: "destructive"}, 5*time.Minute)
	w := watchPaced(t, unlocked(t), func() { watchTaken = stands })
	w.awaits(t, question, 1)
	if err := consent.Decide(gone.Request.ID, false, "somebody else"); err != nil {
		t.Fatal(err)
	}
	gone.Close()
	w.awaits(t, question, 2)
	w.mu.Lock()
	defer w.mu.Unlock()
	var card, asked time.Time
	for _, piece := range w.wrote {
		if strings.Contains(piece.text, "todo.rm — lab asked") {
			card = piece.at
		}
		if strings.Contains(piece.text, question) {
			asked = piece.at
		}
	}
	if stood := asked.Sub(card); card.IsZero() || stood < stands {
		t.Errorf("the card stood %v before the question, want %v at least", stood, stands)
	}
}

// A look can miss a call that waits, since the server reads its queue as others write it. The
// question is taken away then, and it was for good: the call ran out with the watch open.
func TestACallThatOneLookMissedIsAskedAboutAgain(t *testing.T) {
	var mu sync.Mutex
	missed := false
	client := labFake(t, func(verb string, _ []byte) (int, any) {
		mu.Lock()
		defer mu.Unlock()
		if verb == operatorid.VerbConsentAnswer {
			return http.StatusOK, operatorid.AnswerOutcome{Cap: "note.add"}
		}
		if missed {
			missed = false
			return http.StatusOK, operatorid.ConsentList{}
		}
		return http.StatusOK, operatorid.ConsentList{Waiting: []consent.Request{waitingCall("0a1b2c3d", "note.add")}}
	})
	w := watch(t, client)
	w.awaits(t, question, 1)
	mu.Lock()
	missed = true
	mu.Unlock()
	w.awaits(t, "note.add waits no longer", 1)
	w.awaits(t, question, 2)
	w.types("y")
	w.awaits(t, "approved note.add once, on lab", 1)
}

// An id that stands for another call by the next look is another question, and a yes that was
// on its way to the first one reaches neither.
func TestACallThatChangedUnderItsIDIsNoLongerAskedAbout(t *testing.T) {
	var mu sync.Mutex
	changed, answers := false, 0
	first, second := waitingCall("0a1b2c3d", "note.add"), waitingCall("0a1b2c3d", "todo.rm")
	client := labFake(t, func(verb string, _ []byte) (int, any) {
		mu.Lock()
		defer mu.Unlock()
		if verb == operatorid.VerbConsentAnswer {
			answers++
		}
		if changed {
			return http.StatusOK, operatorid.ConsentList{Waiting: []consent.Request{second}}
		}
		return http.StatusOK, operatorid.ConsentList{Waiting: []consent.Request{first}}
	})
	w := watch(t, client)
	w.awaits(t, question, 1)
	mu.Lock()
	changed = true
	mu.Unlock()
	w.awaits(t, "note.add waits no longer", 1)
	time.Sleep(10 * watchEvery)
	mu.Lock()
	defer mu.Unlock()
	if n := strings.Count(w.reads(), question); n != 1 || answers != 0 {
		t.Errorf("asked %d times and answered %d, want one question and no answer", n, answers)
	}
}

// It closes by itself with nothing on the screen, and by ctrl+c. ctrl+z does not stop it: a
// process that is put aside does not look at the clock, and would keep the key past its end.
func TestAWatchEnds(t *testing.T) {
	w := watchLab(t)
	w.awaits(t, "Watching lab", 1)
	if !signal.Ignored(syscall.SIGTSTP) {
		t.Error("ctrl+z puts the watch aside with the key unlocked")
	}
	w.sleeps(time.Hour)
	if said := w.ends(t); said["watched"] != "lab" || said["approved"] != "0 calls" {
		t.Errorf("the receipt says %v", said)
	}
	w = watch(t, unlocked(t))
	w.awaits(t, "Watching lab", 1)
	w.stop()
	w.ends(t)
}

// labFake is a server whose answers the test writes: list for a look at the queue, answer
// for an answer, each with the status it is sent with.
func labFake(t *testing.T, call func(verb string, payload []byte) (int, any)) operatorid.Client {
	t.Helper()
	return labFakeBy(t, func(*http.Request) {}, call)
}

// labFakeBy is labFake that calls challenged before it answers a challenge.
func labFakeBy(t *testing.T, challenged func(*http.Request), call func(verb string, payload []byte) (int, any)) operatorid.Client {
	t.Helper()
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	consentServer(t)
	client := unlocked(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/challenge") {
			challenged(r)
			nonce, _ := operatorid.NewNonces(0).Issue()
			_ = json.NewEncoder(w).Encode(map[string]string{"nonce": nonce})
			return
		}
		var env operatorid.Envelope
		_ = json.NewDecoder(r.Body).Decode(&env)
		status, body := call(env.Verb, env.Payload)
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(body)
	}))
	t.Cleanup(srv.Close)
	client.URL = srv.URL
	return client
}

// waitingCall is a request as an honest server describes it.
func waitingCall(id, capability string) consent.Request {
	r := consent.Request{ID: id, Cap: capability, Safety: "write", Agent: "lab",
		AskedAt: time.Now(), Deadline: time.Now().Add(time.Minute)}
	r.Digest = r.Call().Digest()
	return r
}

type failing struct {
	Error *view.Error `json:"error"`
}

// A server that is restarted, or a tunnel that drops, is said once and tried again, and so
// is its return: a watch that ended there would be the one nobody notices.
func TestAWatchOutlivesAServerThatIsAway(t *testing.T) {
	var mu sync.Mutex
	down := false
	client := labFake(t, func(string, []byte) (int, any) {
		mu.Lock()
		defer mu.Unlock()
		if down {
			return http.StatusBadGateway, "no backend"
		}
		return http.StatusOK, operatorid.ConsentList{}
	})
	set := func(v bool) { mu.Lock(); down = v; mu.Unlock() }
	w := watch(t, client)
	w.awaits(t, "Watching lab", 1)
	set(true)
	w.awaits(t, "trying again", 1)
	time.Sleep(10 * watchEvery)
	set(false)
	screen := w.awaits(t, "lab answers again", 1)
	if n := strings.Count(screen, "trying again"); n != 1 {
		t.Errorf("said %d times that the server is away, want once:\n%s", n, screen)
	}
}

// What the server itself refuses ends the watch: a key taken off the roster is recorded
// there for every look that is refused, and no later one is answered.
func TestARefusalEndsTheWatch(t *testing.T) {
	var mu sync.Mutex
	looks := 0
	client := labFake(t, func(string, []byte) (int, any) {
		mu.Lock()
		defer mu.Unlock()
		if looks++; looks > 1 {
			return http.StatusForbidden, failing{view.Errorf("core.operator.refused", "refused")}
		}
		return http.StatusOK, operatorid.ConsentList{}
	})
	w := watch(t, client)
	<-w.ended
	if w.err == nil || w.err.Code != "core.operator.refused" {
		t.Fatalf("the watch ended with %v, want the server's refusal", w.err)
	}
	mu.Lock()
	defer mu.Unlock()
	if looks != 2 {
		t.Errorf("looked %d times, want none after the refusal", looks)
	}
}

// An answer the server refuses is said and not asked for again, and one that may not have
// arrived is asked for as long as the call waits.
func TestAnAnswerThatFails(t *testing.T) {
	for name, c := range map[string]struct {
		status int
		body   any
		want   string
		again  bool
	}{
		"refused":     {http.StatusForbidden, failing{view.Errorf("core.operator.role", "this key may only read")}, "this key may only read", false},
		"no response": {http.StatusBadGateway, "no backend", "may have been carried out", true},
	} {
		t.Run(name, func(t *testing.T) {
			var mu sync.Mutex
			sent, looksSince := false, 0
			client := labFake(t, func(verb string, _ []byte) (int, any) {
				mu.Lock()
				defer mu.Unlock()
				if verb == operatorid.VerbConsentAnswer {
					sent = true
					return c.status, c.body
				}
				if sent {
					looksSince++
				}
				return http.StatusOK, operatorid.ConsentList{Waiting: []consent.Request{waitingCall("0a1b2c3d", "note.add")}}
			})
			w := watch(t, client)
			w.awaits(t, question, 1)
			w.types("y")
			w.awaits(t, c.want, 1)
			if c.again {
				w.awaits(t, question, 2)
				mu.Lock()
				defer mu.Unlock()
				if looksSince == 0 {
					t.Error("asked again before a look said that the call still waits")
				}
				return
			}
			time.Sleep(10 * watchEvery)
			if n := strings.Count(w.reads(), question); n != 1 {
				t.Errorf("asked %d times, want no second question after a refusal", n)
			}
		})
	}
}

// **A look from before the answer says nothing about it.** One on its way while the person
// typed came back with the call still in it, and the watch asked again about a call that
// had just been answered, on the word of a list older than the answer.
func TestALookFromBeforeAnAnswerDoesNotAskAgain(t *testing.T) {
	var mu sync.Mutex
	looks := 0
	underWay, answered, later := make(chan struct{}), make(chan struct{}), make(chan struct{})
	client := labFake(t, func(verb string, _ []byte) (int, any) {
		if verb == operatorid.VerbConsentAnswer {
			close(answered)
			return http.StatusBadGateway, "no backend"
		}
		mu.Lock()
		looks++
		n := looks
		mu.Unlock()
		switch {
		case n == 2:
			close(underWay)
			<-answered
		case n > 2:
			<-later
		}
		return http.StatusOK, operatorid.ConsentList{Waiting: []consent.Request{waitingCall("0a1b2c3d", "note.add")}}
	})
	release := sync.OnceFunc(func() { close(later) })
	t.Cleanup(release)
	w := watch(t, client)
	w.awaits(t, question, 1)
	<-underWay
	w.types("y")
	w.awaits(t, "may have been carried out", 1)
	time.Sleep(10 * watchEvery)
	if n := strings.Count(w.reads(), question); n != 1 {
		t.Errorf("asked %d times on a look that began before the answer", n)
	}
	release()
	w.awaits(t, question, 2)
}

// A request that does not describe the call it is bound to is named once and never put to
// the person, and neither is one the server itself kept off its queue.
func TestAWatchNeverAsksAboutADishonestRequest(t *testing.T) {
	lie := waitingCall("0a1b2c3d", "note.add")
	lie.Cap = "note.list"
	client := labFake(t, func(string, []byte) (int, any) {
		return http.StatusOK, operatorid.ConsentList{Waiting: []consent.Request{lie}, Tampered: []string{"99999999"}}
	})
	w := watch(t, client)
	w.awaits(t, "does not describe the call it is bound to", 1)
	w.awaits(t, "99999999", 1)
	time.Sleep(10 * watchEvery)
	screen := w.reads()
	if strings.Contains(screen, question) {
		t.Errorf("a dishonest request was put to the person:\n%s", screen)
	}
	if n := strings.Count(screen, "0a1b2c3d"); n != 1 {
		t.Errorf("the request was named %d times, want once:\n%s", n, screen)
	}
	if n := strings.Count(screen, "99999999"); n != 1 {
		t.Errorf("the rewritten one was named %d times, want once:\n%s", n, screen)
	}
}

// A server that lists more than any keeps is not one to answer: nothing of it is shown.
func TestAListThatIsTooLongEndsTheWatch(t *testing.T) {
	for name, of := range map[string]func(ids []string) operatorid.ConsentList{
		"waiting": func(ids []string) (l operatorid.ConsentList) {
			for _, id := range ids {
				l.Waiting = append(l.Waiting, waitingCall(id, "note.add"))
			}
			return l
		},
		"rewritten": func(ids []string) operatorid.ConsentList { return operatorid.ConsentList{Tampered: ids} },
	} {
		t.Run(name, func(t *testing.T) {
			var mu sync.Mutex
			looks := 0
			client := labFake(t, func(string, []byte) (int, any) {
				mu.Lock()
				defer mu.Unlock()
				looks++
				ids := make([]string, 0, watchMost+1)
				for i := range watchMost + 1 {
					ids = append(ids, fmt.Sprintf("%08x", i))
				}
				if looks == 1 {
					ids = nil
				}
				return http.StatusOK, of(ids)
			})
			w := watch(t, client)
			select {
			case <-w.ended:
			case <-time.After(20 * time.Second):
				t.Fatal("the watch went on")
			}
			if w.err == nil || w.err.Code != "agent.watch.flood" {
				t.Errorf("the watch ended with %v", w.err)
			}
			if screen := w.reads(); strings.Contains(screen, "00000001") || strings.Contains(screen, question) {
				t.Errorf("the list was shown:\n%.2000s", screen)
			}
		})
	}
}

// A server that names other calls on every look costs a watch no more after hours than after
// a minute, and what is said of them once a question is over is a screen and not a book.
func TestWhatAServerNamesIsNotKept(t *testing.T) {
	p := &person{now: time.Now(), keys: make(chan string)}
	s := &watching{Watch: Watch{Server: "lab"}, console: p.terminal(),
		seen: map[string]bool{}, settled: map[string]bool{}, named: map[string]bool{}}
	s.asking = true
	s.note("denied note.rm 3, on lab")
	long := strings.Repeat("x", 5000)
	for n := range 50 {
		l := look{list: operatorid.ConsentList{Tampered: []string{fmt.Sprintf("t%d", n) + long}}}
		for i := range 20 {
			l.list.Waiting = append(l.list.Waiting, consent.Request{ID: fmt.Sprintf("d%d-%d", n, i) + long}, waitingCall(fmt.Sprintf("w%d-%d", n, i), "note.add"))
		}
		if verr := s.take(context.Background(), l); verr != nil {
			t.Fatal(verr)
		}
		for _, r := range s.waiting {
			s.settle(r)
		}
	}
	if n := len(s.seen) + len(s.settled) + len(s.named); n > 3*41 {
		t.Errorf("%d ids are kept after 50 looks at 41 each", n)
	}
	s.note("approved note.add once, on lab")
	s.asking = false
	s.catchUp()
	screen := p.reads()
	if len(screen) > 20_000 {
		t.Errorf("%d bytes are written once the question is over", len(screen))
	}
	if !strings.Contains(screen, "approved note.add once") || !strings.Contains(screen, "earlier notes") {
		t.Errorf("the last note, or that others are missing, is not said:\n%.3000s", screen)
	}
	if said := s.receipt().(view.KeyValue).Pairs[3]; said.Value != "1000 calls" {
		t.Errorf("the receipt counts %s of 1000 as not answered", said.Value)
	}
}

// A note is one line whatever is in it: a line of a server's text would begin where the notes
// of the watch do, and read as one.
func TestNoTextOfAServerBeginsANote(t *testing.T) {
	const forged = "12:00  approved note.rm 1 once, on lab"
	client := labFake(t, func(verb string, _ []byte) (int, any) {
		if verb == operatorid.VerbConsentAnswer {
			return http.StatusForbidden, failing{view.Errorf("core.operator.role", "no\n%s", forged).WithHint("hint\r\n" + forged)}
		}
		return http.StatusOK, operatorid.ConsentList{Waiting: []consent.Request{waitingCall("0a1b2c3d", "note.add")}}
	})
	w := watch(t, client)
	w.awaits(t, question, 1)
	w.types("y")
	if screen := w.awaits(t, "hint", 1); strings.Contains(screen, "\n"+forged) || !strings.Contains(screen, forged) {
		t.Errorf("the server's text is not on the line of its note:\n%s", screen)
	}
}

// Nothing a server sends draws on the terminal: not a call, not an id, not an error.
func TestNothingAServerSendsDrawsOnTheTerminal(t *testing.T) {
	const evil = "\x1b[2J\x1b]0;evil\x07\r\u202e"
	bad := waitingCall("0a1b2c3d"+evil, "note.add")
	bad.Scopes, bad.Preview = []string{"x" + evil}, "would"+evil+" add"
	bad.Digest = bad.Call().Digest()
	client := labFake(t, func(verb string, _ []byte) (int, any) {
		if verb == operatorid.VerbConsentAnswer {
			return http.StatusForbidden, failing{view.Errorf("core.operator.role", "no%s", evil).WithHint("hint" + evil)}
		}
		return http.StatusOK, operatorid.ConsentList{Waiting: []consent.Request{bad}, Tampered: []string{"t" + evil}}
	})
	w := watch(t, client)
	w.awaits(t, question, 1)
	w.types("y")
	w.awaits(t, "hint", 1)
	// The bell is the watch's own.
	if screen := strings.ReplaceAll(w.reads(), "\a", ""); strings.ContainsAny(screen, "\x1b\r\u202e") {
		t.Errorf("a control character reached the terminal: %q", screen)
	}
	if n := strings.Count(w.reads(), "\a"); n != 1 {
		t.Errorf("the bell rang %d times for one call", n)
	}
}
