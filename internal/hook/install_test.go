package hook

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/aicli"
)

// machine is a home of its own with the named CLIs on its PATH and none of
// their home variables set.
func machine(t *testing.T, onPath ...string) Env {
	t.Helper()
	return Env{
		Home:   t.TempDir(),
		Getenv: func(string) string { return "" },
		LookPath: func(name string) (string, error) {
			if slices.Contains(onPath, name) {
				return "/usr/local/bin/" + name, nil
			}
			return "", exec.ErrNotFound
		},
	}
}

func params(t *testing.T) Params {
	t.Helper()
	return Params{Binary: "/opt/rta/bin/rta", DataDir: filepath.Join(t.TempDir(), "rta data"), PromptTitles: true}
}

func entry(t *testing.T, name string) CLI {
	t.Helper()
	c, ok := Find(name)
	if !ok || c.Install == nil {
		t.Fatalf("no installable entry %q", name)
	}
	return c
}

func emptyRecord() Record { return Record{Files: map[string]string{}} }

// filesUnder is every regular file under dir, relative to it.
func filesUnder(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			rel, _ := filepath.Rel(dir, path)
			out = append(out, rel)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(out)
	return out
}

func digestOf(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func read(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// claudeHooks is the hooks file rta writes for Claude Code, decoded.
type claudeHooks struct {
	Description string `json:"description"`
	Hooks       map[string][]struct {
		Matcher string `json:"matcher"`
		Hooks   []struct {
			Type    string `json:"type"`
			Command string `json:"command"`
			Async   bool   `json:"async"`
			Timeout int    `json:"timeout"`
		} `json:"hooks"`
	} `json:"hooks"`
}

type copilotHooks struct {
	Version int `json:"version"`
	Hooks   map[string][]struct {
		Type       string `json:"type"`
		Bash       string `json:"bash"`
		TimeoutSec int    `json:"timeoutSec"`
	} `json:"hooks"`
}

func TestInstallWritesOnlyWhatRtaOwns(t *testing.T) {
	env := machine(t, "claude", "copilot")
	p := params(t)
	rec := emptyRecord()

	claude := entry(t, "claude")
	written, kept, err := Apply(claude, env, p, &rec)
	if err != nil || len(kept) != 0 {
		t.Fatalf("Apply(claude) = %v, kept %v", err, kept)
	}
	plugin := filepath.Join(env.Home, ".claude", "skills", "rta-hooks")
	want := []string{filepath.Join(plugin, ".claude-plugin", "plugin.json"), filepath.Join(plugin, "hooks", "hooks.json")}
	if !slices.Equal(written, want) {
		t.Fatalf("written = %v, want %v", written, want)
	}

	copilot := entry(t, "copilot")
	written, kept, err = Apply(copilot, env, p, &rec)
	if err != nil || len(kept) != 0 {
		t.Fatalf("Apply(copilot) = %v, kept %v", err, kept)
	}
	dropIn := filepath.Join(env.Home, ".copilot", "hooks", "rta.json")
	if !slices.Equal(written, []string{dropIn}) {
		t.Fatalf("written = %v, want %v", written, []string{dropIn})
	}

	// Nothing else anywhere in the home, settings files least of all.
	got := filesUnder(t, env.Home)
	wantRel := []string{
		filepath.Join(".claude", "skills", "rta-hooks", ".claude-plugin", "plugin.json"),
		filepath.Join(".claude", "skills", "rta-hooks", "hooks", "hooks.json"),
		filepath.Join(".copilot", "hooks", "rta.json"),
	}
	if !slices.Equal(got, wantRel) {
		t.Fatalf("files in the home = %v, want %v", got, wantRel)
	}

	for _, path := range append(want, dropIn) {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm()&0o022 != 0 {
			t.Errorf("%s is %v: a file whose commands a CLI runs must be writable by its owner alone", path, info.Mode())
		}
		if rec.Files[path] != digestOf(read(t, path)) {
			t.Errorf("record of %s = %q, want the digest of what was written", path, rec.Files[path])
		}
	}

	var manifest struct {
		Name, Version, Description string
	}
	if err := json.Unmarshal(read(t, want[0]), &manifest); err != nil {
		t.Fatalf("plugin.json does not parse: %v", err)
	}
	if manifest.Name != "rta-hooks" || manifest.Version == "" ||
		!strings.Contains(manifest.Description, "rta hook uninstall claude") {
		t.Errorf("plugin.json = %+v: want rta-hooks, a version, and how to remove it", manifest)
	}

	var hooks claudeHooks
	if err := json.Unmarshal(read(t, want[1]), &hooks); err != nil {
		t.Fatalf("hooks.json does not parse: %v", err)
	}
	if len(hooks.Hooks) != len(claude.Events) {
		t.Errorf("hooks.json has %d events, want the %d the entry maps", len(hooks.Hooks), len(claude.Events))
	}
	for _, e := range claude.Events {
		event := e.Name
		groups := hooks.Hooks[event]
		if len(groups) != 1 || len(groups[0].Hooks) != 1 {
			t.Errorf("%s: %+v, want one group of one hook", event, groups)
			continue
		}
		h := groups[0].Hooks[0]
		wantCmd := "/opt/rta/bin/rta hook claude " + event + " --data '" + p.DataDir + "'"
		if h.Type != "command" || h.Command != wantCmd || groups[0].Matcher != "" {
			t.Errorf("%s: %+v, want the command %q for every source and tool", event, h, wantCmd)
		}
		// The session's end in the foreground, so that it is recorded before
		// Claude Code exits, in the time Claude Code gives it: a timeout of the
		// plugin's own cannot raise that, and one written there says a time the
		// hook does not get. Everything else in the background.
		if event == "SessionEnd" {
			if h.Async || h.Timeout != 0 {
				t.Errorf("SessionEnd: async %v, timeout %d, want foreground in Claude Code's own time", h.Async, h.Timeout)
			}
		} else if !h.Async || h.Timeout != 10 {
			t.Errorf("%s: async %v, timeout %d, want background with 10 seconds", event, h.Async, h.Timeout)
		}
	}

	var drop copilotHooks
	if err := json.Unmarshal(read(t, dropIn), &drop); err != nil {
		t.Fatalf("rta.json does not parse: %v", err)
	}
	if drop.Version != 1 || len(drop.Hooks) != len(copilot.Events) {
		t.Errorf("rta.json: version %d with %d events, want version 1 with %d", drop.Version, len(drop.Hooks), len(copilot.Events))
	}
	for _, e := range copilot.Events {
		event := e.Name
		hs := drop.Hooks[event]
		wantCmd := "/opt/rta/bin/rta hook copilot " + event + " --data '" + p.DataDir + "'"
		if len(hs) != 1 || hs[0].Type != "command" || hs[0].Bash != wantCmd || hs[0].TimeoutSec != 5 {
			t.Errorf("%s: %+v, want one command %q with 5 seconds", event, hs, wantCmd)
		}
	}
}

// The plan's never line is why a person lets a hook run on every call they
// make, so it has to be true of every hook the file holds: it said every one
// ran in the background over a file whose session's end Claude Code waits
// for.
func TestTheClaudePlanSaysWhichHookIsWaitedFor(t *testing.T) {
	claude := entry(t, "claude")
	files, err := claude.Render(claude, params(t))
	if err != nil {
		t.Fatal(err)
	}
	var hooks claudeHooks
	if err := json.Unmarshal(files[len(files)-1].Content, &hooks); err != nil {
		t.Fatal(err)
	}
	var waited []string
	for event, groups := range hooks.Hooks {
		for _, g := range groups {
			for _, h := range g.Hooks {
				if !h.Async {
					waited = append(waited, event)
				}
			}
		}
	}
	if len(waited) > 0 && strings.Contains(claude.Install.Never, "every hook runs in the background") {
		t.Errorf("the plan says %q, and Claude Code waits for %v", claude.Install.Never, waited)
	}
}

func TestInstallWithoutPromptTitlesSaysSoInEveryCommand(t *testing.T) {
	env := machine(t, "claude")
	p := params(t)
	p.PromptTitles = false
	rec := emptyRecord()
	if _, _, err := Apply(entry(t, "claude"), env, p, &rec); err != nil {
		t.Fatal(err)
	}
	var hooks claudeHooks
	if err := json.Unmarshal(read(t, filepath.Join(env.Home, ".claude", "skills", "rta-hooks", "hooks", "hooks.json")), &hooks); err != nil {
		t.Fatal(err)
	}
	for event, groups := range hooks.Hooks {
		if cmd := groups[0].Hooks[0].Command; !strings.HasSuffix(cmd, " --no-prompt-titles") {
			t.Errorf("%s: %q, want --no-prompt-titles", event, cmd)
		}
	}
}

func TestInstallTwiceIsAlreadyInstalled(t *testing.T) {
	env := machine(t, "claude")
	p := params(t)
	rec := emptyRecord()
	c := entry(t, "claude")
	if _, _, err := Apply(c, env, p, &rec); err != nil {
		t.Fatal(err)
	}
	files, states, err := Check(c, env, p, rec)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 {
		t.Fatalf("Check gave %d files, want 2", len(files))
	}
	for i, s := range states {
		if s != StateInstalled {
			t.Errorf("%s: %s, want installed", files[i].Path, s)
		}
	}
	written, kept, err := Apply(c, env, p, &rec)
	if err != nil || len(written) != 0 || len(kept) != 0 {
		t.Errorf("a second Apply wrote %v and kept %v (%v), want nothing to do", written, kept, err)
	}
}

func TestInstallRewritesItsOwnOutdatedFile(t *testing.T) {
	env := machine(t, "claude")
	p := params(t)
	rec := emptyRecord()
	c := entry(t, "claude")
	if _, _, err := Apply(c, env, p, &rec); err != nil {
		t.Fatal(err)
	}
	moved := p
	moved.Binary = "/usr/local/bin/rta"
	files, states, err := Check(c, env, moved, rec)
	if err != nil {
		t.Fatal(err)
	}
	byPath := map[string]FileState{}
	for i, f := range files {
		byPath[filepath.ToSlash(f.Path)] = states[i]
	}
	if byPath["skills/rta-hooks/hooks/hooks.json"] != StateOutdated ||
		byPath["skills/rta-hooks/.claude-plugin/plugin.json"] != StateInstalled {
		t.Fatalf("states = %v: want the hooks outdated and the manifest, which names no binary, installed", byPath)
	}
	written, kept, err := Apply(c, env, moved, &rec)
	hooksPath := filepath.Join(env.Home, ".claude", "skills", "rta-hooks", "hooks", "hooks.json")
	if err != nil || len(kept) != 0 || !slices.Equal(written, []string{hooksPath}) {
		t.Fatalf("Apply = %v written, %v kept (%v), want the hooks file rewritten", written, kept, err)
	}
	body := read(t, hooksPath)
	if !strings.Contains(string(body), "/usr/local/bin/rta hook claude") || strings.Contains(string(body), "/opt/rta") {
		t.Errorf("hooks.json still runs the old binary:\n%s", body)
	}
	if rec.Files[hooksPath] != digestOf(body) {
		t.Error("the record still holds the old file's digest")
	}
}

func TestInstallLeavesAChangedFileAlone(t *testing.T) {
	env := machine(t, "claude")
	p := params(t)
	rec := emptyRecord()
	c := entry(t, "claude")
	if _, _, err := Apply(c, env, p, &rec); err != nil {
		t.Fatal(err)
	}
	hooksPath := filepath.Join(env.Home, ".claude", "skills", "rta-hooks", "hooks", "hooks.json")
	edited := append(read(t, hooksPath), []byte("\n")...)
	if err := os.WriteFile(hooksPath, edited, 0o644); err != nil {
		t.Fatal(err)
	}
	moved := p
	moved.Binary = "/usr/local/bin/rta"
	_, states, err := Check(c, env, moved, rec)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(states, StateChanged) {
		t.Fatalf("states = %v, want the edited file changed", states)
	}
	written, kept, err := Apply(c, env, moved, &rec)
	if err != nil || !slices.Equal(kept, []string{hooksPath}) || slices.Contains(written, hooksPath) {
		t.Fatalf("Apply = %v written, %v kept (%v), want the edited file kept and named", written, kept, err)
	}
	if got := read(t, hooksPath); string(got) != string(edited) {
		t.Error("the edited file was overwritten")
	}

	// A file that was there before rta ever wrote one is not rta's either.
	other := machine(t, "claude")
	theirs := filepath.Join(other.Home, ".claude", "skills", "rta-hooks", "hooks", "hooks.json")
	if err := os.MkdirAll(filepath.Dir(theirs), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(theirs, []byte(`{"hooks":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	fresh := emptyRecord()
	_, kept, err = Apply(c, other, p, &fresh)
	if err != nil || !slices.Equal(kept, []string{theirs}) {
		t.Fatalf("kept = %v (%v), want the file nobody recorded kept", kept, err)
	}
	if got := read(t, theirs); string(got) != `{"hooks":{}}` {
		t.Error("a file rta did not write was overwritten")
	}
}

func TestInstallNeverWritesThroughALink(t *testing.T) {
	env := machine(t, "copilot")
	target := filepath.Join(t.TempDir(), "elsewhere.json")
	if err := os.WriteFile(target, []byte("theirs"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(env.Home, ".copilot", "hooks", "rta.json")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	rec := emptyRecord()
	// Even recorded as rta's: a link is not a file rta wrote.
	rec.Files[link] = digestOf([]byte("theirs"))
	_, kept, err := Apply(entry(t, "copilot"), env, params(t), &rec)
	if err != nil || !slices.Equal(kept, []string{link}) {
		t.Fatalf("kept = %v (%v), want the link kept", kept, err)
	}
	if got := read(t, target); string(got) != "theirs" {
		t.Error("the link's target was overwritten")
	}
}

func TestUninstallRemovesExactlyWhatRtaWrote(t *testing.T) {
	env := machine(t, "claude", "copilot")
	p := params(t)
	rec := emptyRecord()
	claude, copilot := entry(t, "claude"), entry(t, "copilot")
	// The CLI's own directory was there before rta; its skills directory was not.
	if err := os.MkdirAll(filepath.Join(env.Home, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, c := range []CLI{claude, copilot} {
		if _, _, err := Apply(c, env, p, &rec); err != nil {
			t.Fatal(err)
		}
	}
	plugin := filepath.Join(env.Home, ".claude", "skills", "rta-hooks")
	notes := filepath.Join(plugin, "NOTES.md")
	if err := os.WriteFile(notes, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}

	removed, kept, err := Remove(claude, env, &rec)
	if err != nil || len(kept) != 0 || len(removed) != 2 {
		t.Fatalf("Remove(claude) = %v removed, %v kept (%v), want rta's two files", removed, kept, err)
	}
	if got := filesUnder(t, filepath.Join(env.Home, ".claude")); !slices.Equal(got, []string{filepath.Join("skills", "rta-hooks", "NOTES.md")}) {
		t.Errorf("left under .claude: %v, want the person's file alone", got)
	}
	for _, dir := range []string{filepath.Join(plugin, ".claude-plugin"), filepath.Join(plugin, "hooks")} {
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Errorf("%s is still there (%v), want it removed once empty", dir, err)
		}
	}
	// Copilot's file is another CLI's: untouched.
	if _, err := os.Stat(filepath.Join(env.Home, ".copilot", "hooks", "rta.json")); err != nil {
		t.Errorf("uninstalling Claude Code touched Copilot CLI's hook: %v", err)
	}

	// With the person's file gone, a second uninstall takes the directories rta
	// made, and not the one that was there before it.
	if err := os.Remove(notes); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Remove(claude, env, &rec); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(env.Home, ".claude", "skills")); !os.IsNotExist(err) {
		t.Errorf("the skills directory rta made is still there (%v)", err)
	}
	if _, err := os.Stat(filepath.Join(env.Home, ".claude")); err != nil {
		t.Errorf("the CLI's own directory was removed: %v", err)
	}

	// An edited file stays, and is named.
	dropIn := filepath.Join(env.Home, ".copilot", "hooks", "rta.json")
	if err := os.WriteFile(dropIn, []byte(`{"version":1,"hooks":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	removed, kept, err = Remove(copilot, env, &rec)
	if err != nil || len(removed) != 0 || !slices.Equal(kept, []string{dropIn}) {
		t.Fatalf("Remove(copilot) = %v removed, %v kept (%v), want the edited file kept", removed, kept, err)
	}
	if _, err := os.Stat(dropIn); err != nil {
		t.Errorf("the edited file was removed: %v", err)
	}
	for path := range rec.Files {
		if strings.HasPrefix(path, filepath.Join(env.Home, ".claude")) {
			t.Errorf("the record still holds %s after it was removed", path)
		}
	}
}

// Removable is what an uninstall would do, read and nothing else: the files
// still rta's, the ones edited since, and the record and the disk as they
// were.
func TestRemovableChangesNothing(t *testing.T) {
	env := machine(t, "claude")
	p := params(t)
	rec := emptyRecord()
	claude := entry(t, "claude")
	if _, _, err := Apply(claude, env, p, &rec); err != nil {
		t.Fatal(err)
	}
	hooksFile := filepath.Join(env.Home, ".claude", "skills", "rta-hooks", "hooks", "hooks.json")
	if err := os.WriteFile(hooksFile, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := filesUnder(t, env.Home)
	recorded := len(rec.Files)

	remove, kept, err := Removable(claude, env, rec)
	if err != nil || len(remove) != 1 || !slices.Equal(kept, []string{hooksFile}) {
		t.Fatalf("Removable = %v, %v kept (%v), want the manifest and the edited hooks file kept", remove, kept, err)
	}
	if got := filesUnder(t, env.Home); !slices.Equal(got, before) {
		t.Errorf("files after Removable: %v, want %v", got, before)
	}
	if len(rec.Files) != recorded {
		t.Errorf("the record holds %d files after Removable, want %d", len(rec.Files), recorded)
	}
}

func TestRecordSurvivesARoundTrip(t *testing.T) {
	dir := t.TempDir()
	rec, err := LoadRecord(dir)
	if err != nil || len(rec.Files) != 0 {
		t.Fatalf("LoadRecord of nothing = %+v, %v, want an empty record", rec, err)
	}
	rec.Files["/h/.claude/skills/rta-hooks/hooks/hooks.json"] = "abc"
	rec.Dirs = []string{"/h/.claude/skills"}
	if err := rec.Save(dir); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, "hook-files.json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("hook-files.json: %v, %v, want 0600", info, err)
	}
	back, err := LoadRecord(dir)
	if err != nil || back.Files["/h/.claude/skills/rta-hooks/hooks/hooks.json"] != "abc" ||
		!slices.Equal(back.Dirs, rec.Dirs) {
		t.Fatalf("LoadRecord = %+v, %v, want what was saved", back, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "hook-files.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadRecord(dir); err == nil {
		t.Error("a record that does not read loaded as empty: every file rta wrote would read as edited")
	}
}

func TestParamsAHookCommandCannotCarryAreRefused(t *testing.T) {
	env := machine(t, "claude")
	for name, p := range map[string]Params{
		"relative binary":     {Binary: "rta", DataDir: "/d"},
		"relative data":       {Binary: "/b/rta", DataDir: "d"},
		"control in a path":   {Binary: "/b/rta", DataDir: "/d\nx"},
		"not UTF-8 in a path": {Binary: "/b/\xffrta", DataDir: "/d"},
		"no binary":           {DataDir: "/d"},
		"no data directory":   {Binary: "/b/rta"},
	} {
		rec := emptyRecord()
		if _, _, err := Apply(entry(t, "claude"), env, p, &rec); err == nil {
			t.Errorf("%s: installed, want a refusal", name)
		}
	}
	if got := filesUnder(t, env.Home); len(got) != 0 {
		t.Errorf("a refused install wrote %v", got)
	}
}

// An entry that says rta installs its hooks, with no code in table.go to write
// them, is a CLI half added: what reads the files says which half is missing,
// where it was a panic that named neither the CLI nor the table.
func TestAnEntryWithNoCodeToWriteItsHooksSaysSo(t *testing.T) {
	c := withCode(&aicli.Client{Name: "pulsar", Label: "Pulsar", HomeDir: ".pulsar",
		Hooks: &aicli.Hooks{Install: &aicli.Install{Kind: "hooks file"}}})
	env, p, rec := machine(t), params(t), emptyRecord()
	_, _, checked := Check(c, env, p, rec)
	_, _, applied := Apply(c, env, p, &rec)
	for doing, err := range map[string]error{"a check": checked, "an install": applied} {
		if err == nil || !strings.Contains(err.Error(), "Pulsar") || !strings.Contains(err.Error(), "internal/hook/table.go") {
			t.Errorf("%s says %v, want the CLI and the table its code goes into", doing, err)
		}
	}
	if there, dir := Present(c, env), RecordsTo(c, env); len(there) != 0 || dir != "" {
		t.Errorf("its files are %v and record to %q, with no code that says where they are", there, dir)
	}
}

func TestHomeInAndFound(t *testing.T) {
	env := machine(t)
	c := entry(t, "claude")
	if got := c.HomeIn(env); got != filepath.Join(env.Home, ".claude") {
		t.Errorf("HomeIn = %q, want ~/.claude", got)
	}
	if c.Found(env) {
		t.Error("found with no claude on PATH and no ~/.claude")
	}
	if err := os.MkdirAll(filepath.Join(env.Home, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !c.Found(env) {
		t.Error("not found with a ~/.claude")
	}
	if !c.Found(machine(t, "claude")) {
		t.Error("not found with claude on PATH")
	}
	elsewhere := t.TempDir()
	env.Getenv = func(name string) string {
		if name == "CLAUDE_CONFIG_DIR" {
			return elsewhere
		}
		return ""
	}
	if got := c.HomeIn(env); got != elsewhere {
		t.Errorf("HomeIn with CLAUDE_CONFIG_DIR = %q, want %q", got, elsewhere)
	}
}

// ~/.gemini is Gemini CLI's as much as Antigravity's: Antigravity is found by
// its command, or by a directory only its CLI, app or IDE keeps there.
func TestAntigravityIsFoundByItsAppDirectories(t *testing.T) {
	c := mustFind(t, "antigravity")
	env := machine(t)
	if err := os.MkdirAll(filepath.Join(env.Home, ".gemini", "config"), 0o755); err != nil {
		t.Fatal(err)
	}
	if c.Found(env) {
		t.Error("found with only a ~/.gemini, which Gemini CLI keeps too")
	}
	for _, sign := range []string{"antigravity-cli", "antigravity", "antigravity-ide"} {
		env := machine(t)
		if err := os.MkdirAll(filepath.Join(env.Home, ".gemini", sign), 0o755); err != nil {
			t.Fatal(err)
		}
		if !c.Found(env) {
			t.Errorf("not found with a ~/.gemini/%s", sign)
		}
	}
	if !c.Found(machine(t, "agy")) {
		t.Error("not found with agy on PATH")
	}
}

func TestRecordsToReadsTheDataDirectoryTheHooksName(t *testing.T) {
	env := machine(t, "claude", "copilot")
	p := params(t)
	p.DataDir = filepath.Join(t.TempDir(), "it's here")
	rec := emptyRecord()
	for _, name := range []string{"claude", "copilot"} {
		c := entry(t, name)
		if got := RecordsTo(c, env); got != "" {
			t.Errorf("%s before install: %q, want none", name, got)
		}
		if _, _, err := Apply(c, env, p, &rec); err != nil {
			t.Fatal(err)
		}
		if got := RecordsTo(c, env); got != p.DataDir {
			t.Errorf("%s: RecordsTo = %q, want %q", name, got, p.DataDir)
		}
	}
}
