package proxyenv

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"reflect"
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
	const none, unread = "no proxy", "one that names no host"
	for name, tc := range map[string]struct{ upper, lower, variable, host string }{
		"in capitals":                     {socks, "socks5://other.corp:1080", "ALL_PROXY", "proxy.corp:1080"},
		"in small letters":                {"", "socks5h://proxy.corp", "all_proxy", "proxy.corp"},
		"one that speaks HTTP":            {"http://proxy.corp:3128", "", "ALL_PROXY", none},
		"a host with no scheme":           {"proxy.corp:1080", socks, "ALL_PROXY", none},
		"what does not parse":             {"socks5://user:50%@proxy.corp", "", "ALL_PROXY", unread},
		"nor does this one":               {"", " SOCKS5H://user:50%@proxy.corp", "all_proxy", unread},
		"one that speaks HTTP, unparsed":  {"http://user:50%@proxy.corp", "", "ALL_PROXY", none},
		"a host with no scheme, unparsed": {"user:50%@proxy.corp:1080", "", "ALL_PROXY", none},
		"none":                            {"", "", "", none},
	} {
		t.Setenv("ALL_PROXY", tc.upper)
		t.Setenv("all_proxy", tc.lower)
		variable, proxy := Socks()
		host := none
		if proxy != nil {
			host = proxy.Host
			if !NamesAHost(proxy) {
				host = unread
			}
		}
		if variable != tc.variable || host != tc.host {
			t.Errorf("%s: %q names %q, want %q and %q", name, variable, host, tc.variable, tc.host)
		}
	}
}

// Go passes over an address that does not parse, and the call went out without the proxy
// somebody asked for, with nothing said.
func TestAProxyThatGoDropsIsNotOneThatIsNotSet(t *testing.T) {
	const dropped = "http://user:50%@proxy.corp:3128"
	type env map[string]string
	for name, tc := range map[string]struct {
		env          env
		target, want string
	}{
		"a % in the password":           {env{"HTTPS_PROXY": dropped}, "https://a.example/x", "HTTPS_PROXY"},
		"in small letters":              {env{"http_proxy": dropped}, "http://a.example", "http_proxy"},
		"a line break after it":         {env{"HTTPS_PROXY": "http://proxy.corp:3128\n"}, "https://a.example", "HTTPS_PROXY"},
		"a SOCKS one":                   {env{"HTTPS_PROXY": "socks5://user:50%@proxy.corp:1080"}, "https://a.example", "HTTPS_PROXY"},
		"an exception for another host": {env{"HTTPS_PROXY": dropped, "NO_PROXY": "b.example"}, "https://a.example", "HTTPS_PROXY"},
		"an exception for this one":     {env{"HTTPS_PROXY": dropped, "NO_PROXY": "b.example,.example"}, "https://a.example", ""},
		"one in small letters":          {env{"HTTPS_PROXY": dropped, "no_proxy": "*"}, "https://a.example", ""},
		"this machine":                  {env{"HTTPS_PROXY": dropped, "HTTP_PROXY": dropped}, "http://127.0.0.1:8200", ""},
		"the other scheme's":            {env{"HTTP_PROXY": dropped}, "https://a.example", ""},
		"one that reads, excepted":      {env{"HTTPS_PROXY": "http://proxy.corp:3128", "NO_PROXY": "a.example"}, "https://a.example", ""},
		"none":                          {env{}, "https://a.example", ""},
	} {
		t.Run(name, func(t *testing.T) {
			for _, variable := range []string{"HTTPS_PROXY", "HTTP_PROXY", "NO_PROXY"} {
				t.Setenv(variable, tc.env[variable])
				t.Setenv(strings.ToLower(variable), tc.env[strings.ToLower(variable)])
			}
			at, err := url.Parse(tc.target)
			if err != nil {
				t.Fatal(err)
			}
			// As net/http answers, which has a copy of this reader. No case here sets
			// both names of a variable, which the two read in another order.
			proxy, err := httpproxy.FromEnvironment().ProxyFunc()(at)
			if proxy != nil || err != nil {
				t.Fatalf("Go does not drop it: %v, %v", proxy, err)
			}
			proxy, err = Checked(at, proxy, err)
			var unread *Unread
			switch {
			case tc.want == "" && (proxy != nil || err != nil):
				t.Errorf("%v, %v, want a call that goes directly", proxy, err)
			case tc.want != "" && (proxy != nil || !errors.As(err, &unread) || unread.Variable != tc.want):
				t.Errorf("%v, %v, want a refusal over %s", proxy, err, tc.want)
			}
			if got := ahead(at); got != tc.want {
				t.Errorf("a program that rta starts is stopped over %q, want %q", got, tc.want)
			}
		})
	}
}

func ahead(target *url.URL) string {
	if unread := Ahead(target); unread != nil {
		return unread.Variable
	}
	return ""
}

// A program that rta starts takes what is left of an address for the proxy as Go does, and
// where its call goes is worth finding out only once a variable does not read.
func TestAProxyThatAnotherProgramWouldMisreadIsSaidAhead(t *testing.T) {
	const misread, reads = "http://user:80/ter2@proxy.corp:3128", "http://user:pw@proxy.corp:3128"
	for name, tc := range map[string]struct {
		variable, value, exceptions string
		any                         bool
		want                        string
	}{
		"one that names no host":      {"HTTPS_PROXY", misread, "", true, "HTTPS_PROXY"},
		"in small letters":            {"https_proxy", misread, "", true, "https_proxy"},
		"for a call that goes direct": {"HTTPS_PROXY", misread, "a.example", true, ""},
		"for the other scheme":        {"HTTP_PROXY", misread, "", true, ""},
		"one that reads":              {"HTTPS_PROXY", reads, "", false, ""},
		"one git reads":               {"ALL_PROXY", misread, "", false, ""},
		"none":                        {"HTTPS_PROXY", "", "", false, ""},
	} {
		for _, variable := range []string{"HTTPS_PROXY", "HTTP_PROXY", "ALL_PROXY", "NO_PROXY"} {
			t.Setenv(variable, "")
			t.Setenv(strings.ToLower(variable), "")
		}
		t.Setenv("NO_PROXY", tc.exceptions)
		t.Setenv(tc.variable, tc.value)
		if got := AnyUnread(); got != tc.any {
			t.Errorf("%s: one that does not read: %t", name, got)
		}
		if got := ahead(&url.URL{Scheme: "https", Host: "a.example:6443"}); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

// A library reads the variable with Go's reader, and a program that is started reads it by
// itself. Neither takes what does not read for a proxy, or goes without one, or is left any
// of the value. A proxy that reads is theirs as it was.
func TestAProxyThatDoesNotReadIsRefusedToWhoeverReadsIt(t *testing.T) {
	const dropped, misread, reads = "http://user:50%@proxy.corp:3128", "http://user:80/ter2@proxy.corp:3128", "http://user:pw@proxy.corp:3128"
	type env map[string]string
	for name, tc := range map[string]struct {
		env                   env
		target, proxy, unread string
	}{
		"one that does not parse":   {env{"HTTPS_PROXY": dropped}, "https://a.example", "https-proxy-does-not-read.invalid:0", "HTTPS_PROXY"},
		"one that names no host":    {env{"HTTPS_PROXY": misread}, "https://a.example", "https-proxy-does-not-read.invalid:0", "HTTPS_PROXY"},
		"in small letters":          {env{"http_proxy": dropped}, "http://a.example", "http-proxy-does-not-read.invalid:0", "http_proxy"},
		"a call that goes directly": {env{"HTTPS_PROXY": dropped, "NO_PROXY": "a.example"}, "https://a.example", "", ""},
		"one that reads":            {env{"HTTPS_PROXY": reads}, "https://a.example", "proxy.corp:3128", ""},
		// The reader below takes the small letters first, and net/http the capitals.
		"beside one that reads": {env{"HTTPS_PROXY": reads, "https_proxy": dropped}, "https://a.example", "https-proxy-does-not-read.invalid:0", ""},
		"none":                  {env{}, "https://a.example", "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			variables := []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "NO_PROXY", "no_proxy"}
			for _, variable := range variables {
				t.Setenv(variable, tc.env[variable])
			}
			Refuse()
			for _, variable := range variables {
				got, was := os.Getenv(variable), tc.env[variable]
				if replaced := strings.Contains(got, ".invalid"); !replaced && got != was {
					t.Errorf("%s held %q and holds %q", variable, was, got)
				} else if replaced && strings.Contains(got, "user") {
					t.Errorf("%s holds %q, with a part of what it held", variable, got)
				}
			}
			at, err := url.Parse(tc.target)
			if err != nil {
				t.Fatal(err)
			}
			proxy, err := httpproxy.FromEnvironment().ProxyFunc()(at)
			if err != nil {
				t.Fatal(err)
			}
			through := ""
			if proxy != nil {
				through = proxy.Host
			}
			if through != tc.proxy {
				t.Errorf("Go goes through %q, want %q", through, tc.proxy)
			}
			if got := ahead(at); got != tc.unread {
				t.Errorf("a program that says why is stopped over %q, want %q", got, tc.unread)
			}
			var unread *Unread
			var asked *url.URL
			if proxied(at) {
				asked = Read(os.Getenv(Variable(at)))
			}
			// And one whose reader had dropped the value before anything was in its place.
			for reader, proxy := range map[string]*url.URL{"a client that says why": asked, "one that read before": nil} {
				if _, err := Checked(at, proxy, nil); errors.As(err, &unread) != (tc.unread != "") {
					t.Errorf("%s: %v", reader, err)
				}
			}
		})
	}
}

// Read is Go's reader written out, and worth nothing where Go makes something else of a value.
func FuzzAValueIsReadAsGoReadsIt(f *testing.F) {
	for _, value := range []string{
		"", "proxy", "proxy.corp:3128", "http://proxy.corp:3128", "http://proxy.corp:", "https://[::1]:3128/", "socks4://proxy.corp:1080",
		"http://user:50%@proxy.corp:3128", "http://user:80/ter2@proxy.corp:3128", "user:80#ter2@proxy.corp:3128", "http:/proxy.corp:3128",
		"http://", "//proxy.corp", "proxy.corp/path", "mailto:somebody", " http://proxy.corp", "http://proxy.corp\n", "a%zz", "://",
	} {
		f.Add(value)
	}
	f.Fuzz(func(t *testing.T, value string) {
		goes, _ := (&httpproxy.Config{HTTPSProxy: value}).ProxyFunc()(&url.URL{Scheme: "https", Host: "a.example"})
		if got := Read(value); !reflect.DeepEqual(got, goes) {
			t.Errorf("%q is read as %#v, and by Go as %#v", value, got, goes)
		}
	})
}

// A program's own client, or a library's, goes out on the transport they all share, and one
// that put a proxy of its own there has its reasons.
func TestTheSharedClientReadsTheVariableAsRtaDoes(t *testing.T) {
	type choice = func(*http.Request) (*url.URL, error)
	shared := http.DefaultTransport.(*http.Transport)
	before := shared.Proxy
	t.Cleanup(func() { shared.Proxy = before })
	own := http.ProxyURL(&url.URL{Scheme: "http", Host: "proxy.corp:3128"})
	for name, tc := range map[string]struct{ set, want choice }{
		"nothing of its own": {http.ProxyFromEnvironment, Proxy},
		"a proxy of its own": {own, own},
		"no proxy at all":    {nil, nil},
	} {
		shared.Proxy = tc.set
		Default()
		if reflect.ValueOf(shared.Proxy).Pointer() != reflect.ValueOf(tc.want).Pointer() {
			t.Errorf("%s: the shared transport has another", name)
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

// asksGo names the variable that makes the test binary the process below.
const asksGo = "RTA_TEST_ASKS_GO"

// The process that the next test runs again and again, since net/http reads the
// environment once for the whole of one. It says what net/http makes of a call to each
// address, and what is made of the same call here: which variable names its proxy, and,
// once that one does not parse, whether the call is refused.
func TestProcessThatAsksGo(t *testing.T) {
	if os.Getenv(asksGo) == "" {
		return
	}
	for _, target := range []string{"https://a.example/x", "https://b.example/x", "http://a.example/x", "http://b.example/x"} {
		at, err := url.Parse(target)
		if err != nil {
			t.Fatal(err)
		}
		proxy, err := http.ProxyFromEnvironment(&http.Request{URL: at})
		if err != nil {
			t.Fatal(err)
		}
		goes := "directly"
		if proxy != nil {
			goes = proxy.String()
		}
		fmt.Println("asked", target, goes, os.Getenv(Variable(at)))
	}
	for _, variable := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy"} {
		if os.Getenv(variable) != "" {
			_ = os.Setenv(variable, "http://user:50%@proxy.corp:3128")
		}
	}
	for _, host := range []string{"a.example", "b.example"} {
		for _, scheme := range []string{"https", "http"} {
			_, err := Checked(&url.URL{Scheme: scheme, Host: host}, nil, nil)
			fmt.Println("dropped", scheme+"://"+host+"/x", err != nil)
		}
	}
}

// Both names of a variable can be set, to two values, and net/http takes the capitals. It is
// asked, and not a copy of what it reads with: whatever order the Go this is built with
// takes them in, a call goes through the proxy or directly here as it does there.
func TestTheEnvironmentIsReadInTheOrderThatGoReadsIt(t *testing.T) {
	const capitals, small = "http://capitals.corp:3128", "http://small.corp:3128"
	for name, env := range map[string][]string{
		"another host in each":     {"HTTPS_PROXY=" + capitals, "HTTP_PROXY=" + capitals, "NO_PROXY=a.example", "no_proxy=b.example"},
		"the same, the other way":  {"HTTPS_PROXY=" + capitals, "HTTP_PROXY=" + capitals, "NO_PROXY=b.example", "no_proxy=a.example"},
		"every host, in small":     {"HTTPS_PROXY=" + capitals, "HTTP_PROXY=" + capitals, "NO_PROXY=b.example", "no_proxy=*"},
		"one, in small":            {"HTTPS_PROXY=" + capitals, "HTTP_PROXY=" + capitals, "no_proxy=b.example"},
		"another proxy in each":    {"HTTPS_PROXY=" + capitals, "https_proxy=" + small, "HTTP_PROXY=" + small, "http_proxy=" + capitals},
		"a proxy in small letters": {"https_proxy=" + small, "http_proxy=" + small, "NO_PROXY=", "no_proxy=a.example"},
	} {
		t.Run(name, func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run=^TestProcessThatAsksGo$") //nolint:gosec // this test binary
			for _, set := range os.Environ() {
				if variable, _, _ := strings.Cut(set, "="); !strings.HasSuffix(strings.ToLower(variable), "_proxy") && variable != "REQUEST_METHOD" {
					cmd.Env = append(cmd.Env, set)
				}
			}
			cmd.Env = append(append(cmd.Env, asksGo+"=1"), env...)
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("%v: %s", err, out)
			}
			goes, refused := map[string]string{}, map[string]string{}
			for line := range strings.Lines(string(out)) {
				said := strings.Fields(line)
				switch {
				case len(said) == 4 && said[0] == "asked":
					goes[said[1]] = said[2]
					if said[2] != "directly" && said[2] != said[3] {
						t.Errorf("Go calls %s through %s, and the variable named holds %s", said[1], said[2], said[3])
					}
				case len(said) == 3 && said[0] == "dropped":
					refused[said[1]] = said[2]
				}
			}
			if len(goes) != 4 || len(refused) != 4 {
				t.Fatalf("the process said:\n%s", out)
			}
			for target, way := range goes {
				if want := fmt.Sprint(way != "directly"); refused[target] != want {
					t.Errorf("Go calls %s %s, and with a proxy that does not parse the refusal is %s", target, way, refused[target])
				}
			}
		})
	}
}
