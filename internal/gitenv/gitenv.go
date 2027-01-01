// Package gitenv holds the variables that take a git away from the repository it is
// told to act on.
//
// git exports them to what it starts, a hook or the command of `git rebase --exec`, and
// each is right for the repository that hook is for. They go before -C and before the
// directory git is run in, so a git started on another repository from there has to be
// started without them: rta's own on a plugin index, and a test's on its fixture.
package gitenv

import (
	"slices"
	"strings"
)

// Elsewhere are the variables a git run on a repository of rta's own is started without.
//
// The first lines are what git calls local to a repository (`git rev-parse
// --local-env-vars`) and drops itself on its way into another one, a submodule or a
// remote on the same disk. GIT_CONFIG_COUNT is in git's list and not in this one, as it
// stays when git goes into a submodule: it is how a person without a configuration file,
// in a container or on CI, gives git the proxy, the credential helper and the certificate
// that reach a server. It is read before the -c of a command, so it overrides none of
// rta's. GIT_CONFIG_PARAMETERS looks the same and is the -c of one git command, written
// down for what that command starts.
//
// Then what git does not list, and is about one repository all the same: the namespace
// its refs are read in, the directory inside it a command was given in, the tree its
// attributes come from, and the quarantine of a push it is receiving, under which git
// moves no ref of any repository.
//
// GIT_ALLOW_PROTOCOL goes because git reads it instead of every protocol.<name>.allow,
// the -c of a command included, so a list that names ext makes an address a command
// again. GIT_TEMPLATE_DIR goes because its files are copied into a clone, hooks among
// them, and git runs those there.
//
// What a person sets for git to reach a server stays: GIT_SSH_COMMAND, GIT_ASKPASS,
// GIT_SSL_*, GIT_CONFIG_GLOBAL and the like. So do two that could be taken for the kind
// above. GIT_EXEC_PATH is where a git that was moved after it was built finds the program
// that speaks https, and it chooses no more than the PATH that git itself was found on.
// GIT_PROTOCOL_FROM_USER only ever refuses more than git does without it.
var Elsewhere = []string{
	"GIT_DIR", "GIT_WORK_TREE", "GIT_IMPLICIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR",
	"GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_SHALLOW_FILE", "GIT_GRAFT_FILE",
	"GIT_NO_REPLACE_OBJECTS", "GIT_REPLACE_REF_BASE", "GIT_PREFIX", "GIT_INTERNAL_SUPER_PREFIX",
	"GIT_CONFIG", "GIT_CONFIG_PARAMETERS",
	"GIT_NAMESPACE", "GIT_ATTR_SOURCE", "GIT_QUARANTINE_PATH",
	"GIT_ALLOW_PROTOCOL", "GIT_TEMPLATE_DIR",
}

// Without is environ less the variables of Elsewhere, in a slice of its own.
func Without(environ []string) []string {
	kept := make([]string, 0, len(environ))
	for _, entry := range environ {
		if name, _, _ := strings.Cut(entry, "="); !slices.Contains(Elsewhere, name) {
			kept = append(kept, entry)
		}
	}
	return kept
}
