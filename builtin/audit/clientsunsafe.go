package audit

import (
	"slices"
	"strings"

	"github.com/this-is-tobi/rta/internal/aicli"
	"github.com/this-is-tobi/rta/internal/handover"
	"github.com/this-is-tobi/rta/pkg/findings"
)

// Unsafe is what `rta audit clients` would find in s, were it registered with c under
// name.
func Unsafe(c *aicli.Client, name string, s aicli.Server) []findings.Finding {
	d := serverDecl{name: name, command: s.Command, args: s.Args, url: s.URL, helper: s.Headers, env: map[string]string{}}
	for _, line := range s.Env {
		variable := variableOf(line)
		d.env[variable] = line[min(len(variable)+1, len(line)):]
	}
	if s.URL != "" {
		d.entries, d.headers = handover.Headers(s.Headers), map[string]string{}
		for _, line := range s.Sent {
			name, value, _ := strings.Cut(line, ": ")
			d.headers[name] = value
		}
	} else {
		d = handedOver(d)
	}
	var r agentReport
	gradeServers(&r, agentFile{label: c.Label, path: c.MCP.AddTo, client: c}, []serverDecl{d})
	return slices.DeleteFunc(r.Findings, func(f findings.Finding) bool {
		return f.Status != findings.Warn && f.Status != findings.Fail
	})
}
