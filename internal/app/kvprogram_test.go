package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/spf13/pflag"

	"github.com/this-is-tobi/rta/builtin/kv"
	"github.com/this-is-tobi/rta/internal/handover"
	"github.com/this-is-tobi/rta/pkg/view"
)

// openTo is a store locked with a passphrase nobody here has, with the given
// entries exposed.
func openTo(t *testing.T, exposed map[string]string) {
	t.Helper()
	isolate(t)
	keep(t, exposed)
}

// keep makes that store in the directories the test has already.
func keep(t *testing.T, exposed map[string]string) {
	t.Helper()
	t.Setenv("RTA_KV_PASSPHRASE", "correct horse battery staple")
	store := map[string]string{"locked": "never handed over"}
	for name, value := range exposed {
		store[name] = value
	}
	for name, value := range store {
		if _, verr := kv.Store(name, value, "", ""); verr != nil {
			t.Fatal(verr)
		}
	}
	for name := range exposed {
		expose(t, name)
	}
	t.Setenv("RTA_KV_PASSPHRASE", "")
}

// line runs a command line as main does, up to becoming another program.
func line(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	reg, err := NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	root := NewRoot(reg, "test")
	var out, errOut bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errOut)
	root.SetArgs(args)
	err = Execute(t.Context(), root, "test", "", nil)
	return out.String(), errOut.String(), err
}

func refusedWith(t *testing.T, err error, code string) *view.Error {
	t.Helper()
	var verr *view.Error
	if !errors.As(err, &verr) || verr.Code != code {
		t.Fatalf("got %v, want %s", err, code)
	}
	return verr
}

// toolOnPath is a program of this test's own, on a PATH that holds nothing else.
func toolOnPath(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "tool")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	return path
}

func TestExecGivesTheProgramWhatTheLineNames(t *testing.T) {
	openTo(t, map[string]string{"api-token": "tok-1", "db/password": "s3cr3t", "other": "o"})
	path := toolOnPath(t)
	t.Setenv("OTHER", "loaded by the shell")
	stdout, stderr, err := line(t, "kv", "exec", "api-token", "PGPASSWORD=db/password", "--", "tool", "--flag", "-o", "json", "--", "a b")
	var next *program
	if !errors.As(err, &next) {
		t.Fatalf("got %v and %q", err, stderr)
	}
	if next.path != path || !slices.Equal(next.args, []string{"tool", "--flag", "-o", "json", "--", "a b"}) {
		t.Errorf("would run %s with %q", next.path, next.args)
	}
	for _, want := range []string{"API_TOKEN=tok-1", "PGPASSWORD=s3cr3t"} {
		if !slices.Contains(next.env, want) {
			t.Errorf("the program is not given %s", want)
		}
	}
	if i := slices.IndexFunc(next.env, func(v string) bool { return strings.HasPrefix(v, "OTHER=") || strings.HasPrefix(v, "DB_PASSWORD=") }); i >= 0 {
		t.Errorf("the program is given %s, which the line does not name", next.env[i])
	}
	if stdout != "" || stderr != "" {
		t.Errorf("rta wrote %q and %q, and both streams are the program's", stdout, stderr)
	}
}

func TestExecRefusesALineItCannotRun(t *testing.T) {
	openTo(t, map[string]string{"api-token": "tok-1", "api.token": "tok-2", "binary": "a\x00b"})
	toolOnPath(t)
	for name, c := range map[string]struct {
		args       []string
		code, says string
	}{
		"no command":                {[]string{"api-token"}, CodeUsage, "missing -- <command>"},
		"no entry":                  {[]string{"--", "tool"}, CodeUsage, "missing <key>"},
		"nothing after the --":      {[]string{"api-token", "--"}, CodeUsage, "missing <command>"},
		"no variable":               {[]string{"MY-VAR=api-token", "--", "tool"}, CodeUsage, "MY-VAR=api-token is no var=key"},
		"no key":                    {[]string{"VAR=", "--", "tool"}, CodeUsage, "VAR= is no var=key"},
		"not on the PATH":           {[]string{"api-token", "--", "toool"}, "kv.exec.command", "no command toool on the PATH"},
		"not there":                 {[]string{"api-token", "--", "./gone"}, "kv.exec.command", "./gone cannot be run"},
		"not exposed":               {[]string{"locked", "--", "tool"}, "kv.notexposed", "locked is not exposed"},
		"two for one variable":      {[]string{"api-token", "api.token", "--", "tool"}, "kv.env.collision", "both become API_TOKEN"},
		"a value no variable holds": {[]string{"binary", "--", "tool"}, "kv.exec.value", "NUL byte"},
	} {
		_, _, err := line(t, append([]string{"kv", "exec"}, c.args...)...)
		if verr := refusedWith(t, err, c.code); !strings.Contains(verr.Message, c.says) {
			t.Errorf("%s: %q, want %q in it", name, verr.Message, c.says)
		}
	}
	_, _, err := line(t, "kv", "exec", "api-token", "api.token", "--", "tool")
	if verr := refusedWith(t, err, "kv.env.collision"); !strings.Contains(verr.Hint, "`OTHER_NAME=api.token`") {
		t.Errorf("hint %q", verr.Hint)
	}
	// The same entry twice is one variable, and two names for it are two.
	if _, _, err := line(t, "kv", "exec", "api-token", "api-token", "T=api-token", "--", "tool"); !errors.As(err, new(*program)) {
		t.Errorf("one entry named three times: %v", err)
	}
}

// GITHUB_TOKEN=ghp_… is what somebody writes who takes the word for an assignment.
// What a refusal of it says ends up in the log of whatever runs the line.
func TestAValueWhereANameGoesIsNotRepeated(t *testing.T) {
	openTo(t, map[string]string{"api-token": "tok-1"})
	toolOnPath(t)
	token := "ghp_" + strings.Repeat("aB3d", 9)
	for _, args := range [][]string{
		{"exec", "GITHUB_TOKEN=" + token, "--", "tool"},
		{"exec", "api-token", token, "--", "tool"},
		{"headers", "Authorization: Bearer {" + token + "}"},
	} {
		_, stderr, err := line(t, append([]string{"kv"}, args...)...)
		verr := refusedWith(t, err, "kv.exec.name")
		if !strings.Contains(verr.Hint, "`rta kv set <key>`") || strings.Contains(stderr+verr.Message+verr.Hint, token) {
			t.Errorf("%q: %q, hint %q, written %q", args[0], verr.Message, verr.Hint, stderr)
		}
	}
}

func TestADryExecSaysWhatItWouldRun(t *testing.T) {
	openTo(t, map[string]string{"api-token": "tok-1"})
	toolOnPath(t)
	stdout, _, err := line(t, "kv", "exec", "api-token", "T=api-token", "api-token", "--dry-run", "--", "tool", "a b")
	if want := "would run tool 'a b' with API_TOKEN from api-token and T from api-token\n"; err != nil || stdout != want {
		t.Errorf("got %q and %v, want %q", stdout, err, want)
	}
}

func TestAProgramIsNotTakenFromTheDirectoryTheLineIsRunIn(t *testing.T) {
	openTo(t, map[string]string{"api-token": "tok-1"})
	t.Chdir(filepath.Dir(toolOnPath(t)))
	t.Setenv("PATH", ".")
	_, _, err := line(t, "kv", "exec", "api-token", "--", "tool")
	if verr := refusedWith(t, err, "kv.exec.command"); !strings.Contains(verr.Message, "tool is only at ./tool") || !strings.Contains(verr.Hint, "`./tool`") {
		t.Errorf("%q, hint %q", verr.Message, verr.Hint)
	}
	if err := os.MkdirAll(filepath.Join("node modules", ".bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join("node modules", ".bin", "built"), []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", "node modules/.bin")
	_, _, err = line(t, "kv", "exec", "api-token", "--", "built")
	if verr := refusedWith(t, err, "kv.exec.command"); !strings.Contains(verr.Hint, "`'node modules/.bin/built'`") {
		t.Errorf("%q, hint %q", verr.Message, verr.Hint)
	}
	// The one a directory further along has is the one that is meant.
	away := t.TempDir()
	if err := os.WriteFile(filepath.Join(away, "tool"), []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", "."+string(filepath.ListSeparator)+string(filepath.ListSeparator)+t.TempDir()+string(filepath.ListSeparator)+away)
	var next *program
	if _, _, err := line(t, "kv", "exec", "api-token", "--", "tool"); !errors.As(err, &next) || next.path != filepath.Join(away, "tool") {
		t.Errorf("with one of that name in this directory and one on the PATH: %v", err)
	}
	if _, _, err := line(t, "kv", "exec", "api-token", "--", "./tool"); !errors.As(err, new(*program)) {
		t.Errorf("a program named by its path: %v", err)
	}
}

func TestAProgramThatWouldNotStartIsSaidLikeAnyOtherFailure(t *testing.T) {
	orig := execve
	t.Cleanup(func() { execve = orig })
	reg, err := NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	for cause, hint := range map[error]string{syscall.ENOEXEC: "interpreter", syscall.E2BIG: "rta kv get <key> --out <file>", syscall.EACCES: ""} {
		execve = func(string, []string, []string) error { return cause }
		root := NewRoot(reg, "test")
		var errOut bytes.Buffer
		root.SetErr(&errOut)
		w := newWatch(t, time.Hour, never, never, nil)
		w.Stop()
		status := BecomeProgram(root, &program{path: "/bin/x"}, w.Interrupts)
		if status != 1 || !strings.Contains(errOut.String(), hint) || !strings.Contains(errOut.String(), "kv.exec.failed") {
			t.Errorf("%v: status %d, written %q", cause, status, errOut.String())
		}
	}
	for err, want := range map[error]int{nil: 0, view.Errorf("x.y", "refused"): 1, view.Errorf(CodeUsage, "wrong"): 2} {
		if status := BecomeProgram(nil, err, nil); status != want {
			t.Errorf("%v, which names no program, ends with %d, want %d", err, status, want)
		}
	}
}

// What stops rta while it reads the store was meant for the program too, and a signal that a
// command took no notice of changes nothing of how any other ends.
func TestAProgramIsNotStartedOnceRtaWasAskedToStop(t *testing.T) {
	orig := execve
	t.Cleanup(func() { execve = orig })
	execve = func(string, []string, []string) error { t.Error("it was started"); return syscall.EACCES }
	for sig, want := range map[os.Signal]int{os.Interrupt: 130, syscall.SIGTERM: 143} {
		w := newWatch(t, time.Hour, never, never, nil)
		w.signals <- sig
		<-w.ctx.Done()
		w.Stop()
		if status := BecomeProgram(nil, nil, w.Interrupts); status != 0 {
			t.Errorf("%v: a command that was done ends with %d", sig, status)
		}
		if status := BecomeProgram(nil, &program{path: "/bin/x"}, w.Interrupts); status != want {
			t.Errorf("%v: rta ends with %d, want %d", sig, status, want)
		}
	}
	// It may come as late as this.
	w := newWatch(t, time.Hour, never, never, nil)
	w.Stop()
	w.signals <- syscall.SIGHUP
	if status := BecomeProgram(nil, &program{path: "/bin/x"}, w.Interrupts); status != 129 {
		t.Errorf("a window closed once the store was read: rta ends with %d, want 129", status)
	}
}

func TestHeadersArePrintedForAProgramToRead(t *testing.T) {
	openTo(t, map[string]string{"api-token": "a<b>&c", "team": "infra"})
	stdout, stderr, err := line(t, "kv", "headers", "Authorization: Bearer {api-token}", "X-Team:{team}-{team}", "Accept: */*")
	if err != nil || stderr != "" {
		t.Fatalf("%v, %q", err, stderr)
	}
	got := map[string]string{}
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("not one JSON object of strings: %v in %q", err, stdout)
	}
	want := map[string]string{"Authorization": "Bearer a<b>&c", "X-Team": "infra-infra", "Accept": "*/*"}
	for name, value := range want {
		if got[name] != value {
			t.Errorf("%s = %q, want %q", name, got[name], value)
		}
	}
	if len(got) != len(want) || strings.Contains(stdout, `\u003c`) {
		t.Errorf("got %s", stdout)
	}
	stdout, _, err = line(t, "kv", "headers", "--format", "lines", "X-B: {team}", "X-A: 1")
	if err != nil || stdout != "X-B: infra\nX-A: 1\n" {
		t.Errorf("as lines: %q, %v", stdout, err)
	}
}

func TestHeadersThatCannotBeAreRefused(t *testing.T) {
	openTo(t, map[string]string{"api-token": "tok-1", "from-a-file": "tok\n", "two-lines": "a\r\nX-Admin: 1", "bytes": "\xff\xfe"})
	for name, c := range map[string]struct {
		args       []string
		code, says string
	}{
		"no colon":             {[]string{"Authorization"}, CodeUsage, "the header does not begin with a name and a colon"},
		"one of several":       {[]string{"X-A: {api-token}", "Authorization Bearer hunter2"}, CodeUsage, "header 2 of 2 does not begin with"},
		"a name with a space":  {[]string{"My Header: {api-token}"}, CodeUsage, "a name and a colon"},
		"a name of two lines":  {[]string{"A\nB: {api-token}"}, CodeUsage, "a name and a colon"},
		"one header twice":     {[]string{"X-A: {api-token}", "x-a: 1"}, CodeUsage, "given twice"},
		"a brace left open":    {[]string{"X-A: {api-token"}, CodeUsage, "braces"},
		"no entry":             {[]string{"Authorization: Bearer api-token"}, CodeUsage, "no entry is named"},
		"no such layout":       {[]string{"X-A: {api-token}", "--format", "yaml"}, CodeUsage, "unknown format"},
		"not exposed":          {[]string{"X-A: {locked}"}, "kv.notexposed", "locked is not exposed"},
		"a line break":         {[]string{"X-A: {from-a-file}"}, "kv.headers.value", "ends with a line break"},
		"a header of its own":  {[]string{"X-A: {two-lines}"}, "kv.headers.value", "a character no header can carry"},
		"bytes":                {[]string{"X-A: {bytes}"}, "kv.headers.value", "a character no header can carry"},
		"a break in the value": {[]string{"X-A: a\r\nX-B: {api-token}"}, CodeUsage, "line break"},
	} {
		stdout, _, err := line(t, append([]string{"kv", "headers"}, c.args...)...)
		if verr := refusedWith(t, err, c.code); !strings.Contains(verr.Message, c.says) || strings.Contains(verr.Error()+verr.Hint, "hunter2") || stdout != "" {
			t.Errorf("%s: %q and %q on stdout, want %q", name, verr.Message, stdout, c.says)
		}
	}
}

func TestKeysAreCompletedBeforeTheCommandAndNotAfterIt(t *testing.T) {
	openTo(t, map[string]string{"api-token": "tok-1", "db": "x"})
	orig := os.Args
	t.Cleanup(func() { os.Args = orig })
	for want, args := range map[string][]string{
		"api-token,db": {"kv", "exec", ""},
		"db":           {"kv", "exec", "api-token", ""},
		"":             {"kv", "exec", "api-token", "--", ""},
	} {
		args = append([]string{"__complete"}, args...)
		os.Args = append([]string{"rta"}, args...)
		stdout, _, err := line(t, args...)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, l := range strings.Split(strings.TrimSpace(stdout), "\n") {
			if key, _, ok := strings.Cut(l, "\t"); ok {
				got = append(got, key)
			}
		}
		if strings.Join(got, ",") != want {
			t.Errorf("%q completes to %q, want %q", args, got, want)
		}
	}
}

// The revision a line already has is what a restore's key depends on: without one it
// is a removed key, with one a live key that has it.
func TestARestoresKeyIsCompletedByWhatTheLineHolds(t *testing.T) {
	openTo(t, map[string]string{"gone": "x", "rotated": "one", "once": "x"})
	t.Setenv("RTA_KV_PASSPHRASE", "correct horse battery staple")
	orig := os.Args
	t.Cleanup(func() { os.Args = orig })
	runLine := func(args ...string) string {
		t.Helper()
		os.Args = append([]string{"rta"}, args...)
		stdout, stderr, err := line(t, args...)
		if err != nil {
			t.Fatalf("%q: %v\n%s", args, err, stderr)
		}
		return stdout
	}
	runLine("kv", "rm", "gone", "--yes")
	runLine("kv", "set", "rotated", "two", "--yes")
	for want, args := range map[string][]string{
		"gone":    {"kv", "restore", ""},
		"rotated": {"kv", "restore", "--revision", "1", ""},
	} {
		first, _, _ := strings.Cut(runLine(append([]string{"__complete"}, args...)...), "\n:")
		if got, _, _ := strings.Cut(first, "\t"); got != want || strings.Contains(first, "\n") {
			t.Errorf("%q completes to %q, want %q alone", args, first, want)
		}
	}
}

// Whoever reads a line that starts rta has to know which of its words are the value
// of a flag, and reads it without the command line that says so.
func TestALineIsReadWithTheFlagsTheCommandLineHas(t *testing.T) {
	reg, err := NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	NewRoot(reg, "test").PersistentFlags().VisitAll(func(f *pflag.Flag) {
		words := []string{"--" + f.Name}
		if f.Shorthand != "" {
			words = append(words, "-"+f.Shorthand)
		}
		for i, word := range words {
			args := []string{word}
			if f.NoOptDefVal == "" {
				args = append(args, []string{"value", "--"}[i])
			}
			args = append(args, "kv", "exec", "token", "--", "tool")
			entries, command, ok := handover.Exec(args)
			if !ok || len(entries) != 1 || entries[0].Key != "token" || !slices.Equal(command, []string{"tool"}) {
				t.Errorf("%q is read as entries %v and command %q", args, entries, command)
			}
		}
	})
}
