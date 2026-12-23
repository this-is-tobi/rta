package aicli

// MCP is how rta is registered with a client as an MCP server: the client's own
// command for it when rta knows one, and what to add and where otherwise.
type MCP struct {
	// Add is the arguments of the client's own command that registers s, after
	// Bin; nil for a client rta has no verified way to register with, which
	// only ever shows what to add. scope is for a client that has scopes, and
	// says nothing to one that does not.
	Add func(scope Scope, s Server) []string
	// Remove is the arguments that take rta out of one scope, nil where rta
	// has not verified one. A client with it has scopes, each of which its
	// registrations are read by: that is what lets a second install replace
	// the first rather than refuse beside it.
	Remove func(scope Scope) []string
	// Everywhere says that Add writes the client's one user-level file, so that
	// a registration for every project is what it always makes. "" for a client
	// with scopes, and for one where rta does not know which it writes and
	// would only be guessing.
	Everywhere string
	// Key is what the client's file keeps its servers under, and TOML says that
	// the file is TOML rather than JSON.
	Key  string
	TOML bool
	// AddTo is the file a person adds the block to, and AddToUser the one for
	// every project when AddTo names another beside it.
	AddTo, AddToUser string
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
	// HeadersHelper is the key under which a declaration of the client names a
	// command that prints the headers of a remote server, "" for a client that
	// asks no command for them.
	HeadersHelper string
	// Emptied are the variables the client reads as empty in the url and the
	// headers of a remote server.
	Emptied []string
}

// Scoped says whether the client keeps registrations by scope.
func (m *MCP) Scoped() bool { return m.Remove != nil }

// Server is what a client starts: a command and its arguments.
type Server struct {
	Command string   `json:"command"`
	Args    []string `json:"args"`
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
	}
	return "${" + name + "}"
}

// addAfterDashes is `mcp add rta -- <command> <arguments>`, with -- between the
// client's own flags and rta's: without it `--as` is read by the client.
func addAfterDashes(_ Scope, s Server) []string {
	return append([]string{"mcp", "add", "rta", "--", s.Command}, s.Args...)
}
