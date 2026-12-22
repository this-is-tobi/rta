package codec

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

func manyNames(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, `,"name-%d":1`, i)
	}
	return "{" + b.String()[1:] + "}"
}

func sealedFor(recipients string) string {
	return `{"ciphertext":"Yw","recipients":` + recipients + `}`
}

func signedBy(signatures string) string {
	return `{"payload":"e30","signatures":` + signatures + `}`
}

func keySet(keys string) string { return `{"keys":` + keys + `}` }

// answerSize is how many characters of text a view holds, for a bound on what
// an answer repeats.
func answerSize(v view.View) int {
	size := 0
	switch v := v.(type) {
	case view.Text:
		size = len(v.Body)
	case view.KeyValue:
		for _, p := range v.Pairs {
			size += len(p.Key) + len(p.Value)
		}
	case view.Table:
		for _, row := range v.Rows {
			size += len(strings.Join(row, ""))
		}
	case view.Sections:
		for _, s := range v.Items {
			size += len(s.Title) + answerSize(s.View)
		}
	}
	return size
}

// An entry of two characters makes a section, a row and a sentence or more, so
// the entries a token and a key set may have are bounded and not only their
// size.
func TestAListOfMoreEntriesThanOneCallReadsIsRefused(t *testing.T) {
	good := buildJWT(t, `{"alg":"RS256"}`, `{}`)
	over := listOf(maxListed+1, "{}")
	for name, c := range map[string]struct {
		id     string
		values map[string]any
		code   string
	}{
		"signatures":        {"codec.jwt", map[string]any{"token": signedBy(over)}, "codec.jwt.invalid"},
		"recipients":        {"codec.jwt", map[string]any{"token": sealedFor(over)}, "codec.jwt.invalid"},
		"keys":              {"codec.jwk", map[string]any{"key": keySet(over)}, "codec.jwk.invalid"},
		"keys to check by":  {"codec.jwt", map[string]any{"token": good, "key": keySet(over)}, "codec.jwt.key"},
		"keys of no object": {"codec.jwk", map[string]any{"key": keySet(listOf(maxListed+1, "1"))}, "codec.jwk.invalid"},
	} {
		_, verr := refusalOf(t, c.id, c.values)
		if verr.Code != c.code || verr.Hint == "" || verr.Input == "" ||
			!strings.Contains(verr.Message, "1001") || !strings.Contains(verr.Message, "at most 1000") {
			t.Errorf("%s: refused with %+v, want %s naming the number, the limit, the input and what to do", name, verr, c.code)
		}
	}
	atMost := listOf(maxListed, "{}")
	if s := jose(t, signedBy(atMost)); !strings.Contains(verification(t, s), "none of its 1000 signatures") {
		t.Error("as many signatures as one call reads were not read")
	}
	if s := jose(t, sealedFor(atMost)); !strings.Contains(verification(t, s), "each of its 1000 recipients") {
		t.Error("as many recipients as one call reads were not read")
	}
	if rows := section(t, jwk(t, keySet(atMost)), "keys").(view.Table).Rows; len(rows) != maxListed {
		t.Errorf("%d rows for %d keys", len(rows), maxListed)
	}
}

// The members every recipient shares are the token's once and not once a
// recipient: read and named for each, a header of a few hundred kilobytes cost
// its size times the recipients.
func TestWhatRecipientsShareIsNotPaidForByEach(t *testing.T) {
	long := strings.Repeat("a", 200<<10)
	shared := manyNames(20_000)
	recipients := listOf(maxListed, `{}`)
	for name, token := range map[string]string{
		"many shared names": `{"ciphertext":"Yw","unprotected":` + shared + `,"recipients":` + recipients + `}`,
		"names in two headers": `{"ciphertext":"Yw","protected":"` + seg(shared) + `","unprotected":` + shared +
			`,"recipients":` + recipients + `}`,
		"a long alg": `{"ciphertext":"Yw","unprotected":{"alg":"` + long + `"},"recipients":` + recipients + `}`,
	} {
		var v view.View
		var err error
		cost := allocated(func() { v, err = runJWT(context.Background(), req(map[string]any{"token": token})) })
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if most := uint64(128 << 20); cost > most {
			t.Errorf("%s: %d MiB allocated for %d KiB, over %d MiB", name, cost>>20, len(token)>>10, most>>20)
		}
		if size, most := answerSize(v), 4*len(token)+(1<<20); size > most {
			t.Errorf("%s: %d KiB of answer for %d KiB, over %d KiB", name, size>>10, len(token)>>10, most>>10)
		}
	}
}

// A name out of a key is repeated by every sentence about the key, and by one
// for every signature checked with it.
func TestALongNameIsCutWhereASentenceRepeatsIt(t *testing.T) {
	long := strings.Repeat("k", 100<<10)
	header := seg(`{"alg":"RS256"}`)
	signatures := signedBy(listOf(maxSignatures, fmt.Sprintf(`{"protected":%q,"signature":"c2ln"}`, header)))
	for name, key := range map[string]string{
		"kid":     `{"kty":"EC","kid":"` + long + `","crv":"P-256","x":"AA","y":"AA"}`,
		"crv":     `{"kty":"EC","crv":"` + long + `","x":"AA","y":"AA"}`,
		"OKP crv": `{"kty":"OKP","crv":"` + long + `","x":"AA"}`,
		"kty":     `{"kty":"` + long + `"}`,
		"alg":     strings.Replace(rfc7638Key, `"alg":"RS256"`, `"alg":"`+long+`"`, 1),
		"key_ops": strings.Replace(rfc7638Key, `"alg":"RS256"`, `"key_ops":["`+long+`"]`, 1),
	} {
		_, verr := refusalOf(t, "codec.jwt", map[string]any{"token": signatures, "key": key})
		if len(verr.Message) > 16<<10 {
			t.Errorf("%s: a refusal of %d KiB, for a name of %d", name, len(verr.Message)>>10, len(long)>>10)
		}
		if size, most := answerSize(jwk(t, keySet("["+key+"]"))), 2*len(long)+(8<<10); size > most {
			t.Errorf("%s: a page of %d KiB, for a name of %d", name, size>>10, len(long)>>10)
		}
	}
}

// Every key given is a reason of its own when none of them fits, and a refusal
// is read whole: it names a few and counts the rest.
func TestARefusalNamesAFewKeysAndCountsTheRest(t *testing.T) {
	const given = 500
	encrypted := "-----BEGIN CERTIFICATE-----\nProc-Type: 4,ENCRYPTED\n\nAAAA\n-----END CERTIFICATE-----\n"
	token := buildJWT(t, `{"alg":"RS256","kid":"k"}`, `{}`)
	ed := `{"kty":"OKP","crv":"Ed25519","x":"11qYAYKxCrfVS_7TyWQHOg7hcvPapiMlrwIaaPcHURo"}`
	unusable := `{"kty":"RSA","kid":"k"}`
	for name, key := range map[string]string{
		"keys that make none":       keySet(listOf(given, unusable)),
		"keys of another type":      keySet(listOf(given, ed)),
		"one usable, the rest none": keySet("[" + ed + "," + strings.TrimPrefix(listOf(given-1, unusable), "[")),
		"encrypted PEM":             strings.Repeat(encrypted, given),
	} {
		_, verr := refusalOf(t, "codec.jwt", map[string]any{"token": token, "key": key})
		if len(verr.Message) > 4<<10 || !strings.Contains(verr.Message, " more") {
			t.Errorf("%s: %s says %d bytes, want a few keys and how many more: %.300q", name, verr.Code, len(verr.Message), verr.Message)
		}
	}
	few := keySet(listOf(maxNamed, unusable))
	if _, verr := refusalOf(t, "codec.jwt", map[string]any{"token": token, "key": few}); strings.Contains(verr.Message, " more") {
		t.Errorf("a refusal of as many keys as one names counts some instead: %q", verr.Message)
	}
}
