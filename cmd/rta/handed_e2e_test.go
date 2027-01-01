//go:build linux || darwin

package main_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// `rta s3 object set … --file <(pg_dump app)` names a file that only the shell, rta and
// what rta starts can open, and it is the plugin that opens it. With a real shell and a
// real process for each, since all of it is in how one starts the next.
func TestAPluginReadsWhatTheShellPassedForIt(t *testing.T) {
	env := installed(t, nil)
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("no bash to write <(command) in")
	}
	source, err := filepath.Abs("../../internal/pluginhost/testdata/handedplugin")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	if out, err := exec.Command("go", "build", "-o", filepath.Join(bin, "rta-plugin-handed"), source).CombinedOutput(); err != nil {
		t.Fatalf("building the plugin: %v\n%s", err, out)
	}
	env = append(env, "PATH="+bin+":"+os.Getenv("PATH"))
	// The same program as the directory of a plugin that somebody is writing.
	dir, _ := scaffolded(t)
	program, err := os.ReadFile(filepath.Join(source, "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), program, 0o600); err != nil {
		t.Fatal(err)
	}
	if r := runIn(t, env, "plugin", "trust", "handed", "--yes"); r.code != 0 {
		t.Fatalf("trusting it: %+v", r)
	}
	key := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(key, []byte("a key"), 0o600); err != nil {
		t.Fatal(err)
	}

	only := regexp.MustCompile(`^read "a dump", started with "([0-9]+)"\n$`)
	for _, c := range []struct{ name, line string }{
		// The process that says what the plugin declares is started first, and the one
		// that reads is another.
		{"the first time it runs", `"$rta" handed read --file <(printf 'a dump') 9<"$key"`},
		{"once rta knows what it declares", `"$rta" handed read --file=<(printf 'a dump') 9<"$key"`},
		{"from its directory", `"$rta" plugin dev "$dir" -- handed read --file <(printf 'a dump') 9<"$key"`},
	} {
		t.Run(c.name, func(t *testing.T) {
			cmd := exec.Command(bash, "-c", c.line)
			cmd.Env = append(env, "rta="+binary, "key="+key, "dir="+dir)
			var stdout, stderr strings.Builder
			cmd.Stdout, cmd.Stderr = &stdout, &stderr
			if err := cmd.Run(); err != nil {
				t.Fatalf("%v (stderr %q)", err, stderr.String())
			}
			if said := only.FindStringSubmatch(stdout.String()); said == nil || said[1] == "9" {
				t.Errorf("it answered %q, and is to have been started with the one file it was told to read", stdout.String())
			}
		})
	}
}

// Descriptor 3 of a plugin is its connection to rta, and ksh writes its first <(command) as
// that one. Told to read it, a plugin waited for rta and rta for the plugin, without end.
func TestAPluginIsNotToldToReadItsOwnConnection(t *testing.T) {
	env := installed(t, nil)
	source, err := filepath.Abs("../../internal/pluginhost/testdata/handedplugin")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	if out, err := exec.Command("go", "build", "-o", filepath.Join(bin, "rta-plugin-handed"), source).CombinedOutput(); err != nil {
		t.Fatalf("building the plugin: %v\n%s", err, out)
	}
	env = append(env, "PATH="+bin+":"+os.Getenv("PATH"))
	if r := runIn(t, env, "plugin", "trust", "handed", "--yes"); r.code != 0 {
		t.Fatalf("trusting it: %+v", r)
	}
	for _, line := range []string{
		`exec "$rta" handed read --file /dev/fd/3 3</dev/null`,
		`exec "$rta" handed read --file /proc/self/fd/3 3</dev/null`,
		`exec "$rta" handed read --file /dev/fd//3`,
	} {
		ctx, stop := context.WithTimeout(t.Context(), 30*time.Second)
		cmd := exec.CommandContext(ctx, "sh", "-c", line)
		cmd.Env, cmd.WaitDelay = append(env, "rta="+binary), time.Second
		out, err := cmd.CombinedOutput()
		hung := ctx.Err() != nil
		stop()
		if err == nil || hung || !strings.Contains(string(out), "its own connection to rta") || !strings.Contains(string(out), "/dev/fd/4") {
			t.Errorf("%s: %v, without an end: %v\n%s", line, err, hung, out)
		}
	}
}
