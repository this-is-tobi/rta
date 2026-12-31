// Package proxyenv reads the proxy the environment names for a call that leaves this
// machine, for what makes one and for `rta doctor`, which says whether it reads.
//
// **What Go makes of an address it cannot read is an address.** It tries again with
// http:// in front, or takes for the path whatever follows the first /, ? or #, and
// a password with one of those in it leaves the name somebody signs in with as the
// host and the start of the password as the port. The call then failed on a host
// nobody wrote, and the refusal named the proxy by both.
//
// **What does not parse either way, it takes for a variable that is not set**, a
// password with a bare % in it for one. The call then went to its host directly, on a
// machine whose owner had said to go through a proxy, and nothing said that it had.
package proxyenv

import (
	"cmp"
	"errors"
	"net/http"
	"net/url"
	"os"
	"reflect"
	"slices"
	"strings"

	"golang.org/x/net/http/httpproxy"
)

// Form is how the address of a proxy is written, for the hint of whoever says that
// one is not.
const Form = "it is host:port, or a URL such as http://proxy.example.com:3128 " + Escaped

// SocksForm is Form for the one that Socks reads, which takes nothing but a URL.
const SocksForm = "it is a URL such as socks5://proxy.example.com:1080 " + Escaped

// Escaped is how a password goes in a URL, a proxy's as any other's.
const Escaped = "with a %, #, / or ? of its password written as %25, %23, %2F or %3F"

// Unread is a call that was not made because the proxy it goes through is not
// written as one. It holds the variable and none of the value, any part of which can
// be the password.
type Unread struct{ Variable string }

func (e *Unread) Error() string { return e.Variable + " does not read as the address of a proxy" }

// Hint is what to do about err, a call that did not get through: otherwise, unless it
// was not made (Unread). The network and the host it was for are not to be looked at
// then, which is what the hint of such a call is about.
func Hint(err error, otherwise string) string {
	var unread *Unread
	if errors.As(err, &unread) {
		return Form
	}
	return otherwise
}

// Proxy is http.ProxyFromEnvironment, but for a proxy whose host was not written as
// one (NamesAHost) or whose variable that function drops, each of which is an *Unread
// before anything is dialled.
func Proxy(r *http.Request) (*url.URL, error) {
	proxy, err := http.ProxyFromEnvironment(r)
	return Checked(r.URL, proxy, err)
}

// Default makes Proxy what a client reads that names no transport of its own, which is
// most of what a program made of libraries calls with. Asked for before any of them has
// made a call, since the transport is one that all of them share. A program that has
// put a proxy of its own there, or none, keeps it.
func Default() {
	t, ok := http.DefaultTransport.(*http.Transport)
	if ok && reflect.ValueOf(t.Proxy).Pointer() == reflect.ValueOf(http.ProxyFromEnvironment).Pointer() {
		t.Proxy = Proxy
	}
}

// Refuse has a call fail that was to go through a proxy that is not written as one, whoever
// makes it: any client in this process, and any program it starts.
//
// It is for the process of a plugin. A library in it has a client of its own, which reads the
// variable with Go's reader and so calls a host nobody wrote, or the right one with no proxy.
// From here on it reads an address in the variable's place that says in an error what is wrong,
// that nobody answers at, and that Checked refuses as it does the value. The value is gone from
// the process, with whatever of a password was in it. A client that had read it by then goes by
// what it read, which net/http does for all that ask it.
//
// **In the environment, and not in the client that a program's libraries share** (Default).
// Naming that one links it, with TLS and all that reads a certificate, and a plugin that calls
// nobody was a fifth larger for it.
func Refuse() {
	// Both names of each: which one is read first is another matter in every reader (exceptions).
	for _, variable := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy"} {
		if unread(variable) {
			_ = os.Setenv(variable, "http://"+strings.ReplaceAll(strings.ToLower(variable), "_", "-")+refused)
		}
	}
}

// refused is the end of the address that Refuse leaves. No name under .invalid is anybody's, and
// nothing listens on port 0, should a resolver have an address for every name it is asked. The @
// is what NamesAHost knows the address by.
const refused = "-does-not-read.invalid:0/@"

// Checked is what Proxy answers for a call to target, of the proxy and the error the
// environment was read as.
//
// No proxy for a call that goes through one (Ahead) is a variable that was dropped. Refuse may
// have put an address there since, so what the variable holds is not looked at for that alone:
// net/http reads the environment once, which a library can have had it do before.
func Checked(target, proxy *url.URL, err error) (*url.URL, error) {
	if err != nil {
		return proxy, err
	}
	if proxy == nil && Ahead(target) != nil || proxy != nil && !NamesAHost(proxy) {
		return nil, &Unread{Variable: Variable(target)}
	}
	return proxy, nil
}

// proxied reports whether a call to target goes through the proxy of its scheme, once one
// is named. Asked with an address that reads, so that a host the exceptions name, and this
// machine, are still called directly where the variable holds one that does not.
func proxied(target *url.URL) bool {
	named := httpproxy.Config{HTTPProxy: standIn, HTTPSProxy: standIn, NoProxy: exceptions()}
	proxy, err := named.ProxyFunc()(target)
	return proxy != nil || err != nil
}

// Ahead is what a call to target would be refused with here, nil for one that would be
// made: for the call of a program that rta starts, which reads the same variables with
// Go's own reader and says nothing of the one it drops, or takes for another. They are
// read as they are now, which is what that program is handed, and not as net/http read
// them once for this process.
func Ahead(target *url.URL) *Unread {
	variable := Variable(target)
	if !unread(variable) || !proxied(target) {
		return nil
	}
	return &Unread{Variable: variable}
}

// AnyUnread reports whether a variable that names the proxy of some call does not read,
// for whoever would first have to find out where a call goes to ask Ahead of it.
func AnyUnread() bool {
	return slices.ContainsFunc([]string{"https", "http"}, func(scheme string) bool {
		return unread(Variable(&url.URL{Scheme: scheme}))
	})
}

func unread(variable string) bool {
	value := os.Getenv(variable)
	if value == "" {
		return false
	}
	proxy := Read(value)
	return proxy == nil || !NamesAHost(proxy)
}

// exceptions is the hosts that net/http calls directly, whatever proxy is named.
//
// **Read here, and not by httpproxy.FromEnvironment.** net/http has a copy of that package
// inside it, as old as the Go it came with, and the one a program is built with is another:
// that one takes no_proxy before NO_PROXY now, and net/http takes the capitals first. With
// both set, to two values, the call to a host that net/http sends through the proxy went
// out directly, and one it calls directly was refused.
func exceptions() string {
	return cmp.Or(os.Getenv("NO_PROXY"), os.Getenv("no_proxy"))
}

// standIn is a proxy that reads, in the place of the one that does not. No name under
// .invalid is anybody's, and nothing calls it.
const standIn = "proxy.invalid"

// Read is the proxy Go takes value for, nil for one it drops.
//
// As the package reads it that net/http has a copy of, which a test asks for the same values:
// that one keeps its reader to itself, and what it does show brings the tables of international
// host names into every plugin (Refuse).
func Read(value string) *url.URL {
	if value == "" {
		return nil
	}
	proxy, err := url.Parse(value)
	if err != nil || proxy.Scheme == "" || proxy.Host == "" {
		if again, err := url.Parse("http://" + value); err == nil {
			return again
		}
	}
	if err != nil {
		return nil
	}
	return proxy
}

// Variable is the one that names the proxy a call to target goes through: the one in
// capitals, which is read first, unless only the other is set.
func Variable(target *url.URL) string {
	variable := "HTTP_PROXY"
	if target.Scheme == "https" {
		variable = "HTTPS_PROXY"
	}
	if lower := strings.ToLower(variable); os.Getenv(variable) == "" && os.Getenv(lower) != "" {
		return lower
	}
	return variable
}

// Socks is the proxy a clone over SSH goes through and the variable that names it, nil
// where there is none. It is read by what go-git dials with, golang.org/x/net/proxy, and
// by nothing that speaks HTTP: a SOCKS address in ALL_PROXY, where anything else in it is
// passed over.
//
// So is a SOCKS address that does not parse, and the clone went without the proxy. That
// one is a proxy with no host here, which NamesAHost says is not written as one.
func Socks() (variable string, proxy *url.URL) {
	for _, variable := range []string{"ALL_PROXY", "all_proxy"} {
		value := os.Getenv(variable)
		if value == "" {
			continue
		}
		proxy, err := url.Parse(value)
		if err != nil {
			scheme, _, _ := strings.Cut(strings.TrimSpace(value), "://")
			proxy = &url.URL{Scheme: strings.ToLower(scheme)}
		}
		if proxy.Scheme != "socks5" && proxy.Scheme != "socks5h" {
			return variable, nil
		}
		return variable, proxy
	}
	return "", nil
}

// NamesAHost reports whether the host of proxy is one that was written as such. Go
// tries what it cannot read again with http:// in front of it, and then the scheme
// that was there is the host, or the name somebody signs in with is, and what is
// left of the address is in the path. A colon with no port after it is one of those
// only where something follows: http://proxy.example.com: is the port of its scheme.
func NamesAHost(proxy *url.URL) bool {
	rest := strings.TrimPrefix(proxy.Path, "/") + proxy.RawQuery + proxy.Fragment
	if strings.HasSuffix(proxy.Host, ":") && rest != "" {
		return false
	}
	return proxy.Hostname() != "" && !strings.Contains(rest, "@")
}
