package app

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/this-is-tobi/rta/internal/pluginhost"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The scaffold is what a stranger's first fifteen minutes actually consist
// of, so it is a working plugin rather than a skeleton with TODOs in it.
//
// The difference matters more than it sounds. A template full of `// TODO:
// implement` means the author's first run fails, and their first experience
// of the SDK is debugging generated code they did not write. A template that
// builds and answers correctly means the first run *works*, and every edit
// after that is a change to something known-good — which is also the only way
// to tell "I broke it" from "it never worked".

// namePattern is what a plugin namespace may be.
//
// It is the CLI's own grammar rather than an arbitrary restriction: the name
// becomes a cobra command (`rta <name> ...`), the prefix of every capability
// ID (`<name>.thing`), and part of a binary filename. Anything with a dot in
// it would produce a capability ID with two, which the three-segment ID rule
// already gives a different meaning.
var namePattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,30}$`)

func checkName(name string) *view.Error {
	if namePattern.MatchString(name) {
		return nil
	}
	return view.Errorf("plugin.badname", "%q is not a usable plugin name", name).
		WithHint("lower-case letters, digits and dashes, starting with a letter — " +
			"it becomes `rta " + "<name>" + " ...`, the prefix of every capability ID, " +
			"and part of the binary filename")
}

// modulePattern is the grammar of a module path, which golang.org/x/mod/module
// documents: elements of letters, digits and -._~+, where none is empty and none
// ends in a dot.
var modulePattern = regexp.MustCompile(`^([A-Za-z0-9._~+-]*[A-Za-z0-9_~+-]/)*[A-Za-z0-9._~+-]*[A-Za-z0-9_~+-]$`)

// notModules are the paths of that grammar the go command refuses all the same, or
// takes and then builds no package at.
var notModules = []*regexp.Regexp{
	// An import path opens with none of these, and neither does the folder of a
	// main package, which its last element names.
	regexp.MustCompile(`^[~+-]|/[~+-][^/]*$`),
	// A file no Windows has, and what a Windows short name looks like.
	regexp.MustCompile(`(?i)(^|/)(con|prn|aux|nul|com[1-9]|lpt[1-9]|[^./]*~[0-9]+)([./]|$)`),
	// A major version is written from v2 on, and is a number alone.
	regexp.MustCompile(`/v(0[0-9.]*|1|[0-9]*\.[0-9.]*)$`),
	// Words go.mod and the go command keep for themselves.
	regexp.MustCompile(`^(go|toolchain|std|cmd|all|tool|work|C)$`),
}

// gopkgVersion ends every path of gopkg.in, which writes the major version after a
// dot, and writes v0 and v1 too.
var gopkgVersion = regexp.MustCompile(`\.v(0|[1-9][0-9]*(-unstable)?)$`)

// checkModule holds --module to a path the go command takes and builds a plugin
// at. It is written into go.mod as it is given, where a space leaves a file no go
// command reads and a line break starts a directive of its own.
func checkModule(module string) *view.Error {
	refused := func(not *regexp.Regexp) bool { return not.MatchString(module) }
	if modulePattern.MatchString(module) && !slices.ContainsFunc(notModules, refused) &&
		(!strings.HasPrefix(module, "gopkg.in/") || gopkgVersion.MatchString(module)) {
		return nil
	}
	return view.Errorf("plugin.badmodule", "%q is not a Go module path", module).
		WithHint("one that `go mod init` takes: letters, digits and -._~+ between slashes, " +
			"such as github.com/you/rta-plugin-weather, with no scheme, " +
			"and with a major version at its end from /v2 on only")
}

type scaffold struct {
	Name    string // the namespace: "hello"
	Binary  string // "rta-plugin-hello"
	Module  string // go module path
	RtaPath string // local rta source for a replace directive, or ""
	RtaMod  string // rta's module path
	// RtaVersion is the released rta module the plugin requires when no
	// checkout is in play: the version of the rta that scaffolded it, so the
	// SDK it builds against is the one whose host will load it. "" means
	// unknown — a build nobody stamped — and `go mod tidy` then resolves the
	// import to the latest release on its own.
	RtaVersion string
	// Reaches is how the plugin reaches the service it is for, one of the
	// settings a plugin.Service has for that, and EndpointNone for the greeting,
	// which connects to nothing.
	Reaches plugin.EndpointRole
	// GoVersion is the go directive, the running toolchain's own version:
	// what `go mod init` would write, and never older than what the rta
	// module itself requires, since that toolchain built this rta.
	GoVersion string
}

const rtaModule = "github.com/this-is-tobi/rta"

// scaffoldFiles is the fixed shape returned by write's --dry-run preview
// and rendered by write itself — named once so the two cannot disagree
// about which files a scaffold consists of, whichever plugin it is.
func scaffoldFiles(reaches plugin.EndpointRole) map[string]string {
	code, test := mainTemplate, testTemplate
	if reaches != plugin.EndpointNone {
		code, test = connectionFiles(reaches)
	}
	return map[string]string{
		"main.go":      code,
		"main_test.go": test,
		"go.mod":       goModTemplate,
		"README.md":    readmeTemplate,
		".gitignore":   binaryIgnoreTemplate,
	}
}

// write renders the scaffold into dir, refusing to overwrite anything. With
// dryRun it runs every check a real write would and returns the files it
// would have created, sorted, without creating dir or writing any of them.
func (s scaffold) write(dir string, dryRun bool) ([]string, error) {
	files := scaffoldFiles(s.Reaches)
	// Every file is checked before any is written. A scaffold that creates
	// three files and then refuses on the fourth leaves a directory that is
	// neither empty nor a plugin, and the author has to work out which half
	// is theirs.
	names := make([]string, 0, len(files))
	for name := range files {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			return nil, view.Errorf("plugin.exists", "%s already exists", filepath.Join(dir, name)).
				WithHint("nothing was written; pass --dir to scaffold somewhere else")
		}
		names = append(names, name)
	}
	sort.Strings(names)
	if dryRun {
		return names, nil
	}
	if s.GoVersion == "" {
		s.GoVersion = toolchainVersion()
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, view.Errorf("plugin.write", "creating %s: %v", dir, err)
	}
	fill := s.marks()
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(fill.Replace(text)), 0o644); err != nil {
			return nil, view.Errorf("plugin.write", "writing %s: %v", name, err)
		}
	}
	return names, nil
}

// marks fills the {{.Field}} marks of the scaffold's files.
//
// **Not text/template, whose cost is not its own size.** It calls methods by
// name at run time, and one such call anywhere in a binary makes Go's linker
// keep every exported method of every type the binary can reach, megabytes of
// code nothing calls, for the sake of a handful of marks.
func (s scaffold) marks() *strings.Replacer {
	call, flag := s.example()
	return strings.NewReplacer(append([]string{
		"{{.Name}}", s.Name,
		"{{.Binary}}", s.Binary,
		"{{.Module}}", s.Module,
		"{{.RtaMod}}", s.RtaMod,
		"{{.GoVersion}}", s.GoVersion,
		"{{.Requires}}", s.requires(),
		"{{.Call}}", call,
		"{{.Flag}}", flag,
	}, s.connectionMarks()...)...)
}

// example is the call an author tries first, after the plugin's name, and a flag
// it takes.
func (s scaffold) example() (call, flag string) {
	if s.Reaches == plugin.EndpointNone {
		return "greet world", "--shout"
	}
	setting, at := s.connection()
	return "status", "--" + setting + " " + at
}

// requires is how the scaffold's go.mod says which rta it builds against, and
// nothing where neither a checkout nor a release is known: `go mod tidy`
// writes the line then.
func (s scaffold) requires() string {
	switch {
	case s.RtaPath != "":
		return "\n// Built against a local rta checkout rather than a release. Remove this line\n" +
			"// to build against the released module instead.\n" +
			"replace " + s.RtaMod + " => " + goModWord(s.RtaPath) + "\n\n" +
			"require " + s.RtaMod + " v0.0.0\n"
	case s.RtaVersion != "":
		return "\nrequire " + s.RtaMod + " " + s.RtaVersion + "\n"
	}
	return ""
}

// goModPlain is a path go.mod reads whole with nothing around it.
var goModPlain = regexp.MustCompile(`^[A-Za-z0-9/._~@+:=%-]+$`)

// goModWord is path as one word of a go.mod line, in quotes where the go command
// would end it early or refuse it: at a space, at a bracket, or at //, which opens
// a comment. A checkout under "My Projects" is an ordinary one.
func goModWord(path string) string {
	if goModPlain.MatchString(path) && !strings.Contains(path, "//") {
		return path
	}
	return strconv.Quote(path)
}

// localRta finds an rta source tree to point a `replace` directive at.
//
// A plugin scaffolded inside or beside an rta checkout — the way this
// repository's own example is written — should build against the tree it
// sits in rather than the last release, or an SDK change and the plugin
// exercising it could never land together. Everywhere else the released
// module is the right target, and this returns "" so the caller requires
// that instead of emitting a replace pointing at a path that is not there.
func localRta(start string) string {
	dir, err := filepath.Abs(start)
	if err != nil {
		return ""
	}
	for {
		if data, err := os.ReadFile(filepath.Join(dir, "go.mod")); err == nil {
			if strings.Contains(string(data), "module "+rtaModule) {
				return dir
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// findRta locates an rta source tree for the replace directive.
//
// Two attempts, because the two ways this gets used are different. Scaffolding
// inside or beside the rta checkout is found by walking up from the working
// directory. Scaffolding somewhere else entirely, with an rta built from
// source, is found by walking up from the binary — which covers `go build -o
// ~/bin/rta ./cmd/rta` only when the binary is still in the tree, and that is
// the honest limit of guessing.
//
// It returns "" rather than a wrong answer, and the caller says what to do.
// An emitted `replace` pointing at a path that is not there would turn a
// missing convenience into a confusing build failure.
func findRta() string {
	if dir := localRta("."); dir != "" {
		return dir
	}
	if exe, err := os.Executable(); err == nil {
		if dir := localRta(filepath.Dir(exe)); dir != "" {
			return dir
		}
	}
	return ""
}

// replacePath is what the `replace` directive points at, and the choice
// depends entirely on where the plugin is being written.
//
// **Absolute when the plugin lands outside the rta tree.** The two are
// independent things that move independently, and a relative path between
// them breaks the moment either one is moved. This is the case the original
// absolute-always rule was written for, and for that case it was right.
//
// **Relative when the plugin lands inside it**, which absolute-always got
// wrong: a plugin under `plugins/` moves with the tree, so naming the tree by
// absolute path pins the module to one directory on one machine. It is not a
// theoretical failure — four plugins in this repository were scaffolded that
// way and shipped a go.mod naming a `/Users/...` path, which builds on the
// laptop that wrote it and on nothing else. Every other clone and every CI
// runner gets `replacement directory does not exist`, and no local gate can
// see it, because locally the directory does exist.
func replacePath(rtaDir, pluginDir string) string {
	abs, err := filepath.Abs(pluginDir)
	if err != nil {
		return rtaDir
	}
	if !within(rtaDir, abs) {
		return rtaDir
	}
	rel, err := filepath.Rel(abs, rtaDir)
	if err != nil {
		return rtaDir
	}
	return rel
}

// within reports whether path is inside dir.
//
// Lexical, deliberately: the directory being asked about has usually not been
// created yet. `strings.HasPrefix` is the wrong test here — it answers yes for
// `/rta-other` against `/rta` — so this asks Rel and reads its answer.
func within(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	if err != nil || filepath.IsAbs(rel) {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// scaffoldAnswer is what plugin new answers: the directory by its full path,
// the files in it, the module, the rta it builds against, and the commands
// that take it from there. It names the exact commands, because "build it and
// put it on your PATH" is the sentence that turns a fifteen-minute task into
// an hour.
//
// Pairs rather than the page of prose it was, which went to stdout whatever
// -o said: a script or a template repository scaffolding plugins reads where
// the files landed from -o json, and the directory by its full path because
// --dir is resolved against wherever the command ran. The steps say it as it
// was typed, since they are run from that same place. A dry run answers with
// the same pairs, the way policy init's does, bar the step that needs the
// files to exist.
func scaffoldAnswer(s scaffold, dir string, files []string, dryRun bool) view.KeyValue {
	full := dir
	if abs, err := filepath.Abs(dir); err == nil {
		full = abs
	}
	// The steps are pasted into a shell, so a path in one is a word of it.
	to := dir
	if strings.HasPrefix(to, "-") {
		to = "./" + to
	}
	call, flag := s.example()
	if s.Reaches != plugin.EndpointNone {
		call += " " + flag
	}
	label, next := "created", "`cd "+plugin.ShellWord(to)+"`, then `rta plugin dev` builds it and shows what rta "+
		"sees, `rta plugin dev -- "+s.Name+" "+call+"` runs it, and `go test -v` runs the "+
		"conformance suite and prints its notes, which a plain `go test` leaves out"
	if dryRun {
		label, next = "would create", "run without --dry-run to write it"
	}
	pairs := []view.Pair{
		{Key: label, Value: full},
		{Key: "files", Value: strings.Join(files, ", ")},
		{Key: "module", Value: s.Module},
		{Key: "builds against", Value: buildsAgainst(s)},
		{Key: "next", Value: next},
	}
	if !dryRun {
		install := filepath.Join(os.Getenv("HOME"), ".local", "bin", s.Binary)
		pairs = append(pairs, view.Pair{Key: "to install it",
			Value: "`go build -o " + plugin.ShellWord(install) + " .` in it, then `rta plugin trust " + s.Name +
				"` — anything named " + pluginhost.Prefix + "* in a directory on $PATH is a plugin every " +
				"rta finds once you approve it (" + filepath.Dir(install) + " has to be one); the part " +
				"after the prefix is only a filename, and the namespace comes from what the plugin declares"})
	}
	return view.KeyValue{Pairs: pairs}
}

// buildsAgainst says which rta the scaffold's go.mod resolves the SDK from,
// and what to change about it.
func buildsAgainst(s scaffold) string {
	switch {
	case s.RtaPath != "":
		return "the rta checkout at " + s.RtaPath + ", a `replace` line in go.mod — drop that " +
			"line to build against the released module instead"
	case s.RtaVersion != "":
		return rtaModule + " " + s.RtaVersion + ", the rta that scaffolded it, so the SDK it " +
			"builds against is the one whose host will load it"
	}
	return "the latest " + rtaModule + " release, which `go mod tidy` writes into go.mod — this rta " +
		"is not a release itself, so the scaffold names none; pin one with `go get " + rtaModule + "@<version>`"
}

// releasedVersion is the rta module version a scaffold should require, from
// the version this binary states about itself: the release stamp first, the
// module version the Go toolchain recorded otherwise — `go install
// …@v0.18.0` stamps nothing and knows exactly what it built — and "" for a
// build that is neither, where a guess would be a version the author never
// chose.
func releasedVersion(stamp string) string {
	if v := semverOf(stamp); v != "" {
		return v
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		return semverOf(info.Main.Version)
	}
	return ""
}

// semver is a release version, with or without its v: what the stamp carries
// ("0.18.0") and what a module version carries ("v0.18.0"). A pseudo-version
// or "(devel)" is not one.
var semver = regexp.MustCompile(`^v?(\d+\.\d+\.\d+)$`)

func semverOf(s string) string {
	m := semver.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return ""
	}
	return "v" + m[1]
}

// toolchainVersion is the go directive for a fresh go.mod: the running
// toolchain's version, as `go mod init` writes it, with a floor for a
// toolchain that reports something other than a release.
func toolchainVersion() string {
	if m := regexp.MustCompile(`^go(\d+\.\d+(?:\.\d+)?)`).FindStringSubmatch(runtime.Version()); m != nil {
		return m[1]
	}
	return "1.27"
}

const mainTemplate = `// Command {{.Binary}} is an rta plugin.
//
// Build it and put it on your $PATH as {{.Binary}}; rta finds it there.
package main

import (
	"context"
	"fmt"
	"strings"

	"{{.RtaMod}}/pkg/plugin"
	"{{.RtaMod}}/pkg/sdk"
	"{{.RtaMod}}/pkg/view"
)

` + serveTemplate + `// Plugin returns the declaration. This is the whole contract with rta: you
// return data, and rta renders it as a CLI command, a TUI form, an MCP tool
// and JSON. Nothing below mentions which one is asking.
func Plugin() plugin.Plugin {
	return plugin.Plugin{
		Name: "{{.Name}}",
		// What the plugin list shows for it, and what an agent is told it is
		// for. This one describes the greeting below: change it with it.
		Summary: "Greets people by name",
		Version: version,
		Capabilities: []plugin.Capability{
			{
				ID:      "{{.Name}}.greet",
				Summary: "Greet somebody",
				// Read means this changes nothing. It is what decides
				// whether an AI agent may call it without a person's grant,
				// so it is a claim about blast radius rather than a label.
				// Write and Destructive are the others.
				Safety:     plugin.Read,
				Idempotent: true,
				// What the capability does, for somebody deciding whether to
				// call it. It is published to AI agents word for word as the
				// tool description.
				Description: "Returns a greeting for the name it is given, in capitals when " +
					"shout is set. It reads nothing and changes nothing.",
				Inputs: []plugin.Field{
					{
						Name: "name", Type: plugin.String, Positional: true, Required: true,
						Help: "who to greet",
					},
					{Name: "shout", Type: plugin.Bool, Help: "upper-case the result"},
				},
				Run: greet,
			},
		},
	}
}

func greet(_ context.Context, req plugin.Request) (view.View, error) {
	msg := fmt.Sprintf("Hello, %s!", req.String("name"))
	if req.Bool("shout") {
		msg = strings.ToUpper(msg)
	}
	// Return a view, not a formatted string: rta turns this into terminal
	// output, a TUI pane, CSV, markdown or an MCP payload. view.Table,
	// view.KeyValue, view.Tree, view.Chart, view.Image and view.Sections are the
	// others.
	return view.Text{Body: msg}, nil
}
`

const goModTemplate = `module {{.Module}}

go {{.GoVersion}}
{{.Requires}}`

const readmeTemplate = `# {{.Binary}}

An [rta](https://github.com/this-is-tobi/rta) plugin.

## Try it

    rta plugin dev                        # build and check what rta sees
    rta plugin dev -- {{.Name}} {{.Call}}     # build and run it
    go test -v                            # the conformance suite, and its notes

A passing ` + "`" + `go test` + "`" + ` prints only ` + "`" + `ok` + "`" + `. What the suite advises without failing — a verb
rta spells another way, a search keyword that adds nothing, a rule you waived —
is printed under ` + "`" + `-v` + "`" + `, so read it there.

## Install

    go build -o ~/.local/bin/{{.Binary}} .
    rta plugin trust {{.Name}}

Anything named ` + "`" + `rta-plugin-*` + "`" + ` on your $PATH is a plugin once you have approved that
exact build with ` + "`" + `rta plugin trust` + "`" + ` (a rebuild needs approving again), and
~/.local/bin has to be on your $PATH for rta to find it there. The name after
the prefix is only a filename; the namespace comes from what the plugin
declares, so rta validates it and refuses a collision with an existing one.

{{.Connection}}## What you get for free

One declaration in ` + "`" + `main.go` + "`" + ` becomes:

- a CLI command — ` + "`" + `rta {{.Name}} {{.Call}} {{.Flag}}` + "`" + `
- a TUI form, with completion for any input that declares ` + "`" + `Options` + "`" + ` or ` + "`" + `Suggest` + "`" + `
- an MCP tool for AI agents, gated by the capability's ` + "`" + `Safety` + "`" + `
- ` + "`" + `-o json|yaml|csv|md` + "`" + `, from the same ` + "`" + `view.View` + "`" + ` you returned

## Rules worth knowing

- **` + "`" + `Safety` + "`" + ` is a claim about blast radius**, not a label. ` + "`" + `Read` + "`" + ` is free for
  agents; ` + "`" + `Write` + "`" + ` and ` + "`" + `Destructive` + "`" + ` each cost a grant a person issued
  (` + "`" + `rta grant allow {{.Name}} --agent claude --ttl 30m` + "`" + `), pinned to your plugin's digest.
- **Return a ` + "`" + `view.Error` + "`" + `, not a bare error**, when you can. The code is stable
  enough to branch on and the hint is what the person does next.
- **Your process is confined on macOS.** It cannot read or write rta's own data
  directory, and cannot read the usual credential locations. ` + "`" + `rta doctor` + "`" + ` prints
  the exact set.
- **Your stdin is /dev/null.** The protocol owns the real one. Ask for a secret
  with a ` + "`" + `plugin.Secret` + "`" + ` input instead of prompting, and declare a credential
  ` + "`" + `Local: true, EnvFallback: true` + "`" + ` so that no agent is ever asked to type it.
`

const testTemplate = `package main

import (
	"testing"

	"{{.RtaMod}}/pkg/sdk/sdktest"
)

// The conformance suite rta holds its own built-ins to: the shared verb
// vocabulary, every declared view rendering in every format it claims, dry-run
// honesty on anything that writes, and the invariants that are easy to break
// by accident.
//
// It ships with the scaffold rather than being something to discover later,
// because a test that arrives with the code is a test that gets run. It found
// a built-in sending real bytes on --dry-run the first time it was pointed at
// rta's own catalogue.
//
// **Fill in conformanceInputs as you add capabilities.** Almost every
// capability that changes something names a required input — a bucket, a path,
// an id — and the suite cannot invent one, so without a value here it cannot
// drive that capability at all. It used to say so in a log line and pass;
// rta's own external plugins each went green that way while six of their
// handlers wrote to real systems under --dry-run. A mutating capability with
// no value is now a failure, and this is where you answer it.
//
// WithSource(".") has it read this package's source too: a hint a handler
// words at run time is in no declaration, and one naming a flag sends an
// agent after an argument its tool does not have.
func TestPlugin(t *testing.T) {
	sdktest.Check(t, Plugin(), sdktest.WithInputs(conformanceInputs), sdktest.WithSource("."))
}

// conformanceInputs supplies values for capabilities the suite cannot drive
// from their declared defaults, keyed by capability id: the greeting's one
// required input is here, so the suite runs it and holds what it returns to
// every renderer. Add an entry for each capability you declare that has a
// required input — without one the suite cannot run it — and rename the entry
// with the capability: a key or an input naming nothing fails the suite.
//
// Two rules make the difference between a real check and a green nothing:
// point anything that connects at sdktest.Nowhere(dir), an address the suite
// watches, so a dry run that stops being dry and connects fails the suite
// instead of reaching a real service (one that reads the service to say what
// the call would reach says so with sdktest.Skip(sdktest.RuleDryRunOffline,
// id, why)); and point every path input inside dir,
// which is the directory the suite watches — a write that should not have
// happened is then a test failure rather than a file in a temp directory
// nobody looks at.
//
//	return map[string]map[string]any{
//		"{{.Name}}.thing.set": {"endpoint": sdktest.Nowhere(dir), "name": "conformance"},
//		"{{.Name}}.thing.get": {"endpoint": sdktest.Nowhere(dir), "out": filepath.Join(dir, "got")},
//	}
func conformanceInputs(dir string) map[string]map[string]any {
	return map[string]map[string]any{
		"{{.Name}}.greet": {"name": "world"},
	}
}
`

// binaryIgnoreTemplate covers two different names because "go build" does:
// {{.Binary}} is what `go build -o .../{{.Binary}} .` (README's own install
// line) produces, but a bare `go build ./...` — what `make plugins` runs for
// every module under plugins/ — names its output after the directory
// instead, and a plugin scaffolded straight into plugins/<name> (the
// convention this repo's own first-party plugins use, short name rather
// than the full {{.Binary}}) gets a *different* binary from that command,
// one this file never named. Found by running `make plugins` against a real
// scaffold rather than by inspecting the template: plugins/pg had carried
// its own build artifact as a tracked file since it was written, silently,
// for exactly this reason.
//
// **Anchored, and the directory of that name given back.** A bare name
// matches at every depth and a file or a directory alike, so `weather` also
// hid internal/weather/ and a package directory weather/ — the layout a
// plugin named for its domain most naturally has — from `git add`, without a
// word: the author found out when CI or a clone failed to build. Both names
// are now the root's alone, and the last line re-includes a directory called
// {{.Name}} there, which a later pattern can do because it is the directory
// itself that is named and not something inside an excluded one. The file
// that is the binary stays ignored: a pattern with a trailing slash matches
// only a directory.
const binaryIgnoreTemplate = `/{{.Binary}}
/{{.Name}}
!/{{.Name}}/
`
