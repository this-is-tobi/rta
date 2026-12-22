package sdktest

import (
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

var (
	byURL = plugin.Service{Namespace: "demo", Product: "Demo", Reach: plugin.EndpointURL,
		Default: "http://127.0.0.1:8080", Switch: plugin.TLSByScheme, ClientCert: true}
	byAddress = plugin.Service{Namespace: "demo", Product: "Demo", Reach: plugin.EndpointAddress,
		Default: "127.0.0.1:6379", Port: 6379, Switch: plugin.TLSOnOff, ClientCert: true}
	byHost = plugin.Service{Namespace: "demo", Product: "Demo", Reach: plugin.EndpointHost,
		Default: "127.0.0.1", Port: 5432, Switch: plugin.TLSModes}
)

// connecting is a capability that declares fields beside an input of its own.
func connecting(id string, fields ...plugin.Field) plugin.Capability {
	c := ok()
	c.ID, c.NoPreview = id, true
	c.Inputs = append(slices.Clone(fields), c.Inputs...)
	return c
}

func demo(caps ...plugin.Capability) plugin.Plugin {
	return plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: caps}
}

// byHand is fields as an author who copies them writes them: everything that
// can be written in a literal, which is every exported field, and nothing else.
func byHand(fields []plugin.Field) []plugin.Field {
	out := make([]plugin.Field, len(fields))
	for i, f := range fields {
		from, to := reflect.ValueOf(f), reflect.ValueOf(&out[i]).Elem()
		for n := range from.NumField() {
			if from.Type().Field(n).IsExported() {
				to.Field(n).Set(from.Field(n))
			}
		}
	}
	return out
}

func servicesRule(t *testing.T, p plugin.Plugin, opts ...Option) *recorder {
	t.Helper()
	cfg := noConfig()
	for _, o := range opts {
		o(&cfg)
	}
	rec := &recorder{}
	if !checkDeclaration(rec, p) {
		t.Fatalf("the fixture does not validate, so the suite would never ask:\n%s", rec.errText())
	}
	checkSkips(rec, p, cfg)
	checkService(rec, p, cfg)
	return rec
}

// A connection written by hand is the one the suite is there to see, and a copy
// of what a Service declares, letter for letter, is still a copy: what the
// Service reads, checks and words is not behind it.
func TestAConnectionWrittenByHandFailsHoweverCloseACopyItIs(t *testing.T) {
	for _, tc := range []struct {
		service plugin.Service
		inputs  []string
	}{
		{byURL, []string{`"url"`}},
		{byAddress, []string{`"address"`, `"tls"`}},
		{byHost, []string{`"host"`, `"port"`, `"tls"`}},
	} {
		rec := servicesRule(t, demo(connecting("demo.item.list", byHand(tc.service.Fields())...)))
		if len(rec.errs) != 1 {
			t.Errorf("%s: %d failures, want one for the capability:\n%s", tc.service.Reach, len(rec.errs), rec.errText())
			continue
		}
		for _, want := range append(tc.inputs, "service: demo.item.list", "plugin.Service", "Fields()",
			serviceDocs, `sdktest.Skip(sdktest.RuleService, "demo.item.list", why)`) {
			if !strings.Contains(rec.errs[0], want) {
				t.Errorf("%s: the failure does not say %q:\n%s", tc.service.Reach, want, rec.errs[0])
			}
		}
		if strings.Contains(rec.errs[0], "ca-file") {
			t.Errorf("%s: the failure names an input with no endpoint role:\n%s", tc.service.Reach, rec.errs[0])
		}
	}
}

// What plugins do to a Service's settings on the way into a capability: a
// clause added to a Help or a whole one, a Default of their own, the CA no
// longer declared as a file, the credential and their own inputs beside them,
// one slice handed to every capability or a copy to each.
func TestAServicesSettingsPassHoweverAPluginPutsThemTogether(t *testing.T) {
	shared := byURL.Fields()
	edited := byURL.Fields()
	for i := range edited {
		f := &edited[i]
		switch f.Name {
		case "url":
			f.Help += " — the API's base"
			f.Default, f.Group = "https://api.example.com", "forge"
		case "ca-file":
			f.Help, f.File, f.Suggest = "PEM bundle", plugin.FileNone, nil
		}
	}
	edited = append(edited, plugin.Field{Name: "token", Type: plugin.Secret, Local: true, EnvFallback: true})
	narrowed := byHost.Fields()
	for i := range narrowed {
		if narrowed[i].Name == "tls" {
			narrowed[i].Default, narrowed[i].Options = plugin.TLSRequire, []string{plugin.TLSDisable, plugin.TLSRequire, plugin.TLSVerifyFull}
		}
	}
	reversed := byAddress.Fields()
	slices.Reverse(reversed)
	kept := map[string]plugin.Field{}
	for _, f := range byAddress.Fields() {
		kept[f.Name] = f
	}
	for what, caps := range map[string][]plugin.Capability{
		"as given":             {connecting("demo.item.list", byAddress.Fields()...)},
		"edited":               {connecting("demo.item.list", edited...)},
		"options narrowed":     {connecting("demo.item.list", narrowed...)},
		"one slice for two":    {connecting("demo.item.list", shared...), connecting("demo.thing.list", shared...)},
		"in another order":     {connecting("demo.item.list", reversed...)},
		"through a map":        {connecting("demo.item.list", kept["tls"], kept["address"], kept["ca-file"])},
		"two of them":          {connecting("demo.item.list", byURL.Fields()...), connecting("demo.thing.list", byHost.Fields()...)},
		"no connection at all": {ok()},
	} {
		if rec := servicesRule(t, demo(caps...)); len(rec.errs) != 0 {
			t.Errorf("%s: a Service's settings failed the rule:\n%s", what, rec.errText())
		}
	}
}

// The Service's methods read each setting by the name and the type it was
// declared with, and the host by its key, its role and that it is Local. A
// plugin that renames ca-file, to keep the key its users have, is given a call
// that never reads the CA they name, and with TLSOnOff one in the clear.
func TestAServicesSettingThatIsNoLongerTheOneItDeclaredFails(t *testing.T) {
	for what, tc := range map[string]struct {
		service plugin.Service
		input   string
		edit    func(*plugin.Field)
		says    string
	}{
		"renamed":           {byURL, "url", func(f *plugin.Field) { f.Name = "server" }, `Name, which was "url"`},
		"a CA renamed":      {byAddress, "ca-file", func(f *plugin.Field) { f.Name = "ca" }, `Name, which was "ca-file"`},
		"another key":       {byHost, "host", func(f *plugin.Field) { f.Config = "server" }, `Config, which was "host"`},
		"another type":      {byAddress, "tls", func(f *plugin.Field) { f.Type, f.Default = plugin.String, "off"; f.Options = []string{"off", "on"} }, "Type, which was bool"},
		"a caller's":        {byURL, "tls-server-name", func(f *plugin.Field) { f.Local, f.Config = false, "" }, "Local, which was true"},
		"the role dropped":  {byURL, "url", func(f *plugin.Field) { f.Endpoint = plugin.EndpointNone }, `Endpoint, which was "url"`},
		"the role replaced": {byURL, "url", func(f *plugin.Field) { f.Endpoint = plugin.EndpointAddress }, `Endpoint, which was "url"`},
	} {
		fields := tc.service.Fields()
		i := slices.IndexFunc(fields, func(f plugin.Field) bool { return f.Name == tc.input })
		tc.edit(&fields[i])
		rec := servicesRule(t, demo(connecting("demo.item.list", fields...)))
		if len(rec.errs) != 1 {
			t.Errorf("%s: %d failures, want 1:\n%s", what, len(rec.errs), rec.errText())
			continue
		}
		for _, want := range []string{"service: demo.item.list", `"` + fields[i].Name + `"`, tc.says, serviceDocs} {
			if !strings.Contains(rec.errs[0], want) {
				t.Errorf("%s: the failure does not say %q:\n%s", what, want, rec.errs[0])
			}
		}
	}
}

// Every way an input says where a call goes, and whether the rule asks about
// it. A role added to the SDK has to be decided here.
func TestEveryKindOfEndpointIsDecided(t *testing.T) {
	asked := map[plugin.EndpointRole]bool{
		plugin.EndpointNone:    false,
		plugin.EndpointURL:     true,
		plugin.EndpointAddress: true,
		plugin.EndpointHost:    true,
		plugin.EndpointPort:    true,
		// A switch of its own is half of the connection: which files turn TLS on,
		// and what a forward that turned it off leaves of them.
		plugin.EndpointTLS: true,
	}
	for _, role := range plugin.EndpointRoles() {
		want, decided := asked[role]
		if !decided {
			t.Errorf("nobody decided whether an input with the role %q is a Service's to declare", role)
			continue
		}
		c := connecting("demo.item.list", plugin.Field{Name: "at", Type: plugin.String, Local: true, Endpoint: role})
		if got := len(ownEndpoints(c)) > 0; got != want {
			t.Errorf("an input with the role %q is asked to come from a Service: %v, want %v", role, got, want)
		}
	}

	// A destination with no role is one no forward can fill, and what a Service
	// says of it would not hold: a daemon's socket, a cluster by its context, the
	// address a caller asks about.
	for what, f := range map[string]plugin.Field{
		"a daemon's socket":  {Name: "host", Type: plugin.String, Config: "host", Local: true, Default: "unix:///var/run/docker.sock"},
		"a kubeconfig's":     {Name: "context", Type: plugin.String, Config: "context", Local: true},
		"the caller's":       {Name: "url", Type: plugin.String, Required: true, Positional: true},
		"a server's by name": {Name: "address", Type: plugin.String},
	} {
		if rec := servicesRule(t, demo(connecting("demo.item.list", f))); len(rec.errs) != 0 {
			t.Errorf("%s: an input with no endpoint role failed the rule:\n%s", what, rec.errText())
		}
	}

	// A host that is a socket's path is no exception: a Service's host takes one.
	socket := byHand(byHost.Fields())
	socket[0].Default = "/var/run/demo"
	if rec := servicesRule(t, demo(connecting("demo.item.list", socket...))); len(rec.errs) != 1 {
		t.Errorf("a socket's path in an endpoint passed the rule:\n%s", rec.errText())
	}
}

// One capability is exempted by its ID, and by the plugin's name all of them:
// a plugin's capabilities share one connection, and thirty lines with one
// reason between them are read by nobody.
func TestAConnectionOfItsOwnIsExemptedForACapabilityOrForThePlugin(t *testing.T) {
	own := byHand(byAddress.Fields())
	p := demo(connecting("demo.item.list", own...), connecting("demo.thing.list", own...))

	if rec := servicesRule(t, p, Skip(RuleService, "demo", "its driver takes no tls.Config")); len(rec.errs) != 0 {
		t.Errorf("the plugin's exemption did not cover it:\n%s", rec.errText())
	}
	rec := servicesRule(t, p, Skip(RuleService, "demo.item.list", "why"))
	if len(rec.errs) != 1 || !strings.Contains(rec.errText(), "demo.thing.list") {
		t.Errorf("want the one capability with no exemption alone:\n%s", rec.errText())
	}
	// An edit to a Service's own setting is exempted the same way.
	renamed := byURL.Fields()
	renamed[0].Name = "server"
	if rec := servicesRule(t, demo(connecting("demo.item.list", renamed...)),
		Skip(RuleService, "demo", "why")); len(rec.errs) != 0 {
		t.Errorf("an exemption did not cover an edited setting:\n%s", rec.errText())
	}
}

// An exemption outlives its reason in silence: the connection moves to a
// Service, or the capability goes, and the line stays, printed on every run and
// exempting the next copy somebody writes there.
func TestAnExemptionFromTheServiceRuleThatNoLongerAppliesFails(t *testing.T) {
	own, moved := byHand(byAddress.Fields()), byAddress.Fields()
	for what, tc := range map[string]struct {
		p    plugin.Plugin
		opts []Option
		want string
	}{
		"the capability moved to a Service": {
			demo(connecting("demo.item.list", moved...)),
			[]Option{Skip(RuleService, "demo.item.list", "why")}, `Skip exempts demo.item.list,`},
		"the capability connects to nothing": {
			demo(ok()),
			[]Option{Skip(RuleService, "demo.item.list", "why")}, `Skip exempts demo.item.list,`},
		"the whole plugin moved": {
			demo(connecting("demo.item.list", moved...), connecting("demo.thing.list", moved...)),
			[]Option{Skip(RuleService, "demo", "why")}, `Skip exempts all of demo,`},
		"the plugin's covers nothing the others do not": {
			demo(connecting("demo.item.list", own...), connecting("demo.thing.list", moved...)),
			[]Option{Skip(RuleService, "demo", "why"), Skip(RuleService, "demo.item.list", "why")}, `Skip exempts all of demo,`},
		"a capability that is gone": {
			demo(connecting("demo.item.list", moved...)),
			[]Option{Skip(RuleService, "demo.gone.list", "why")}, `Skip names "demo.gone.list"`},
	} {
		rec := servicesRule(t, tc.p, tc.opts...)
		if len(rec.errs) != 1 || !strings.Contains(rec.errText(), tc.want) {
			t.Errorf("%s: want one failure saying %q:\n%s", what, tc.want, rec.errText())
		}
	}
	// Each of these exempts something, and another plugin's is that one's to judge.
	p := demo(connecting("demo.item.list", own...), connecting("demo.thing.list", own...))
	if rec := servicesRule(t, p, Skip(RuleService, "demo", "why"), Skip(RuleService, "demo.item.list", "why"),
		Skip(RuleService, "other", "why"), Skip(RuleService, "other.item.list", "why")); len(rec.errs) != 0 {
		t.Errorf("an exemption that still applies failed:\n%s", rec.errText())
	}
}

// The suite asks it: a rule nobody calls passes every test above.
func TestTheWholeSuiteHoldsAConnectionToAService(t *testing.T) {
	rec := &recorder{}
	checkAll(rec, demo(connecting("demo.item.list", byHand(byURL.Fields())...)), noConfig(), t.TempDir(), nil)
	if !strings.Contains(rec.errText(), "service: demo.item.list") {
		t.Errorf("the suite never asked where the connection comes from:\n%s", rec.errText())
	}
}

// The page a failure points at has the section it names.
func TestTheServiceRulePointsAtAPageThatIsThere(t *testing.T) {
	path, anchor, found := strings.Cut(strings.TrimPrefix(serviceDocs, "https://github.com/this-is-tobi/rta/blob/main/"), "#")
	page, err := os.ReadFile("../../../" + path)
	if err != nil || !found {
		t.Fatalf("%s names no page of this repository: %v", serviceDocs, err)
	}
	if anchor != "a-connection-declared-once" || !strings.Contains(string(page), "\n## A connection, declared once\n") {
		t.Errorf("%s has no section #%s", path, anchor)
	}
}
