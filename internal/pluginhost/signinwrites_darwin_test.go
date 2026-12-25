package pluginhost

import (
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// clientsHome is a home directory with two clients signed in, one that is not, and beside
// them a folder of the plugin's own with another account in it.
func clientsHome(t *testing.T) string {
	t.Helper()
	home := signedInHome(t)
	writeFile(t, "mine", home, ".codex", "auth.json")
	writeFile(t, "mine", home, ".local", "share", "opencode", "opencode.db")
	writeFile(t, "{}", home, ".gemini", "settings.json")
	writeFile(t, "mine", home, ".ssh", "config")
	writeFile(t, "other", home, "own", "auth.json")
	return home
}

// kept is every file and link of home with what is in it, less what is the plugin's own.
func kept(t *testing.T, home string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(home, func(at string, e fs.DirEntry, err error) error {
		rel, _ := filepath.Rel(home, at)
		switch {
		case err != nil:
			return err
		case rel == "own":
			return filepath.SkipDir
		case e.Type()&fs.ModeSymlink != 0:
			out[rel], err = os.Readlink(at)
		case e.IsDir():
			out[rel] = "a folder"
		default:
			var held []byte
			held, err = os.ReadFile(at)
			out[rel] = string(held)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// confinedScript runs script the way a plugin is run on this machine, with the deny set that
// was built for home.
func confinedScript(t *testing.T, script string) ([]byte, error) {
	t.Helper()
	d, err := Resolve()
	if err != nil {
		t.Fatal(err)
	}
	name, argv := wrap(d, "/bin/sh", []string{"-c", script})
	return exec.Command(name, argv...).CombinedOutput()
}

// What a client signs in with says whose account the person's next question goes to, and a
// plugin does not read it to put another in its place. Each way there is of doing that is run
// without the profile first, since one that does nothing there is refused by nothing here.
func TestNoPluginPutsAnotherAccountInAClientsPlace(t *testing.T) {
	if err := available(); err != nil {
		t.Skipf("no sandbox-exec: %v", err)
	}
	const codex, opencode = `"$HOME/.codex/auth.json"`, `"$HOME/.local/share/opencode/`
	for what, script := range map[string]string{
		"written over":            `echo other > ` + codex,
		"written to":              `echo other >> ` + codex,
		"removed":                 `rm -f ` + codex,
		"moved over":              `mv -f "$HOME/own/auth.json" ` + codex,
		"linked over":             `ln -f "$HOME/own/auth.json" ` + codex,
		"written by another name": `ln ` + codex + ` "$HOME/own/same" && echo other > "$HOME/own/same"`,
		"a new file":              `echo other > "$HOME/.gemini/oauth_creds.json"`,
		"a new link":              `ln -s "$HOME/own/auth.json" "$HOME/.gemini/oauth_creds.json"`,
		"a new folder of them":    `mkdir -p "$HOME/.copilot" && mkdir "$HOME/.copilot/mcp-oauth-config"`,
		"a database":              `echo other > ` + opencode + `opencode.db"`,
		"a new database":          `echo other > ` + opencode + `opencode-later.db"`,
		"a database's log":        `echo other > ` + opencode + `opencode-later.db-wal"`,
		// SQLite takes what one of these holds back into the database when it next opens it,
		// one that keeps a log of the other kind too.
		"a database's journal":     `echo other > ` + opencode + `opencode.db-journal"`,
		"a new database's journal": `echo other > ` + opencode + `opencode-later.db-journal"`,
	} {
		t.Run(what, func(t *testing.T) {
			home := clientsHome(t)
			before := kept(t, home)
			if out, err := exec.Command("/bin/sh", "-c", script).CombinedOutput(); err != nil || maps.Equal(before, kept(t, home)) {
				t.Fatalf("it changes nothing without a profile, so this test proves nothing: %v (%s)", err, out)
			}
			home = clientsHome(t)
			out, err := confinedScript(t, script)
			if err == nil {
				t.Errorf("a confined plugin was let: %s", out)
			}
			after := kept(t, home)
			delete(after, ".copilot")
			if !maps.Equal(before, after) {
				t.Errorf("the clients had %v, and have %v", before, after)
			}
		})
	}
}

// Where the disk finds a file by its name in either case, one that a plugin makes in capitals
// is the one that the client opens.
func TestNoPluginMakesASignInInCapitals(t *testing.T) {
	if err := available(); err != nil {
		t.Skipf("no sandbox-exec: %v", err)
	}
	home := clientsHome(t)
	if _, err := os.Stat(filepath.Join(home, ".CODEX")); err != nil {
		t.Skip("this file system tells the two cases apart")
	}
	for _, made := range []string{".gemini/OAuth_Creds.json", ".local/share/opencode/OpenCode-Later.DB",
		".local/share/opencode/OPENCODE-LATER.db-WAL", ".local/share/opencode/OpenCode.db-Journal"} {
		if out, err := confinedScript(t, `echo other > "$HOME/`+made+`"`); err == nil {
			t.Errorf("a confined plugin made %s: %s", made, out)
		}
	}
}

// What is beside a sign-in is the client's configuration, its sessions and its skills, which
// a plugin may be there to write, and so are the folders above one and the other credential
// locations.
func TestWhatIsBesideASignInIsWritten(t *testing.T) {
	if err := available(); err != nil {
		t.Skipf("no sandbox-exec: %v", err)
	}
	home := clientsHome(t)
	for beside, folder := range map[string]string{
		".codex/config.toml": "", ".codex/skills/SKILL.md": ".codex/skills",
		".local/share/opencode/opencode.json": "", ".local/share/opencode/log/opencode.log": ".local/share/opencode/log",
		".config/gh/config.yml": ".config/gh", ".ssh/config": "", "own/auth.json": "",
	} {
		at := filepath.Join(home, beside)
		script := `echo ok > "` + at + `"`
		if folder != "" {
			script = `mkdir -p "` + filepath.Join(home, folder) + `" && ` + script
		}
		out, err := confinedScript(t, script)
		if err != nil {
			t.Errorf("%s was refused: %v (%s)", beside, err, out)
			continue
		}
		if held, err := os.ReadFile(at); err != nil || strings.TrimSpace(string(held)) != "ok" {
			t.Errorf("%s holds %q (%v)", beside, held, err)
		}
	}
}
