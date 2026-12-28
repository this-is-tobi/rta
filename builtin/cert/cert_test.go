package cert

import (
	"context"
	"encoding/pem"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/builtin/internal/noanswer/noanswertest"
	"github.com/this-is-tobi/rta/builtin/internal/x509check"
	"github.com/this-is-tobi/rta/internal/pathguard"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// blackhole is a listener that accepts a TCP connection and then says
// nothing at all — the shape of a host behind a firewall that drops packets
// rather than refusing them. A dial with no deadline waits it out forever,
// which is the case every test below depends on.
func blackhole(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var held []net.Conn
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			held = append(held, conn)
			mu.Unlock()
		}
	}()
	t.Cleanup(func() {
		ln.Close()
		mu.Lock()
		defer mu.Unlock()
		for _, c := range held {
			c.Close()
		}
	})
	return ln.Addr().String()
}

// startTLS returns a local TLS server's host:port and its leaf cert as PEM.
func startTLS(t *testing.T) (addr string, pemPath string) {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	t.Cleanup(srv.Close)
	addr = strings.TrimPrefix(srv.URL, "https://")

	leaf := srv.TLS.Certificates[0]
	pemPath = filepath.Join(t.TempDir(), "leaf.pem")
	f, err := os.Create(pemPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := pem.Encode(f, &pem.Block{Type: "CERTIFICATE", Bytes: leaf.Certificate[0]}); err != nil {
		t.Fatal(err)
	}
	return addr, pemPath
}

func req(values map[string]any) plugin.Request {
	return plugin.NewRequest(values, false, false)
}

// expiry is what cert.expiry answers req, read as the host reads it.
func expiry(req plugin.Request) (view.View, error) {
	v, err := runExpiry(context.Background(), req)
	return plugin.Outcome(req.Surface().Exits(), v, err)
}

func TestPluginIsValid(t *testing.T) {
	if err := Plugin().Validate(); err != nil {
		t.Fatal(err)
	}
}

// cert.expiry dials whatever hosts the caller lists with nothing standing
// between an MCP caller and the network — see its declaration comment in
// Plugin() for why it differs from its Path-typed siblings.
func TestExpiryNeedsAGrantScopedToTargets(t *testing.T) {
	for _, c := range Plugin().Capabilities {
		if c.ID != "cert.expiry" {
			continue
		}
		if !c.NeedsGrant {
			t.Error("cert.expiry.NeedsGrant = false, want true")
		}
		if c.Scope != "targets" {
			t.Errorf("cert.expiry.Scope = %q, want %q", c.Scope, "targets")
		}
		return
	}
	t.Fatal("cert.expiry not registered")
}

func TestInspectLiveHost(t *testing.T) {
	addr, _ := startTLS(t)
	v, err := runInspect(context.Background(), req(map[string]any{"target": addr}))
	if err != nil {
		t.Fatal(err)
	}
	kv := v.(view.KeyValue)
	keys := map[string]string{}
	for _, p := range kv.Pairs {
		keys[p.Key] = p.Value
	}
	for _, want := range []string{"subject", "issuer", "not-after", "expires-in", "sha256", "chain"} {
		if keys[want] == "" {
			t.Errorf("missing key %q in %v", want, keys)
		}
	}
	// httptest uses a self-signed cert: chain must be reported invalid.
	if !strings.HasPrefix(keys["chain"], "INVALID") {
		t.Errorf("self-signed chain reported as %q", keys["chain"])
	}
}

func TestInspectPEMFile(t *testing.T) {
	_, pemPath := startTLS(t)
	v, err := runInspect(context.Background(), req(map[string]any{"target": pemPath}))
	if err != nil {
		t.Fatal(err)
	}
	if len(v.(view.KeyValue).Pairs) == 0 {
		t.Error("empty inspect result from PEM")
	}
	// cert.tls reads a handshake, which a file has none of, and says so by
	// its ID, which every surface shares — not as the CLI types it.
	_, err = runTLS(context.Background(), req(map[string]any{"target": pemPath}))
	if verr := view.AsError(err, "cert.test"); verr.Code != "cert.tls.filetarget" ||
		!strings.Contains(verr.Message, "cert.tls needs a live host") {
		t.Errorf("cert.tls given a file = %v", err)
	}
}

func TestChain(t *testing.T) {
	addr, _ := startTLS(t)
	v, err := runChain(context.Background(), req(map[string]any{"target": addr}))
	if err != nil {
		t.Fatal(err)
	}
	tree := v.(view.Tree)
	if len(tree.Roots) != 1 {
		t.Fatalf("chain roots = %d", len(tree.Roots))
	}
	if !strings.Contains(tree.Roots[0].Detail, "expires") {
		t.Errorf("node detail = %q", tree.Roots[0].Detail)
	}
}

func TestExpiryTable(t *testing.T) {
	addr, _ := startTLS(t)
	v, err := expiry(req(map[string]any{
		"targets":     []string{addr, "closed.invalid:1"},
		"warn-within": "30d",
	}))
	if err != nil {
		t.Fatal(err)
	}
	tbl := v.(view.Table)
	if len(tbl.Rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(tbl.Rows))
	}
	// Reachable host resolves to a status; unreachable one reports the error
	// inline, and comes first: it is the row that needs somebody.
	if !strings.HasPrefix(tbl.Rows[0][3], "ERROR") {
		t.Errorf("unreachable host status = %q", tbl.Rows[0][3])
	}
	if tbl.Rows[1][3] == "" {
		t.Error("empty status for live host")
	}
}

// The exit status of `rta cert expiry` says whether every host could be checked,
// as the recipe promises. The table is the whole answer and is still drawn: the
// failure carries it (plugin.AnsweredError) for the one surface that exits.
// Every other surface is handed the table alone, since an agent or a tile that
// asked about forty hosts and got one error back would lose the thirty-nine
// that answered.
func TestExpiryFailsAfterItsTableWhenAHostCouldNotBeChecked(t *testing.T) {
	live, _ := startTLS(t)
	values := map[string]any{"targets": []string{live, "127.0.0.1:1"}, "warn-within": "30d", "timeout": "2s"}

	v, err := expiry(req(values).WithSurface(plugin.SurfaceCLI))
	var answered *plugin.AnsweredError
	if !errors.As(err, &answered) {
		t.Fatalf("at a terminal: err = %v (view %v), want the table carried by a failure", err, v)
	}
	rows := answered.View.(view.Table).Rows
	if len(rows) != 2 || !strings.HasPrefix(rows[0][3], "ERROR") || strings.HasPrefix(rows[1][3], "ERROR") {
		t.Errorf("the carried table = %v, want the failed host's row and the live host's", rows)
	}
	verr := view.AsError(err, "x")
	if verr.Code != "cert.expiry.failed" || verr.Message != "1 of 2 hosts could not be checked" ||
		!strings.Contains(verr.Hint, "ERROR") {
		t.Errorf("failure = %s %q (%q)", verr.Code, verr.Message, verr.Hint)
	}

	for _, surface := range []plugin.Surface{plugin.SurfaceMCP, plugin.SurfaceTUI, plugin.SurfaceUnknown} {
		v, err := expiry(req(values).WithSurface(surface))
		if err != nil {
			t.Errorf("surface %q: err = %v, want the table alone", surface, err)
		} else if n := len(v.(view.Table).Rows); n != 2 {
			t.Errorf("surface %q: %d rows, want 2", surface, n)
		}
	}

	ok := map[string]any{"targets": []string{live}, "warn-within": "30d", "timeout": "2s"}
	if _, err := expiry(req(ok).WithSurface(plugin.SurfaceCLI)); err != nil {
		t.Errorf("every host checked: err = %v, want none", err)
	}
	// A certificate that has ended is a finding the exit status leaves to the
	// verdict column, as the recipe says: the host could be checked.
	expired, key := chainOf(t, -day, 400*day, 400*day)
	gone := map[string]any{"targets": []string{serveChain(t, expired, key)}, "warn-within": "30d", "timeout": "2s"}
	if _, err := expiry(req(gone).WithSurface(plugin.SurfaceCLI)); err != nil {
		t.Errorf("an expired certificate: err = %v, want none", err)
	}
}

func TestTLSReport(t *testing.T) {
	addr, _ := startTLS(t)
	v, err := runTLS(context.Background(), req(map[string]any{"target": addr}))
	if err != nil {
		t.Fatal(err)
	}
	kv := v.(view.KeyValue)
	var version string
	for _, p := range kv.Pairs {
		if p.Key == "version" {
			version = p.Value
		}
	}
	if !strings.HasPrefix(version, "TLS") {
		t.Errorf("version = %q", version)
	}
}

func TestTLSRejectsFileTarget(t *testing.T) {
	_, pemPath := startTLS(t)
	_, err := runTLS(context.Background(), req(map[string]any{"target": pemPath}))
	ve := view.AsError(err, "x")
	if ve == nil || ve.Code != "cert.tls.filetarget" {
		t.Errorf("want cert.tls.filetarget, got %v", err)
	}
}

// Over MCP a host is never dialled, so "pass host[:port] instead" sends an
// agent from one refusal to the next: it is told what does report a host's
// handshake there.
func TestTLSOfAFileOverMCPSendsAnAgentToTheProbe(t *testing.T) {
	_, pemPath := startTLS(t)
	_, err := runTLS(context.Background(), req(map[string]any{"target": pemPath}).WithSurface(plugin.SurfaceMCP))
	ve := view.AsError(err, "x")
	if want := "the `net_probe` tool with `tls`"; ve.Code != "cert.tls.filetarget" || !strings.Contains(ve.Hint, want) {
		t.Errorf("over MCP: %s %q, want a hint naming %s", ve.Code, ve.Hint, want)
	}
	_, err = runTLS(context.Background(), req(map[string]any{"target": pemPath}).WithSurface(plugin.SurfaceCLI))
	if ve := view.AsError(err, "x"); ve.Hint != "pass host[:port] instead" {
		t.Errorf("at a terminal: %q, want the host to be passed instead", ve.Hint)
	}
}

// cert.inspect/chain/pem/tls carry no NeedsGrant, unlike cert.expiry and
// net.probe/net.port, because today they do not need it: targetField's
// pathguard.Check step (see Plugin()'s comment on targetField) rewrites a
// bare host:port into "<cwd>/host:port" before it ever reaches dialCerts,
// and that string can never split back into a dialable address. This pins
// the mechanism itself rather than leaving it assumed — if pathguard's
// handling of a non-path value ever changes so a live host becomes reachable
// through this field again, this test fails, and these four need the same
// NeedsGrant + Scope: "target" treatment cert.expiry got instead of a
// silently reopened gap.
func TestLiveHostTargetIsUndialableOnceRoutedThroughThePathGate(t *testing.T) {
	addr, _ := startTLS(t)
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	guard, err := pathguard.New(wd)
	if err != nil {
		t.Fatal(err)
	}
	resolved, verr := guard.Check("target", addr)
	if verr != nil {
		return // refused outright is even safer than corrupted
	}
	if _, err := runInspect(context.Background(), req(map[string]any{
		"target": resolved, "timeout": "2s",
	})); err == nil {
		t.Fatal("a host:port value rewritten by the path gate still reached a live host — " +
			"cert.inspect/chain/pem/tls need NeedsGrant now")
	}
}

// A target the call's bounds refuse — rta's own state under a root, by its
// name or by another name for one of its files — is refused as the bounds
// refuse it, by every capability that reads a PEM file. The refusal was taken
// for "not a file", and the path was dialled as a host: cert.dial.failed,
// with a DNS lookup of the path for a reason.
func TestABoundsRefusalOfTheTargetIsTheAnswer(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "data")
	t.Setenv("RTA_DATA_DIR", data)
	t.Setenv("RTA_CONFIG", filepath.Join(t.TempDir(), "config.yaml"))
	if err := os.MkdirAll(data, 0o700); err != nil {
		t.Fatal(err)
	}
	key := filepath.Join(data, "grants.key")
	if err := os.WriteFile(key, []byte("seal"), 0o600); err != nil {
		t.Fatal(err)
	}
	targets := []string{key}
	if link := filepath.Join(root, "notes.txt"); os.Link(key, link) == nil {
		targets = append(targets, link)
	}
	g, err := pathguard.New(root)
	if err != nil {
		t.Fatal(err)
	}
	runs := map[string]func(context.Context, plugin.Request) (view.View, error){
		"cert.inspect": runInspect, "cert.chain": runChain, "cert.pem": runPEM, "cert.tls": runTLS,
	}
	for _, target := range targets {
		r := req(map[string]any{"target": target, "timeout": "2s"}).WithSurface(plugin.SurfaceMCP).
			WithConfinement(g.Derived).WithBounds(g.Bounds())
		for id, run := range runs {
			_, err := run(context.Background(), r)
			if verr := view.AsError(err, "x"); verr.Code != "core.mcp.path.protected" {
				t.Errorf("%s of %s: %v, want the bounds' refusal", id, filepath.Base(target), err)
			}
		}
	}
}

func TestDialFailureIsCodedWithHint(t *testing.T) {
	_, err := runInspect(context.Background(), req(map[string]any{"target": "closed.invalid:1"}))
	ve := view.AsError(err, "x")
	if ve.Code != "cert.dial.failed" || ve.Hint == "" {
		t.Errorf("want coded error with hint, got %+v", ve)
	}
}

// An IPv6 address is a host like any other, dialled at 443 when it names no
// port. A colon anywhere in the target was taken for a port, and every IPv6
// address holds one, so `cert expiry 2001:db8::1` was "too many colons" and
// `[2001:db8::1]` "missing port", where an IPv4 address or a name was dialled
// at 443. The dial is made with its context already done, so the address it
// was made to is read off its refusal and nothing leaves the machine.
func TestAnIPv6AddressThatNamesNoPortIsDialledAt443(t *testing.T) {
	done, cancel := context.WithCancel(context.Background())
	cancel()
	for _, c := range []struct{ target, addr string }{
		{"2001:db8::1", "[2001:db8::1]:443"},
		{"[2001:db8::1]", "[2001:db8::1]:443"},
		{"[2001:db8::1]:8443", "[2001:db8::1]:8443"},
		{"fe80::1%lo0", "[fe80::1%lo0]:443"},
		{"192.0.2.1", "192.0.2.1:443"},
		{"192.0.2.1:8443", "192.0.2.1:8443"},
	} {
		_, _, err := dialCerts(done, plugin.SurfaceCLI, c.target, time.Second)
		if ve := view.AsError(err, "x"); ve.Code != "cert.dial.failed" || !strings.HasPrefix(ve.Message, "connecting to "+c.addr+":") {
			t.Errorf("%s: %v, want it dialled at %s", c.target, err, c.addr)
		}
	}

	_, _, err := dialCerts(done, plugin.SurfaceCLI, "a:b:c", time.Second)
	if ve := view.AsError(err, "x"); ve.Code != "cert.target.invalid" || !strings.Contains(ve.Hint, "[ipv6]:port") {
		t.Errorf("a target that is no address: %+v, want cert.target.invalid with a hint that spells an IPv6 host", ve)
	}
}

// The summaries of the four that take a host or a file name a host, and over
// MCP none of them dials one: an agent picks a tool by its first line, sends a
// host, and is refused. What differs there is said in each one's text.
func TestEveryCapabilityThatTakesAHostOrAFileSaysWhatItDoesOverMCP(t *testing.T) {
	for _, c := range Plugin().Capabilities {
		switch c.ID {
		case "cert.inspect", "cert.chain", "cert.pem", "cert.tls":
			if !strings.Contains(c.Description, "Over MCP") {
				t.Errorf("%s: the description does not say what it does over MCP: %q", c.ID, c.Description)
			}
		}
	}
}

// A hint that sends the reader to another capability spells it the way the
// reader's surface does: over MCP the way to check a live host is the
// cert_expiry tool, and "cert.expiry" is a name that tool list does not hold.
func TestAHintToCertExpiryIsSpelledForTheSurfaceAsking(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "host.example:443")
	_, err := runChain(context.Background(), req(map[string]any{"target": missing}).WithSurface(plugin.SurfaceMCP))
	if ve := view.AsError(err, "x"); ve.Code != "cert.file.notfound" || !strings.Contains(ve.Hint, "`cert_expiry`") {
		t.Errorf("over MCP: %s %q, want a hint naming the cert_expiry tool", ve.Code, ve.Hint)
	}
	_, err = runInspect(context.Background(), req(map[string]any{"target": "host.example.pem:443"}).
		WithSurface(plugin.SurfaceCLI))
	if ve := view.AsError(err, "x"); ve.Code != "cert.target.notahost" || !strings.Contains(ve.Hint, "`rta cert expiry`") {
		t.Errorf("a file mistaken for a host: %s %q, want the hint spelled as a command", ve.Code, ve.Hint)
	}
}

// cert was the only network-touching family in the catalogue with no timeout
// input, so every capability that dials has to declare one — and declare the
// same one, since a per-capability guess is how `cert inspect` and `cert tls`
// end up disagreeing about how long a host gets to answer. The three over what
// is trusted read this machine's own store and dial nothing.
func TestEveryCapabilityDeclaresTheSameTimeout(t *testing.T) {
	local := map[string]bool{}
	for _, c := range trustCapabilities() {
		local[c.ID] = true
	}
	for _, c := range Plugin().Capabilities {
		if local[c.ID] {
			continue
		}
		var f *plugin.Field
		for i := range c.Inputs {
			if c.Inputs[i].Name == "timeout" {
				f = &c.Inputs[i]
			}
		}
		if f == nil {
			t.Errorf("%s dials but declares no timeout", c.ID)
			continue
		}
		if f.Type != plugin.Duration || f.Default != plugin.FormatDuration(defaultTimeout) || f.Min != "1s" || f.Max != "2m" {
			t.Errorf("%s timeout = %+v, want a Duration bounded 1s..2m defaulting to %s",
				c.ID, *f, plugin.FormatDuration(defaultTimeout))
		}
	}
}

// loadCerts dialed with the caller's bare context, which on the CLI carries
// no deadline and over MCP is unbounded from the client. A host that
// completes the TCP connect and then never speaks TLS therefore hung the
// command with nothing to cancel it but Ctrl-C.
func TestDialIsBoundedByTheDeclaredTimeout(t *testing.T) {
	addr := blackhole(t)
	done := make(chan error, 1)
	start := time.Now()
	go func() {
		_, err := runInspect(context.Background(), req(map[string]any{"target": addr, "timeout": "1s"}))
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("a host that never completes the handshake returned a certificate")
		}
		if elapsed := time.Since(start); elapsed > 5*time.Second {
			t.Errorf("dial returned after %s, want about 1s", elapsed)
		}
		noanswertest.Told(t, err.Error(), "connecting to "+addr+": no answer within 1s")
	case <-time.After(10 * time.Second):
		t.Fatal("runInspect never returned — the dial is not bounded by --timeout")
	}
}

// Two guarantees at once. The walk used to be sequential, so one filtered
// host cost a whole timeout before the next was dialed and `cert expiry`
// across forty hosts took forty timeouts back to back. And the sort that puts
// the urgent rows first must not lose or double one: every target listed is
// one row, named in its first cell, the ones that failed in the order they were
// listed and the live one after them.
func TestExpiryChecksTargetsConcurrentlyAndNamesEveryRow(t *testing.T) {
	live, _ := startTLS(t)
	targets := []string{live, blackhole(t), blackhole(t), blackhole(t), blackhole(t)}

	start := time.Now()
	v, err := expiry(req(map[string]any{
		"targets": targets, "warn-within": "30d", "timeout": "1s",
	}))
	if err != nil {
		t.Fatal(err)
	}
	// Four silent targets at a one-second timeout each: sequential is at
	// least four seconds, concurrent is a little over one.
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Errorf("runExpiry took %s for four one-second timeouts — targets are still walked one at a time", elapsed)
	}

	tbl := v.(view.Table)
	if len(tbl.Rows) != len(targets) {
		t.Fatalf("rows = %d, want %d", len(tbl.Rows), len(targets))
	}
	want := append(slices.Clone(targets[1:]), targets[0])
	for i, w := range want {
		if tbl.Rows[i][0] != w {
			t.Errorf("row %d target = %q, want %q — the failed hosts in the order they were listed, then the live one", i, tbl.Rows[i][0], w)
		}
	}
	if strings.HasPrefix(tbl.Rows[len(targets)-1][3], "ERROR") {
		t.Errorf("live host reported %q", tbl.Rows[len(targets)-1][3])
	}
	for i := 0; i < len(targets)-1; i++ {
		if !strings.HasPrefix(tbl.Rows[i][3], "ERROR") {
			t.Errorf("row %d status = %q, want an inline ERROR", i, tbl.Rows[i][3])
		}
	}
}

// The warn window was written down twice — 30 here, a private 15 inside the
// audit's cert-expiry check — so the same certificate 20 days from expiry
// came back "ok" from `rta audit web` and "WARN <30d" from `rta cert expiry`.
func TestExpiryWarnWithinDefaultsToTheSharedWindow(t *testing.T) {
	for _, c := range Plugin().Capabilities {
		if c.ID != "cert.expiry" {
			continue
		}
		for _, f := range c.Inputs {
			if f.Name == "warn-within" {
				if f.Default != plugin.FormatDuration(x509check.DefaultWarnWithin) || f.Default != "30d" {
					t.Errorf("warn-within default = %v, want the shared %v, written 30d", f.Default, x509check.DefaultWarnWithin)
				}
				return
			}
		}
		t.Fatal("cert.expiry declares no warn-within")
	}
	t.Fatal("cert.expiry not registered")
}

// The shared verdict is "" for a chain that validates, which is right for a
// grader deciding pass/fail and wrong for a row a person reads: a blank
// value next to "chain" is a check that did not run, not one that passed.
func TestChainVerdictNamesThePassingCase(t *testing.T) {
	if got := chainVerdict(""); got != "valid" {
		t.Errorf(`chainVerdict("") = %q, want "valid"`, got)
	}
	if got := chainVerdict("INVALID: unknown authority"); got != "INVALID: unknown authority" {
		t.Errorf("chainVerdict rewrote a reason to %q", got)
	}
}

// The time left is counted down to the second. A certificate with 30 minutes
// left read "0h" and one that expired this morning "expired 0d ago": the
// two rows a table of expiries exists to flag, said in a unit too coarse to
// tell them from a certificate with all day.
func TestTimeLeftIsCountedInTheUnitThatAnswers(t *testing.T) {
	now := time.Date(2026, 10, 3, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		at   time.Duration
		want string
	}{
		{89*24*time.Hour + 5*time.Hour, "89d"},
		{24 * time.Hour, "1d"},
		{23*time.Hour + 59*time.Minute, "23h59m"},
		{30 * time.Minute, "30m"},
		{90 * time.Second, "1m30s"},
		{45 * time.Second, "45s"},
		{500 * time.Millisecond, "1s"},
		{-300 * time.Millisecond, "expired just now"},
		{-30 * time.Second, "expired 30s ago"},
		{-30 * time.Minute, "expired 30m ago"},
		{-3 * time.Hour, "expired 3h ago"},
		{-3 * 24 * time.Hour, "expired 3d ago"},
	} {
		if got := untilAt(now.Add(c.at), now); got != c.want {
			t.Errorf("%v from now = %q, want %q", c.at, got, c.want)
		}
	}
	// 9999-12-31 is how a certificate says it does not expire (RFC 5280, 4.1.2.5), further off
	// than a time.Duration holds: it read "106751d", the most one does.
	never := time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC)
	if got := untilAt(never, now); got != "2912167d" {
		t.Errorf("the end of a certificate with none = %q, want the days there are", got)
	}
	seconds := expiryResult{cells: []string{"-", "-", "-", "-"}, notAfter: never}.valued()[1].Value
	left, err := strconv.ParseFloat(seconds, 64)
	if days := left / (24 * 60 * 60); err != nil || days < 2_800_000 {
		t.Errorf("it is valued %s (%v), which is %.0f days", seconds, err, days)
	}
}

// A handshake at a host somebody named is a conversation with that host, and a
// tile of one ran it at the pace a read of this machine gets, every five
// seconds: 720 handshakes an hour at a production endpoint, which its operator
// sees in their logs and may take for a probe. What these answer moves by the
// day, and the person who just renewed a certificate presses `r`. The pace is
// a floor: a tile that states a faster one is held to it.
func TestWhatHandshakesWithAHostDeclaresAPaceFloor(t *testing.T) {
	want := map[string]bool{"cert.tls": false, "cert.chain": false, "cert.inspect": false}
	for _, c := range Plugin().Capabilities {
		if _, ok := want[c.ID]; !ok {
			continue
		}
		want[c.ID] = true
		if c.Pace() != 5*time.Minute {
			t.Errorf("%s runs on a tile every %s, want 5m0s", c.ID, c.Pace())
		}
		if got, cut := plugin.ClampPace(c, 5*time.Second); got != 5*time.Minute || !cut {
			t.Errorf("%s: a tile asking for 5s runs every %s (cut %v), want the floor of 5m0s", c.ID, got, cut)
		}
		if got, cut := plugin.ClampPace(c, 10*time.Minute); got != 10*time.Minute || cut {
			t.Errorf("%s: a tile asking for 10m runs every %s (cut %v), want it left alone", c.ID, got, cut)
		}
	}
	for id, found := range want {
		if !found {
			t.Errorf("%s is not declared", id)
		}
	}
}
