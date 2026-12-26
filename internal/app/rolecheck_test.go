package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/config"
)

// brokenRoles is a file with a role for each thing `rta grant issue` refuses in one, beside
// a role that issues and lines for a plugin this machine does not have.
const brokenRoles = `roles:
  Night:
    grants: [db.status --profile prod]
  empty:
    ttl: 4h
  long:
    ttl: eight hours
    agent: "my agent"
    grants:
    - db.status --profile prod
  morning:
    grants:
    - db.status --profile prod
    - away.thing.write record --profile nowhere
    - db.staus --profile prod
    - db.status
    - db.status --profile prdo
    - db.status --profile shop
    - db.status main --profile prod
    - db.status --profile prod --ttl soon
    - db.status --profile prod --rate 10
    - db.status --profile prod --max-uses -1
    - db.status --profile prod --for claude
  right:
    ttl: 1d
    agent: claude
    grants:
    - db.status --profile shop/web --ttl 1h --rate 10/1h
    - away
profiles:
  prod: {plugins: {db: {set: {host: prod.internal}}}}
  shop:
    plugins:
      db/web: {set: {host: web.internal}}
      db/api: {set: {host: api.internal}}
`

// A role that cannot be issued passed the check, and the refusal was read by whoever issued
// it. Every line that would be refused is named with its own line and the words of the
// refusal, and not the first alone, which is all the command says.
func TestConfigCheckNamesARoleThatCannotBeIssued(t *testing.T) {
	run := session(t, setRegistry(t))
	if err := os.WriteFile(config.Path(), []byte(brokenRoles), 0o600); err != nil {
		t.Fatal(err)
	}
	in := func(line, said string) string { return `role "morning", line "` + line + `": ` + said }
	want := [][]string{
		{"2", "roles.Night", config.Path() + ` names a role "Night"; a role name is lowercase letters, digits and dashes`},
		{"4", "roles.empty", `role "empty" in ` + config.Path() + " grants nothing — a role line is a target"},
		{"7", "roles.long.ttl", `"eight hours" is not a duration a role can stand for — 4h, 12h`},
		{"8", "roles.long.agent", `"my agent" is not allowed in an agent name`},
		{"15", "roles.morning.grants[2]", in("db.staus --profile prod", `"db.staus" does not name a registered capability or plugin — did you mean db.status?`)},
		{"16", "roles.morning.grants[3]", in("db.status", "db.status needs no grant")},
		{"17", "roles.morning.grants[4]", in("db.status --profile prdo", `no profile named "prdo" — configured for db: prod, shop`)},
		{"18", "roles.morning.grants[5]", in("db.status --profile shop", `profile "shop" holds several db connections, and consent must name which one — one of: shop/api, shop/web`)},
		{"19", "roles.morning.grants[6]", in("db.status main --profile prod", "db.status has no scoped input")},
		{"20", "roles.morning.grants[7]", in("db.status --profile prod --ttl soon", `--ttl "soon" is not a duration`)},
		{"21", "roles.morning.grants[8]", in("db.status --profile prod --rate 10", `"10" is not a rate: it needs a window`)},
		{"22", "roles.morning.grants[9]", in("db.status --profile prod --max-uses -1", "--max-uses cannot be negative")},
		{"23", "roles.morning.grants[10]", `role "morning" in ` + config.Path() + `: "db.status --profile prod --for claude": unknown flag: --for`},
	}
	got := checkRows(t, run)
	if !slices.EqualFunc(got, want, func(got, want []string) bool {
		return slices.Equal(got[:2], want[:2]) && strings.HasPrefix(got[2], want[2])
	}) {
		t.Errorf("the check lists\n%s\nwant\n%s", rowLines(got), rowLines(want))
	}
	for _, p := range configProblems(setRegistry(t), config.Path(), []byte(brokenRoles)) {
		if p.Refused && p.Away == "" {
			t.Errorf("%s is counted as met where it is used, and a role is met by whoever issues it", p.Key)
		}
	}
	// The words are the ones the command answers with, for a role with that line alone.
	for _, row := range got[4:] {
		line, _, _ := strings.Cut(strings.TrimPrefix(row[2], `role "morning", line "`), `": `)
		if row[1] == "roles.morning.grants[10]" {
			line = "db.status --profile prod --for claude"
		}
		profiles := brokenRoles[strings.Index(brokenRoles, "profiles:"):]
		if err := os.WriteFile(config.Path(), []byte("roles:\n  morning:\n    grants:\n    - "+line+"\n"+profiles), 0o600); err != nil {
			t.Fatal(err)
		}
		_, _, err := run("grant", "issue", "morning", "--agent", "claude", "--dry-run")
		if verr := coded(t, err); !strings.HasPrefix(row[2], verr.Message) || !strings.HasSuffix(row[2], verr.Hint) &&
			!strings.Contains(verr.Message, verr.Hint) {
			t.Errorf("the check says %q\n`rta grant issue` says %q — %q", row[2], verr.Message, verr.Hint)
		}
	}
}

// The profile a line is for may be in another file, and the ceiling of the policy where the
// check is run is no fault of the file.
func TestConfigCheckHoldsARoleToWhatItSaysAndNotToTheMachine(t *testing.T) {
	run := session(t, setRegistry(t))
	twoProfiles(t, run)
	policy := filepath.Join(t.TempDir(), "policy.yaml")
	if err := os.WriteFile(policy, []byte("allow: [grant]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RTA_POLICY", policy)
	dropIn(t, "10-roles.yaml", "roles:\n  dev:\n    grants:\n    - db.status --profile staging\n")
	if _, _, err := run("grant", "issue", "dev", "--agent", "claude", "--dry-run"); err == nil {
		t.Fatal("the policy lets the role through, so this asks nothing")
	}
	if out, errOut, err := run("config", "check"); err != nil {
		t.Errorf("the check fails the file over the policy, or over a profile another file has: %v\n%s%s", err, out, errOut)
	}
}

// A capability this rta refuses to run may be one a newer one runs, and its line is right.
func TestConfigCheckPassesARoleLineOfARefusedCapability(t *testing.T) {
	repinSession(t)
	reg, _ := partly(t)
	text := "roles:\n  dev:\n    grants: [demo.thing.wipe, demo]\n"
	if problems := configProblems(reg, config.Path(), []byte(text)); len(problems) != 0 {
		t.Errorf("the check says %+v", problems)
	}
}

// The doctor speaks of every role of the machine and says of each what the check does.
func TestDoctorNamesARoleThatCannotBeIssued(t *testing.T) {
	reg := setRegistry(t)
	session(t, reg)
	t.Setenv("RTA_POLICY", "")
	t.Chdir(t.TempDir())
	if err := os.WriteFile(config.Path(), []byte("roles:\n  dev:\n    grants: [db.staus --profile prod, dbb.thing, dbb]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var said []string
	doctorRoles(reg, func(_, status, detail string) { said = append(said, status+" "+detail) })
	want := []string{
		`error role "dev", line "db.staus --profile prod": "db.staus" does not name a registered capability or plugin`,
		"warn roles.dev.grants[1]: no plugin named \"dbb\" is registered — did you mean `db`?",
	}
	if !slices.Equal(said, want) {
		t.Errorf("doctor says %q\nwant %q", said, want)
	}
}

// A file found in the working directory issues nothing, which is said once and not of each
// line of it.
func TestConfigCheckSaysThatTheRolesOfAWorkingDirectoryFileAreNotRead(t *testing.T) {
	t.Setenv("HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("RTA_CONFIG", "")
	t.Chdir(t.TempDir())
	if config.TrustedPath() {
		t.Skip("this machine has a config directory")
	}
	problems := configProblems(setRegistry(t), config.Path(), []byte("roles:\n  dev:\n    grants: [db.staus, db.staus]\n"))
	if len(problems) != 1 || problems[0].Key != "roles" || problems[0].Line != 1 || !strings.Contains(problems[0].Text, "working-directory") {
		t.Errorf("the check says %+v", problems)
	}
}
