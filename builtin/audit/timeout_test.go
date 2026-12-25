package audit

import (
	"context"
	stdnet "net"
	stdhttp "net/http"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/builtin/internal/noanswer"
	"github.com/this-is-tobi/rta/builtin/internal/noanswer/noanswertest"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func TestAWebAuditNobodyAnsweredSaysHowLongItWaited(t *testing.T) {
	_, err := runWeb(t.Context(),
		req(map[string]any{"host": noanswertest.Server(t, ""), "timeout": "300ms"}).WithSurface(plugin.SurfaceCLI))
	verr := view.AsError(err, "x")
	if err == nil || verr.Code != "audit.web.unreachable" {
		t.Fatalf("got %v, want audit.web.unreachable", err)
	}
	noanswertest.Told(t, verr.Message, ": no answer within 300ms")
	if !strings.Contains(verr.Hint, "--timeout extends the deadline") {
		t.Errorf("hint %q does not name what gives it longer", verr.Hint)
	}
}

func TestAnOSVQueryThatRanOutOfTimeSaysHowLongItWaited(t *testing.T) {
	for begun, want := range map[string]string{
		"":             "no answer within 300ms",
		`{"results":[`: "reading osv.dev response: it did not finish within 300ms",
	} {
		ctx, cancel := noanswer.WithTimeout(t.Context(), 300*time.Millisecond)
		_, err := queryOSVAt(ctx, &stdhttp.Client{}, noanswertest.Server(t, begun),
			[]component{{ecosystem: "npm", name: "a", version: "1"}})
		cancel()
		if err == nil {
			t.Fatal("a query nothing answered was read as answered")
		}
		noanswertest.Told(t, err.Error(), want)
	}
	_, err := queryOSVAt(t.Context(), &stdhttp.Client{Transport: noanswertest.Transport{}}, osvBatchURL,
		[]component{{ecosystem: "npm", name: "a", version: "1"}})
	if err == nil {
		t.Fatal("a query nothing answered was read as answered")
	}
	noanswertest.Told(t, err.Error(), "no answer in time")
}

// Each record of a domain is a lookup of its own under one limit, and each row
// that could not be read says which name went unanswered.
func TestAMailLookupNobodyAnsweredNamesWhatWasAsked(t *testing.T) {
	ctx, cancel := noanswer.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	silent := &stdnet.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (stdnet.Conn, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}}
	f := lookupMail(ctx, silent, "d.test", "")
	noanswertest.Told(t, f.dmarcErr.Error(), "no answer from the resolver about _dmarc.d.test within 100ms")
	noanswertest.Told(t, f.mxErr.Error(), "no answer from the resolver about d.test within 100ms")
}
