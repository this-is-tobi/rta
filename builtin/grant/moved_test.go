package grant

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/agentlog"
	core "github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/guard"
	"github.com/this-is-tobi/rta/internal/session"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The build of vault that this rta loaded at its start, and the one installed since.
var startedWith, installedNow = strings.Repeat("a", 64), strings.Repeat("b", 64)

// vaultHere is the registry's word on the plugins of this process, which stays what it was.
func vaultHere(ns string) (string, bool) {
	if ns == "vault" {
		return startedWith, true
	}
	return "", true
}

// vaultIs has the vault that is installed be the build now from here on, and none that may run
// for "".
func vaultIs(t *testing.T, now string) {
	t.Helper()
	was := movedSince
	t.Cleanup(func() { movedSince = was })
	movedSince = func(ns, digest string) (string, bool, bool) {
		if ns != "vault" || digest != startedWith || now == startedWith {
			return "", false, false
		}
		return now, now != "", true
	}
}

// A yes is to what the question said, and a plugin replaced while it was up is nothing that was
// said: the grant would be for the build before, under a receipt that says the agent may call
// what is refused to it from then on.
func TestAPluginReplacedUnderTheQuestionIsNotGranted(t *testing.T) {
	for name, now := range map[string]string{"by another build": installedNow, "by nothing": ""} {
		t.Run(name, func(t *testing.T) {
			envSetup(t)
			vaultIs(t, startedWith)
			seq := refusedCall(t, agentlog.Entry{Cap: "vault.get", Profile: "staging", Records: []string{"token"}})
			allow := func(r plugin.Request) string {
				t.Helper()
				_, err := runApprove(context.Background(), r, callCatalog, vaultHere, noneRefused)
				var verr *view.Error
				if err != nil && !asError(err, &verr) {
					t.Fatal(err)
				}
				if verr == nil {
					return ""
				}
				return verr.Code
			}
			if got := allow(asked(map[string]any{"from": seq}, func(string) bool { vaultIs(t, now); return true })); got != "grant.from.changed" {
				t.Errorf("answered %q, want grant.from.changed", got)
			}
			vaultIs(t, startedWith)
			m, verr := Missing(plugin.SurfaceTUI, callCatalog, vaultHere, noneRefused, int64(seq), "")
			if verr != nil {
				t.Fatal(verr)
			}
			vaultIs(t, now)
			form := plugin.NewRequest(map[string]any{"from": seq, ShownInput: m.Shown()}, false, false).WithSurface(plugin.SurfaceTUI)
			if got := allow(form); got != "grant.from.changed" {
				t.Errorf("a form filled before is answered %q, want grant.from.changed", got)
			}
			if grants := standing(t); len(grants) != 0 {
				t.Errorf("%d grants were issued: %+v", len(grants), grants)
			}
		})
	}
}

// One that was replaced before the question is said on it, and wherever else a grant is issued:
// a screen that was open through an upgrade issues for the build it started with, and nothing
// else on it says so.
func TestAGrantForABuildReplacedSinceIsSaidToCoverNothing(t *testing.T) {
	const other = "vault was replaced since this rta started, and what is issued here is for the build before: " +
		"it covers nothing where the one installed now runs — start rta again and issue it there"
	const none = "vault was removed since this rta started, or may not run any more, and what is issued here is for the build before: " +
		"it covers nothing in a server that starts from now on — `rta plugin list` says what became of it"
	configDir, _ := envSetup(t)
	ownRole(t, configDir, "  dev:\n    grants:\n      - vault.get\n      - vault\n      - kv.get\n"+envConfig)
	seq := refusedCall(t, agentlog.Entry{Cap: "vault.get", Records: []string{"token"}})
	words := func(v view.View, err error) string {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		switch v := v.(type) {
		case view.Text:
			return v.Body
		case view.Sections:
			var said []string
			for _, w := range v.Warnings {
				said = append(said, w.Message+" — "+w.Hint)
			}
			return strings.Join(said, "\n")
		}
		t.Fatalf("answered a %T", v)
		return ""
	}
	for what, issues := range map[string]func() (view.View, error){
		"a typed grant": func() (view.View, error) {
			return runApprove(context.Background(), req(map[string]any{"target": "vault.get", "agent": "claude"}), callCatalog, vaultHere, noneRefused)
		},
		"the grant of a refused call": func() (view.View, error) {
			return runApprove(context.Background(), req(map[string]any{"from": seq, "agent": "claude"}), callCatalog, vaultHere, noneRefused)
		},
		"a role": func() (view.View, error) {
			return runIssue(context.Background(), issueReq(map[string]any{"role": "dev", "agent": "claude"}, false, true), callCatalog, vaultHere, noneRefused)
		},
		"a role that is tried": func() (view.View, error) {
			return runIssue(context.Background(), issueReq(map[string]any{"role": "dev", "agent": "claude"}, true, false), callCatalog, vaultHere, noneRefused)
		},
	} {
		for now, want := range map[string]string{installedNow: other, "": none, startedWith: ""} {
			if verr := core.Save(nil); verr != nil {
				t.Fatal(verr)
			}
			vaultIs(t, now)
			said := words(issues())
			if n := strings.Count(said, "since this rta started"); want == "" && n != 0 || want != "" && (n != 1 || !strings.Contains(said, want)) {
				t.Errorf("%s, with %.4q installed, says %q; want %q once", what, now, said, want)
			}
		}
	}
	vaultIs(t, installedNow)
	if said := words(runApprove(context.Background(), req(map[string]any{"target": "kv.get", "agent": "claude"}), callCatalog, vaultHere, noneRefused)); strings.Contains(said, "since this rta started") {
		t.Errorf("a grant on another plugin says %q", said)
	}
}

// A server that has the build installed now has nothing to be started again for: it is this rta
// that is behind. One that has neither build is named as ever.
func TestAServerOnTheBuildInstalledNowIsNotTheOneToReconnect(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	vaultIs(t, installedNow)
	for pid, has := range map[int]string{4242: installedNow, 17188: strings.Repeat("c", 64)} {
		if err := session.Start(session.Record{ID: session.NewID(), Agent: "claude", Since: time.Now(), PID: pid,
			Plugins: map[string]string{"vault": has}}); err != nil {
			t.Fatal(err)
		}
	}
	said := IssuedOn(core.Grant{Target: "vault.get", Agent: "claude", Digest: startedWith})
	if len(said) != 2 || said[0].Hint != "reconnect the client: claude (pid 17188, vault)" || !strings.HasPrefix(said[1].Message, "vault was replaced since") {
		t.Errorf("said %+v, want the third build's server and the plugin that was replaced", said)
	}
	for _, e := range said {
		if e.Code == "" || !e.Advisory {
			t.Errorf("%+v is no advisory with a code", e)
		}
	}
}

// The roster judges a grant by the build that is installed, and not by the one this rta happened
// to start with: a screen left open marked the grants issued after an upgrade as replaced, had
// them issued again on it, for the build before, and listed those as good.
func TestTheRosterJudgesAGrantByTheBuildInstalledNow(t *testing.T) {
	envSetup(t)
	now := time.Now()
	good := func(digest string) core.Grant {
		return core.Grant{Target: "vault.get", Agent: "claude", Digest: digest, Scope: digest[:1], Issued: now, Expires: now.Add(time.Hour)}
	}
	if verr := core.Save([]core.Grant{good(startedWith), good(installedNow)}); verr != nil {
		t.Fatal(verr)
	}
	for name, tc := range map[string]struct{ now, replaced, gone string }{
		"as it was":        {startedWith, "vault.get b", ""},
		"replaced":         {installedNow, "vault.get a", ""},
		"nothing that may": {"", "", "vault.get a and vault.get b"},
	} {
		t.Run(name, func(t *testing.T) {
			vaultIs(t, tc.now)
			r, verr := heldRoster(plugin.SurfaceTUI, rosterOpts{}, vaultHere, noneRefused)
			if verr != nil {
				t.Fatal(verr)
			}
			replaced, gone := "", ""
			for _, w := range r.table.Warnings {
				switch w.Code {
				case "grant.artifact.replaced":
					replaced = w.Message
				case "grant.artifact.gone":
					gone = w.Message
				}
			}
			if !strings.Contains(replaced, tc.replaced) || (tc.replaced == "") != (replaced == "") {
				t.Errorf("replaced: %q, want %q", replaced, tc.replaced)
			}
			if (tc.gone == "") != (gone == "") {
				t.Errorf("gone: %q, want %q", gone, tc.gone)
			}
		})
	}
}

// What the roster and a renewal say to do about a grant on the build before is done on the screen
// they are read on, and there it is for that build again.
func TestAScreenThatIsBehindIsStartedAgainBeforeAGrantIsIssuedAgain(t *testing.T) {
	envSetup(t)
	now := time.Now()
	for name, tc := range map[string]struct {
		now, digest string
		behind      bool
	}{
		"behind":                 {installedNow, startedWith, true},
		"on the build installed": {startedWith, strings.Repeat("c", 64), false},
	} {
		t.Run(name, func(t *testing.T) {
			vaultIs(t, tc.now)
			if verr := core.Save([]core.Grant{{Target: "vault.get", Agent: "claude", Digest: tc.digest, Issued: now, Expires: now.Add(time.Hour), TTL: "1h"}}); verr != nil {
				t.Fatal(verr)
			}
			r, verr := heldRoster(plugin.SurfaceTUI, rosterOpts{}, vaultHere, noneRefused)
			if verr != nil {
				t.Fatal(verr)
			}
			if len(r.table.Warnings) != 1 || strings.Contains(r.table.Warnings[0].Hint, "start rta again") != tc.behind {
				t.Errorf("the roster warns %+v, want to start rta again: %v", r.table.Warnings, tc.behind)
			}
			v, err := runRenew(context.Background(), plugin.NewRequest(map[string]any{"target": "vault.get", "ttl": "3h"}, false, true).WithSurface(plugin.SurfaceTUI), vaultHere, noneRefused)
			if err != nil {
				t.Fatal(err)
			}
			if said := v.(view.Text).Body; !strings.Contains(said, "still authorizes nothing") || strings.Contains(said, "start rta again") != tc.behind {
				t.Errorf("a renewal says %q, want to start rta again: %v", said, tc.behind)
			}
		})
	}
}

// Typing a passphrase takes as long as reading a question does, and the plugin can be replaced
// under it as well.
func TestAPluginReplacedUnderThePassphraseIsSaid(t *testing.T) {
	configDir, _ := envSetup(t)
	ownRole(t, configDir, "  dev:\n    grants:\n      - vault.get\n"+envConfig)
	guardOn(t, "correct horse")
	was := unlockPrompted
	t.Cleanup(func() { unlockPrompted = was })
	unlockPrompted = func(plugin.Request) (guard.Signer, *view.Error) {
		vaultIs(t, installedNow)
		return guard.Unlock("correct horse")
	}
	for name, in := range map[string]map[string]any{
		"a role":         {"role": "dev", "agent": "claude"},
		"an environment": {"profile": "staging", "agent": "claude"},
	} {
		vaultIs(t, startedWith)
		v, err := runIssue(context.Background(), issueReq(in, false, true), callCatalog, vaultHere, noneRefused)
		if err != nil {
			t.Fatal(err)
		}
		warned := slices.DeleteFunc(v.(view.Sections).Warnings, func(w view.Error) bool { return w.Code == "grant.note" })
		if len(warned) != 1 || !strings.HasPrefix(warned[0].Message, "vault was replaced since") {
			t.Errorf("%s warns %+v, want of the plugin that was replaced", name, warned)
		}
	}
	// A number given with --yes is not asked about, and stands for what was read when it was given.
	vaultIs(t, startedWith)
	seq := refusedCall(t, agentlog.Entry{Cap: "vault.get", Profile: "staging", Records: []string{"token"}})
	stood := len(standing(t))
	_, err := runApprove(context.Background(), issueReq(map[string]any{"from": seq}, false, true), callCatalog, vaultHere, noneRefused)
	var verr *view.Error
	if !asError(err, &verr) || verr.Code != "grant.from.changed" || len(standing(t)) != stood {
		t.Errorf("answered %v, want grant.from.changed and nothing issued", err)
	}
}

// One that was replaced earlier is said before the passphrase is asked for, which is where the
// person can still leave it.
func TestAPluginReplacedSinceIsSaidBeforeThePassphrase(t *testing.T) {
	configDir, _ := envSetup(t)
	ownRole(t, configDir, "  dev:\n    grants:\n      - vault.get\n"+envConfig)
	guardOn(t, "correct horse")
	was := unlockPrompted
	t.Cleanup(func() { unlockPrompted = was })
	unlockPrompted = func(plugin.Request) (guard.Signer, *view.Error) {
		return guard.Signer{}, view.Errorf("test.left", "nobody typed it")
	}
	for now, want := range map[string]int{installedNow: 1, startedWith: 0} {
		vaultIs(t, now)
		for name, in := range map[string]map[string]any{
			"a role":         {"role": "dev", "agent": "claude"},
			"an environment": {"profile": "staging", "agent": "claude"},
		} {
			said := captureStderr(t, func() {
				if _, err := runIssue(context.Background(), issueReq(in, false, true), callCatalog, vaultHere, noneRefused); err == nil {
					t.Errorf("%s was issued without the passphrase", name)
				}
			})
			if n := strings.Count(said, "note: vault was replaced since this rta started"); n != want {
				t.Errorf("%s, with %.4q installed, says it %d times before the passphrase, want %d:\n%s", name, now, n, want, said)
			}
		}
	}
}

// A grant that stands is none for a server on another build of the plugin: told that the agent has
// only to call again, a person has it refused again.
func TestAGrantThatStandsOnTheBuildBeforeIsNotTheAnswer(t *testing.T) {
	envSetup(t)
	now := time.Now()
	seq := refusedCall(t, agentlog.Entry{Cap: "vault.get", Records: []string{"token"}})
	if verr := core.Save([]core.Grant{{Target: "vault.get", Agent: "claude", Digest: startedWith, Issued: now, Expires: now.Add(time.Hour)}}); verr != nil {
		t.Fatal(verr)
	}
	for now, want := range map[string]string{startedWith: "the agent has only to call again", installedNow: "vault was replaced since this rta started"} {
		vaultIs(t, now)
		_, verr := Missing(plugin.SurfaceTUI, callCatalog, vaultHere, noneRefused, int64(seq), "")
		if verr == nil || verr.Code != "grant.from.standing" || !strings.HasPrefix(verr.Hint, want) {
			t.Errorf("answered %+v, want the hint %q", verr, want)
		}
	}
}

// The bar of a screen holds one line, and an answer of several is said there as "grant.allow
// done": what the receipt notes is a warning on a screen, which opens the answer as a page.
func TestAGrantTypedOnAScreenSaysWhatItsReceiptNotes(t *testing.T) {
	envSetup(t)
	typed := func(target string) view.Text {
		t.Helper()
		if verr := core.Save(nil); verr != nil {
			t.Fatal(verr)
		}
		v, err := runApprove(context.Background(), plugin.NewRequest(map[string]any{"target": target, "agent": "test"}, false, false).WithSurface(plugin.SurfaceTUI),
			callCatalog, vaultHere, noneRefused)
		if err != nil {
			t.Fatal(err)
		}
		return v.(view.Text)
	}
	vaultIs(t, installedNow)
	for target, want := range map[string][]string{
		"kv.rename": nil,
		"kv.get":    {"kv.get reveals the stored value itself"},
		"vault.get": {"vault.get reveals the stored value itself", "vault has 1 profile", "vault was replaced since this rta started"},
	} {
		got := typed(target)
		if strings.Contains(got.Body, "\n") || !strings.HasPrefix(got.Body, "test may call "+target+" for 15m") {
			t.Errorf("%s: the bar is given %q", target, got.Body)
		}
		if len(got.Warnings) != len(want) {
			t.Errorf("%s: it warns %+v, want %q", target, got.Warnings, want)
			continue
		}
		for i, w := range got.Warnings {
			if !strings.HasPrefix(w.Message, want[i]) || w.Code == "" || !w.Advisory {
				t.Errorf("%s: warning %d is %+v, want an advisory %q", target, i, w, want[i])
			}
		}
	}
}

// A server that was open through an upgrade has the build before, and goes on letting calls through
// on the grants for it: said to authorize nothing, one was left standing, or renewed, by somebody
// who took it for dead.
func TestAGrantThatAnOpenServerStillHonoursIsNotSaidToAuthorizeNothing(t *testing.T) {
	now := time.Now()
	for name, tc := range map[string]struct {
		installed string
		server    session.Record
		honoured  bool
	}{
		"replaced, and a server has the build":     {installedNow, session.Record{Agent: "claude", Plugins: map[string]string{"vault": startedWith}}, true},
		"removed, and a server has it still":       {"", session.Record{Agent: "claude", Plugins: map[string]string{"vault": startedWith}}, true},
		"the server is another agent's":            {installedNow, session.Record{Agent: "cursor", Plugins: map[string]string{"vault": startedWith}}, false},
		"the server has the build installed now":   {installedNow, session.Record{Agent: "claude", Plugins: map[string]string{"vault": installedNow}}, false},
		"the server says nothing of its plugins":   {installedNow, session.Record{Agent: "claude"}, false},
		"the server offers another plugin's build": {installedNow, session.Record{Agent: "claude", Plugins: map[string]string{"db": startedWith}}, false},
	} {
		t.Run(name, func(t *testing.T) {
			envSetup(t)
			vaultIs(t, tc.installed)
			tc.server.ID, tc.server.Since, tc.server.PID = session.NewID(), now, 4242
			if err := session.Start(tc.server); err != nil {
				t.Fatal(err)
			}
			if verr := core.Save([]core.Grant{{Target: "vault.get", Agent: "claude", Digest: startedWith, Issued: now, Expires: now.Add(time.Hour), TTL: "1h"}}); verr != nil {
				t.Fatal(verr)
			}
			r, verr := heldRoster(plugin.SurfaceCLI, rosterOpts{}, vaultHere, noneRefused)
			if verr != nil {
				t.Fatal(verr)
			}
			var said, hint string
			for _, w := range r.table.Warnings {
				if strings.HasPrefix(w.Code, "grant.artifact.") {
					said, hint = said+w.Code+" "+w.Message, hint+w.Hint
				}
			}
			if tc.honoured != strings.HasPrefix(said, "grant.artifact.open 1 grant is bound to a plugin build that no longer answers here, and still lets calls through "+
				"in a server that started with it: vault.get") || tc.honoured == strings.Contains(said, "nothing") {
				t.Errorf("the roster says %q, want it honoured: %v", said, tc.honoured)
			}
			if tc.honoured && (!strings.Contains(hint, "claude (pid 4242, vault)") || !strings.Contains(hint, "rta grant revoke")) {
				t.Errorf("the hint is %q, want the server and how to take the grant back", hint)
			}
			v, err := runRenew(context.Background(), req(map[string]any{"target": "vault.get", "ttl": "3h"}), vaultHere, noneRefused)
			if err != nil {
				t.Fatal(err)
			}
			body := v.(view.Text).Body
			if tc.honoured != strings.Contains(body, "note: 1 of these is bound to a plugin build that no longer answers here (vault.get), so the time was added "+
				"where a server that started with it is open, and nowhere else: claude (pid 4242, vault)") || tc.honoured == strings.Contains(body, "authorizes nothing") {
				t.Errorf("a renewal says %q, want it honoured: %v", body, tc.honoured)
			}
		})
	}
}
