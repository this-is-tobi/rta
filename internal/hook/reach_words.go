package hook

// This file reads which of a program's words are a command: the one it only runs
// (sudo, timeout, uv run), and the scripts that it hands a shell, in a flag's value
// (fish --command, git rebase -x) or in words of their own (watch, tmux new-session).
//
// **One table says it of every program** (runnings). A rule for each would be read by
// whoever writes the next one for the program in front of them, and not for the ones
// that are told the same way: what is missing there is a line of data here.

import (
	"slices"
	"strings"
)

// running is how a program is told of a command that it runs.
//
// sub are the words of its own that say it runs one, "" where it needs none: several
// ways of it with a | between, each of one word or more. valued are the flags after
// those that take the word after them, and skip how many words of its own come before
// the command: the file of a lock, the name of a machine. past are the words that the
// command comes after, where what is before it is not counted: --.
//
// scripts are the flags whose value is a script for a shell. One that is only where the
// value is an assignment of a name has that after a =: --checkpoint-action=exec= is the
// flag with exec=….
type running struct {
	sub, valued, scripts, past string
	// lone are words of its own that take none after them: a flag that one of those begins as,
	// which would otherwise be taken for it cut short, and a name that is no program there.
	lone string
	// listed is a program with too many flags for all of them to be here: one that is neither
	// in lone nor among those with a value is read as one that has the word after it, which may
	// as well be the program, and both readings are then followed. wordy is one whose flags are words
	// behind a single dash too, and no groups of letters: they are here with two.
	listed, wordy bool
	// pairs and triples are flags that take the two and the three words after them, and named
	// those whose value is the program that the command's words are for, which are its arguments
	// alone. Where there are several, one from before a | is what runs.
	pairs, triples, named string
	skip                  int
	words                 wordsAre
	// asked are flags without which the program is not told this, and unless the ones
	// with which it is told something else.
	asked, unless string
	// stays is a program that does something itself besides, or has the command run
	// where it says: it is judged for that, and not looked past.
	stays bool
	// away is a command that runs in a container or on another machine.
	away bool
	// shell is a program that starts a shell where it is given no command.
	shell bool
	// code is a program that runs a file of code or a page itself, where that is what
	// stands for the command.
	code bool
	// connects is a program whose script is how it reaches another machine, and which
	// says itself whether that sends.
	connects bool
	// leads is a program whose skip words are its first or are not there at all, and
	// letters one whose first word may be its flags with no dash before them: each that
	// takes a value has one of the words after, in turn. packaged is one that is given a
	// package by where it is from, a # and its name, and runs the program of that name.
	leads, letters, packaged bool
	// several is a program that is given a command, a : and the next, each with flags before it.
	several bool
}

// wordsAre is what a program makes of its words past its flags.
type wordsAre uint8

const (
	// aCommand is a program and its arguments.
	aCommand wordsAre = iota
	// aLine is a script where it is one word, and a command where it is more.
	aLine
	// oneScript is a script in the first, eachScript one in each of them, and
	// allScript one that they are all put together for.
	oneScript
	eachScript
	allScript
	// noCommand is none: what is a command is in a flag.
	noCommand
)

// runnings is a function, not a table built at start, as programRules is. The first of a
// program's that its words are told as is the one.
func runnings(program string) []running {
	switch program {
	// What only runs another, with something set for it: a user, a time, a place.
	case "sudo":
		return []running{{valued: "-u -g -C -D -h -p -r -t -U -T -R --user --group --chdir --host --prompt --role --type " +
			"--other-user --close-from --command-timeout --chroot"}}
	case "doas":
		return []running{{valued: "-u -C"}}
	case "env":
		return []running{{valued: "-u -C -S --unset --chdir --split-string"}}
	case "exec":
		return []running{{valued: "-a"}}
	case "nice":
		return []running{{valued: "-n --adjustment"}}
	case "time":
		return []running{{valued: "-f -o --format --output"}}
	case "timeout":
		return []running{{valued: "-s -k --signal --kill-after", skip: 1}}
	case "stdbuf":
		return []running{{valued: "-i -o -e --input --output --error"}}
	case "xargs":
		return []running{{valued: "-I -J -L -n -P -R -S -s -E -d -a --max-args --max-procs --delimiter --arg-file --max-chars"}}
	case "sshpass":
		return []running{{valued: "-p -f -d -P"}}
	case "caffeinate":
		return []running{{valued: "-t -w"}}
	case "ionice":
		return []running{{valued: "-c -n -p"}}
	case "command":
		return []running{{unless: "-v -V"}}
	case "builtin", "nohup", "setsid", "unbuffer", "chronic", "-", "noglob", "nocorrect", "busybox", "toybox", "eatmydata",
		"fakeroot", "firejail", "tini", "dumb-init", "valgrind", "torsocks", "torify", "cross-env", "linux32", "linux64",
		"uname26", "i386", "x86_64", "wine":
		return []running{{}}
	case "rtk":
		// Shortens what the command behind it prints. Its own words for a program (read, json)
		// are judged by the files they name, as any that has no rule is.
		return []running{{sub: "bypass|proxy|run|err|test|summary", valued: "--shell", scripts: "-c --command", words: aLine}, {}}
	case "flock":
		return []running{{valued: "-w --wait --timeout -E --conflict-exit-code", skip: 1, scripts: "-c --command"}}
	case "script":
		return []running{{valued: "-t -T -I -O -B -E -m -o --log-timing --log-in --log-out --log-io --echo --logging-format --output-limit",
			skip: 1, scripts: "-c --command", shell: true}}
	case "chroot":
		return []running{{valued: "-g -G -u --userspec --groups", skip: 1, shell: true}}
	case "gosu", "su-exec", "s6-setuidgid":
		return []running{{skip: 1}}
	case "arch":
		return []running{{valued: "-arch"}}
	case "setarch":
		// Behind a flag, an architecture is the program of that name, which is setarch once more.
		return []running{{skip: 1, leads: true, lone: "linux32 linux64 uname26 i386 x86_64 ppc ppc32 ppc64 s390 s390x", shell: true}}
	case "taskset":
		return []running{{skip: 1, unless: "-p --pid"}}
	case "chrt":
		return []running{{valued: "-T -P -D", skip: 1, unless: "-p --pid"}}
	case "numactl":
		return []running{{valued: "-i -m -N -C -p -P --interleave --membind --cpunodebind --physcpubind --preferred"}}
	case "prlimit":
		return []running{{valued: "-p --pid -o --output", unless: "-p --pid"}}
	case "cgexec":
		return []running{{valued: "-g"}}
	case "chpst":
		return []running{{valued: "-u -U -b -e -/ -C -n -l -L -m -d -s -a -o -p -f -c -r -t"}}
	case "softlimit":
		return []running{{valued: "-m -d -s -l -a -o -p -f -c -r -t"}}
	case "daemonize":
		return []running{{valued: "-c -e -o -p -l -u -E"}}
	case "start-stop-daemon":
		return []running{{named: "-a --startas|-x --exec", lone: "--start", valued: "-p --pidfile -n --name -u --user -g --group -c --chuid -s --signal -R --retry " +
			"-r --chroot -d --chdir -N --nicelevel -P --procsched -I --iosched -k --umask -O --output --ppid", stays: true}}
	case "bwrap":
		return []running{{
			valued: "--args --chdir --unsetenv --lock-file --sync-fd --remount-ro --proc --dev --tmpfs --mqueue --dir --seccomp " +
				"--add-seccomp-fd --exec-label --file-label --hostname --uid --gid --userns --userns2 --pidns --block-fd --userns-block-fd " +
				"--info-fd --json-status-fd --cap-add --cap-drop --perms --size --argv0 --overlay-src --tmp-overlay --ro-overlay",
			pairs: "--setenv --bind --bind-try --dev-bind --dev-bind-try --ro-bind --ro-bind-try --bind-fd --ro-bind-fd --file --bind-data " +
				"--ro-bind-data --symlink --chmod",
			triples: "--overlay",
		}}
	case "proot":
		return []running{{valued: "-r --rootfs -b --bind -m --mount -q --qemu -w --pwd --cwd -v --verbose -k --kernel-release -i --change-id " +
			"-R -S -p --port", shell: true}}
	case "lldb":
		return []running{{valued: "-a --arch -c --core -f --file -k --one-line-on-crash -K --source-on-crash -n --attach-name " +
			"-o --one-line -O --one-line-before-file -p --attach-pid -s --source -S --source-before-file"}}
	case "strace":
		return []running{{valued: "-e -o -s -E -u -a -b -I -O -P -S -U -X"}}
	case "ltrace":
		return []running{{valued: "-e -o -s -u -a -l -n -x -A -D -F"}}
	case "perf":
		return []running{{sub: "stat|record|trace", valued: "-e -o -p -t -C -F -c -G -r -I -x --event --output --freq --call-graph --repeat"}}
	case "systemd-run":
		return []running{{valued: "-p -u -H -M -E --property --unit --description --slice --host --machine --setenv --uid --gid --nice " +
			"--service-type --working-directory --on-active --on-boot --on-startup --on-calendar --timer-property"}}
	case "pkexec":
		return []running{{valued: "--user", shell: true}}
	case "setpriv":
		return []running{{valued: "--reuid --regid --groups --inh-caps --ambient-caps --bounding-set --securebits --selinux-label --apparmor-profile"}}
	case "unshare":
		return []running{{valued: "-S -G -R -w --setuid --setgid --root --wd --map-user --map-group", shell: true}}
	case "nsenter":
		return []running{{valued: "-t -S -G --target --setuid --setgid", shell: true}}
	case "proxychains", "proxychains4":
		return []running{{valued: "-f"}}
	case "xvfb-run":
		return []running{{valued: "-e -f -n -p -s -w --error-file --auth-file --server-num --xauth-protocol --server-args --wait"}}
	case "dbus-run-session":
		return []running{{valued: "--config-file --dbus-daemon"}}
	case "faketime":
		return []running{{valued: "-p", skip: 1}}
	case "rlwrap":
		return []running{{valued: "-b -C -D -f -g -H -l -m -M -O -p -P -q -S -s -t -w -z"}}
	case "srun":
		return []running{{valued: "-A --account -b --begin -c --cpus-per-task -C --constraint -d --dependency -D --chdir -e --error -F --nodefile " +
			"-G --gpus -i --input -J --job-name -L --licenses -m --distribution -M --clusters -n --ntasks -N --nodes -o --output -p --partition " +
			"-q --qos -r --relative -S --core-spec -t --time -T --threads -w --nodelist -W --wait -x --exclude -B --extra-node-info --jobid --gres " +
			"--mem --mem-per-cpu --mem-per-gpu --mem-bind --ntasks-per-node --ntasks-per-core --ntasks-per-socket --ntasks-per-gpu --cpus-per-gpu " +
			"--cpu-bind --cpu-freq --gpus-per-node --gpus-per-socket --gpus-per-task --gpu-bind --gpu-freq --gres-flags --cores-per-socket " +
			"--sockets-per-node --threads-per-core --thread-spec --mincpus --tmp --mpi --export --export-file --reservation --comment --container " +
			"--het-group --hint --signal --switches --time-min --deadline --open-mode --mail-type --mail-user --network --nice --priority --profile " +
			"--prolog --epilog --task-prolog --task-epilog --uid --gid --wckey",
			lone: "-E --preserve-env -l --label -K --kill-on-bad-exit -O --overcommit -s --oversubscribe -u --unbuffered -v --verbose -Q --quiet " +
				"-H --hold -k --no-kill -I --immediate -X --disable-status -Z --no-allocate --pty --exclusive --exact --overlap --contiguous " +
				"--multi-prog --x11 --propagate --spread-job --use-min-nodes --reboot --test-only --quit-on-interrupt",
			listed: true, several: true}}
	case "mpirun", "mpiexec":
		return []running{{valued: "--n --np --c --N --H --host --hosts --f --hostfile --machinefile --default-hostfile --rankfile --rf --x --wdir --wd --path " +
			"--prefix --bind-to --map-by --rank-by --ppn --perhost --npernode --npersocket --cpus-per-proc --cpus-per-rank --cpu-set --cpu-list " +
			"--envlist --genvlist --output-filename --timeout --stdin --launcher --iface --tune --am --personality --max-restarts",
			pairs: "--mca --gmca --prtemca --pmixmca --env --genv",
			lone: "--q --quiet --v --verbose --l --d --oversubscribe --nooversubscribe --nolocal --pernode --bynode --byslot --bind-to-core " +
				"--bind-to-none --report-bindings --use-hwthread-cpus --allow-run-as-root --tag-output --timestamp-output --display-map " +
				"--display-allocation --merge-stderr-to-stdout --enable-recovery --disable-recovery --genvall --genvnone --envall --envnone",
			listed: true, wordy: true, several: true}}
	case "sandbox-exec":
		return []running{{valued: "-f -n -p -D"}}
	case "xcrun":
		return []running{{valued: "--sdk --toolchain -sdk -toolchain", unless: "-f --find --help --version"}}
	case "xterm", "alacritty":
		return []running{{past: "-e --command", words: aLine, stays: true}}
	case "gnome-terminal":
		return []running{{past: "--"}}
	case "screen":
		return []running{{valued: "-S -c -e -h -p -s -t -T", unless: "-r -R -x -X -w -Q -ls -list"}}
	case "runuser":
		return []running{
			{valued: "-u -g -G --user --group --supp-group", asked: "-u --user"},
			{valued: "-g -G -s -w --group --supp-group --shell --whitelist-environment", scripts: "-c --command", words: noCommand},
		}
	case "su":
		return []running{{valued: "-g -G -s -w --group --supp-group --shell --whitelist-environment", scripts: "-c --command", words: noCommand}}
	case "sg":
		return []running{{skip: 1, scripts: "-c", words: oneScript, shell: true}}

	// The runners of a language's packages, and of the version of one that a project asks for.
	case "npx", "bunx", "pnpx":
		return []running{{valued: "-p --package", scripts: "-c --call"}}
	case "npm":
		return []running{{sub: "exec|x", valued: "-p --package -w --workspace", scripts: "-c --call"}}
	case "pnpm", "yarn":
		return []running{
			{sub: "exec|dlx", valued: "-p --package", asked: "-c --shell-mode", words: oneScript},
			{sub: "exec|dlx", valued: "-p --package"},
		}
	case "bun":
		return []running{{sub: "x", valued: "-p --package"}}
	case "uvx":
		return []running{{valued: uvValued}}
	case "uv":
		return []running{
			{sub: "run", valued: uvValued, unless: "-m --module -s --script --gui-script", code: true},
			{sub: "tool run", valued: uvValued},
		}
	case "pipx":
		return []running{{sub: "run", valued: "--spec --python --index-url -i --pip-args", code: true}}
	case "poetry", "pipenv", "pdm", "rye", "hatch", "pixi":
		return []running{{sub: "run", valued: "-p --project -e --environment --manifest-path"}}
	case "conda", "mamba", "micromamba":
		return []running{{sub: "run", valued: "-n --name -p --prefix --cwd"}}
	case "bundle", "rbenv", "pyenv", "nodenv", "jenv", "goenv", "asdf", "opam", "stack", "cabal":
		return []running{{sub: "exec", valued: "--gemfile --switch"}}
	case "lerna":
		return []running{{sub: "exec", valued: "--scope --ignore --concurrency"}}
	case "fnm":
		return []running{{sub: "exec", valued: "--using"}}
	case "volta":
		return []running{{sub: "run", valued: "--node --npm --pnpm --yarn --env"}}
	case "nvm", "direnv":
		return []running{{sub: "exec", skip: 1}}
	case "rustup":
		return []running{{sub: "run", skip: 1}}
	case "foreman", "honcho":
		return []running{{sub: "run", valued: "-e --env -f --procfile -d --root"}}
	case "mise", "rtx":
		return []running{
			{sub: "exec|x", past: "--"},
			{sub: "exec|x", scripts: "-c --command", valued: "-j --jobs -C --cd", words: noCommand},
		}
	case "devbox":
		return []running{{sub: "run", past: "--"}}
	case "nix":
		return []running{
			{sub: "develop|shell", past: "-c --command"},
			{sub: "run", valued: "-f --file -I --include --expr --inputs-from --reference-lock-file --output-lock-file --update-input --profile " +
				"-j --max-jobs --cores --store --eval-store --log-format --extra-experimental-features --experimental-features",
				pairs: "--option --override-input --override-flake --arg --argstr", packaged: true, stays: true},
		}
	case "nix-shell":
		return []running{{valued: "-p --packages -I -A --attr --arg --argstr -i", scripts: "--run --command", words: noCommand, shell: true}}
	case "flatpak":
		return []running{{sub: "run", named: "--command", valued: "--branch --commit --arch --runtime --runtime-version --runtime-commit --cwd --installation " +
			"--share --unshare --socket --nosocket --device --nodevice --allow --disallow --filesystem --nofilesystem --env --unset-env --env-fd " +
			"--own-name --talk-name --no-talk-name --system-own-name --system-talk-name --system-no-talk-name --add-policy --remove-policy --persist " +
			"--app-path --usr-path --parent-pid",
			lone: "-d --devel -u --user --system --sandbox -p --die-with-parent --parent-expose-pids --parent-share-pids --file-forwarding --clear-env " +
				"--session-bus --no-session-bus --a11y-bus --no-a11y-bus --no-documents-portal --log-session-bus --log-system-bus --log-a11y-bus -v --verbose",
			listed: true, skip: 1, stays: true}}

	// What runs a command over again: when a file changes, to time it, beside others.
	case "entr":
		return []running{{asked: "-s", words: oneScript}, {}}
	case "watch":
		return []running{{valued: "-n --interval -q --equexit", words: allScript}}
	case "watchexec":
		return []running{{valued: "-w -W -e -f -i -s -d -o -E --watch --watch-non-recursive --exts --filter --ignore --signal --debounce " +
			"--on-busy-update --env --workdir --shell --stop-signal --stop-timeout --delay-run --poll --project-origin", words: aLine, stays: true}}
	case "nodemon":
		return []running{{valued: "-w --watch -e --ext -i --ignore -d --delay -s --signal --config --cwd", scripts: "-x --exec", words: noCommand}}
	case "chokidar":
		return []running{{valued: "-d --debounce -t --throttle -i --ignore", scripts: "-c --command", words: noCommand}}
	case "onchange":
		return []running{{past: "--"}}
	case "cargo":
		return []running{{sub: "watch", valued: "-x --exec -w --watch -i --ignore -d --delay -C --workdir", scripts: "-s --shell", words: noCommand}}
	case "hyperfine":
		return []running{{valued: "-w --warmup -m --min-runs -M --max-runs -r --runs -L --parameter-list -D --parameter-step-size -S --shell " +
			"--style --sort -u --time-unit --export-asciidoc --export-csv --export-json --export-markdown --export-orgmode --output --input " +
			"-n --command-name --reference-name",
			scripts: "-p --prepare -s --setup -c --cleanup -C --conclude --reference", words: eachScript}}
	case "concurrently":
		return []running{{valued: "-n --names -m --max-processes -p --prefix -c --prefix-colors -l --prefix-length -s --success " +
			"--name-separator --restart-tries --restart-after --hide", words: eachScript}}

	// A flag of what does something else.
	case "fish", "nu", "elvish", "xonsh":
		return []running{
			{valued: shellValued, scripts: "-c --command --commands -C --init-command", asked: "-c --command --commands", words: noCommand},
			{valued: shellValued, scripts: "-C --init-command", words: noCommand},
		}
	case "pwsh", "powershell":
		return []running{{valued: "-ExecutionPolicy -WorkingDirectory -File -f -ConfigurationName -OutputFormat -InputFormat -WindowStyle",
			scripts: "-c -Command -command -CommandWithArgs", words: noCommand}}
	case "tar", "bsdtar":
		return []running{{valued: "-b -C -f -g -H -K -L -N -T -V -X --file --directory --files-from --exclude-from", lone: "--checkpoint",
			scripts: "-I --use-compress-program --to-command --checkpoint-action=exec= --info-script --new-volume-script -F --rsh-command",
			words:   noCommand, letters: true}}
	case "rsync":
		return []running{{valued: "-f --filter --exclude --include --exclude-from --include-from --files-from -T -B -M -@ --port --log-file --password-file",
			scripts: "-e --rsh", words: noCommand, connects: true}}
	case "scp", "sftp":
		return []running{{valued: "-B -b -c -D -F -i -J -l -P -R -s -X", scripts: "-S " + sshCommands, words: noCommand, connects: true}}
	case "split":
		return []running{{valued: "-a -b -C -l -n -t --suffix-length --additional-suffix --bytes --line-bytes --lines --number --separator",
			scripts: "--filter", words: noCommand}}
	case "fzf":
		return []running{{valued: "-q --query -d --delimiter -n --nth --height --header --prompt", scripts: "--preview", words: noCommand}}
	case "man":
		return []running{{valued: "-M --manpath -S -s --sections -C --config-file -e -L -m -r", scripts: "-P --pager", words: noCommand}}
	case "go":
		return []running{{scripts: "-exec --exec -toolexec --toolexec", words: noCommand}}
	case "git":
		return gitRunnings
	case "tmux":
		return tmuxRunnings

	// Another machine, or a container.
	case "ssh":
		return []running{{valued: strings.Join(sshValued, " "), scripts: sshCommands, words: noCommand, connects: true}}
	case "autossh":
		return []running{{valued: "-M " + strings.Join(sshValued, " "), skip: 1, words: allScript, away: true, shell: true}}
	case "tsh":
		return []running{{sub: "ssh", valued: "-l --login -p --port -i --identity -J --jumphost -L --forward -D --dynamic-forward -R --remote-forward " +
			"-o --option --proxy --user --cluster --ttl --auth --mfa-mode --request-reason --log-dir", skip: 1, words: allScript, away: true, shell: true}}
	case "gh":
		return []running{{sub: "codespace ssh|cs ssh", valued: "-c --codespace -R --repo --repo-owner --profile --server-port --debug-file",
			words: allScript, away: true, shell: true}}
	case "oc":
		return []running{{sub: "rsh", valued: "-c --container -f --filename --shell --timeout --pod-running-timeout " + strings.Join(kubeValued, " "),
			skip: 1, away: true, shell: true}}
	case "mosh":
		return []running{{valued: "-p --port --ssh --predict --family --server", skip: 1, away: true}}
	case "multipass", "lxc", "incus":
		return []running{{sub: "exec", valued: "-d --working-directory --cwd --env --user --group --mode -T", skip: 1, away: true}}
	case "limactl":
		return []running{{sub: "shell", valued: "--workdir --shell", skip: 1, away: true, shell: true}}
	case "lima":
		return []running{{away: true, shell: true}}
	case "colima":
		return []running{{sub: "ssh", valued: "-p --profile", away: true, shell: true}}
	case "devcontainer":
		return []running{{sub: "exec", valued: "--workspace-folder --container-id --id-label --config --override-config --remote-env --user-data-folder " +
			"--docker-path --docker-compose-path --log-level --log-format", away: true}}
	case "adb":
		return []running{{sub: "shell", valued: "-e", words: allScript, away: true, shell: true}}
	case "minikube":
		return []running{{sub: "ssh", valued: "-p --profile -n --node", words: allScript, away: true, shell: true}}
	case "heroku":
		return []running{{sub: "run", valued: "-a --app -r --remote -s --size -e --env --type", words: allScript, away: true}}
	case "vagrant":
		return []running{{sub: "ssh", scripts: "-c --command", words: noCommand, away: true, shell: true}}
	case "gcloud":
		return []running{{sub: "compute ssh|beta compute ssh|alpha compute ssh", valued: "--zone --project --ssh-flag --ssh-key-file",
			scripts: "--command", words: noCommand, away: true, shell: true}}
	case "fly", "flyctl":
		return []running{{sub: "ssh console", valued: "-a --app -c --config -r --region -u --user -o --org --address", scripts: "-C --command",
			words: noCommand, away: true, shell: true}}
	case "aws":
		return []running{{sub: "ecs execute-command", valued: "--cluster --container --task --region --profile", scripts: "--command",
			words: noCommand, away: true}}
	case "ansible":
		// What a module that runs none is given is assignments, which a script may be too.
		return []running{{valued: "-i --inventory -l --limit -u --user -e --extra-vars -f --forks -m --module-name -M --module-path " +
			"--become-user --become-method --private-key --key-file -T --timeout -t --tree -B --background -P --poll",
			scripts: "-a --args", words: noCommand, away: true}}
	}
	return nil
}

// gitRunnings and tmuxRunnings are the longest, and are not made again for each command
// of a line that has thousands.
var gitRunnings = []running{
	{sub: "bisect run", stays: true},
	{sub: "submodule foreach", words: aLine, stays: true},
	{sub: "rebase", valued: "-s --strategy -X --strategy-option --onto", scripts: "-x --exec", words: noCommand},
	{sub: "filter-branch", valued: "-d --subdirectory-filter --original --state-branch", scripts: "--setup --env-filter --tree-filter " +
		"--index-filter --parent-filter --msg-filter --commit-filter --tag-name-filter", words: noCommand},
	{sub: "difftool", valued: "-t --tool", scripts: "-x --extcmd", words: noCommand},
	{sub: "clone", valued: "-b --branch -c --config -j --jobs -o --origin --depth --reference --template --separate-git-dir",
		scripts: "-u --upload-pack", words: noCommand},
	{sub: "fetch|pull|ls-remote", scripts: "--upload-pack", words: noCommand},
	{sub: "push", valued: "-o --push-option --repo", scripts: "--receive-pack --exec", words: noCommand},
	{sub: "archive", scripts: "--exec", words: noCommand},
}

var tmuxRunnings = []running{
	{sub: "new-session|new", valued: "-c -e -F -f -n -s -t -x -y", words: aLine, stays: true},
	{sub: "new-window|neww|split-window|splitw|respawn-pane|respawnp|respawn-window|respawnw", valued: "-c -e -F -l -n -p -t",
		words: aLine, stays: true},
	{sub: "display-popup|popup", valued: "-b -c -d -e -h -s -S -t -T -w -x -y", words: aLine, stays: true},
	{sub: "run-shell|run", valued: "-c -d -t", words: oneScript},
	{sub: "if-shell|if", valued: "-t", words: oneScript},
	{sub: "pipe-pane|pipep", valued: "-t", words: oneScript},
	{sub: "send-keys|send", valued: "-t -N -c", words: allScript},
}

const (
	uvValued = "-p --python --with --with-requirements --with-editable --from --extra --no-extra --group --no-group --only-group " +
		"--env-file --index --index-url -i --default-index --extra-index-url -f --find-links --directory --project --config-file --cache-dir --color -P -C -w"
	// shellValued are what the shells that are no sh take a value for.
	shellValued = "-d --debug -o --debug-output -f --features --profile --config --env-config"
	// sshCommands are the settings of an ssh, given in its -o, whose value is a command.
	sshCommands = "-o=proxycommand= -o=localcommand= -o=knownhostscommand="
)

// toRun is what the words of a program say it runs: where its command begins among them,
// 0 for none, and the scripts that it hands a shell. file is where the code is that it
// runs itself, in place of a command, 0 for none, and before the program that the
// command's words are for, where it is named elsewhere. parts are its words up to each : and
// after the last, where they hold a command each. maybe is where its command begins if a flag
// that is not known has no value, for each of those: the word behind it is read as either.
type toRun struct {
	command, file int
	maybe         []int
	before        []string
	scripts       []script
	parts         []span
}

// mostUnknown is behind how many flags that are not known a command is looked for, and the
// word behind one more is taken for it. Nobody writes as many, and a line of nothing else
// would be read to its end for each.
const mostUnknown = 8

// script is one that a program hands a shell, and which of its words it is in. away is
// one that runs in a container or on another machine, and connects one that is only how
// the program reaches that.
type script struct {
	text           string
	at             span
	away, connects bool
}

// runningOf is how words, a program's from its name on, are told of what it runs, and
// false for a program that only does something itself. One whose command is not known for
// sure is not looked past for it.
func runningOf(words []string) (r running, found toRun, ok bool) {
	for _, r := range runnings(programName(words[0])) {
		if found, ok := r.in(words); ok {
			r.stays = r.stays || len(found.maybe) > 0
			return r, found, true
		}
	}
	return running{}, toRun{}, false
}

// valuedBy are the flags of a program that only runs another which take the word after
// them.
func valuedBy(program string) []string {
	if all := runnings(program); len(all) > 0 {
		return strings.Fields(all[0].valued)
	}
	return nil
}

// in is what words are told as r says, and false where they are not.
func (r running) in(words []string) (found toRun, ok bool) {
	from, ok := r.begins(words)
	if !ok {
		return toRun{}, false
	}
	end := len(words)
	if r.past != "" {
		i := slices.IndexFunc(words[from:], func(w string) bool { return oneOf(w, r.past) })
		if i < 0 {
			return toRun{}, false
		}
		end = from + i
	}
	valued, scripts := strings.Fields(r.valued), strings.Fields(r.scripts)
	named := strings.Split(r.named, "|")
	flags := slices.Concat(valued, strings.Fields(r.pairs), strings.Fields(r.triples), strings.Fields(strings.Join(named, " ")))
	for _, s := range scripts {
		flag, _, _ := strings.Cut(s, "=")
		flags = append(flags, flag)
	}
	i, plain, skip, first := from, false, r.skip, len(named)
	switch {
	case r.past != "" || r.words == noCommand:
		skip = len(words)
	case r.leads && strings.HasPrefix(wordAt(words, from), "-"):
		skip = 0
	}
	hands := func(flag, value string, at int) {
		if text, ok := scriptIn(flag, value, scripts); ok {
			found.scripts = append(found.scripts, script{text: text, at: span{at, at + 1}, away: r.away, connects: r.connects})
		}
	}
	if r.letters && from < end && !strings.HasPrefix(words[from], "-") {
		for _, letter := range words[from] {
			if flag := "-" + string(letter); slices.Contains(flags, flag) && i+1 < end {
				i++
				hands(flag, words[i], i)
			}
		}
		i++
	}
walk:
	for i < end {
		w := words[i]
		switch {
		case w == "--" && !plain:
			plain = true
		case len(w) > 1 && w[0] == '-' && !plain:
			if r.wordy && w[1] != '-' {
				w = "-" + w
			}
			if oneOf(w, r.lone) {
				break
			}
			flag, value, given := flagOf(w, flags)
			if flag == "" && r.listed && !alone(w, r.lone) && i+1 < end && !strings.HasPrefix(words[i+1], "-") {
				if i++; len(found.maybe) == mostUnknown {
					break walk
				}
				found.maybe = append(found.maybe, i)
			}
			if flag != "" && !given {
				if i++; i == end {
					break walk
				}
				value = words[i]
				switch {
				case oneOf(flag, r.pairs):
					i = min(i+1, end-1)
				case oneOf(flag, r.triples):
					i = min(i+2, end-1)
				}
			}
			if way := slices.IndexFunc(named, func(flags string) bool { return oneOf(flag, flags) }); way >= 0 && way <= first {
				first, found.before = way, []string{value}
			}
			hands(flag, value, i)
		case skip > 0:
			if skip--; skip == 0 && r.named != "" {
				i++
				break walk // the rest are the arguments, a flag among them too
			}
		case oneOf(w, r.lone) && !plain:
		case r.words == eachScript:
			found.scripts = append(found.scripts, script{text: w, at: span{i, i + 1}, away: r.away})
		default:
			break walk
		}
		i++
	}
	own := words[from:i]
	if r.asked != "" && !hasFlag(own, r.asked, valued) || r.unless != "" && hasFlag(own, r.unless, valued) {
		return toRun{}, false
	}
	if r.past != "" {
		i = end + 1
	}
	if r.packaged && i < len(words) {
		found.before = []string{packageProgram(words[i], hasFlag(own, "-f --file --expr", valued))}
		if i++; wordAt(words, i) == "--" {
			i++
		}
	}
	if r.named != "" || r.packaged {
		if len(found.before) > 0 {
			found.command = min(i, len(words))
		}
		if found.command == 0 {
			found.maybe = nil
		}
		return found, true
	}
	if i >= len(words) {
		return found, true
	}
	if r.several {
		for at, w := range words[i:] {
			if w == ":" {
				found.parts, from = append(found.parts, span{from, i + at}), i+at+1
			}
		}
		if len(found.parts) > 0 {
			found.parts = append(found.parts, span{from, len(words)})
			return found, true
		}
	}
	switch {
	case r.words == oneScript, r.words == aLine && i == len(words)-1:
		found.scripts = append(found.scripts, script{text: words[i], at: span{i, i + 1}, away: r.away})
	case r.words == allScript:
		found.scripts = append(found.scripts, script{text: strings.Join(words[i:], " "), at: span{i, len(words)}, away: r.away})
	case r.code && (words[i] == "-" || strings.HasSuffix(words[i], ".py") || strings.Contains(words[i], "://")):
		found.file = i
	case len(found.scripts) == 0:
		// What comes after a script is given to it.
		found.command = i
	}
	return found, true
}

// begins is where in words those come that follow what says that the program runs a
// command, and false where nothing does.
func (r running) begins(words []string) (int, bool) {
	if r.sub == "" {
		return 1, true
	}
	for way := range strings.SplitSeq(r.sub, "|") {
		rest, ok := words, true
		for sub := range strings.FieldsSeq(way) {
			var next []string
			if next, ok = after(rest, sub); !ok {
				break
			}
			// A word of these is to the next what the program is to it.
			rest = rest[len(rest)-len(next)-1:]
		}
		if ok {
			return len(words) - len(rest) + 1, true
		}
	}
	return 0, false
}

// alone is whether w, a flag that takes no value for all that is known, has none: it is one of
// lone or a group of such letters, or what it is given is in the same word.
func alone(w, lone string) bool {
	return strings.Contains(w, "=") || w[1] != '-' && !strings.ContainsFunc(w[1:], func(c rune) bool { return !oneOf("-"+string(c), lone) })
}

// packageProgram is the program that is run of the package w, nix's word for one: what is behind
// its # and the last dot there, up to a ^ and the outputs that are asked for, or all of it for the
// name of one in a file. One that names none, and what a project calls a package of its own (.#x),
// say nothing of the program: neither is a name that one has.
func packageProgram(w string, inFile bool) string {
	from, name, given := strings.Cut(w, "#")
	if inFile && !given {
		name = w
	}
	name, _, _ = strings.Cut(name, "^")
	from, _, _ = strings.Cut(from, "?")
	if name == "" || given && (from == "" || from == ".") {
		return "#" + name
	}
	return name[strings.LastIndexByte(name, '.')+1:]
}

// flagOf is which of flags, the ones that take a value, w is or is the group of letters
// of, "" where it is none, and the value that is in the same word.
func flagOf(w string, flags []string) (flag, value string, given bool) {
	name, value, given := strings.Cut(w, "=")
	if slices.Contains(flags, name) {
		return name, value, given
	}
	if strings.HasPrefix(w, "--") {
		i := slices.IndexFunc(flags, func(f string) bool { return shortens(name, f, len("--comm")) })
		if i < 0 {
			return "", "", false
		}
		return flags[i], value, given
	}
	i := valuedLetter(w, flags)
	if i == 0 {
		return "", "", false
	}
	return "-" + w[i:i+1], w[i+1:], i+1 < len(w)
}

// scriptIn is the script that value, a flag's, is or has in it, as scripts say (running).
func scriptIn(flag, value string, scripts []string) (string, bool) {
	for _, s := range scripts {
		name, key, keyed := strings.Cut(s, "=")
		switch i := strings.IndexAny(value, "= "); {
		case name != flag:
		case !keyed:
			return value, true
		case i > 0 && strings.EqualFold(value[:i]+"=", key):
			return value[i+1:], true
		}
	}
	return "", false
}

// hasFlag is whether one of args is one of list, a flag alone, with a value or among the
// letters of a group before one that takes a value.
func hasFlag(args []string, list string, valued []string) bool {
	return slices.ContainsFunc(args, func(w string) bool {
		if len(w) < 2 || w[0] != '-' {
			return false
		}
		name, _, _ := strings.Cut(w, "=")
		if oneOf(name, list) {
			return true
		}
		letters := w
		if i := valuedLetter(w, valued); i > 0 {
			letters = w[:i]
		}
		return w[1] != '-' && slices.ContainsFunc(strings.Fields(list), func(f string) bool {
			return len(f) == 2 && strings.IndexByte(letters, f[1]) > 0
		})
	})
}
