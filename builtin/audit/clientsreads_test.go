package audit

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

// linksReadIn is how often a run of the audit reads what is at each name on the way to a file,
// whether it remembers that or not.
func linksReadIn(t *testing.T) map[string]int {
	t.Helper()
	asked := map[string]int{}
	readlink := func(at string) (string, error) { asked[at]++; return os.Readlink(at) }
	was := readAnew
	defer func() { readAnew = was }()
	readAnew = &linkReads{readlink: readlink}
	reads := newLinkReads()
	reads.readlink = readlink
	if _, err := gradeClients(t.Context(), req(map[string]any{}).WithSurface(plugin.SurfaceCLI), testCatalog, reads); err != nil {
		incomplete(t, err, "audit.clients.incomplete")
	}
	return asked
}

// The files that a client reads have most of their way from the root in common, and a run asks for
// each a few times over: that way is gone once, and a file more is one name more.
func TestARunReadsEachLinkOnce(t *testing.T) {
	home, project := projectWith(t, map[string]string{"CLAUDE.md": "docs/notes.md", ".claude/skills/shared": "../../docs"})
	writeClientFile(t, filepath.Join(home, ".config", "opencode", "opencode.json"), `{"permission": {"bash": "ask"}}`)
	writeClientFile(t, filepath.Join(project, "docs", "notes.md"), "")
	writeClientFile(t, filepath.Join(project, "docs", "said"), "ask")
	writeClientFile(t, filepath.Join(project, "opencode.json"), `{"permission": {"bash": "{file:docs/said}", "edit": "{file:./docs/said}"}}`)
	agents := filepath.Join(project, ".opencode", "agents")
	file := func(i int) {
		writeClientFile(t, filepath.Join(agents, fmt.Sprintf("a%d.md", i)), "---\ndescription: one of many\n---\n")
	}
	for i := range 10 {
		file(i)
		writeClientFile(t, filepath.Join(project, ".opencode", "commands", fmt.Sprintf("c%d.md", i)), "Say hello.\n")
		writeClientFile(t, filepath.Join(project, ".claude", "skills", fmt.Sprintf("s%d", i), "SKILL.md"), "")
	}
	few := linksReadIn(t)
	real, err := filepath.EvalSymlinks(project)
	if err != nil {
		t.Fatal(err)
	}
	for at, times := range few {
		if times > 1 {
			t.Errorf("%s is read %d times", at, times)
		}
	}
	for _, at := range []string{".opencode/agents", ".opencode/agents/a0.md", ".opencode/commands/c0.md", ".claude/skills/s0/SKILL.md", "docs/said"} {
		if few[filepath.Join(real, at)] == 0 {
			t.Errorf("%s is not read, so this shows nothing", at)
		}
	}
	const more = 50
	for i := range more {
		file(10 + i)
	}
	if many := linksReadIn(t); len(many) != len(few)+more {
		t.Errorf("%d names are read, and %d with %d files more in one directory", len(few), len(many), more)
	}
}

// What a run has read is of that run: a link that was changed since the last one is another link.
func TestALinkIsReadAgainByTheNextRun(t *testing.T) {
	home, project := projectWith(t, nil)
	writeClientFile(t, filepath.Join(project, "docs", "notes.md"), "")
	writeClientFile(t, filepath.Join(home, awsCredentials), "")
	at := filepath.Join(project, "CLAUDE.md")
	for _, c := range []struct{ target, says string }{
		{"docs/notes.md", ""}, {"../../" + awsCredentials, "fail"}, {"docs/notes.md", ""},
	} {
		if err := os.RemoveAll(at); err != nil {
			t.Fatal(err)
		}
		linked(t, at, c.target)
		says := ""
		if row := linkRows(t, "~/work/app/")["CLAUDE.md"]; row != nil {
			says = row[1]
		}
		if says != c.says {
			t.Errorf("a link to %s is %q, want %q", c.target, says, c.says)
		}
	}
}

// That a host was called for one who may have it called is no leave for the next one: whoever asks
// and which way they come is looked at in front of what is remembered.
func TestWhatWasReadOnAHostIsNoLeaveToGoThere(t *testing.T) {
	home, project := projectWith(t, map[string]string{"direct": "/net/filer.example/me/kept"})
	linked(t, filepath.Join(home, "kept"), "/net/filer.example/me/kept")
	var called []string
	reads := newLinkReads()
	reads.readlink = func(at string) (string, error) {
		if callsAHost(at) {
			called = append(called, at)
			return "", fs.ErrNotExist
		}
		return os.Readlink(at)
	}
	theirs, direct := filepath.Join(home, "kept"), filepath.Join(project, "direct")
	onHost := []string{"/net/filer.example", "/net/filer.example/me", "/net/filer.example/me/kept"}
	for _, c := range []struct {
		path   string
		named  []string
		calls  []string
		refuse bool
	}{
		{path: direct, refuse: true},
		{path: theirs, calls: onHost}, // by a link of the person's own
		{path: direct, refuse: true},
		{path: onHost[2], refuse: true},
		{path: direct, named: []string{onHost[1]}}, // where a file of theirs names the host, and it is known
		{path: direct, refuse: true},
	} {
		called = nil
		if err := reads.asksAHost(c.path, c.named...); isRefused(err) != c.refuse || err != nil != c.refuse {
			t.Errorf("%s, with %v named: %v", c.path, c.named, err)
		}
		if !slices.Equal(called, c.calls) {
			t.Errorf("%s, with %v named, looks up %v, want %v", c.path, c.named, called, c.calls)
		}
	}
}

// A repository says how many names there are and how long they get. What there is no room to
// remember is read each time, and says the same.
func TestWhatARunRemembersHasAnEnd(t *testing.T) {
	dir := t.TempDir()
	times := 0
	reads := newLinkReads()
	reads.readlink = func(at string) (string, error) { times++; return os.Readlink(at) }
	reads.room = 3 * (len(dir) + 2 + len("to0"))
	for range 2 {
		for i := range 5 {
			at, target := fmt.Sprintf("%s/%d", dir, i), fmt.Sprintf("to%d", i)
			if _, err := os.Lstat(at); err != nil {
				linked(t, at, target)
			}
			if got, err := reads.link(at); got != target || err != nil {
				t.Errorf("%s leads to %q, %v", at, got, err)
			}
		}
	}
	if len(reads.had) != 3 || times != 5+2 {
		t.Errorf("%d are remembered after %d reads, want 3 after 7", len(reads.had), times)
	}
}
