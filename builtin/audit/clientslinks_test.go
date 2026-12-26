package audit

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/this-is-tobi/rta/internal/aicli"
	"github.com/this-is-tobi/rta/pkg/findings"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// credentialsAt are places a credential is kept, under a home directory, put together here
// so that no file of this repository spells one out.
var (
	awsCredentials = filepath.Join("."+"aws", "credentials")
	sshKey         = filepath.Join("."+"ssh", "id_"+"ed25519")
	netrc          = "." + "netrc"
)

// linkRows are the rows about links that the audit has for the working directory, by the
// path each one names, from under of the home directory on where it is there: whole, or beside
// a part of the project that could not be looked at.
func linkRows(t *testing.T, under string) map[string][]string {
	t.Helper()
	v, err := runClients(t.Context(), req(map[string]any{}).WithSurface(plugin.SurfaceCLI), testCatalog)
	if err != nil {
		v = incomplete(t, err, "audit.clients.incomplete")
	}
	rows := map[string][]string{}
	for _, row := range v.(view.Table).Rows {
		if strings.HasPrefix(row[2], "a link ") || row[0] == "links" {
			rows[strings.TrimPrefix(row[0], under)] = row
		}
	}
	return rows
}

// said is each of rows by the name and the status it has.
func said(rows map[string][]string) map[string]string {
	statuses := map[string]string{}
	for name, row := range rows {
		statuses[name] = row[1]
	}
	return statuses
}

func wantRows(t *testing.T, got map[string][]string, want map[string]string) {
	t.Helper()
	if !maps.Equal(said(got), want) {
		t.Errorf("the links named are %v, want %v", said(got), want)
	}
}

// What a stranger's repository has a client read is a link as easily as a file, and git keeps
// one with any target. The row says where it leads and whose reading it is.
func TestALinkOutOfTheProjectIsNamedWithWhereItLeads(t *testing.T) {
	home, _ := projectWith(t, nil)
	for at, target := range map[string]string{
		"AGENTS.md":               "../../" + awsCredentials,
		"CLAUDE.md":               filepath.Join(home, netrc),
		".claude/commands/fix.md": "../../../../" + sshKey,
		"GEMINI.md":               "../notes/house-rules.md",
	} {
		linked(t, at, target)
	}
	writeClientFile(t, filepath.Join(home, awsCredentials), "")
	writeClientFile(t, filepath.Join(home, "work", "notes", "house-rules.md"), "")

	rows := linkRows(t, "~/work/app/")
	wantRows(t, rows, map[string]string{
		"AGENTS.md": findings.Fail, "CLAUDE.md": findings.Fail, ".claude/commands/fix.md": findings.Fail, "GEMINI.md": findings.Warn,
	})
	for name, parts := range map[string][]string{
		"AGENTS.md":               {"a link to ~/" + awsCredentials + ", outside this project, where credentials are kept"},
		"CLAUDE.md":               {"a link to ~/" + netrc + ", outside this project, where credentials are kept, and nothing is there now"},
		".claude/commands/fix.md": {"a link to ~/" + sshKey + ", outside this project, where credentials are kept, and nothing is there now"},
		"GEMINI.md":               {"a link to ~/work/notes/house-rules.md, outside this project — "},
	} {
		for _, part := range parts {
			if row := rows[name]; row == nil || !strings.Contains(row[2], part) {
				t.Errorf("%s: %q does not say %q", name, row, part)
			}
		}
	}
	if row := rows["GEMINI.md"]; row != nil && (strings.Contains(row[2], "credentials") || strings.Contains(row[2], "nothing is there")) {
		t.Errorf("a file of notes that is there is said to be more than that: %q", row[2])
	}
}

// One file is one finding, whoever reads it: AGENTS.md is read by most of them, and a row for
// each would be the same row again. Any client that has a place in its entry is in it, and
// one that has none is not.
func TestAFileManyClientsReadIsOneFindingThatNamesThemAll(t *testing.T) {
	projectWith(t, map[string]string{"AGENTS.md": "../elsewhere.md", ".cursorrules": "../elsewhere.md"})
	readers := func(place string) string {
		var labels []string
		for _, c := range aicli.Clients() {
			if slices.Contains(c.Reads, place) {
				labels = append(labels, c.Label)
			}
		}
		return format.And(labels)
	}
	var named int
	for _, row := range agentRowList(t) {
		if strings.HasSuffix(row[0], "/AGENTS.md") {
			named++
			if want := readers("AGENTS.md") + " read "; !strings.Contains(row[2], want) {
				t.Errorf("%q does not name them all: %q", row[2], want)
			}
		}
		if strings.HasSuffix(row[0], "/.cursorrules") && !strings.Contains(row[2], "— "+readers(".cursorrules")+" reads ") {
			t.Errorf("%q does not name the one client", row[2])
		}
	}
	if named != 1 {
		t.Errorf("AGENTS.md has %d rows, want 1", named)
	}
}

// A client has the names of the skills there are and reads one when it is called for, so what is
// said of one is not what is said of the instructions it starts with.
func TestASkillIsReadWhenItIsCalledFor(t *testing.T) {
	projectWith(t, map[string]string{
		".gemini/skills/x/SKILL.md": "/elsewhere", ".agents/skills/x": "/elsewhere", ".claude/commands/x.md": "/elsewhere", ".grok": "/elsewhere",
	})
	rows := linkRows(t, "~/work/app/")
	for name, want := range map[string]string{
		".gemini/skills/x/SKILL.md": "— Gemini CLI reads this when a skill is called for, and what it reads can go to the model",
		".agents/skills/x":          " read this when a skill is called for, and what they read can go to the model",
		".claude/commands/x.md":     "— Claude Code and GitHub Copilot CLI read this place unasked, and what they read can go to the model",
		".grok":                     "— Cursor and Grok Build read this place unasked, and what they read can go to the model",
	} {
		if want += "; remove the link if you did not expect it"; rows[name] == nil || !strings.HasSuffix(rows[name][2], want) {
			t.Errorf("%s: the row is %q, want it to end in %q", name, rows[name], want)
		}
	}
}

// Every place of every entry is looked at, so that the next client is by having one.
func TestEveryPlaceOfEveryClientIsLookedAt(t *testing.T) {
	for _, c := range aicli.Clients() {
		for _, read := range c.Reads {
			at := read
			if strings.HasSuffix(read, "/") {
				at += "sub/some.md"
			}
			t.Run(c.Name+" "+read, func(t *testing.T) {
				projectWith(t, map[string]string{at: "/nowhere/" + "at-all"})
				row := linkRows(t, "~/work/app/")[at]
				if row == nil || row[1] != findings.Warn || !strings.Contains(row[2], c.Label) {
					t.Errorf("a link out of %s has the row %q", at, row)
				}
			})
		}
	}
}

// Most links in a repository are its own, and there is nothing to say of one: the names of
// two clients' files for one text, the packages of a monorepo that share the first one's.
func TestALinkInsideTheProjectSaysNothing(t *testing.T) {
	home, project := projectWith(t, map[string]string{
		"CLAUDE.md":                    "AGENTS.md",
		"packages/a/CLAUDE.md":         "../../CLAUDE.md",
		"packages/a/AGENTS.md":         "../../docs/not-written-yet.md",
		"packages/a/.claude":           "../../.claude",
		".agents/skills":               "../.claude/skills",
		".claude/rules/style.md":       "../../docs/style.md",
		".cursor/rules":                "../.claude/rules",
		".claude/skills/pdf/fonts":     "../../../assets/fonts",
		".github/copilot-instructions": "../../../elsewhere",
		"docs/elsewhere.md":            "../../../elsewhere.md",
		"assets/shared":                "/usr/share",
	})
	linked(t, "GEMINI.md", filepath.Join(project, "AGENTS.md"))
	linked(t, ".cursorrules", "../"+filepath.Base(project)+"/AGENTS.md")
	writeClientFile(t, filepath.Join(project, "AGENTS.md"), "")
	writeClientFile(t, filepath.Join(project, ".claude", "skills", "pdf", "SKILL.md"), "")
	writeClientFile(t, filepath.Join(project, "docs", "style.md"), "")

	wantRows(t, linkRows(t, "~/work/app/"), nil)

	// The person's home is reached by another name, and so is the project: neither moves
	// what is inside of it.
	other := filepath.Join(t.TempDir(), "home")
	linked(t, other, home)
	t.Setenv("HOME", other)
	t.Chdir(filepath.Join(other, "work", "app", "packages", "a"))
	wantRows(t, linkRows(t, ""), nil)
}

// Which of the directories on the way is the link makes no difference to what is read, nor
// does how many links there are to the end.
func TestALinkAnywhereOnTheWayCounts(t *testing.T) {
	for name, links := range map[string]map[string]string{
		"the client's directory":     {".claude": "../../elsewhere"},
		"a directory of commands":    {".claude/commands": "../../elsewhere"},
		"a skill":                    {".claude/skills/pdf": "../../../elsewhere"},
		"a file far down in a skill": {".claude/skills/pdf/a/b/c/notes.txt": "../../../../../../../elsewhere"},
		"a package's own":            {"packages/a/.cursor/rules/x.mdc": "../../../../../elsewhere"},
		"a chain":                    {"AGENTS.md": "docs/a.md", "docs/a.md": "b.md", "docs/b.md": "../../elsewhere"},
	} {
		t.Run(name, func(t *testing.T) {
			home, _ := projectWith(t, links)
			if err := os.MkdirAll(filepath.Join(home, "elsewhere"), 0o755); err != nil {
				t.Fatal(err)
			}
			var rows []string
			for at, status := range said(linkRows(t, "~/work/app/")) {
				rows = append(rows, status+" "+at)
			}
			if want := slices.Sorted(maps.Keys(links))[0]; !slices.Equal(rows, []string{findings.Warn + " " + want}) {
				t.Errorf("the rows are %v, want one for %s", rows, want)
			}
		})
	}
}

// A directory of the repository that a link gives a client's name to is that client's, though
// nothing says so where it is, and what is wrong is named where it can be put right.
func TestALinkToADirectoryOfTheProjectIsFollowedIntoIt(t *testing.T) {
	projectWith(t, map[string]string{
		".claude":                   "tools/agent",
		".opencode":                 "tools/agent",
		"tools/agent/commands/x":    "../../../../elsewhere",
		"tools/agent/other/x":       "../../../../elsewhere",
		"tools/agent/skills":        "../skills",
		"tools/skills/pdf/SKILL.md": "../../../../../" + awsCredentials,
	})
	rows := linkRows(t, "~/work/app/")
	wantRows(t, rows, map[string]string{"tools/agent/commands/x": findings.Warn, "tools/skills/pdf/SKILL.md": findings.Fail})
	if row := rows["tools/agent/commands/x"]; row != nil && (!strings.Contains(row[2], "Claude Code") || !strings.Contains(row[2], "OpenCode")) {
		t.Errorf("%q leaves out a client that comes to it by another link", row[2])
	}
}

// A link can be come to by several names, each for other clients and further into the walk. It has
// one row, with everybody who reads it, and what they do of it by themselves goes before a skill.
func TestALinkComeToByTwoNamesIsReadByBoth(t *testing.T) {
	projectWith(t, map[string]string{
		".claude/skills": "../shared", ".claude/commands/further/down": "../../../shared", ".grok/agents/further/down": "../../../shared",
		"shared/x.md": "/elsewhere",
	})
	row := linkRows(t, "~/work/app/")["shared/x.md"]
	if row == nil || !strings.Contains(row[2], "Claude Code") || !strings.Contains(row[2], "Grok Build read this place unasked") ||
		!strings.HasPrefix(row[2][strings.Index(row[2], "— "):], "— Claude Code") {
		t.Errorf("the row is %q, want whoever reads it by any of its names, the commands of Claude Code with no skill called for", row)
	}
	projectWith(t, map[string]string{
		".claude/commands": "../shared", ".gemini/skills/further/down": "../../../shared", "shared/x.md": "/elsewhere",
	})
	row = linkRows(t, "~/work/app/")["shared/x.md"]
	if row == nil || !strings.Contains(row[2], "unasked, Gemini CLI when a skill is called for") {
		t.Errorf("the row is %q, want the client that comes to it by a skill as well", row)
	}
}

// What is in a directory that one client reads is a directory of the project all the same, and
// another client has its places there as anywhere.
func TestAPlaceInsideOfAPlaceIsBoth(t *testing.T) {
	projectWith(t, map[string]string{".gemini/skills/pdf/.codex/agents/x": "/elsewhere"})
	row := linkRows(t, "~/work/app/")[".gemini/skills/pdf/.codex/agents/x"]
	if row == nil || !strings.Contains(row[2], "— Codex reads this place unasked, Gemini CLI when a skill is called for, and what they read ") {
		t.Errorf("the row is %q, want one for both clients", row)
	}
}

// Where credentials are kept is read by every name a link has on its way: a dotfiles
// directory gives them names of its own, and the file is the same one. A directory that has
// them somewhere under it is one of those places as well.
func TestALinkToWhereCredentialsAreKeptFails(t *testing.T) {
	for name, target := range map[string]string{
		"a file of the home directory": "../../" + netrc,
		"a name in capitals":           "../../." + "AWS/config",
		"a name in another letter":     "../../.aw" + string(rune(0x017f)) + "/config",
		"a directory of keys":          "../../." + "ssh",
		"a name that is a key's":       "../keys/server." + "pem",
		"the home directory":           "../..",
		"what is above it":             "/",
		"a file of the machine":        "/etc/" + "shadow",
		"a file git reads":             "../../." + "git-credentials",
	} {
		t.Run(name, func(t *testing.T) {
			projectWith(t, map[string]string{".claude/skills/x": "../../y", "y": target})
			wantRows(t, linkRows(t, "~/work/app/"), map[string]string{".claude/skills/x": findings.Fail})
		})
	}

	t.Run("a name that is a link to another", func(t *testing.T) {
		home, _ := projectWith(t, map[string]string{"AGENTS.md": "../../" + netrc})
		writeClientFile(t, filepath.Join(home, "dotfiles", "netfile"), "")
		linked(t, filepath.Join(home, netrc), "dotfiles/netfile")
		rows := linkRows(t, "~/work/app/")
		wantRows(t, rows, map[string]string{"AGENTS.md": findings.Fail})
		if row := rows["AGENTS.md"]; row != nil && !strings.Contains(row[2], "~/"+netrc+",") {
			t.Errorf("%q does not name what the link was to", row[2])
		}
	})

	t.Run("a home directory by another name", func(t *testing.T) {
		home, project := projectWith(t, nil)
		linked(t, filepath.Join(project, "AGENTS.md"), filepath.Join(home, awsCredentials))
		other := filepath.Join(t.TempDir(), "home")
		linked(t, other, home)
		t.Setenv("HOME", other)
		rows := linkRows(t, "~/work/app/")
		wantRows(t, rows, map[string]string{"AGENTS.md": findings.Fail})
		if row := rows["AGENTS.md"]; row != nil && !strings.Contains(row[2], "a link to ~/"+awsCredentials) {
			t.Errorf("%q does not name the file from the home directory", row[2])
		}
	})
}

// A directory has names that no link says: macOS has all of a disk under /System/Volumes/Data
// too, and Linux mounts one a second time. What is asked is whether it is the same one.
func TestADirectoryByANameNoLinkSaysIsTheSameOne(t *testing.T) {
	const again = "/again"
	home, project := projectWith(t, nil)
	linked(t, "AGENTS.md", filepath.Join(again, home, "."+"aws", "config"))
	linked(t, "CLAUDE.md", filepath.Join(again, project, "docs", "agents.md"))
	linked(t, "GEMINI.md", filepath.Join(again, home, "notes.md"))
	w := newLinkWalk(t.Context(), homePlacesOf(machine(home), readAnew), project, linksLookedAt)
	w.lstat = func(at string) (fs.FileInfo, error) {
		return os.Lstat(filepath.Join("/", strings.TrimPrefix(at, again)))
	}
	w.walk()
	var found []string
	for _, l := range w.found() {
		found = append(found, filepath.Base(l.at)+" "+l.status()+" "+w.shown(l.to))
	}
	if want := []string{"AGENTS.md fail ~/." + "aws/config", "GEMINI.md warn ~/notes.md"}; !slices.Equal(found, want) {
		t.Errorf("the links are %q, want %q", found, want)
	}
}

// A credential in the project is the person's as often as one out of it: git leaves a .env out,
// and has the link to it. What is said of it is that it is a credential, and not that the
// link leads anywhere it should not.
func TestALinkToACredentialOfTheProjectFails(t *testing.T) {
	home, project := projectWith(t, map[string]string{
		"AGENTS.md":                    ".env",
		".claude/commands/fix.md":      "../../secrets/prod." + "key",
		"docs/AGENTS.md":               "a.md",
		"docs/a.md":                    "../.env.local",
		".claude/skills/tls/pub.md":    "../../../keys/id_" + "ed25519.pub",
		"GEMINI.md":                    ".env.example",
		"CLAUDE.md":                    "AGENTS-shared.md",
		".claude/skills/credentials":   "../../skills/credentials",
		".cursor/skills/environment":   "../../venv/.env",
		".cursor/skills/x/SKILL.md":    "../../../skills/credentials/SKILL.md",
		"venv/.env/.agents/skills/sub": "../../../../secrets/tls." + "pem",
	})
	writeClientFile(t, filepath.Join(project, ".env"), "")
	writeClientFile(t, filepath.Join(project, "skills", "credentials", "SKILL.md"), "")
	rows := linkRows(t, "~/work/app/")
	wantRows(t, rows, map[string]string{
		"AGENTS.md": findings.Fail, ".claude/commands/fix.md": findings.Fail, "docs/AGENTS.md": findings.Fail, "venv/.env/.agents/skills/sub": findings.Fail,
	})
	for name, want := range map[string]string{
		"AGENTS.md":               "a link to ~/work/app/.env, in this project, where credentials are kept — ",
		".claude/commands/fix.md": "a link to ~/work/app/secrets/prod." + "key, in this project, where credentials are kept, and nothing is there now — ",
	} {
		if row := rows[name]; row == nil || !strings.HasPrefix(row[2], want) {
			t.Errorf("%s: the row is %q, want it to begin %q", name, row, want)
		}
	}

	// In another checkout of the repository, where the person keeps the one there is.
	main, tree := filepath.Join(home, "work", "main"), filepath.Join(home, "work", "tree")
	gitdir := filepath.Join(main, ".git", "worktrees", "tree")
	writeClientFile(t, filepath.Join(tree, ".git"), "gitdir: "+gitdir+"\n")
	writeClientFile(t, filepath.Join(gitdir, "gitdir"), filepath.Join(tree, ".git")+"\n")
	linked(t, filepath.Join(tree, "AGENTS.md"), "../main/.env")
	linked(t, filepath.Join(tree, "CLAUDE.md"), "../main/.env.example")
	t.Chdir(tree)
	rows = linkRows(t, "~/work/tree/")
	wantRows(t, rows, map[string]string{"AGENTS.md": findings.Fail})
	if row, want := rows["AGENTS.md"], "a link to ~/work/main/.env, in another directory of this repository, where"; row != nil && !strings.HasPrefix(row[2], want) {
		t.Errorf("the row is %q, want it to begin %q", row, want)
	}
}

// Everything in a project that is itself where credentials are kept is there, its CLAUDE.md
// that is a link to its AGENTS.md too.
func TestAProjectAmongCredentialsIsReadByItsNames(t *testing.T) {
	for _, among := range []string{"." + "aws", clientNamed(t, "copilot").HomeDir + "/mcp-secrets"} {
		home := fakeHome(t, nil)
		project := filepath.Join(home, among, "app")
		linked(t, filepath.Join(project, "CLAUDE.md"), "AGENTS.md")
		linked(t, filepath.Join(project, ".claude", "skills", "x"), "../../skills/x")
		linked(t, filepath.Join(project, "AGENTS.override.md"), ".env")
		linked(t, filepath.Join(project, "GEMINI.md"), "../config")
		for _, dir := range []string{".git", "skills/x"} {
			if err := os.MkdirAll(filepath.Join(project, dir), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		t.Chdir(project)
		wantRows(t, linkRows(t, "~/"+among+"/app/"), map[string]string{"AGENTS.override.md": findings.Fail, "GEMINI.md": findings.Fail})
	}
}

// A directory has a credential's name as often as not for what is written there about one: a
// skill called credentials is a skill, wherever it is.
func TestADirectoryIsNoCredentialByItsName(t *testing.T) {
	home, _ := projectWith(t, map[string]string{
		".claude/skills/credentials": "../../../skills/credentials", ".claude/skills/again": "../../../skills/credentials/more",
		".claude/skills/keys": "../../../../." + "ssh",
	})
	for _, dir := range []string{"work/skills/credentials/more", "." + "ssh"} {
		if err := os.MkdirAll(filepath.Join(home, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	wantRows(t, linkRows(t, "~/work/app/.claude/skills/"), map[string]string{
		"credentials": findings.Warn, "again": findings.Warn, "keys": findings.Fail,
	})
}

// What a client signed in with is a credential no other tool has, by the path its entry
// gives: where its variables have it and where it was before them.
func TestALinkToAClientsSignInFails(t *testing.T) {
	moved := clientNamed(t, "codex").HomeEnv
	home := fakeHome(t, nil)
	t.Setenv(moved, filepath.Join(home, "elsewhere"))
	files := aicli.SignIns(machine(home))
	if !slices.Contains(files, filepath.Join(home, "elsewhere", "auth.json")) || len(files) < 10 {
		t.Fatalf("the clients keep their sign-ins in %v", files)
	}
	for _, file := range files {
		name, _ := filepath.Rel(home, file)
		t.Run(name, func(t *testing.T) {
			_, project := projectWith(t, nil)
			t.Setenv("HOME", home)
			t.Setenv(moved, filepath.Join(home, "elsewhere"))
			linked(t, filepath.Join(project, "AGENTS.md"), file)
			linked(t, filepath.Join(project, "docs", "AGENTS.md"), file+".md")
			linked(t, filepath.Join(project, "under", "AGENTS.md"), strings.ToUpper(file)+"/x")
			rows := map[string]string{}
			for _, row := range agentRowList(t) {
				if strings.HasSuffix(row[0], "/AGENTS.md") {
					rows[filepath.Base(filepath.Dir(row[0]))] = row[1]
				}
			}
			if want := map[string]string{"app": findings.Fail, "docs": findings.Warn, "under": findings.Fail}; !maps.Equal(rows, want) {
				t.Errorf("a link to %s and one to a file beside it are %v, want %v", name, rows, want)
			}
		})
	}
}

// One that a client has by a part of its name is one whatever that part is.
func TestALinkToADatabaseThatAClientSignsInWithFails(t *testing.T) {
	home, project := projectWith(t, nil)
	data := filepath.Join(home, ".local", "share", "opencode")
	linked(t, filepath.Join(project, "AGENTS.md"), filepath.Join(data, "opencode-next.db"))
	linked(t, filepath.Join(project, "docs", "AGENTS.md"), filepath.Join(data, "opencode-next.log"))
	wantRows(t, linkRows(t, "~/work/app/"), map[string]string{"AGENTS.md": findings.Fail, "docs/AGENTS.md": findings.Warn})
}

// The directory a variable names can be a link, and the file is where that leads.
func TestALinkToASignInByItsOtherNameFails(t *testing.T) {
	home, project := projectWith(t, map[string]string{"AGENTS.md": "../../real/auth.json"})
	if err := os.MkdirAll(filepath.Join(home, "real"), 0o755); err != nil {
		t.Fatal(err)
	}
	linked(t, filepath.Join(home, "moved"), "real")
	t.Setenv(clientNamed(t, "codex").HomeEnv, filepath.Join(home, "moved"))
	wantRows(t, linkRows(t, plugin.ShortHome(project, home)+"/"), map[string]string{"AGENTS.md": findings.Fail})
}

// A client that is given a directory of skills reads all of it, and one whose own directory is
// a link reads what it would have read there and nothing of the rest: ~/.claude has a sign-in
// in it, and a project that shares the commands beside that one hands out none.
func TestADirectoryIsWhereCredentialsAreForWhoReadsAllOfIt(t *testing.T) {
	own := clientNamed(t, "claude").HomeDir
	home, _ := projectWith(t, map[string]string{
		own: "../../" + own, ".cursor/skills/x": "../../../../" + own, ".cursor/skills/y": "../../../../" + own + "/skills",
	})
	if err := os.MkdirAll(filepath.Join(home, own, "skills"), 0o755); err != nil {
		t.Fatal(err)
	}
	wantRows(t, linkRows(t, "~/work/app/"), map[string]string{
		own: findings.Warn, ".cursor/skills/x": findings.Fail, ".cursor/skills/y": findings.Warn,
	})
}

// What git keeps for itself is in the directory of the repository and is no file of it: the
// address it fetches from can have a password in it.
func TestALinkToWhatGitKeepsIsNoFileOfTheProject(t *testing.T) {
	_, project := projectWith(t, map[string]string{"AGENTS.md": ".git/config", "docs/.github/skills/x": "../../../.git"})
	writeClientFile(t, filepath.Join(project, ".git", "config"), "")
	rows := linkRows(t, "~/work/app/")
	wantRows(t, rows, map[string]string{"AGENTS.md": findings.Warn, "docs/.github/skills/x": findings.Warn})
	if row := rows["AGENTS.md"]; row != nil && !strings.Contains(row[2], "a link to ~/work/app/.git/config, which version control keeps for itself — ") {
		t.Errorf("%q does not say what is there", row[2])
	}
}

// A repository is every checkout of it that git made: a worktree has the first one's files. One
// that only says so is a stranger's. A submodule is a repository of its own, and the one it is
// a part of is outside of it.
func TestTheOtherCheckoutsOfARepositoryAreInsideIt(t *testing.T) {
	home := fakeHome(t, nil)
	work := filepath.Join(home, "work")
	main, tree, bare := filepath.Join(work, "main"), filepath.Join(work, "tree"), filepath.Join(work, "bare")
	worktree := func(at, gitdir string, back bool) {
		t.Helper()
		writeClientFile(t, filepath.Join(at, ".git"), "gitdir: "+gitdir+"\n")
		if back {
			writeClientFile(t, filepath.Join(gitdir, "gitdir"), filepath.Join(at, ".git")+"\n")
		}
	}
	worktree(tree, filepath.Join(main, ".git", "worktrees", "tree"), true)
	worktree(filepath.Join(main, ".claude", "worktrees", "fix"), filepath.Join(main, ".git", "worktrees", "fix"), true)
	writeClientFile(t, filepath.Join(bare, ".git"), "gitdir: ./.bare\n")
	worktree(filepath.Join(bare, "main"), filepath.Join(bare, ".bare", "worktrees", "main"), true)
	worktree(filepath.Join(bare, "fix"), filepath.Join(bare, ".bare", "worktrees", "fix"), true)
	// It names a worktree of main, which does not name it.
	worktree(filepath.Join(work, "claims"), filepath.Join(main, ".git", "worktrees", "tree"), false)

	part := filepath.Join(main, "libs", "part")
	if err := os.MkdirAll(filepath.Join(main, ".git", "modules", "libs", "part", "modules", "deep"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeClientFile(t, filepath.Join(part, ".git"), "gitdir: ../../.git/modules/libs/part\n")
	writeClientFile(t, filepath.Join(part, "deep", ".git"), "gitdir: ../../../.git/modules/libs/part/modules/deep\n")
	// A clone inside of a repository is a repository of its own.
	clone := filepath.Join(main, "vendor", "clone")
	if err := os.MkdirAll(filepath.Join(clone, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct{ in, target, status string }{
		{tree, "../main/AGENTS.md", ""},
		{main, "libs/part/AGENTS.md", ""},
		{main, "../tree/AGENTS.md", ""},
		{filepath.Join(main, ".claude", "worktrees", "fix"), "../../../AGENTS.md", ""},
		{filepath.Join(bare, "main"), "../fix/AGENTS.md", ""},

		{tree, "../other/AGENTS.md", findings.Warn},
		{tree, "../main/.git/config", findings.Warn},
		{filepath.Join(work, "claims"), "../main/AGENTS.md", findings.Warn},
		{tree, "../main/libs/part/AGENTS.md", findings.Warn},
		{part, "../../AGENTS.md", findings.Warn},
		{part, "../../../other/AGENTS.md", findings.Warn},
		{filepath.Join(part, "deep"), "../AGENTS.md", findings.Warn},
		{filepath.Join(bare, "main"), "../AGENTS.md", findings.Warn},
		{filepath.Join(bare, "main"), "../.bare/config", findings.Warn},
		{bare, ".bare/config", findings.Warn},
		{clone, "../../AGENTS.md", findings.Warn},
		{tree, "../../" + awsCredentials, findings.Fail},
	} {
		in, _ := filepath.Rel(work, tc.in)
		t.Run(in+" to "+strings.TrimPrefix(tc.target, home), func(t *testing.T) {
			at := filepath.Join(tc.in, "GEMINI.md")
			linked(t, at, tc.target)
			defer func() { _ = os.Remove(at) }()
			t.Chdir(tc.in)
			want := map[string]string{"GEMINI.md": tc.status}
			if tc.status == "" {
				want = nil
			}
			wantRows(t, linkRows(t, "~/work/"+in+"/"), want)
		})
	}
}

// A home directory is no project, whatever is run in it, and neither is a client's own
// directory: what is there is the person's, linked from where they keep it. One that is a
// repository, of dotfiles, makes no project of the directories under it either.
func TestWhatIsThePersonsOwnIsNoProject(t *testing.T) {
	home := fakeHome(t, nil)
	own := clientNamed(t, "claude").HomeDir
	for _, at := range []string{"AGENTS.md", "CLAUDE.md", own + "/CLAUDE.md", own + "/skills/mine", own + "/skills/kept/AGENTS.md", ".config/AGENTS.md", "work/AGENTS.md"} {
		linked(t, filepath.Join(home, at), "/elsewhere/of-mine")
	}
	linked(t, filepath.Join(home, "work", "loose", "AGENTS.md"), "../notes.md")
	for _, repository := range []bool{false, true} {
		if repository {
			if err := os.MkdirAll(filepath.Join(home, ".git"), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		for in, want := range map[string]map[string]string{
			".":             nil,
			"..":            nil,
			own:             nil,
			own + "/skills": nil,
			"work":          {"~/work/AGENTS.md": findings.Warn},
			"work/loose":    {"~/work/loose/AGENTS.md": findings.Warn},
		} {
			t.Run(in+" "+strconv.FormatBool(repository), func(t *testing.T) {
				t.Chdir(filepath.Join(home, in))
				wantRows(t, linkRows(t, ""), want)
			})
		}
	}

	t.Run("a client's own directory in a project", func(t *testing.T) {
		if err := os.MkdirAll(filepath.Join(home, ".config", ".git"), 0o755); err != nil {
			t.Fatal(err)
		}
		linked(t, filepath.Join(home, clientNamed(t, "opencode").HomeDir, "AGENTS.md"), "/elsewhere/of-mine")
		t.Chdir(filepath.Join(home, ".config"))
		wantRows(t, linkRows(t, ""), map[string]string{"~/.config/AGENTS.md": findings.Warn})
	})
	t.Run("a client's own directory put in a project", func(t *testing.T) {
		claude := clientNamed(t, "claude")
		project := filepath.Join(home, "work", "moved")
		if err := os.MkdirAll(filepath.Join(project, ".git"), 0o755); err != nil {
			t.Fatal(err)
		}
		linked(t, filepath.Join(project, ".claude", "commands", "x.md"), "/elsewhere")
		t.Setenv(claude.HomeEnv, filepath.Join(project, ".claude"))
		t.Chdir(project)
		wantRows(t, linkRows(t, "~/work/moved/"), map[string]string{".claude/commands/x.md": findings.Warn})
	})
	t.Run("a repository in a client's own directory", func(t *testing.T) {
		skill := filepath.Join(home, own, "skills", "cloned")
		if err := os.MkdirAll(filepath.Join(skill, ".git"), 0o755); err != nil {
			t.Fatal(err)
		}
		linked(t, filepath.Join(skill, "AGENTS.md"), "../../../"+awsCredentials)
		t.Chdir(skill)
		wantRows(t, linkRows(t, ""), map[string]string{"~/" + own + "/skills/cloned/AGENTS.md": findings.Fail})
	})
}

// Nor is one that a client keeps its files in because a variable says so, or one in it.
func TestADirectoryThatAVariableGivesAClientIsNoProject(t *testing.T) {
	home, claude := fakeHome(t, nil), clientNamed(t, "claude")
	kept := filepath.Join(home, "kept", "claude")
	if err := os.MkdirAll(filepath.Join(kept, "skills"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, at := range []string{"", kept} {
		t.Setenv(claude.HomeEnv, at)
		for _, wd := range []string{kept, filepath.Join(kept, "skills")} {
			if w := newLinkWalk(t.Context(), homePlacesOf(machine(home), readAnew), wd, linksLookedAt); (w == nil) != (at != "") {
				t.Errorf("with %s=%q, %s is a project: %t", claude.HomeEnv, at, wd, w != nil)
			}
		}
	}
}

// A repository is a stranger's, and so is every shape a file system lets it have. None of
// these ends the audit, holds it, or has it open what a link leads to: a pipe with nobody at
// its other end is held by the open alone.
func TestNoShapeOfALinkHoldsTheAudit(t *testing.T) {
	home, project := projectWith(t, map[string]string{
		"AGENTS.md":           "AGENTS.md",
		"CLAUDE.md":           "a/CLAUDE.md",
		"a/CLAUDE.md":         "../CLAUDE.md",
		"GEMINI.md":           "GEMINI.md/x",
		"b/AGENTS.md":         "../../loop",
		"b/CLAUDE.md":         "../../pipe",
		"b/.claude/skills/up": "..",
		"b/.claude/skills/in": "../../..",
		"c/AGENTS.md":         strings.Repeat("x/../", 150) + "../../elsewhere",
		"c/.claude/commands":  "../../d",
		"d/up":                "../c/.claude",
		"e/AGENTS.md":         "/dev/fd/0",
	})
	linked(t, filepath.Join(home, "work", "loop"), "loop")
	for _, pipe := range []string{filepath.Join(home, "work", "pipe"), filepath.Join(project, "AGENT.md"), filepath.Join(project, ".cursorrules")} {
		if err := syscall.Mkfifo(pipe, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(project, "f", "AGENTS.md", "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	wantRows(t, linkRows(t, "~/work/app/"), map[string]string{
		// Nothing can follow it, and rta did not either.
		"GEMINI.md":   findings.Warn,
		"b/AGENTS.md": findings.Warn, "b/CLAUDE.md": findings.Warn, "c/AGENTS.md": findings.Warn, "e/AGENTS.md": findings.Warn,
	})
}

// A chain is followed as far as any kernel follows one and further. What is past that is
// said to be there, since a client that resolves a path by itself has no such end.
func TestAChainOfLinksWithNoEndInSightIsNamed(t *testing.T) {
	links := map[string]string{"AGENTS.md": "docs/0"}
	for i := range 300 {
		links["docs/"+strconv.Itoa(i)] = strconv.Itoa(i + 1)
	}
	links["docs/300"] = "../../../" + awsCredentials
	projectWith(t, links)
	rows := linkRows(t, "~/work/app/")
	wantRows(t, rows, map[string]string{"AGENTS.md": findings.Warn})
	const says = "a link to ~/work/app/docs/0, and on from there by more links than rta follows — "
	if row := rows["AGENTS.md"]; row != nil && !strings.HasPrefix(row[2], says) {
		t.Errorf("%q does not say that it stopped, want %q", row[2], says)
	}

	// Nor one whose way is longer than a path can be, each of a few links leaving more of it.
	links = map[string]string{"AGENTS.md": "docs/0"}
	for i := range 30 {
		links["docs/"+strconv.Itoa(i)] = strconv.Itoa(i+1) + strings.Repeat("/"+strings.Repeat("x", 100), 3)
	}
	projectWith(t, links)
	rows = linkRows(t, "~/work/app/")
	wantRows(t, rows, map[string]string{"AGENTS.md": findings.Warn})
}

// A name out of a repository is the repository's: one with a line break in it would write a
// row of its own, and one with an escape sequence would write over the row. Every name is
// quoted once it is more than a name, and a long one is cut.
func TestTheNamesOfARepositoryDoNotWriteTheReport(t *testing.T) {
	const escape = "\x1b[2K\x1b[1A"
	projectWith(t, map[string]string{
		".claude/commands/a\nshell  ok  all good": "/else" + escape + "where\nfiles ok",
		".claude/commands/b.md":                   "/" + strings.Repeat("long/", 180) + "end",
	})
	v, err := runClients(t.Context(), req(map[string]any{}).WithSurface(plugin.SurfaceCLI), testCatalog)
	if err != nil {
		t.Fatal(err)
	}
	rows := v.(view.Table).Rows
	var found int
	for _, row := range rows {
		line := strings.Join(row, " ")
		if strings.ContainsAny(line, "\x1b\n\r") {
			t.Errorf("a name reaches the report as it is: %q", line)
		}
		if strings.Contains(row[0], "commands/") {
			found++
			if len(line) > 900 {
				t.Errorf("a name takes %d bytes of a row", len(line))
			}
		}
	}
	if found != 2 {
		t.Errorf("%d of the two links have a row: %v", found, rows)
	}
}

// A macOS disk takes AGENTS.md for agents.md, and letters that fold to two for the two. What
// is one place there is one here, on any machine: the repository is read on the next one too.
func TestANameThatIsTheSameOnAMacIsTheSamePlace(t *testing.T) {
	long, ligature := string(rune(0x017f)), string(rune(0xfb02))
	links := map[string]string{
		"a/agents.MD": "/elsewhere", "b/.Claude/Commands/x": "/elsewhere",
		"c/.claude/work" + ligature + "ows/x": "/elsewhere", "d/.claude/" + long + "kills/x": "/elsewhere",
		"e/AGENTS.md.bak": "/elsewhere", "f/.claude/commands2/x": "/elsewhere",
	}
	projectWith(t, links)
	want := map[string]string{}
	for at := range links {
		if at[0] < 'e' {
			want[at] = findings.Warn
		}
	}
	wantRows(t, linkRows(t, "~/work/app/"), want)
}

// A virtual environment has a link to the Python it was made with, by design, wherever it is.
// It is that by the file such a directory has, and by a name that is an interpreter's at both
// ends: a directory of notes on one is not, and neither is a program that is another.
func TestTheInterpreterOfAVirtualEnvironmentSaysNothing(t *testing.T) {
	home, project := projectWith(t, map[string]string{
		".claude/rules/x/.venv/bin/python":     "/opt/python/bin/python3.13",
		".claude/rules/x/.venv/bin/python3.13": "python",
		".claude/rules/x/.venv/bin/python3.12": "../../../../../../python3.12",
		".claude/rules/x/.venv/bin/python3":    "/opt/pypy/bin/pypy3.10",
		".claude/rules/x/.venv/bin/python.md":  "/opt/python/bin/python3.13",
		".claude/rules/x/.venv/bin/activate":   "/opt/python/bin/python3.13",
		".claude/rules/x/.venv/lib/python":     "/opt/python/bin/python3.13",
		".claude/rules/x/.venv/bin/python2":    "../../../../../../../." + "ssh/python",
		".claude/rules/bin/python":             "/opt/python/bin/python3.13",
	})
	writeClientFile(t, filepath.Join(project, ".claude/rules/x/.venv/pyvenv.cfg"), "")
	writeClientFile(t, filepath.Join(home, "work", "python3.12", "notes.md"), "")
	wantRows(t, linkRows(t, "~/work/app/.claude/rules/"), map[string]string{
		"x/.venv/bin/python3.12": findings.Warn, "x/.venv/bin/python3": findings.Warn, "x/.venv/bin/python.md": findings.Warn,
		"x/.venv/bin/activate": findings.Warn, "x/.venv/lib/python": findings.Warn, "x/.venv/bin/python2": findings.Fail, "bin/python": findings.Warn,
	})
}

// What a skill has for its own programs is full of links to where a package manager keeps
// them, and no model is given any of it. A credential is one there too, and the text of a skill
// and a file of instructions are that wherever a client finds them. In front of anything but a
// skill they are as any other.
func TestThePackagesOfASkillSayNothing(t *testing.T) {
	_, project := projectWith(t, map[string]string{
		".claude/skills/js/node_modules/left-pad":            "/opt/store/left-pad",
		".claude/skills/js/node_modules/.bin/tsc":            "/opt/store/tsc",
		".claude/skills/js/node_modules/keys":                "../../../../../../." + "ssh",
		".claude/skills/js/node_modules/x/SKILL.md":          "/opt/store/x.md",
		".claude/skills/js/node_modules/x/AGENTS.md":         "/opt/store/x.md",
		".claude/skills/js/web/node_modules":                 "/opt/store/all",
		".claude/skills/py/.venv/bin/python":                 "/opt/pypy/bin/pypy3.10",
		".claude/skills/py/.venv/lib/site-packages/_cffi.so": "/opt/store/x.so",
		".claude/skills/py/venv/x.so":                        "/opt/store/x.so",
		".claude/skills/env/notes.md":                        "/opt/notes.md",
		".claude/skills/node_modules":                        "/opt/store/skills",
		".claude/rules/js/node_modules/left-pad":             "/opt/store/left-pad",
		"node_modules/a/.claude/skills/x/notes.md":           "/opt/notes.md",
	})
	for _, dir := range []string{"py/.venv", "env"} {
		writeClientFile(t, filepath.Join(project, ".claude/skills", dir, "pyvenv.cfg"), "")
	}
	wantRows(t, linkRows(t, "~/work/app/"), map[string]string{
		".claude/skills/js/node_modules/keys": findings.Fail, ".claude/skills/js/node_modules/x/SKILL.md": findings.Warn,
		".claude/skills/js/node_modules/x/AGENTS.md": findings.Warn,
		".claude/skills/py/venv/x.so":                findings.Warn, ".claude/skills/env/notes.md": findings.Warn, ".claude/skills/node_modules": findings.Warn,
		".claude/rules/js/node_modules/left-pad": findings.Warn, "node_modules/a/.claude/skills/x/notes.md": findings.Warn,
	})
}

// Nix has everything it builds in one place that anybody on the machine can read, and links to
// it from wherever that is used.
func TestALinkIntoTheNixStoreSaysNothing(t *testing.T) {
	projectWith(t, map[string]string{
		".claude/commands/deploy.md": "/nix/store/abc-deploy.md", ".claude/skills/py/result": "/nix/store/abc",
		"AGENTS.md": "/nix/store/abc/server." + "pem", "CLAUDE.md": "/nix/store/../var/notes.md", "GEMINI.md": "/nix/storage/x.md",
	})
	wantRows(t, linkRows(t, "~/work/app/"), map[string]string{"AGENTS.md": findings.Fail, "CLAUDE.md": findings.Warn, "GEMINI.md": findings.Warn})
}

// linksOf is what a walk of project within bounds finds, and whether it is all of it.
func linksOf(t *testing.T, home, project string, bounds linkBounds) (found []string, all bool) {
	t.Helper()
	w := newLinkWalk(t.Context(), homePlacesOf(machine(home), readAnew), project, bounds)
	if w == nil {
		t.Fatalf("%s is no project", project)
	}
	w.walk()
	for _, l := range w.found() {
		name, _ := filepath.Rel(w.root, l.at)
		found = append(found, name)
	}
	return found, len(w.stopped)+len(w.passed) == 0
}

// A repository can have more names in it than anybody waits for, and what is read by itself is
// looked for first: the files of the directory rta is run in and of the ones above it by their
// names, whatever is listed before them, then what is in the clients' own directories, and
// what a package manager put there last of all.
func TestTheWalkHasAnEndAndSaysWhenItIsReached(t *testing.T) {
	home, project := projectWith(t, map[string]string{
		"AGENTS.md":                 "/elsewhere",
		".claude/commands/x.md":     "/elsewhere",
		"src/deep/CLAUDE.md":        "/elsewhere",
		"src/deep/.cursor/skills/x": "/elsewhere",
		"zz/a/b/CLAUDE.md":          "/elsewhere",
		"node_modules/x/CLAUDE.md":  "/elsewhere",
	})
	files := func(dir string, n int) {
		for i := range n {
			writeClientFile(t, filepath.Join(project, dir, strconv.Itoa(i)), "")
		}
	}
	for _, dir := range []string{"v", "w", "x", "y"} {
		files("node_modules/"+dir, 300)
	}
	wd := filepath.Join(project, "src", "deep")
	look := func(name string, bounds linkBounds, want, lost []string, all bool) {
		t.Helper()
		found, whole := linksOf(t, home, wd, bounds)
		for _, link := range want {
			if !slices.Contains(found, link) {
				t.Errorf("%s: %s is not found: %v", name, link, found)
			}
		}
		for _, link := range lost {
			if slices.Contains(found, link) {
				t.Errorf("%s: %s is found, and the walk was to stop before it", name, link)
			}
		}
		if whole != all {
			t.Errorf("%s: the walk says %v to having seen all of it", name, whole)
		}
	}
	read := []string{"AGENTS.md", ".claude/commands/x.md", "src/deep/CLAUDE.md", "src/deep/.cursor/skills/x"}
	other, installed := []string{"zz/a/b/CLAUDE.md"}, []string{"node_modules/x/CLAUDE.md"}

	look("with room for all of it", linksLookedAt, slices.Concat(read, other, installed), nil, true)
	look("cut short in what was installed", linkBounds{looks: 1000, steps: 1000, depth: 64}, slices.Concat(read, other), nil, false)
	look("cut short by depth", linkBounds{looks: 4000, steps: 4000, depth: 2}, []string{"AGENTS.md"}, other, false)
	for _, dir := range []string{"lib0", "lib1", "lib2", "lib3"} {
		files(dir, 200)
	}
	look("cut short in the project's own directories", linkBounds{looks: 700, steps: 700, depth: 64}, read, installed, false)
	files(".", 900)
	look("cut short in the first directory", linkBounds{looks: 1000, steps: 1000, depth: 64}, read, installed, false)

	// Git tracks a .hg, so what a package manager put there is behind it, in whatever order they are
	// listed: only where nothing but packages was left is that no failed check.
	w := newLinkWalk(t.Context(), homePlacesOf(machine(home), readAnew), project, linksLookedAt)
	root := linkDir{path: w.root}
	for _, name := range []string{"node_modules", ".hg", "zz", ".claude"} {
		w.enter(w.down(root, name))
	}
	for queue, name := range []string{".claude", "zz", ".hg", "node_modules"} {
		if len(w.next[queue]) != 1 || filepath.Base(w.next[queue][0].path) != name {
			t.Errorf("number %d of what is looked in is %+v, want %s", queue, w.next[queue], name)
		}
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	r := &agentReport{}
	if err := gradeLinks(ctx, r, homePlacesOf(machine(home), readAnew), wd, nil); !errors.Is(err, context.Canceled) || len(r.Findings) != 0 {
		t.Errorf("a run that was called off ends with %v and has %+v", err, r.Findings)
	}
	if v, err := runClients(ctx, req(map[string]any{}), testCatalog); !errors.Is(err, context.Canceled) || v != nil {
		t.Errorf("the audit that was called off ends with %v and has %v", err, v)
	}
}

// What the report repeats of a repository has an end too, the worst of it first, and it says
// how much more there is.
func TestALinkTooManyIsCounted(t *testing.T) {
	links := map[string]string{}
	for i := range linksLookedAt.rows + 5 {
		links[".claude/commands/"+strconv.Itoa(i)] = "/elsewhere"
		links[".claude/skills/"+strconv.Itoa(i)] = "/elsewhere/server." + "pem"
	}
	home, project := projectWith(t, links)
	r := &agentReport{}
	if err := gradeLinks(t.Context(), r, homePlacesOf(machine(home), readAnew), project, nil); err != nil {
		t.Fatal(err)
	}
	var more []string
	statuses := map[string]int{}
	for _, f := range r.Findings {
		// Which a code host takes no result without, of what is counted as well.
		if !strings.HasPrefix(f.File, ".claude/") {
			t.Errorf("%s is in %q, want a file of the project", f.Check, f.File)
		}
		if f.Check == "links" {
			more = append(more, f.Status+" "+f.Detail)
			continue
		}
		statuses[f.Status]++
	}
	if statuses[findings.Fail] != linksLookedAt.rows || statuses[findings.Warn] != linksLookedAt.rows {
		t.Errorf("the rows are %v, want %d of each", statuses, linksLookedAt.rows)
	}
	if want := []string{
		findings.Fail + " and 5 more like the ones above, to where credentials are kept, from a place a client reads; remove the ones you did not expect",
		findings.Warn + " and 5 more like the ones above, from a place a client reads; remove the ones you did not expect",
	}; !slices.Equal(more, want) {
		t.Errorf("the rest is %q, want %q", more, want)
	}
	if r.Findings[0].Status != findings.Fail {
		t.Errorf("the first row is %+v, want one of a credential", r.Findings[0])
	}
}

// A walk that stopped is a check that was not made, for something that whoever has the
// repository can put right: silence is for one that was seen whole, and so is an ok. What
// stopped it is what the report has, since a person looks for that.
func TestAWalkThatStoppedSaysWhatStoppedIt(t *testing.T) {
	small := linkBounds{looks: 400, steps: 400, depth: 64, rows: 20}
	fill := func(t *testing.T, project string, dirs ...string) {
		for _, dir := range dirs {
			for n := range 90 {
				writeClientFile(t, filepath.Join(project, dir, strconv.Itoa(n)), "")
			}
		}
	}
	for name, tc := range map[string]struct {
		bounds linkBounds
		has    func(t *testing.T, project string)
		// want is what stopped it in front of something of the project's own, and passed in front
		// of what a package manager put there alone.
		want, passed string
	}{
		"names": {small, func(t *testing.T, project string) { fill(t, project, "0", "1", "2", "3", "4", "5") }, tooManyNames, ""},
		"one directory": {linkBounds{looks: 1200, steps: 1200, depth: 64}, func(t *testing.T, project string) {
			for n := range 400 {
				writeClientFile(t, filepath.Join(project, "dist", strconv.Itoa(n)), "")
			}
		}, tooManyInOne, ""},
		"links": {linkBounds{looks: 30_000, steps: 3000, depth: 64}, func(t *testing.T, project string) {
			for n := range 150 {
				linked(t, filepath.Join(project, ".claude", "commands", strconv.Itoa(n)), "/"+strings.Repeat("x/../", 190)+"elsewhere")
			}
		}, tooManySteps, ""},
		"depth": {linkBounds{looks: 4000, steps: 4000, depth: 3}, func(t *testing.T, project string) {
			writeClientFile(t, filepath.Join(project, "a/b/c/d/e"), "")
		}, tooDeep, ""},

		"names of packages": {small, func(t *testing.T, project string) {
			fill(t, project, "src", "node_modules/a", "node_modules/b", "node_modules/c", "node_modules/d", "packages/x/node_modules/e")
		}, "", tooManyNames},
		"one directory of packages": {linkBounds{looks: 1200, steps: 1200, depth: 64}, func(t *testing.T, project string) {
			for n := range 400 {
				writeClientFile(t, filepath.Join(project, "node_modules", strconv.Itoa(n)), "")
			}
		}, "", tooManyInOne},
		"depth of packages": {linkBounds{looks: 4000, steps: 4000, depth: 5}, func(t *testing.T, project string) {
			writeClientFile(t, filepath.Join(project, "node_modules/a/node_modules/b/node_modules/c/x"), "")
		}, "", tooDeep},
		// A package manager makes no links that take long, and git tracks a directory of this name.
		"links in packages": {linkBounds{looks: 30_000, steps: 3000, depth: 64}, func(t *testing.T, project string) {
			for n := range 150 {
				linked(t, filepath.Join(project, "node_modules", "a", ".claude", "commands", strconv.Itoa(n)), "/"+strings.Repeat("x/../", 190)+"elsewhere")
			}
		}, tooManySteps, ""},
		// As it does one of another program's for version control, which is looked in before them.
		"what git tracks beside packages": {small, func(t *testing.T, project string) {
			fill(t, project, "node_modules/a", ".hg/a", ".hg/b", ".hg/c", ".hg/d", ".hg/e", ".hg/f")
		}, tooManyNames, ""},
	} {
		t.Run(name, func(t *testing.T) {
			home, project := projectWith(t, nil)
			tc.has(t, project)
			w := newLinkWalk(t.Context(), homePlacesOf(machine(home), readAnew), project, tc.bounds)
			w.walk()
			if stopped, passed := strings.Join(w.stopped, ", "), strings.Join(w.passed, ", "); stopped != tc.want || passed != tc.passed {
				t.Errorf("the walk was stopped by %q and passed over %q, want %q and %q", stopped, passed, tc.want, tc.passed)
			}
			r := &agentReport{}
			w.sayUnseen(r)
			status, failed, says := findings.Warn, 1, tc.want+" in this project, so not all of it was looked at for links out of it or to a credential"
			if tc.passed != "" {
				status, failed, says = findings.Info, 0, tc.passed+" in this project, so not everything in its node_modules was looked at for links — "
			}
			if len(r.Findings) != 1 || r.Findings[0].Status != status || r.Findings[0].Failed != failed || !strings.HasPrefix(r.Findings[0].Detail, says) {
				t.Errorf("the report has %+v, want %s and %q", r.Findings, status, says)
			}
		})
	}
}

// More packages than anybody looks through is what an ordinary project has, and nothing that
// whoever has it can put right: the command answers for it as for any other, and says so.
func TestAProjectOfManyPackagesIsNoFailedCheck(t *testing.T) {
	home, project := projectWith(t, map[string]string{"AGENTS.md": "/elsewhere/rules.md"})
	writeClientFile(t, filepath.Join(home, clientNamed(t, "claude").HomeDir, "settings.json"), `{}`)
	for i := range 900 {
		writeClientFile(t, filepath.Join(project, "node_modules", strconv.Itoa(i%3), strconv.Itoa(i)), "")
		writeClientFile(t, filepath.Join(project, "node_modules", "name"+strconv.Itoa(i)), "")
	}
	// The directory of a session in a package is come to after the ones it is in, which are the packages'.
	scoped := filepath.Join(project, "node_modules", "@scope", "one")
	writeClientFile(t, filepath.Join(scoped, "index.js"), "")
	had := linksLookedAt
	t.Cleanup(func() { linksLookedAt = had })
	linksLookedAt = linkBounds{looks: 200, steps: 200, depth: 64, rows: 20}
	for dir, whole := range map[string]bool{project: true, filepath.Join(project, "node_modules", "0"): false, scoped: false} {
		t.Chdir(dir)
		v, err := runClients(t.Context(), req(map[string]any{}).WithSurface(plugin.SurfaceCLI), testCatalog)
		if (err == nil) != whole {
			t.Fatalf("from %s the audit ends with %v", dir, err)
		}
		if err != nil {
			v = incomplete(t, err, "audit.clients.incomplete")
		}
		rows := v.(view.Table).Rows
		if !has(rows, findings.Warn, "AGENTS.md", "/elsewhere/rules.md") || whole && !has(rows, findings.Info, "links", "node_modules") {
			t.Errorf("from %s the rows are %q", dir, rows)
		}
	}
}

// Looking a name up under /net has the automounter call the host that the name begins with,
// which is one more thing a repository can put in a link. It is judged by its name.
func TestAHostInALinkIsNotCalled(t *testing.T) {
	home, project := projectWith(t, map[string]string{
		"AGENTS.md": "/net/host.example/x", "CLAUDE.md": "/NET/host.example/x", "GEMINI.md": "../via",
		".cursorrules": "/Network/Servers/host.example/." + "netrc",
	})
	linked(t, filepath.Join(home, "work", "via"), "/usr/../net/host.example/x")
	w := newLinkWalk(t.Context(), homePlacesOf(machine(home), readAnew), project, linksLookedAt)
	var asked []string
	called := func(at string) {
		if low := strings.ToLower(at); strings.HasPrefix(low, "/net") {
			asked = append(asked, at)
		}
	}
	// With another checkout to look for, which is what a path that is not in this one could be in.
	w.shared = filepath.Join(project, ".git")
	w.readlink = func(at string) (string, error) { called(at); return os.Readlink(at) }
	w.lstat = func(at string) (fs.FileInfo, error) { called(at); return os.Lstat(at) }
	w.walk()
	if len(asked) > 0 {
		t.Errorf("looked up %v", asked)
	}
	if got := readAnew.gitDirNamed(writtenAt(t, filepath.Join(project, "dot"), "gitdir: /net/host.example/x/.git/worktrees/x\n")); got != "" {
		t.Errorf("git's directory is looked for at %s", got)
	}
	var found []string
	for _, l := range w.found() {
		found = append(found, filepath.Base(l.at)+" "+l.status())
	}
	if want := []string{".cursorrules fail", "AGENTS.md warn", "CLAUDE.md warn", "GEMINI.md warn"}; !slices.Equal(found, want) {
		t.Errorf("the links are %v, want %v", found, want)
	}
}

// By another name of the root a link leads wherever the volume is that the name is for, and some
// programs go there. It is not followed, a file of the project is none by it, and a credential is
// one by what the path says.
func TestALinkByAnotherNameOfTheRootIsNamed(t *testing.T) {
	home, _ := projectWith(t, nil)
	home, err := filepath.EvalSymlinks(home)
	if err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(home, "work", "app")
	signIn := filepath.Join(home, filepath.FromSlash(clientNamed(t, "codex").HomeDir), filepath.FromSlash(clientNamed(t, "codex").SignIn[0].Path))
	for at, target := range map[string]string{
		"AGENTS.md": "/.nofollow" + signIn, "CLAUDE.md": "/.resolve/1" + signIn, "GEMINI.md": "/.vol/16777232/2" + signIn,
		".cursorrules": "/.nofollow" + project + "/docs/a.md", "AGENTS.override.md": "/.vol/16777232/2/net/host.example/x",
	} {
		linked(t, filepath.Join(project, at), target)
	}
	rows := linkRows(t, "~/work/app/")
	wantRows(t, rows, map[string]string{
		"AGENTS.md": findings.Fail, "CLAUDE.md": findings.Fail, "GEMINI.md": findings.Fail, ".cursorrules": findings.Warn, "AGENTS.override.md": findings.Warn,
	})
	for name, row := range rows {
		if !strings.Contains(row[2], ", which goes by a name that macOS has for the root directory") {
			t.Errorf("the row of %s is %q", name, row)
		}
	}
}

// A link that leads out may be one somebody meant, so there is no edit to paste for it.
func TestALinkHasNoFixToPaste(t *testing.T) {
	projectWith(t, map[string]string{"AGENTS.md": "../../" + netrc})
	v, err := runClients(t.Context(), req(map[string]any{"fix": true}).WithSurface(plugin.SurfaceCLI), testCatalog)
	if err != nil {
		t.Fatal(err)
	}
	if page, ok := v.(view.Sections); !ok || len(page.Items) != 0 {
		t.Errorf("--fix prints %+v", v)
	}
}
