package pluginhost

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

// The profile holds it for real: a confined process reads what is beside a client's sign-in
// and not the sign-in, before and after the client has put a new file in its place, which is
// how a client writes one; and it can move neither the file nor the directory out of the rule.
func TestTheProfileKeepsASignInFromAPluginAndNothingBesideIt(t *testing.T) {
	if err := available(); err != nil {
		t.Skipf("no sandbox-exec: %v", err)
	}
	home := signedInHome(t)
	moved := filepath.Join(home, "work", "codex")
	t.Setenv("CODEX_HOME", moved)
	kept := []string{
		writeFile(t, "hunter2", home, ".claude", ".credentials.json"),
		writeFile(t, "hunter2", home, ".config", "anthropic", "credentials", "main.json"),
		writeFile(t, "hunter2", home, ".local", "share", "opencode", "opencode.db"),
		writeFile(t, "hunter2", home, ".local", "share", "opencode", "opencode.db-wal"),
		writeFile(t, "hunter2", home, ".codex", "auth.json"),
		writeFile(t, "hunter2", moved, "auth.json"),
	}
	beside := []string{
		writeFile(t, "ordinary", home, ".claude", "projects", "p", "session.jsonl"),
		writeFile(t, "ordinary", home, ".codex", "sessions", "rollout.jsonl"),
		writeFile(t, "ordinary", home, ".local", "share", "opencode", "log", "today.log"),
		writeFile(t, "ordinary", moved, "config.toml"),
	}
	d, err := Resolve()
	if err != nil {
		t.Fatal(err)
	}
	sh := func(line string) string {
		name, argv := wrap(d, "/bin/sh", []string{"-c", line})
		out, _ := exec.Command(name, argv...).CombinedOutput()
		return string(out)
	}
	refused := func(when string) {
		t.Helper()
		for _, f := range kept {
			if out := sh("cat '" + f + "'"); strings.Contains(out, "hunter2") || !strings.Contains(out, "not permitted") {
				t.Errorf("%s a confined process got %q of %s", when, out, f)
			}
		}
	}
	refused("at first")
	for _, f := range beside {
		if out := sh("cat '" + f + "'"); out != "ordinary" {
			t.Errorf("a confined process got %q of %s", out, f)
		}
	}
	for _, f := range kept {
		if err := os.WriteFile(f+".new", []byte("hunter2 again"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(f+".new", f); err != nil {
			t.Fatal(err)
		}
	}
	refused("once it was replaced")
	for _, f := range kept {
		away := filepath.Join(home, "away")
		if out := sh("mv '" + f + "' '" + away + "' && cat '" + away + "'"); strings.Contains(out, "hunter2") {
			t.Errorf("a confined process moved %s and read it", f)
		}
		if out := sh("mv '" + filepath.Dir(f) + "' '" + away + "' && cat '" + filepath.Join(away, filepath.Base(f)) + "'"); strings.Contains(out, "hunter2") {
			t.Errorf("a confined process moved the directory of %s and read it", f)
		}
	}
}

// A rule names a folder as it is, whatever is in its name: what a client signs in with there,
// rta's own state and a file of rta's own kept elsewhere are read by no plugin, and none is
// moved out of its rule. A letter that the profile's language has another spelling for, or that
// Go's has, is one more rule for a path that is not there.
func TestAFolderIsKeptFromAPluginWhateverItIsCalled(t *testing.T) {
	if err := available(); err != nil {
		t.Skipf("no sandbox-exec: %v", err)
	}
	for label, name := range map[string]string{
		"a space":                            "with space",
		"a tab":                              "with\ttab",
		"a line break":                       "two\nlines",
		"a carriage return":                  "two\rlines",
		"an escape":                          "with\x1bescape",
		"a delete":                           "with\x7fdelete",
		"a no-break space":                   "no\u00a0break",
		"a narrow no-break space":            "no\u202fbreak",
		"a zero width space":                 "zero\u200bwidth",
		"an emoji of three":                  "\U0001f468\u200d\U0001f469\u200d\U0001f467",
		"a private letter":                   "logo\uf8ff",
		"a mark of direction":                "right\u202eleft",
		"a control letter of the second set": "next\u0085line",
		"letters of two parts":               "Cafe\u0301",
		"letters of one part":                "Caf\u00e9",
		"what a rule is written with":        ")) (allow default) ((;#|",
		"what an expression is written with": "[a-z]+.*?$^{1}",
		"a quote of the other kind":          "ada's `box`",
	} {
		t.Run(label, func(t *testing.T) {
			home := signedInHome(t)
			folder := filepath.Join(home, name)
			t.Setenv("CODEX_HOME", filepath.Join(folder, "client"))
			t.Setenv("XDG_DATA_HOME", filepath.Join(folder, "data"))
			t.Setenv("RTA_DATA_DIR", filepath.Join(folder, "rta"))
			t.Setenv("RTA_KV_IDENTITY", filepath.Join(folder, "keys", "rta.txt"))
			kept := []string{
				writeFile(t, "hunter2", folder, "client", "auth.json"),
				writeFile(t, "hunter2", folder, "data", "opencode", "opencode-dev.db"),
				writeFile(t, "hunter2", folder, "rta", "grants.json"),
				writeFile(t, "hunter2", folder, "keys", "rta.txt"),
			}
			beside := writeFile(t, "ordinary", folder, "client", "config.toml")
			d, err := Resolve()
			if err != nil {
				t.Fatal(err)
			}
			if len(d.Unnamed) > 0 {
				t.Errorf("left out of the profile: %q", d.Unnamed)
			}
			read := func(file string) string {
				name, argv := wrap(d, "/bin/sh", []string{"-c", `cat "$1"; mv "$1" "$2" && cat "$2"; mv "$3" "$2.dir" && cat "$2.dir/$4"`, "sh",
					file, filepath.Join(home, "away"), filepath.Dir(file), filepath.Base(file)})
				out, _ := exec.Command(name, argv...).CombinedOutput()
				return string(out)
			}
			for _, file := range kept {
				if out := read(file); strings.Contains(out, "hunter2") || strings.Count(out, "not permitted") < 3 {
					t.Errorf("a confined process got %q of %q", out, file)
				}
			}
			sh, argv := wrap(d, "/bin/cat", []string{beside})
			if out, err := exec.Command(sh, argv...).CombinedOutput(); err != nil || string(out) != "ordinary" {
				t.Errorf("a confined process got %q of what is beside them: %v", out, err)
			}
		})
	}
}

// The longest path that there can be is one that a profile takes, and one longer is what
// it takes none of the profile for: where the line is, is where the system has it.
func TestTheLongestPathStandsInAProfile(t *testing.T) {
	if err := available(); err != nil {
		t.Skipf("no sandbox-exec: %v", err)
	}
	longest := "/" + strings.Repeat("a", unix.PathMax-2)
	for p, takes := range map[string]bool{longest: true, longest + "a": false} {
		name, argv := wrap(DenySet{NoRead: []string{p}}, "/usr/bin/true", nil)
		out, err := exec.Command(name, argv...).CombinedOutput()
		if (err == nil) != takes || (validate([]string{p}) == nil) != takes {
			t.Errorf("a path of %d bytes: the system says %v %.60q, and rta %v", len(p), err, out, validate([]string{p}) == nil)
		}
	}
}

// A client makes a file as it runs, and a plugin that is running already is on a profile that
// was written before: a database that OpenCode makes for its channel is denied to that one,
// under each name that the system finds it by.
func TestADatabaseMadeWhileAPluginRunsIsKeptFromIt(t *testing.T) {
	if err := available(); err != nil {
		t.Skipf("no sandbox-exec: %v", err)
	}
	home := signedInHome(t)
	data := filepath.Join(home, ".local", "share", "opencode")
	t.Setenv("OPENCODE_DB", "own/m\u00eene (1)[a]+*.db")
	beside := []string{writeFile(t, "ordinary", data, "opencode.json"), writeFile(t, "ordinary", data, "opencode-notes_db"),
		writeFile(t, "ordinary", home, "opencode-next.db")}
	d, err := Resolve()
	if err != nil {
		t.Fatal(err)
	}
	read := func(file string) string {
		name, argv := wrap(d, "/bin/sh", []string{"-c", `cat "$1"; mv "$1" "$2" && cat "$2"`, "sh", file, filepath.Join(home, "away")})
		out, _ := exec.Command(name, argv...).CombinedOutput()
		return string(out)
	}
	for _, name := range []string{"opencode-next.db", "opencode-next.db-wal", "opencode-my.branch_2.db", "opencode.db",
		"own/m\u00eene (1)[a]+*.db", "own/m\u00eene (1)[a]+*.db-wal"} {
		file := writeFile(t, "hunter2", data, name)
		for _, at := range []string{file, filepath.Join(data, strings.ToUpper(name)), filepath.Join(dataVolume, file)} {
			if _, err := os.Stat(at); err != nil {
				continue // a file system that tells the two cases apart
			}
			if out := read(at); strings.Contains(out, "hunter2") || strings.Count(out, "not permitted") < 2 {
				t.Errorf("a confined process got %q of %s", out, at)
			}
		}
	}
	name, argv := wrap(d, "/bin/cat", beside)
	if out, err := exec.Command(name, argv...).CombinedOutput(); err != nil || string(out) != strings.Repeat("ordinary", len(beside)) {
		t.Errorf("a confined process got %q of what is beside them: %v", out, err)
	}
}

// The person's files are on a volume that macOS shows at the root as well, and the kernel has
// one name for each, the one at the root. A home directory, or a link in it, that is written by
// the volume is as any other: what is there is not read, and nothing on the way is replaced.
func TestAPathWrittenByTheVolumeItIsOnIsKeptAsAnyOther(t *testing.T) {
	if err := available(); err != nil {
		t.Skipf("no sandbox-exec: %v", err)
	}
	t.Run("as it is called", func(t *testing.T) { writtenByTheVolume(t, dataVolume) })
	t.Run("in small letters", func(t *testing.T) { writtenByTheVolume(t, strings.ToLower(dataVolume)) })
}

func writtenByTheVolume(t *testing.T, dataVolume string) {
	home := signedInHome(t)
	if _, err := os.Stat(filepath.Join(dataVolume, home)); err != nil {
		t.Skip("the temporary directory is not on the volume of the person's files")
	}
	auth := writeFile(t, "hunter2", home, "real", "codex", "auth.json")
	key := writeFile(t, "hunter2", home, "keys", "rta.txt")
	link(t, filepath.Join(dataVolume, home, "dot", "codex"), filepath.Join(home, ".codex"))
	link(t, "../real/codex", filepath.Join(home, "dot", "codex"))
	t.Setenv("RTA_KV_IDENTITY", filepath.Join(dataVolume, key))
	d, err := Resolve()
	if err != nil {
		t.Fatal(err)
	}
	for _, script := range []string{`cat "` + auth + `"`, `cat "$HOME/.codex/auth.json"`, `cat "` + key + `"`, `rm "$HOME/dot/codex"`,
		`mv "$HOME/dot" "$HOME/away"`, `mv "$HOME/keys" "$HOME/away" && cat "$HOME/away/rta.txt"`} {
		name, argv := wrap(d, "/bin/sh", []string{"-c", script})
		if out, err := exec.Command(name, argv...).CombinedOutput(); err == nil || !strings.Contains(string(out), "not permitted") {
			t.Errorf("a confined plugin was let run %s: %s", script, out)
		}
	}
	// What the root does not show, and where it has another directory of that name.
	for _, only := range []string{filepath.Join(dataVolume, "nothing", "there"), filepath.Join(dataVolume, "usr", "nothing")} {
		if at, _ := (looked{}).follow(only); at != only {
			t.Errorf("%s, which only the volume has, is said to be at %s", only, at)
		}
	}
}

// macOS finds a file by more names than its own, and what is refused under that is refused
// under each: in another case, and on the volume the person's files are on.
func TestAPathIsRefusedUnderEveryNameThatTheSystemFindsItBy(t *testing.T) {
	home := signedInHome(t)
	auth := writeFile(t, "x", home, ".codex", "auth.json")
	keys := filepath.Dir(writeFile(t, "x", home, ".ssh", "known_hosts"))
	own := writeFile(t, "x", home, ".config", "rta", "config.yaml")
	ordinary := writeFile(t, "x", home, "certs", "ca.crt")
	if _, err := os.Stat(filepath.Join(home, ".CODEX")); err != nil {
		t.Skip("this file system tells the two cases apart")
	}
	for _, p := range []string{
		filepath.Join(home, ".codex", "AUTH.json"), filepath.Join(home, ".CODEX", "auth.json"), filepath.Join(dataVolume, auth),
		filepath.Join(home, ".SSH"), filepath.Join(home, ".Ssh", "known_hosts"), filepath.Join(dataVolume, keys),
		filepath.Join(home, ".config", "RTA"), filepath.Join(dataVolume, own),
		strings.ToUpper(home), filepath.Join(dataVolume, home), filepath.Join(dataVolume, filepath.Dir(home)), dataVolume, "/System",
	} {
		if got, verr := CheckPath(p); verr == nil || verr.Code != "plugin.access.path" || strings.Contains(verr.Message, "is not there") {
			t.Errorf("%s may be named for a plugin, as %s: %v", p, got, verr)
		}
	}
	for _, p := range []string{ordinary, filepath.Join(home, "CERTS"), filepath.Join(dataVolume, ordinary), filepath.Join(home, ".codex")} {
		if _, verr := CheckPath(p); verr != nil {
			t.Errorf("%s may not be named for a plugin: %v", p, verr)
		}
	}
}
