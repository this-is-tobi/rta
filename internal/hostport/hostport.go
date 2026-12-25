// Package hostport is what a host and its port are when somebody typed them as the one word
// they are written as nearly everywhere, db.example:5432, for an input that takes the host
// alone.
//
// **For the refusal that says how to write them, and never to take the word.** The host is the
// record that a grant is judged by, as the call names it, byte for byte: a capability that
// took the word apart itself would dial a host that nobody was asked about, and one taken
// apart on the way there would be a call that the caller did not make.
package hostport

import (
	"net"
	"net/netip"
	"strconv"
	"strings"
	"unicode"
)

// Split is the host and the port that typed holds, an IPv6 address without the brackets that
// it has beside a port. ok is false for all else: a host alone, a port by its name, a URL, and
// anything with a letter in it that no host has, since what comes back is there to be typed.
func Split(typed string) (host string, port int, ok bool) {
	host, digits, err := net.SplitHostPort(typed)
	if err != nil {
		return "", 0, false
	}
	n, err := strconv.ParseUint(digits, 10, 16)
	if err != nil || n == 0 || !isHost(host, strings.HasPrefix(typed, "[")) {
		return "", 0, false
	}
	return host, int(n), true
}

// isHost reports whether host is an IPv6 address, for one that was in brackets, and else
// whether it can be a name or an IPv4 address.
func isHost(host string, bracketed bool) bool {
	letters := ".-_"
	if bracketed {
		if at, err := netip.ParseAddr(host); err != nil || !at.Is6() {
			return false
		}
		letters = ".-_:%"
	}
	return host != "" && strings.IndexFunc(host, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune(letters, r)
	}) < 0
}
