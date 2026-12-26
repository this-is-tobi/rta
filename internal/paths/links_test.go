package paths_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/pathguard"
	"github.com/this-is-tobi/rta/internal/paths"
	"github.com/this-is-tobi/rta/internal/pluginhost"
	"github.com/this-is-tobi/rta/pkg/view"
)

// laidOut makes what each line says under home: `a -> b` a link at a to b, a
// directory where the line ends in a slash, and a file otherwise.
func laidOut(t *testing.T, home string, lines ...string) {
	t.Helper()
	for _, line := range lines {
		at, to, link := strings.Cut(line, " -> ")
		dir := strings.HasSuffix(at, "/")
		at = filepath.Join(home, at)
		if err := os.MkdirAll(filepath.Dir(at), 0o700); err != nil {
			t.Fatal(err)
		}
		var err error
		switch {
		case link:
			err = os.Symlink(filepath.Join(home, to), at)
		case dir:
			err = os.Mkdir(at, 0o700)
		default:
			// What a configuration file may hold: on Linux the deny set reads it for confine.
			err = os.WriteFile(at, []byte("{}\n"), 0o600)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
}

// refused is whether err is the gate's refusal of rta's own state.
func refused(err *view.Error) bool { return err != nil && err.Code == "core.mcp.path.protected" }

// **A dotfiles repository is outside the directory that is denied.** stow,
// chezmoi and home-manager keep ~/.config/rta/config.yaml, or a drop-in of it,
// or all of config.d, as a link into a repository, and the directory was
// denied while the file rta reads and obeys was not: a plugin wrote it, and so
// did an agent whose server was rooted at the home. Each is denied to both
// where it leads, and what is beside it in the repository is not.
func TestWhatRtaReadsThroughALinkIsDeniedWhereItLeads(t *testing.T) {
	const own, dot = ".config/rta/", "dotfiles/rta/"
	for name, c := range map[string]struct {
		config     string
		laid       []string
		kept, open []string
	}{
		"each file": {
			laid: []string{
				own + "config.yaml -> " + dot + "config.yaml", own + "policy.yaml -> " + dot + "policy.yaml",
				own + "remotes.yaml -> " + dot + "remotes.yaml", own + "kv.identity -> " + dot + "key",
				own + "kv-exposed.identity -> " + dot + "exposed",
				dot + "config.yaml", dot + "policy.yaml", dot + "remotes.yaml", dot + "key", dot + "exposed", dot + "README.md",
			},
			kept: []string{dot + "config.yaml", dot + "policy.yaml", dot + "remotes.yaml", dot + "key", dot + "exposed"},
			open: []string{dot + "README.md", dot + "config.d/prod.yaml"},
		},
		"all of config.d": {
			laid: []string{own + "config.d -> " + dot + "drop-ins", dot + "drop-ins/prod.yaml", dot + "README.md"},
			kept: []string{dot + "drop-ins", dot + "drop-ins/prod.yaml", dot + "drop-ins/not-there-yet.yaml"},
			open: []string{dot + "README.md"},
		},
		"one drop-in of several": {
			laid: []string{
				own + "config.d/10-here.yaml", own + "config.d/20-prod.yaml -> " + dot + "prod.yaml",
				own + "config.d/30-team.yml -> work/team.yml", dot + "prod.yaml", dot + "dev.yaml", "work/team.yml",
			},
			kept: []string{dot + "prod.yaml", "work/team.yml"},
			open: []string{dot + "dev.yaml"},
		},
		"a drop-in that is a link in a config.d that is one": {
			laid: []string{
				own + "config.d -> " + dot + "config.d", dot + "config.d/prod.yaml -> work/prod.yaml",
				"work/prod.yaml", "work/notes.txt",
			},
			kept: []string{dot + "config.d", "work/prod.yaml"},
			open: []string{"work/notes.txt"},
		},
		"a link to a link": {
			laid: []string{
				own + "config.yaml -> " + dot + "config.yaml", dot + "config.yaml -> work/config.yaml",
				own + "config.d -> " + dot + "config.d", dot + "config.d -> work/config.d",
				"work/config.yaml", "work/config.d/prod.yaml", "work/notes.txt",
			},
			kept: []string{"work/config.yaml", "work/config.d", "work/config.d/prod.yaml"},
			open: []string{"work/notes.txt"},
		},
		"the file RTA_CONFIG names, and what is beside it": {
			config: "project/mine.yaml",
			laid: []string{
				"project/mine.yaml -> " + dot + "config.yaml", "project/remotes.yaml -> " + dot + "remotes.yaml",
				"project/mine.d/prod.yaml -> " + dot + "prod.yaml",
				dot + "config.yaml", dot + "remotes.yaml", dot + "prod.yaml", dot + "README.md",
			},
			kept: []string{dot + "config.yaml", dot + "remotes.yaml", dot + "prod.yaml"},
			open: []string{dot + "README.md"},
		},
		"the data directory's files": {
			laid: []string{
				"data/grants.key -> synced/grants.key", "data/agent-log.jsonl -> synced/record", "data/recent.json",
				"synced/grants.key", "synced/record", "synced/notes.txt",
			},
			kept: []string{"synced/grants.key", "synced/record"},
			open: []string{"synced/notes.txt"},
		},
		"what rta does not read": {
			laid: []string{
				own + "config.d/README -> work/readme", own + "config.d/.prod.yaml -> work/hidden.yaml",
				own + "config.d/prod.yaml~ -> work/prod.yaml", own + "config.d/dir.yaml -> work", own + "policy.yaml -> work",
				"data/plugins -> work", "work/readme", "work/hidden.yaml", "work/prod.yaml",
			},
			open: []string{"work", "work/readme", "work/hidden.yaml", "work/prod.yaml"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			home := machine(t)
			laidOut(t, home, c.laid...)
			if c.config != "" {
				t.Setenv("RTA_CONFIG", filepath.Join(home, c.config))
			}
			deny, err := pluginhost.Resolve()
			if err != nil {
				t.Fatal(err)
			}
			g, err := pathguard.New(home)
			if err != nil {
				t.Fatal(err)
			}
			denied := func(p string) bool {
				return slices.ContainsFunc(deny.NoAccess, func(d string) bool { return p == d || strings.HasPrefix(p, d+"/") })
			}
			for _, f := range c.kept {
				at := filepath.Join(home, f)
				if !denied(at) {
					t.Errorf("%s is not denied read+write to a confined plugin: %v", f, deny.NoAccess)
				}
				if _, verr := g.Check("path", at); !refused(verr) {
					t.Errorf("%s was allowed to a path argument (%v)", f, verr)
				}
			}
			for _, f := range c.open {
				at := filepath.Join(home, f)
				if denied(at) {
					t.Errorf("%s is denied to a confined plugin: %v", f, deny.NoAccess)
				}
				if _, verr := g.Check("path", at); verr != nil {
					t.Errorf("%s was refused to a path argument: %v", f, verr)
				}
			}
		})
	}
}

// What a link leads to and is not there is what rta reads once somebody has
// made it. The name of it is the filesystem's to judge, and on a volume that
// takes capitals for small letters another spelling makes the same file.
func TestALinkToNothingKeepsWhatWouldBeMadeThere(t *testing.T) {
	home := machine(t)
	laidOut(t, home,
		".config/rta/config.yaml -> dotfiles/new/config.yaml", ".config/rta/config.d/prod.yaml -> dotfiles/prod.yaml",
		"dotfiles/README.md")
	g, err := pathguard.New(home)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"dotfiles/new/config.yaml", "dotfiles/prod.yaml", "dotfiles/New/CONFIG.yaml", "dotfiles/Prod.yaml"} {
		if _, verr := g.Check("path", filepath.Join(home, f)); !refused(verr) {
			t.Errorf("%s was allowed to a path argument (%v)", f, verr)
		}
	}
	for _, f := range []string{"dotfiles/README.md", "dotfiles/new", "dotfiles/new/config.yaml.md", "dotfiles/dev.yaml"} {
		if _, verr := g.Check("path", filepath.Join(home, f)); verr != nil {
			t.Errorf("%s was refused to a path argument: %v", f, verr)
		}
	}

	own := paths.OwnFiles()
	for _, f := range []string{"config.yaml", "config.d/prod.yaml"} {
		if at := filepath.Join(home, ".config", "rta", f); !has(own, at) {
			t.Errorf("%s, a link to nothing, is not among the files of rta's own: %v", at, own)
		}
	}
	laidOut(t, home, "elsewhere/")
	if err := os.RemoveAll(filepath.Join(home, ".config", "rta", "config.d")); err != nil {
		t.Fatal(err)
	}
	laidOut(t, home, ".config/rta/config.d -> elsewhere/config.d")
	if own := paths.OwnFiles(); !has(own, filepath.Join(home, ".config", "rta", "config.d")) {
		t.Errorf("a config.d that leads to nothing is not among the files of rta's own: %v", own)
	}
}

// A config.d that leads to the home directory would make every file in it rta's by
// the rule for a config.d, and a denial of that is a plugin that starts nowhere and
// a server that answers for no path; and the repository that RTA_CONFIG names a file
// of can hold such a link itself. Left out of the denial, each file that a plugin or
// a caller made there would be configuration, so nothing of it is read, and rta says
// why. HOME is a link here, and what is above it is above where it leads.
func TestADropInDirectoryOfMoreThanDropInsIsNeitherReadNorDenied(t *testing.T) {
	for name, c := range map[string]struct {
		config, dropIns, to string
		read                bool
	}{
		"the home":                    {"", ".config/rta/config.d", "", false},
		"the directory above it":      {"", ".config/rta/config.d", "..", false},
		"the home, beside RTA_CONFIG": {"project/mine.yaml", "project/mine.d", "", false},
		"the home, from elsewhere":    {"../project/mine.yaml", "../project/mine.d", "", false},
		"the project itself":          {"project/mine.yaml", "project/mine.d", "project", false},
		"through another link":        {"project/mine.yaml", "project/mine.d", "again", false},
		"a directory beside them":     {"project/mine.yaml", "project/mine.d", "work", true},
	} {
		t.Run(name, func(t *testing.T) {
			top := machine(t)
			home := filepath.Join(top, "volume", "someone")
			laidOut(t, top, "me -> volume/someone", "volume/someone/")
			t.Setenv("HOME", filepath.Join(top, "me"))
			laidOut(t, home, "again -> project", c.dropIns+" -> "+c.to, "project/mine.yaml", "../project/mine.yaml", "a.yaml", "work/b.yaml", "notes.txt")
			if c.config != "" {
				t.Setenv("RTA_CONFIG", filepath.Join(home, c.config))
			}
			_, err := config.LoadFile()
			var verr *view.Error
			if refused := errors.As(err, &verr) && verr.Code == "config.dropins.place"; refused == c.read {
				t.Errorf("the configuration was read: %v (%v), want %v", !refused, err, c.read)
			}
			if own := paths.OwnFiles(); has(own, filepath.Join(home, c.dropIns)) != c.read {
				t.Errorf("the files of rta's own are %v, want %s among them: %v", own, c.dropIns, c.read)
			}
			g, err := pathguard.New(top)
			if err != nil {
				t.Fatal(err)
			}
			for f, kept := range map[string]bool{"notes.txt": false, "a.yaml": false, "work/b.yaml": c.read} {
				if _, verr := g.Check("path", filepath.Join(home, f)); refused(verr) != kept {
					t.Errorf("%s was refused to a path argument: %v, want %v", f, verr, kept)
				}
			}
		})
	}
}

// Every link that is followed is a rule of the profile a plugin is started with, and a link to
// a directory would take all that is in it from every plugin.
func TestTheLinksOfADirectoryThatAreFollowed(t *testing.T) {
	home := machine(t)
	laidOut(t, home, "work/", "in/a -> work", "in/b -> work/file", "in/c -> nowhere/yet", "in/d", "in/e/", "work/file", "in/f -> in/f")
	var want []string
	for _, name := range []string{"b", "c", "f"} {
		want = append(want, filepath.Join(home, "in", name))
	}
	if got := paths.LinkedFiles(filepath.Join(home, "in"), nil); !slices.Equal(got, want) {
		t.Errorf("the links that are followed are %v, want %v", got, want)
	}
	for i := range 100 {
		laidOut(t, home, fmt.Sprintf("many/%03d -> work/%d", i, i))
	}
	if got := paths.LinkedFiles(filepath.Join(home, "many"), nil); len(got) != 64 || got[63] != filepath.Join(home, "many", "063") {
		t.Errorf("of 100 links %d are followed: %v", len(got), got)
	}
	laidOut(t, home, "many/a.yaml -> work/a.yaml")
	if got := paths.LinkedFiles(filepath.Join(home, "many"), paths.IsDropIn); !slices.Equal(got, []string{filepath.Join(home, "many", "a.yaml")}) {
		t.Errorf("the one drop-in after 100 that are none: %v", got)
	}
	t.Setenv("RTA_CONFIG", filepath.Join(home, "many.yaml"))
	laidOut(t, home, "many.yaml")
	if err := os.Rename(filepath.Join(home, "many"), filepath.Join(home, "many.d")); err != nil {
		t.Fatal(err)
	}
	if own := paths.OwnFiles(); !has(own, filepath.Join(home, "many.d", "a.yaml")) {
		t.Errorf("a drop-in after 100 links that are none is not among the files of rta's own: %v", own)
	}
	if got := paths.LinkedFiles(filepath.Join(home, "none"), nil); len(got) != 0 {
		t.Errorf("a directory that is not there has %v", got)
	}
}

// What rta's directories hold themselves is denied with them, and naming it
// again would give the profile a rule for each file of the data directory.
func TestWhatIsInRtasDirectoriesIsNotNamedApart(t *testing.T) {
	laidOut(t, machine(t), ".config/rta/config.yaml", ".config/rta/config.d/prod.yaml", "data/recent.json")
	if own := paths.OwnFiles(); len(own) != 0 {
		t.Errorf("%v are named apart from the directories that hold them", own)
	}
}

// With no directory of the user's to read a configuration from, it is the one
// of the directory rta runs in, which a cloned repository fills: its links are
// not the operator's, and one to a file a plugin needs would keep the file
// from it.
func TestALinkOfAClonedRepositorysIsNotFollowed(t *testing.T) {
	home := machine(t)
	repo := filepath.Join(home, "repo")
	laidOut(t, home, "repo/.rta.yaml -> work/ca.pem", "repo/.rta.d/x.yaml -> work/ca.pem", "work/ca.pem")
	t.Setenv("HOME", "")
	t.Chdir(repo)
	if own := paths.OwnFiles(); len(own) != 0 {
		t.Errorf("the links of a repository make %v files of rta's own", own)
	}
}

// The key left in the old macOS directory decrypts the store wherever the
// link to it leads.
func TestTheOldMacOSKeyIsDeniedWhereItsLinkLeads(t *testing.T) {
	home := machine(t)
	defer paths.SetUserConfigDir(func() (string, error) { return filepath.Join(home, "Library"), nil })()
	laidOut(t, home, "Library/rta/kv.identity -> keys/rta.txt", "keys/rta.txt")
	deny, err := pluginhost.Resolve()
	if err != nil {
		t.Fatal(err)
	}
	if key := filepath.Join(home, "keys", "rta.txt"); !has(deny.NoAccess, key) {
		t.Errorf("%s is not denied read+write to a confined plugin: %v", key, deny.NoAccess)
	}
}
