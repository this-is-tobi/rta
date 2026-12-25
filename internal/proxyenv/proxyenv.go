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

// Checked is what Proxy answers for a call to target, of the proxy and the error the
// environment was read as.
func Checked(target, proxy *url.URL, err error) (*url.URL, error) {
	if err != nil {
		return proxy, err
	}
	if proxy == nil && dropped(target) || proxy != nil && !NamesAHost(proxy) {
		return nil, &Unread{Variable: Variable(target)}
	}
	return proxy, nil
}

// dropped reports whether a call to target has no proxy only because the variable that
// names it does not parse. Asked with an address that does, so that a host the exceptions
// name, and this machine, are still called directly.
func dropped(target *url.URL) bool {
	value := os.Getenv(Variable(target))
	return value != "" && Read(value) == nil && proxied(target)
}

// proxied reports whether a call to target goes through the proxy of its scheme, once one
// is named.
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

// Read is the proxy Go takes value for, nil for one it drops. Asked of the package
// net/http has a copy of, which reads a value as that one does, and not of net/http, which
// reads the environment once for the whole process.
func Read(value string) *url.URL {
	proxy, _ := (&httpproxy.Config{HTTPSProxy: value}).ProxyFunc()(&url.URL{Scheme: "https", Host: "proxied.invalid"})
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
