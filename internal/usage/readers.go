package usage

import (
	"github.com/this-is-tobi/rta/internal/aicli"
	"github.com/this-is-tobi/rta/internal/plans"
)

// readers are the readers of the AI CLIs' own histories, one to a CLI. A CLI
// with none here says in its entry where what its calls spent is read from
// (aicli.Client.NoHistory).
var readers = []reader{claudeReader{}, codexReader{}, copilotReader{}}

// Histories are the CLIs whose history is read, by name.
func Histories() []string {
	out := make([]string, len(readers))
	for i, r := range readers {
		out[i] = r.cli()
	}
	return out
}

// Roots are the configuration directories of the CLIs whose history is read, by
// the CLI's name: one that is not there, or "", is a CLI that is not read.
type Roots map[string]string

// RootsIn are the directories of every CLI with a reader, each where the CLI
// itself has it on env's machine.
func RootsIn(env aicli.Env) Roots {
	out := make(Roots, len(readers))
	for _, name := range Histories() {
		if c, ok := aicli.Find(name); ok {
			out[name] = c.HomeIn(env)
		}
	}
	return out
}

// sourcesOf is what a catch-up reads: the histories under r, and the totals the
// status line kept in dataDir.
func sourcesOf(r Roots, dataDir string) []source {
	out := make([]source, 0, len(readers)+1)
	for _, h := range readers {
		out = append(out, source{h, r[h.cli()]})
	}
	return append(out, source{statusLineReader{}, plans.TotalsDir(dataDir)})
}
