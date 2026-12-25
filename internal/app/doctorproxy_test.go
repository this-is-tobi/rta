package app

import (
	"strings"
	"testing"
)

// noProxy is an environment that names none, whatever the one the tests run in does.
func noProxy(t *testing.T) {
	t.Helper()
	for _, name := range []string{"HTTPS_PROXY", "HTTP_PROXY", "ALL_PROXY", "NO_PROXY"} {
		t.Setenv(name, "")
		t.Setenv(strings.ToLower(name), "")
	}
}

type proxyRow struct{ status, detail string }

func proxyRows(t *testing.T) []proxyRow {
	t.Helper()
	var rows []proxyRow
	doctorProxy(func(check, status, detail string) {
		if check != "proxy" {
			t.Errorf("a row of %q", check)
		}
		rows = append(rows, proxyRow{status, detail})
	})
	return rows
}

// Every call that would go through a proxy fails where its variable does not read, and
// this is where one hears it before the first of them.
func TestDoctorSaysAProxyThatDoesNotRead(t *testing.T) {
	const fails = "call fails"
	for name, c := range map[string]struct{ value, want string }{
		"a percent in the password":    {"http://user:hunter%zz@proxy.corp:3128", fails},
		"a space after it":             {"http://proxy.corp:3128 ", fails},
		"a hash in the password":       {"http://user:hun#ter2@proxy.corp:3128", fails},
		"a slash in the password":      {"http://user:hun/ter2@proxy.corp:3128", fails},
		"a password that is a port":    {"user:8080/hunter2@proxy.corp:3128", fails},
		"a slash missing":              {"http:/proxy.corp:3128", fails},
		"both slashes missing":         {"http:proxy.corp:3128", fails},
		"a scheme nothing here speaks": {"socks4://proxy.corp:1080", "taken for http://"},
	} {
		t.Run(name, func(t *testing.T) {
			noProxy(t)
			t.Setenv("HTTPS_PROXY", c.value)
			rows := proxyRows(t)
			if len(rows) != 1 || rows[0].status != "warn" || !strings.Contains(rows[0].detail, c.want) {
				t.Fatalf("rows = %+v, want one warn that says %q", rows, c.want)
			}
			if !strings.HasPrefix(rows[0].detail, "HTTPS_PROXY ") || !strings.Contains(rows[0].detail, "an https:// call") {
				t.Errorf("detail = %q, want it to name the variable and the calls", rows[0].detail)
			}
			for _, part := range []string{"hun", "ter2", "user", "corp", "8080/"} {
				if strings.Contains(rows[0].detail, part) {
					t.Errorf("detail = %q holds %q, a part of the value", rows[0].detail, part)
				}
			}
		})
	}
}

func TestDoctorSaysWhereACallGoes(t *testing.T) {
	for name, c := range map[string]struct {
		env  map[string]string
		want []proxyRow
	}{
		"nothing set": {nil, nil},
		"both": {map[string]string{"HTTPS_PROXY": "http://user:hunter2@proxy.corp:3128", "HTTP_PROXY": "proxy.corp:3128"},
			[]proxyRow{{"ok", "an https:// call goes through proxy.corp:3128, an http:// call goes through proxy.corp:3128"}}},
		"lower case, with exceptions": {map[string]string{"https_proxy": "socks5h://127.0.0.1:1080", "no_proxy": ".corp"},
			[]proxyRow{{"ok", "an https:// call goes through 127.0.0.1:1080, but for the hosts no_proxy names"}}},
		"upper case is read first": {map[string]string{"HTTPS_PROXY": "https://a.corp", "https_proxy": "https://b.corp"},
			[]proxyRow{{"ok", "an https:// call goes through a.corp"}}},
		"a name alone": {map[string]string{"HTTPS_PROXY": "proxy"}, []proxyRow{{"ok", "an https:// call goes through proxy"}}},
	} {
		t.Run(name, func(t *testing.T) {
			noProxy(t)
			for k, v := range c.env {
				t.Setenv(k, v)
			}
			rows := proxyRows(t)
			if len(rows) != len(c.want) {
				t.Fatalf("rows = %+v, want %+v", rows, c.want)
			}
			for i := range rows {
				if rows[i] != c.want[i] {
					t.Errorf("row %d = %+v, want %+v", i, rows[i], c.want[i])
				}
			}
		})
	}
}

// Other programs read ALL_PROXY, so one who set it alone takes rta's calls to go
// where theirs do.
func TestDoctorSaysWhatReadsAllProxy(t *testing.T) {
	noProxy(t)
	t.Setenv("all_proxy", "socks5://127.0.0.1:1080")
	rows := proxyRows(t)
	if len(rows) != 1 || rows[0].status != "info" || !strings.HasPrefix(rows[0].detail, "all_proxy is set and nothing but git reads it here") {
		t.Errorf("rows = %+v, want one note that all_proxy is not read", rows)
	}

	t.Setenv("HTTPS_PROXY", "proxy.corp:3128")
	t.Setenv("HTTP_PROXY", "proxy.corp:3128")
	if rows := proxyRows(t); len(rows) != 1 || rows[0].status != "ok" {
		t.Errorf("rows = %+v, want nothing said of all_proxy beside the two that are read", rows)
	}

	for _, value := range []string{"socks5://user:2024/ter2@proxy.corp:1080", "socks5://user:2024%ter2@proxy.corp:1080"} {
		t.Setenv("all_proxy", value)
		rows = proxyRows(t)
		if len(rows) != 2 || rows[1].status != "warn" ||
			!strings.HasPrefix(rows[1].detail, "all_proxy does not read as the address of a proxy, so a git clone over SSH fails; it is a URL such as socks5://") {
			t.Errorf("rows = %+v, want a word on an all_proxy that a clone is refused for", rows)
		}
		for _, part := range []string{"user", "2024", "ter2"} {
			if strings.Contains(rows[len(rows)-1].detail, part) {
				t.Errorf("%q holds %q, a part of the value", rows[len(rows)-1].detail, part)
			}
		}
	}
}

func TestDoctorsReportHasTheProxy(t *testing.T) {
	isolate(t)
	noProxy(t)
	if _, ok := report(t)["proxy"]; ok {
		t.Error("a row for a proxy nobody set")
	}
	t.Setenv("HTTPS_PROXY", "http:/proxy.corp:3128")
	check(t, report(t), "proxy", "warn", "HTTPS_PROXY")
}
