package mcp

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/modelcontextprotocol/go-sdk/auth"

	"github.com/this-is-tobi/rta/internal/testenv"
)

// keyRequests is a transport that counts the requests for the signing keys and hands
// each to ask, where there is one, to answer with an error or to send elsewhere.
type keyRequests struct {
	asked atomic.Int32
	ask   func(r *http.Request) error
}

func (k *keyRequests) RoundTrip(r *http.Request) (*http.Response, error) {
	if strings.HasSuffix(r.URL.Path, "/jwks") {
		k.asked.Add(1)
		if r = r.Clone(r.Context()); k.ask != nil {
			if err := k.ask(r); err != nil {
				return nil, err
			}
		}
	}
	return http.DefaultTransport.RoundTrip(r)
}

// asOIDCTransport has discovery and the signing keys fetched through k until the test ends.
func (k *keyRequests) asOIDCTransport(t *testing.T) {
	t.Helper()
	saved := oidcTransport
	oidcTransport = func() http.RoundTripper { return k }
	t.Cleanup(func() { oidcTransport = saved })
}

// holdKeysApart sets keysApart, and puts it back when the test ends.
func holdKeysApart(t *testing.T, apart time.Duration) {
	t.Helper()
	saved := keysApart
	keysApart = apart
	t.Cleanup(func() { keysApart = saved })
}

// acceptedSoon is nil once token is accepted, and the last refusal when it is not within
// a few seconds. go-oidc hands a request's answer to the token that waited for it before
// it forgets the request, and a token that comes in between is refused with that answer,
// so the first one after a refusal may be, where the next is not.
func acceptedSoon(t *testing.T, verify auth.TokenVerifier, token string) error {
	t.Helper()
	var err error
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		if _, err = verify(t.Context(), token, nil); err == nil {
			return nil
		}
	}
	return err
}

// go-oidc has one request for the keys in flight at a time, and every token that
// needs them waits for it, on no deadline of its own: an identity provider that took
// the connection and never answered held every sign-in, after it was answering again
// as well. The request ends by itself, and a later token asks again: not each one
// while the provider is in trouble, but the first once keysApart is over.
func TestAStalledRequestForTheKeysEndsAndALaterTokenAsksAgain(t *testing.T) {
	issuer, _, sign := fakeOIDCProvider(t)
	holdKeysApart(t, time.Hour)
	stalled := &keyRequests{ask: func(r *http.Request) error {
		ends, bounded := r.Context().Deadline()
		if !bounded || time.Until(ends) > oidcDiscoveryTimeout {
			t.Errorf("the request for the keys ends at %v (bounded: %v), want within %s", ends, bounded, oidcDiscoveryTimeout)
		}
		// What it ends in, without the wait.
		return context.DeadlineExceeded
	}}
	stalled.asOIDCTransport(t)
	verify := newOIDCVerifier(t, issuer, []string{testSubject})
	token := sign(validClaims(issuer))
	for range 3 {
		if _, err := verify(t.Context(), token, nil); err == nil {
			t.Fatal("a token was accepted with no key to check it")
		}
	}
	if n := stalled.asked.Load(); n != 1 {
		t.Errorf("three tokens asked an identity provider that does not answer %d times, want 1", n)
	}
	stalled.ask, keysApart = nil, 0
	if err := acceptedSoon(t, verify, token); err != nil {
		t.Errorf("the identity provider answers again, and a valid token is refused: %v", err)
	}
}

// A token is checked against the keys before anything has shown who made it, and
// go-oidc asks for them again when none it holds signs it. What the token says of
// itself is enough to refuse one that is not for this server, and the keys are asked
// for once in a while for all the rest together.
func TestMadeUpTokensDoNotEachAskForTheKeys(t *testing.T) {
	issuer, _, sign := fakeOIDCProvider(t)
	holdKeysApart(t, time.Hour)
	keys := &keyRequests{}
	keys.asOIDCTransport(t)
	verify := newOIDCVerifier(t, issuer, []string{testSubject})
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key},
		(&jose.SignerOptions{}).WithHeader("kid", "made-up"))
	if err != nil {
		t.Fatal(err)
	}
	refuse := func(what string, claims jwt.Claims, asked int32) {
		t.Helper()
		token, err := jwt.Signed(signer).Claims(claims).Serialize()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := verify(t.Context(), token, nil); err == nil {
			t.Fatalf("%s: a token the issuer did not sign was accepted", what)
		}
		if n := keys.asked.Load(); n != asked {
			t.Errorf("%s: the keys were asked for %d times, want %d", what, n, asked)
		}
	}
	elsewhere, forAnother, expired := validClaims("https://nobody.example.invalid"), validClaims(issuer), validClaims(issuer)
	forAnother.Audience = jwt.Audience{"somebody-elses-app"}
	expired.Expiry = jwt.NewNumericDate(time.Now().Add(-time.Hour))
	refuse("another issuer's", elsewhere, 0)
	refuse("for another audience", forAnother, 0)
	refuse("expired", expired, 0)
	for range 5 {
		refuse("with an unknown key", validClaims(issuer), 1)
	}
	if _, err := verify(t.Context(), sign(validClaims(issuer)), nil); err != nil {
		t.Errorf("a valid token is refused after them: %v", err)
	}
	if n := keys.asked.Load(); n != 1 {
		t.Errorf("a token signed with a key that is known asked for the keys: %d requests, want 1", n)
	}
}

// The check of what a token says of itself does not look at its signature, and is
// never the one that lets a token in.
func TestATokenWithNoSignatureIsRefused(t *testing.T) {
	issuer, _, _ := fakeOIDCProvider(t)
	verify := newOIDCVerifier(t, issuer, []string{testSubject})
	claims, err := json.Marshal(validClaims(issuer))
	if err != nil {
		t.Fatal(err)
	}
	enc := base64.RawURLEncoding.EncodeToString
	if _, err := verify(t.Context(), enc([]byte(`{"alg":"none"}`))+"."+enc(claims)+".", nil); err == nil {
		t.Error("a token with no signature was accepted")
	}
}

// A key the issuer starts to sign with is learnt from the first token that uses it,
// once the keys may be asked for again.
func TestATokenSignedWithANewKeyIsAccepted(t *testing.T) {
	issuer, _, before := fakeOIDCProvider(t)
	next, _, after := fakeOIDCProvider(t)
	keys := &keyRequests{}
	keys.asOIDCTransport(t)
	holdKeysApart(t, time.Hour)
	verify := newOIDCVerifier(t, issuer, []string{testSubject})
	if _, err := verify(t.Context(), before(validClaims(issuer)), nil); err != nil {
		t.Fatalf("the first token is refused: %v", err)
	}
	keys.ask = func(r *http.Request) error {
		r.URL.Host = strings.TrimPrefix(next, "http://")
		return nil
	}
	if _, err := verify(t.Context(), after(validClaims(issuer)), nil); err == nil || keys.asked.Load() != 1 {
		t.Errorf("err = %v after %d requests for the keys, want one request and the token to wait", err, keys.asked.Load())
	}
	keysApart = 0
	if err := acceptedSoon(t, verify, after(validClaims(issuer))); err != nil {
		t.Errorf("a token signed with the issuer's new key is refused: %v", err)
	}
}

// A request that comes too soon is answered with what the last one got: of two tokens
// that are the first at once, one may ask just after the other was answered, and its
// key is in that answer.
func TestKeysAskedForTooSoonAreTheLastOnesAgain(t *testing.T) {
	holdKeysApart(t, time.Hour)
	issuer, _, _ := fakeOIDCProvider(t)
	keys := &keyRequests{}
	client := &http.Client{Transport: &pacedKeys{next: keys}}
	var bodies [2]string
	for i := range bodies {
		resp, err := client.Get(issuer + "/jwks")
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("answered %d, %v", resp.StatusCode, err)
		}
		bodies[i] = string(body)
	}
	if n := keys.asked.Load(); n != 1 || bodies[0] == "" || bodies[0] != bodies[1] {
		t.Errorf("%d requests went out, answered %q and %q, want one and the same", n, bodies[0], bodies[1])
	}
}

// go-oidc quotes a token's header as it is, and nobody has to have signed one for it to be
// read: a line break in a name there began a line of the log that rta had not written.
func TestARejectedTokenWritesOneLineOfTheLog(t *testing.T) {
	issuer, _, _ := fakeOIDCProvider(t)
	var log strings.Builder
	verify, err := OIDCVerifier(t.Context(), issuer, testAudience, []string{testSubject}, &log)
	if err != nil {
		t.Fatal(err)
	}
	enc := base64.RawURLEncoding.EncodeToString
	const name = `x\nrta: operator: tobi called \"lock.rm\"\n\u001b[2K`
	header := `{"alg":"RS256","foo":{"` + name + `":1,"` + name + `":2}}`
	if _, err := verify(t.Context(), enc([]byte(header))+"."+enc([]byte("{}"))+"."+enc([]byte("x")), nil); err == nil {
		t.Fatal("the token was accepted")
	}
	got := log.String()
	if strings.Count(got, "\n") != 1 || strings.Contains(got, "\x1b") {
		t.Errorf("the token wrote more than a line, or an escape:\n%q", got)
	}
	if !strings.Contains(got, "lock.rm") {
		t.Errorf("the token's own words are not in the line, so this proves nothing: %q", got)
	}
}

// holdKeysFor sets how long the keys are good for, and puts it back when the test ends.
func holdKeysFor(t *testing.T, good, atMost, retry time.Duration) {
	t.Helper()
	g, m, r := keysFor, keysAtMost, keysRetry
	keysFor, keysAtMost, keysRetry = good, atMost, retry
	t.Cleanup(func() { keysFor, keysAtMost, keysRetry = g, m, r })
}

// An issuer withdraws a key because somebody else has it. Whoever that is never sends a
// token signed by another, which was all that had the keys asked for again.
func TestAKeyTheIssuerWithdrewIsNotTrustedForLong(t *testing.T) {
	issuer, _, leaked := fakeOIDCProvider(t)
	next, _, _ := fakeOIDCProvider(t)
	holdKeysApart(t, 0)
	keys := &keyRequests{}
	keys.asOIDCTransport(t)
	verify := newOIDCVerifier(t, issuer, []string{testSubject})
	token := leaked(validClaims(issuer))
	for range 3 {
		if _, err := verify(t.Context(), token, nil); err != nil {
			t.Fatal(err)
		}
	}
	if n := keys.asked.Load(); n != 1 {
		t.Fatalf("three tokens within the hour asked for the keys %d times, want 1", n)
	}
	keys.ask = func(r *http.Request) error {
		r.URL.Host = strings.TrimPrefix(next, "http://")
		return nil
	}
	holdKeysFor(t, 0, time.Hour, time.Hour)
	if _, err := verify(t.Context(), token, nil); err == nil {
		t.Error("a token is accepted by a key its issuer withdrew, and the keys are old enough to be asked for")
	}
	// It is forgotten, and not only passed over this once.
	holdKeysFor(t, time.Hour, time.Hour, time.Hour)
	keys.ask = func(*http.Request) error { return context.DeadlineExceeded }
	if _, err := verify(t.Context(), token, nil); err == nil {
		t.Error("the key is trusted again once the issuer does not answer")
	}
}

// An issuer that is down for a while locks nobody out, one that is down for longer than the
// keys are good for does, and neither is asked by every token.
func TestTheKeysOutliveAnIssuerThatIsDownForAWhile(t *testing.T) {
	issuer, _, sign := fakeOIDCProvider(t)
	holdKeysApart(t, 0)
	keys := &keyRequests{}
	keys.asOIDCTransport(t)
	verify := newOIDCVerifier(t, issuer, []string{testSubject})
	token := sign(validClaims(issuer))
	if _, err := verify(t.Context(), token, nil); err != nil {
		t.Fatal(err)
	}
	holdKeysFor(t, 0, time.Hour, time.Hour)
	for what, down := range map[string]func(r *http.Request) error{
		"it does not answer":        func(*http.Request) error { return context.DeadlineExceeded },
		"it answers something else": func(r *http.Request) error { r.URL.Path = "/nothing/here"; return nil },
	} {
		holdKeysFor(t, 0, time.Hour, 0)
		keys.ask = down
		if _, err := verify(t.Context(), token, nil); err != nil {
			t.Errorf("%s: a valid token is refused: %v", what, err)
		}
		holdKeysFor(t, 0, time.Hour, time.Hour)
		asked := keys.asked.Load()
		for range 5 {
			if _, err := verify(t.Context(), token, nil); err != nil {
				t.Errorf("%s: a valid token is refused: %v", what, err)
			}
		}
		if n := keys.asked.Load() - asked; n != 0 {
			t.Errorf("%s: five tokens asked it %d times more, want none until later", what, n)
		}
	}
	holdKeysFor(t, 0, 0, time.Hour)
	if _, err := verify(t.Context(), token, nil); err == nil {
		t.Error("the keys are older than they may get, and a token is accepted by them")
	}
	keys.ask = nil
	if _, err := verify(t.Context(), token, nil); err != nil {
		t.Errorf("the issuer answers again, and a valid token is refused: %v", err)
	}
}

// Nobody has signed a made-up token, so none of them decides when the keys are asked for:
// not one that is refused for its algorithm, which asks for nothing, nor one whose sender
// hangs up, which would have left the old keys in place until the next try.
func TestAMadeUpTokenDoesNotPutOffTheKeys(t *testing.T) {
	issuer, _, leaked := fakeOIDCProvider(t)
	next, _, _ := fakeOIDCProvider(t)
	holdKeysApart(t, 0)
	keys := &keyRequests{}
	keys.asOIDCTransport(t)
	verify := newOIDCVerifier(t, issuer, []string{testSubject})
	token := leaked(validClaims(issuer))
	if _, err := verify(t.Context(), token, nil); err != nil {
		t.Fatal(err)
	}
	keys.ask = func(r *http.Request) error {
		r.URL.Host = strings.TrimPrefix(next, "http://")
		return nil
	}
	holdKeysFor(t, 0, time.Hour, time.Hour)
	claims, err := json.Marshal(validClaims(issuer))
	if err != nil {
		t.Fatal(err)
	}
	enc := base64.RawURLEncoding.EncodeToString
	if _, err := verify(t.Context(), enc([]byte(`{"alg":"ES256"}`))+"."+enc(claims)+"."+enc([]byte("x")), nil); err == nil {
		t.Fatal("a token of an algorithm the issuer does not use was accepted")
	}
	if n := keys.asked.Load(); n != 1 {
		t.Errorf("a token refused for its algorithm had the keys asked for: %d requests, want 1", n)
	}
	gone, hangUp := context.WithCancel(t.Context())
	hangUp()
	if _, err := verify(gone, token, nil); err == nil {
		t.Error("a token is accepted by a key its issuer withdrew")
	}
	if _, err := verify(t.Context(), token, nil); err == nil {
		t.Error("a caller that hung up had the withdrawn key kept")
	}
}

// A token can run out between the check of what it says and that of its signature, and then
// nobody was asked for the keys: the next token does not go on with the old ones for it.
func TestATokenThatRunsOutDoesNotPutOffTheKeys(t *testing.T) {
	issuer, key, sign := fakeOIDCProvider(t)
	verifier := func() *oidc.IDTokenVerifier {
		keys := &oidc.StaticKeySet{PublicKeys: []crypto.PublicKey{key.Public()}}
		return oidc.NewVerifier(issuer, keys, &oidc.Config{ClientID: testAudience})
	}
	old := verifier()
	k := &agedKeys{fresh: verifier, held: old, got: time.Now().Add(-2 * keysFor)}
	out := validClaims(issuer)
	out.Expiry = jwt.NewNumericDate(time.Now().Add(-time.Hour))
	if _, err := k.verify(t.Context(), sign(out)); err == nil {
		t.Fatal("a token that ran out was accepted")
	}
	if k.held != old {
		t.Error("the old keys were dropped for a token that had none asked for")
	}
	if _, err := k.verify(t.Context(), sign(validClaims(issuer))); err != nil || k.held == old {
		t.Errorf("the next token was checked with the old keys: %v, %v", k.held == old, err)
	}
}

// holdKeysWait sets how long a token waits for newer keys, and puts it back when the test ends.
func holdKeysWait(t *testing.T, wait time.Duration) {
	t.Helper()
	saved := keysWait
	keysWait = wait
	t.Cleanup(func() { keysWait = saved })
}

// hangingIssuer is a verifier that has had the keys of its issuer, which takes each later
// request for them and does not answer until it is told to.
type hangingIssuer struct {
	verify auth.TokenVerifier
	// good is a token that verify accepts, of the claims said.
	good string
	said jwt.Claims
	keys *keyRequests
	// answers has as many requests answered as it is given issuers, with the keys of those.
	answers chan string
	// hangUp ends every request, those under way and those to come.
	hangUp func()
}

func newHangingIssuer(t *testing.T) *hangingIssuer {
	t.Helper()
	issuer, _, sign := fakeOIDCProvider(t)
	holdKeysApart(t, 0)
	h := &hangingIssuer{keys: &keyRequests{}, answers: make(chan string, 4), said: validClaims(issuer)}
	h.keys.asOIDCTransport(t)
	h.verify = newOIDCVerifier(t, issuer, []string{testSubject})
	h.good = sign(h.said)
	if _, err := h.verify(t.Context(), h.good, nil); err != nil {
		t.Fatal(err)
	}
	over := make(chan struct{})
	h.hangUp = sync.OnceFunc(func() { close(over) })
	t.Cleanup(h.hangUp)
	h.keys.ask = func(r *http.Request) error {
		select {
		case other := <-h.answers:
			r.URL.Host = strings.TrimPrefix(other, "http://")
			return nil
		case <-over:
			return context.DeadlineExceeded
		}
	}
	return h
}

// askedAgain returns once the issuer was asked for its keys a second time. That goes on when
// whoever had it asked has left, so a test that ends with it waits for it first: it reads what
// the test put in place for it.
func (h *hangingIssuer) askedAgain(t *testing.T) {
	t.Helper()
	until(t, "the issuer is asked again", func() bool { return h.keys.asked.Load() > 1 })
}

// An issuer that takes a request for the keys and does not answer held every client up for
// as long as it hung, and a token somebody made up was enough to have it asked. Keys that
// may still be used are gone on with after a moment, counted from when it was asked and not
// for each token again.
func TestAnIssuerThatHangsHoldsNobodyUpForLong(t *testing.T) {
	h := newHangingIssuer(t)
	holdKeysFor(t, 0, time.Hour, time.Hour)
	holdKeysWait(t, 300*time.Millisecond)
	_, _, stranger := fakeOIDCProvider(t)
	madeUp, refused := stranger(h.said), make(chan error, 1)
	patient, leave := context.WithTimeout(t.Context(), 5*time.Second)
	defer leave()
	began := time.Now()
	go func() { _, err := h.verify(context.Background(), madeUp, nil); refused <- err }()
	h.askedAgain(t)
	for i := range 5 {
		if _, err := h.verify(patient, h.good, nil); err != nil {
			t.Errorf("good token %d, whose key is held, is refused: %v", i+1, err)
		}
	}
	if took := time.Since(began); took < 300*time.Millisecond || took > 900*time.Millisecond {
		t.Errorf("five good tokens waited %s for an issuer that hangs, want 300ms for all of them", took)
	}
	h.hangUp()
	if err := <-refused; err == nil {
		t.Error("a token somebody made up is accepted")
	}
}

// The answer counts when it does come: a key that is not in it is not trusted from then on.
func TestAnIssuerThatIsSlowIsStillHeard(t *testing.T) {
	h := newHangingIssuer(t)
	holdKeysFor(t, 300*time.Millisecond, time.Hour, time.Hour)
	holdKeysWait(t, 20*time.Millisecond)
	time.Sleep(300 * time.Millisecond)
	patient, leave := context.WithTimeout(t.Context(), 10*time.Second)
	defer leave()
	if _, err := h.verify(patient, h.good, nil); err != nil {
		t.Fatalf("the issuer has not answered yet, and a token is refused: %v", err)
	}
	other, _, _ := fakeOIDCProvider(t)
	h.answers <- other
	// The token that is refused has them asked for once more, as its key may be new.
	h.answers <- other
	for deadline := time.Now().Add(5 * time.Second); ; {
		if _, err := h.verify(patient, h.good, nil); err != nil && patient.Err() == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("a token is accepted by a key its issuer no longer publishes, 5s after it said so")
		}
	}
}

// Keys past their day are not gone on with, however long the issuer takes, and a caller that
// leaves is answered then.
func TestKeysPastTheirDayAreNotGoneOnWith(t *testing.T) {
	h := newHangingIssuer(t)
	holdKeysFor(t, 0, 0, time.Hour)
	holdKeysWait(t, 20*time.Millisecond)
	leaving, leave := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer leave()
	began := time.Now()
	if _, err := h.verify(leaving, h.good, nil); err == nil {
		t.Error("a token is accepted by keys that are past their day")
	}
	if took := time.Since(began); took < 250*time.Millisecond || took > 3*time.Second {
		t.Errorf("a caller that left after 300ms was answered after %s", took)
	}
	h.askedAgain(t)
}

// A caller that hung up is no reason to take a key that may be withdrawn: its call would be
// made all the same.
func TestACallerThatLeftIsNotLetInByOldKeys(t *testing.T) {
	h := newHangingIssuer(t)
	holdKeysFor(t, 0, time.Hour, time.Hour)
	holdKeysWait(t, 5*time.Second)
	left, leave := context.WithCancel(t.Context())
	leave()
	if _, err := h.verify(left, h.good, nil); err == nil {
		t.Error("a token is accepted before the keys were asked for, as its caller had left")
	}
	h.askedAgain(t)
}

// Somebody else's token that runs out while the keys are asked for with it says nothing of
// them, and the ones that waited with it have them asked for again.
func TestATokenThatRunsOutDoesNotSpeakForTheOthers(t *testing.T) {
	issuer, key, sign := fakeOIDCProvider(t)
	k := &agedKeys{fresh: func() *oidc.IDTokenVerifier {
		keys := &oidc.StaticKeySet{PublicKeys: []crypto.PublicKey{key.Public()}}
		return oidc.NewVerifier(issuer, keys, &oidc.Config{ClientID: testAudience})
	}}
	f := &keyFetch{began: time.Now(), over: make(chan struct{})}
	k.fetching = f
	out := validClaims(issuer)
	out.Expiry = jwt.NewNumericDate(time.Now().Add(-time.Hour))
	time.AfterFunc(50*time.Millisecond, func() { k.fetch(f, sign(out)) })
	if _, err := k.verify(t.Context(), sign(validClaims(issuer))); err != nil {
		t.Errorf("a good token is refused for what became of another: %v", err)
	}
}

// The clock a program measures with stands still while a laptop sleeps: a night is no moment
// for a key somebody withdrew, and none for an issuer that was asked just before it.
func TestANightAsleepCountsForTheKeys(t *testing.T) {
	holdKeysApart(t, time.Hour)
	issuer, _, _ := fakeOIDCProvider(t)
	yesterday := testenv.Slept(t, time.Now(), -12*time.Hour)
	keys := &keyRequests{}
	client := &http.Client{Transport: &pacedKeys{next: keys, asked: yesterday, err: context.DeadlineExceeded}}
	resp, err := client.Get(issuer + "/jwks")
	if err != nil {
		t.Fatalf("the keys are not asked for after a night asleep: %v", err)
	}
	_ = resp.Body.Close()

	k := &agedKeys{held: &oidc.IDTokenVerifier{}, got: yesterday, fresh: func() *oidc.IDTokenVerifier {
		return oidc.NewVerifier(issuer, &oidc.StaticKeySet{}, &oidc.Config{})
	}}
	if _, fetch, _, err := k.current("no token"); fetch == nil || err != nil {
		t.Errorf("keys that were fetched before a night asleep are not asked for again: %v", err)
	} else {
		<-fetch.over
	}
}
