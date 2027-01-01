package operator

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// aChallenge is a server's answer with a nonce of the form every server makes.
func aChallenge(t *testing.T) string {
	t.Helper()
	nonce, err := NewNonces(0).Issue()
	if err != nil {
		t.Error(err)
	}
	return `{"nonce":"` + nonce + `"}`
}

// A caller that may sign for a while only is asked again once the challenge is here, and
// nothing is signed when it says no.
func TestNothingIsSignedWhenTheCallerSaysNoMore(t *testing.T) {
	freshHome(t)
	s, verr := Init("p")
	if verr != nil {
		t.Fatal(verr)
	}
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path)
		_, _ = io.WriteString(w, aChallenge(t))
	}))
	defer srv.Close()
	over := view.Errorf("test.over", "over")
	c := Client{URL: srv.URL, Signer: s, Still: func() *view.Error {
		asked = append(asked, "still")
		return over
	}}
	if verr := c.Call(context.Background(), VerbConsentAnswer, nil, nil); verr != over {
		t.Errorf("the call ended with %v", verr)
	}
	if got := strings.Join(asked, " "); got != "/operator/v1/challenge still" {
		t.Errorf("asked %q, want the challenge and then the caller", got)
	}
}

// A call that changes something and was delivered may have been carried out, whatever became
// of its answer. "cannot reach", with a hint about the url, left a grant that stands to
// whoever read it as one that was never issued.
func TestAChangeThatWasDeliveredAndNotAnsweredIsNotCalledUnreachable(t *testing.T) {
	freshHome(t)
	s, verr := Init("p")
	if verr != nil {
		t.Fatal(verr)
	}
	arrived := make(chan struct{}, 1)
	ends := map[string]func(http.ResponseWriter, *http.Request){
		"the caller hung up": func(_ http.ResponseWriter, r *http.Request) {
			_, _ = io.Copy(io.Discard, r.Body)
			arrived <- struct{}{}
			<-r.Context().Done()
		},
		"the connection broke": func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) },
		"half an answer":       func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `{"target":`) },
		"a proxy gave up":      func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusGatewayTimeout) },
	}
	for name, end := range ends {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/challenge") {
				_, _ = io.WriteString(w, aChallenge(t))
				return
			}
			end(w, r)
		}))
		c := Client{URL: srv.URL, Signer: s}
		call := func(verb string, payload any) (code, hint string) {
			ctx, stop := context.WithCancel(context.Background())
			defer stop()
			go func() {
				select {
				case <-arrived:
					stop()
				case <-ctx.Done():
				}
			}()
			var out struct{}
			verr := c.Call(ctx, verb, payload, &out)
			if verr == nil {
				t.Fatalf("%s: %s succeeded", name, verb)
			}
			return verr.Code, verr.Hint
		}
		for verb, look := range map[string]string{
			VerbGrantIssue: "`rta grant list --server", VerbGrantRevoke: "`rta grant list --server",
			VerbConsentAnswer: "`rta agent pending --server", VerbLockAdd: "`rta lock list --server", VerbLockRm: "`rta lock list --server",
		} {
			if code, hint := call(verb, nil); code != "core.operator.unanswered" || !strings.Contains(hint, look) {
				t.Errorf("%s: %s is %s (%s), want core.operator.unanswered with %s", name, verb, code, hint, look)
			}
		}
		for verb, payload := range map[string]any{
			VerbStatus: nil, VerbGrantList: nil, VerbConsentList: nil, VerbLockList: nil,
			VerbGrantPrepare: nil, VerbGrantRevoke: RevokeSpec{DryRun: true},
		} {
			if code, _ := call(verb, payload); code == "core.operator.unanswered" {
				t.Errorf("%s: %s, which changes nothing, is said to be carried out perhaps", name, verb)
			}
		}
		srv.Close()
	}
}

// What was not delivered was not carried out: a server that is gone when the call is made, one
// whose way there leads elsewhere, and a proxy that turns the call away are told as before.
func TestAChangeThatWasNotDeliveredIsNotSaidToBeCarriedOutPerhaps(t *testing.T) {
	freshHome(t)
	s, verr := Init("p")
	if verr != nil {
		t.Fatal(verr)
	}
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Connection", "close")
		_, _ = io.WriteString(w, aChallenge(t))
		_ = srv.Listener.Close()
	}))
	defer srv.Close()
	if verr := (Client{URL: srv.URL, Signer: s}).Call(context.Background(), VerbGrantIssue, nil, nil); verr == nil || verr.Code != "core.operator.unreachable" {
		t.Errorf("a server that is gone: %+v, want core.operator.unreachable", verr)
	}
	to := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/challenge") {
			_, _ = io.WriteString(w, aChallenge(t))
			return
		}
		http.Redirect(w, r, "http://login.example/", http.StatusFound)
	}))
	defer to.Close()
	if verr := (Client{URL: to.URL, Signer: s}).Call(context.Background(), VerbGrantIssue, nil, nil); verr == nil || verr.Code != "core.operator.unreachable" {
		t.Errorf("a sign-in page in front of it: %+v, want core.operator.unreachable", verr)
	}
	turned := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/challenge") {
			_, _ = io.WriteString(w, aChallenge(t))
			return
		}
		w.WriteHeader(http.StatusForbidden)
	}))
	defer turned.Close()
	if verr := (Client{URL: turned.URL, Signer: s}).Call(context.Background(), VerbGrantIssue, nil, nil); verr == nil || verr.Code != "core.operator.protocol" {
		t.Errorf("a proxy that let nobody by: %+v, want core.operator.protocol", verr)
	}
}
