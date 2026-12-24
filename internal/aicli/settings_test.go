package aicli

import (
	"slices"
	"strings"
	"testing"
)

// What a page says of a credential it finds is put together from the entry, and an entry
// that leaves a part of it out is one more thing nobody would see until a file has one there.
func TestASettingSaysAllThatIsSaidOfIt(t *testing.T) {
	for _, c := range Clients() {
		ats := map[string]Holds{}
		for _, s := range c.Settings {
			if _, twice := ats[s.At]; twice {
				t.Errorf("%s has %s twice", c.Name, s.At)
			}
			ats[s.At] = s.Holds
		}
		for _, s := range c.Settings {
			keys := strings.Split(s.At, ".")
			if slices.Contains(keys, "") || keys[0] == "*" {
				t.Errorf("%s: %q is no place in a file", c.Name, s.At)
			}
			if s.Each != "" && (len(keys) < 3 || keys[1] != "*") {
				t.Errorf("%s: %s calls each of them a %s, and there is one", c.Name, s.At, s.Each)
			}
			switch s.Holds {
			case Headers, Parameters, Secret, Address:
				if s.Refer == nil && len(s.Refs) == 0 && s.Stuck == "" && (s.Helper == "" || len(s.HelperFor) > 0) {
					t.Errorf("%s: nothing says what goes at %s in place of a value", c.Name, s.At)
				}
			}
			if s.Prints != PrintsText && s.Holds != Command && s.Holds != Program {
				t.Errorf("%s: %s prints something and is no command", c.Name, s.At)
			}
			if s.Helper == "" {
				continue
			}
			helper := s.Helper
			if s.Holds == Headers {
				helper = keys[0] + "." + s.Helper
			}
			if ats[helper] != Command {
				t.Errorf("%s: %s is said to be printed by %s, which is no command", c.Name, s.At, helper)
			}
		}
		for _, place := range []Place{InHome, InProject} {
			has := slices.ContainsFunc(c.Configs, func(f Config) bool { return f.Settings && f.Place == place })
			if has != (len(c.Settings) > 0) {
				t.Errorf("%s has %d settings, and a file for them is %v", c.Name, len(c.Settings), has)
			}
		}
	}
}

func TestACommandOfAClientsOwnIsToldFromAServer(t *testing.T) {
	c := &Client{Settings: []Setting{{At: "line", Holds: Command}, {At: "provider.*.auth", Holds: Program}, {At: "env"}}}
	for at, want := range map[string]bool{"line": true, "provider.acme.auth": true, "env": false, "provider.auth": false, "servers.line": false, "": false} {
		if got := c.RunsAt(at); got != want {
			t.Errorf("a command at %q: %v, want %v", at, got, want)
		}
	}
}
