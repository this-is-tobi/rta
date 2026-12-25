package hostport

import "testing"

// A host and a port in one word are told from everything else with a colon in it, and what
// they are taken apart to can stand in a sentence that says what to type.
func TestAHostAndItsPortInOneWordAreTakenApart(t *testing.T) {
	for typed, want := range map[string]struct {
		host string
		port int
	}{
		"db.example:5432":      {"db.example", 5432},
		"localhost:1":          {"localhost", 1},
		"my_db-1.example:80":   {"my_db-1.example", 80},
		"bücher.example:443":   {"bücher.example", 443},
		"10.0.0.7:65535":       {"10.0.0.7", 65535},
		"[::1]:5432":           {"::1", 5432},
		"[fe80::1%en0]:22":     {"fe80::1%en0", 22},
		"db.example":           {},
		"10.0.0.7":             {},
		"::1":                  {},
		"[::1]":                {},
		"2001:db8::5432":       {},
		"db.example:":          {},
		":5432":                {},
		"[]:5432":              {},
		"db.example:0":         {},
		"db.example:65536":     {},
		"db.example:+80":       {},
		"db.example:https":     {},
		"[db.example]:5432":    {},
		"[10.0.0.7]:5432":      {},
		"https://db.example":   {},
		"ada@db.example:22":    {},
		"db.example/a:80":      {},
		"db example:80":        {},
		"$(id):80":             {},
		"[fe80::1%$(id)]:80":   {},
		"db.example\x1b[2J:80": {},
		"":                     {},
	} {
		host, port, ok := Split(typed)
		if host != want.host || port != want.port || ok != (want.port != 0) {
			t.Errorf("%q is %q and %d (%t), want %q and %d", typed, host, port, ok, want.host, want.port)
		}
	}
}
