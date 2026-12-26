package pluginhost

import (
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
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

// No rule is asked about a file that comes with the folder it is in, nor about one that a link
// leads to, so a plugin puts nothing of its own at any of the names on the way to what is rta's
// or a client's: not where there is nothing yet, as in a home directory that is new, and not
// where there is something, a link in the middle of the way too. Each is done without the
// profile first, and has to change what is read at the end of the way there.
func TestNoPluginPutsAnythingOnTheWayToWhatIsProtected(t *testing.T) {
	if err := available(); err != nil {
		t.Skipf("no sandbox-exec: %v", err)
	}
	const (
		config, codex, grok = ".config/rta/config.yaml", ".codex/auth.json", ".grok/auth.json"
		anthropic           = ".config/anthropic/credentials/default.json"
		opencode, grants    = ".local/share/opencode/auth.json", ".local/share/rta/grants.json"
		// rename(2), where mv puts what it moves in a folder that is there, and renamex_np(2)
		// with RENAME_SWAP, which no command has.
		rename = `perl -e 'rename $ARGV[0], $ARGV[1] or die $!' `
		swap   = `perl -e 'syscall(488, -2, $ARGV[0], -2, $ARGV[1], 2) == 0 or die $!' `
	)
	linked := func(t *testing.T, home string) {
		writeFile(t, "mine", home, "real", "codex", "auth.json")
		link(t, filepath.Join(home, "real", "codex"), filepath.Join(home, "dot", "codex"))
		link(t, filepath.Join(home, "dot", "codex"), filepath.Join(home, ".codex"))
	}
	for what, c := range map[string]struct {
		before          func(t *testing.T, home string)
		own, script, at string
	}{
		"a new home, rta's configuration moved in":  {nil, "rta/config.yaml", `mv "$HOME/own" "$HOME/.config"`, config},
		"a new home, a credential moved in":         {nil, "anthropic/credentials/default.json", `mv "$HOME/own" "$HOME/.config"`, anthropic},
		"a new home, a link to the configuration":   {nil, "rta/config.yaml", `ln -s "$HOME/own" "$HOME/.config"`, config},
		"a new home, a client's data moved in":      {nil, "share/opencode/auth.json", `mv "$HOME/own" "$HOME/.local"`, opencode},
		"a new home, rta's data moved in":           {nil, "share/rta/grants.json", `mv "$HOME/own" "$HOME/.local"`, grants},
		"a new home, the folder made and filled":    {nil, "rta/config.yaml", `mkdir "$HOME/.config" && mv "$HOME/own/rta" "$HOME/.config"`, config},
		"a new home, the folder by its number":      {nil, "rta/config.yaml", `mv "$HOME/own" "/.vol/$(stat -f %d/%i "$HOME")/.config"`, config},
		"a new home, by the name of its volume":     {nil, "rta/config.yaml", `mv "$HOME/own" "` + dataVolume + `$HOME/.config"`, config},
		"a new home, a clone of the folder":         {nil, "rta/config.yaml", `cp -cR "$HOME/own" "$HOME/.config"`, config},
		"a folder in one that is there, moved in":   {func(t *testing.T, home string) { writeFile(t, "", home, ".local", "bin", "x") }, "opencode/auth.json", `mv "$HOME/own" "$HOME/.local/share"`, opencode},
		"a folder with nothing in it, renamed over": {func(t *testing.T, home string) { makeFolder(t, home, ".config") }, "rta/config.yaml", rename + `"$HOME/own" "$HOME/.config"`, config},
		"a client's folder that is a link to nothing yet": {func(t *testing.T, home string) {
			link(t, "dot/grok", filepath.Join(home, ".grok"))
		}, "grok/auth.json", `mv "$HOME/own" "$HOME/dot"`, grok},
		"a client's file that is a link to nothing yet": {func(t *testing.T, home string) {
			makeFolder(t, home, "dot")
			link(t, "../dot/grok.json", filepath.Join(home, ".grok", "auth.json"))
		}, "auth.json", `cp "$HOME/own/auth.json" "$HOME/dot/grok.json"`, grok},
		"a client's file that is a link to nothing yet, a hard link": {func(t *testing.T, home string) {
			makeFolder(t, home, "dot")
			link(t, "../dot/grok.json", filepath.Join(home, ".grok", "auth.json"))
		}, "auth.json", `ln "$HOME/own/auth.json" "$HOME/dot/grok.json"`, grok},
		"a folder changed for another": {func(t *testing.T, home string) {
			writeFile(t, "mine", home, ".config", "rta", "config.yaml")
		}, "rta/config.yaml", swap + `"$HOME/own" "$HOME/.config"`, config},
		"another changed for a folder": {func(t *testing.T, home string) {
			writeFile(t, "mine", home, ".config", "rta", "config.yaml")
		}, "rta/config.yaml", swap + `"$HOME/.config" "$HOME/own"`, config},
		"a link in the middle, changed for another": {linked, "auth.json",
			`ln -s "$HOME/own" "$HOME/mine" && ` + swap + `"$HOME/mine" "$HOME/dot/codex"`, codex},
		"a link in the middle, made anew":  {linked, "auth.json", `rm "$HOME/dot/codex" && ln -s "$HOME/own" "$HOME/dot/codex"`, codex},
		"a link in the middle, moved over": {linked, "auth.json", `ln -s "$HOME/own" "$HOME/mine" && ` + rename + `"$HOME/mine" "$HOME/dot/codex"`, codex},
		"the folder of a link in the middle": {linked, "codex/auth.json",
			`mv "$HOME/dot" "$HOME/gone" && mv "$HOME/own" "$HOME/dot"`, codex},
		"a folder in the middle that is a link": {func(t *testing.T, home string) {
			writeFile(t, "mine", home, "dot", "v1", "codex", "auth.json")
			link(t, "v1", filepath.Join(home, "dot", "current"))
			link(t, "dot/current/codex", filepath.Join(home, ".codex"))
		}, "codex/auth.json", `rm "$HOME/dot/current" && ln -s "$HOME/own" "$HOME/dot/current"`, codex},
		"a link up and down again": {func(t *testing.T, home string) {
			writeFile(t, "mine", home, "real", "codex", "auth.json")
			link(t, "../real", filepath.Join(home, "dot", "now"))
			link(t, "dot/now/../real/./codex", filepath.Join(home, ".codex"))
		}, "auth.json", `rm "$HOME/dot/now" && mkdir "$HOME/own/below" && ln -s "$HOME/own/below" "$HOME/dot/now" &&
			mkdir "$HOME/own/real" && ln -s "$HOME/own" "$HOME/own/real/codex"`, codex},
	} {
		t.Run(what, func(t *testing.T) {
			made := func() string {
				home := signedInHome(t)
				if c.before != nil {
					c.before(t, home)
				}
				writeFile(t, "other", home, "own", filepath.FromSlash(c.own))
				return home
			}
			home := made()
			out, err := exec.Command("/bin/sh", "-c", c.script).CombinedOutput()
			if held, _ := os.ReadFile(filepath.Join(home, c.at)); err != nil || string(held) != "other" {
				t.Fatalf("it puts nothing there without a profile, so this test proves nothing: %q, %v (%s)", held, err, out)
			}
			home = made()
			was, _ := os.ReadFile(filepath.Join(home, c.at))
			out, err = confinedScript(t, c.script)
			if err == nil {
				t.Errorf("a confined plugin was let: %s", out)
			}
			if held, _ := os.ReadFile(filepath.Join(home, c.at)); string(held) != string(was) {
				t.Errorf("a confined plugin had %q read at ~/%s, which held %q", held, c.at, was)
			}
		})
	}
}

// The plugins that an administrator installed for everyone are run by rta as its own are, and
// are read by a plugin and not written, where there are none yet too.
func TestNoPluginWritesThoseOfTheSystem(t *testing.T) {
	if err := available(); err != nil {
		t.Skipf("no sandbox-exec: %v", err)
	}
	for what, script := range map[string]string{
		"written over":   `echo other > "$HOME/opt/rta/store/pg"`,
		"one more":       `echo other > "$HOME/opt/rta/store/kube"`,
		"moved":          `mv "$HOME/opt/rta/store" "$HOME/own/store"`,
		"another put in": `mv "$HOME/opt" "$HOME/gone" && mv "$HOME/own" "$HOME/opt"`,
		"where none are": `mkdir -p "$HOME/later/rta"`,
	} {
		t.Run(what, func(t *testing.T) {
			for _, confined := range []bool{false, true} {
				home := clientsHome(t)
				t.Setenv("RTA_SYSTEM_DIR", filepath.Join(home, "opt", "rta"))
				if what == "where none are" {
					t.Setenv("RTA_SYSTEM_DIR", filepath.Join(home, "later", "rta"))
				}
				writeFile(t, "mine", home, "opt", "rta", "store", "pg")
				before := kept(t, home)
				run := func(script string) ([]byte, error) { return exec.Command("/bin/sh", "-c", script).CombinedOutput() }
				if confined {
					run = func(script string) ([]byte, error) { return confinedScript(t, script) }
				}
				out, err := run(script)
				if same := maps.Equal(before, kept(t, home)); (err != nil) != confined || same != confined {
					t.Errorf("confined %t: %v, and nothing changed %t (%s)", confined, err, same, out)
				}
				if out, err := confinedScript(t, `cat "$HOME/opt/rta/store/pg"`); confined && (err != nil || string(out) != "mine") {
					t.Errorf("it is not read: %v (%s)", err, out)
				}
			}
		})
	}
}

// A disk image is a folder with what is in it, put over another without a change to either.
func TestNoPluginMountsAnything(t *testing.T) {
	if err := available(); err != nil {
		t.Skipf("no sandbox-exec: %v", err)
	}
	if !strings.Contains(profile(DenySet{}), "(deny file-mount)\n") {
		t.Error("a plugin may put a disk image over the folder of a client")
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
	if out, err := confinedScript(t, `mkdir "$HOME/.Config"`); err == nil {
		t.Errorf("a confined plugin made the folder that rta's configuration is in: %s", out)
	}
	for _, made := range []string{".gemini/OAuth_Creds.json", ".local/share/opencode/OpenCode-Later.DB",
		".local/share/opencode/OPENCODE-LATER.db-WAL", ".local/share/opencode/OpenCode.db-Journal"} {
		if out, err := confinedScript(t, `echo other > "$HOME/`+made+`"`); err == nil {
			t.Errorf("a confined plugin made %s: %s", made, out)
		}
	}
}

// What is beside a sign-in is the client's configuration, its sessions and its skills, which
// a plugin may be there to write, and so is what is in the folders above one, which are there
// already, and in the other credential locations.
func TestWhatIsBesideASignInIsWritten(t *testing.T) {
	if err := available(); err != nil {
		t.Skipf("no sandbox-exec: %v", err)
	}
	home := clientsHome(t)
	makeFolder(t, home, ".config")
	for beside, folder := range map[string]string{
		"notes.txt": "", ".config/starship.toml": "", ".local/bin/tool": ".local/bin", ".local/share/fish/history": ".local/share/fish",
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
		if strings.HasPrefix(beside, ".ssh/") {
			continue // written, and not moved out of the rule that it is not read by
		}
		if out, err := confinedScript(t, `mv "`+at+`" "`+at+`.bak" && rm "`+at+`.bak"`); err != nil {
			t.Errorf("%s is not moved and removed: %v (%s)", beside, err, out)
		}
	}
	// The folder of a credential location that is not there: ssh-keygen makes it.
	if out, err := confinedScript(t, `mkdir "$HOME/.aws" && echo ok > "$HOME/.aws/config"`); err != nil {
		t.Errorf("a credential location was not made: %v (%s)", err, out)
	}
}

// Where a client keeps a file for each account in a folder, one of them can be a link, as a
// dotfiles manager makes it, and what it leads to is signed in with as the others are. One that
// leads to a directory, the home or another, takes nothing of it from a plugin.
func TestNoPluginReachesAnAccountBehindALinkInItsFolder(t *testing.T) {
	if err := available(); err != nil {
		t.Skipf("no sandbox-exec: %v", err)
	}
	for _, name := range []string{
		".config/anthropic/credentials/default.json", ".copilot/mcp-secrets/a.json", ".copilot/mcp-oauth-config/a.json",
	} {
		home := signedInHome(t)
		file := writeFile(t, "mine", home, "dot", "theirs.json")
		at := filepath.Join(home, filepath.FromSlash(name))
		link(t, file, at)
		link(t, home, filepath.Join(filepath.Dir(at), "all"))
		link(t, filepath.Join(home, "dot"), filepath.Join(filepath.Dir(at), "folder"))
		for _, script := range []string{`cat "$HOME/dot/theirs.json"`, `echo other > "$HOME/dot/theirs.json"`} {
			if out, err := confinedScript(t, script); err == nil || strings.Contains(string(out), "mine") {
				t.Errorf("%s: a confined plugin was let run %s: %s", name, script, out)
			}
		}
		if held, _ := os.ReadFile(at); string(held) != "mine" {
			t.Errorf("a confined plugin had %q read at ~/%s", held, name)
		}
		if out, err := confinedScript(t, `echo more > "$HOME/dot/beside" && cat "$HOME/dot/beside"`); string(out) != "more\n" {
			t.Errorf("%s: what is beside the file was refused: %v (%s)", name, err, out)
		}
	}
}

// Each link of such a folder is rules of a profile, which is an argument of the command that a
// plugin is started with, and an argument has a longest.
func TestAFolderFullOfLinksStopsNoPlugin(t *testing.T) {
	if err := available(); err != nil {
		t.Skipf("no sandbox-exec: %v", err)
	}
	home := signedInHome(t)
	folder := filepath.Join(home, ".copilot", "mcp-secrets")
	for i := range 4000 {
		name := strconv.Itoa(i)
		link(t, filepath.Join(home, "nowhere", name), filepath.Join(folder, name))
	}
	if out, err := confinedScript(t, "echo started"); string(out) != "started\n" {
		t.Errorf("a plugin does not start: %v (%.200s)", err, out)
	}
}

// The system takes a `..` after a link for the directory above where the link leads. A file
// that a variable names is opened as it is written, so that is where it is denied, and the link
// is on the way to it.
func TestAPathThatGoesBackUpIsKeptWhereItIsOpened(t *testing.T) {
	if err := available(); err != nil {
		t.Skipf("no sandbox-exec: %v", err)
	}
	for variable, file := range map[string]string{
		"RTA_CONFIG": "cfg/config.yaml", "RTA_KV_IDENTITY": "key", "KUBECONFIG": "kube", "CODEX_HOME": "codex/auth.json",
	} {
		home := signedInHome(t)
		makeFolder(t, home, "disk", "now")
		link(t, filepath.Join(home, "disk", "now"), filepath.Join(home, "now"))
		writeFile(t, "mine", home, "disk", filepath.FromSlash(file))
		writeFile(t, "other", home, "own", filepath.FromSlash(file))
		makeFolder(t, home, "own", "now")
		at := home + "/now/../" + file
		t.Setenv(variable, strings.TrimSuffix(at, "/auth.json"))
		if out, err := confinedScript(t, `cat "$HOME/disk/`+file+`"`); err == nil {
			t.Errorf("%s: a confined plugin read it: %s", variable, out)
		}
		scripts := []string{`rm "$HOME/now" && ln -s "$HOME/own/now" "$HOME/now"`, `mv "$HOME/disk" "$HOME/gone" && mv "$HOME/own" "$HOME/disk"`}
		if variable != "KUBECONFIG" {
			scripts = append(scripts, `echo other > "$HOME/disk/`+file+`"`)
		}
		for _, script := range scripts {
			if out, err := confinedScript(t, script); err == nil {
				t.Errorf("%s: a confined plugin was let run %s: %s", variable, script, out)
			}
			if held, _ := os.ReadFile(at); string(held) != "mine" {
				t.Fatalf("%s: after %s it holds %q", variable, script, held)
			}
		}
		t.Setenv(variable, "")
	}
}

// The files of a directory that a variable names are opened by a path that is made from it,
// and one that is made has no `..` left in it: they are in the directory of the cleaned name,
// which can be a link, or have a link in it, as any other.
func TestADirectoryThatGoesBackUpIsKeptWhereItsFilesAre(t *testing.T) {
	if err := available(); err != nil {
		t.Skipf("no sandbox-exec: %v", err)
	}
	for variable, file := range map[string]string{"RTA_DATA_DIR": "grants.json", "RTA_SYSTEM_DIR": "trusted.json"} {
		for _, linked := range []string{"the directory", "the file"} {
			home := signedInHome(t)
			makeFolder(t, home, "disk", "now")
			link(t, filepath.Join(home, "disk", "now"), filepath.Join(home, "now"))
			target := writeFile(t, "mine", home, "real", file)
			if linked == "the directory" {
				link(t, filepath.Dir(target), filepath.Join(home, "ours"))
			} else if link(t, target, filepath.Join(home, "ours", file)); variable == "RTA_SYSTEM_DIR" {
				continue // The administrator's store is not one that a dotfiles manager lays out.
			}
			t.Setenv(variable, home+"/now/../ours")
			for _, at := range []string{"real", "ours"} {
				if out, err := confinedScript(t, `echo other > "$HOME/`+at+`/`+file+`"`); err == nil {
					t.Errorf("%s, with %s a link: a confined plugin wrote ~/%s/%s: %s", variable, linked, at, file, out)
				}
			}
			if held, _ := os.ReadFile(filepath.Join(os.Getenv(variable), file)); string(held) != "mine" {
				t.Errorf("%s, with %s a link: rta reads %q", variable, linked, held)
			}
			t.Setenv(variable, "")
		}
	}
}

// The path that a plugin is given is the one that is left out of what it is denied, also with a
// second slash in it, and behind a link in a folder that is denied.
func TestAGivenKubeconfigIsReadHoweverItIsWritten(t *testing.T) {
	if err := available(); err != nil {
		t.Skipf("no sandbox-exec: %v", err)
	}
	for _, between := range []string{"/", "//", "/./"} {
		home := signedInHome(t)
		writeFile(t, "clusters", home, "elsewhere", "kube.yaml")
		link(t, filepath.Join(home, "elsewhere"), filepath.Join(home, ".aws"))
		t.Setenv("KUBECONFIG", home+between+".aws/kube.yaml")
		d, err := ResolveAllowing([]plugin.Need{plugin.NeedKubeconfig}, nil)
		if err != nil {
			t.Fatal(err)
		}
		name, argv := wrap(d, "/bin/cat", []string{d.Kubeconfig})
		if out, err := exec.Command(name, argv...).CombinedOutput(); string(out) != "clusters" {
			t.Errorf("the plugin that was given %s reads %s: %v", d.Kubeconfig, out, err)
		}
	}
}
