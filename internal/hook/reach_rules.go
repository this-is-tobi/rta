package hook

// The rules a shell command and an MCP tool are judged by (ReachOf): which
// programs read from outside, which print a secret, which act out of the
// project, by their name and the words after it. The page on what the AI CLIs
// did lists what this holds (docs/30-boundary/42-what-your-ai-clis-did.md),
// and a test holds the two to each other.
//
// **Read from the words, never from what they print.** `curl` is untrusted
// input whatever its address, and outbound with a body, whatever is in it; a
// cloud CLI is outbound when its operation's verb is one that creates,
// changes, starts or sends. A program with no rule here is judged by its
// arguments alone: a file a credential is kept in, a write out of the
// project.

import (
	"slices"
	"strings"
	"sync"
	"unicode"

	"github.com/this-is-tobi/rta/internal/credname"
)

type rule func(args []string) Reach

// programRules are the rules by program name: built once, on the first
// judgement, since the hook receiver that imports this package starts for
// every event a CLI has, and most are no command.
var programRules = sync.OnceValue(func() map[string]rule {
	rules := map[string]rule{
		// The network, and the forges' text: written by somebody else.
		"curl": curl, "wget": wget, "http": httpie, "https": httpie, "xh": httpie, "xhs": httpie,
		"gh": gh, "glab": glab, "git": git,

		// Copies by where they go: to another machine they reach out.
		"rsync": toRemote("-e", "--rsh", "--exclude", "--include", "--filter", "-f", "--files-from", "--exclude-from",
			"--include-from", "--log-file", "--password-file", "--port", "-T", "--temp-dir", "--chmod", "--chown", "--timeout",
			"--bwlimit", "--backup-dir", "--suffix", "--compare-dest", "--copy-dest", "--link-dest", "-M", "--remote-option"),
		"scp":    toRemote("-P", "-i", "-o", "-F", "-c", "-l", "-J", "-S", "-D", "-X"),
		"rclone": rclone,

		// Clusters, infrastructure and clouds: what changes them.
		"kubectl": kubectl, "oc": kubectl,
		"helm":      verb(Outbound, helmValued, "push install upgrade uninstall delete rollback"),
		"terraform": terraform, "tofu": terraform, "terragrunt": terraform,
		"pulumi": verb(Outbound, pulumiValued, "up destroy import"),
		"aws":    aws, "gcloud": gcloud, "az": az, "gsutil": gsutil, "s3cmd": s3cmd, "azcopy": azcopy,

		// Packages, images, releases and deployments: what publishes one.
		"npm": verb(Outbound, nil, "publish unpublish"), "pnpm": verb(Outbound, nil, "publish"),
		"bun": verb(Outbound, nil, "publish"), "cargo": verb(Outbound, nil, "publish"),
		"poetry": verb(Outbound, nil, "publish"), "uv": verb(Outbound, nil, "publish"),
		"hatch": verb(Outbound, nil, "publish"), "flit": verb(Outbound, nil, "publish"),
		"yarn": yarn, "twine": verb(Outbound, nil, "upload"), "gem": verb(Outbound, nil, "push"),
		"dotnet": dotnet, "mvn": maven, "gradle": gradle, "gradlew": gradle,
		"docker": containers, "podman": containers, "nerdctl": containers,
		"buildah":    verb(Outbound, nil, "push"),
		"crane":      verb(Outbound, nil, "push copy cp append mutate tag delete"),
		"skopeo":     verb(Outbound, nil, "copy delete sync"),
		"oras":       verb(Outbound, nil, "push attach copy cp tag"),
		"goreleaser": verb(Outbound, nil, "release publish"),
		"ko":         verb(Outbound, nil, "build publish apply create resolve"),
		"netlify":    verb(Outbound, nil, "deploy"), "fly": verb(Outbound, nil, "deploy"), "flyctl": verb(Outbound, nil, "deploy"),
		"firebase": verb(Outbound, nil, "deploy"), "wrangler": verb(Outbound, nil, "deploy publish"),
		"serverless": verb(Outbound, nil, "deploy remove"), "sls": verb(Outbound, nil, "deploy remove"),
		"cdk": verb(Outbound, nil, "deploy destroy"), "sam": verb(Outbound, nil, "deploy delete"),
		"vercel": vercel,

		// Stores of secrets, and what prints the environment.
		"vault": vault, "op": onePassword, "pass": pass, "gopass": pass,
		"bw":       verb(Secret, nil, "get list export"),
		"security": verb(Secret, nil, "find-generic-password find-internet-password dump-keychain"),
		"sops":     decrypts("decrypt"), "age": decrypts(""), "rage": decrypts(""), "gpg": gpg, "gpg2": gpg,
		"ansible-vault": verb(Secret, nil, "view decrypt edit"),
		"secret-tool":   verb(Secret, nil, "lookup search"),
		"lpass":         verb(Secret, nil, "show export"),
		"keepassxc-cli": verb(Secret, nil, "show clip export"),
		"doppler":       doppler, "infisical": infisical, "rta": rtaCLI,
		"printenv": printenv, "export": exportDump, "set": setDump, "declare": declareDump, "typeset": declareDump,
		"readonly": printsNamed, "local": printsNamed,
		"tmux": tmux, "launchctl": launchctl, "systemctl": verb(Secret, []string{"-H", "-M", "-p", "-t"}, "show-environment"),
	}
	// Sockets and terminals: they read what the other end sends, and send.
	for _, n := range []string{"nc", "ncat", "netcat", "socat", "telnet", "websocat", "wscat", "ztcp"} {
		rules[n] = always(Untrusted | Outbound)
	}
	rules["openssl"] = openssl
	rules["awk"], rules["gawk"] = awk, awk
	// Another machine's shell, a file server, the mail.
	for _, n := range []string{"ssh", "mosh", "sftp", "ftp", "lftp", "tftp", "mail", "mailx", "sendmail", "mutt"} {
		rules[n] = always(Outbound)
	}
	// Browsers and downloaders.
	for _, n := range []string{"lynx", "w3m", "links", "elinks", "aria2c"} {
		rules[n] = always(Untrusted)
	}
	return rules
})

// mcpReadVerbs lead an MCP tool's name that reads: the first of these or of
// mcpActVerbs among its words decides, so list_merge_requests reads and
// pods_delete acts.
const mcpReadVerbs = "get list search read fetch find query describe show view lookup count check download " +
	"browse navigate snapshot screenshot wait resolve inspect status info explain analyze summarize diff " +
	"compare validate preview hover"

// mcpActVerbs lead an MCP tool's name that creates, sends or changes
// something.
const mcpActVerbs = "create update delete remove add post send reply push merge publish comment upload share " +
	"invite fork transfer close reopen approve assign submit deploy trigger dispatch rerun retry cancel put " +
	"patch append insert set move rename archive fill type write edit modify save commit run execute exec " +
	"evaluate click press drag drop install uninstall enable disable start stop restart kill scale apply " +
	"destroy revoke grant lock unlock label tag react star unstar subscribe unsubscribe request mark"

// cloudVerbs begin a cloud CLI's operation that changes something: aws
// ec2 run-instances, gcloud run deploy, az group create.
const cloudVerbs = "create delete put update modify attach detach terminate run start stop reboot invoke " +
	"publish send upload copy import restore register deregister associate disassociate enable disable tag " +
	"untag set add remove revoke authorize grant deploy apply patch cancel ssh scp"

// mcpRevealVerbs and mcpSecretNouns, both in an MCP tool's name, say it hands
// a credential over: get_secret_value, read_secret. A tool that lists secrets
// hands over their names, and one that creates a secret is handed its value;
// one that makes a token or a password hands that back (mcpMintVerbs:
// create_api_key, generate_password).
const (
	mcpRevealVerbs = "get read fetch show reveal view export decrypt access retrieve print"
	mcpMintVerbs   = "create generate"
	mcpSecretNouns = "secret secrets password passwords passwd passphrase token tokens credential credentials apikey"
)

// mcpReach is whether another MCP server's tool acts out of the session, by
// the verb its name leads with, and whether it hands over a credential.
func mcpReach(subject string) Reach {
	_, tool, ok := strings.Cut(subject, "/")
	if !ok {
		return 0
	}
	words := nameWords(tool)
	has := func(list string) bool {
		return slices.ContainsFunc(words, func(w string) bool { return oneOf(w, list) })
	}
	var noun, minted bool
	for i, w := range words {
		// api_key is one noun in two words.
		if i+1 < len(words) && oneOf(w+words[i+1], mcpSecretNouns) {
			w += words[i+1]
		}
		if oneOf(w, mcpSecretNouns) {
			noun = true
			minted = minted || w != "secret" && w != "secrets"
		}
	}
	var r Reach
	if noun && has(mcpRevealVerbs) || minted && has(mcpMintVerbs) {
		r = Secret
	}
	for _, w := range words {
		switch {
		case oneOf(w, mcpReadVerbs):
			return r
		case oneOf(w, mcpActVerbs):
			return r | Outbound
		}
	}
	return r
}

// nameWords are a tool name's words in lower case: create_issue, createIssue
// and create-issue are create and issue.
func nameWords(name string) []string {
	var words []string
	var b strings.Builder
	flush := func() {
		if b.Len() > 0 {
			words = append(words, b.String())
			b.Reset()
		}
	}
	lower := false
	for _, r := range name {
		switch {
		case unicode.IsUpper(r):
			if lower {
				flush()
			}
			b.WriteRune(unicode.ToLower(r))
			lower = false
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
			lower = true
		default:
			flush()
			lower = false
		}
	}
	flush()
	return words
}

// oneOf reports whether word is one of the space-separated words of list.
func oneOf(word, list string) bool {
	for word != "" && list != "" {
		var w string
		w, list, _ = strings.Cut(list, " ")
		if w == word {
			return true
		}
	}
	return false
}

func always(leg Reach) rule { return func([]string) Reach { return leg } }

// verb is a rule that a program's first argument decides: leg when it is one
// of verbs. valued are the flags before it that take the word after them.
func verb(leg Reach, valued []string, verbs string) rule {
	return func(args []string) Reach {
		if pos := positionals(args, valued...); len(pos) > 0 && oneOf(pos[0], verbs) {
			return leg
		}
		return 0
	}
}

// tests is a program that tests whether a variable is set or a file is there,
// and uses neither: test -n "$GITHUB_TOKEN".
func tests(name string) bool {
	switch name {
	case "test", "[", "[[", ":":
		return true
	}
	return false
}

// namesOnly is a program that looks at a file's name, its size or its mode,
// and not what it holds, or destroys that unread: naming a key's file to it
// reads no secret.
func namesOnly(name string, args []string) bool {
	switch name {
	case "git":
		return oneOf(wordAt(skipFlags(args, gitValued...), 0), "check-ignore check-attr rm status branch switch push fetch pull merge cherry-pick revert remote")
	case "ls", "stat", "test", "[", "[[", "file", "find", "fd", "du", "wc", "which", "type", "realpath",
		"readlink", "dirname", "basename", "echo", "printf", "touch", "mkdir", "rmdir", "rm", "shred", "truncate",
		"chmod", "chown", "chgrp", "cd", "pushd", "popd", "tree", "exa", "eza", "lsd":
		return true
	}
	return false
}

// opened is args with "" for each that names no file the program name opens: text it
// is given to look for, to run or to write down, and what it is told to leave out.
//
// Only what is sure is taken away, since a file taken for a text is a secret not
// seen: of a flag that is not known here, the word after it is as likely a value as
// not, and what may then be the text stays and is judged as a file.
func opened(name string, args []string) []string {
	unread, rest := excluded(name, args), args
	switch name {
	case "git":
		name, rest = gitCommand(name, args)
	case "yq":
		if oneOf(wordAt(args, 0), "e eval ea eval-all") {
			rest = args[1:]
		}
	}
	if w, ok := wordings()[name]; ok {
		for _, i := range w.texts(rest) {
			unread = append(unread, len(args)-len(rest)+i)
		}
	}
	named := func(string) (string, bool) { return "", false }
	if strings.HasPrefix(name, "git ") {
		named = inRevision
	}
	if len(unread) == 0 && !slices.ContainsFunc(rest, func(a string) bool { _, ok := named(a); return ok }) {
		return args
	}
	args = slices.Clone(args)
	for _, i := range unread {
		if i < len(args) {
			args[i] = ""
		}
	}
	for i, a := range args {
		if file, ok := named(a); ok {
			args[i] = file
		}
	}
	return args
}

// gitCommand is name and args, or for a git what it is told to do, as "git grep", and the
// words after that.
func gitCommand(name string, args []string) (string, []string) {
	if name != "git" {
		return name, args
	}
	rest := skipFlags(args, gitValued...)
	return name + " " + wordAt(rest, 0), rest[min(1, len(rest)):]
}

// inRevision is the file of a HEAD~2:web/.env, which git reads out of a commit, and
// whether word is one.
func inRevision(word string) (string, bool) {
	_, file, ok := strings.Cut(word, ":")
	return file, ok && file != "" && !strings.HasPrefix(file, "//") && !strings.HasPrefix(word, "-")
}

// wording is how a program is given text: whether its first word that is no flag is one,
// and by which flags. One of those, or one that takes the place of the text, as a grep's
// -f does, leaves that first word to be a file. The rest take a word after them, or two.
//
// filter, where there is one, says of that first word whether it is a text, for a program
// that takes a file in its place.
type wording struct {
	first                  bool
	filter                 func(args []string, word string) bool
	text, instead          []string
	valued, takesTwo, both []string
}

var wordings = sync.OnceValue(func() map[string]wording {
	of := func(first bool, text, instead, valued, takesTwo string) wording {
		w := wording{first: first, text: strings.Fields(text), instead: strings.Fields(instead), valued: strings.Fields(valued), takesTwo: strings.Fields(takesTwo)}
		w.both = slices.Concat(w.text, w.instead, w.valued)
		return w
	}
	const context = " -m --max-count -A --after-context -B --before-context -C"
	grep := of(true, "-e --regexp", "-f --file", "-d -D --include --exclude --exclude-dir --exclude-from --label"+context, "")
	// How many lines ag shows around one may be left out, so what follows -C may be the pattern.
	ag := of(true, "--match", "-f -g", "-G --ignore --ignore-dir -m --max-count --depth", "")
	// What yq makes of a word is told by the word: a filter, or a file where it is given
	// none, of which it then says all there is.
	yq := func(w wording) wording { w.filter = yqFilter; return w }
	jq := of(true, "--expression", "-f --from-file", "-L --library-path --indent -o --output-format -p --input-format -I", "--arg --argjson --slurpfile --rawfile")
	log := of(false, "-S -G --grep --author --committer --format --pretty", "", "-n -L -O -U", "")
	written := of(false, "-m --message", "", "-F -C -c -t -u -S", "")
	forge := of(false, "-t --title -b --body -n --notes -m --message --subject --desc --description -q --jq", "", "-F -f -R -H -X", "")
	return map[string]wording{
		"grep": grep, "egrep": grep, "fgrep": grep, "zgrep": grep, "git grep": grep, "ag": ag, "ack": ag,
		"rg": of(true, "-e --regexp", "-f --file --files", "-g --glob --iglob -t --type -T --type-not --context -j --threads -r --replace -M --max-columns "+
			"-d --max-depth --sort --sortr -E --encoding --ignore-file --max-filesize --engine --pre --pre-glob"+context, ""),
		"jq": jq, "gojq": jq, "jaq": jq, "yq": yq(jq),
		"git log": log, "git show": log, "git diff": log, "git shortlog": log,
		"git commit": written, "git tag": written, "git checkout": of(false, "-b -B --orphan", "", "", ""),
		"gh": forge, "glab": forge,
	}
})

// texts is where in args the texts are. An index may be past the end: a flag may stand
// there without its value.
func (w wording) texts(args []string) (at []int) {
	first, given := -1, false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			if first < 0 {
				first = i + 1
			}
			break
		}
		if len(a) < 2 || a[0] != '-' {
			if first < 0 {
				first = i
			}
			continue
		}
		flag, _, _ := strings.Cut(a, "=")
		if letter := valuedLetter(a, w.both); letter > 0 {
			flag = "-" + a[letter:letter+1]
		}
		takes := takesNext(a, w.both)
		if slices.Contains(w.text, flag) {
			if at = append(at, i); takes {
				at = append(at, i+1)
			}
		}
		// A long flag may be cut short: --reg=x is --regexp=x.
		short := func(f string) bool { return f == flag || len(flag) > 2 && strings.HasPrefix(f, flag) }
		given = given || slices.ContainsFunc(w.text, short) || slices.ContainsFunc(w.instead, short)
		if takes {
			i++
		}
		if slices.Contains(w.takesTwo, flag) {
			i += 2
		}
	}
	if w.first && !given && first >= 0 && (w.filter == nil || w.filter(args, wordAt(args, first))) {
		at = append(at, first)
	}
	return at
}

// yqFilter is whether word, the first of args, a yq's, is what it looks for and not
// the file it looks in: one that begins with a . as a key does, or that has a mark of the
// language in it. A .env is a key, but for a yq that is told to read variables.
func yqFilter(args []string, word string) bool {
	if strings.HasPrefix(word, ".env") && slices.ContainsFunc(flagValues(args, "-p", "--input-format"), func(f string) bool { return f == "p" || f == "props" }) {
		return false
	}
	if strings.HasPrefix(word, ".") {
		return !strings.HasPrefix(word, "./") && !strings.HasPrefix(word, "../")
	}
	return strings.ContainsAny(word, "()[]{}|\"$*=, ")
}

// excluded is where in args are the names that a program is told to leave out. One that
// is a word of its own is only so to a program that is known to take it: a cat given
// `--exclude .env` may well read it.
func excluded(name string, args []string) (at []int) {
	takes := oneOf(name, "tar gtar bsdtar rsync rclone aws restic borg grep egrep fgrep zgrep")
	for i := 0; i < len(args); i++ {
		flag, value, joined := strings.Cut(args[i], "=")
		excludes := flag == "--exclude" || flag == "--exclude-dir"
		switch {
		case excludes && joined, strings.HasPrefix(value, "!"), negated(args[i]):
			at = append(at, i)
		case excludes && takes && i+1 < len(args):
			i++
			at = append(at, i)
		case name == "zip" && flag == "-x":
			for i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
				at = append(at, i)
			}
		}
	}
	return at
}

// negated is a pattern for the names to leave out: rg's `!*.pem`, and `-g!*.pem` with
// its flag, and git's `:!*.pem`.
func negated(word string) bool {
	return slices.ContainsFunc([]string{"!", "-g!", ":!", ":^", ":(exclude"}, func(not string) bool { return strings.HasPrefix(word, not) })
}

// writtenBy are the files a command writes by its arguments: a copy's
// destination, what rm removes or mkdir makes, tee's files, dd's of=.
func writtenBy(name string, args []string) []string {
	switch name {
	case "cp", "mv", "install", "ln":
		for i, a := range args {
			if (a == "-t" || a == "--target-directory") && i+1 < len(args) {
				return args[i+1 : i+2]
			}
			if dir, ok := strings.CutPrefix(a, "--target-directory="); ok {
				return []string{dir}
			}
		}
		if pos := positionals(args, "-S", "--suffix", "-m", "--mode", "-o", "--owner", "-g", "--group"); len(pos) > 1 {
			return pos[len(pos)-1:]
		}
	case "rm", "rmdir", "tee", "shred":
		return positionals(args)
	case "mkdir":
		return positionals(args, "-m", "--mode")
	case "touch":
		return positionals(args, "-t", "-d", "-r", "--date", "--reference")
	case "truncate":
		return positionals(args, "-s", "-r", "--size", "--reference")
	case "chmod", "chown", "chgrp":
		// The first is the mode or the owner.
		if pos := positionals(args, "--reference"); len(pos) > 1 {
			return pos[1:]
		}
	case "dd":
		for _, a := range args {
			if f, ok := strings.CutPrefix(a, "of="); ok {
				return []string{f}
			}
		}
	}
	return nil
}

// sends reports whether an HTTP method sends something: anything but a read.
func sends(method string) bool {
	switch strings.ToUpper(method) {
	case "", "GET", "HEAD", "OPTIONS":
		return false
	}
	return true
}

// curlValued are curl's short flags that take a value, which ends a group of
// them (-sSLo file).
const curlValued = "oHuAebcKmwxErYyzCDPQtTdFX"

// curl reads a page, and sends one with a body, a form, an upload or a method
// that writes.
func curl(args []string) Reach {
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			return Untrusted
		case strings.HasPrefix(a, "--"):
			name, method, given := strings.Cut(a[2:], "=")
			switch {
			case strings.HasPrefix(name, "data") || strings.HasPrefix(name, "form") || shortens(name, "upload-file", 2) || shortens(name, "json", 2):
				return Untrusted | Outbound
			case shortens(name, "request", 3):
				if !given && i+1 < len(args) {
					i++
					method = args[i]
				}
				if sends(method) {
					return Untrusted | Outbound
				}
			}
		case len(a) > 1 && a[0] == '-':
			for j := 1; j < len(a); j++ {
				c := a[j]
				if c == 'd' || c == 'F' || c == 'T' {
					return Untrusted | Outbound
				}
				if strings.IndexByte(curlValued, c) < 0 {
					continue
				}
				value := a[j+1:]
				if value == "" && i+1 < len(args) {
					i++
					value = args[i]
				}
				if c == 'X' && sends(value) {
					return Untrusted | Outbound
				}
				break
			}
		}
	}
	return Untrusted
}

// shortens is whether name, a long flag, is long or the start of it, which a program
// takes for all of it when no other of its own begins so: least is how much of it that is.
func shortens(name, long string, least int) bool {
	return len(name) >= least && strings.HasPrefix(long, name)
}

// wget reads a page, and sends one with a body or a method that writes.
func wget(args []string) Reach {
	for i, a := range args {
		name, value, given := strings.Cut(a, "=")
		switch {
		case strings.HasPrefix(name, "--post") || strings.HasPrefix(name, "--body"):
			return Untrusted | Outbound
		case shortens(name, "--method", len("--meth")):
			if !given && i+1 < len(args) {
				value = args[i+1]
			}
			if sends(value) {
				return Untrusted | Outbound
			}
		}
	}
	return Untrusted
}

// httpie reads a page, and sends one with a method that writes, a raw body or
// a data item after the address: name=value, name:=json, name@file.
func httpie(args []string) Reach {
	pos := positionals(args, "-a", "--auth", "-A", "--auth-type", "--session", "--session-read-only", "-o", "--output",
		"--proxy", "--cert", "--cert-key", "--timeout", "-p", "--print", "--pretty", "-s", "--style", "--verify")
	if slices.ContainsFunc(args, func(a string) bool { return a == "--raw" || strings.HasPrefix(a, "--raw=") }) {
		return Untrusted | Outbound
	}
	if len(pos) > 0 && oneOf(strings.ToUpper(pos[0]), "GET HEAD OPTIONS POST PUT PATCH DELETE") {
		if sends(pos[0]) {
			return Untrusted | Outbound
		}
		pos = pos[1:]
	}
	if len(pos) > 1 && slices.ContainsFunc(pos[1:], dataItem) {
		return Untrusted | Outbound
	}
	return Untrusted
}

// dataItem is an httpie request item that puts data in the body, and not a
// header (name:value) or a query parameter (name==value).
func dataItem(a string) bool {
	i := strings.IndexAny(a, ":=@")
	if i <= 0 {
		return false
	}
	for _, r := range a[:i] {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("_-.[]", r) {
			return false
		}
	}
	rest := a[i:]
	return !strings.HasPrefix(rest, "==") &&
		(strings.HasPrefix(rest, ":=") || strings.HasPrefix(rest, "=") || strings.HasPrefix(rest, "@"))
}

// apiWrites is whether a forge's api command writes: a method that sends, or
// a field or an input, which make it a POST.
func apiWrites(args []string) Reach {
	if told(args, "fF", "XHqtp", "--field", "--raw-field", "--input") || slices.ContainsFunc(flagValues(args, "-X", "--method"), sends) {
		return Outbound
	}
	return 0
}

// told reports whether args have one of the long flags, given a value or not, or
// one of letters: alone or in a group (gpg -qd), up to the first in it that is one of
// valued, whose value the rest of the group is.
func told(args []string, letters, valued string, long ...string) bool {
	for _, a := range args {
		switch {
		case a == "--":
			return false
		case strings.HasPrefix(a, "--"):
			name, value, _ := strings.Cut(a, "=")
			if value != "false" && slices.Contains(long, name) {
				return true
			}
		case len(a) > 1 && a[0] == '-':
			if i := strings.IndexAny(a[1:], letters+valued); i >= 0 && strings.IndexByte(letters, a[i+1]) >= 0 {
				return true
			}
		}
	}
	return false
}

// forge judges a forge CLI's command by its group and verb against what reads
// somebody else's text and what writes.
func forge(args []string, reads, writes func(group string) string) Reach {
	pos := positionals(args, "-R", "--repo")
	if len(pos) == 0 {
		return 0
	}
	group, verb := pos[0], ""
	if len(pos) > 1 {
		verb = pos[1]
	}
	switch {
	case group == "api":
		return Untrusted | apiWrites(args)
	case group == "search":
		return Untrusted
	case oneOf(verb, writes(group)):
		return Outbound
	case oneOf(verb, reads(group)):
		return Untrusted
	}
	return 0
}

func gh(args []string) Reach {
	if pos := positionals(args); len(pos) > 1 && pos[0] == "auth" &&
		(pos[1] == "token" || pos[1] == "status" && told(args, "t", "h", "--show-token") || pos[1] == "git-credential" && wordAt(pos, 2) == "get") {
		return Secret
	}
	return forge(args, func(group string) string {
		switch group {
		case "pr":
			return "view diff list checks status checkout"
		case "issue":
			return "view list status"
		case "run":
			return "view list watch"
		case "release":
			return "view download list"
		case "repo":
			return "view clone"
		case "gist":
			return "view clone list"
		case "workflow":
			return "view list"
		}
		return ""
	}, func(group string) string {
		switch group {
		case "pr":
			return "create merge comment edit close reopen review ready lock unlock"
		case "issue":
			return "create comment edit close reopen delete transfer lock unlock pin unpin develop"
		case "release":
			return "create upload edit delete delete-asset"
		case "repo":
			return "create delete edit fork rename archive unarchive sync"
		case "gist":
			return "create edit delete rename"
		case "workflow":
			return "run enable disable"
		case "run":
			return "rerun cancel delete"
		case "secret", "variable":
			return "set delete"
		case "label":
			return "create edit delete clone"
		case "cache":
			return "delete"
		}
		return ""
	})
}

func glab(args []string) Reach {
	if pos := positionals(args); len(pos) > 1 && pos[0] == "auth" && pos[1] == "status" && told(args, "t", "h", "--show-token") {
		return Secret
	}
	return forge(args, func(group string) string {
		switch group {
		case "mr":
			return "view diff list checkout"
		case "issue":
			return "view list"
		case "ci":
			return "view trace list status get"
		case "release":
			return "view download list"
		case "repo":
			return "view clone"
		}
		return ""
	}, func(group string) string {
		switch group {
		case "mr":
			return "create merge note update close reopen approve revoke rebase delete"
		case "issue":
			return "create note update close reopen delete subscribe"
		case "release":
			return "create upload delete"
		case "ci":
			return "run retry cancel trigger delete"
		case "variable":
			return "set update delete"
		case "label":
			return "create delete"
		case "repo":
			return "create delete fork archive transfer"
		}
		return ""
	})
}

// gitValued are git's own flags that take the word after them, before its
// command.
var gitValued = []string{"-C", "-c", "--git-dir", "--work-tree", "--namespace", "--exec-path", "--config-env"}

var (
	helmValued   = []string{"--kube-context", "-n", "--namespace", "--kubeconfig"}
	pulumiValued = []string{"-C", "--cwd", "-s", "--stack"}
)

// git sends with push and send-email, brings somebody else's repository in
// with clone, and prints a credential with credential fill.
func git(args []string) Reach {
	pos := positionals(args, gitValued...)
	if len(pos) == 0 {
		return 0
	}
	switch pos[0] {
	case "push", "send-email":
		return Outbound
	case "clone":
		return Untrusted
	case "credential":
		if len(pos) > 1 && pos[1] == "fill" {
			return Secret
		}
	}
	// What keeps them for it is a program of git's as well: git credential-store get.
	if strings.HasPrefix(pos[0], "credential-") && slices.Contains(pos[1:], "get") {
		return Secret
	}
	return 0
}

// remote is an rsync, scp or rclone location on another machine: host:path,
// rsync://, a configured remote's name:path.
func remote(arg string) bool {
	i := strings.IndexByte(arg, ':')
	return i > 0 && !strings.ContainsRune(arg[:i], '/')
}

// toRemote judges a copy by its destination: to another machine it reaches
// out; from one, it brings a file in, which is the copier's own.
func toRemote(valued ...string) rule {
	return func(args []string) Reach {
		if pos := positionals(args, valued...); len(pos) > 1 && remote(pos[len(pos)-1]) {
			return Outbound
		}
		return 0
	}
}

func rclone(args []string) Reach {
	pos := positionals(args, "--config", "--exclude", "--include", "--filter", "--files-from", "--transfers",
		"--checkers", "--log-file", "--bwlimit", "--max-age", "--min-age", "--max-size", "--min-size")
	if len(pos) < 2 || oneOf(pos[0], "ls lsd lsl lsf lsjson cat size check about config listremotes tree md5sum "+
		"sha1sum hashsum version ncdu mount serve help obscure authorize") {
		return 0
	}
	if remote(pos[len(pos)-1]) {
		return Outbound
	}
	return 0
}

var kubeValued = []string{"-n", "--namespace", "--context", "--kubeconfig", "--cluster", "--user", "-s", "--server",
	"--token", "--as", "--as-group", "--as-uid", "-l", "--selector", "-o", "--output", "-f", "--filename", "-c", "--container",
	"-v", "--v", "--vmodule", "--request-timeout", "--certificate-authority", "--client-certificate", "--client-key",
	"--tls-server-name", "--username", "--password", "--cache-dir", "--profile", "--profile-output", "--log-file", "--log-dir",
	"--log-flush-frequency", "--field-selector", "--sort-by", "--template", "--chunk-size", "-L", "--label-columns"}

// kubectl changes a cluster with the commands that write to it, and prints a
// secret with get on secrets.
func kubectl(args []string) Reach {
	pos := positionals(args, kubeValued...)
	if len(pos) == 0 {
		return 0
	}
	switch sub := pos[0]; {
	case sub == "create" && len(pos) > 1 && pos[1] == "token":
		return Secret | Outbound
	case sub == "config" && len(pos) > 1 && pos[1] == "view" && told(args, "", "", "--raw"),
		sub == "whoami" && told(args, "t", "", "--show-token"),
		sub == "extract" && slices.ContainsFunc(pos[1:], secretKind),
		(sub == "sa" || sub == "serviceaccounts") && len(pos) > 1 && oneOf(pos[1], "get-token new-token"),
		sub == "view-secret":
		return Secret
	case oneOf(sub, "apply delete create patch replace edit scale set label annotate taint cordon uncordon drain "+
		"exec cp run expose autoscale attach debug"):
		return Outbound
	case sub == "rollout" && len(pos) > 1 && oneOf(pos[1], "restart undo pause resume"),
		sub == "certificate" && len(pos) > 1 && oneOf(pos[1], "approve deny"):
		return Outbound
	case sub == "get":
		if slices.ContainsFunc(pos[1:], secretKind) || slices.ContainsFunc(flagValues(args, "--raw", "--raw"), secretPath) {
			return Secret
		}
	}
	return 0
}

// secretKind is whether word asks a cluster for secrets, among the kinds it is a list
// of: in any case, each alone, with its version and its group (secrets.v1.), or with
// the name of one (secret/x).
func secretKind(word string) bool {
	for kind := range strings.SplitSeq(strings.ToLower(word), ",") {
		if i := strings.IndexAny(kind, "./"); i >= 0 {
			kind = kind[:i]
		}
		if kind == "secret" || kind == "secrets" {
			return true
		}
	}
	return false
}

// secretPath is whether path is one of a cluster's API that its secrets are under.
func secretPath(path string) bool {
	path, _, _ = strings.Cut(path, "?")
	return strings.Contains(path+"/", "/secrets/")
}

// terraform changes what it manages with apply and its kin, and terragrunt's
// run-all runs one of them everywhere.
// terraformCommand is terraform's command words, and terragrunt's under
// run-all or run.
func terraformCommand(args []string) []string {
	pos := positionals(args)
	if len(pos) > 0 && (pos[0] == "run-all" || pos[0] == "run") {
		pos = pos[1:]
	}
	return pos
}

func terraform(args []string) Reach {
	pos := terraformCommand(args)
	switch {
	case len(pos) == 0:
		return 0
	case oneOf(pos[0], "apply destroy import taint untaint force-unlock"),
		pos[0] == "state" && len(pos) > 1 && oneOf(pos[1], "rm mv push replace-provider"):
		return Outbound
	}
	return 0
}

// cloudActs reports whether a cloud CLI's operation word changes something.
func cloudActs(word string) bool {
	v, _, _ := strings.Cut(word, "-")
	return oneOf(v, cloudVerbs)
}

var awsValued = []string{"--profile", "--region", "--output", "--endpoint-url", "--query", "--color",
	"--ca-bundle", "--cli-read-timeout", "--cli-connect-timeout",
	// s3's, which come between its source and its destination as often as
	// after them.
	"--exclude", "--include", "--acl", "--storage-class", "--sse", "--sse-kms-key-id", "--content-type",
	"--cache-control", "--content-disposition", "--content-encoding", "--expires", "--metadata",
	"--metadata-directive", "--grants", "--source-region", "--page-size", "--expected-size"}

func aws(args []string) Reach {
	pos := positionals(args, awsValued...)
	if len(pos) < 2 {
		return 0
	}
	service, op := pos[0], pos[1]
	switch service {
	case "configure":
		if op == "export-credentials" || op == "get" && len(pos) > 2 && credname.Env(pos[2]) {
			return Secret
		}
		return 0
	case "ecr", "ecr-public":
		if op == "get-login-password" || op == "get-authorization-token" {
			return Secret
		}
	case "sts":
		if strings.HasPrefix(op, "assume-role") || op == "get-session-token" || op == "get-federation-token" {
			return Secret
		}
	case "s3":
		switch op {
		case "cp", "mv", "sync":
			if len(pos) > 3 && strings.HasPrefix(pos[3], "s3://") {
				return Outbound
			}
		case "rm", "mb", "rb":
			return Outbound
		}
		return 0
	case "secretsmanager":
		if op == "get-secret-value" || op == "batch-get-secret-value" {
			return Secret
		}
	case "ssm":
		if strings.HasPrefix(op, "get-parameter") && slices.Contains(args, "--with-decryption") {
			return Secret
		}
	}
	if cloudActs(op) {
		return Outbound
	}
	return 0
}

// gcloudCommand is gcloud's command words, without its release track.
func gcloudCommand(args []string) []string {
	pos := positionals(args, "--project", "--account", "--configuration", "--format", "--verbosity",
		"--impersonate-service-account", "--billing-project", "--region", "--zone", "--flags-file")
	if len(pos) > 0 && (pos[0] == "alpha" || pos[0] == "beta") {
		pos = pos[1:]
	}
	return pos
}

func gcloud(args []string) Reach {
	pos := gcloudCommand(args)
	if len(pos) == 0 {
		return 0
	}
	switch pos[0] {
	case "config", "components", "info", "help", "topic", "init", "version":
		return 0
	case "auth":
		// print-access-token, print-identity-token, and application-default's.
		if slices.ContainsFunc(pos[1:], func(w string) bool { return strings.HasPrefix(w, "print-") }) {
			return Secret
		}
		return 0
	case "secrets":
		if slices.Contains(pos, "versions") && slices.Contains(pos, "access") {
			return Secret
		}
	case "storage":
		if len(pos) > 1 && oneOf(pos[1], "cp mv rsync") {
			if len(pos) > 3 && strings.HasPrefix(pos[len(pos)-1], "gs://") {
				return Outbound
			}
			return 0
		}
		if len(pos) > 1 && pos[1] == "rm" {
			return Outbound
		}
	}
	// The group is a name and not a verb: `gcloud run services list`.
	if slices.ContainsFunc(pos[1:], cloudActs) {
		return Outbound
	}
	return 0
}

func az(args []string) Reach {
	pos := positionals(args, "--subscription", "--output", "-o", "--query", "-g", "--resource-group", "-n", "--name",
		"-l", "--location", "-s")
	if len(pos) == 0 {
		return 0
	}
	switch pos[0] {
	case "config", "login", "logout", "cloud", "extension", "version", "find", "upgrade", "feedback",
		"interactive", "init", "help", "bicep":
		return 0
	case "account":
		if len(pos) > 1 && pos[1] == "get-access-token" {
			return Secret
		}
		return 0
	case "keyvault":
		if len(pos) > 2 && pos[1] == "secret" && (pos[2] == "show" || pos[2] == "download") {
			return Secret
		}
	}
	if slices.ContainsFunc(pos[1:], cloudActs) {
		return Outbound
	}
	return 0
}

func gsutil(args []string) Reach {
	pos := positionals(args, "-h", "-o", "-p")
	switch {
	case len(pos) == 0:
		return 0
	case oneOf(pos[0], "cp mv rsync"):
		if len(pos) > 2 && strings.HasPrefix(pos[len(pos)-1], "gs://") {
			return Outbound
		}
	case oneOf(pos[0], "rm rb mb setmeta compose"):
		return Outbound
	case oneOf(pos[0], "acl iam cors lifecycle versioning web label defacl retention"):
		if len(pos) > 1 && (pos[1] == "set" || pos[1] == "ch") {
			return Outbound
		}
	}
	return 0
}

func s3cmd(args []string) Reach {
	pos := positionals(args, "-c", "--config")
	switch {
	case len(pos) == 0:
		return 0
	case oneOf(pos[0], "put del rm mb rb mv cp setacl setpolicy delpolicy modify restore expire setlifecycle "+
		"dellifecycle setcors delcors"):
		return Outbound
	case pos[0] == "sync" && len(pos) > 2 && strings.HasPrefix(pos[len(pos)-1], "s3://"):
		return Outbound
	}
	return 0
}

func azcopy(args []string) Reach {
	pos := positionals(args)
	switch {
	case len(pos) == 0:
		return 0
	case oneOf(pos[0], "copy cp sync"):
		if len(pos) > 2 && strings.Contains(pos[len(pos)-1], "://") {
			return Outbound
		}
	case oneOf(pos[0], "remove rm make set-properties"):
		return Outbound
	}
	return 0
}

func yarn(args []string) Reach {
	pos := positionals(args)
	if len(pos) > 0 && (pos[0] == "publish" || (pos[0] == "npm" && len(pos) > 1 && pos[1] == "publish")) {
		return Outbound
	}
	return 0
}

func dotnet(args []string) Reach {
	if pos := positionals(args); len(pos) > 1 && pos[0] == "nuget" && pos[1] == "push" {
		return Outbound
	}
	return 0
}

// maven deploys with its deploy phase, whatever comes before it.
func maven(args []string) Reach {
	for _, p := range positionals(args, "-f", "--file", "-s", "--settings", "-P", "--activate-profiles", "-pl", "--projects", "-D", "--define") {
		if p == "deploy" || strings.HasPrefix(p, "deploy:") || p == "release:perform" {
			return Outbound
		}
	}
	return 0
}

// gradle publishes with a publish task, of any project, but to the local
// Maven repository.
func gradle(args []string) Reach {
	for _, p := range positionals(args, "-p", "--project-dir", "-x", "--exclude-task", "-b", "--build-file",
		"-P", "--project-prop", "-D", "--system-prop") {
		task := p[strings.LastIndexByte(p, ':')+1:]
		if strings.HasPrefix(task, "publish") && task != "publishToMavenLocal" {
			return Outbound
		}
	}
	return 0
}

// containersValued are the flags of docker's own that take the word after them,
// before its command, then of podman's and nerdctl's beside those.
var containersValued = []string{"-H", "--host", "--context", "-c", "--config", "-l", "--log-level", "--tlscacert", "--tlscert", "--tlskey",
	"--cdi-spec-dir", "--cgroup-manager", "--connection", "--events-backend", "--hooks-dir", "--identity", "--imagestore", "--module",
	"--network-config-dir", "--out", "--root", "--runroot", "--runtime", "--runtime-flag", "--ssh", "--storage-driver", "--storage-opt",
	"--tls-ca", "--tls-cert", "--tls-details", "--tls-key", "--tmpdir", "--url", "--volumepath",
	"--address", "-n", "--namespace", "--snapshotter", "--cni-path", "--cni-netconfpath", "--data-root", "--host-gateway-ip",
	"--userns-remap", "--log-file"}

func containers(args []string) Reach {
	pos := positionals(args, containersValued...)
	switch {
	case len(pos) == 0:
		return 0
	case pos[0] == "push", len(pos) > 1 && (pos[0] == "image" || pos[0] == "manifest") && pos[1] == "push":
		return Outbound
	case pos[0] == "build", len(pos) > 1 && (pos[0] == "buildx" || pos[0] == "image") && pos[1] == "build":
		if slices.ContainsFunc(args, func(a string) bool {
			return a == "--push" || a == "--push=true" || strings.Contains(a, "type=registry")
		}) {
			return Outbound
		}
	}
	return 0
}

// vercel deploys when it is given no command, or one that deploys, and pulls
// a project's environment, its secrets with it, with pull.
func vercel(args []string) Reach {
	pos := positionals(args, "--token", "-t", "--scope", "-S", "--cwd", "-A", "--local-config", "-e", "--env",
		"-b", "--build-env", "-m", "--meta")
	switch {
	case len(pos) == 0, oneOf(pos[0], "deploy redeploy promote rollback remove rm"):
		return Outbound
	case pos[0] == "pull", pos[0] == "env" && len(pos) > 1 && pos[1] == "pull":
		return Secret
	}
	return 0
}

func vault(args []string) Reach {
	pos := positionals(args, "-address", "-namespace", "-field", "-format", "-mount", "-ca-cert", "-version")
	switch {
	case len(pos) == 0:
		return 0
	case pos[0] == "token" && len(pos) > 1 && pos[1] == "create":
		return Secret | Outbound
	case pos[0] == "read", pos[0] == "kv" && len(pos) > 1 && pos[1] == "get",
		pos[0] == "print" && len(pos) > 1 && pos[1] == "token", pos[0] == "token" && len(pos) > 1 && pos[1] == "lookup":
		return Secret
	case pos[0] == "write" || pos[0] == "delete",
		pos[0] == "kv" && len(pos) > 1 && oneOf(pos[1], "put patch delete destroy undelete rollback"):
		return Outbound
	}
	return 0
}

func onePassword(args []string) Reach {
	pos := positionals(args, "--account", "--vault", "--fields", "--format", "--session")
	switch {
	case len(pos) == 0:
		return 0
	case pos[0] == "read" || pos[0] == "inject",
		len(pos) > 1 && (pos[0] == "item" || pos[0] == "document") && pos[1] == "get":
		return Secret
	}
	return 0
}

// pass shows a password with show, and with the password's name alone.
func pass(args []string) Reach {
	pos := positionals(args)
	switch {
	case len(pos) == 0:
		return 0 // the store's names
	case oneOf(pos[0], "show cat otp generate grep edit"):
		return Secret
	case oneOf(pos[0], "ls list find search insert add rm remove delete mv rename cp copy git init help version "+
		"sync setup config mounts recipients audit fsck templates completion update unclip clone convert alias age "+
		"fscopy fsmove history link merge process pwgen rcs sum"):
		return 0
	}
	return Secret
}

func doppler(args []string) Reach {
	pos := positionals(args, "-p", "--project", "-c", "--config", "--token")
	switch {
	case len(pos) == 0 || pos[0] != "secrets":
		return 0
	case len(pos) > 1 && oneOf(pos[1], "set delete upload"):
		return Outbound
	}
	return Secret
}

func infisical(args []string) Reach {
	pos := positionals(args, "--env", "--projectId", "--path", "--token", "--domain")
	switch {
	case len(pos) == 0:
		return 0
	case pos[0] == "export":
		return Secret
	case pos[0] == "secrets" && len(pos) > 1 && oneOf(pos[1], "set delete"):
		return Outbound
	case pos[0] == "secrets":
		return Secret
	}
	return 0
}

// decrypts prints what it decrypts with -d or --decrypt, which age has with one
// hyphen as well, or with its sub command.
func decrypts(sub string) rule {
	return func(args []string) Reach {
		if slices.Contains(args, "-decrypt") || told(args, "d", "rRioa", "--decrypt") {
			return Secret
		}
		if pos := positionals(args); sub != "" && len(pos) > 0 && pos[0] == sub {
			return Secret
		}
		return 0
	}
}

// gpg prints what it decrypts, and a secret key that it is told to export. It
// takes a long flag cut short, as far as it is no other.
func gpg(args []string) Reach {
	if told(args, "d", "orRuNz", "--decrypt-files", "--export-secret-keys", "--export-secret-subkeys", "--export-secret-ssh-key") ||
		slices.ContainsFunc(args, func(a string) bool { return shortens(a, "--decrypt", len("--dec")) }) {
		return Secret
	}
	return 0
}

// awk has files of its own that are none: gawk opens /inet/tcp/<port>/<host>/<port> as
// a connection, and reads from it as it writes to it.
func awk(args []string) Reach {
	for _, a := range args {
		for _, in := range []string{"/inet/", "/inet4/", "/inet6/"} {
			if strings.Contains(a, in+"tcp/") || strings.Contains(a, in+"udp/") {
				return Untrusted | Outbound
			}
		}
	}
	return 0
}

// openssl talks to a server over TLS with s_client: what its stdin holds goes there,
// and the answer is printed. And it prints what it decrypts, which taking base64 off is
// not.
func openssl(args []string) Reach {
	ciphers := []string{"aes", "aria", "bf", "blowfish", "camellia", "cast", "chacha", "des", "idea", "rc2", "rc4", "seed", "sm4"}
	enciphers := func(w string) bool {
		w = strings.TrimLeft(w, "-")
		return slices.ContainsFunc(ciphers, func(c string) bool { return strings.HasPrefix(w, c) })
	}
	switch {
	case wordAt(positionals(args), 0) == "s_client":
		return Untrusted | Outbound
	case slices.Contains(args, "-decrypt"), slices.Contains(args, "-d") && slices.ContainsFunc(args, enciphers):
		return Secret
	}
	return 0
}

// rtaCLI is rta's own command line run from the shell, which prints a stored
// value as its MCP tools would hand one over.
func rtaCLI(args []string) Reach {
	for _, path := range []string{"kv get", "kv show", "kv env", "kv headers", "vault kv get"} {
		if (RTACommand{Path: path}).namedIn(args) {
			return Secret
		}
	}
	return 0
}

// exportDump is export printing every exported variable, as it does with
// nothing to export, or the ones it names.
func exportDump(args []string) Reach {
	for _, a := range args {
		if a != "-p" {
			return printsNamed(args)
		}
	}
	return Secret
}

// printsNamed is a command of the shell's that sets the variables it names, or
// with -p prints them, with their values: a credential's when one is named for one.
func printsNamed(args []string) Reach {
	if told(args, "p", "") && slices.ContainsFunc(positionals(args), credname.Env) {
		return Secret
	}
	return 0
}

// tmux prints the variables that what it starts is given, all of them or one.
func tmux(args []string) Reach {
	pos := positionals(args, "-t", "-f", "-L", "-S", "-c")
	if len(pos) == 0 || pos[0] != "show-environment" && pos[0] != "showenv" {
		return 0
	}
	return printenv(pos[1:])
}

// launchctl prints a variable that a Mac gives every program it starts.
func launchctl(args []string) Reach {
	switch wordAt(args, 0) {
	case "getenv":
		if credname.Env(wordAt(args, 1)) {
			return Secret
		}
	case "export":
		return Secret
	}
	return 0
}

// printenv prints the environment, all of it or the variables it names: a
// credential when it is all of it, or one is named for one.
func printenv(args []string) Reach {
	if pos := positionals(args); len(pos) == 0 || slices.ContainsFunc(pos, credname.Env) {
		return Secret
	}
	return 0
}

func setDump(args []string) Reach {
	if len(args) == 0 {
		return Secret
	}
	return 0
}

// declareDump is declare printing the variables, as it does with no name:
// with -p or -x, or nothing at all. -f prints functions. With -p it prints those it
// names too.
func declareDump(args []string) Reach {
	if len(positionals(args)) > 0 {
		return printsNamed(args)
	}
	if len(args) == 0 || slices.ContainsFunc(args, func(a string) bool { return strings.ContainsAny(a, "px") }) {
		return Secret
	}
	return 0
}
