package git

import (
	"cmp"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-billy/v5/osfs"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// touch moves the timestamp of the file at name, so that a status reads the
// file and does not take it for the one the index knows.
func touch(t *testing.T, dir, name string) {
	t.Helper()
	when := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(dir, name), when, when); err != nil {
		t.Fatal(err)
	}
}

// porcelain is a status as `git status --porcelain` prints it, in path order.
func porcelain(tbl view.Table) string {
	var lines []string
	for _, r := range tbl.Rows {
		lines = append(lines, (r[1] + r[2])[:2]+" "+r[0]+"\n")
	}
	return strings.Join(lines, "")
}

// changedByGit is `git status --porcelain` in path order, as rta lists it: a
// path git prints twice in the order it does, a rename under its new name.
func changedByGit(t *testing.T, dir string) string {
	t.Helper()
	type row struct{ path, line string }
	var rows []row
	fields := strings.Split(byGit(t, dir, "status", "--porcelain", "-z", "--untracked-files=all"), "\x00")
	for i := 0; i < len(fields)-1; i++ {
		state, path := fields[i][:3], fields[i][3:]
		named := path
		if state[0] == 'R' {
			i++
			named = fields[i] + " -> " + path
		}
		rows = append(rows, row{path, state + named + "\n"})
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].path < rows[j].path })
	var out strings.Builder
	for _, r := range rows {
		out.WriteString(r.line)
	}
	return out.String()
}

// numbered is the lines a diff adds and removes in each file, as
// `git diff --numstat` counts them.
func numbered(body string) string {
	var out []string
	var name string
	added, removed, binary, listed := 0, 0, false, false
	flush := func() {
		switch {
		case !listed:
		case binary:
			out = append(out, "-\t-\t"+name+"\n")
		default:
			out = append(out, strconv.Itoa(added)+"\t"+strconv.Itoa(removed)+"\t"+name+"\n")
		}
	}
	inHunk := false
	for _, line := range strings.Split(body, "\n") {
		switch {
		case strings.HasPrefix(line, "diff --git "):
			flush()
			name = line[strings.LastIndex(line, " b/")+3:]
			added, removed, binary, listed, inHunk = 0, 0, false, true, false
		case strings.HasPrefix(line, "Binary files "):
			binary = true
		case strings.HasPrefix(line, "@@ "):
			inHunk = true
		case inHunk && strings.HasPrefix(line, "+"):
			added++
		case inHunk && strings.HasPrefix(line, "-"):
			removed++
		}
	}
	flush()
	return strings.Join(out, "")
}

// asGit fails where what rta says of dir's working tree is not what git says of
// it: its status, and the lines of its diff against HEAD.
func asGit(t *testing.T, dir string) {
	t.Helper()
	listedAsGit(t, dir)
	if got, want := numbered(text(t, runDiff, req(t, dir, nil))), byGit(t, dir, "diff", "--no-renames", "--numstat", "HEAD"); got != want {
		t.Errorf("the diff changes\n%swhere git's changes\n%s", got, want)
	}
}

// listedAsGit is asGit for the status alone, where the diff shows more than
// git's: the files that are not tracked.
func listedAsGit(t *testing.T, dir string) {
	t.Helper()
	if got, want := porcelain(table(t, runStatus, req(t, dir, nil))), changedByGit(t, dir); got != want {
		t.Errorf("the status is\n%swhere git's is\n%s", got, want)
	}
}

// lineEndingCase is a file committed under one set of rules and looked at
// under another.
type lineEndingCase struct {
	stored string // what is committed, as it is: no rule converts it
	// The rules the working tree is then read under.
	attributes, info, deeper string // deeper is the directory sub's
	config                   []string
	name, onDisk             string // a.txt where name is ""
}

func (c lineEndingCase) repository(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	name := c.name
	if name == "" {
		name = "a.txt"
	}
	byGit(t, dir, "init", "-q", ".")
	writeFile(t, dir, name, c.stored)
	byGit(t, dir, "-c", "core.autocrlf=false", "add", name)
	byGit(t, dir, "commit", "-q", "-m", "initial")
	// The rules are committed so that the status is of the file alone.
	for file, content := range map[string]string{".gitattributes": c.attributes, "sub/.gitattributes": c.deeper} {
		if content != "" {
			writeFile(t, dir, file, content)
			byGit(t, dir, "add", file)
		}
	}
	byGit(t, dir, "commit", "-q", "--allow-empty", "-m", "rules")
	if c.info != "" {
		writeFile(t, dir, ".git/info/attributes", c.info)
	}
	for _, set := range c.config {
		key, value, _ := strings.Cut(set, "=")
		byGit(t, dir, "config", key, value)
	}
	writeFile(t, dir, name, c.onDisk)
	forgotten(t, dir, name)
	return dir
}

// forgotten has the index know nothing of the file at name but its content, so
// that git compares it and does not take it for modified by its size (resized).
func forgotten(t *testing.T, dir, name string) {
	t.Helper()
	entry, _, _ := strings.Cut(byGit(t, dir, "ls-files", "--stage", "--", name), "\t")
	fields := strings.Fields(entry)
	byGit(t, dir, "update-index", "--cacheinfo", fields[0]+","+fields[1]+","+name)
}

// A file git writes with CRLF is stored with LF, and git turns one into the
// other before it compares: git.status listed as modified, once its timestamp
// moved, a file git calls clean, and git.diff showed every line of it changed
// for one that was added. Each case is what git itself says of the same
// repository.
func TestAFileIsComparedWithItsLineEndingsAsGitStoresThem(t *testing.T) {
	const lf, crlf = "one\ntwo\n", "one\r\ntwo\r\n"
	// The rules git has for a file nobody said is text.
	const loneCR, nul, noText = "one\r\ntwo\rthree\r\n", "one\r\n\x00\r\n", "one\r\n\x01\x02\r\n"
	for name, c := range map[string]lineEndingCase{
		"no rule at all":                {stored: lf, onDisk: crlf},
		"text eol=crlf":                 {stored: lf, attributes: "*.txt text eol=crlf\n", onDisk: crlf},
		"text eol=crlf and a line more": {stored: lf, attributes: "*.txt text eol=crlf\n", onDisk: crlf + "three\r\n"},
		"text eol=crlf and LF on disk":  {stored: lf, attributes: "*.txt text eol=crlf\n", onDisk: lf},
		"eol=crlf alone":                {stored: lf, attributes: "*.txt eol=crlf\n", onDisk: crlf},
		"eol=lf alone":                  {stored: lf, attributes: "*.txt eol=lf\n", onDisk: crlf},
		"text":                          {stored: lf, attributes: "*.txt text\n", onDisk: crlf},
		"text of what is not":           {stored: "one\n\x00\n", attributes: "*.txt text\n", onDisk: nul},
		// Text on disk by the length of its ident, and not as it is stored: git finds no
		// CRLF to keep in that, and turns the one on disk.
		"text=auto, by its ident alone":    {stored: "$Id$\x01\r\n", attributes: "* text=auto ident\n", onDisk: "$Id: " + strings.Repeat("a", 200) + "$\x01\r\n"},
		"text=auto, of what was empty":     {stored: "", attributes: "* text=auto\n", onDisk: "one\n"},
		"text=auto":                        {stored: lf, attributes: "* text=auto\n", onDisk: crlf + "three\r\n"},
		"text=auto eol=crlf":               {stored: lf, attributes: "* text=auto eol=crlf\n", onDisk: crlf},
		"text=auto, a CR alone":            {stored: "one\ntwo\rthree\n", attributes: "* text=auto\n", onDisk: loneCR},
		"text=auto, a NUL":                 {stored: "one\n\x00\n", attributes: "* text=auto\n", onDisk: nul},
		"text=auto, bytes of no text":      {stored: "one\n\x01\x02\n", attributes: "* text=auto\n", onDisk: noText},
		"text=auto, an end-of-file mark":   {stored: "one\n\x1a", attributes: "* text=auto\n", onDisk: "one\r\n\x1a"},
		"text=auto, a CR at the end":       {stored: "one\n\r", attributes: "* text=auto\n", onDisk: "one\r\n\r"},
		"text, a CR at the end":            {stored: "one\n\r", attributes: "* text\n", onDisk: "one\r\n\r"},
		"text, two CRs and an LF":          {stored: "one\r\n", attributes: "* text\n", onDisk: "one\r\r\n"},
		"text=auto, stored with CRLF":      {stored: crlf, attributes: "* text=auto\n", onDisk: crlf},
		"the same and a line more":         {stored: crlf, attributes: "* text=auto\n", onDisk: crlf + "three\r\n"},
		"text, stored with CRLF":           {stored: crlf, attributes: "* text\n", onDisk: crlf},
		"text, stored with both":           {stored: "one\r\ntwo\n", attributes: "* text\n", onDisk: "one\r\ntwo\n"},
		"eol=crlf, stored with CRLF":       {stored: crlf, attributes: "* eol=crlf\n", onDisk: crlf},
		"-text":                            {stored: lf, attributes: "* -text\n", config: []string{"core.autocrlf=true"}, onDisk: crlf},
		"-text eol=crlf":                   {stored: lf, attributes: "* -text eol=crlf\n", onDisk: crlf},
		"-text, stored with CRLF":          {stored: crlf, attributes: "* -text\n", onDisk: crlf},
		"binary":                           {stored: lf, attributes: "* binary\n", config: []string{"core.autocrlf=true"}, onDisk: crlf},
		"!text over text":                  {stored: lf, attributes: "* text\n*.txt !text\n", onDisk: crlf},
		"text of an unknown value":         {stored: lf, attributes: "* text=maybe\n", onDisk: crlf},
		"text=input":                       {stored: lf, attributes: "* text=input\n", onDisk: crlf},
		"crlf, text's older name":          {stored: lf, attributes: "* crlf\n", onDisk: crlf},
		"-crlf":                            {stored: lf, attributes: "* -crlf\n", config: []string{"core.autocrlf=true"}, onDisk: crlf},
		"text over crlf":                   {stored: lf, attributes: "* -crlf text\n", onDisk: crlf},
		"core.autocrlf=true":               {stored: lf, config: []string{"core.autocrlf=true"}, onDisk: crlf + "three\r\n"},
		"core.autocrlf=input":              {stored: lf, config: []string{"core.autocrlf=InPut"}, onDisk: crlf},
		"core.autocrlf=false":              {stored: lf, config: []string{"core.autocrlf=false"}, onDisk: crlf},
		"core.autocrlf, stored with CRLF":  {stored: crlf, config: []string{"core.autocrlf=true"}, onDisk: crlf + "three\r\n"},
		"core.eol alone":                   {stored: lf, config: []string{"core.eol=crlf"}, onDisk: crlf},
		"core.eol and text":                {stored: lf, attributes: "* text\n", config: []string{"core.eol=lf"}, onDisk: crlf},
		"the last line that matches":       {stored: lf, attributes: "*.txt text\n*.txt -text\n", onDisk: crlf},
		"the last word of a line":          {stored: lf, attributes: "*.txt text -text\n", onDisk: crlf},
		"info/attributes over the root's":  {stored: lf, attributes: "*.txt -text\n", info: "*.txt text\n", onDisk: crlf},
		"a directory's over the root's":    {stored: lf, attributes: "*.txt -text\n", deeper: "*.txt text\n", name: "sub/a.txt", onDisk: crlf},
		"a directory's of its own":         {stored: lf, deeper: "/a.txt text\n", name: "sub/a.txt", onDisk: crlf},
		"a path from the root":             {stored: lf, attributes: "sub/*.txt text\n", name: "sub/a.txt", onDisk: crlf},
		"a path under two stars":           {stored: lf, attributes: "sub/**/a.txt text\n", name: "sub/x/y/a.txt", onDisk: crlf},
		"a directory's name":               {stored: lf, attributes: "sub/ text\n", name: "sub/a.txt", onDisk: crlf},
		"a file's name and a slash":        {stored: lf, attributes: "a.txt/ text\n", onDisk: crlf},
		"a bracket expression":             {stored: lf, attributes: "[!b-z].txt text\n", onDisk: crlf},
		"a quoted pattern":                 {stored: lf, attributes: "\"a \\142.txt\" text\n", name: "a b.txt", onDisk: crlf},
		"a macro":                          {stored: lf, attributes: "[attr]dos text eol=crlf\n*.txt dos\n", onDisk: crlf},
		"a macro in a macro":               {stored: lf, attributes: "[attr]win dos\n[attr]dos text\n*.txt win\n", onDisk: crlf},
		"a macro unset":                    {stored: lf, attributes: "[attr]dos text\n*.txt -dos\n", onDisk: crlf},
		"a macro of a directory's":         {stored: lf, deeper: "[attr]dos text\n*.txt dos\n", name: "sub/a.txt", onDisk: crlf},
		"info's macro over the root's":     {stored: lf, attributes: "[attr]dos -text\n*.txt dos\n", info: "[attr]dos text\n", onDisk: crlf},
		"a comment":                        {stored: lf, attributes: "#*.txt text\n", onDisk: crlf},
		"a negated pattern":                {stored: lf, attributes: "!*.txt text\n", onDisk: crlf},
		"a line git refuses":               {stored: lf, attributes: "*.txt text\n*.txt -text no^name\n", onDisk: crlf},
		"a line git finds too long":        {stored: lf, attributes: "*.txt text\n*.txt -text " + strings.Repeat("x", 2048) + "\n", onDisk: crlf},
		"a byte order mark and CRLF lines": {stored: lf, attributes: string(rune(0xFEFF)) + "*.txt text\r\n", onDisk: crlf},
		"a value after a minus":            {stored: lf, attributes: "* text\n*.txt -text=auto\n", onDisk: crlf},
		"a filter nobody defined":          {stored: lf, attributes: "* text filter=none\n", onDisk: crlf},
		"a filter that runs nothing":       {stored: lf, attributes: "* text filter=x\n", config: []string{"filter.x.smudge=false"}, onDisk: crlf},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := c.repository(t)
			// git shows a file given -diff, as binary is, as a binary one.
			if name == "binary" {
				writeFile(t, dir, ".git/info/attributes", "* diff\n")
			}
			asGit(t, dir)
			// And again once git has compared it, where it knows its size.
			_ = exec.Command("git", "-C", dir, "update-index", "-q", "--refresh").Run()
			touch(t, dir, cmp.Or(c.name, "a.txt"))
			asGit(t, dir)
		})
	}
}

// A file that is not the size git last saw is modified to git whatever it
// holds, and so it is here; it has no line of a diff.
func TestAFileOfAnotherSizeIsModifiedAsGitHasIt(t *testing.T) {
	for name, c := range map[string]struct{ attributes, before, after string }{
		"CRLF where LF was added": {"* text\n", "one\ntwo\n", "one\r\ntwo\r\n"},
		"LF where CRLF was added": {"* text\n", "one\r\ntwo\r\n", "one\ntwo\n"},
		"the same under auto":     {"* text=auto\n", "one\r\ntwo\r\n", "one\ntwo\n"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			byGit(t, dir, "init", "-q", ".")
			writeFile(t, dir, ".gitattributes", c.attributes)
			writeFile(t, dir, "a.txt", c.before)
			touch(t, dir, "a.txt")
			byGit(t, dir, "add", ".")
			byGit(t, dir, "commit", "-q", "-m", "initial")
			writeFile(t, dir, "a.txt", c.after)
			if got := changedByGit(t, dir); got != " M a.txt\n" {
				t.Fatalf("git's status is %q, and the case is of a file it calls modified", got)
			}
			asGit(t, dir)
		})
	}
}

// What is staged is compared with HEAD as it was stored, and what is on disk
// since with what is staged.
func TestAStagedFileIsDiffedAsItWasStored(t *testing.T) {
	dir := lineEndingCase{stored: "one\n", attributes: "* text eol=crlf\n", onDisk: "one\r\ntwo\r\n"}.repository(t)
	writeFile(t, dir, "new.txt", "new\r\n")
	byGit(t, dir, "add", "a.txt", "new.txt")
	asGit(t, dir)
	writeFile(t, dir, "a.txt", "one\r\ntwo\r\nthree\r\n")
	asGit(t, dir)
	if body := text(t, runDiff, req(t, dir, nil)); strings.Contains(body, "\r") {
		t.Errorf("the diff holds a CR git stores none of:\n%q", body)
	}
}

// The .gitattributes git reads where the working tree has none is the index's.
func TestTheIndexGivesTheAttributesTheWorkingTreeLacks(t *testing.T) {
	dir := lineEndingCase{stored: "one\n", attributes: "* text\n", onDisk: "one\r\n"}.repository(t)
	if err := os.Remove(filepath.Join(dir, ".gitattributes")); err != nil {
		t.Fatal(err)
	}
	asGit(t, dir)
}

// core.autocrlf set with no value at all is true, as git reads it.
func TestAutoCRLFWithNoValueIsOn(t *testing.T) {
	dir := lineEndingCase{stored: "one\n", onDisk: "one\r\n"}.repository(t)
	config, err := os.ReadFile(filepath.Join(dir, ".git", "config"))
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, ".git/config", string(config)+"[core]\n\tautocrlf\n")
	asGit(t, dir)
}

// A mode that changed is a change whatever the line endings are.
func TestAModeIsComparedBesideTheLineEndings(t *testing.T) {
	dir := lineEndingCase{stored: "one\n", attributes: "* text\n", onDisk: "one\r\n"}.repository(t)
	if err := os.Chmod(filepath.Join(dir, "a.txt"), 0o755); err != nil {
		t.Fatal(err)
	}
	asGit(t, dir)
}

// A filter is a program the repository chooses, and neither it nor what it
// would answer is anything a read may have: a file git compares through one is
// listed as not compared, never as modified, and never as clean where its bytes
// are not the ones stored.
func TestAFileBehindAFilterIsNotComparedAndTheFilterNeverRun(t *testing.T) {
	ran := filepath.Join(t.TempDir(), "ran")
	dir := lineEndingCase{
		stored: "pointer\n", attributes: "*.bin filter=big\n", onDisk: "the whole of it\n", name: "a.bin",
		config: []string{"filter.big.clean=touch " + ran + "; echo pointer", "filter.big.process=touch " + ran},
	}.repository(t)
	writeFile(t, dir, "same.txt", "x\n")
	tbl := table(t, runStatus, req(t, dir, nil))
	if row := rowFor(t, tbl, "Path", "a.bin"); row[1] != " " || row[2] != "not compared" {
		t.Errorf("a.bin is listed as %q", row)
	}
	if len(tbl.Warnings) != 1 || tbl.Warnings[0].Code != "git.status.filter" ||
		!strings.Contains(tbl.Warnings[0].Message, "(big)") || !strings.HasSuffix(tbl.Warnings[0].Message, ": a.bin") {
		t.Errorf("warnings %+v, want git.status.filter naming the filter and the file", tbl.Warnings)
	}
	body := text(t, runDiff, req(t, dir, nil))
	if !strings.Contains(body, "a.bin not compared: git reads it through the filter big first") || strings.Contains(body, "the whole of it") {
		t.Errorf("the diff:\n%s", body)
	}
	kv, err := runOverview(context.Background(), req(t, dir, nil))
	if err != nil {
		t.Fatal(err)
	}
	if got := pairValue(t, kv, "working tree"); got != "1 untracked, 1 not compared" {
		t.Errorf("the overview says %q", got)
	}
	if n, counted := kv.(view.KeyValue).Numbers["modified"]; counted {
		t.Errorf("the overview counts %v modified, and one file was not compared", n)
	}

	// The bytes stored, a mode that changed and another size than git last saw:
	// none needs the filter.
	writeFile(t, dir, "a.bin", "pointer\n")
	if got := porcelain(table(t, runStatus, req(t, dir, nil))); got != "?? same.txt\n" {
		t.Errorf("with the bytes stored:\n%s", got)
	}
	writeFile(t, dir, "a.bin", "the whole of it\n")
	if err := os.Chmod(filepath.Join(dir, "a.bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := porcelain(table(t, runStatus, req(t, dir, nil))); got != " M a.bin\n?? same.txt\n" {
		t.Errorf("with another mode:\n%s", got)
	}
	if body := text(t, runDiff, req(t, dir, nil)); !strings.Contains(body, "a.bin changed, not diffed: git reads it through the filter big") ||
		strings.Contains(body, "the whole of it") {
		t.Errorf("the diff with another mode:\n%s", body)
	}
	writeFile(t, dir, "a.bin", "pointer\n")
	if err := os.Chmod(filepath.Join(dir, "a.bin"), 0o644); err != nil {
		t.Fatal(err)
	}
	touch(t, dir, "a.bin")
	byGit(t, dir, "-c", "filter.big.clean=", "-c", "filter.big.process=", "update-index", "-q", "--refresh")
	writeFile(t, dir, "a.bin", "the whole of it\n")
	if got := porcelain(table(t, runStatus, req(t, dir, nil))); got != " M a.bin\n?? same.txt\n" {
		t.Errorf("with another size:\n%s", got)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("the filter was run")
	}
}

// A file staged through a filter and not touched since is what the filter made
// of it, which the index holds.
func TestAFileStagedThroughAFilterIsDiffedAsItWasStored(t *testing.T) {
	dir := lineEndingCase{stored: "x\n", attributes: "*.bin filter=big\n", onDisk: "x\n"}.repository(t)
	byGit(t, dir, "config", "filter.big.clean", "echo pointer; cat >/dev/null")
	writeFile(t, dir, "a.bin", "the whole of it\n")
	byGit(t, dir, "add", "a.bin")
	body := text(t, runDiff, req(t, dir, nil))
	if !strings.Contains(body, "\n+pointer\n") || strings.Contains(body, "the whole of it") {
		t.Errorf("the diff of a file staged through a filter:\n%s", body)
	}
}

// A submodule whose only change is a file behind a filter is not compared
// either.
func TestASubmoduleWithOnlyFilteredFilesIsNotCompared(t *testing.T) {
	lib := lineEndingCase{stored: "pointer\n", attributes: "*.bin filter=big\n", onDisk: "pointer\n", name: "a.bin"}.repository(t)
	dir := t.TempDir()
	byGit(t, dir, "init", "-q", ".")
	byGit(t, dir, "-c", "protocol.file.allow=always", "submodule", "--quiet", "add", lib, "lib")
	byGit(t, dir, "commit", "-q", "-m", "lib")
	byGit(t, filepath.Join(dir, "lib"), "config", "filter.big.clean", "echo pointer; cat >/dev/null")
	writeFile(t, dir, "lib/a.bin", "the whole of it\n")
	forgotten(t, filepath.Join(dir, "lib"), "a.bin")
	if got := table(t, runStatus, req(t, dir, nil)); len(got.Rows) != 1 || got.Rows[0][2] != "not compared" || len(got.Warnings) != 1 {
		t.Errorf("rows %q, warnings %+v", got.Rows, got.Warnings)
	}
	writeFile(t, dir, "lib/new.txt", "x\n")
	if got := table(t, runStatus, req(t, dir, nil)); len(got.Rows) != 1 || got.Rows[0][2] != "M" || len(got.Warnings) != 0 {
		t.Errorf("with another change in it: rows %q, warnings %+v", got.Rows, got.Warnings)
	}
}

// An attribute file past the bounds, or one git does not follow, is not
// applied, and every answer that would have used it says so.
func TestAnAttributeFileThatIsNotAppliedIsNamed(t *testing.T) {
	dir := lineEndingCase{stored: "one\n", attributes: "* text\n# " + strings.Repeat("x", 100) + "\n", onDisk: "one\r\n"}.repository(t)
	check := func(t *testing.T, why string) {
		t.Helper()
		tbl := table(t, runStatus, req(t, dir, nil))
		rowFor(t, tbl, "Path", "a.txt")
		if len(tbl.Warnings) != 1 || tbl.Warnings[0].Code != "git.status.attributes" ||
			!strings.Contains(tbl.Warnings[0].Message, ".gitattributes ("+why) {
			t.Errorf("warnings %+v, want git.status.attributes and %q", tbl.Warnings, why)
		}
		if body := text(t, runDiff, req(t, dir, nil)); !strings.Contains(body, "1 attribute file not applied") {
			t.Errorf("the diff does not say it:\n%s", body)
		}
		kv, err := runOverview(context.Background(), req(t, dir, nil))
		if err != nil {
			t.Fatal(err)
		}
		if got := pairValue(t, kv, "working tree"); !strings.HasSuffix(got, ", 1 attribute file not applied") {
			t.Errorf("the overview says %q", got)
		}
	}
	t.Run("bytes", func(t *testing.T) {
		lowerIgnoreBounds(t, 50, 100)
		check(t, "110 B, past the 50 B of attribute files one status reads")
	})
	t.Run("patterns", func(t *testing.T) {
		lowerIgnoreBounds(t, 1<<20, 0)
		check(t, "1 pattern, past the 0 patterns one status applies")
	})
	t.Run("link", func(t *testing.T) {
		if err := os.Rename(filepath.Join(dir, ".gitattributes"), filepath.Join(dir, "elsewhere")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("elsewhere", filepath.Join(dir, ".gitattributes")); err != nil {
			t.Fatal(err)
		}
		check(t, "a symbolic link")
	})
}

// Over MCP the attribute files are read as the working tree is, and one that is
// a link out of the roots is not.
func TestTheAttributesAreReadInsideTheRootsOverMCP(t *testing.T) {
	dir := lineEndingCase{stored: "one\n", info: "* text\n", onDisk: "one\r\n"}.repository(t)
	mcp := func() plugin.Request { return guarded(t, dir, dir).WithSurface(plugin.SurfaceMCP) }
	if tbl := table(t, runStatus, mcp()); len(tbl.Rows) != 0 || len(tbl.Warnings) != 0 {
		t.Errorf("rows %q, warnings %+v, want neither", tbl.Rows, tbl.Warnings)
	}
	outside := filepath.Join(t.TempDir(), "attributes")
	info := filepath.Join(dir, ".git", "info", "attributes")
	if err := os.Rename(info, outside); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, info); err != nil {
		t.Fatal(err)
	}
	tbl := table(t, runStatus, mcp())
	rowFor(t, tbl, "Path", "a.txt")
	if len(tbl.Warnings) != 1 || !strings.Contains(tbl.Warnings[0].Message, ".git/info/attributes (") {
		t.Errorf("warnings %+v, want the file named as not applied", tbl.Warnings)
	}
}

// Two lines go-git's own reader of these files ends the process on are read as
// git reads them.
func TestALineThatEndsGoGitsReaderIsRead(t *testing.T) {
	for name, attributes := range map[string]string{
		"a pair of quotes": "\"\"\n* text\n", "a directory": "sub/ text\n", "quotes alone": "\"\n\" text\n", "a macro of no name": "[attr]\n[attr] x\n",
	} {
		t.Run(name, func(t *testing.T) {
			asGit(t, lineEndingCase{stored: "one\n", attributes: attributes, name: "sub/a.txt", onDisk: "one\r\n"}.repository(t))
		})
	}
}

// Matching attributes stops with the call's time, as matching ignore patterns
// does, a pattern of no wildcard as one of many.
func TestTheAttributeMatchingStopsAtTheTime(t *testing.T) {
	for _, pattern := range []string{"no-wildcard", strings.Repeat("*a", 20) + "b"} {
		dir := t.TempDir()
		writeFile(t, dir, ".gitattributes", strings.Repeat(pattern+" text\n", 1000))
		budget := &statusBudget{ctx: context.Background(), deadline: time.Now().Add(time.Hour)}
		read := newAttributesRead(nil, osfs.New(dir), nil, indexLookup(nil), nil, false, budget)
		if read.of("a"); budget.over != nil {
			t.Fatalf("%q: %v with an hour left", pattern, budget.over)
		}
		budget.deadline = time.Now()
		if read.of(strings.Repeat("a", 200)); budget.over == nil {
			t.Errorf("%q: matched against every line, past the time", pattern)
		}
	}
}

// However a file is cut as it is read, what is counted of it and what becomes
// of its line endings are the same.
func TestLineEndingsAreReadAcrossTheCutsOfARead(t *testing.T) {
	const content = "\r\r\n\n\r\na\rb\r\n\r"
	want := strings.ReplaceAll(content, "\r\n", "\n")
	for size := 1; size <= len(content); size++ {
		var out strings.Builder
		var seen textStats
		lf := lfWriter{to: stored{&out}}
		for rest := content; rest != ""; {
			n := min(size, len(rest))
			_, _ = io.WriteString(&seen, rest[:n])
			if _, e := io.WriteString(&lf, rest[:n]); e != nil {
				t.Fatal(e)
			}
			rest = rest[n:]
		}
		if e := lf.Close(); e != nil {
			t.Fatal(e)
		}
		if out.String() != want || seen.crlf != 3 || seen.loneCR != 2 {
			t.Errorf("%d bytes at a time: %q, %d CRLF, %d CR", size, out.String(), seen.crlf, seen.loneCR)
		}
	}
}

func pairValue(t *testing.T, v view.View, key string) string {
	t.Helper()
	for _, p := range v.(view.KeyValue).Pairs {
		if p.Key == key {
			return p.Value
		}
	}
	t.Fatalf("no %q line in %+v", key, v)
	return ""
}
