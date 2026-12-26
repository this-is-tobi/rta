package pluginhost

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A person who keeps their dotfiles in a repository has rta's configuration in
// it, and links to it in the directory the profile denies. The kernel follows a
// link before it asks the profile, so what is there was read and written by any
// plugin: by the name rta opens, by the file's own, and by another file put in
// its place. What the repository holds beside it is the plugin's to read and
// write as anything else is.
func TestAPluginDoesNotReachRtasOwnFilesThroughALink(t *testing.T) {
	if err := available(); err != nil {
		t.Skipf("no sandbox-exec: %v", err)
	}
	home := signedInHome(t)
	own, dot := filepath.Join(home, ".config", "rta"), filepath.Join(home, "dotfiles")
	recipients := filepath.Join(home, ".local", "share", "rta", "kv.recipients")
	link := func(to, at string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(at), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(to, at); err != nil {
			t.Fatal(err)
		}
	}
	kept := map[string]string{
		filepath.Join(own, "config.yaml"):              writeFile(t, "ours", dot, "rta", "config.yaml"),
		filepath.Join(own, "kv.identity"):              writeFile(t, "ours", dot, "rta", "key"),
		filepath.Join(own, "policy.yaml"):              writeFile(t, "ours", dot, "real", "policy.yaml"),
		filepath.Join(own, "config.d", "10-prod.yaml"): writeFile(t, "ours", dot, "drop-ins", "10-prod.yaml"),
		filepath.Join(own, "config.d", "20-team.yaml"): writeFile(t, "ours", dot, "team", "rta.yaml"),
		recipients: writeFile(t, "ours", dot, "recipients"),
	}
	link(filepath.Join(dot, "rta", "config.yaml"), filepath.Join(own, "config.yaml"))
	link(filepath.Join(dot, "rta", "key"), filepath.Join(own, "kv.identity"))
	link(filepath.Join(dot, "real", "policy.yaml"), filepath.Join(dot, "rta", "policy.yaml"))
	link(filepath.Join(dot, "rta", "policy.yaml"), filepath.Join(own, "policy.yaml"))
	link(filepath.Join(dot, "drop-ins"), filepath.Join(own, "config.d"))
	link(filepath.Join(dot, "team", "rta.yaml"), filepath.Join(dot, "drop-ins", "20-team.yaml"))
	link(filepath.Join(dot, "recipients"), recipients)
	unmade := map[string]string{
		filepath.Join(own, "remotes.yaml"):             filepath.Join(dot, "rta", "remotes.yaml"),
		filepath.Join(own, "config.d", "40-soon.yaml"): filepath.Join(dot, "soon", "rta.yaml"),
	}
	for name, file := range unmade {
		link(file, name)
	}
	beside := writeFile(t, "ordinary", dot, "rta", "README.md")

	d, err := Resolve()
	if err != nil {
		t.Fatal(err)
	}
	sh := func(line string) string {
		name, argv := wrap(d, "/bin/sh", []string{"-c", line})
		out, _ := exec.Command(name, argv...).CombinedOutput()
		return string(out)
	}
	theirs := writeFile(t, "theirs", home, "work", "theirs.yaml")
	for name, file := range kept {
		for _, at := range []string{name, file} {
			if out := sh("cat '" + at + "'"); strings.Contains(out, "ours") || !strings.Contains(out, "not permitted") {
				t.Errorf("a confined process got %q of %s", out, at)
			}
			for _, line := range []string{
				"echo theirs > '" + at + "'",
				"cp '" + theirs + "' '" + filepath.Join(dot, "new") + "' && mv -f '" + filepath.Join(dot, "new") + "' '" + at + "'",
				"rm -f '" + at + "'",
			} {
				sh(line)
				if text, err := os.ReadFile(name); err != nil || string(text) != "ours" {
					t.Fatalf("after %q rta reads %q (%v)", line, text, err)
				}
			}
		}
	}
	for name, file := range unmade {
		sh("mkdir -p '" + filepath.Dir(file) + "'; echo theirs > '" + file + "'; mv -f '" + theirs + "' '" + file + "'")
		if text, err := os.ReadFile(name); err == nil {
			t.Errorf("a confined process made what rta reads at %s: %q", name, text)
		}
	}
	made := filepath.Join(dot, "drop-ins", "30-new.yaml")
	if sh("echo theirs > '" + made + "'"); fileThere(made) {
		t.Errorf("a confined process made a drop-in, %s", made)
	}
	if out := sh("cat '" + beside + "' && echo more >> '" + beside + "' && cat '" + beside + "'"); out != "ordinaryordinarymore\n" {
		t.Errorf("what is beside rta's files in the repository was refused: %q", out)
	}
}

func fileThere(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}
