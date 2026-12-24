package audit

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/user"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/this-is-tobi/rta/internal/aicli"
	"github.com/this-is-tobi/rta/internal/guard"
	"github.com/this-is-tobi/rta/internal/handover"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/findings"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Auditing the thing that is asking.
//
// An AI agent's configuration decides more about a machine's exposure than
// most of what this plugin grades, and nothing reads it. It says which tools
// the model may run, which MCP servers launch on start, what credentials
// those servers are handed, and which endpoint every prompt is sent to — and
// all of it lives in a JSON file somebody edited once and has not opened
// since.
//
// **It reads and never writes**, which is the same line `rta mcp install`
// draws and for the stronger of its reasons: that file is what grants an
// agent access to your secrets, and a tool whose whole argument is that
// consent should be visible and deliberate has no business editing five
// agents' permission files. Every finding here names the file and the line
// of thinking; the operator makes the change.
//
// **And it refuses over MCP**, which is not tidiness. The subject of this
// audit is the agent asking for it: the findings are "your shell is
// unrestricted", "this server holds a token", "here is where each one keeps
// its credential" — a map of the machine, read out to the thing it is a map
// of. An audit an agent runs on its own leash is not an audit.

// Parsing is deliberately shallow and structural rather than per-client.
//
// Five clients share three schemas today and will not tomorrow: Claude Code
// keeps servers under `mcpServers` and again under `projects.<dir>.mcpServers`,
// VS Code calls the same thing `servers`, Codex writes TOML. Modelling each
// one is a table that is wrong the week after a release. So this walks the
// JSON looking for the *shape* a server declaration has — an object with a
// `command`, optionally an `env` — wherever it sits and however deep. A shape
// that moves keeps being found; a schema that changes does not. Codex's TOML
// is read into the same tree first (agentstoml.go), so it is walked the same
// way. What a client spells its own way in that shape, its entry says
// (aicli.Form).

// agentFile is one configuration worth reading, and how to say where it came
// from when a finding names it.
type agentFile struct {
	label   string // "VS Code", "Cursor (this project)"
	path    string
	client  *aicli.Client
	project bool // under the working directory, and not the user's own
	// settings says that it has the client's own settings (aicli.Client.Settings).
	settings bool
}

// clientFile is f, one of c's files.
func clientFile(c *aicli.Client, f aicli.File) agentFile {
	out := agentFile{label: c.Label, path: f.At, client: c, project: f.Place == aicli.InProject, settings: f.Settings}
	if out.project {
		out.label += " (this project)"
	}
	return out
}

// machineRoot is what the paths of the whole machine are under, elsewhere for a test,
// which reads nothing of the machine it runs on.
var machineRoot = ""

// machine is where the clients of the account whose home directory is home keep
// their files, with the variables of this process.
func machine(home string) aicli.Env {
	env := aicli.Env{Home: home, Getenv: os.Getenv, Root: machineRoot}
	if account, err := user.Current(); err == nil {
		env.User = account.Username
	}
	return env
}

// agentFiles are the files each client actually keeps, resolved for this
// machine: the paths of its entry (aicli.Client.Configs), and not the sentence
// beside them that a person reads in the install's answer ("~/.cursor/mcp.json
// (or .cursor/mcp.json for one project)").
func agentFiles(home, wd string) []agentFile {
	var out []agentFile
	// The home list and the project list overlap whenever the audit runs from
	// the home directory: `.cursor/mcp.json`, `.claude/settings.json` and
	// `.claude/settings.local.json` are the same relative name under both
	// roots. Listed twice, every check ran on the file twice and every finding
	// arrived twice — two rows for one weak permission, two for one credential.
	// A duplicated finding is worse than a noisy one, because a reader cannot
	// tell whether the second row is a second problem or the same one again.
	//
	// First label wins, so a shared path is reported as the user-scope config
	// it is rather than as "(this project)", which would be true only by
	// accident of where the command was run.
	seen := map[string]bool{}
	env := machine(home)
	for _, c := range aicli.Clients() {
		for _, f := range localFiles(c, env, wd) {
			if seen[f.At] {
				continue
			}
			seen[f.At] = true
			out = append(out, clientFile(c, f))
		}
	}
	return out
}

// Groups order the detail page.
var (
	grpAgentTools   = findings.Group{ID: "tools", Title: "what the agent may run"}
	grpAgentServers = findings.Group{ID: "servers", Title: "mcp servers"}
	grpAgentModel   = findings.Group{ID: "model", Title: "where prompts go"}
	grpAgentFiles   = findings.Group{ID: "files", Title: "the files themselves"}
)

var agentsGroupOrder = []findings.Group{grpAgentTools, grpAgentServers, grpAgentModel, grpAgentFiles}

// agentReport carries the ordinary findings plus the edits that answer them.
//
// A fix is collected at the same call site as the finding it answers, never
// re-derived from the finding's prose afterwards: prose is for reading, and a
// remediation reconstructed by matching sentences is one reword away from
// fixing the wrong thing. Collected always, rendered only under --fix — the
// cost of composing a string nobody asked for is nothing, and the alternative
// is two walks over the same files that can disagree.
type agentReport struct {
	findings.Report
	fixes []agentFix
}

// agentFix is one edit the operator can make, spelled exactly.
type agentFix struct {
	id    string // stable section id, per fix kind
	title string // what it fixes, naming the client
	body  string // the edit itself, ready to act on
}

// about says that what was found from the finding numbered from on is about file.
func (r *agentReport) about(from int, file string) {
	for i := range r.Findings[from:] {
		r.Findings[from+i].File = file
	}
}

// inProject is a file of the project in wd as its repository names it, and from wd where
// it is in none. Only a project's file has a name for a finding to carry
// (findings.Finding.File): one in the home directory is the person's own, on no code host.
func inProject(wd, file string) string {
	stat := func(path string) (os.FileInfo, error) { return localStat(path) }
	if at := inRepository(stat, file); at != file {
		return at
	}
	if rel, err := filepath.Rel(wd, file); err == nil {
		return filepath.ToSlash(rel)
	}
	return file
}

func (r *agentReport) addFix(id, title, body string) {
	r.fixes = append(r.fixes, agentFix{id: id, title: title, body: body})
}

// fixPage renders the remediation view: one section per finding that has a
// mechanical edit, the edit spelled out. **It prints and never writes** —
// the same line the package comment draws, restated as a feature: the file
// that grants an agent access to your secrets changes by your hand, with the
// change already written for you. Findings with no mechanical answer (a
// redirected endpoint that may be your gateway, a credential in this shell's
// environment, a link somebody may have meant) print nothing here; the grades are where they live.
//
// With nothing to fix it is still the page, with no sections, and a person
// is told why beside it (view.Sections.Empty). It answered with the sentence
// as a Text view, so the shape changed with the machine's state: `rta audit
// clients --fix > fix.txt` wrote the sentence where the fixes go.
func fixPage(sf plugin.Surface, r *agentReport) view.View {
	s := view.Sections{}
	if len(r.fixes) == 0 {
		s.Empty = "nothing to paste — no finding on this machine has a mechanical fix. " +
			sf.CapabilityName("audit.clients") + " has the grades themselves."
	}
	for i, f := range r.fixes {
		// The index keeps ids unique when one kind of fix applies to two
		// files — two group-readable configs are two sections, not one
		// overwriting the other.
		s.Items = append(s.Items, view.Section{
			ID: fmt.Sprintf("%s-%d", f.id, i), Title: f.title, View: view.Text{Body: f.body}})
	}
	return s
}

func runClients(ctx context.Context, req plugin.Request, catalog func() []plugin.Capability) (view.View, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, view.Errorf("audit.clients.home", "finding your home directory: %v", err)
	}
	wd, _ := os.Getwd()

	r := &agentReport{}
	var found int
	var clients []*aicli.Client
	var unreadable []string
	openCode := openCodeIn(machine(home), wd)
	for _, f := range agentFiles(home, wd) {
		info, err := localStat(f.path)
		if err != nil {
			// A file that is not there is the ordinary case and says
			// nothing at all. A file this could not stat is a configuration
			// that went ungraded — a $HOME whose .claude directory this UID
			// cannot traverse is the realistic case, and "nothing to grade"
			// would be the audit answering for a machine it never saw.
			if !os.IsNotExist(err) {
				what := f.path
				if isRefused(err) {
					what += " (" + err.Error() + ")"
				}
				unreadable = append(unreadable, what)
				openCode.add(r, f, nil, false)
			}
			continue
		}
		if info.IsDir() {
			continue
		}
		found++
		if !slices.Contains(clients, f.client) {
			clients = append(clients, f.client)
		}
		graded := len(r.Findings)
		auditFileMode(r, f, info.Mode().Perm())
		if f.toml() {
			auditAgentTOML(r, f)
		} else {
			data, read := auditAgentJSON(r, f)
			openCode.add(r, f, data, read)
		}
		if f.project {
			r.about(graded, inProject(wd, f.path))
		}
	}
	openCode.readAgentFiles(r)
	openCode.sayUnread(r)
	gradeOpenCode(r, *openCode)
	if err := gradeLinks(ctx, r, machine(home), wd); err != nil {
		return nil, err
	}
	if len(unreadable) > 0 {
		r.AddFailed(grpAgentFiles, "unreadable", findings.Warn,
			findings.Plural(len(unreadable), "file")+" could not be read, so nothing here grades "+
				strings.Join(unreadable, ", "), findings.Reference{})
	}
	if len(r.Findings) == 0 {
		r.Add(grpAgentFiles, "config", findings.Info,
			"no agent configuration found in the usual places — nothing to grade", findings.Reference{})
	}
	auditModelEndpoint(&r.Report)
	auditRtaReach(r, clients, home, catalog)

	if req.Bool("fix") {
		return fixPage(req.Surface(), r), nil
	}
	if req.Bool("detail") {
		// Behind the grade: what is in front of it is taken for what the page is about
		// (findings.Read), and then every finding would be about "3 files" to whoever takes
		// the report, and another one with each file more.
		summary := append(r.Grade(), view.Pair{Key: "files read", Value: findings.Plural(found, "file")})
		return r.Answer(r.Page(ctx, req, agentsGroupOrder, view.KeyValue{Pairs: summary}), "audit.clients.incomplete")
	}
	return r.Answer(r.Table(true), "audit.clients.incomplete")
}

// auditFileMode grades who else on this machine can read the file.
//
// It is graded for every agent config and not only the ones holding a
// credential, because the list of servers and the paths they are pointed at
// is worth protecting on its own — and because the credential arrives later,
// in an edit nobody re-audits.
func auditFileMode(r *agentReport, f agentFile, mode os.FileMode) {
	if mode&0o077 != 0 {
		r.addFix("chmod", f.label+" — make "+shortPath(f.path)+" yours alone",
			"chmod 600 "+shortPath(f.path)+"\n\n"+
				"The finding is about who else on this machine can read the file; 600 is nobody.")
	}
	switch {
	case mode&0o007 != 0:
		r.Add(grpAgentFiles, shortPath(f.path), findings.Fail,
			f.label+" config is world-readable ("+mode.String()+") — every account on this "+
				"machine can read what it holds", refCredExposed)
	case mode&0o070 != 0:
		r.Add(grpAgentFiles, shortPath(f.path), findings.Warn,
			f.label+" config is group-readable ("+mode.String()+")", refCredExposed)
	default:
		r.Add(grpAgentFiles, shortPath(f.path), findings.OK, f.label+" config is yours alone ("+mode.String()+")",
			refCredExposed)
	}
}

// maxAgentConfigBytes is more than any agent keeps in one of these files.
// ~/.claude.json is the largest, holding a history for every project it was
// run in, and on a machine used for years that is megabytes; the rest are
// kilobytes.
const maxAgentConfigBytes = 64 << 20

// readAgentConfig reads one agent configuration, or files the reason it
// could not and reports false.
//
// As pathin reads a file nobody named (pathin.ReadFile), on the CLI as
// anywhere: the project's .mcp.json and .claude/settings*.json are whatever
// the repository in the working directory put there, and a named pipe in
// place of one held the audit for good, open(2) waiting on a writer nobody
// started, while a file of any size was read whole.
func readAgentConfig(r *agentReport, f agentFile) ([]byte, bool) {
	data, err := localRead(f.path, maxAgentConfigBytes)
	if err == nil {
		return data, true
	}
	r.AddFailed(grpAgentFiles, shortPath(f.path), findings.Warn,
		f.label+" config could not be read: "+findings.Clip(whyUnread(err)), findings.Reference{})
	return nil, false
}

// auditAgentJSON walks one file for the shapes worth grading, and is what the file holds
// for what is graded of several at once; false for one that is not read, or not as JSON.
func auditAgentJSON(r *agentReport, f agentFile) ([]byte, bool) {
	data, ok := readAgentConfig(r, f)
	if !ok {
		return nil, false
	}
	doc, ok := configTree(f.path, data)
	if !ok {
		// Not a failure worth grading: its client reads no more of it than this does.
		// Not nothing either — the servers in it went ungraded, and the overall says so
		// rather than "no issues found". The point first, as in auditAgentTOML.
		r.AddUnchecked(grpAgentFiles, shortPath(f.path),
			f.label+" config's servers and credentials were not graded, only its permissions — "+
				"it does not parse as JSON, comments and trailing commas allowed for", findings.Reference{})
		return data, false
	}
	var servers []serverDecl
	collectServers(doc, f.client.MCP.Form, &servers)
	gradeServers(r, f, servers)
	gradePermissions(r, f, doc)
	gradeOwnSettings(r, f, doc)
	return data, true
}

// serverDecl is what one MCP server declaration says, whatever key it was
// found under.
type serverDecl struct {
	// name is the key the server is declared under, and at is where in the
	// file that key sits: the keys above it, dotted. Both, because a name is
	// not unique within one file — ~/.claude.json keeps a user-scope
	// mcpServers and another under every project, and two projects that each
	// declare "github" have declared two servers.
	name, at string
	command  string
	args     []string
	env      map[string]string
	// url and headers are the remote form of the same declaration: nothing to
	// launch, an endpoint to call and what to call it with. A server declared
	// this way used to be invisible here — collectServers recognised an object
	// by its `command`, so the audit read a file, walked past a live bearer
	// token in `headers`, and failed the same file for a token in `env`.
	url     string
	headers map[string]string
	// entries are those of the secret store that rta hands the server. Where the
	// file starts it through `rta kv exec`, through is the program the file names, and
	// before what is between that and the server's own (handedOver).
	entries []handover.Entry
	through string
	before  []string
	// helper is the command the client asks for the headers of a remote server.
	helper string
	// off is one the client keeps and does not start. unread is what the file says that
	// it is off with where the client goes by another word (aicli.Form.TurnedOff), and
	// older that it sits where an older release kept them.
	off    bool
	unread string
	older  bool
}

// program is what the file itself names to start d with.
func (d serverDecl) program() string { return orElse(d.through, d.command) }

// startedBy is the program obj starts a server with and the arguments it gives it,
// for an object that is a local server.
//
// The two in one list, as some clients write them, is a shape a formatter and a
// language server have in the same file, which are no MCP server. So a list is one
// only where obj says that it is a local server, or is among those the file lists as
// its servers.
func startedBy(obj map[string]any, form aicli.Form, among bool) (string, []string, bool) {
	switch command := obj["command"].(type) {
	case string:
		args, _ := obj["args"].([]any)
		return command, stringsOf(args), true
	case []any:
		if !form.OneList || !among && obj["type"] != form.Local {
			return "", nil, false
		}
		words := stringsOf(command)
		if len(words) == 0 {
			return "", nil, true
		}
		return words[0], words[1:], true
	}
	return "", nil, false
}

// remoteTransports are the `type` values a client writes for the remote form.
// Spellings differ per client and per version, which is the usual reason this
// file matches shapes rather than schemas; these are the ones that mean "call
// this URL" rather than "launch this binary", beside what a client's Form says.
var remoteTransports = map[string]bool{
	"http": true, "sse": true, "streamable-http": true, "streamablehttp": true, "streamable_http": true,
}

// addressKeys are what the clients call the address of a remote server, the one that is
// read first where an entry has two of them.
var addressKeys = []string{"httpUrl", "serverUrl", "url"}

// remoteServer reports whether an object is the remote form of a declaration,
// and it is deliberately stricter than the `command` rule above it.
//
// The two failure modes are not symmetric. A server this misses is the bug
// being fixed — a credential nobody graded. A server this invents is a false
// finding in a security report, which is worse, because it is the failure that
// teaches people to stop reading the output. `url` is an ordinary key in
// ordinary JSON and .claude.json is a large file of it, so a url alone is not
// enough: it takes a transport type or a headers object beside it to mean a
// server, or among, its being one of what the file lists as its servers. Cursor
// and Codex take a url and nothing else, and a key in that url's query was a key
// nobody graded.
//
// Gemini CLI names a streamable HTTP endpoint httpUrl and an SSE one url, and
// reads httpUrl when both are there. Read by url alone, a server declared
// with httpUrl was never found — its headers ungraded, a token in them
// included — and one declaring both was graded at the endpoint it does not
// call. Antigravity names its endpoint serverUrl, and reads url only in its
// place, which went unfound the same way.
func remoteServer(obj map[string]any, form aicli.Form, among bool) (string, bool) {
	var raw string
	for _, key := range addressKeys {
		if raw, _ = obj[key].(string); raw != "" {
			break
		}
	}
	if raw == "" {
		return "", false
	}
	if among {
		return raw, true
	}
	if t, ok := obj["type"].(string); ok && t != "" && (t == form.Remote || remoteTransports[strings.ToLower(strings.TrimSpace(t))]) {
		return raw, true
	}
	for _, key := range headerKeys {
		if _, ok := obj[key].(map[string]any); ok {
			return raw, true
		}
	}
	// Codex writes no type, and names the variables a token is read from
	// rather than the token: bearer_token_env_var, and env_http_headers for
	// headers. Either is a declaration's key and nothing else's — and a url
	// beside one sends that token, so an http:// one sends it in clear. Read
	// by headers alone, such a server was never found.
	if _, ok := obj["bearer_token_env_var"].(string); ok {
		return raw, true
	}
	if _, ok := obj["env_http_headers"].(map[string]any); ok {
		return raw, true
	}
	return "", false
}

// serverLists are the keys the clients list their servers under.
var serverLists = []string{"mcpServers", "servers", "mcp_servers"}

// headersCommand is the command a declaration names to print the headers its server
// is called with, "" for none.
func headersCommand(obj map[string]any) string {
	for _, c := range aicli.Clients() {
		if c.MCP == nil || c.MCP.HeadersHelper == "" {
			continue
		}
		if command, ok := obj[c.MCP.HeadersHelper].(string); ok {
			return command
		}
	}
	return ""
}

// headerKeys are the names a declaration gives the headers it is called
// with: `headers` in the JSON clients, `http_headers` in Codex's TOML.
var headerKeys = []string{"headers", "http_headers"}

// collectServers walks any JSON for objects shaped like a server declaration, as a
// client that writes them in form has it, and appends every one it finds to out.
//
// Every one, rather than one per name: the list was a map keyed by the name,
// so two projects in ~/.claude.json declaring "github" — one with a token in
// its env block, one without — kept whichever the map's iteration reached
// last, and the same file failed for a plaintext credential on one run in
// ten and read "no issues found" on the other nine.
func collectServers(doc any, form aicli.Form, out *[]serverDecl) { collectAt(doc, form, nil, out) }

// collectAt is collectServers for node, which sits under the keys in at.
//
// **The keys as a stack, spelled out only where a server is found**, and then
// only the nearest few (placeOf). Each level used to build its own dotted
// path from its parent's, which is every key above it copied again — a cost
// that grows with the square of the file's depth: a 9 MB JSON nested nine
// thousand levels, legal to encoding/json, took six seconds and allocated
// thirty-eight gigabytes to find no server at all.
func collectAt(node any, form aicli.Form, at []string, out *[]serverDecl) {
	switch v := node.(type) {
	case map[string]any:
		// Spelled once per object, and only once an object holds a server.
		place, placed := "", false
		where := func() string {
			if !placed {
				place, placed = placeOf(at), true
			}
			return place
		}
		among := len(at) > 0 && slices.Contains(serverLists, at[len(at)-1])
		for key, child := range v {
			obj, ok := child.(map[string]any)
			if !ok {
				collectAt(child, form, append(at, pathKey(key)), out)
				continue
			}
			// command wins if a url and headers also sit on the same object.
			// No client observed writes that hybrid shape, and a declaration
			// that already says what to launch has no use for a transport
			// the way a url-only one does — so this is a choice not to build
			// for a shape nobody writes, not a credential quietly dropped for
			// one that exists. Worth another look if that ever stops being
			// true.
			if program, args, isServer := startedBy(obj, form, among); isServer {
				d := serverDecl{name: key, at: where(), command: program, args: args, env: map[string]string{}, older: !among}
				d.off, d.unread = form.TurnedOff(obj, d.older)
				if raw, ok := obj[form.EnvKey()].(map[string]any); ok {
					for k, val := range raw {
						if s, ok := val.(string); ok {
							d.env[k] = s
						}
					}
				}
				*out = append(*out, handedOver(d))
				continue
			}
			if remoteURL, isServer := remoteServer(obj, form, among); isServer {
				d := serverDecl{name: key, at: where(), url: remoteURL, env: map[string]string{},
					headers: map[string]string{}, older: !among}
				d.off, d.unread = form.TurnedOff(obj, d.older)
				for _, key := range headerKeys {
					raw, _ := obj[key].(map[string]any)
					for k, val := range raw {
						if s, ok := val.(string); ok {
							d.headers[k] = s
						}
					}
				}
				d.helper = headersCommand(obj)
				d.entries = handover.Headers(d.helper)
				*out = append(*out, d)
				continue
			}
			collectAt(child, form, append(at, pathKey(key)), out)
		}
	case []any:
		for i, child := range v {
			collectAt(child, form, append(at, strconv.Itoa(i)), out)
		}
	}
}

// placeOf spells where a server sits in its file, for the row that has to
// tell two of one name apart: the keys above it, dotted, the nearest few of
// them — "projects./work/a.mcpServers" — and "…" for any further out, which
// no config nests deep enough to need.
func placeOf(at []string) string {
	if len(at) <= nearestKeys {
		return strings.Join(at, ".")
	}
	return "…." + strings.Join(at[len(at)-nearestKeys:], ".")
}

const nearestKeys = 4

// pathKey is one key as placeOf shows it: whole, or its first few dozen bytes
// and "…" — cut once, when the walk enters it, so a key of any length costs
// the same wherever a place below it is spelled.
func pathKey(key string) string {
	const most = 48
	if len(key) <= most {
		return key
	}
	cut := most
	for cut > 0 && !utf8.RuneStart(key[cut]) {
		cut--
	}
	return key[:cut] + "…"
}

// gradeServers reports what each declared server is handed and where it comes
// from.
//
// A row names a server by its name alone while that is enough, and adds where
// in the file it sits when the file declares the name more than once — "github
// (projects./work/a.mcpServers)" — so the row that fails says which of the two
// to open.
func gradeServers(r *agentReport, f agentFile, servers []serverDecl) {
	sort.SliceStable(servers, func(i, j int) bool {
		if servers[i].name != servers[j].name {
			return servers[i].name < servers[j].name
		}
		return servers[i].at < servers[j].at
	})
	declared := map[string]int{}
	for _, d := range servers {
		declared[d.name]++
	}
	for _, d := range servers {
		name := d.name
		if declared[name] > 1 {
			name += " (" + orElse(d.at, "top level") + ")"
		}
		gradeCredentials(r, f, name, d)
		gradeArguments(r, f, name, d)
		gradeEntries(r, f, name, d)
		gradeHelper(r, f, name, d)
		gradeAddress(r, f, name, d)
		gradeEmptied(r, f, name, d)
		gradeSwitch(r, f, name, d)
		if host, plaintext := plaintextEndpoint(d.url); plaintext {
			r.Add(grpAgentServers, name, findings.Fail,
				"called over plain http:// at "+host+" — on this transport the header is the entire "+
					"credential and it crosses the network exactly as it is written", refCleartext)
			r.addFix("plaintext", name+" — stop sending its credential in clear",
				"Point "+name+" at the same host over https:// in "+shortPath(f.path)+", or bind it to "+
					"loopback if it is meant to be a server running beside you. Until then every hop "+
					"between here and "+host+" sees the header, so the credential should be treated as "+
					"already disclosed and rotated once the endpoint is fixed.")
		}
		gradeContainer(r, f, name, d)
		if fetch, unpinned := fetchOnLaunch(d); unpinned {
			r.Add(grpAgentServers, name, findings.Warn,
				"launched with `"+fetch.String()+"`, which fetches and runs whatever the registry serves "+
					"at that moment — no version pinned, no digest checked", refUnpinnedDep)
			r.addFix("pin", name+" — pin what launches with your editor",
				pinFix(fetch, f, quotable(d) && !fetch.afterALetter()))
		}
	}
}

// gradeSwitch warns about a server that its file says is off in a word its client does
// not go by: somebody has turned it off, and it is started in every session.
func gradeSwitch(r *agentReport, f agentFile, name string, d serverDecl) {
	if d.unread == "" {
		return
	}
	c, off := f.client, f.client.MCP.Form.OffSetting(d.older)
	r.Add(grpAgentServers, name, findings.Warn,
		"on, though its entry has `"+d.unread+"` — what turns a server off there is `"+off+"`, and "+c.Label+
			" says nothing of the other", findings.Reference{})
	r.addFix("switch", name+" — turn it off in the word "+c.Label+" goes by",
		"In "+shortPath(f.path)+", write `"+off+"` for `"+d.unread+"` in the entry of "+name+", or take that "+
			"line out if "+name+" is to be on. As the file is, "+c.Label+" uses it in every session.")
}

// plaintextEndpoint reports a remote server reached over http:// across a
// network, and names the host so the row says where.
//
// Loopback is excluded rather than graded leniently: `rta mcp serve --http
// 127.0.0.1:8443` is the documented shape of a server running beside you, and
// there is no wire for anything to read. Failing it would put a row nobody
// should act on next to one everybody should, which is how a report stops
// being read. rta's own remotes.yaml draws the line in exactly this place.
func plaintextEndpoint(raw string) (string, bool) {
	if raw == "" {
		return "", false
	}
	u, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(u.Scheme, "http") {
		return "", false
	}
	host := u.Hostname()
	if host == "localhost" || host == "::1" {
		return "", false
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return "", false
	}
	return u.Host, true
}

// fetchOnLaunch reports a server started through a runner that fetches its
// package from a registry at launch without a version pinned, if it is.
//
// It is a supply-chain finding and not a style one: the config says "run the
// latest of this package", so the code that launches with your editor is
// whatever was published most recently, executed before anybody reads a
// changelog. Pinning a version is one edit and turns it into a decision.
//
// Read per runner, because they do not agree on where the package is. pnpm
// and pipx put a subcommand first, `pnpm dlx` and `pipx run`, and the first
// word after the runner was taken for the package: a pinned `pnpm dlx
// @acme/server@1.4.2` was warned as unpinned, and the fix told the operator
// to write "dlx@1.2.3" — an edit that breaks the declaration it meant to
// pin. The Python runners pin with == as well as @, and name the package in
// --from or --spec when the command differs from it; npx and bunx do the same
// with --package. And a flag's value is not the package: `uvx --python 3.12
// mcp-server-time` was reported as launching "3.12".
func fetchOnLaunch(d serverDecl) (launch, bool) {
	base := filepath.Base(d.command)
	rn, ok := fetchRunners[base]
	if !ok {
		return launch{}, false
	}
	l := launch{runner: base, rn: rn, program: d.program(), before: d.before, args: d.args, pkgAt: -1}
	needSub := len(rn.subs) > 0
	var words []string
	for i := 0; i < len(d.args); i++ {
		a := d.args[i]
		if strings.HasPrefix(a, "-") {
			flag, value, inline := strings.Cut(a, "=")
			takesPkg, takesValue := slices.Contains(rn.pkgFlags, flag), slices.Contains(rn.valueFlags, flag)
			if !inline && (takesPkg || takesValue) && i+1 < len(d.args) {
				i++
				value = d.args[i]
			}
			if takesPkg && l.pkg == "" {
				l.pkg, l.pkgAt, l.pkgFlag, l.inline = value, i, flag, inline
			}
			continue
		}
		if needSub {
			// Anything but the fetching subcommand runs what is already
			// installed — `pnpm exec` is node_modules/.bin — and fetches
			// nothing. A subcommand can be two words, `uv tool run`.
			words = append(words, a)
			sub := strings.Join(words, " ")
			switch {
			case slices.Contains(rn.subs, sub):
				needSub = false
				l.runner += " " + sub
			case !slices.ContainsFunc(rn.subs, func(s string) bool { return strings.HasPrefix(s, sub+" ") }):
				return launch{}, false
			}
			continue
		}
		if l.pkg == "" {
			l.pkg, l.pkgAt = a, i
		}
		break
	}
	if needSub {
		return launch{}, false
	}
	if l.pkg != "" && rn.pinned(l.pkg) {
		return launch{}, false
	}
	return l, true
}

// launch is a server fetched at launch: the runner as the row names it, and
// where in the declaration's args the package sits, so the fix can pin it in
// place rather than print a line that replaces the args wholesale.
type launch struct {
	runner string // "npx", "pnpm dlx"
	rn     fetchRunner
	// program is what the file names to start it with, and before what its args have
	// in front of the runner, when rta starts it (serverDecl.before).
	program string
	before  []string
	args    []string
	pkg     string // the package spec as written; empty when none was found
	// pkgAt is the index of the arg holding pkg, -1 when there is none.
	// pkgFlag is the flag that named it, empty for a positional; inline is
	// whether it was written --flag=value.
	pkgAt   int
	pkgFlag string
	inline  bool
}

// String is the launch as a finding quotes it: without the package for one that is
// fetched with a credential, `uvx --from git+https://token@host/repository`.
func (l launch) String() string {
	if l.pkg == "" || l.secret() {
		return l.runner
	}
	return l.runner + " " + l.pkg
}

func (l launch) secret() bool { return textclean.HasToken(l.pkg) || len(inURL(l.pkg)) > 0 }

// fetchRunner is how one runner is read: the subcommands that make it fetch,
// if it needs one, the flags that name the package, and the flags that take
// a value that is not the package.
type fetchRunner struct {
	subs       []string
	pkgFlags   []string
	valueFlags []string
	python     bool
}

// The npm and uv entries are npx and uvx spelled long — `npm exec`, `uv tool
// run` — which fetch exactly as the short forms do, and were not read at all.
var (
	npmExec = fetchRunner{pkgFlags: []string{"-p", "--package"},
		valueFlags: []string{"-c", "--call", "--registry", "--cache", "-w", "--workspace", "--userconfig"}}
	uvRun = fetchRunner{python: true, pkgFlags: []string{"--from"},
		valueFlags: []string{"--with", "-w", "--with-editable", "--with-requirements", "--python", "-p",
			"--index", "--index-url", "--default-index", "--extra-index-url", "-c", "--constraints",
			"--overrides", "--directory", "--project", "--config-file", "--cache-dir"}}
)

var fetchRunners = map[string]fetchRunner{
	"npx":  npmExec,
	"npm":  {subs: []string{"exec", "x"}, pkgFlags: npmExec.pkgFlags, valueFlags: npmExec.valueFlags},
	"bunx": {pkgFlags: []string{"-p", "--package"}},
	"pnpm": {subs: []string{"dlx"}, pkgFlags: []string{"--package"},
		valueFlags: []string{"--allow-build", "--reporter"}},
	"yarn": {subs: []string{"dlx"}, pkgFlags: []string{"-p", "--package"}},
	"uvx":  uvRun,
	"uv":   {subs: []string{"tool run"}, python: true, pkgFlags: uvRun.pkgFlags, valueFlags: uvRun.valueFlags},
	"pipx": {subs: []string{"run"}, python: true, pkgFlags: []string{"--spec"},
		valueFlags: []string{"--python", "--pip-args", "--index-url", "-i"}},
}

// pinned reports whether spec names one exact version: name@1.2.3 on npm,
// and on PyPI that or name==1.2.3 — never a range, a wildcard, a dist-tag or
// `latest`, each of which is the registry deciding at launch.
func (rn fetchRunner) pinned(spec string) bool {
	if rn.python {
		if _, v, ok := strings.Cut(spec, "=="); ok {
			return exactVersion(strings.TrimPrefix(v, "="))
		}
	}
	at := strings.LastIndex(spec, "@")
	return at > 0 && exactVersion(spec[at+1:])
}

func exactVersion(v string) bool {
	return v != "" && v[0] >= '0' && v[0] <= '9' && !strings.ContainsAny(v, "^~<>*|, ") &&
		!strings.HasSuffix(strings.ToLower(v), ".x")
}

// name is the package a spec names, without the version or range after it.
func (rn fetchRunner) name(spec string) string {
	if rn.python {
		if i := strings.IndexAny(spec, "=<>!~@; "); i > 0 {
			return spec[:i]
		}
		return spec
	}
	if at := strings.LastIndex(spec, "@"); at > 0 {
		return spec[:at]
	}
	return spec
}

// pinned is what stands in place of the package's word in the declaration's args
// to pin it at 1.2.3, in the runner's own syntax, or nil when there is no package to
// pin.
func (l launch) pinned() []string {
	if l.pkgAt < 0 || l.secret() {
		return nil
	}
	name := l.rn.name(l.pkg)
	switch {
	case l.pkgFlag != "":
		// --from and --spec take a requirement, and a requirement pins
		// with ==; --package takes an npm spec.
		spec := name + "@1.2.3"
		if l.rn.python {
			spec = name + "==1.2.3"
		}
		if l.inline {
			spec = l.pkgFlag + "=" + spec
		}
		return []string{spec}
	case l.runner == "pipx run":
		// pipx takes a version only through --spec, with the app after it.
		return []string{"--spec", name + "==1.2.3", l.args[l.pkgAt]}
	}
	return []string{name + "@1.2.3"}
}

// between is what the client's file writes after one setting and before the next.
func (f agentFile) between() string {
	if f.toml() {
		return ""
	}
	return ","
}

// setting is a key and its value as the client's file writes them.
func (f agentFile) setting(key string, value any) string {
	written := ""
	switch v := value.(type) {
	case []string:
		written = "[" + f.quoted(v...) + "]"
	case string:
		written = f.quoted(v)
	}
	if f.toml() {
		return key + " = " + written
	}
	return f.quoted(key) + ": " + written
}

// arguments is the setting that has args, those of program: one of their own, or the
// list both are in.
func (f agentFile) arguments(program string, args []string) string {
	if f.client.MCP.Form.OneList {
		return f.setting("command", append([]string{program}, args...))
	}
	return f.setting("args", args)
}

func (f agentFile) toml() bool { return strings.EqualFold(filepath.Ext(f.path), ".toml") }

// quoted is each of words as a string of the client's file.
func (f agentFile) quoted(words ...string) string {
	quoted := make([]string, len(words))
	for i, word := range words {
		quoted[i] = aicli.Quote(word, f.toml())
	}
	return strings.Join(quoted, ", ")
}

// afterALetter reports whether the server l fetches is given something of letters and digits
// after a flag of one letter, which does not say what it is for: -p is a password to some.
func (l launch) afterALetter() bool {
	args := l.args[l.pkgAt+1:]
	for i := 1; i < len(args); i++ {
		if flag := args[i-1]; len(flag) == 2 && flag[0] == '-' &&
			strings.ContainsAny(args[i], "0123456789") && strings.IndexFunc(args[i], letter) >= 0 {
			return true
		}
	}
	return false
}

// pinFix spells the edit for a server fetched at launch: its args with the
// package pinned in place, in the file's own syntax, and the registry lookup
// that prints the version to put there. The package's word alone where the args are
// not quotable, one of them being a credential.
func pinFix(l launch, f agentFile, quotable bool) string {
	name := "<package>"
	line := f.arguments(l.program, []string{"<package>@1.2.3"})
	if pinned := l.pinned(); pinned != nil {
		name = l.rn.name(l.pkg)
		line = f.arguments(l.program, slices.Concat(l.before, l.args[:l.pkgAt], pinned, l.args[l.pkgAt+1:]))
		if !quotable {
			line = f.quoted(pinned...) + " in place of " + f.quoted(l.args[l.pkgAt])
		}
	}
	lookup := "`npm view " + name + " version` prints it."
	if l.rn.python {
		lookup = "`pip index versions " + name + "` lists them."
	}
	return "Pin the package in " + shortPath(f.path) + ", so what launches with your editor " +
		"is what you read and not what was published overnight:\n\n" +
		"  " + line + "\n\n" +
		"Replace 1.2.3 with the current release and bump it deliberately — " + lookup
}

// gradePermissions reads Claude Code's own tool allowlist, which is the
// setting that decides whether anything else here is enforceable.
//
// Claude-specific on purpose, and named as such: each file of it says by itself what
// it opens. OpenCode's rules are read from all of its files at once (gradeOpenCode),
// and the others get no row rather than a guess.
func gradePermissions(r *agentReport, f agentFile, doc any) {
	root, ok := doc.(map[string]any)
	if !ok {
		return
	}
	perms, ok := root["permissions"].(map[string]any)
	if !ok {
		return
	}
	if mode, ok := perms["defaultMode"].(string); ok && strings.EqualFold(mode, "bypassPermissions") {
		r.Add(grpAgentTools, "permission mode", findings.Fail,
			"defaultMode is bypassPermissions in "+shortPath(f.path)+
				" — every tool runs without asking, which is every gate below it turned off",
			refExcessivePriv)
		r.addFix("bypass", f.label+" — turn bypassPermissions off",
			"Delete the defaultMode line from "+shortPath(f.path)+", or set a mode that asks:\n\n"+
				"  \"permissions\": {\n"+
				"    \"defaultMode\": \"acceptEdits\"\n"+
				"  }\n\n"+
				"Every other grade this audit hands out sits below that switch; while it is on, "+
				"each of them is theoretical.")
		return
	}
	allow, _ := perms["allow"].([]any)
	for _, entry := range allow {
		rule, ok := entry.(string)
		if !ok {
			continue
		}
		// `Bash` with no bracketed pattern is every command. `Bash(git
		// status:*)` is a decision; `Bash` is the absence of one.
		if how := shellRule(rule); how != shellScoped {
			rule = shownRule(strings.TrimSpace(rule))
			detail := "`" + rule + "` is allowed unrestricted in " + shortPath(f.path) +
				" — the agent can run any command, which includes every tool that reaches " +
				"the things rta gates"
			if how == shellInterpreter {
				detail = "`" + rule + "` is allowed in " + shortPath(f.path) + " — an interpreter given anything to " +
					"run is `Bash` unrestricted by another name: the agent can run any command, which includes " +
					"every tool that reaches the things rta gates"
			}
			r.Add(grpAgentTools, "shell", findings.Fail, detail, refExcessivePriv)
			r.addFix("shell", f.label+" — scope the shell",
				"Replace the \""+rule+"\" entry in "+shortPath(f.path)+" with the command "+
					"families you mean to hand over — each entry is a decision:\n\n"+
					"  \"permissions\": {\n"+
					"    \"allow\": [\n"+
					"      \"Bash(git status:*)\",\n"+
					"      \"Bash(git diff:*)\",\n"+
					"      \"Bash(go test:*)\"\n"+
					"    ]\n"+
					"  }\n\n"+
					"The entries are examples; choosing what belongs in the list is the fix. This "+
					"is the setting that moves an agent from a shell rta cannot bound to a tool "+
					"list it can.")
			return
		}
	}
}

// shownRule is a rule as a row has it: without a credential, and without what looks like one
// where nothing says that it is, as in `env PIN=…` and `xargs -I…`.
func shownRule(rule string) string {
	return ruleWord().ReplaceAllStringFunc(textclean.Secrets(rule), func(word string) string {
		if givenOut(word) {
			return textclean.Masked
		}
		return word
	})
}

var ruleWord = lazily(`[A-Za-z0-9_+~-]{16,}`)

// How a Bash permission rule bounds the shell.
const (
	// shellScoped: the rule names commands, or is not a shell's at all.
	shellScoped = iota
	// shellOpen: every command, as the bare rule and its argument-less spellings.
	shellOpen
	// shellInterpreter: an interpreter and anything after it, which runs any command.
	shellInterpreter
)

// anyShellProgram are the programs that run whatever they are handed, so a
// rule allowing one with a wildcard allows every command by another way in. A
// version of python is one too (python3, python3.12). By what each is handed: a script, a
// program to start with its words, or a package to fetch and run.
var (
	anyShellProgram = strings.Fields("sh bash zsh dash ksh fish busybox node bun deno python python3 perl ruby php osascript " +
		"env xargs command exec eval sudo doas nohup time npx bunx pnpx uvx pipx")
	pythonVersion = regexp.MustCompile(`^python\d+(\.\d+)*$`)
)

// shellRule reads a Claude Code permission rule for how much of a shell it
// allows.
//
// Only the bare `Bash` was graded, so rewriting the flagged entry as `Bash(*)`
// turned the row green and `Bash(sh:*)` never had one. `*`, `:*` and `**` in the
// brackets say nothing about which command and are the bare rule. A prefix that
// is an interpreter, alone or with only its flags (`sh -c`, `python3 -c`), and
// then a wildcard, is the interpreter running anything: `Bash(git status:*)` is a
// decision about git, and `Bash(python3 script.py)` about one script. A prefix
// with another word in it (`python3 -m pytest`, `npx prettier`, `xargs grep`)
// names what runs and is left alone, even though a wildcard follows.
//
// An interpreter is one by its path too, and behind `env`, which runs what it is given.
func shellRule(rule string) int {
	rule = strings.TrimSpace(rule)
	name, args, bracketed := strings.Cut(rule, "(")
	if !strings.EqualFold(strings.TrimSpace(name), "bash") {
		return shellScoped
	}
	if !bracketed {
		return shellOpen
	}
	args, closed := strings.CutSuffix(strings.TrimSpace(args), ")")
	if !closed {
		return shellScoped
	}
	args = strings.TrimSpace(args)
	if args != "" && strings.Trim(args, "*: ") == "" {
		return shellOpen
	}
	prefix, wildcard := strings.CutSuffix(args, "*")
	if !wildcard {
		return shellScoped
	}
	words := strings.Fields(strings.TrimSuffix(strings.TrimSpace(prefix), ":"))
	if len(words) == 0 {
		return shellScoped
	}
	name, given := programOf(words)
	if !slices.Contains(anyShellProgram, name) && !pythonVersion.MatchString(name) || slices.ContainsFunc(given, func(w string) bool { return !strings.HasPrefix(w, "-") }) {
		return shellScoped
	}
	return shellInterpreter
}

// programOf is the name of the program that words run, and what it is given. Of `env` that
// is the one it starts, behind the flags and the variables, or itself where none is named.
func programOf(words []string) (string, []string) {
	for {
		name, given := path.Base(words[0]), words[1:]
		if name != "env" {
			return name, given
		}
		at := slices.IndexFunc(given, func(w string) bool { return !strings.HasPrefix(w, "-") && !strings.Contains(w, "=") })
		if at < 0 {
			return name, nil
		}
		words = given[at:]
	}
}

// orElse fills a hole a shallow parse could not, so a fix never prints an
// empty spot where a name belongs.
func orElse(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

// auditModelEndpoint reports a redirected model endpoint.
//
// It is the highest-consequence setting on this list and the one nothing
// warns about: every prompt an agent sends — including whatever it just read
// out of your repository — goes to whatever host this names, and whatever
// that host returns is what the agent then acts on. A proxy you run is a
// normal setup; a proxy you do not remember setting is an exfiltration
// channel and a prompt-injection channel at once.
//
// Reported and never judged: rta cannot know whose gateway that is.
func auditModelEndpoint(r *findings.Report) {
	for _, key := range []string{"ANTHROPIC_BASE_URL", "ANTHROPIC_API_URL", "OPENAI_BASE_URL", "OPENAI_API_BASE"} {
		v := strings.TrimSpace(os.Getenv(key))
		if v == "" {
			continue
		}
		r.Add(grpAgentModel, "endpoint", findings.Warn,
			key+" points this shell's agents at "+endpointForDisplay(v)+
				" — every prompt goes there, and what comes back is what the agent acts on. "+
				"Deliberate if it is your gateway; worth knowing either way", refInfoExposure)
	}
	for _, key := range []string{"ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_API_KEY", "OPENAI_API_KEY"} {
		if os.Getenv(key) != "" {
			r.Add(grpAgentModel, "model credential", findings.Info,
				key+" is set in this shell, so anything you launch from it inherits the key",
				refCredExposed)
		}
	}
}

// endpointForDisplay is a base URL as the row may print it: the host and
// path, never the userinfo. A gateway that authenticates with basic auth is
// configured as https://user:secret@gateway/, and the row used to echo the
// variable verbatim — the one credential this file printed, on the screen
// that gets pasted into an issue, while every other check here names a
// credential and never shows it. A value that is not a URL at all is shown
// as it is, since there is no userinfo to find in it.
//
// url.Parse refuses a userinfo holding a space, a `^`, a `{` or a `|`, which
// the URL parsers agents are written with percent-encode and send: such a
// value is masked by its shape (textclean.Userinfo), where it was printed
// whole for being refused.
func endpointForDisplay(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		if masked := textclean.Userinfo(raw); masked != raw {
			return masked + " (credentials in the URL not shown)"
		}
		return raw
	}
	if u.User == nil {
		return raw
	}
	u.User = nil
	return u.String() + " (credentials in the URL not shown)"
}

// auditRtaReach states the boundary this whole tool rests on, out loud.
//
// It is an `info` row and it is the most important one on the page. rta gates
// what an agent may do *over MCP*; the same agent with a shell can run the
// rta binary directly, issue itself a grant, and use it — and the CLI writes
// nothing to the agent ledger, so none of that appears in the record. rta
// cannot fix this and should not pretend to: it is software running as you,
// and so is the agent.
//
// What it can do is stop the misunderstanding, which is the one that makes
// people trust a boundary further than it goes.
func auditRtaReach(r *agentReport, clients []*aicli.Client, home string, catalog func() []plugin.Capability) {
	// The path is last and the point is first, because a list has one line for
	// it: "an agent that can run commands can run /very/long/path…" would
	// spend the whole row on a path and lose the sentence it is there for.
	detail := "an agent that can run commands can run rta itself: issue a grant, then call " +
		"capabilities the MCP record never sees. rta bounds an agent with no shell; with one, " +
		"these gates are hygiene rather than containment"
	if guard.Enabled() {
		// The row keeps telling the truth on a guarded machine: the
		// self-grant half is closed, the unrecorded-CLI half is not.
		detail = "an agent that can run commands can run rta itself and call capabilities the " +
			"MCP record never sees — the grant guard stops it issuing itself a grant, and the " +
			"rest stays true: with a shell, these gates are hygiene rather than containment"
	}
	if self, err := os.Executable(); err == nil {
		detail += " (" + shortPath(self) + ")"
	}
	r.Add(grpAgentTools, "rta itself", findings.Info, detail, refExcessivePriv)
	// Only where there is a file for the paste to land in, a client here whose
	// permission rules live somewhere this audit reads: handing another
	// client's user an edit for a file they do not have is a fix that fixes
	// nothing.
	for _, c := range clients {
		for _, f := range c.Configs {
			if !f.Deny {
				continue
			}
			r.addFix("rta-deny", c.Label+" — deny rta's own authority-expanding commands",
				"The ordinary shape of an agent reaching past rta's gates is a handful of its own "+
					"commands: issuing itself a grant, answering its own parked request, reading the "+
					"store, trusting a plugin. Deny them by name, in "+shortPath(c.PathIn(machine(home), "", f))+":\n\n"+
					denyIn(c, catalog)+
					"A string match is a seatbelt and not a wall — a shell can reach the same commands "+
					"other ways, and rta's own gates stay where they are precisely because of that. "+
					"What it refuses is the ordinary reach, and the ordinary reach is what happens. "+
					"The agent keeps every capability you granted it over MCP, where calls are "+
					"consented, bounded and recorded.")
		}
	}
}

// HumanOnlyPlugins is every plugin whose capabilities all answer to the
// person at the terminal — the ones an agent's shell must not reach
// either. Derived, because a list kept by hand went stale each time such a
// plugin was added: it named grant, agent, kv and lock, and missed
// operator and pkg. The predicate is "all of them" on purpose: a plugin
// that mixes human-only verbs with tools for agents drops out and keeps
// its hand-written line below, where somebody has to say which verbs.
func HumanOnlyPlugins(catalog func() []plugin.Capability) []string {
	if catalog == nil {
		return nil
	}
	all := map[string]bool{}
	for _, c := range catalog() {
		ns := plugin.Namespace(c.ID)
		if _, seen := all[ns]; !seen {
			all[ns] = true
		}
		if !c.HumanOnly {
			all[ns] = false
		}
	}
	var out []string
	for ns, every := range all {
		if every {
			out = append(out, ns)
		}
	}
	sort.Strings(out)
	return out
}

// HumanOnlyVerbs is the other half of the same derivation: the verbs of the
// plugins that mix which are for the person at the terminal — `audit doctor`
// for audit.doctor, spelled as the shell would run them — leaving out any
// plugin the block already names whole. Kept by hand this list was
// `audit clients` alone and had already missed the keys verbs; a verb marked
// HumanOnly tomorrow is on the block the day it lands.
func HumanOnlyVerbs(catalog func() []plugin.Capability) []string {
	if catalog == nil {
		return nil
	}
	whole := map[string]bool{}
	for _, ns := range append(HumanOnlyPlugins(catalog), handDenied...) {
		whole[ns] = true
	}
	var out []string
	for _, c := range catalog() {
		if !c.HumanOnly || whole[plugin.Namespace(c.ID)] {
			continue
		}
		out = append(out, strings.Join(c.Words(), " "))
	}
	sort.Strings(out)
	return out
}

// handDenied is what the shell must not reach and no declaration marks: the
// store whole, because its listing alone is reconnaissance, and the commands
// that admit a plugin's bytes, move what an upgrade resolves to, or open a
// location to one, which are commands rather than capabilities. An upgrade
// trusts the new build as an install does, and an index is where it is read
// from, so leaving either out left the way round the two that were named. A server
// registered with an entry of the store is a program that is handed it, as
// `rta kv exec` starts one.
var handDenied = []string{"kv", "mcp add", "plugin trust", "plugin access", "plugin install", "plugin upgrade", "plugin index"}

// HandDenied are those commands, for the tests that hold the docs and the command
// tree to them.
func HandDenied() []string { return slices.Clone(handDenied) }

// deniedCommands are all of them, as the shell would run each after `rta`.
func deniedCommands(catalog func() []plugin.Capability) []string {
	return append(append(HumanOnlyPlugins(catalog), handDenied...), HumanOnlyVerbs(catalog)...)
}

func denyBlock(catalog func() []plugin.Capability) string {
	names := deniedCommands(catalog)
	lines := make([]string, 0, len(names))
	for _, n := range names {
		lines = append(lines, "      \"Bash(rta "+n+":*)\"")
	}
	return "  \"permissions\": {\n    \"deny\": [\n" + strings.Join(lines, ",\n") + "\n    ]\n  }\n\n"
}

// lazily is the pattern expr, compiled where it is first asked for: every command pays for
// one that is compiled as the program starts.
func lazily(expr string) func() *regexp.Regexp {
	return sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(expr) })
}

// shortPath puts ~ back, so a finding names a path the reader recognises and
// does not print their username into an issue (plugin.ShortHome).
func shortPath(p string) string {
	home, _ := os.UserHomeDir()
	return plugin.ShortHome(p, home)
}
