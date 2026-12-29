package mcp

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/modelcontextprotocol/go-sdk/auth"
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
