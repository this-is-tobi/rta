package app

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// **A dash is not taken for the value a pipe holds.** `echo "$NEW" | rta codec b64 -`
// printed a dash encoded and exited 0, and the pipe was never read. A plugin's input is
// held to it as a built-in's is, and with a terminal behind the command as without one.
func TestADashGivenForThePipeIsRefused(t *testing.T) {
	outside := registry.Origin{Path: "/usr/local/bin/rta-plugin-db", Digest: strings.Repeat("a", 64)}
	for name, tc := range map[string]struct {
		reg  *registry.Registry
		args []string
		hint string
	}{
		"a built-in's":          {pipeRegistry(t), []string{"db", "query", "-"}, "leave <sql> out to read the pipe"},
		"a plugin's":            {pipeRegistryFrom(t, outside), []string{"db", "query", "-"}, "leave <sql> out to read the pipe"},
		"a list, given by flag": {fieldsRegistry(t), []string{"vlt", "kv", "set", "--data", "-"}, "leave --data out to read the pipe"},
	} {
		for _, terminal := range []bool{false, true} {
			t.Run(name, func(t *testing.T) {
				saved := stdinIsTerminal
				stdinIsTerminal = func() bool { return terminal }
				t.Cleanup(func() { stdinIsTerminal = saved })
				withStdin(t, "select 1")
				out, _, err := run(t, tc.reg, tc.args...)
				var verr *view.Error
				if !errors.As(err, &verr) || verr.Code != "core.input.dash" || verr.Hint != tc.hint || out != "" {
					t.Errorf("terminal %v: printed %q, %+v, want nothing printed and the hint %q", terminal, out, verr, tc.hint)
				}
				if rest, _ := io.ReadAll(os.Stdin); string(rest) != "select 1" {
					t.Errorf("the pipe holds %q afterwards, want all of it", rest)
				}
			})
		}
	}

	// A dash in a longer value, or beside others, is the value.
	if out, _, err := run(t, pipeRegistry(t), "db", "query", "--", "-1"); err != nil || !strings.Contains(out, "ran -1") {
		t.Errorf("a value that begins with a dash: %q, %v", out, err)
	}
	if out, _, err := run(t, fieldsRegistry(t), "vlt", "kv", "set", "--data", "a=1", "--data", "-"); err != nil ||
		!strings.Contains(out, `set ["a=1" "-"]`) {
		t.Errorf("a dash among others: %q, %v", out, err)
	}
}

// readerRegistry has a plugin's capability that reads the file it is given.
func readerRegistry(t *testing.T) *registry.Registry {
	t.Helper()
	reg := registry.New()
	if err := reg.RegisterFrom(plugin.Plugin{Name: "doc", Summary: "doc plugin", Capabilities: []plugin.Capability{{
		ID: "doc.page.show", Summary: "show", Safety: plugin.Read,
		Inputs: []plugin.Field{
			{Name: "file", Type: plugin.Path, Positional: true, Required: true, Help: "the document"},
			{Name: "title", Type: plugin.String, Help: "the title"},
		},
		Run: func(_ context.Context, req plugin.Request) (view.View, error) {
			if req.String("title") == "-" {
				return nil, view.Errorf("doc.page.title", "no such title").WithInput("title")
			}
			data, err := os.ReadFile(req.String("file"))
			if err != nil {
				return nil, view.Errorf("doc.page.missing", "no such file").WithHint("name a document").WithInput("file")
			}
			if len(data) == 0 {
				return nil, view.Errorf("doc.page.empty", "nothing in it").WithInput("file")
			}
			return view.Text{Body: string(data)}, nil
		},
	}}}, registry.Origin{Path: "/usr/local/bin/rta-plugin-doc", Digest: strings.Repeat("a", 64)}); err != nil {
		t.Fatal(err)
	}
	return reg
}

// `-` is what curl and most of what a person has typed before read a pipe from, and "open
// -: no such file or directory" gives no way from there to /dev/stdin, which is how every
// path rta reads takes one. Said where the command line answers, so that a plugin's path is
// answered as a built-in's is.
func TestADashForAPathIsToldTheSpellingOfAPipe(t *testing.T) {
	const spelling = "a pipe is /dev/stdin, as it is for every path rta reads"
	t.Chdir(t.TempDir())
	hint := func(args ...string) string {
		t.Helper()
		_, _, err := run(t, readerRegistry(t), append([]string{"doc", "page", "show"}, args...)...)
		var verr *view.Error
		if !errors.As(err, &verr) {
			t.Fatalf("%q: %v, want a refusal", args, err)
		}
		return verr.Hint
	}
	if got := hint("-"); got != spelling+"; name a document" {
		t.Errorf("a dash for a path: hint %q", got)
	}
	if got := hint("absent"); got != "name a document" {
		t.Errorf("a file that is not there: hint %q", got)
	}
	if got := hint("absent", "--title", "-"); got != "" {
		t.Errorf("a dash for what is no path: hint %q", got)
	}

	// One that is there is read, and what is wrong is then in it.
	if err := os.WriteFile("-", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := hint("-"); got != "" {
		t.Errorf("a file called -: hint %q", got)
	}
}

func TestEveryBuiltInThatReadsAPathTellsADashTheSpelling(t *testing.T) {
	isolate(t)
	t.Chdir(t.TempDir())
	for _, args := range [][]string{
		{"kv", "set", "tok", "--file", "-"},
		{"keys", "backup", "-"},
		{"fs", "hash", "-"},
		{"fs", "show", "-"},
		{"cert", "inspect", "-"},
		{"codec", "jwt", "a.b.c", "--secret-file", "-"},
		{"http", "post", "https://example.invalid", "--data-file", "-"},
		{"http", "get", "https://example.invalid", "--bearer-file", "-"},
	} {
		_, _, err := line(t, args...)
		var verr *view.Error
		if !errors.As(err, &verr) || !strings.HasPrefix(verr.Hint, "a pipe is /dev/stdin, as it is for every path rta reads") {
			t.Errorf("%q: %+v, want the spelling of a pipe", args, verr)
		}
	}
	// A key pair is written, and is two files.
	for _, args := range [][]string{{"keys", "add", "-"}, {"keys", "restore", "-"}} {
		_, _, err := line(t, args...)
		var verr *view.Error
		if !errors.As(err, &verr) || !strings.HasPrefix(verr.Hint, "a key pair is two files") {
			t.Errorf("%q: %+v, want to be told a key pair is two files", args, verr)
		}
	}
	// What these write is no pipe that is read.
	for _, args := range [][]string{{"kv", "get", "tok", "--out", "-"}, {"cert", "pem", "example.invalid", "--out", "-"}} {
		_, _, err := line(t, args...)
		var verr *view.Error
		if !errors.As(err, &verr) || verr.Hint != "leave --out out to print it" {
			t.Errorf("%q: %+v, want to be told to leave --out out", args, verr)
		}
	}
}
