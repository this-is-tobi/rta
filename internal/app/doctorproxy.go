package app

import (
	"net/url"
	"os"
	"slices"
	"strings"

	"golang.org/x/net/http/httpproxy"
)

// The proxy the environment names, which a call that leaves this machine goes
// through: rta's own, and a plugin's, which is handed the same variables
// (pluginhost's allowedEnv).
//
// Go reads them, and one it cannot read it drops with nothing said: a password
// with a % in it, and every call the operator sent through a proxy goes out
// without one. Others it reads as something they are not, and the call fails on a
// host named "http" that nobody wrote.
//
// **No row holds the value.** It is where the proxy's password is, and in one that
// does not read, that can be any part of it: only the host of one that does is
// shown.
func doctorProxy(add func(check, status, detail string)) {
	const form = "; it is host:port, or a URL such as http://proxy.example.com:3128 with a %, #, / or ? of its " +
		"password written as %25, %23, %2F or %3F"
	var through []string
	unset := false
	for _, scheme := range []string{"https", "http"} {
		variable, value := proxyVariable(scheme + "_proxy")
		if value == "" {
			unset = true
			continue
		}
		switch proxy := goReads(value); {
		case proxy == nil:
			add("proxy", "warn", variable+" does not read as an address, so an "+scheme+":// call goes out without the proxy"+form)
		case !namesAHost(proxy):
			add("proxy", "warn", variable+" does not read as the address of a proxy, so an "+scheme+":// call fails"+form)
		case !slices.Contains([]string{"http", "https", "socks5", "socks5h"}, proxy.Scheme):
			add("proxy", "warn", variable+" names its proxy by "+proxy.Scheme+"://, which is taken for http://, so an "+scheme+
				":// call fails; http, https, socks5 and socks5h are the ones there are")
		default:
			through = append(through, "an "+scheme+":// call goes through "+proxy.Host)
		}
	}
	if len(through) > 0 {
		detail := strings.Join(through, ", ")
		if variable, value := proxyVariable("no_proxy"); value != "" {
			detail += ", but for the hosts " + variable + " names"
		}
		add("proxy", "ok", detail)
	}
	if variable, value := proxyVariable("all_proxy"); value != "" && unset {
		add("proxy", "info", variable+" is set and nothing here reads it: HTTPS_PROXY and HTTP_PROXY are what send a call "+
			"of rta's or of a plugin's through a proxy")
	}
}

// proxyVariable is the variable of that name that is read, upper case first as Go
// has it, and what it holds.
func proxyVariable(lower string) (name, value string) {
	for _, name := range []string{strings.ToUpper(lower), lower} {
		if value := os.Getenv(name); value != "" {
			return name, value
		}
	}
	return "", ""
}

// goReads is the proxy Go takes value for, nil for one it drops. Asked of the
// package net/http has a copy of, and not of net/http, which reads the environment
// once for the whole process.
func goReads(value string) *url.URL {
	proxy, _ := (&httpproxy.Config{HTTPSProxy: value}).ProxyFunc()(&url.URL{Scheme: "https", Host: "proxied.invalid"})
	return proxy
}

// namesAHost reports whether the host of proxy is one that was written as such. Go
// tries what it cannot read again with http:// in front of it, and then the scheme
// that was there is the host, or the name somebody signs in with is, and what is
// left of the address is in the path.
func namesAHost(proxy *url.URL) bool {
	return proxy.Hostname() != "" && !strings.HasSuffix(proxy.Host, ":") &&
		!strings.Contains(proxy.Path+proxy.RawQuery+proxy.Fragment, "@")
}
