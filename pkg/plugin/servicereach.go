package plugin

import "strings"

// ReachArgs is what a call this one hands its reader — a suggested next command,
// a receipt's undo — takes to reach the server this call reached, and to check it
// the same way: the profile, where the call went, the TLS settings, and then own,
// the plugin's String inputs that decide what the server answers about, a user, a
// database, a namespace. An input that holds nothing is left out.
//
// **With less, the call named reaches another server.** Pasted, it goes to
// whatever the configuration there names, and what it undoes or removes is a thing
// of the same name on a server this call never touched.
//
// The profile is there whenever there was one, since the credential the call used
// may be the profile's and no other layer holds it; never the credential itself,
// which own is not to name. Where the call went is said only when the host opened
// no forward (Request.ReachArgs), and only when it is an address: what Target
// refuses may hold a password. A forward turned the mode off as it opened, so the
// mode is not said through one either, and what turned TLS back on is.
//
// A file is said by its whole path, since the call is pasted wherever its reader
// is, and ./ca.pem is another file there. One written for this call alone
// (Request.Temporary) is gone before the next one runs, and the profile that is
// named fills it again. A client certificate and its key go together, or a call
// given one of them is refused for the other.
//
// To an agent it is the profile alone: the rest are Local, and the bridge drops
// what an agent sends of them.
func (s Service) ReachArgs(req Request, own ...string) []Arg {
	if req.Surface() == SurfaceMCP {
		return req.ReachArgs()
	}
	var args []Arg
	if _, verr := s.Target(req); verr == nil {
		args = append(args, Arg{Name: s.setting(), Value: strings.TrimSpace(req.String(s.setting()))})
		if s.Reach == EndpointHost {
			args = append(args, Arg{Name: "port", Value: s.port(req)})
		}
	}
	args = req.ReachArgs(args...)
	switch mode := req.String("tls"); {
	case s.Switch == TLSOnOff && req.Bool("tls"):
		args = append(args, Arg{Name: "tls", Value: true})
	case s.Switch == TLSModes && mode != "" && mode != TLSPrefer && req.Tunnel() == TunnelNone:
		args = append(args, Arg{Name: "tls", Value: mode})
	}
	pairGone := req.Temporary("cert-file") || req.Temporary("key-file")
	for _, name := range append(s.tlsInputs(), own...) {
		value := req.String(name)
		if strings.TrimSpace(value) == "" || req.Temporary(name) || pairGone && (name == "cert-file" || name == "key-file") {
			continue
		}
		switch name {
		case "ca-file", "cert-file", "key-file":
			if whole, err := AbsPath(value); err == nil {
				value = whole
			}
		}
		args = append(args, Arg{Name: name, Value: value})
	}
	return args
}
