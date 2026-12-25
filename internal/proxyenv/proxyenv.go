// Package proxyenv reads the proxy the environment names for a call that leaves this
// machine, for what makes one and for `rta doctor`, which says whether it reads.
//
// **What Go makes of an address it cannot read is an address.** It tries again with
// http:// in front, or takes for the path whatever follows the first /, ? or #, and
// a password with one of those in it leaves the name somebody signs in with as the
// host and the start of the password as the port. The call then failed on a host
// nobody wrote, and the refusal named the proxy by both.
package proxyenv

import (
	"errors"
	"net/http"
	"net/url"
	"os"
	"reflect"
	"strings"
)

// Form is how the address of a proxy is written, for the hint of whoever says that
// one is not.
const Form = "it is host:port, or a URL such as http://proxy.example.com:3128 " + escaped

// SocksForm is Form for the one that Socks reads, which takes nothing but a URL.
const SocksForm = "it is a URL such as socks5://proxy.example.com:1080 " + escaped

const escaped = "with a %, #, / or ? of its password written as %25, %23, %2F or %3F"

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
// one (NamesAHost), which is an *Unread before anything is dialled.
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
	if err == nil && proxy != nil && !NamesAHost(proxy) {
		return nil, &Unread{Variable: Variable(target)}
	}
	return proxy, err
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
func Socks() (variable string, proxy *url.URL) {
	for _, variable := range []string{"ALL_PROXY", "all_proxy"} {
		value := os.Getenv(variable)
		if value == "" {
			continue
		}
		proxy, err := url.Parse(value)
		if err != nil || proxy.Scheme != "socks5" && proxy.Scheme != "socks5h" {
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
