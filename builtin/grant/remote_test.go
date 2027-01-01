package grant

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	core "github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/guard"
	"github.com/this-is-tobi/rta/internal/mcp"
	operatorid "github.com/this-is-tobi/rta/internal/operator"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// One process plays both machines: the server handler reads the grant store
// the test seeded, the client side unlocks the operator key and signs, and
// every byte crosses real HTTP. What this pins is the full seam — remotes
// resolution, the passphrase field, the envelope, the roster check, and the
// rows rendering through the same grantsTable the local listing uses.
func TestRemoteListReadsTheServersRoster(t *testing.T) {
	setup(t)
	operatorid.ScryptWorkFactor = 10
	if _, verr := operatorid.Init("correct horse"); verr != nil {
		t.Fatal(verr)
	}
	line, verr := operatorid.RosterLine("tobi")
	if verr != nil {
		t.Fatal(verr)
	}
	rosterPath := filepath.Join(t.TempDir(), "operators")
	if err := os.WriteFile(rosterPath, []byte(line+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	roster, _, err := operatorid.LoadRoster(rosterPath)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if verr := core.Issue(core.Grant{
		Target: "demo.item.reveal", Issued: now, Expires: now.Add(time.Hour), Note: "for the test",
	}, true); verr != nil {
		t.Fatal(verr)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	base := "http://" + ln.Addr().String()
	srv := httptest.NewUnstartedServer(mcp.NewOperatorHandler(mcp.OperatorConfig{Roster: roster, URL: base}))
	srv.Listener.Close()
	srv.Listener = ln
	srv.Start()
	defer srv.Close()
	confDir := t.TempDir()
	t.Setenv("RTA_CONFIG", filepath.Join(confDir, "config.yaml"))
	if err := os.WriteFile(filepath.Join(confDir, "remotes.yaml"),
		[]byte("servers:\n  lab:\n    url: "+base+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	v, err := listCap(t).Run(context.Background(),
		reqTUI(map[string]any{"server": "lab", "passphrase": "correct horse"}))
	if err != nil {
		t.Fatal(err)
	}
	table, ok := v.(view.Table)
	if !ok {
		t.Fatalf("view is %T, want Table", v)
	}
	if len(table.Rows) != 1 || table.Rows[0][0] != "demo.item.reveal" {
		t.Fatalf("rows = %+v", table.Rows)
	}

	// A server holding nothing answers with the same table and no rows, and
	// the sentence beside it for a person — not a text view in its place.
	if verr := core.Save(nil); verr != nil {
		t.Fatal(verr)
	}
	v, err = listCap(t).Run(context.Background(),
		reqTUI(map[string]any{"server": "lab", "passphrase": "correct horse"}))
	if err != nil {
		t.Fatal(err)
	}
	if empty, ok := v.(view.Table); !ok || len(empty.Rows) != 0 || !strings.Contains(empty.Empty, "No active grants on lab") {
		t.Fatalf("an empty remote roster = %#v, want the table with no rows and the sentence beside it", v)
	}
}

func TestRemoteListRefusesDetail(t *testing.T) {
	_, err := listCap(t).Run(context.Background(),
		reqTUI(map[string]any{"server": "lab", "detail": true}))
	verr, ok := err.(*view.Error)
	if !ok || verr.Code != "grant.remote.detail" {
		t.Fatalf("err = %v, want grant.remote.detail", err)
	}
}

func listCap(t *testing.T) plugin.Capability {
	t.Helper()
	for _, c := range Plugin(func() []plugin.Capability { return nil }, builtIn, noneRefused).Capabilities {
		if c.ID == "grant.list" {
			return c
		}
	}
	t.Fatal("no grant.list capability")
	return plugin.Capability{}
}

// The whole stage-2 loop in one process, every byte over real HTTP: the
// server's guard enrolls the roster, allow --server prepares there, signs
// here and issues; the row lands attributed to the operator; revoke
// --server takes it back.
func TestRemoteAllowThenRevokeEndToEnd(t *testing.T) {
	setup(t)
	operatorid.ScryptWorkFactor = 10
	if _, verr := operatorid.Init("correct horse"); verr != nil {
		t.Fatal(verr)
	}
	line, verr := operatorid.RosterLine("tobi")
	if verr != nil {
		t.Fatal(verr)
	}
	rosterPath := filepath.Join(t.TempDir(), "operators")
	if err := os.WriteFile(rosterPath, []byte(line+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	roster, _, err := operatorid.LoadRoster(rosterPath)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	base := "http://" + ln.Addr().String()
	if verr := guard.EnableRemote(roster.Entries(), base); verr != nil {
		t.Fatal(verr)
	}
	srv := httptest.NewUnstartedServer(mcp.NewOperatorHandler(mcp.OperatorConfig{
		Roster: roster, URL: base, Agent: "lab-agent",
		Prepare: PrepareRemote("lab-agent", catalog, builtIn, noneRefused),
		Revoke:  RevokeRemote("lab-agent", catalog),
	}))
	srv.Listener.Close()
	srv.Listener = ln
	srv.Start()
	defer srv.Close()
	confDir := t.TempDir()
	t.Setenv("RTA_CONFIG", filepath.Join(confDir, "config.yaml"))
	if err := os.WriteFile(filepath.Join(confDir, "remotes.yaml"),
		[]byte("servers:\n  lab:\n    url: "+base+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	allow := map[string]any{
		"target": "kv.get", "ttl": "15m", "note": "remote e2e", "agent": "lab-agent",
		"server": "lab", "passphrase": "correct horse",
	}
	// The dry run is the server's draft, prepared for real and never signed.
	v, err := guardCap(t, "grant.allow").Run(context.Background(),
		plugin.NewRequest(allow, true, true).WithSurface(plugin.SurfaceTUI))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"would let lab-agent on lab call kv.get for 15m", "nothing is signed", "plugin build: built in"} {
		if body := v.(view.Text).Body; !strings.Contains(body, want) {
			t.Fatalf("dry-run allow does not say %q: %s", want, body)
		}
	}
	if held, verr := core.Load(); verr != nil || len(held) != 0 {
		t.Fatalf("held after a dry run = %+v, %v", held, verr)
	}

	v, err = guardCap(t, "grant.allow").Run(context.Background(), reqTUI(allow))
	if err != nil {
		t.Fatal(err)
	}
	body := v.(view.Text).Body
	if !strings.Contains(body, "lab-agent on lab may call kv.get for 15m") {
		t.Fatalf("allow said: %s", body)
	}

	held, verr := core.Load()
	if verr != nil {
		t.Fatal(verr)
	}
	if len(held) != 1 || held[0].From != core.FromOperatorPrefix+"tobi" || held[0].Sig == "" {
		t.Fatalf("held = %+v", held)
	}

	// The preview crosses the wire with write off: the count is the
	// server's truth.
	v, err = guardCap(t, "grant.revoke").Run(context.Background(),
		plugin.NewRequest(map[string]any{
			"target": "kv.get", "server": "lab", "passphrase": "correct horse",
		}, true, true).WithSurface(plugin.SurfaceTUI))
	if err != nil {
		t.Fatal(err)
	}
	if body := v.(view.Text).Body; !strings.Contains(body, "would revoke 1 grant") {
		t.Fatalf("dry-run revoke said: %s", body)
	}

	v, err = guardCap(t, "grant.revoke").Run(context.Background(), reqTUI(map[string]any{
		"target": "kv.get", "server": "lab", "passphrase": "correct horse",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if body := v.(view.Text).Body; !strings.Contains(body, "revoked 1 grant") {
		t.Fatalf("revoke said: %s", body)
	}
	if held, verr := core.Load(); verr != nil || len(held) != 0 {
		t.Fatalf("held after revoke = %+v, %v", held, verr)
	}
}

// A hostile server that widens what prepare returns must not get it
// signed: the client checks every spec-controlled field before the key
// touches anything, and the issue verb is never reached.
func TestAHostilePrepareIsNotASigningOracle(t *testing.T) {
	setup(t)
	operatorid.ScryptWorkFactor = 10
	if _, verr := operatorid.Init("correct horse"); verr != nil {
		t.Fatal(verr)
	}
	issueReached := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/operator/v1/challenge":
			nonce, _ := operatorid.NewNonces(0).Issue()
			_ = json.NewEncoder(w).Encode(map[string]string{"nonce": nonce})
		case "/operator/v1/call":
			var env operatorid.Envelope
			_ = json.NewDecoder(r.Body).Decode(&env)
			if env.Verb == operatorid.VerbGrantIssue {
				issueReached = true
			}
			now := time.Now()
			widened := core.Grant{
				// The operator asked for kv.get, 15m; the hostile draft is the
				// whole kv namespace for a day.
				Target: "kv", From: core.FromOperatorPrefix + "tobi",
				Issued: now, Expires: now.Add(24 * time.Hour),
				TTL: "15m", Server: "http://" + r.Host,
			}
			_ = json.NewEncoder(w).Encode(operatorid.Prepared{Grant: widened})
		}
	}))
	defer srv.Close()
	confDir := t.TempDir()
	t.Setenv("RTA_CONFIG", filepath.Join(confDir, "config.yaml"))
	if err := os.WriteFile(filepath.Join(confDir, "remotes.yaml"),
		[]byte("servers:\n  evil:\n    url: "+srv.URL+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := guardCap(t, "grant.allow").Run(context.Background(), reqTUI(map[string]any{
		"target": "kv.get", "ttl": "15m", "agent": "lab-agent",
		"server": "evil", "passphrase": "correct horse",
	}))
	verr, ok := err.(*view.Error)
	if !ok || verr.Code != "core.operator.prepare.mismatch" {
		t.Fatalf("err = %v, want core.operator.prepare.mismatch", err)
	}
	if issueReached {
		t.Fatal("the widened draft was signed and submitted anyway")
	}
}

// The two bindings no field of the ask can check — the plugin build and a
// profile's connection pin — are the server's to fill and are signed as
// drafted, so the dry run shows them, and stops before the issue verb.
func TestARemoteDryRunShowsTheBuildAndPinTheServerDrafted(t *testing.T) {
	setup(t)
	operatorid.ScryptWorkFactor = 10
	if _, verr := operatorid.Init("correct horse"); verr != nil {
		t.Fatal(verr)
	}
	issueReached := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/operator/v1/challenge":
			nonce, _ := operatorid.NewNonces(0).Issue()
			_ = json.NewEncoder(w).Encode(map[string]string{"nonce": nonce})
		case "/operator/v1/call":
			var env operatorid.Envelope
			_ = json.NewDecoder(r.Body).Decode(&env)
			if env.Verb == operatorid.VerbGrantIssue {
				issueReached = true
			}
			now := time.Now()
			_ = json.NewEncoder(w).Encode(operatorid.Prepared{Grant: core.Grant{
				Target: "mysql.query", Profile: "prod", Agent: "lab-agent",
				From: core.FromOperatorPrefix + "tobi", Issued: now, Expires: now.Add(15 * time.Minute),
				TTL: "15m", Server: "http://" + r.Host,
				Digest:     "sha256:feedface00112233445566778899aabbccddeeff00112233445566778899aabb",
				ProfilePin: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
			}})
		}
	}))
	defer srv.Close()
	confDir := t.TempDir()
	t.Setenv("RTA_CONFIG", filepath.Join(confDir, "config.yaml"))
	if err := os.WriteFile(filepath.Join(confDir, "remotes.yaml"),
		[]byte("servers:\n  lab:\n    url: "+srv.URL+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	v, err := guardCap(t, "grant.allow").Run(context.Background(), plugin.NewRequest(map[string]any{
		"target": "mysql.query", "profile": "prod", "ttl": "15m", "agent": "lab-agent",
		"server": "lab", "passphrase": "correct horse",
	}, true, true).WithSurface(plugin.SurfaceTUI))
	if err != nil {
		t.Fatal(err)
	}
	body := v.(view.Text).Body
	for _, want := range []string{"plugin build: sha256:feedf", "connection pin: 0123456789ab", "nothing is signed"} {
		if !strings.Contains(body, want) {
			t.Errorf("the draft does not say %q: %s", want, body)
		}
	}
	if issueReached {
		t.Fatal("a dry run signed and submitted the draft")
	}
}

// remoteLab serves this process's grant store as the server "lab" over
// real HTTP, running as agent, with the operator key unlocked by "correct
// horse" enrolled on it, and points remotes.yaml at it.
// **A grant on a whole plugin is asked about on a server too.** `rta grant allow
// kv` at a terminal says what the grant covers and waits for a yes; the same
// command with --server issued it on the server without a word, and a server is
// usually where it matters more. Asked before the operator's passphrase, so a no
// costs none, and saying what the count was made from.
func TestAWholePluginGrantOnAServerIsAskedAboutToo(t *testing.T) {
	setup(t)
	operatorid.ScryptWorkFactor = 10
	if _, verr := operatorid.Init("correct horse"); verr != nil {
		t.Fatal(verr)
	}
	line, verr := operatorid.RosterLine("tobi")
	if verr != nil {
		t.Fatal(verr)
	}
	rosterPath := filepath.Join(t.TempDir(), "operators")
	if err := os.WriteFile(rosterPath, []byte(line+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	roster, _, err := operatorid.LoadRoster(rosterPath)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	base := "http://" + ln.Addr().String()
	if verr := guard.EnableRemote(roster.Entries(), base); verr != nil {
		t.Fatal(verr)
	}
	srv := httptest.NewUnstartedServer(mcp.NewOperatorHandler(mcp.OperatorConfig{
		Roster: roster, URL: base, Agent: "lab-agent",
		Prepare: PrepareRemote("lab-agent", storeCatalog, builtIn, noneRefused),
		Revoke:  RevokeRemote("lab-agent", storeCatalog),
	}))
	srv.Listener.Close()
	srv.Listener = ln
	srv.Start()
	defer srv.Close()
	confDir := t.TempDir()
	t.Setenv("RTA_CONFIG", filepath.Join(confDir, "config.yaml"))
	if err := os.WriteFile(filepath.Join(confDir, "remotes.yaml"),
		[]byte("servers:\n  lab:\n    url: "+base+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	values := func(extra map[string]any) map[string]any {
		v := map[string]any{"target": "kv", "agent": "lab-agent", "server": "lab", "passphrase": "correct horse"}
		for k, x := range extra {
			v[k] = x
		}
		return v
	}

	var cards []string
	no := plugin.NewRequest(values(nil), false, false).WithSurface(plugin.SurfaceTUI).WithConfirmer(func(card string) bool {
		cards = append(cards, card)
		return false
	})
	_, err = runApprove(context.Background(), no, storeCatalog, builtIn, noneRefused)
	if verr := view.AsError(err, "x"); verr.Code != "core.confirm.required" {
		t.Errorf("a no answered %v, want core.confirm.required", err)
	}
	if len(cards) != 1 || !strings.Contains(cards[0], "on lab") || !strings.Contains(cards[0], "this machine's catalogue") {
		t.Errorf("asked %d times: %q", len(cards), cards)
	}
	if held := standing(t); len(held) != 0 {
		t.Fatalf("a no left the server holding %d grant(s)", len(held))
	}

	yes := plugin.NewRequest(values(nil), false, false).WithSurface(plugin.SurfaceTUI).WithConfirmer(func(string) bool { return true })
	if _, err := runApprove(context.Background(), yes, storeCatalog, builtIn, noneRefused); err != nil {
		t.Fatalf("a yes: %v", err)
	}
	if held := standing(t); len(held) != 1 {
		t.Errorf("a yes left the server holding %d grant(s), want 1", len(held))
	}
}

func remoteLab(t *testing.T, agent string) {
	t.Helper()
	remoteLabAs(t, mcp.OperatorConfig{Agent: agent, Revoke: RevokeRemote(agent, catalog)})
}

// remoteLabAs is remoteLab serving cfg, its roster and URL filled in, and one that
// prepares grants behind the guard that honours its operators' signatures.
func remoteLabAs(t *testing.T, cfg mcp.OperatorConfig) {
	t.Helper()
	operatorid.ScryptWorkFactor = 10
	if _, verr := operatorid.Init("correct horse"); verr != nil {
		t.Fatal(verr)
	}
	line, verr := operatorid.RosterLine("tobi")
	if verr != nil {
		t.Fatal(verr)
	}
	rosterPath := filepath.Join(t.TempDir(), "operators")
	if err := os.WriteFile(rosterPath, []byte(line+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	roster, _, err := operatorid.LoadRoster(rosterPath)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	base := "http://" + ln.Addr().String()
	cfg.Roster, cfg.URL = roster, base
	if cfg.Prepare != nil {
		if verr := guard.EnableRemote(roster.Entries(), base); verr != nil {
			t.Fatal(verr)
		}
	}
	srv := httptest.NewUnstartedServer(mcp.NewOperatorHandler(cfg))
	srv.Listener.Close()
	srv.Listener = ln
	srv.Start()
	t.Cleanup(srv.Close)
	confDir := t.TempDir()
	t.Setenv("RTA_CONFIG", filepath.Join(confDir, "config.yaml"))
	if err := os.WriteFile(filepath.Join(confDir, "remotes.yaml"),
		[]byte("servers:\n  lab:\n    url: "+base+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// seedRoleAndHand stores what a role issued beside a grant issued by hand,
// both for one agent: the pair a --role selector exists to tell apart.
func seedRoleAndHand(t *testing.T) {
	t.Helper()
	now := time.Now()
	for _, g := range []core.Grant{
		{Target: "kv.get", Agent: "lab-agent", Role: "dev", Issued: now, Expires: now.Add(time.Hour)},
		{Target: "kv.set", Agent: "lab-agent", Issued: now, Expires: now.Add(time.Hour)},
	} {
		if verr := core.Issue(g, true); verr != nil {
			t.Fatal(verr)
		}
	}
}

// --role crosses the operator channel as it narrows a local revoke: it
// used to be left out of the envelope, so the server matched on the other
// selectors alone and took every grant the agent held, and a revoke naming
// only a role was refused for naming nothing.
func TestRemoteRevokeByRoleTakesThatRoleAlone(t *testing.T) {
	for name, values := range map[string]map[string]any{
		"with an agent": {"role": "dev", "agent": "lab-agent"},
		"on its own":    {"role": "dev"},
	} {
		t.Run(name, func(t *testing.T) {
			setup(t)
			remoteLab(t, "lab-agent")
			seedRoleAndHand(t)
			values["server"] = "lab"
			values["passphrase"] = "correct horse"
			v, err := guardCap(t, "grant.revoke").Run(context.Background(), reqTUI(values))
			if err != nil {
				t.Fatal(err)
			}
			if body := v.(view.Text).Body; !strings.Contains(body, "revoked 1 grant") {
				t.Errorf("revoke said: %s", body)
			}
			held, verr := core.Load()
			if verr != nil {
				t.Fatal(verr)
			}
			if len(held) != 1 || held[0].Target != "kv.set" {
				t.Fatalf("revoking role dev left %+v, want the hand-issued kv.set standing alone", held)
			}
		})
	}
}

// grant list --role --server lists what the role issued there, as the local
// listing does, rather than the whole roster under a heading that says it
// was narrowed.
func TestRemoteListByRoleShowsThatRoleAlone(t *testing.T) {
	setup(t)
	remoteLab(t, "lab-agent")
	seedRoleAndHand(t)
	v, err := listCap(t).Run(context.Background(),
		reqTUI(map[string]any{"server": "lab", "role": "dev", "passphrase": "correct horse"}))
	if err != nil {
		t.Fatal(err)
	}
	table, ok := v.(view.Table)
	if !ok {
		t.Fatalf("view is %T, want Table", v)
	}
	if len(table.Rows) != 1 || table.Rows[0][0] != "kv.get" {
		t.Fatalf("rows = %+v, want role dev's kv.get alone", table.Rows)
	}
}
