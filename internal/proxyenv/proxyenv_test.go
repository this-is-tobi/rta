package proxyenv

import (
	"errors"
	"net/url"
	"strings"
	"testing"

	"golang.org/x/net/http/httpproxy"
)

// The value goes through the reader net/http has a copy of, and not net/http's own,
// which reads the environment once for the whole process.
func read(t *testing.T, value, target string) (*url.URL, error) {
	t.Helper()
	at, err := url.Parse(target)
	if err != nil {
		t.Fatal(err)
	}
	proxy, err := (&httpproxy.Config{HTTPProxy: value, HTTPSProxy: value}).ProxyFunc()(at)
	return Checked(at, proxy, err)
}

func TestAProxyWhosePasswordCutsItsAddressShortIsNotCalled(t *testing.T) {
	for name, value := range map[string]string{
		"a slash":               "http://user:80/ter2@proxy.corp:3128",
		"a hash":                "http://user:80#ter2@proxy.corp:3128",
		"a question mark":       "http://user:80?ter2@proxy.corp:3128",
		"letters, then a slash": "http://user:hun/ter2@proxy.corp:3128",
		"no scheme":             "user:80/ter2@proxy.corp:3128",
		"a slash missing":       "http:/proxy.corp:3128",
	} {
		for target, variable := range map[string]string{"https://a.example": "HTTPS_PROXY", "http://a.example": "HTTP_PROXY"} {
			proxy, err := read(t, value, target)
			var unread *Unread
			if !errors.As(err, &unread) || proxy != nil || unread.Variable != variable {
				t.Errorf("%s, %s: %v, %v, want one that does not read", name, target, proxy, err)
				continue
			}
			for _, part := range []string{"user", "hun", "80", "ter2", "corp"} {
				if strings.Contains(err.Error(), part) {
					t.Errorf("%s: %q holds %q, a part of the value", name, err, part)
				}
			}
		}
	}
}

// The variable to correct is the one somebody set, and Go reads two of each name.
func TestTheVariableNamedIsTheOneThatIsSet(t *testing.T) {
	const value = "http://proxy.corp:3128"
	for _, tc := range []struct{ target, upper, lower, want string }{
		{"https://a.example", value, "", "HTTPS_PROXY"},
		{"https://a.example", "", value, "https_proxy"},
		{"https://a.example", value, value, "HTTPS_PROXY"},
		{"https://a.example", "", "", "HTTPS_PROXY"},
		{"http://a.example", value, "", "HTTP_PROXY"},
		{"http://a.example", "", value, "http_proxy"},
	} {
		at, err := url.Parse(tc.target)
		if err != nil {
			t.Fatal(err)
		}
		for _, scheme := range []string{"http", "https"} {
			t.Setenv(strings.ToUpper(scheme)+"_PROXY", "")
			t.Setenv(scheme+"_proxy", "")
		}
		t.Setenv(strings.ToUpper(at.Scheme)+"_PROXY", tc.upper)
		t.Setenv(at.Scheme+"_proxy", tc.lower)
		if got := Variable(at); got != tc.want {
			t.Errorf("%+v names %s", tc, got)
		}
	}
}

// What a clone over SSH dials with reads one name of the variable after the other, and
// passes over what is not the address of a SOCKS proxy.
func TestSocksIsTheProxyThatACloneOverSSHGoesThrough(t *testing.T) {
	const socks = "socks5://proxy.corp:1080"
	for name, tc := range map[string]struct{ upper, lower, variable, host string }{
		"in capitals":           {socks, "socks5://other.corp:1080", "ALL_PROXY", "proxy.corp:1080"},
		"in small letters":      {"", "socks5h://proxy.corp", "all_proxy", "proxy.corp"},
		"one that speaks HTTP":  {"http://proxy.corp:3128", "", "ALL_PROXY", ""},
		"a host with no scheme": {"proxy.corp:1080", socks, "ALL_PROXY", ""},
		"what does not parse":   {"socks5://user:50%@proxy.corp", "", "ALL_PROXY", ""},
		"none":                  {"", "", "", ""},
	} {
		t.Setenv("ALL_PROXY", tc.upper)
		t.Setenv("all_proxy", tc.lower)
		variable, proxy := Socks()
		host := ""
		if proxy != nil {
			host = proxy.Host
		}
		if variable != tc.variable || host != tc.host {
			t.Errorf("%s: %q names %q, want %q and %q", name, variable, host, tc.variable, tc.host)
		}
	}
}

// The hint of a call that was not made is about the variable, however far down that is.
func TestTheHintOfACallThatWasNotMadeIsHowAProxyIsWritten(t *testing.T) {
	unread := &url.Error{Op: "Get", URL: "https://a.example", Err: &Unread{Variable: "HTTPS_PROXY"}}
	if got := Hint(unread, "check the network"); got != Form {
		t.Errorf("a call that was not made: %q", got)
	}
	if got := Hint(errors.New("no answer"), "check the network"); got != "check the network" {
		t.Errorf("one that was: %q", got)
	}
}

func TestAProxyThatReadsIsTheOneAsked(t *testing.T) {
	for value, want := range map[string]string{
		"http://proxy.corp:3128":                 "proxy.corp:3128",
		"http://proxy.corp:3128/":                "proxy.corp:3128",
		"http://proxy.corp:":                     "proxy.corp:",
		"http://proxy.corp:/":                    "proxy.corp:",
		"proxy.corp:3128":                        "proxy.corp:3128",
		"proxy":                                  "proxy",
		"http://user:hun%2Fter2@proxy.corp:3128": "proxy.corp:3128",
		"socks5h://127.0.0.1:1080":               "127.0.0.1:1080",
		"http://[::1]:3128":                      "[::1]:3128",
	} {
		if proxy, err := read(t, value, "https://a.example"); err != nil || proxy == nil || proxy.Host != want {
			t.Errorf("%s: %v, %v, want %s", value, proxy, err, want)
		}
	}
	if proxy, err := read(t, "", "https://a.example"); proxy != nil || err != nil {
		t.Errorf("no proxy named: %v, %v", proxy, err)
	}
}
