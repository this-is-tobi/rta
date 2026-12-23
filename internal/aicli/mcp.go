package aicli

// MCP is how an MCP server is registered with a client, rta's own or another: the
// client's own command for it when rta knows one, and what to add and where otherwise.
type MCP struct {
	// Add is the arguments of the client's own command that registers s under name,
	// after Bin; nil for a client rta knows no command of, which only ever shows what
	// to add. It answers nil for a server that command cannot carry. scope is for a
	// client that has scopes, and says nothing to one that does not.
	Add func(scope Scope, name string, s Server) []string
	// Remove is the arguments that take name out again, of one scope for a client that
	// has them; nil where rta knows none.
	Remove func(scope Scope, name string) []string
	// Overwrites says that Add puts a server over the one that has its name, in the one
	// step and without a word. Another client refuses a name it holds, or rta does not
	// know: there the old one is taken out first.
	Overwrites bool
	// ByScope says that the client keeps its servers by scope, each of which rta reads
	// and Remove takes one out of.
	ByScope bool
	// Everywhere says that Add writes the client's one user-level file, so that
	// a registration for every project is what it always makes. "" for a client
	// with scopes, and for one where rta does not know which it writes and
	// would only be guessing.
	Everywhere string
	// Key is what the client's file keeps its servers under, a dotted path when that is
	// in an object of its own (`mcp.servers`), and TOML says that the file is TOML
	// rather than JSON.
	Key  string
	TOML bool
	// OlderKey is where an older release kept them, for a client that reads that still;
	// "" for one with one place. Beside the servers there, the client has settings of
	// its own, so that only what says which of the two forms it has (Form.Local,
	// Form.Remote) is one. Of a name that is under both, Key's is what it goes by.
	OlderKey string
	// Form is how the file writes each of them.
	Form Form
	// AddTo is the file a person adds the block to, and AddToUser the one for
	// every project when AddTo names another beside it.
	AddTo, AddToUser string
	// NameWithout are the characters the client's documentation asks a server's name not
	// to have, "" for none.
	NameWithout string
	// Note is anything a person needs beyond the block itself.
	Note string
	// Refs are the forms of a reference to a variable that the client expands
	// in the env and headers of a server, the one a fix spells first; none for
	// a client that expands none.
	Refs []Ref
	// Refer is the sentence a fix gives for naming variable from the file
	// rather than holding its value there, for the entry key of an env block
	// or, with header, of a headers block; nil for a client where spelling the
	// first of Refs is the whole of it.
	Refer func(key, variable string, header bool) string
	// Restart are the arguments of the client's own command that start again what it
	// leaves running between its sessions, for one whose references are read in the
	// environment of that and not in the one a session is opened from. Environment is
	// what a person has to know of it.
	Restart     []string
	Environment string
	// HeadersHelper is the key under which a declaration of the client names a
	// command that prints the headers of a remote server, "" for a client that
	// asks no command for them.
	HeadersHelper string
	// Emptied are the variables the client reads as empty in the url and the
	// headers of a remote server.
	Emptied []string
}

// Scope is where a client with scopes keeps one registration, named as its own
// flag names it.
type Scope string

const (
	ScopeLocal   Scope = "local"   // one directory, for this person
	ScopeUser    Scope = "user"    // every project
	ScopeProject Scope = "project" // one project, for everybody who has it
)

// Ref is a form in which a client's file names a variable of the environment
// that launches it.
type Ref uint8

const (
	RefBraces     Ref = iota // ${NAME}, and ${NAME:-default}
	RefBracesOnly            // ${NAME}, with no default
	RefEnv                   // ${env:NAME}
	RefInput                 // ${input:id}, a value the client asks for
	RefBare                  // $NAME
	RefPlainEnv              // {env:NAME}
	RefPlainFile             // {file:path}, what is in a file
)

// Spell is a reference to name in the form r.
func (r Ref) Spell(name string) string {
	switch r {
	case RefEnv:
		return "${env:" + name + "}"
	case RefInput:
		return "${input:" + name + "}"
	case RefBare:
		return "$" + name
	case RefPlainEnv:
		return "{env:" + name + "}"
	case RefPlainFile:
		return "{file:" + name + "}"
	}
	return "${" + name + "}"
}

// addAfterDashes is `mcp add <name> [--env NAME=value]... -- <command> <arguments>`, a
// command several clients have, with -- between the client's own flags and the
// server's: without it `--as` is read by the client. None of them can say with it that
// a remote server's headers come from a command.
func addAfterDashes(_ Scope, name string, s Server) []string {
	if s.URL != "" {
		return nil
	}
	return addLocal(name, s)
}

// addLocal is that command for a server the client starts, flags being the client's
// own beside the variables.
func addLocal(name string, s Server, flags ...string) []string {
	args := []string{"mcp", "add", name}
	for _, line := range s.Env {
		args = append(args, "--env", line)
	}
	return append(append(append(args, flags...), "--", s.Command), s.Args...)
}

// removeNamed is `mcp remove <name>`, for a client with one file to take it out of.
func removeNamed(_ Scope, name string) []string { return []string{"mcp", "remove", name} }
