package git

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/pathguard"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// attributeWarning is the warning of a status that names the attribute files it
// did not apply, nil where it has none.
func attributeWarning(tbl view.Table) *view.Error {
	for i := range tbl.Warnings {
		if tbl.Warnings[i].Code == "git.status.attributes" {
			return &tbl.Warnings[i]
		}
	}
	return nil
}

// git reads attributes outside the repository too, from the file
// core.attributesFile names or its default, and a file they give `text` was
// listed as modified for its line endings and diffed whole. Each case is what
// git says of the same repository on the same machine.
func TestTheAttributesFileGitReadsIsApplied(t *testing.T) {
	const lf, crlf = "one\ntwo\n", "one\r\ntwo\r\n"
	for name, c := range map[string]struct {
		lineEndingCase
		gitconfig string
		home      map[string]string // the files of the home directory
		xdg       string            // XDG_CONFIG_HOME, in it
	}{
		"git's default": {home: map[string]string{".config/git/attributes": "*.txt text\n"}},
		"of XDG_CONFIG_HOME": {xdg: "xdg", home: map[string]string{
			"xdg/git/attributes": "*.txt text\n", ".config/git/attributes": "*.txt -text\n"}},
		"not the default where XDG_CONFIG_HOME is set": {xdg: "xdg", home: map[string]string{".config/git/attributes": "*.txt text\n"}},
		"named": {gitconfig: "[core]\n\tattributesFile = ~/mine\n", home: map[string]string{
			"mine": "*.txt text\n", ".config/git/attributes": "*.txt -text\n"}},
		"named as nothing": {gitconfig: "[core]\n\tattributesFile =\n", home: map[string]string{".config/git/attributes": "*.txt text\n"}},
		"named as the null device": {gitconfig: "[core]\n\tattributesFile = /dev/null\n",
			home: map[string]string{".config/git/attributes": "*.txt text\n"}},
		"named and not there": {gitconfig: "[core]\n\tattributesFile = ~/none\n"},
		"named by the repository, from the root of its working tree": {
			lineEndingCase: lineEndingCase{name: "sub/a.txt", config: []string{"core.attributesFile=.git/mine"}},
			home:           map[string]string{".config/git/attributes": "*.txt -text\n"}},
		"under the root's": {lineEndingCase: lineEndingCase{attributes: "*.txt -text\n"},
			home: map[string]string{".config/git/attributes": "*.txt text\n"}},
		"under a directory's": {lineEndingCase: lineEndingCase{name: "sub/a.txt", deeper: "*.txt -text\n"},
			home: map[string]string{".config/git/attributes": "*.txt text\n"}},
		"under info/attributes": {lineEndingCase: lineEndingCase{info: "*.txt -text\n"},
			home: map[string]string{".config/git/attributes": "*.txt text\n"}},
		"of a path from the root": {lineEndingCase: lineEndingCase{name: "sub/a.txt"},
			home: map[string]string{".config/git/attributes": "sub/*.txt text\n"}},
		"with a macro": {lineEndingCase: lineEndingCase{attributes: "*.txt dos\n"},
			home: map[string]string{".config/git/attributes": "[attr]dos text\n"}},
		"with a macro the root's defines too": {lineEndingCase: lineEndingCase{attributes: "[attr]dos -text\n"},
			home: map[string]string{".config/git/attributes": "[attr]dos text\n*.txt dos\n"}},
		"-diff": {home: map[string]string{".config/git/attributes": "*.txt -diff\n"}},
	} {
		t.Run(name, func(t *testing.T) {
			home := machineConfig(t, c.gitconfig)
			if c.xdg != "" {
				t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, c.xdg))
			}
			for file, content := range c.home {
				writeFile(t, home, file, content)
			}
			c.stored, c.onDisk = lf, crlf
			dir := c.repository(t)
			writeFile(t, dir, ".git/mine", "*.txt text\n")
			asGit(t, dir)
			if tbl := table(t, runStatus, req(t, dir, nil)); len(tbl.Warnings) != 0 {
				t.Errorf("warnings %+v, want none", tbl.Warnings)
			}
		})
	}
	t.Run("a link out of its directory", func(t *testing.T) {
		home := machineConfig(t, "")
		writeFile(t, home, "dotfiles/attributes", "*.txt text\n")
		writeFile(t, home, ".config/git/config", "")
		if err := os.Symlink(filepath.Join(home, "dotfiles", "attributes"), filepath.Join(home, ".config", "git", "attributes")); err != nil {
			t.Fatal(err)
		}
		dir := lineEndingCase{stored: lf, onDisk: crlf}.repository(t)
		asGit(t, dir)
		if tbl := table(t, runStatus, req(t, dir, nil)); len(tbl.Rows) != 0 || len(tbl.Warnings) != 0 {
			t.Errorf("rows %q, warnings %+v, want neither", tbl.Rows, tbl.Warnings)
		}
	})
}

// A commit is shown as those attributes have it too, in a bare repository from
// a name taken from the repository itself.
func TestTheAttributesFileIsReadForACommit(t *testing.T) {
	src := binaryByAttributes(t, "")
	byGit(t, src, "commit", "-qam", "two")
	bare := filepath.Join(t.TempDir(), "bare.git")
	byGit(t, src, "clone", "-q", "--bare", ".", bare)
	home := machineConfig(t, "[core]\n\tattributesFile = mine\n")
	writeFile(t, home, ".config/git/attributes", "")
	for _, dir := range []string{src, bare} {
		writeFile(t, dir, "mine", "*.txt -diff\n")
		got := patchLines(text(t, runDiff, req(t, dir, map[string]any{"commit": "HEAD"})))
		want := patchLines(byGit(t, dir, "show", "--format=", "--no-color"))
		if got != want || !strings.Contains(got, "Binary files ") {
			t.Errorf("the diff is\n%s\nwhere git's is\n%s", got, want)
		}
	}
}

// Each build of git has a file of its own for the whole machine, beside its
// system config, and the operator's wins over it.
func TestTheMachinesAttributesAreRead(t *testing.T) {
	home := machineConfig(t, "")
	systemGitConfigs = []string{filepath.Join(home, "etc", "gitconfig"), filepath.Join(home, "brew", "gitconfig")}
	dir := lineEndingCase{stored: "one\n", onDisk: "one\r\n"}.repository(t)
	clean := func(why string, want bool) {
		t.Helper()
		if got := len(table(t, runStatus, req(t, dir, nil)).Rows) == 0; got != want {
			t.Errorf("%s: clean is %v", why, got)
		}
	}
	clean("with none", false)
	writeFile(t, home, "brew/gitattributes", "*.txt text\n")
	clean("with one", true)
	t.Setenv("GIT_ATTR_NOSYSTEM", "1")
	clean("with GIT_ATTR_NOSYSTEM", false)
	t.Setenv("GIT_ATTR_NOSYSTEM", "0")
	writeFile(t, home, ".config/git/attributes", "*.txt -text\n")
	clean("under the operator's", false)
	writeFile(t, home, ".config/git/attributes", "")

	writeFile(t, home, "brew/gitattributes", "")
	writeFile(t, home, "tools/usr/share/git-core/gitattributes", "*.txt text\n")
	clean("with one of developer tools nobody chose", false)
	t.Setenv("DEVELOPER_DIR", filepath.Join(home, "tools"))
	clean("with the developer tools'", true)
}

// A core.attributesFile the repository's own config names is a path a caller can
// write, and could name any file on the machine: over MCP it is put to the gate
// first, and one outside the root is not applied, and named. One the operator's
// own config names is theirs, read wherever it is.
func TestAnAttributesFileTheRepositoryNamesIsPutToTheGate(t *testing.T) {
	home := machineConfig(t, "")
	outside := filepath.Join(home, "outside")
	writeFile(t, home, "outside", "*.txt text -diff\n")
	dir := lineEndingCase{stored: "one\n", onDisk: "one\r\n", config: []string{"core.attributesFile=" + outside}}.repository(t)
	g, err := pathguard.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	mcp := func(set map[string]any) plugin.Request {
		return req(t, dir, set).WithConfinement(g.Check).WithSurface(plugin.SurfaceMCP)
	}
	if tbl := table(t, runStatus, req(t, dir, nil)); len(tbl.Rows) != 0 {
		t.Errorf("at a terminal, rows %q, want none", tbl.Rows)
	}
	tbl := table(t, runStatus, mcp(nil))
	rowFor(t, tbl, "Path", "a.txt")
	if w := attributeWarning(tbl); w == nil || !strings.Contains(w.Message, outside+" (the path gate refuses it") {
		t.Errorf("over MCP, warnings %+v, want the file outside the root named as refused", tbl.Warnings)
	}
	for _, set := range []map[string]any{nil, {"commit": "HEAD~1"}} {
		if body := text(t, runDiff, mcp(set)); !strings.Contains(body, outside+" (the path gate refuses it") || !strings.Contains(body, "+one") {
			t.Errorf("over MCP, the diff of %v applies the file outside the root, or does not name it:\n%s", set, body)
		}
	}

	link := filepath.Join(dir, ".git", "inside")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	byGit(t, dir, "config", "core.attributesFile", ".git/inside")
	tbl = table(t, runStatus, mcp(nil))
	rowFor(t, tbl, "Path", "a.txt")
	if w := attributeWarning(tbl); w == nil || !strings.Contains(w.Message, link+" (the path gate refuses it") {
		t.Errorf("over MCP, warnings %+v, want a link out of the root named as refused", tbl.Warnings)
	}

	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, ".git/inside", "*.txt text\n")
	if tbl := table(t, runStatus, mcp(nil)); len(tbl.Rows) != 0 || len(tbl.Warnings) != 0 {
		t.Errorf("over MCP, rows %q, warnings %+v, want neither: the file inside the root is read", tbl.Rows, tbl.Warnings)
	}

	byGit(t, dir, "config", "--unset", "core.attributesFile")
	writeFile(t, home, ".gitconfig", "[core]\n\tattributesFile = "+outside+"\n")
	if tbl := table(t, runStatus, mcp(nil)); len(tbl.Rows) != 0 || len(tbl.Warnings) != 0 {
		t.Errorf("over MCP, rows %q, warnings %+v, want neither: the operator's own file is read", tbl.Rows, tbl.Warnings)
	}
}

// One past the bounds, one with no value and one whose place this cannot tell
// are named as not applied, as an excludes file is, and the operator's own is
// held to the bounds before the working tree's.
func TestAnAttributesFileThatIsNotAppliedIsNamed(t *testing.T) {
	for name, c := range map[string]struct{ gitconfig, content, tree, want string }{
		"no value": {gitconfig: "[core]\n\tattributesFile\n", want: "core.attributesFile ("},
		"a user nobody is": {gitconfig: "[core]\n\tattributesFile = ~no-such-user-here/a\n",
			want: "core.attributesFile (the file it names is not one this can tell"},
		"bytes":       {content: "* text\n# " + strings.Repeat("x", 100) + "\n", want: "attributes (110 B, past the 90 B of attribute files"},
		"held first":  {content: "* -text\n", tree: "*.a text\n*.b text\n* text\n", want: ".gitattributes (3 patterns, which with those read before it"},
		"a directory": {want: "attributes (not a regular file"},
	} {
		t.Run(name, func(t *testing.T) {
			home := machineConfig(t, "")
			dir := lineEndingCase{stored: "one\n", attributes: c.tree, onDisk: "one\r\n"}.repository(t)
			lowerIgnoreBounds(t, 90, 3)
			writeFile(t, home, ".gitconfig", c.gitconfig)
			if c.content != "" {
				writeFile(t, home, ".config/git/attributes", c.content)
			} else if err := os.MkdirAll(filepath.Join(home, ".config", "git", "attributes"), 0o755); err != nil {
				t.Fatal(err)
			}
			tbl := table(t, runStatus, req(t, dir, nil))
			rowFor(t, tbl, "Path", "a.txt")
			if w := attributeWarning(tbl); w == nil || !strings.HasPrefix(w.Message, "1 attribute file not applied") || !strings.Contains(w.Message, c.want) {
				t.Errorf("warnings %+v, want one naming %q", tbl.Warnings, c.want)
			}
		})
	}
}
