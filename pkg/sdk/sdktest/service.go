package sdktest

import (
	"fmt"
	"strings"

	"github.com/this-is-tobi/rta/internal/servicefield"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// serviceDocs is where an author reads what a Service gives them. An address and
// not a path: the message is read in a plugin's repository, which has no copy.
const serviceDocs = "https://github.com/this-is-tobi/rta/blob/main/docs/40-plugins/21-declaring-inputs.md" +
	"#a-connection-declared-once"

// checkService holds the connection a capability declares to a plugin.Service:
// every input that takes an endpoint role came out of one's Fields, and every
// input that did is still the one it declared.
//
// A failure and not a note. A connection written by hand passes every other
// rule here and works against the server its author tried it on; what it says
// less of shows on the operator's side — a route that is down told as a port
// nobody listens on, a certificate for another name through a forward, a proxy's
// certificate taken for the server's — where no test of the plugin's looks.
//
// **Which it is, is asked of the input and never guessed from it.** A copy can be
// letter for letter what a Service declares, and a Service's own fields come back
// with another Help, another Default and other inputs around them, so nothing an
// input says can tell the two apart (internal/servicefield).
//
// What it cannot see is a destination declared with no endpoint role: a daemon's
// socket, a cluster by its context, an address a caller asks about. No forward
// can fill one either, and most are no Service's business. Nor whether a handler
// goes on to use the Service whose settings it declared.
func checkService(t reporter, p plugin.Plugin, cfg config) {
	t.Helper()

	exempted := map[string]bool{}
	for _, c := range p.Capabilities {
		own, changed := ownEndpoints(c), changedSettings(c)
		if len(own) == 0 && len(changed) == 0 {
			continue
		}
		// The capability's own exemption before the plugin's, so that one for the
		// plugin has to cover something no other does.
		if id := c.ID; cfg.skipped(RuleService, id) {
			exempted[id] = true
			continue
		}
		if cfg.skipped(RuleService, p.Name) {
			exempted[p.Name] = true
			continue
		}
		if len(own) > 0 {
			t.Errorf("sdktest: %s: %s declares a connection of its own, %s %s: declare one plugin.Service, put its "+
				"Fields() in the capability's Inputs instead, and connect with its Target, TLS or HTTPClient and its "+
				"Refusal (%s). If a Service cannot say it, say why with sdktest.Skip(sdktest.RuleService, %q, why), "+
				"or with %q for every capability of the plugin",
				RuleService, c.ID, format.Plural(len(own), "input", "inputs"), strings.Join(own, ", "),
				serviceDocs, c.ID, p.Name)
		}
		for _, change := range changed {
			t.Errorf("sdktest: %s: %s changes a setting of its plugin.Service, %s: the Service reads each setting by "+
				"the name and the type it gave it, and the host by the rest, so leave Name, Type, Config, Local and "+
				"Endpoint as Fields() returns them and change any other field (%s)",
				RuleService, c.ID, change, serviceDocs)
		}
	}
	staleExemptions(t, p, cfg, exempted)
}

// staleExemptions fails each Skip of RuleService that exempted nothing: a
// connection that has moved to a Service leaves its exemption behind, on the
// record on every run, and the next connection written by hand there is exempted
// by a reason nobody gave for it. One naming a capability that is not there is
// checkSkips' to say.
func staleExemptions(t reporter, p plugin.Plugin, cfg config, exempted map[string]bool) {
	t.Helper()

	if cfg.skipped(RuleService, p.Name) && !exempted[p.Name] {
		t.Errorf("sdktest: %s: Skip exempts all of %s, and no capability needs it: each takes its connection from a "+
			"plugin.Service, declares none or has a Skip of its own. Remove it", RuleService, p.Name)
	}
	for _, c := range p.Capabilities {
		if cfg.skipped(RuleService, c.ID) && !exempted[c.ID] {
			t.Errorf("sdktest: %s: Skip exempts %s, which takes its connection from a plugin.Service or declares none, "+
				"so it exempts nothing. Remove it", RuleService, c.ID)
		}
	}
}

// ownEndpoints names, quoted, the inputs of c that take an endpoint role and came
// out of no Service. Every role, `port` and `tls` among them: a switch written
// beside a Service's address is one the Service does not read.
func ownEndpoints(c plugin.Capability) []string {
	var own []string
	for _, f := range c.Inputs {
		if declared, _ := servicefield.Read(f); f.Endpoint != plugin.EndpointNone && !declared {
			own = append(own, fmt.Sprintf("%q", f.Name))
		}
	}
	return own
}

// changedSettings words, for each input of c that came out of a Service and is
// not the one it declared, which input it is and what changed.
func changedSettings(c plugin.Capability) []string {
	var changes []string
	for _, f := range c.Inputs {
		if _, changed := servicefield.Read(f); changed != "" {
			changes = append(changes, fmt.Sprintf("input %q: its %s", f.Name, changed))
		}
	}
	return changes
}
