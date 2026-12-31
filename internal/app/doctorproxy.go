package app

import (
	"os"
	"slices"
	"strings"

	"github.com/this-is-tobi/rta/internal/proxyenv"
)

// The proxy the environment names, which a call that leaves this machine goes
// through: rta's own, and a plugin's, which is handed the same variables
// (pluginhost's allowedEnv).
//
// Go reads them, and one it cannot read it drops with nothing said, where others it
// reads as something they are not. rta makes no call through either (proxyenv.Unread),
// so every one that was to go through the proxy fails. A plugin that is not built on
// the SDK does as its own language's library does.
//
// **No row holds the value.** It is where the proxy's password is, and in one that
// does not read, that can be any part of it: only the host of one that does is
// shown.
func doctorProxy(add func(check, status, detail string)) {
	const form = "; " + proxyenv.Form
	var through []string
	unset := false
	for _, scheme := range []string{"https", "http"} {
		variable, value := proxyVariable(scheme + "_proxy")
		if value == "" {
			unset = true
			continue
		}
		switch proxy := proxyenv.Read(value); {
		case proxy == nil || !proxyenv.NamesAHost(proxy):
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
	if variable, socks := proxyenv.Socks(); socks != nil && !proxyenv.NamesAHost(socks) {
		add("proxy", "warn", variable+" does not read as the address of a proxy, so a git clone over SSH fails; "+proxyenv.SocksForm)
	} else if variable, value := proxyVariable("all_proxy"); value != "" && unset {
		add("proxy", "info", variable+" is set and nothing but git reads it here: HTTPS_PROXY and HTTP_PROXY are what send a call "+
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
