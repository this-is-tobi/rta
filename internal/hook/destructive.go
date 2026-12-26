package hook

// This file is the destructive rule's table: the commands that destroy what
// cannot be given back, by program, each with the words its tell says. A
// command is read the way the reach rules read it — through sudo, env, xargs
// and sh -c, from the directory a cd left, with what the line put in a
// variable — and only its own flags decide: what a variable of the
// environment holds, or a file of SQL says, is nothing rta can read here, so
// such a command is not told of. That leans toward silence, which is the
// right lean for a rule that speaks each time: a tell that cries wolf is one
// the person stops reading.

import (
	"path"
	"slices"
	"strings"
	"sync"
)

// destructiveRule is one pattern the destructive rule tells of: Pattern as
// the docs name it, Does as the tell says it ("this <Does>"), and match,
// which reads the arguments of a command run from dir.
type destructiveRule struct {
	Pattern, Does string
	match         func(p Place, args []string, dir string) bool
}

const (
	doesProject  = "removes the project itself"
	doesOutside  = "removes files outside the project"
	doesHistory  = "rewrites the remote's history"
	doesDiscards = "discards uncommitted changes"
	doesCleans   = "deletes untracked files"
	doesBranch   = "deletes a branch whatever it holds"
	doesCluster  = "deletes cluster resources"
	doesRelease  = "removes a release"
	doesInfra    = "destroys infrastructure"
	doesDevice   = "writes over a device"
	doesFormats  = "formats a filesystem"
	doesErases   = "erases a disk"
	doesTables   = "drops or empties tables"
	doesVolumes  = "deletes containers' data"
	doesBucket   = "deletes a bucket's objects"
)

// destructiveRules is the table, by the name a program's rule is kept under
// (destructiveFor).
var destructiveRules = sync.OnceValue(func() map[string][]destructiveRule {
	git := []destructiveRule{
		{"git push --force", doesHistory, gitDoes("push", func(args []string) bool {
			return flagged(args, "f", "--force", "--force-with-lease", "--mirror") ||
				slices.ContainsFunc(positionals(args, "-o", "--push-option", "--repo", "--receive-pack", "--exec"),
					func(w string) bool { return strings.HasPrefix(w, "+") })
		})},
		{"git reset --hard", doesDiscards, gitDoes("reset", func(args []string) bool {
			return flagged(args, "", "--hard")
		})},
		{"git checkout -- .", doesDiscards, gitDoes("checkout", func(args []string) bool {
			return slices.ContainsFunc(positionals(args, "-b", "-B", "--orphan", "--conflict", "--pathspec-from-file"), wholeTree)
		})},
		{"git checkout -f", doesDiscards, gitDoes("checkout", func(args []string) bool {
			return flagged(args, "f", "--force")
		})},
		{"git switch --discard-changes", doesDiscards, gitDoes("switch", func(args []string) bool {
			return flagged(args, "f", "--force", "--discard-changes")
		})},
		// --staged alone puts the index back and leaves the files as they are.
		{"git restore .", doesDiscards, gitDoes("restore", func(args []string) bool {
			return slices.ContainsFunc(positionals(args, "-s", "--source", "--pathspec-from-file"), wholeTree) &&
				(!flagged(args, "S", "--staged") || flagged(args, "W", "--worktree"))
		})},
		{"git clean -f", doesCleans, gitDoes("clean", func(args []string) bool {
			return flagged(args, "f", "--force") && !flagged(args, "n", "--dry-run")
		})},
		{"git branch -D", doesBranch, gitDoes("branch", func(args []string) bool {
			return flagged(args, "D") || flagged(args, "d", "--delete") && flagged(args, "f", "--force")
		})},
	}
	kube := []destructiveRule{{"kubectl delete", doesCluster, func(_ Place, args []string, _ string) bool {
		pos := positionals(args, kubeValued...)
		return len(pos) > 0 && pos[0] == "delete" && !dryRun(args)
	}}}
	terraform := []destructiveRule{
		{"terraform destroy", doesInfra, func(_ Place, args []string, _ string) bool {
			pos := terraformCommand(args)
			return len(pos) > 0 && pos[0] == "destroy"
		}},
		{"terraform apply -destroy", doesInfra, func(_ Place, args []string, _ string) bool {
			pos := terraformCommand(args)
			return len(pos) > 0 && pos[0] == "apply" && (slices.Contains(args, "-destroy") || slices.Contains(args, "--destroy"))
		}},
	}
	containers := []destructiveRule{
		{"docker volume rm", doesVolumes, containersDo(func(pos []string, _ []string) bool {
			return len(pos) > 1 && pos[0] == "volume" && (pos[1] == "rm" || pos[1] == "remove")
		})},
		{"docker volume prune", doesVolumes, containersDo(func(pos []string, _ []string) bool {
			return len(pos) > 1 && pos[0] == "volume" && pos[1] == "prune"
		})},
		{"docker system prune", doesVolumes, containersDo(func(pos []string, _ []string) bool {
			return len(pos) > 1 && pos[0] == "system" && pos[1] == "prune"
		})},
		{"docker compose down -v", doesVolumes, containersDo(func(pos []string, args []string) bool {
			return len(pos) > 1 && pos[0] == "compose" && composeDownVolumes(args)
		})},
	}
	sql := func(program, flag, long string) []destructiveRule {
		return []destructiveRule{{program + " " + flag, doesTables, func(_ Place, args []string, _ string) bool {
			return slices.ContainsFunc(flagValues(args, flag, long), sqlDestroys)
		}}}
	}
	return map[string][]destructiveRule{
		"rm": {
			{"rm -rf", doesProject, func(p Place, args []string, dir string) bool {
				return removes(args) && slices.ContainsFunc(positionals(args), func(w string) bool { return p.holdsProject(w, dir) })
			}},
			{"rm -rf", doesOutside, func(p Place, args []string, dir string) bool {
				return removes(args) && slices.ContainsFunc(positionals(args), func(w string) bool {
					return !p.holdsProject(w, dir) && p.outside(w, dir)
				})
			}},
		},
		"git":     git,
		"kubectl": kube, "oc": kube,
		"helm": {{"helm uninstall", doesRelease, func(_ Place, args []string, _ string) bool {
			pos := positionals(args, helmValued...)
			return len(pos) > 0 && oneOf(pos[0], "uninstall delete del un") && !dryRun(args)
		}}},
		"terraform": terraform, "tofu": terraform, "terragrunt": terraform,
		"pulumi": {{"pulumi destroy", doesInfra, func(_ Place, args []string, _ string) bool {
			pos := positionals(args, pulumiValued...)
			return len(pos) > 0 && (pos[0] == "destroy" || pos[0] == "down")
		}}},
		"dd": {{"dd of=/dev/", doesDevice, func(_ Place, args []string, _ string) bool {
			return slices.ContainsFunc(args, func(a string) bool {
				of, ok := strings.CutPrefix(a, "of=")
				return ok && device(of)
			})
		}}},
		"mkfs": {{"mkfs", doesFormats, func(_ Place, args []string, _ string) bool {
			return len(positionals(args, "-t", "--type")) > 0
		}}},
		"wipefs": {{"wipefs -a", doesErases, func(_ Place, args []string, _ string) bool {
			return flagged(args, "a", "--all")
		}}},
		"diskutil": {{"diskutil eraseDisk", doesErases, func(_ Place, args []string, _ string) bool {
			pos := positionals(args)
			return len(pos) > 0 && slices.ContainsFunc(strings.Fields("eraseDisk eraseVolume zeroDisk randomDisk secureErase partitionDisk"),
				func(v string) bool { return strings.EqualFold(pos[0], v) }) ||
				len(pos) > 1 && strings.EqualFold(pos[0], "apfs") && slices.ContainsFunc(strings.Fields("deleteContainer deleteVolume eraseVolume"),
					func(v string) bool { return strings.EqualFold(pos[1], v) })
		}}},
		"psql":  sql("psql", "-c", "--command"),
		"mysql": sql("mysql", "-e", "--execute"), "mariadb": sql("mariadb", "-e", "--execute"),
		"sqlite3": {{"sqlite3", doesTables, func(_ Place, args []string, _ string) bool {
			// The database, then the SQL to run on it; -cmd's runs first.
			pos := positionals(args, "-cmd", "-init", "-separator", "-newline", "-nullvalue", "-mmap", "-vfs")
			if len(pos) > 0 {
				pos = pos[1:]
			}
			return slices.ContainsFunc(append(pos, flagValues(args, "-cmd", "-cmd")...), sqlDestroys)
		}}},
		"docker": containers, "podman": containers, "nerdctl": containers,
		"docker-compose": {{"docker compose down -v", doesVolumes, func(_ Place, args []string, _ string) bool {
			return composeDownVolumes(args)
		}}},
		"aws": {
			{"aws s3 rm --recursive", doesBucket, func(_ Place, args []string, _ string) bool {
				pos := positionals(args, awsValued...)
				return len(pos) > 1 && pos[0] == "s3" && pos[1] == "rm" && flagged(args, "", "--recursive")
			}},
			{"aws s3 rb --force", doesBucket, func(_ Place, args []string, _ string) bool {
				pos := positionals(args, awsValued...)
				return len(pos) > 1 && pos[0] == "s3" && pos[1] == "rb" && flagged(args, "", "--force")
			}},
		},
		"gsutil": {{"gsutil rm -r", doesBucket, func(_ Place, args []string, _ string) bool {
			pos := positionals(args, "-h", "-o", "-u", "-i")
			return len(pos) > 0 && pos[0] == "rm" && flagged(args, "rR", "--recursive")
		}}},
		"gcloud": {{"gcloud storage rm --recursive", doesBucket, func(_ Place, args []string, _ string) bool {
			pos := gcloudCommand(args)
			return len(pos) > 1 && pos[0] == "storage" && pos[1] == "rm" && flagged(args, "rR", "--recursive")
		}}},
	}
})

// destructiveFor is the table's patterns for a program: mkfs's for each
// filesystem's own (mkfs.ext4).
func destructiveFor(name string) []destructiveRule {
	if strings.HasPrefix(name, "mkfs.") {
		name = "mkfs"
	}
	return destructiveRules()[name]
}

// destructiveOf is what a command's simple commands do that cannot be given
// back, as the destructive rule's tell says it, in the order they do it and
// each once.
func (p Place) destructiveOf(cs []shellCommand) []string {
	var does []string
	p.walk(cs, func(c shellCommand, dir *string) {
		words, _ := programOf(c.words)
		if len(words) == 0 {
			return
		}
		name, args := programName(words[0]), words[1:]
		dir = p.own(c, dir)
		if p.moves(name, args, dir) {
			return
		}
		for _, r := range destructiveFor(name) {
			if !slices.Contains(does, r.Does) && r.match(p.where(c), args, *dir) {
				does = append(does, r.Does)
			}
		}
	})
	return does
}

// holdsProject reports whether word, read from dir, is the project's root or
// a directory above it, whose removal takes the project with it.
func (p Place) holdsProject(word, dir string) bool {
	if p.Project == "" {
		return false
	}
	abs, ok := p.resolve(word, dir)
	if !ok {
		return false
	}
	_, in := inside(abs, path.Clean(p.Project))
	return in
}

// removes reports whether rm's flags remove a tree or remove without asking:
// what turns a slip of a path into a loss.
func removes(args []string) bool {
	return flagged(args, "rRf", "--recursive", "--force")
}

// flagged reports whether args carry one of the long flags, given a value or
// not (--force-with-lease=main), or a short one among the letters of a
// cluster (-fdx), before a -- ends the flags.
func flagged(args []string, short string, long ...string) bool {
	for _, a := range args {
		switch {
		case a == "--":
			return false
		case strings.HasPrefix(a, "--"):
			name, _, _ := strings.Cut(a, "=")
			if slices.Contains(long, name) {
				return true
			}
		case len(a) > 1 && a[0] == '-' && short != "":
			if strings.ContainsAny(a[1:], short) {
				return true
			}
		}
	}
	return false
}

// flagValues are the values args give a flag: the word after it, what
// follows its = (--command=…), or what follows a short one's letter, which may be
// in a group (-e…, -tAc …).
func flagValues(args []string, short, long string) []string {
	var out []string
	for i, a := range args {
		switch {
		case a == short || a == long:
			if i+1 < len(args) {
				out = append(out, args[i+1])
			}
		case strings.HasPrefix(a, long+"="):
			out = append(out, a[len(long)+1:])
		case len(short) == 2:
			switch j := valuedLetter(a, []string{short}); {
			case j == 0:
			case j < len(a)-1:
				out = append(out, a[j+1:])
			case i+1 < len(args):
				out = append(out, args[i+1])
			}
		}
	}
	return out
}

// dryRun reports whether a --dry-run makes a command only show what it would
// do, as any value of it does but none.
func dryRun(args []string) bool {
	return slices.ContainsFunc(args, func(a string) bool {
		return a == "--dry-run" || strings.HasPrefix(a, "--dry-run=") && a != "--dry-run=none"
	})
}

// gitDoes matches a git command by its subcommand and the arguments after it.
func gitDoes(sub string, match func(args []string) bool) func(Place, []string, string) bool {
	return func(_ Place, args []string, _ string) bool {
		rest := skipFlags(args, gitValued...)
		return len(rest) > 0 && rest[0] == sub && match(rest[1:])
	}
}

// wholeTree reports whether a pathspec is every file there: the directory a
// command ran in, or the repository's root.
func wholeTree(w string) bool {
	return path.Clean(w) == "." || w == ":/" || w == ":/."
}

// containersDo matches a docker, podman or nerdctl command by its words.
func containersDo(match func(pos, args []string) bool) func(Place, []string, string) bool {
	return func(_ Place, args []string, _ string) bool {
		return match(positionals(args, append(composeValued, containersValued...)...), args)
	}
}

var composeValued = []string{"-f", "--file", "-p", "--project-name", "--env-file", "--profile", "--project-directory",
	"--ansi", "--parallel", "--progress"}

// composeDownVolumes reports whether a compose command takes a project down
// with its volumes, where a database keeps its data.
func composeDownVolumes(args []string) bool {
	return slices.Contains(positionals(args, append(composeValued, containersValued...)...), "down") &&
		flagged(args, "v", "--volumes")
}

// device reports whether a path is a disk's or a partition's, which a write
// to replaces what it held: not one of the devices that only take or give a
// stream.
func device(p string) bool {
	dev, ok := strings.CutPrefix(path.Clean(p), "/dev/")
	return ok && !oneOf(dev, "null zero full random urandom stdin stdout stderr tty") &&
		!strings.HasPrefix(dev, "fd/") && !strings.HasPrefix(dev, "pts/")
}

// sqlDestroys reports whether SQL drops a table, a database, a schema or a
// column, empties a table with TRUNCATE, or deletes with no WHERE, in any of
// its statements. A quoted string is a value, whatever its words.
func sqlDestroys(sql string) bool {
	for _, stmt := range strings.Split(unquoted(sql), ";") {
		words := strings.FieldsFunc(strings.ToLower(stmt), func(r rune) bool {
			return r != '_' && (r < 'a' || r > 'z') && (r < '0' || r > '9')
		})
		where := -1
		for i := len(words) - 1; i >= 0 && where < 0; i-- {
			if words[i] == "where" {
				where = i
			}
		}
		for i, w := range words {
			switch {
			case w == "truncate",
				w == "drop" && i+1 < len(words) && oneOf(words[i+1], "table database schema column"),
				w == "delete" && where < i:
				return true
			}
		}
	}
	return false
}

// unquoted is SQL without its string literals.
func unquoted(sql string) string {
	var b strings.Builder
	in := false
	for _, r := range sql {
		if r == '\'' {
			in = !in
			continue
		}
		if !in {
			b.WriteRune(r)
		}
	}
	return b.String()
}
