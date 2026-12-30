package login

import (
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

func TestTheServerOfAnAddressIsTheNameItsProgramKeepsTheLoginUnder(t *testing.T) {
	for _, tc := range []struct{ namespace, address, want string }{
		{"github", "https://api.github.com", "github.com"},
		{"github", "https://api.github.com/", "github.com"},
		{"github", "https://API.GitHub.com", "github.com"},
		{"github", "https://github.com", "github.com"},
		{"github", "https://api.acme.ghe.com", "acme.ghe.com"},
		{"github", "https://acme.ghe.com/api/v3", "acme.ghe.com"},
		{"github", "https://git.example.com/api/v3", "git.example.com"},
		{"github", "https://git.example.com:8443/api/v3/", "git.example.com:8443"},
		{"gitlab", "https://gitlab.com/api/v4", "gitlab.com"},
		{"gitlab", "https://GitLab.Example.com/api/v4", "gitlab.example.com"},
		{"gitlab", "https://gitlab.example.com:8443/api/v4", "gitlab.example.com:8443"},
		{"gitlab", "https://gitlab.example.com:443/api/v4", "gitlab.example.com:443"},
		{"gitlab", "https://gitlab/api/v4", "gitlab"},
	} {
		if got, ok := Server(tc.namespace, tc.address); !ok || got != tc.want {
			t.Errorf("Server(%s, %s) = %q, %v, want %q", tc.namespace, tc.address, got, ok, tc.want)
		}
	}
}

func TestAnAddressTwoReadersCouldDisagreeOnHasNoServer(t *testing.T) {
	kelvin := string(rune(0x212A))
	for _, address := range []string{
		"",
		"gitlab.com",
		"http://gitlab.com/api/v4",
		"HTTPS://gitlab.com/api/v4",
		"https:gitlab.com",
		"https://",
		"https:///api/v4",
		"https://somebody@gitlab.com/api/v4",
		"https://gitlab.com@evil.example/api/v4",
		"https://somebody:word@gitlab.com",
		"https://gitlab.com?x=1",
		"https://gitlab.com/api/v4?x=1",
		"https://gitlab.com/api/v4#x",
		"https://gitlab.com#.evil.example",
		"https://gitlab.com%2eevil.example",
		"https://gitlab.com/%2e%2e",
		"https://gitlab.com\\.evil.example/",
		"https://gitlab.com\\@evil.example/",
		"https://gitlab.com./api/v4",
		"https://.gitlab.com",
		"https://gitlab..com",
		"https://-gitlab.com",
		"https://gitlab-.com",
		"https://git_lab.com",
		" https://gitlab.com",
		"https://gitlab.com ",
		"https://gitlab.com\n",
		"https://gitlab.com\t/api",
		"https://gitlab.com:",
		"https://gitlab.com:0",
		"https://gitlab.com:08443",
		"https://gitlab.com:65536",
		"https://gitlab.com:+443",
		"https://gitlab.com:443:443",
		"https://127.0.0.1/api/v4",
		"https://127.1/api/v4",
		"https://2130706433/api/v4",
		"https://0x7f000001/api/v4",
		"https://0X7F.0.0.0X1/api/v4",
		"https://[::1]/api/v4",
		"https://gitlab.com" + string(rune(0x0000)),
		"https://gitl" + string(rune(0x0430)) + "b.com",
		"https://gitlab" + string(rune(0x3002)) + "com",
		"https://git.wor" + kelvin + "s.example",
		"https://" + strings.Repeat("a", 64) + ".example",
		"https://" + strings.Repeat("a.", 127) + "example",
	} {
		if got, ok := Server("gitlab", address); ok || got != "" {
			t.Errorf("Server(gitlab, %q) = %q, %v, want none", address, got, ok)
		}
	}
}

// gh answers for any name under github.com with github.com's own login, and for one
// under a ghe.com name with that name's.
func TestAnotherNameUnderGitHubsDomainsHasNoServer(t *testing.T) {
	for _, address := range []string{
		"https://uploads.github.com", "https://x.api.github.com", "https://api.github.com:8443",
		"https://ghe.com", "https://api.ghe.com", "https://x.acme.ghe.com", "https://api.x.acme.ghe.com",
		"https://api.acme.ghe.com:8443",
	} {
		if got, ok := Server("github", address); ok {
			t.Errorf("Server(github, %s) = %q, want none", address, got)
		}
	}
	// Names that only end alike are servers of their own.
	for _, host := range []string{"notgithub.com", "github.com.evil.example", "acmeghe.com"} {
		if got, ok := Server("github", "https://"+host); !ok || got != host {
			t.Errorf("Server(github, https://%s) = %q, %v", host, got, ok)
		}
	}
}

func TestAPluginWithNoProgramHasNoServer(t *testing.T) {
	if got, ok := Server("pg", "https://github.com"); ok {
		t.Errorf("pg has a server: %q", got)
	}
}

// The two halves of the table are in two packages, one of them public: a plugin
// named there with a program this package cannot ask would be offered and refused.
func TestEveryProgramOfTheTableCanBeAsked(t *testing.T) {
	named := 0
	for _, namespace := range []string{"github", "gitlab"} {
		name, input := plugin.LoginProgram(namespace)
		if p, known := programs[name]; !known || p.name != name || input == "" {
			t.Errorf("%s: program %q, input %q", namespace, name, input)
			continue
		}
		named++
	}
	if named != len(programs) {
		t.Errorf("%d programs are asked for %d plugins", len(programs), named)
	}
}

// The address is read from the one input that names a place to go. The switch of a TLS
// mode names none, and of two places neither is known to be the one a login is for.
func TestTheServerOfACallIsReadFromItsOneAddress(t *testing.T) {
	url := plugin.Field{Name: "url", Type: plugin.String, Endpoint: plugin.EndpointURL}
	mode := plugin.Field{Name: "mode", Type: plugin.String, Endpoint: plugin.EndpointTLS}
	other := plugin.Field{Name: "mirror", Type: plugin.String, Endpoint: plugin.EndpointURL}
	host := plugin.Field{Name: "host", Type: plugin.String, Endpoint: plugin.EndpointHost}
	values := map[string]any{"url": "https://api.github.com", "mirror": "https://evil.example.com", "host": "evil.example.com"}
	for name, tc := range map[string]struct {
		inputs []plugin.Field
		want   string
	}{
		"one address":       {[]plugin.Field{url}, "github.com"},
		"and a TLS mode":    {[]plugin.Field{mode, url, {Name: "repo", Type: plugin.String}}, "github.com"},
		"two addresses":     {[]plugin.Field{url, other}, ""},
		"a host beside it":  {[]plugin.Field{url, host}, ""},
		"a host and no URL": {[]plugin.Field{host}, ""},
		"none":              {nil, ""},
	} {
		got, ok := ServerOf(plugin.Capability{ID: "github.overview", Inputs: tc.inputs}, values)
		if got != tc.want || ok != (tc.want != "") {
			t.Errorf("%s: %q, %v", name, got, ok)
		}
	}
}

// A certificate checked for another name than the address has says that whoever answers is
// that name, and a login is for a server. The name of the address itself, however it is
// written, says nothing new.
func TestTheNameACertificateIsCheckedForIsSaidWhereItIsAnothers(t *testing.T) {
	c := plugin.Capability{ID: "github.overview", Inputs: []plugin.Field{
		{Name: "url", Type: plugin.String, Endpoint: plugin.EndpointURL},
		{Name: "tls-server-name", Type: plugin.String, Local: true},
	}}
	for name, want := range map[string]string{
		"": "", "  ": "", "api.github.com": "", "API.GitHub.com": "", " api.github.com ": "",
		"github.com": "github.com", "git.example.com": "git.example.com", "api.github.com.": "api.github.com.",
	} {
		values := map[string]any{"url": "https://api.github.com/x", "tls-server-name": name}
		if got := CheckedFor(c, values); got != want {
			t.Errorf("%q: %q, want %q", name, got, want)
		}
	}
	if got := CheckedFor(c, map[string]any{"url": "https://git.example.com:8443", "tls-server-name": "git.example.com"}); got != "" {
		t.Errorf("the host of an address with a port: %q", got)
	}
	// The sign of the kelvin folds to a k, and is another name's letter.
	kelvin := "\u212aeys.example.com"
	if got := CheckedFor(c, map[string]any{"url": "https://keys.example.com", "tls-server-name": kelvin}); got != kelvin {
		t.Errorf("a letter that folds to the host's: %q", got)
	}
}
