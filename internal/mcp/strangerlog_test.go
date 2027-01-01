package mcp

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-jose/go-jose/v4/jwt"

	"github.com/this-is-tobi/rta/internal/operator"
)

// longestLine is more than any line about a caller nobody has verified needs, and
// far less than what such a caller can send.
const longestLine = 1536

// longWord is a long word of a byte that quoting spells in four, and not too long to be read.
var longWord = strings.Repeat("\x7f", operator.MaxEnvelope/2)

// The operator channel answers anybody, so what a caller sends of itself is cut
// before it is quoted into the log: a line for each refusal, never a megabyte.
func TestAStrangerWritesNoMoreThanALineOfTheOperatorLog(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	signer, roster := enrolled(t, "tobi")
	var log strings.Builder
	h := NewOperatorHandler(OperatorConfig{Roster: roster, URL: "https://staging.example/rta", Agent: "staging", Stderr: &log})
	ask := func(path string, body any) *httptest.ResponseRecorder {
		t.Helper()
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, strings.NewReader(string(raw))))
		return w
	}
	nonce := func() string {
		t.Helper()
		var minted struct{ Nonce string }
		if err := json.Unmarshal(ask("/operator/v1/challenge", nil).Body.Bytes(), &minted); err != nil || minted.Nonce == "" {
			t.Fatalf("no challenge: %v", err)
		}
		return minted.Nonce
	}
	for _, c := range []struct {
		name string
		env  operator.Envelope
		says string
	}{
		{"no challenge", operator.Envelope{Fingerprint: longWord}, "nonce not honoured"},
		{"no enrolled key", operator.Envelope{Fingerprint: longWord, Nonce: nonce(), Verb: "status"}, `verb "status"`},
		{"no known verb", operator.Envelope{Fingerprint: signer.Fingerprint(), Nonce: nonce(), Verb: longWord}, `"https://staging.example/rta"`},
	} {
		log.Reset()
		if w := ask("/operator/v1/call", c.env); w.Code != http.StatusUnauthorized {
			t.Fatalf("%s: answered %d", c.name, w.Code)
		}
		if log.Len() > longestLine || strings.Count(log.String(), "\n") != 1 {
			t.Errorf("%s: a request put %d bytes in the log", c.name, log.Len())
		}
		if !strings.Contains(log.String(), c.says) {
			t.Errorf("%s: the line no longer says %s: %.600s", c.name, c.says, log.String())
		}
	}
	if !strings.Contains(log.String(), `"`+signer.Fingerprint()+`"`) {
		t.Errorf("a fingerprint is not logged whole: %.600s", log.String())
	}
}

// A key that is enrolled says its verb there too, a read-only or a locked one's included:
// one line, however long the verb is and whatever is in it, for the call and for a replay
// of it by anybody who saw it go by.
func TestAnEnrolledKeysVerbIsOneLineOfTheLog(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	signer, roster := enrolledAs(t, "dash", " role=read")
	var log strings.Builder
	const url = "https://staging.example/rta"
	h := NewOperatorHandler(OperatorConfig{Roster: roster, URL: url, Agent: "staging", Stderr: &log})
	post := func(path string, body []byte) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, strings.NewReader(string(body))))
		return w
	}
	for _, verb := range []string{longWord, "status\nrta: operator: tobi (0a1b2c3d) called lock.rm"} {
		var minted struct{ Nonce string }
		if err := json.Unmarshal(post("/operator/v1/challenge", nil).Body.Bytes(), &minted); err != nil {
			t.Fatal(err)
		}
		env, err := json.Marshal(signer.Sign(url, minted.Nonce, verb, nil))
		if err != nil {
			t.Fatal(err)
		}
		for _, says := range []string{"dash (" + signer.Fingerprint() + ") called ", "nonce already spent"} {
			log.Reset()
			post("/operator/v1/call", env)
			if log.Len() > longestLine || strings.Count(log.String(), "\n") != 1 || !strings.Contains(log.String(), says) {
				t.Errorf("a verb of %d bytes put %d in the log, want one line that says %s: %.300s", len(verb), log.Len(), says, log.String())
			}
		}
	}
}

// Nor does a token nobody has checked, whose header and claims go-oidc quotes in its
// reasons, nor one the issuer signed for somebody the operator did not allow.
func TestARefusedTokenWritesNoMoreThanALineOfTheLog(t *testing.T) {
	issuer, _, sign := fakeOIDCProvider(t)
	var log strings.Builder
	verify, err := OIDCVerifier(t.Context(), issuer, testAudience, []string{testSubject}, &log)
	if err != nil {
		t.Fatal(err)
	}
	enc := base64.RawURLEncoding.EncodeToString
	audience, subject := validClaims(issuer), validClaims(issuer)
	audience.Audience, subject.Subject = jwt.Audience{longWord}, longWord
	for _, c := range []struct{ name, token, says string }{
		{"its algorithm", enc([]byte(`{"alg":"`+strings.Repeat("A", 100_000)+`"}`)) + "." + enc([]byte("{}")) + "." + enc([]byte("x")), "unexpected signature algorithm"},
		{"its audience", sign(audience), "expected audience"},
		{"its subject", sign(subject), "is not in the allowed list"},
	} {
		log.Reset()
		if _, err := verify(t.Context(), c.token, nil); err == nil {
			t.Fatalf("%s: accepted", c.name)
		}
		if log.Len() > longestLine || strings.Count(log.String(), "\n") != 1 {
			t.Errorf("%s: a token put %d bytes in the log", c.name, log.Len())
		}
		if !strings.Contains(log.String(), c.says) {
			t.Errorf("%s: the line no longer says %s: %.600s", c.name, c.says, log.String())
		}
	}
}
