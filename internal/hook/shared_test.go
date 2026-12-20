package hook

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// sharedCLIs are the CLIs that read their hooks from one file a person keeps
// their own in, by the command each is found by.
var sharedCLIs = map[string]string{"codex": "codex", "antigravity": "agy"}

func sharedFile(env Env, name string) string {
	switch name {
	case "codex":
		return filepath.Join(env.Home, ".codex", "hooks.json")
	case "antigravity":
		return filepath.Join(env.Home, ".gemini", "config", "hooks.json")
	}
	return ""
}

// theirs is a hooks file of the person's own: hooks of theirs, none of rta's.
var theirs = map[string]string{
	"codex": `{"hooks": {
  "PreToolUse": [{"matcher": "Bash", "hooks": [{"type": "command", "command": "python3 ~/.codex/hooks/policy.py"}]}],
  "Stop": [{"hooks": [{"type": "command", "command": "python3 ~/.codex/hooks/stop.py", "timeout": 30}]}]
}}`,
	"antigravity": `{
  "my-linter-hook": {"PostToolUse": [{"matcher": "run_command", "hooks": [{"type": "command", "command": "./scripts/lint.sh", "timeout": 10}]}]},
  "reminder": {"PreInvocation": [{"type": "command", "command": "./scripts/reminder.sh"}]}
}`,
}

// mergeByHand is what a person does with the entries rta prints, as the
// CLI's Shared.Merge tells them: Codex's groups added to the same events in
// theirs, Antigravity's "rta" hook added beside their own.
func mergeByHand(t *testing.T, c CLI, p Params, into string) []byte {
	t.Helper()
	files, err := c.Install.Render(c, p)
	if err != nil {
		t.Fatal(err)
	}
	var ours, doc map[string]any
	if err := json.Unmarshal(files[0].Content, &ours); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(into), &doc); err != nil {
		t.Fatal(err)
	}
	switch c.Name {
	case "codex":
		hooks := doc["hooks"].(map[string]any)
		for event, groups := range ours["hooks"].(map[string]any) {
			mine, _ := hooks[event].([]any)
			hooks[event] = append(mine, groups.([]any)...)
		}
	case "antigravity":
		doc["rta"] = ours["rta"]
	default:
		t.Fatalf("%s keeps no hooks file of the person's", c.Name)
	}
	b, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func writeFile(t *testing.T, path string, b []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func statesOf(t *testing.T, c CLI, env Env, p Params, rec Record) []FileState {
	t.Helper()
	_, states, err := Inspect(c, env, p, rec)
	if err != nil {
		t.Fatal(err)
	}
	return states
}

type codexHandler struct {
	Type    string `json:"type"`
	Command string `json:"command"`
	Async   bool   `json:"async"`
	Timeout int    `json:"timeout"`
}

type codexHooks struct {
	Description string `json:"description"`
	Hooks       map[string][]struct {
		Matcher *string        `json:"matcher"`
		Hooks   []codexHandler `json:"hooks"`
	} `json:"hooks"`
}

type agyHandler struct {
	Type    string `json:"type"`
	Command string `json:"command"`
	Timeout int    `json:"timeout"`
}

// With no hooks file of theirs, rta writes one, and it is rta's: recorded,
// rewritten when rta's hooks change, and removed by an uninstall while it is
// unedited.
func TestASharedFileIsCreatedWhenAbsent(t *testing.T) {
	for name, bin := range sharedCLIs {
		t.Run(name, func(t *testing.T) {
			env, p, rec := machine(t, bin), params(t), emptyRecord()
			c := entry(t, name)
			path := sharedFile(env, name)
			written, kept, err := Apply(c, env, p, &rec)
			if err != nil || len(kept) != 0 || !slices.Equal(written, []string{path}) {
				t.Fatalf("Apply = %v written, %v kept (%v), want %s", written, kept, err, path)
			}
			rel, _ := filepath.Rel(env.Home, path)
			if got := filesUnder(t, env.Home); !slices.Equal(got, []string{rel}) {
				t.Errorf("files in the home = %v, want %s alone", got, rel)
			}
			body := read(t, path)
			if rec.Files[path] != digestOf(body) {
				t.Errorf("the record holds %q for %s, want the digest of what was written", rec.Files[path], path)
			}
			if info, err := os.Stat(path); err != nil || info.Mode().Perm()&0o022 != 0 {
				t.Errorf("%s: %v (%v), want writable by its owner alone", path, info, err)
			}
			if got := statesOf(t, c, env, p, rec); !slices.Equal(got, []FileState{StateInstalled}) {
				t.Errorf("states after the install = %v, want installed", got)
			}
			removed, kept, err := Remove(c, env, &rec)
			if err != nil || len(kept) != 0 || !slices.Equal(removed, []string{path}) {
				t.Errorf("Remove = %v removed, %v kept (%v), want the file rta wrote removed", removed, kept, err)
			}
		})
	}
}

func TestTheCodexHooksFileRunsInTheBackgroundButTheEnd(t *testing.T) {
	c, p := entry(t, "codex"), params(t)
	files, err := c.Install.Render(c, p)
	if err != nil || len(files) != 1 || files[0].Path != "hooks.json" {
		t.Fatalf("Render = %v (%v), want hooks.json alone", files, err)
	}
	var doc codexHooks
	if err := json.Unmarshal(files[0].Content, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Description == "" || len(doc.Hooks) != len(c.Events) {
		t.Fatalf("%d events, description %q: want every one of the entry's %d and a description",
			len(doc.Hooks), doc.Description, len(c.Events))
	}
	for event := range c.Events {
		groups := doc.Hooks[event]
		if len(groups) != 1 || len(groups[0].Hooks) != 1 || groups[0].Matcher != nil {
			t.Errorf("%s: %+v, want one group of one hook, for every tool", event, groups)
			continue
		}
		h := groups[0].Hooks[0]
		if h.Type != "command" || h.Command != command(p, "codex", event) {
			t.Errorf("%s: %+v, want the command %q", event, h, command(p, "codex", event))
		}
		// Codex waits for the session's end whatever a hook says, and gives
		// it and an interrupt three seconds at most: two leaves the receiver's
		// one second room. Everything else runs in the background.
		switch event {
		case "SessionEnd":
			if h.Async || h.Timeout != 2 {
				t.Errorf("SessionEnd: async %v, timeout %d, want in the foreground with 2 seconds", h.Async, h.Timeout)
			}
		case "Interrupt":
			if !h.Async || h.Timeout != 2 {
				t.Errorf("Interrupt: async %v, timeout %d, want in the background with 2 seconds", h.Async, h.Timeout)
			}
		default:
			if !h.Async || h.Timeout != 10 {
				t.Errorf("%s: async %v, timeout %d, want in the background with 10 seconds", event, h.Async, h.Timeout)
			}
		}
	}
}

func TestTheAntigravityHooksFileIsOneHookNamedRta(t *testing.T) {
	c, p := entry(t, "antigravity"), params(t)
	files, err := c.Install.Render(c, p)
	if err != nil || len(files) != 1 || filepath.ToSlash(files[0].Path) != "config/hooks.json" {
		t.Fatalf("Render = %v (%v), want config/hooks.json alone", files, err)
	}
	var doc map[string]map[string]json.RawMessage
	if err := json.Unmarshal(files[0].Content, &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc) != 1 || len(doc["rta"]) != len(c.Events) {
		t.Fatalf("hooks %v, want one named rta with the entry's %d events", doc, len(c.Events))
	}
	for event := range c.Events {
		want := agyHandler{Type: "command", Command: command(p, "antigravity", event), Timeout: 5}
		raw := doc["rta"][event]
		if event == "PreToolUse" || event == "PostToolUse" {
			var groups []struct {
				Matcher string       `json:"matcher"`
				Hooks   []agyHandler `json:"hooks"`
			}
			if err := json.Unmarshal(raw, &groups); err != nil || len(groups) != 1 || groups[0].Matcher != "*" ||
				!slices.Equal(groups[0].Hooks, []agyHandler{want}) {
				t.Errorf("%s: %s (%v), want one group matching every tool with %+v", event, raw, err, want)
			}
			continue
		}
		var handlers []agyHandler
		if err := json.Unmarshal(raw, &handlers); err != nil || !slices.Equal(handlers, []agyHandler{want}) {
			t.Errorf("%s: %s (%v), want %+v alone", event, raw, err, want)
		}
	}
}

// A hooks file that is there and not rta's is the person's, whatever it
// holds: rta never writes it, never takes it for one it may remove, and keeps
// no record of it.
func TestAnExistingSharedFileIsNeverWritten(t *testing.T) {
	for name, bin := range sharedCLIs {
		for what, content := range map[string]string{
			"their hooks":     theirs[name],
			"not JSON":        `{"hooks": `,
			"not an object":   `[]`,
			"a JSON string":   `"rta"`,
			"an empty object": `{}`,
		} {
			t.Run(name+"/"+what, func(t *testing.T) {
				env, p, rec := machine(t, bin), params(t), emptyRecord()
				c := entry(t, name)
				path := sharedFile(env, name)
				writeFile(t, path, []byte(content))
				if got := statesOf(t, c, env, p, rec); !slices.Equal(got, []FileState{StateTheirs}) {
					t.Errorf("states = %v, want theirs", got)
				}
				written, kept, err := Apply(c, env, p, &rec)
				if err != nil || len(written) != 0 || !slices.Equal(kept, []string{path}) {
					t.Errorf("Apply = %v written, %v kept (%v), want the file kept", written, kept, err)
				}
				if got := string(read(t, path)); got != content {
					t.Errorf("the file was written:\n%s", got)
				}
				if _, ok := rec.Files[path]; ok {
					t.Error("the record holds the person's file")
				}
				if got := Present(c, env); len(got) != 0 {
					t.Errorf("Present = %v: a file with none of rta's hooks is not one an uninstall names", got)
				}
			})
		}
	}
}

// A hooks file kept in a dotfiles repository and linked into place is read
// through the link, and never written through it.
func TestASharedFileBehindALinkIsReadAndNeverWritten(t *testing.T) {
	for name, bin := range sharedCLIs {
		t.Run(name, func(t *testing.T) {
			env, p, rec := machine(t, bin), params(t), emptyRecord()
			c := entry(t, name)
			target := filepath.Join(t.TempDir(), "dotfiles", "hooks.json")
			writeFile(t, target, []byte(theirs[name]))
			path := sharedFile(env, name)
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, path); err != nil {
				t.Fatal(err)
			}
			if got := statesOf(t, c, env, p, rec); !slices.Equal(got, []FileState{StateTheirs}) {
				t.Errorf("states = %v, want theirs", got)
			}
			if _, kept, err := Apply(c, env, p, &rec); err != nil || !slices.Equal(kept, []string{path}) {
				t.Errorf("kept = %v (%v), want the link kept", kept, err)
			}
			if got := string(read(t, target)); got != theirs[name] {
				t.Errorf("the link's target was written:\n%s", got)
			}

			merged := mergeByHand(t, c, p, theirs[name])
			writeFile(t, target, merged)
			if got := statesOf(t, c, env, p, rec); !slices.Equal(got, []FileState{StateMerged}) {
				t.Errorf("states with rta's entries in the linked file = %v, want merged", got)
			}
			if info, err := os.Lstat(path); err != nil || info.Mode()&os.ModeSymlink == 0 {
				t.Errorf("%s is no longer a link (%v)", path, err)
			}
		})
	}
}

// A person who added rta's entries to a hooks file of theirs has rta's hooks
// installed, whichever way they asked for prompt titles.
func TestEntriesAddedByHandReadAsInstalled(t *testing.T) {
	for name, bin := range sharedCLIs {
		t.Run(name, func(t *testing.T) {
			env, p, rec := machine(t, bin), params(t), emptyRecord()
			c := entry(t, name)
			path := sharedFile(env, name)
			merged := mergeByHand(t, c, p, theirs[name])
			writeFile(t, path, merged)
			if got := statesOf(t, c, env, p, rec); !slices.Equal(got, []FileState{StateMerged}) {
				t.Errorf("states = %v, want merged", got)
			}
			if got := healthOf(t, env, p, rec)[name]; got != Installed {
				t.Errorf("health = %v, want installed", got)
			}
			written, kept, err := Apply(c, env, p, &rec)
			if err != nil || len(written) != 0 || len(kept) != 0 {
				t.Errorf("Apply = %v written, %v kept (%v), want nothing to do", written, kept, err)
			}
			if got := read(t, path); string(got) != string(merged) {
				t.Error("the person's file was written")
			}
			if _, ok := rec.Files[path]; ok {
				t.Error("the record holds the person's file")
			}

			untitled := p
			untitled.PromptTitles = false
			writeFile(t, path, mergeByHand(t, c, untitled, theirs[name]))
			if got := statesOf(t, c, env, p, rec); !slices.Equal(got, []FileState{StateMerged}) {
				t.Errorf("states with the entries of an install without titles = %v, want merged", got)
			}
		})
	}
}

// rta's entries in a person's file that are not what this rta writes are the
// person's to change, and say so: some events missing, another binary, a hook
// the person turned off, or another data directory.
func TestPartialOrOldEntriesReadAsOutdated(t *testing.T) {
	for name, bin := range sharedCLIs {
		t.Run(name, func(t *testing.T) {
			env, p, rec := machine(t, bin), params(t), emptyRecord()
			c := entry(t, name)
			path := sharedFile(env, name)

			moved := p
			moved.Binary = "/usr/local/bin/rta"
			writeFile(t, path, mergeByHand(t, c, moved, theirs[name]))
			if got := statesOf(t, c, env, p, rec); !slices.Equal(got, []FileState{StatePartial}) {
				t.Errorf("another binary's entries: %v, want partial", got)
			}
			if got := healthOf(t, env, p, rec)[name]; got != Outdated {
				t.Errorf("another binary's entries: health %v, want outdated", got)
			}

			var doc map[string]any
			if err := json.Unmarshal(mergeByHand(t, c, p, theirs[name]), &doc); err != nil {
				t.Fatal(err)
			}
			if name == "codex" {
				delete(doc["hooks"].(map[string]any), "SessionStart")
			} else {
				delete(doc["rta"].(map[string]any), "SessionStart")
			}
			some, _ := json.Marshal(doc)
			writeFile(t, path, some)
			if got := statesOf(t, c, env, p, rec); !slices.Equal(got, []FileState{StatePartial}) {
				t.Errorf("an event missing: %v, want partial", got)
			}

			if name == "antigravity" {
				if err := json.Unmarshal(mergeByHand(t, c, p, theirs[name]), &doc); err != nil {
					t.Fatal(err)
				}
				doc["rta"].(map[string]any)["enabled"] = false
				off, _ := json.Marshal(doc)
				writeFile(t, path, off)
				if got := statesOf(t, c, env, p, rec); !slices.Equal(got, []FileState{StatePartial}) {
					t.Errorf("rta's hook turned off: %v, want partial: Antigravity runs none of it", got)
				}
			}

			other := p
			other.DataDir = filepath.Join(t.TempDir(), "other")
			writeFile(t, path, mergeByHand(t, c, other, theirs[name]))
			if got := healthOf(t, env, p, rec)[name]; got != Elsewhere {
				t.Errorf("another data directory's entries: health %v, want elsewhere", got)
			}
		})
	}
}

func TestASharedFileOfTheirsIsNotInstalled(t *testing.T) {
	for name, bin := range sharedCLIs {
		env, p, rec := machine(t, bin), params(t), emptyRecord()
		writeFile(t, sharedFile(env, name), []byte(theirs[name]))
		if got := healthOf(t, env, p, rec)[name]; got != NotInstalled {
			t.Errorf("%s with a hooks file of the person's: %v, want not installed", name, got)
		}
	}
}

// An uninstall never edits a person's hooks file: the file rta wrote goes
// while it is unedited, and one that holds rta's entries beside the person's
// own is left, and named.
func TestUninstallLeavesAMergedFile(t *testing.T) {
	for name, bin := range sharedCLIs {
		t.Run(name, func(t *testing.T) {
			c, p := entry(t, name), params(t)

			// Merged by hand: never rta's, so neither removed nor recorded,
			// and present for an uninstall to name.
			env, rec := machine(t, bin), emptyRecord()
			path := sharedFile(env, name)
			merged := mergeByHand(t, c, p, theirs[name])
			writeFile(t, path, merged)
			removed, kept, err := Remove(c, env, &rec)
			if err != nil || len(removed) != 0 || len(kept) != 0 {
				t.Errorf("Remove of a merged file = %v removed, %v kept (%v), want neither", removed, kept, err)
			}
			if got := read(t, path); string(got) != string(merged) {
				t.Error("the merged file was changed")
			}
			if got := Present(c, env); !slices.Equal(got, []string{path}) {
				t.Errorf("Present = %v, want the file that holds rta's entries", got)
			}

			// Written by rta, then the person added hooks of theirs: theirs now,
			// left, and named while it holds rta's entries.
			env, rec = machine(t, bin), emptyRecord()
			path = sharedFile(env, name)
			if _, _, err := Apply(c, env, p, &rec); err != nil {
				t.Fatal(err)
			}
			var doc map[string]any
			if err := json.Unmarshal(read(t, path), &doc); err != nil {
				t.Fatal(err)
			}
			if name == "codex" {
				hooks := doc["hooks"].(map[string]any)
				hooks["Stop"] = append(hooks["Stop"].([]any), map[string]any{
					"hooks": []any{map[string]any{"type": "command", "command": "python3 stop.py"}}})
			} else {
				doc["reminder"] = map[string]any{"PreInvocation": []any{map[string]any{"command": "./reminder.sh"}}}
			}
			added, _ := json.Marshal(doc)
			writeFile(t, path, added)
			removed, kept, err = Remove(c, env, &rec)
			if err != nil || len(removed) != 0 || !slices.Equal(kept, []string{path}) {
				t.Errorf("Remove of rta's file with the person's hooks added = %v removed, %v kept (%v), want it kept",
					removed, kept, err)
			}
			if got := read(t, path); string(got) != string(added) {
				t.Error("the file with the person's hooks was changed")
			}

			// Edited until none of rta's entries is left: nothing of rta's to
			// name, and out of the record.
			writeFile(t, path, []byte(theirs[name]))
			removed, kept, err = Remove(c, env, &rec)
			if err != nil || len(removed) != 0 || len(kept) != 0 {
				t.Errorf("Remove of a file with none of rta's entries left = %v removed, %v kept (%v), want neither",
					removed, kept, err)
			}
			if _, ok := rec.Files[path]; ok {
				t.Error("the record still holds a file with none of rta's entries")
			}
			if got := string(read(t, path)); got != theirs[name] {
				t.Error("the person's file was changed")
			}
		})
	}
}

// Commands reads what a CLI runs: a handler under the event, whether its
// file puts it in a matcher group or straight under the event, and nothing
// the CLI would not run.
func TestCommandsReadWhatTheCLIRuns(t *testing.T) {
	codex := entry(t, "codex").Install.Shared
	agy := entry(t, "antigravity").Install.Shared
	for _, tc := range []struct {
		name  string
		s     *Shared
		doc   string
		event string
		want  []string
	}{
		{"codex group", codex, `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"a"},{"command":"b"}]}]}}`, "Stop", []string{"a", "b"}},
		{"codex other event", codex, `{"hooks":{"Stop":[{"hooks":[{"command":"a"}]}]}}`, "SessionEnd", nil},
		{"codex not a list", codex, `{"hooks":{"Stop":{"hooks":[{"command":"a"}]}}}`, "Stop", nil},
		{"codex no hooks", codex, `{"Stop":[{"hooks":[{"command":"a"}]}]}`, "Stop", nil},
		{"agy handlers", agy, `{"x":{"Stop":[{"type":"command","command":"a"}]},"y":{"Stop":[{"command":"b"}]}}`, "Stop", []string{"a", "b"}},
		{"agy group", agy, `{"x":{"PreToolUse":[{"matcher":"*","hooks":[{"command":"a"}]}]}}`, "PreToolUse", []string{"a"}},
		{"agy turned off", agy, `{"x":{"enabled":false,"Stop":[{"command":"a"}]},"y":{"enabled":true,"Stop":[{"command":"b"}]}}`, "Stop", []string{"b"}},
		{"agy not a hook", agy, `{"x":"Stop","y":[{"Stop":[{"command":"a"}]}]}`, "Stop", nil},
	} {
		var doc any
		if err := json.Unmarshal([]byte(tc.doc), &doc); err != nil {
			t.Fatal(err)
		}
		got := tc.s.Commands(doc, tc.event)
		slices.Sort(got)
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}
