package operator

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/grant"
)

// The longest grant somebody can have a use for fits what a server reads, and a call that
// does not fit is said to be too long where it is made: the server answers it as it does
// one it does not trust, and whoever typed a page into --note read that their key may not
// be enrolled.
func TestACallTooLongForAServerIsNotSent(t *testing.T) {
	freshHome(t)
	signer, verr := Init("correct horse")
	if verr != nil {
		t.Fatal(verr)
	}
	sent := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/challenge") {
			nonce, _ := NewNonces(0).Issue()
			_ = json.NewEncoder(w).Encode(map[string]string{"nonce": nonce})
			return
		}
		sent++
		if body, _ := io.ReadAll(r.Body); len(body) > MaxEnvelope {
			t.Errorf("a call of %d bytes was sent, and a server reads %d", len(body), MaxEnvelope)
		}
		_, _ = io.WriteString(w, "{}")
	}))
	defer srv.Close()
	client := Client{URL: srv.URL, Signer: signer}

	digest := "sha256:" + strings.Repeat("a", 64)
	longest := grant.Grant{
		// Linux takes a path of 4096 bytes, and JSON spells a control byte in six.
		Target: strings.Repeat("t", 128), Scope: strings.Repeat("\x01", 4096),
		Profile: strings.Repeat("p", 128), ProfilePin: digest, Agent: strings.Repeat("a", 128), Digest: digest,
		Role: strings.Repeat("r", 128), Issued: time.Now(), Expires: time.Now(), From: strings.Repeat("f", 128),
		Note: strings.Repeat("n", 4096), Server: "https://" + strings.Repeat("s", 2048), Sig: strings.Repeat("s", 128),
	}
	if verr := client.Call(t.Context(), VerbGrantIssue, longest, nil); verr != nil || sent != 1 {
		t.Errorf("the longest grant there is a use for was sent %d times: %v", sent, verr)
	}
	longest.Note = strings.Repeat("n", MaxEnvelope)
	if verr := client.Call(t.Context(), VerbGrantIssue, longest, nil); verr == nil || verr.Code != "core.operator.size" || sent != 1 {
		t.Errorf("a grant longer than a server reads was sent %d times and answered %v", sent-1, verr)
	}
}
