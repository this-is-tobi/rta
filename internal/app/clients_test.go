package app

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/builtin/audit"
	"github.com/this-is-tobi/rta/internal/aicli"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/hook"
	"github.com/this-is-tobi/rta/internal/usage"
)

// What an entry of the registry promises, held for every one of them against
// the packages that attach code to it. A client added to internal/aicli fails
// here until its parts are there or its entry says why one is not.

func TestEveryEntryIsWhole(t *testing.T) {
	names := map[string]string{}
	once := func(c *aicli.Client, what, text string) {
		if other, taken := names[what+" "+text]; taken {
			t.Errorf("%s and %s have one %s, %q", c.Label, other, what, text)
		}
		names[what+" "+text] = c.Label
	}
	for _, c := range aicli.Clients() {
		if !regexp.MustCompile(`^[a-z]+$`).MatchString(c.Name) || c.Label == "" {
			t.Errorf("a client is named %q and labelled %q", c.Name, c.Label)
		}
		once(c, "name", c.Name)
		once(c, "label", c.Label)
		once(c, "short name", c.ShortLabel())
		if c.Short != "" && len(c.Short) >= len(c.Label) {
			t.Errorf("%s has a short name no shorter than its label, %q", c.Label, c.Short)
		}
		if c.MCP == nil && c.Hooks == nil {
			t.Errorf("rta neither registers with %s nor hears from it", c.Label)
		}
		if c.MCP == nil && len(c.Configs) > 0 {
			t.Errorf("%s: the audit reads %v, and the entry does not say how a server in them names a variable", c.Label, c.Configs)
		}
		if c.MCP != nil {
			holdMCP(t, c)
		}
		if c.Hooks != nil {
			holdHooks(t, c)
		}
	}
}

func holdMCP(t *testing.T, c *aicli.Client) {
	t.Helper()
	m := c.MCP
	if m.Key == "" || m.AddTo == "" {
		t.Errorf("%s: a block is printed with no key, or no file to add it to: %+v", c.Label, m)
	}
	if !slices.ContainsFunc(c.Configs, func(f aicli.Config) bool { return strings.Contains(m.AddTo, filepath.Base(f.Path)) }) {
		t.Errorf("%s: a person is told to add the block to %s, which is none of the files rta reads: %+v", c.Label, m.AddTo, c.Configs)
	}
	if len(m.Refs) == 0 && m.Refer == nil {
		t.Errorf("%s: its entry says neither which references to a variable it expands nor what to do instead", c.Label)
	}
	if m.Add != nil && c.Bin == "" {
		t.Errorf("%s: rta has a command that registers it and no binary to run", c.Label)
	}
	if m.Add != nil && m.ByScope == (m.Everywhere != "") {
		t.Errorf("%s: its command writes one file, which its entry says is for every project, or it has scopes: %+v", c.Label, m)
	}
	if m.ByScope && m.Remove == nil {
		t.Errorf("%s: it has scopes, and nothing takes a registration out of one", c.Label)
	}
	if len(m.Emptied) > 0 && len(m.Refs) == 0 {
		t.Errorf("%s: it empties variables and expands no reference to one", c.Label)
	}
}

func holdHooks(t *testing.T, c *aicli.Client) {
	t.Helper()
	cli, ok := hook.Find(c.Name)
	if !ok {
		t.Errorf("%s: has hooks and is no CLI of the hooks", c.Label)
		return
	}
	same := func(what string, says, does bool) {
		if says != does {
			t.Errorf("%s: %s: the entry says %v and its line in internal/hook/table.go %v", c.Label, what, says, does)
		}
	}
	same("rta's hooks can be installed", c.Hooks.Install != nil, cli.Render != nil)
	same("its hooks file is the person's own", c.Hooks.Install != nil && c.Hooks.Install.Merge != "", cli.Commands != nil)
	same("an answer is written for its hooks", c.Hooks.Asks != nil, cli.Encode != nil)
	same("it has a status line", c.Hooks.StatusLine != "", cli.ReadLine != nil)
	same("its plan's figures are read", c.Plan != nil && c.Plan.Windows != "", cli.ReadLine != nil || cli.PlanInHistory != nil)
	if c.Hooks.Install == nil {
		// Heard through another's hooks: it has no files of its own to look in.
		return
	}
	if c.HomeDir == "" || len(c.Hooks.Sessions) == 0 || len(c.Hooks.Events) == 0 {
		t.Errorf("%s: rta puts hooks into it and does not know its directory, its sessions or its events", c.Label)
	}
	if c.Plan == nil || c.Plan.NoneYet == "" {
		t.Errorf("%s: nothing says why there are no figures of its plan", c.Label)
	}
	if c.Plan != nil && c.Plan.Stated {
		cfg, err := config.Parse([]byte("hooks:\n  plans:\n    " + c.Name + ": 1000 credits\n"))
		if err != nil {
			t.Fatalf("%s: %v", c.Label, err)
		}
		if _, allowance, _ := cfg.Hooks.Usage(); allowance[c.Name].N != 1000 {
			t.Errorf("%s: its plan is stated in the configuration, and hooks.plans.%s states none: %v", c.Label, c.Name, allowance)
		}
	}
	read := slices.Contains(usage.Histories(), c.Name)
	if read == (c.NoHistory != "") {
		t.Errorf("%s: its history has a reader: %v; its entry says why it has none: %q", c.Label, read, c.NoHistory)
	}
	if c.NoHistory != "" && !strings.HasSuffix(c.NoHistory, ".") {
		t.Errorf("%s: why its history is not read is a sentence, and reads %q", c.Label, c.NoHistory)
	}
}

func TestEveryReadHistoryIsAClientOfTheRegistry(t *testing.T) {
	for _, name := range usage.Histories() {
		if _, ok := hook.Find(name); !ok {
			t.Errorf("a history is read for %q, which is no CLI of the registry", name)
		}
	}
}

// machineOf is a machine with c on it and nothing else, its directory moved by
// its variable when it has one: home, the directory the client keeps its files
// in, and the one it is run in.
func machineOf(t *testing.T, c *aicli.Client) (home, files, wd string) {
	t.Helper()
	var onPath []string
	if c.Bin != "" {
		onPath = append(onPath, c.Bin)
	}
	home, _ = hookMachine(t, onPath...)
	wd = t.TempDir()
	if c.HomeEnv == "" {
		return home, c.HomeIn(machine(home)), wd
	}
	files = t.TempDir()
	t.Setenv(c.HomeEnv, files)
	return home, files, wd
}

func writeAt(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// The registration, the audit and the doctor each look for the client's file.
func TestEveryClientsRegistrationIsReadWhereItsEntrySays(t *testing.T) {
	server := aicli.Server{Command: "/opt/rta", Args: serveArgs("held", serveOptions{})}
	for _, c := range mcpClients() {
		t.Run(c.Name, func(t *testing.T) {
			home, files, wd := machineOf(t, c)
			env := machine(home)
			if got := c.HomeIn(env); got != files {
				t.Fatalf("its files are in %s, want %s", got, files)
			}
			if !c.Found(env) && c.Bin != "" {
				t.Error("its command is on PATH and it is not found")
			}
			if registeredWith(c, home, wd) {
				t.Fatal("registered on a machine with none of its files")
			}

			// Left behind at the default place, a file is another configuration's.
			if c.HomeEnv != "" {
				still := env
				still.Getenv = func(string) string { return "" }
				for _, f := range c.Configs {
					if f.Place != aicli.InProject && f.Env == "" {
						writeAt(t, c.PathIn(still, wd, f), c.MCP.Block("rta", server))
					}
				}
				if registeredWith(c, home, wd) {
					t.Errorf("registered by a file its variable, %s, moved it away from", c.HomeEnv)
				}
			}

			i := slices.IndexFunc(c.Configs, func(f aicli.Config) bool {
				return f.Place != aicli.InProject && strings.Contains(c.MCP.AddTo, filepath.Base(f.Path))
			})
			if i < 0 {
				t.Fatalf("none of its own files is in %q: %+v", c.MCP.AddTo, c.Configs)
			}
			path := c.PathIn(env, wd, c.Configs[i])
			writeAt(t, path, c.MCP.Block("rta", server))
			if c.MCP.ByScope && len(scopedRegistrations(c, home, wd)) == 0 {
				t.Fatalf("its registrations have scopes, and nothing reads them from %s: audit.RegistrationsByScope "+
					"(builtin/audit/clientsregistered.go) needs a reader of its file", path)
			}

			found, _ := audit.Registrations(home, wd)
			at := slices.IndexFunc(found, func(r audit.Registration) bool { return r.Client == c.Name })
			if at < 0 || found[at].File != path || found[at].Label != c.Label || found[at].As() != "held" {
				t.Errorf("the audit reads %+v, want %s registered in %s", found, c.Label, path)
			}
			if !registeredWith(c, home, wd) {
				t.Error("init would register it again")
			}
			if plan := planInstall(installRequest{client: c, as: "held", global: true}, server, machine(home), wd); c.MCP.Add != nil && !plan.nothingToDo() {
				t.Errorf("the install does not see the registration, and would run %v", plan.steps)
			}
			// Its own rows: ~/.gemini is two clients', and either is found by it.
			rows := slices.DeleteFunc(otherClientRows(home, wd), func(r [3]string) bool { return r[0] != c.Name })
			if c.MCP.ByScope {
				rows = scopedRows(c, true, scopedRegistrations(c, home, wd))
			}
			if len(rows) != 1 || rows[0][1] != "ok" || !strings.Contains(rows[0][2], "starts rta as held") {
				t.Errorf("the doctor says %v", rows)
			}
		})
	}
}

// homePath is the first path under ~ in a sentence.
var homePath = regexp.MustCompile(`~/[^\s,;)]+`)

// The hooks are written where the client looks, and where its entry tells the
// person they are.
func TestEveryCLIsHooksGoWhereItsEntrySays(t *testing.T) {
	for _, c := range installableCLIs() {
		t.Run(c.Name, func(t *testing.T) {
			home, files, _ := machineOf(t, &c.Client)
			if _, errOut, err := hookRun(t, "hook", "install", c.Name, "--yes"); err != nil {
				t.Fatalf("%v\n%s", err, errOut)
			}
			written := homeFiles(t, files)
			if len(written) == 0 {
				t.Fatalf("nothing was written in %s", files)
			}
			if c.HomeEnv != "" {
				if left := homeFiles(t, filepath.Join(home, c.HomeDir)); len(left) > 0 {
					t.Errorf("%s moves its files, and rta wrote %v in ~/%s", c.HomeEnv, left, c.HomeDir)
				}
			}
			said := homePath.FindString(c.Install.Into)
			for _, f := range written {
				if path := "~/" + filepath.Join(c.HomeDir, f); path != said && !strings.HasPrefix(path, said+"/") {
					t.Errorf("wrote %s, and the entry says %s", path, c.Install.Into)
				}
			}
			out, _, err := hookRun(t, "hook", "status", "--no-color")
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(out, c.Label) {
				t.Errorf("status does not name %s:\n%s", c.Label, out)
			}
		})
	}
}

// The tally and the hooks find the sessions of one directory: a session the
// reader reads is one that says when the CLI was last used, and one left where
// the CLI's variable moved it away from is neither.
func TestEveryReadHistoryIsWhereTheHooksLookForSessions(t *testing.T) {
	for _, name := range usage.Histories() {
		t.Run(name, func(t *testing.T) {
			c, ok := hook.Find(name)
			if !ok {
				t.Fatal("no such CLI")
			}
			home, files, _ := machineOf(t, &c.Client)
			env := machine(home)
			fixture := filepath.Join("..", "usage", "testdata", name)
			keepIn := func(dir string) {
				t.Helper()
				if err := os.CopyFS(dir, os.DirFS(fixture)); err != nil {
					t.Fatalf("%s has no fixtures at %s: %v", c.Label, fixture, err)
				}
			}
			read := func() []usage.Row {
				t.Helper()
				tally, _, err := usage.CatchUp(t.TempDir(), usage.RootsIn(env), usage.Options{
					Budget: time.Minute, Keep: 30 * 24 * time.Hour, UsageKeep: 400 * 24 * time.Hour,
					Now: time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC),
				})
				if err != nil {
					t.Fatal(err)
				}
				return tally.Rows(time.Time{})
			}

			if c.HomeEnv != "" {
				still := env
				still.Getenv = func(string) string { return "" }
				keepIn(c.HomeIn(still))
				if rows, used := read(), c.LastUsed(env); len(rows) > 0 || !used.IsZero() {
					t.Errorf("%s moves its files, and the ones left behind are read: %d rows, last used %v", c.HomeEnv, len(rows), used)
				}
			}
			keepIn(files)
			rows := read()
			if len(rows) == 0 {
				t.Errorf("its reader found nothing in %s", files)
			}
			for _, r := range rows {
				if r.CLI != name {
					t.Errorf("its reader files a call under %q", r.CLI)
				}
			}
			if c.LastUsed(env).IsZero() {
				t.Errorf("the hooks find no session in %s, where its history was read", files)
			}
		})
	}
}

// One name on every page: what the install answers, and the doctor and init
// with it, is the label the hooks' pages and the audit use.
func TestEveryClientIsCalledByItsLabel(t *testing.T) {
	for _, c := range mcpClients() {
		t.Run(c.Name, func(t *testing.T) {
			machineOf(t, c)
			out, errOut, err := hookRun(t, "mcp", "install", c.Name, "--show", "-o", "json")
			if err != nil {
				t.Fatalf("%v\n%s", err, errOut)
			}
			if got := answerPairs(t, out)["client"]; got != c.Label {
				t.Errorf("the install names it %q, want %q", got, c.Label)
			}
			plan, errOut, err := hookRun(t, "init", "--dry-run", "--no-color")
			if err != nil && c.Bin != "" {
				t.Fatalf("%v\n%s", err, errOut)
			}
			if c.Bin != "" && !strings.Contains(plan+errOut, c.Label) {
				t.Errorf("init does not name %s:\n%s%s", c.Label, plan, errOut)
			}
		})
	}
}

// docTable is the rows of the table in a page that starts with header, each
// the cells after its first one, by that one.
func docTable(t *testing.T, rel, header string) map[string][]string {
	t.Helper()
	_, table, ok := strings.Cut(readDoc(t, repoRoot(t), rel), "\n"+header)
	if !ok {
		t.Fatalf("%s has no table that starts %q", rel, header)
	}
	rows := map[string][]string{}
	// What is left of the header's own line, and the line under it.
	for _, line := range strings.Split(table, "\n")[2:] {
		if !strings.HasPrefix(line, "| ") {
			break
		}
		cells := strings.Split(strings.Trim(line, "| "), " | ")
		rows[cells[0]] = cells[1:]
	}
	return rows
}

// The page about the clients has a row for each of them, and it says what the
// install does for that client and which file the registration is in.
func TestTheClientsPageHasARowForEachClient(t *testing.T) {
	const page = "docs/30-boundary/60-ai-clients.md"
	rows := docTable(t, page, "| Client | `rta mcp install` | Configuration file |")
	for _, c := range mcpClients() {
		row, ok := rows[c.Label]
		if !ok || len(row) < 2 {
			t.Errorf("the table of %s has no row for %s", page, c.Label)
			continue
		}
		delete(rows, c.Label)
		does, file := row[0], row[1]
		if c.MCP.Add == nil {
			if does != "prints the block" {
				t.Errorf("%s: %s says the install %s, and rta has no command to run for it", page, c.Label, does)
			}
		} else {
			ran := c.Bin + " " + strings.Join(c.MCP.Add("", "rta", aicli.Server{Command: "/opt/rta"}), " ")
			said, runs := strings.CutPrefix(does, "runs `")
			if !runs || !strings.HasPrefix(ran, strings.TrimSuffix(said, "`")+" ") {
				t.Errorf("%s: %s says the install %s, and it runs `%s`", page, c.Label, does, ran)
			}
		}
		for _, path := range homePath.FindAllString(c.MCP.AddTo, -1) {
			if !strings.Contains(file, "`"+path+"`") {
				t.Errorf("%s: %s has its registration in %s, and the install says %s", page, c.Label, file, path)
			}
		}
		if c.HomeEnv != "" && !strings.Contains(file, "`"+c.HomeEnv+"`") {
			t.Errorf("%s: %s has its registration in %s, and %s moves it", page, c.Label, file, c.HomeEnv)
		}
	}
	for label := range rows {
		t.Errorf("the table of %s has a row for %s, which is no client of the registry", page, label)
	}
}

// The page about what the CLIs did says of each where the figures of its plan
// and its tokens come from.
func TestTheTablesOfPlansAndTokensHaveARowForEachCLI(t *testing.T) {
	const page = "docs/30-boundary/42-what-your-ai-clis-did.md"
	for _, header := range []string{"| CLI | Where its figures come from |", "| CLI | Where its tokens come from |"} {
		rows := docTable(t, page, header)
		for _, c := range installableCLIs() {
			if len(rows[c.Label]) == 0 {
				t.Errorf("the table %q of %s has no row for %s", header, page, c.Label)
			}
			delete(rows, c.Label)
		}
		for label := range rows {
			t.Errorf("the table %q of %s has a row for %s, which is no CLI of the registry", header, page, label)
		}
	}
}
