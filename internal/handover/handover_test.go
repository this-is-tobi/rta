package handover

import (
	"slices"
	"strings"
	"testing"
)

// line is a command line as its words, without quoting: none here holds a space.
func line(s string) []string { return strings.Fields(s) }

func TestExecReadsTheEntriesAndTheCommand(t *testing.T) {
	for name, tc := range map[string]struct {
		args    string
		entries []Entry
		command string
	}{
		"an entry under its own variable": {
			"kv exec api-token -- ./backup.sh --all",
			[]Entry{{Key: "api-token"}}, "./backup.sh --all"},
		"entries under the variables the line gives": {
			"kv exec A=one two B_2=three -- npx -y server@1.0.0",
			[]Entry{{"A", "one"}, {"", "two"}, {"B_2", "three"}}, "npx -y server@1.0.0"},
		"flags anywhere before the command": {
			"--no-color -o json kv --yes exec --columns a,b --dry-run key -- true",
			[]Entry{{Key: "key"}}, "true"},
		"a key with a = in it, which only a variable makes possible": {
			"kv exec A=b=c -- true",
			[]Entry{{"A", "b=c"}}, "true"},
		"the command has a -- of its own": {
			"kv exec key -- sh -c x -- y",
			[]Entry{{Key: "key"}}, "sh -c x -- y"},
		"a -- that is a flag's value": {
			"--columns -- -o -- kv exec -yo -- key --output -- -- npx server",
			[]Entry{{Key: "key"}}, "npx server"},
		"a - by itself, which is no flag": {
			"kv exec - -- true",
			[]Entry{{Key: "-"}}, "true"},
		"a flag with its value in the same word": {
			"--columns=-- -ojson kv exec key -- true",
			[]Entry{{Key: "key"}}, "true"},
	} {
		t.Run(name, func(t *testing.T) {
			entries, command, ok := Exec(line(tc.args))
			if !ok {
				t.Fatalf("Exec(%q) was not read", tc.args)
			}
			if !slices.Equal(entries, tc.entries) {
				t.Errorf("entries = %v, want %v", entries, tc.entries)
			}
			if got := strings.Join(command, " "); got != tc.command {
				t.Errorf("command = %q, want %q", got, tc.command)
			}
		})
	}
}

func TestExecLeavesEveryOtherCommandAlone(t *testing.T) {
	for _, args := range []string{
		"",
		"mcp serve --as claude",
		"kv exec",
		"kv exec key",
		"kv exec key --",
		"kv exec -- true",
		"kv exec 2A=key -- true",
		"kv exec A= -- true",
		"kv exec key --columns -- true",
		"kv get key -- true",
		"-y @acme/server kv exec key -- true",
		"run --rm image kv exec key -- true",
		"exec pod -- rta kv exec key -- true",
	} {
		if entries, command, ok := Exec(line(args)); ok {
			t.Errorf("Exec(%q) = %v, %v", args, entries, command)
		}
	}
}

func TestHeadersReadsTheEntriesOfALineForAShell(t *testing.T) {
	for in, want := range map[string][]string{
		`rta kv headers 'Authorization: Bearer {api-token}'`:                   {"api-token"},
		`/opt/rta kv headers "X-Id: {id}" "X-Key: {team key}"`:                 {"id", "team key"},
		`rta kv headers "X-Org: ${ORG}" 'X-Key: {key}'`:                        {"key"},
		`rta kv headers 'A: {one}' && rta kv headers 'B: {two}'`:               {"one", "two"},
		`rta kv headers 'A: {one}' | jq '{two}'`:                               {"one"},
		`rta kv headers 'Cookie: theme=dark; session={session}'; echo '{two}'`: {"session"},
		`cat headers.json`:                                                nil,
		`echo '{"Authorization": "Bearer x"}'`:                            nil,
		`rta kv get api-token | jq -R '{Authorization: ("Bearer " + .)}'`: nil,
	} {
		var got []string
		for _, e := range Headers(in) {
			got = append(got, e.Key)
		}
		if !slices.Equal(got, want) {
			t.Errorf("Headers(%s) = %q, want %q", in, got, want)
		}
	}
}

// What runs is a command whatever the words before it are: rta refuses such a line,
// and what is asked is what it would run.
func TestCommandDoesNotNeedEntriesItCanRead(t *testing.T) {
	if command, ok := Command(line("kv exec 2A=key -- git push")); !ok || strings.Join(command, " ") != "git push" {
		t.Errorf("command = %q, %v", command, ok)
	}
	if command, ok := Command(line("kv get key -- git push")); ok {
		t.Errorf("kv get runs %q", command)
	}
}

func TestIsValueTellsASecretFromAName(t *testing.T) {
	token := "ghp_" + strings.Repeat("aB3d", 9)
	for key, want := range map[string]bool{
		token:                            true,
		"postgres://u:" + "hunter2@db/x": true,
		"postgres://u:" + "50%zz@db/x":   true,
		"postgres://u:" + "a#b@db/x":     true,
		"postgres://db/x":                false,
		"postgres://user@db/x":           false,
		"api-token":                      false,
		"team/prod/db password":          false,
		"":                               false,
	} {
		if got := IsValue(key); got != want {
			t.Errorf("IsValue(%q) = %v", key, got)
		}
	}
}

// What a line sets and asks for is read off it only where rta's command is all of it:
// anything else in it is somebody's own.
func TestHeadersCallReadsALineThatIsRtasAlone(t *testing.T) {
	for line, want := range map[string]struct{ set, headers string }{
		"rta kv headers 'A: {a}'": {"", "A: {a}"},
		`RTA_DATA_DIR='/a b' X=1 '/opt/my rta' kv headers "A: {a}" B:c`: {"RTA_DATA_DIR=/a b|X=1", "A: {a}|B:c"},
		`rta kv headers 'A: it'"'"'s {a}' ''`:                           {"", "A: it's {a}|"},
		"rta kv headers --format=lines 'A: {a}'":                        {"", "A: {a}"},
	} {
		set, headers, ok := HeadersCall(line)
		if !ok || strings.Join(set, "|") != want.set || strings.Join(headers, "|") != want.headers {
			t.Errorf("HeadersCall(%s) = %q, %q, %v", line, set, headers, ok)
		}
	}
	for _, line := range []string{
		"", "rta", "rta kv get a", "rta token headers 'A: {a}'", "2x=1 rta kv headers 'A: {a}'", "./headers.sh", "cd /srv && rta kv headers 'A: {a}'", "rta kv headers 'A: {a}' | jq .",
		"rta kv headers 'A: {a}'\nrm x", "rta kv headers 'A: {a}", `rta kv headers "A: $A"`, "rta kv headers A:$A", "rta kv headers A:`a`",
	} {
		if set, headers, ok := HeadersCall(line); ok {
			t.Errorf("HeadersCall(%q) = %q, %q", line, set, headers)
		}
	}
}

func TestAddHeadersGoesOnWithTheCommandThatIsThere(t *testing.T) {
	const more = "'B: {b}'"
	for in, want := range map[string]string{
		"rta kv headers 'A: {a}' ":                  "rta kv headers 'A: {a}' 'B: {b}'",
		"cd /srv && rta kv headers 'A: {a}'":        "cd /srv && rta kv headers 'A: {a}' 'B: {b}'",
		"rta kv headers 'A: {a}' | jq .":            "",
		"rta kv headers 'A: {a}'; echo done":        "",
		"cat headers.json":                          "",
		"rta kv headers 'A: {a}' && cat other.json": "",
	} {
		if got, ok := AddHeaders(in, more); got != want || ok != (want != "") {
			t.Errorf("AddHeaders(%s) = %q, %v, want %q", in, got, ok, want)
		}
	}
}
