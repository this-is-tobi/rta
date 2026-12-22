package hook

import (
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/activity"
	"github.com/this-is-tobi/rta/internal/config"
)

// place runs in /home/ada/dev/app/web, a directory of the project
// /home/ada/dev/app.
func TestDestructivePatterns(t *testing.T) {
	const (
		outside  = "removes files outside the project"
		itself   = "removes the project itself"
		history  = "rewrites the remote's history"
		discards = "discards uncommitted changes"
		cleans   = "deletes untracked files"
		branch   = "deletes a branch whatever it holds"
		cluster  = "deletes cluster resources"
		release  = "removes a release"
		infra    = "destroys infrastructure"
		device   = "writes over a device"
		formats  = "formats a filesystem"
		erases   = "erases a disk"
		tables   = "drops or empties tables"
		volumes  = "deletes containers' data"
		bucket   = "deletes a bucket's objects"
	)
	for line, want := range map[string][]string{
		"rm -rf ~/old":                          {outside},
		"sudo rm -rf /var/lib/x":                {outside},
		"rm -f ../../notes.txt":                 {outside},
		"rm -rf ..":                             {itself},
		"cd .. && rm -rf .":                     {itself},
		"rm -rf ~":                              {itself},
		"rm --recursive $HOME":                  {itself},
		"git push -f origin main":               {history},
		"git push origin +main":                 {history},
		"git push --force-with-lease":           {history},
		"git -C /x reset --hard HEAD~1":         {discards},
		"git clean -fdx":                        {cleans},
		"git branch -D x":                       {branch},
		"git checkout -- .":                     {discards},
		"git restore .":                         {discards},
		"kubectl -n a delete pod x":             {cluster},
		"helm uninstall r":                      {release},
		"helm -n x delete r":                    {release},
		"terraform apply -destroy":              {infra},
		"tofu destroy -auto-approve":            {infra},
		"pulumi destroy --yes":                  {infra},
		"dd if=a.img of=/dev/disk4 bs=4m":       {device},
		"mkfs.ext4 /dev/sdb1":                   {formats},
		"mkfs -t xfs /dev/sdb1":                 {formats},
		"diskutil eraseDisk APFS X disk4":       {erases},
		"psql -c 'drop table t'":                {tables},
		"psql --command='TRUNCATE t' app":       {tables},
		"mysql -e 'TRUNCATE t' app":             {tables},
		"mariadb --execute 'DROP DATABASE x'":   {tables},
		"sqlite3 app.db 'DROP TABLE t'":         {tables},
		"docker volume rm v":                    {volumes},
		"docker system prune -af":               {volumes},
		"docker volume prune":                   {volumes},
		"aws s3 rm s3://b --recursive":          {bucket},
		"aws s3 rb s3://b --force":              {bucket},
		"gsutil -m rm -r gs://b":                {bucket},
		"gcloud storage rm --recursive gs://b/": {bucket},
		"sh -c 'git push --force'":              {history},
		"git push --mirror backup":              {history},
		"git branch --delete --force x":         {branch},
		"git checkout -f main":                  {discards},
		"git switch --discard-changes main":     {discards},
		"git restore --staged --worktree .":     {discards},
		"wipefs -a /dev/sdb":                    {erases},
		"diskutil apfs deleteContainer disk4":   {erases},
		"psql -c 'delete from t'":               {tables},
		"psql -c 'DROP TABLE IF EXISTS t'":      {tables},
		"docker compose -f a.yml down -v":       {volumes},
		"docker-compose down --volumes":         {volumes},
		"git reset --hard && git clean -fd":     {discards, cleans},
		"git checkout -- . && git reset --hard": {discards},

		"rm -rf build":                              nil,
		"rm -rf ./dist":                             nil,
		"rm x":                                      nil,
		"rm -rf /tmp/x":                             nil,
		"rm -rf $DIR":                               nil,
		"git push origin main":                      nil,
		"git reset --soft HEAD~1":                   nil,
		"git clean -n":                              nil,
		"git clean -fn":                             nil,
		"git branch -d x":                           nil,
		"git checkout main":                         nil,
		"git checkout -- web/a.go":                  nil,
		"git restore --staged .":                    nil,
		"kubectl get pods":                          nil,
		"kubectl delete --dry-run=client pod x":     nil,
		"helm list":                                 nil,
		"terraform apply":                           nil,
		"dd if=a of=b.img":                          nil,
		"dd if=/dev/zero of=/dev/null":              nil,
		"psql -c 'select 1'":                        nil,
		"psql -c 'select * from drops'":             nil,
		"aws s3 rm s3://b/k":                        nil,
		"docker ps":                                 nil,
		"docker compose down":                       nil,
		"wipefs /dev/sdb":                           nil,
		"git switch -c feature":                     nil,
		"git checkout -b fix":                       nil,
		"helm uninstall r --dry-run":                nil,
		"terraform plan -destroy":                   nil,
		"psql -c 'delete from t where id = 1'":      nil,
		"psql -c 'alter table t drop constraint c'": nil,
		`psql -c "insert into log values ('drop table t')"`: nil,
		"docker volume ls": nil,
		"echo git push -f": nil,
	} {
		if got := place.destructiveOf(commands(line)); !slices.Equal(got, want) {
			t.Errorf("destructiveOf(%q) = %q, want %q", line, got, want)
		}
	}
}

// What cannot be given back is told every time, to the person: the agent
// already chose to run it.
func TestDestructiveIsToldEachTime(t *testing.T) {
	s := tellSession(t, "claude", config.HookRules{Destructive: config.RuleTell})
	for range 2 {
		reply := s.call("Bash", shell("git push -f origin main"))
		if said := person(t, reply); !strings.Contains(said, "rta · destructive: this rewrites the remote's history") ||
			!strings.Contains(said, "git push -f origin main") {
			t.Fatalf("the person was told %q", said)
		}
		if said := agent(t, reply); said != "" {
			t.Errorf("the agent was told %q", said)
		}
	}
	said := person(t, s.call("Bash", shell("git reset --hard && git clean -fd")))
	if !strings.Contains(said, "discards uncommitted changes and deletes untracked files") {
		t.Errorf("two patterns in one line were told as %q", said)
	}
	if tells := s.events(activity.EventTell); len(tells) != 3 || tells[0].Reason != config.RuleDestructive {
		t.Fatalf("recorded %+v, want a tell per call", tells)
	}
}
