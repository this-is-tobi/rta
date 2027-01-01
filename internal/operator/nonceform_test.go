package operator

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// What a server calls its nonce is signed in front of the verb and the payload, so one that
// carried the separator and another call would have an operator's signature hold for that
// call. Nothing is signed for a nonce that is not of the one form servers make.
func TestNothingIsSignedForANonceNoServerMakes(t *testing.T) {
	freshHome(t)
	signer, verr := Init("correct horse")
	if verr != nil {
		t.Fatal(verr)
	}
	good, err := NewNonces(0).Issue()
	if err != nil {
		t.Fatal(err)
	}
	var nonce string
	signed := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/challenge") {
			_ = json.NewEncoder(w).Encode(map[string]string{"nonce": nonce})
			return
		}
		signed = true
		_, _ = w.Write([]byte("{}"))
	}))
	defer srv.Close()
	for what, c := range map[string]struct {
		nonce string
		signs bool
	}{
		"one a server makes":      {good, true},
		"another call behind it":  {good + "\x00" + VerbGrantRevoke + "\x00{\"all\":true}", false},
		"another call in it":      {"\x00" + VerbGrantRevoke + "\x00" + strings.Repeat("A", len(good)-2-len(VerbGrantRevoke)), false},
		"none":                    {"", false},
		"a shorter one":           {good[:len(good)-4], false},
		"a longer one":            {good + "AAAA", false},
		"a line break in it":      {good + "\n", false},
		"base64 of the other set": {"+/" + good[2:], false},
		"padded":                  {good + "=", false},
		"bits left over":          {good[:len(good)-1] + "_", false},
	} {
		nonce, signed = c.nonce, false
		verr := Client{URL: srv.URL, Signer: signer}.Call(t.Context(), VerbConsentList, nil, nil)
		if signed != c.signs || (verr == nil) != c.signs {
			t.Errorf("%s: signed %v, want %v: %v", what, signed, c.signs, verr)
		}
		if verr != nil && verr.Code != "core.operator.protocol" {
			t.Errorf("%s: refused as %s", what, verr.Code)
		}
	}
}
