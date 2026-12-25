package app

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// withService is configRegistry and a plugin that is reached by an address, which a
// person writes a password into.
func withService(t *testing.T) *registry.Registry {
	t.Helper()
	reg := configRegistry(t)
	run := func(context.Context, plugin.Request) (view.View, error) { return view.Text{Body: "ok"}, nil }
	if err := reg.Register(plugin.Plugin{Name: "web", Summary: "web", Capabilities: []plugin.Capability{
		{ID: "web.get", Summary: "get", Safety: plugin.Read, Run: run, Inputs: []plugin.Field{
			{Name: "address", Type: plugin.String, Config: "address", Local: true},
			{Name: "mirrors", Type: plugin.StringSlice, Config: "get.mirrors"},
			{Name: "path", Type: plugin.String},
			{Name: "bearer", Type: plugin.Secret},
		}},
	}}); err != nil {
		t.Fatal(err)
	}
	return reg
}

// A password reaches the file under a name that is one letter off, inside an address, and
// under a plugin that is not here to say what its keys are. A profile's was withheld in
// each of the three, and the same line in a `plugins:` section or a tile was printed.
func TestNoConfigCommandPrintsACredentialOfAPluginsSection(t *testing.T) {
	word := strings.Repeat("hunter", 2)
	text := strings.ReplaceAll(`plugins:
  net:
    pasword: WORD
    ping:
      pasword: WORD
    timeout: 7
  web:
    address: https://ana:s/WORD@web.internal:8443
    get:
      mirrors: ["https://ana:WORD@m.internal", n.internal]
    get.bearer: WORD
  vault@0123456789ab:
    address: https://ana:WORD@vault.internal
    token: WORD
dashboard:
  add:
    - id: web.get
      with: {address: "https://ana:WORD@tile.internal", passwrd: WORD, path: /status}
    - id: vault.get
      with: {path: WORD}
  views:
    ops:
      tiles:
        - id: web.get
          with: {bearer: WORD}
profiles:
  prod:
    plugins:
      web: {set: {address: web.internal}}
    dashboard:
      tiles:
        - id: web.get
          with: {tokn: WORD}
`, "WORD", word)
	reg := withService(t)
	for _, args := range [][]string{
		{"config"},
		{"config", "show", "-o", "json"},
		{"config", "show", "-o", "yaml"},
		{"config", "get", "plugins"},
		{"config", "get", "plugins", "-o", "json"},
		{"config", "get", "plugins.net"},
		{"config", "get", "plugins.net.pasword"},
		{"config", "get", "plugins.net.ping"},
		{"config", "get", "plugins.net.ping.pasword"},
		{"config", "get", "plugins.web"},
		{"config", "get", "plugins.web.address"},
		{"config", "get", "plugins.web.get.mirrors"},
		{"config", "get", "plugins.web.get.bearer"},
		{"config", "get", "plugins.vault@0123456789ab"},
		{"config", "get", "plugins.vault@0123456789ab.address"},
		{"config", "get", "plugins.vault@0123456789ab.token"},
		{"config", "get", "dashboard"},
		{"config", "get", "dashboard.add"},
		{"config", "get", "dashboard.views.ops"},
		{"config", "get", "profiles"},
		{"config", "get", "profiles.prod.dashboard"},
		{"dashboard", "list", "-o", "json"},
		{"dashboard", "list", "--view", "ops", "-o", "json"},
		{"config", "check"},
		{"doctor"},
	} {
		out, errOut, _, _ := configRun(t, reg, text, args...)
		if strings.Contains(out+errOut, word) {
			t.Errorf("%v printed a credential:\n%s\n%s", args, out, errOut)
		}
	}
}

// What is withheld says why, and every value that is no credential is where it was.
func TestAValueWithheldFromASectionSaysWhy(t *testing.T) {
	const text = `plugins:
  net:
    pasword: x1
    timeout: 7
    name: probe
    token: x2
    ping: {count: 3, timeout: 4}
  web:
    get: {bearer: x5}
    address: https://ana:x3@web.internal:8443
    get.mirrors: [m.internal, "https://ana:x4@n.internal"]
  vault@0123456789ab:
    address: vault.internal
`
	reg := withService(t)
	out, _, _, err := configRun(t, reg, text, "config", "-o", "json")
	if err != nil {
		t.Fatal(err)
	}
	var page struct {
		Items []struct {
			View struct {
				Rows [][]string `json:"rows"`
			} `json:"view"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(out), &page); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	got := map[string][2]string{}
	for _, section := range page.Items {
		for _, row := range section.View.Rows {
			got[row[0]] = [2]string{row[1], row[2]}
		}
	}
	for key, want := range map[string][2]string{
		"plugins.net.pasword":                {`(redacted — nothing in net is called "pasword", so nothing says it is not a credential)`, "file (nothing in net reads it)"},
		"plugins.net.timeout":                {"7", "file"},
		"plugins.net.name":                   {"probe", "file (nothing in net reads it)"},
		"plugins.net.token":                  {redactedCredential, "file (nothing reads it)"},
		"plugins.net.ping.count":             {"3", "file"},
		"plugins.net.ping.timeout":           {`(redacted — nothing in net is called "ping.timeout", so nothing says it is not a credential)`, "file (nothing in net reads it)"},
		"plugins.web.get.bearer":             {redactedCredential, "file (nothing reads it)"},
		"plugins.web.address":                {"https://***@web.internal:8443", "file"},
		"plugins.web.get.mirrors":            {"m.internal, https://***@n.internal", "file"},
		"plugins.vault@0123456789ab.address": {"(redacted — vault is not registered, so nothing says it is not a credential)", "file (no plugin named vault is registered)"},
	} {
		if got[key] != want {
			t.Errorf("%s is said as %q, want %q", key, got[key], want)
		}
	}

	for name, says := range map[string]string{
		"plugins.net.pasword":                `plugins.net.pasword is not printed: nothing in net is called "pasword", so nothing says it is not a credential`,
		"plugins.vault@0123456789ab.address": "plugins.vault@0123456789ab.address is not printed: vault is not registered, so nothing says it is not a credential",
	} {
		_, errOut, _, err := configRun(t, reg, text, "config", "get", name)
		if err == nil || codeOf(t, errOut) != "core.config.key.secret" {
			t.Errorf("%s: %v, %s", name, err, errOut)
		}
		if said := strings.Join(strings.Fields(errOut), " "); !strings.Contains(said, says) ||
			!strings.Contains(said, "`rta config edit` shows it, and `rta config check` says what is wrong with the key") {
			t.Errorf("%s is refused with:\n%s\nwant %q and where to look", name, said, says)
		}
	}
	for name, want := range map[string]string{
		"plugins.net.timeout":     "7\n",
		"plugins.web.address":     "https://***@web.internal:8443\n",
		"plugins.web.get.mirrors": "m.internal\nhttps://***@n.internal\n",
	} {
		if out, errOut, _, err := configRun(t, reg, text, "config", "get", name); err != nil || out != want {
			t.Errorf("%s is %q, %v, want %q\n%s", name, out, err, want, errOut)
		}
	}
}

// A key that one capability takes from the file and another reads as a credential under the
// same name is refused like one that nothing takes: a script is given no words for a value.
func TestAKeyThatIsACredentialElsewhereIsNoAnswer(t *testing.T) {
	word := strings.Repeat("hunter", 2)
	reg := configRegistry(t)
	run := func(context.Context, plugin.Request) (view.View, error) { return view.Text{Body: "ok"}, nil }
	if err := reg.Register(plugin.Plugin{Name: "door", Summary: "door", Capabilities: []plugin.Capability{
		{ID: "door.open", Summary: "open", Safety: plugin.Read, Run: run, Inputs: []plugin.Field{{Name: "badge", Type: plugin.Secret}}},
		{ID: "door.show", Summary: "show", Safety: plugin.Read, Run: run, Inputs: []plugin.Field{{Name: "badge", Type: plugin.String, Config: "badge", Local: true}}},
	}}); err != nil {
		t.Fatal(err)
	}
	out, errOut, _, err := configRun(t, reg, "plugins:\n  door:\n    badge: "+word+"\n", "config", "get", "plugins.door.badge")
	if err == nil || out != "" || codeOf(t, errOut) != "core.config.key.secret" || strings.Contains(errOut, word) {
		t.Errorf("answered %q, %v\n%s", out, err, errOut)
	}
}

// A receipt repeats the value it wrote and gives the command that puts the one before
// back, and either may be an address with a password in it.
func TestAReceiptOfASectionHoldsNoCredential(t *testing.T) {
	word := strings.Repeat("hunter", 2)
	reg := withService(t)
	secret := "plugins:\n  web:\n    address: https://ana:" + word + "@web.internal\n"
	for name, tc := range map[string]struct {
		text string
		args []string
		says []string
	}{
		"one written": {"", []string{"config", "set", "plugins.web.address", "https://ana:" + word + "@web.internal"},
			[]string{"set plugins.web.address to https://***@web.internal", "`rta config unset plugins.web.address`"}},
		"one that is there already": {secret, []string{"config", "set", "plugins.web.address", "https://ana:" + word + "@web.internal"},
			[]string{"is already https://***@web.internal"}},
		"one replaced": {secret, []string{"config", "set", "plugins.web.address", "w.internal"},
			[]string{"set plugins.web.address to w.internal", "the value before held a credential, so it is not printed"}},
		"one taken out": {secret, []string{"config", "unset", "plugins.web.address"},
			[]string{"removed plugins.web.address", "the value before held a credential, so it is not printed"}},
		"none": {"plugins:\n  web:\n    address: w.internal\n", []string{"config", "unset", "plugins.web.address"},
			[]string{"`rta config set plugins.web.address w.internal` puts it back"}},
	} {
		out, errOut, _, err := configRun(t, reg, tc.text, append(tc.args, "-o", "json")...)
		if err != nil {
			t.Fatalf("%s: %v\n%s", name, err, errOut)
		}
		if strings.Contains(out+errOut, word) {
			t.Errorf("%s: the receipt holds the password:\n%s", name, out)
		}
		for _, want := range tc.says {
			if !strings.Contains(out, want) {
				t.Errorf("%s: the receipt lacks %q:\n%s", name, want, out)
			}
		}
	}
}

// The same of a tile's, which takes what a call of its capability does.
func TestAReceiptOfATileHoldsNoCredential(t *testing.T) {
	word := strings.Repeat("hunter", 2)
	reg := withService(t)
	out, errOut, file, err := configRun(t, reg, "", "dashboard", "add", "web.get", "--with", "address=https://ana:"+word+"@web.internal", "-o", "json")
	if err != nil {
		t.Fatalf("%v\n%s", err, errOut)
	}
	if strings.Contains(out, word) || !strings.Contains(out, "address=https://***@web.internal") {
		t.Errorf("the tile is said as:\n%s", out)
	}
	out, errOut, _, err = configRun(t, reg, file, "dashboard", "rm", "web.get", "-o", "json")
	if err != nil {
		t.Fatalf("%v\n%s", err, errOut)
	}
	if strings.Contains(out, word) || !strings.Contains(out, "may hold a credential, so it is not printed") {
		t.Errorf("the way back is said as:\n%s", out)
	}
}

// A tile that holds no credential is said as it is written, and `rm` gives the line that puts
// it back: a package of a scope, a registry of this machine, who signs in to a repository.
func TestATileThatHoldsNoCredentialIsPutBackByItsLine(t *testing.T) {
	reg := withService(t)
	for _, address := range []string{
		"/status", "https://registry.npmjs.org/@types/node", "http://localhost:4873/@types/node", "ssh://git@git.internal/org/repo.git",
		"git@git.internal:org/repo.git", "https://api.internal/x?mail=ana@example.org", "postgres://reader@db.internal:5432/shop",
	} {
		file := "dashboard:\n  add:\n    - id: web.get\n      with: {address: \"" + address + "\"}\n"
		if out, errOut, _, err := configRun(t, reg, file, "dashboard", "list", "-o", "json"); err != nil || !strings.Contains(out, "address="+address) {
			t.Errorf("the tile of %s is said as: %v\n%s\n%s", address, err, out, errOut)
		}
		out, errOut, _, err := configRun(t, reg, file, "dashboard", "rm", "web.get", "-o", "json")
		if line := strings.ReplaceAll(out, "'", ""); err != nil || !strings.Contains(line, "`rta dashboard add web.get --with address="+address+"`") {
			t.Errorf("the tile of %s lost its way back: %v\n%s\n%s", address, err, out, errOut)
		}
	}
}

// A tile is judged by the capability it runs, and by no other of its plugin's: what one
// names nothing by says nothing of a key that another declares.
func TestATileIsJudgedByItsOwnCapability(t *testing.T) {
	reg := withService(t)
	run := func(context.Context, plugin.Request) (view.View, error) { return view.Text{Body: "ok"}, nil }
	if err := reg.Register(plugin.Plugin{Name: "door", Summary: "door", Capabilities: []plugin.Capability{
		{ID: "door.open", Summary: "open", Safety: plugin.Read, Run: run, Inputs: []plugin.Field{
			{Name: "badge", Type: plugin.Secret}, {Name: "reason", Type: plugin.String},
		}},
		{ID: "door.show", Summary: "show", Safety: plugin.Read, Run: run, Inputs: []plugin.Field{{Name: "badge", Type: plugin.String}}},
	}}); err != nil {
		t.Fatal(err)
	}
	const file = "dashboard:\n  add:\n    - id: door.show\n      with: {badge: blue, reason: typo}\n"
	out, errOut, _, err := configRun(t, reg, file, "config", "get", "dashboard.add")
	if err != nil || !strings.Contains(out, "badge: blue") || strings.Contains(out, "typo") {
		t.Errorf("the tile is said as: %v\n%s\n%s", err, out, errOut)
	}
}
