package mcp

import (
	"context"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// keyRequests is a transport that hands each request for the signing keys to ask,
// with how many came before it, and sends on every other, and those ask leaves alone.
type keyRequests struct {
	asked atomic.Int32
	ask   func(before int, r *http.Request) error
}

func (k *keyRequests) RoundTrip(r *http.Request) (*http.Response, error) {
	if strings.HasSuffix(r.URL.Path, "/jwks") {
		before := int(k.asked.Add(1)) - 1
		if k.ask != nil {
			if err := k.ask(before, r); err != nil {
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

// go-oidc has one request for the keys in flight at a time, and every token that
// needs them waits for it, on no deadline of its own: an identity provider that took
// the connection and never answered held every sign-in, after it was answering again
// as well. The request ends by itself, and the token after it asks again.
func TestAStalledRequestForTheKeysEndsAndTheNextTokenAsksAgain(t *testing.T) {
	issuer, _, sign := fakeOIDCProvider(t)
	stalled := &keyRequests{ask: func(before int, r *http.Request) error {
		if before > 0 {
			return nil
		}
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
	if _, err := verify(t.Context(), token, nil); err == nil {
		t.Fatal("a token was accepted with no key to check it")
	}
	if _, err := verify(t.Context(), token, nil); err != nil {
		t.Errorf("the identity provider answers again, and a valid token is refused: %v", err)
	}
}
