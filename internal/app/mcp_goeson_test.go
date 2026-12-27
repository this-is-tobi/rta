package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sync/atomic"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/this-is-tobi/rta/internal/consent"
	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/guard"
	"github.com/this-is-tobi/rta/internal/operator"
)

// A server that says nothing of the calls a grant lets on looks like one where nothing waits,
// so that `rta mcp serve` asks its queue is held against a server that runs: a call of its
// client waits, an operator issues the grant from elsewhere, and is told of that call before
// and after.
func TestAnOperatorIsToldWhatTheirGrantLetsOn(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("RTA_CONFIG", filepath.Join(dir, "config.yaml"))
	t.Setenv("RTA_DATA_DIR", filepath.Join(dir, "data"))
	operator.ScryptWorkFactor = 10
	signer, verr := operator.Init("correct horse")
	if verr != nil {
		t.Fatal(verr)
	}
	line, verr := operator.RosterLine("tobi")
	if verr != nil {
		t.Fatal(verr)
	}
	operators := filepath.Join(dir, "operators")
	if err := os.WriteFile(operators, []byte(line+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	roster, _, err := operator.LoadRoster(operators)
	if err != nil {
		t.Fatal(err)
	}
	// The server is started with the address its operators sign for, and it takes a free port
	// only then: this stands at that address, as a proxy does in front of a hosted one.
	var behind atomic.Pointer[url.URL]
	front := httptest.NewServer(&httputil.ReverseProxy{Rewrite: func(r *httputil.ProxyRequest) { r.SetURL(behind.Load()) }})
	t.Cleanup(front.Close)
	if verr := guard.EnableRemote(roster.Entries(), front.URL); verr != nil {
		t.Fatal(verr)
	}
	connect, stderr := startOverHTTP(t, dir, areaRegistry(t), "--consent", "--operators", operators, "--operators-url", front.URL)
	at, err := url.Parse(regexp.MustCompile(`listening on (http://\S+)`).FindStringSubmatch(stderr())[1])
	if err != nil {
		t.Fatal(err)
	}
	behind.Store(at)

	session := connect()
	ctx, stop := context.WithTimeout(context.Background(), 30*time.Second)
	defer stop()
	ran := make(chan string, 1)
	go func() {
		res, err := session.CallTool(ctx, &sdk.CallToolParams{Name: "vault_kv_get"})
		if err != nil || res.IsError {
			ran <- "it did not run"
			return
		}
		ran <- ""
	}()
	var waits []consent.Request
	for ; len(waits) == 0; time.Sleep(20 * time.Millisecond) {
		if waits, err = consent.Pending(); err != nil || ctx.Err() != nil {
			t.Fatalf("the call never waited: %v\n%s", err, stderr())
		}
	}

	client := operator.Client{URL: front.URL, Signer: signer, HTTP: &http.Client{Timeout: 20 * time.Second}}
	var draft operator.Prepared
	if verr := client.Call(ctx, operator.VerbGrantPrepare, operator.IssueSpec{Target: "vault.kv.get", Agent: "probe"}, &draft); verr != nil {
		t.Fatal(verr)
	}
	named := "probe (alice)'s vault.kv.get (request " + waits[0].ID + ")"
	if want := "1 waiting call would go on:\n  " + named; draft.GoesOn != want {
		t.Errorf("the draft says %q, want %q", draft.GoesOn, want)
	}
	grant.SignWith(signer.GrantSigner(), &draft.Grant)
	var issued operator.IssueOutcome
	if verr := client.Call(ctx, operator.VerbGrantIssue, draft.Grant, &issued); verr != nil {
		t.Fatal(verr)
	}
	if want := "1 call that this covers no longer waits:\n  " + named; issued.GoesOn != want || len(issued.Warnings) != 0 {
		t.Errorf("the issued grant says %q and warns %+v, want %q", issued.GoesOn, issued.Warnings, want)
	}
	if failed := <-ran; failed != "" {
		t.Errorf("of the call that was let on: %s", failed)
	}
}
