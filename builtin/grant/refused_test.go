package grant

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	core "github.com/this-is-tobi/rta/internal/grant"
	operatorid "github.com/this-is-tobi/rta/internal/operator"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// dbRefused is db.wipe and db.compact as this rta refuses them: beside the ones
// envCatalog holds, declared by the same plugin, with a setting of its own.
func dbRefused(namespace string) []registry.Refused {
	if namespace != "db" {
		return nil
	}
	why := []string{`the restriction "two_person"`}
	return []registry.Refused{
		{Capability: plugin.Capability{ID: "db.compact", Summary: "compact"}, Unknown: why},
		{Capability: plugin.Capability{ID: "db.wipe", Summary: "wipe", Safety: plugin.Destructive,
			Inputs: []plugin.Field{{Name: "window", Type: plugin.Int, Config: "window"}}}, Unknown: why},
	}
}

// A grant on a capability this rta refuses is refused as every call of it is, by
// name and with the way out, whoever asks for it. It is not a name nobody has
// heard of, and another capability's name is no correction of it.
func TestAGrantOnARefusedCapabilitySaysWhyItIsRefused(t *testing.T) {
	envSetup(t)
	spec := operatorid.IssueSpec{Target: "db.wipe", Agent: "test", TTL: "1h"}
	_, typed := runApprove(context.Background(), issueReq(map[string]any{
		"target": "db.wipe", "agent": "test", "ttl": "1h"}, false, false), envCatalog, builtIn, dbRefused)
	_, drafted := PrepareRemote("test", envCatalog, builtIn, dbRefused)(spec, "alice")
	_, _, answered := buildAnswered(plugin.SurfaceCLI, envCatalog, builtIn, dbRefused, spec, core.FromTerminal, "")
	for who, err := range map[string]error{"typed": typed, "an operator's draft": drafted, "an answer": answered} {
		var verr *view.Error
		if !asError(err, &verr) || verr.Code != registry.CodeRefused {
			t.Errorf("%s: %v, want the refusal every call of it is answered with", who, err)
			continue
		}
		if !strings.Contains(verr.Message, "db.wipe is refused") || !strings.Contains(verr.Hint, "upgrade rta") ||
			strings.Contains(verr.Hint, "did you mean") || verr.Input != "target" {
			t.Errorf("%s: %+v", who, *verr)
		}
	}
	// The plugin is there, and a grant on it covers what this rta runs of it.
	if _, err := runApprove(context.Background(), issueReq(map[string]any{
		"target": "db", "agent": "test", "ttl": "1h", "dry-run": true}, false, false),
		envCatalog, builtIn, dbRefused); err != nil {
		t.Errorf("a grant on the plugin beside it: %v", err)
	}
	// Nor is the plugin called one that needs no grant without a word of the part
	// that may.
	reads := func() []plugin.Capability { return envCatalog()[5:6] }
	_, err := runApprove(context.Background(), issueReq(map[string]any{
		"target": "db", "agent": "test", "ttl": "1h"}, false, false), reads, builtIn, dbRefused)
	var needless *view.Error
	if !asError(err, &needless) || needless.Code != "grant.needless" ||
		!strings.Contains(needless.Hint, "this rta refuses 2 capabilities of db") {
		t.Errorf("of a plugin whose readable part is a read: %+v", needless)
	}
	// A slip of a name is answered as it was.
	if _, err := runApprove(context.Background(), issueReq(map[string]any{
		"target": "db.wip", "agent": "test", "ttl": "1h"}, false, false), envCatalog, builtIn, dbRefused); err == nil ||
		!strings.Contains(err.Error(), "does not name a registered") {
		t.Errorf("a name nothing has: %v", err)
	}
}

// The note under a grant asks what the gate asks, so a profile stating a setting
// only a refused capability reads is as usable there as it is on a call.
func TestAProfileForThePartRefusedIsNotCalledUnusable(t *testing.T) {
	configDir, _ := envSetup(t)
	writeFile(t, filepath.Join(configDir, "config.yaml"),
		"profiles:\n  staging:\n    plugins:\n      db:\n        set: {dsn: main, window: 5}\n")
	v, err := runApprove(context.Background(), issueReq(map[string]any{
		"target": "db.query", "profile": "staging", "agent": "test", "ttl": "1h"}, false, false),
		envCatalog, builtIn, dbRefused)
	if err != nil {
		t.Fatal(err)
	}
	if body := v.(view.Text).Body; strings.Contains(body, "cannot be used") {
		t.Errorf("the receipt says %q", body)
	}
}

// A grant left on the build an upgrade replaced is issued again, and not one on what
// this rta refuses of the new build: `grant allow` answers that with the refusal. The
// roster and a renewal say which of the two each grant is.
func TestAGrantOnWhatTheNewBuildHasRefusedIsNotSaidToBeIssuedAgain(t *testing.T) {
	setup(t)
	now := time.Now()
	for _, target := range []string{"hello.show", "hello.wipe"} {
		if verr := core.Issue(core.Grant{Target: target, Agent: "test", Digest: helloBuild,
			Issued: now, Expires: now.Add(time.Hour)}, true); verr != nil {
			t.Fatal(verr)
		}
	}
	refused := func(namespace string) []registry.Refused {
		if namespace != "hello" {
			return nil
		}
		return []registry.Refused{{Capability: plugin.Capability{ID: "hello.wipe"}, Unknown: []string{`the restriction "two_person"`}}}
	}

	v, err := runList(context.Background(), req(nil), catalog, answering(helloRebuilt), refused)
	if err != nil {
		t.Fatal(err)
	}
	var again, waits view.Error
	for _, w := range view.WarningsOf(v) {
		switch w.Code {
		case "grant.artifact.replaced":
			again = w
		case "grant.artifact.refused":
			waits = w
		}
	}
	if !strings.Contains(again.Message, "1 grant was issued on a plugin that has been replaced") ||
		!strings.Contains(again.Message, "hello.show") || strings.Contains(again.Message, "hello.wipe") {
		t.Errorf("the roster says of what is issued again: %+v", again)
	}
	if !strings.Contains(waits.Message, "hello.wipe") || strings.Contains(waits.Message, "hello.show") || !waits.Advisory ||
		!strings.Contains(waits.Hint, "upgrade rta") || strings.Contains(waits.Hint, "`rta grant allow`") {
		t.Errorf("the roster says of what waits: %+v", waits)
	}

	v, err = runRenew(context.Background(), req(nil), answering(helloRebuilt), refused)
	if err != nil {
		t.Fatal(err)
	}
	var notes []string
	for _, line := range strings.Split(v.(view.Text).Body, "\n") {
		if strings.HasPrefix(line, "note: ") {
			notes = append(notes, line)
		}
	}
	if len(notes) != 2 || !strings.Contains(notes[0], "(hello.show)") || !strings.Contains(notes[0], "`rta grant allow` issues it again") ||
		!strings.Contains(notes[1], "(hello.wipe)") || !strings.Contains(notes[1], "upgrade rta") || strings.Contains(notes[1], "grant allow") {
		t.Errorf("the renewal says %q", notes)
	}
}
