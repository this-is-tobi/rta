package credname

import (
	"slices"
	"sync"
)

// PasswordOption is an option of one letter after which some programs take a password.
// To the others the same letter is a port, a path or a project: `docker run -p 80:80`,
// `docker login -p …`. An option that is named for what it takes needs none of this
// (Option).
type PasswordOption struct {
	Programs []string
	// After is the word that has to come first, for a program that takes one there alone.
	After string
	// Letter is the option, its dash with it.
	Letter string
	// Attached is one that takes it in the same word and no other way: `mysql -p x` asks
	// for the password, and x is a database.
	Attached bool
}

// PasswordOptions are the ones known, for whoever reads a command line: what masks one
// (textclean.Secrets), and the audit of the commands that the AI clients are set to run.
var PasswordOptions = sync.OnceValue(func() []PasswordOption {
	return []PasswordOption{
		{Letter: "-p", Attached: true, Programs: []string{
			"mysql", "mariadb", "mysqldump", "mariadb-dump", "mysqladmin", "mariadb-admin", "mysqlimport", "mysqlcheck", "mysqlshow", "mysqlslap",
			"7z", "7za", "7zr", "7zz",
		}},
		{Letter: "-p", Programs: []string{"sshpass"}},
		{Letter: "-p", Programs: []string{"mongosh", "mongo", "mongodump", "mongorestore", "mongoexport", "mongoimport", "mongofiles", "mongostat", "mongotop"}},
		{Letter: "-p", After: "login", Programs: []string{"docker", "podman", "nerdctl", "buildah", "skopeo", "oras", "crane", "helm", "az", "oc", "cf"}},
		{Letter: "-a", Programs: []string{"redis-cli", "valkey-cli", "keydb-cli"}},
		{Letter: "-w", Programs: []string{"ldapsearch", "ldapmodify", "ldapadd", "ldapdelete", "ldappasswd", "ldapwhoami", "ldapcompare", "ldapmodrdn", "ldapexop"}},
		{Letter: "-P", Programs: []string{"sqlcmd", "bcp"}},
		{Letter: "-P", Programs: []string{"zip", "unzip"}},
		{Letter: "-P", Programs: []string{"mosquitto_pub", "mosquitto_sub", "mosquitto_rr"}}, //nolint:misspell // the programs' names
	}
})

// PasswordOptionOf is the one that program has, and whether it has one.
func PasswordOptionOf(program string) (PasswordOption, bool) {
	all := PasswordOptions()
	i := slices.IndexFunc(all, func(o PasswordOption) bool { return slices.Contains(o.Programs, program) })
	if i < 0 {
		return PasswordOption{}, false
	}
	return all[i], true
}
