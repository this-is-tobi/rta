package audit

import (
	"strings"
	"testing"
)

// What stands in front of a wildcard is a decision about one program where it is written
// plainly and says what runs. Everything else is a rule for any command, whoever thought of
// the spelling.
func TestARuleForCommandsSaysWhatRunsOrIsForAny(t *testing.T) {
	for want, rules := range map[bool][]string{
		true: {
			// Not one plain command.
			"A=1 *", "A=1 make *", "A=* make", "! *", "- *", "> x *", "2>&1 *", "x; *", "x && *", "x | sh *", "x\n*", "bash\t*",
			`"bash" *`, `b''ash *`, `b\ash *`, "$SHELL *", "`x` *", "(x *", "{ x *", "[ x *", "ba{sh *", "baſh *", "échos *", `git commit -m "*`,
			// A program that runs what it is given, by any name it has.
			"bash *", "BASH *", "bash5 *", "zsh-5.9 *", "python3.12 *", "/bin/sh *", "~/x/bash *", "bas/h *", "/bin/ba/sh *", "ash *", "tcsh *",
			"tsx *", ". *", "source *", "node -r ./x *", "python3 -W ignore *", "bash /-c *", "node --eval *", "bash -c*", "bash -c x*",
			"bash /dev/stdin *", "bash /dev/st/din *", "python3 /proc/self/fd/0 *", "bash /dev/s*", "bash ../../dev/fd/*",
			// One that starts another.
			"timeout *", "timeout 5 *", "timeout 5 sh *", "timeout -k 5 10 *", "nice -n 10 *", "ionice *", "setsid *", "stdbuf -oL *", "chroot / *",
			"unshare *", "flock /x *", "script /dev/null *", "sudo -u root *", "sudo -u *", "sudo -E -- *", "sudo A=1 *", "env -S x *", "env -u A sh *",
			"xargs -n 1 *", "xargs -n 1 sh -c *", "xargs -I {} *", "nohup nice sudo *", "busybox sh *", "command *", "exec -a x *", "noglob *",
			// One that has a shell read its words, where a mark goes on with another command.
			"eval git *", "ssh *", "ssh host *", "ssh host uptime *", "watch git *", "parallel echo *", "trap *", "if *", "coproc *",
			// One that fetches or finds what it runs, in two words or three.
			"npx *", "npx -y *", "npx tsx *", "npx tsx@4 *", "npm exec *", "npm exec -- *", "npm --silent exec *", "npm --prefix x exec *", "npm e/xec *", "npm x *",
			"pnpm dlx *", "yarn exec *", "bun x *", "uv run *", "uv run python *", "uv tool run *", "pipx run *", "poetry run sh *",
			"mise exec *", "mise x node@20 *", "mise x node@20 -- *", "mise exec -- sh *", "docker run *", "docker run --rm img *", "docker exec web *",
			"docker compose exec web *", "kubectl exec *", "kubectl -n x exec pod -- *", "kubectl exec pod -- sh *", "go run *", "deno run *", "deno eval x *",
			"docker-compose exec web *", "nerdctl run x *", "kubectl debug pod *", "conda run -n x *", "conda run -n x python *", "hatch run *", "volta run *", "aws-vault exec x *",
			"op run -- *", "op run --env-file=x -- sh *", "nix run *", "nix shell x -c *", "nix-shell x.nix --run *", "nix develop -c *", "dotnet fsi *", "tmux new -d *", "gh codespace ssh -c x *",
			// And others that run a file, a program or a line.
			"yash *", "xonsh *", "elvish -c *", "sbcl --eval *", "scala -e *", "babashka -e *", "R -e *", "powershell -c *",
			"valgrind *", "lldb -o x *", "firejail --quiet *", "sshpass -p x *", "watchexec -e go *", "entr -r *", "srun -n 4 *", "faketime x *", "hyperfine make *", "mosh x *",
			"python3 -m *", "python3 -m timeit *", "python3 -Im pdb *", "python3 -m poetry run *",
			"nodemon *", "nodemon x.js *", "chokidar src *", "git bisect run *", "git -C x bisect run *", "git submodule foreach *", "cargo watch -x test *", "tmux -L x splitw *",
			"rtk *", "rtk -v *", "rtk bypass *", "rtk proxy *", "rtk --skip-env run *", "rtk err sh *", "setarch x86_64 *", "bwrap --bind / / *", "bwrap --bind / / --setenv A b sh *", "bwrap --overlay up work / *", "bwrap --overlay up work / sh *", "x86_64 *", "i386 -R sh *", "mpirun --mca btl self *", "nix run --override-input a b *",
			"gtimeout 5 *", "genv A=1 sh *", "gosu ada *", "gosu ada sh *", "gosu*", "taskset -c 0,1 *", "sg docker *", "chamber exec a b *", "chamber exec a b -- *", "rta kv exec A=a -- *",
			"oc rsh web *", "oc -n x exec web -- *", "podman compose exec web *", "gnome-terminal --tab -- *", "gcloud beta compute ssh *", "aws --profile x ecs execute-command *",
			// Whatever is in a directory, and from there wherever a path leads.
			"./*", ".venv/bin/*", "scripts/*", "/opt/*", "~/bin/*", "../*", "sudo ./*", "bash scripts/*", "node src/*.js", "npx @x/*",
			// One whose second word is whole, and the wildcard is joined to it.
			"docker exec*", "docker run*", "docker compose exec*", "docker --context x exec*", "kubectl exec*", "kubectl -n x exec*", "uv run*", "npm exec*", "go run*",
			"git bisect run*", "python3 -m pdb*", "sudo docker exec*",
			// A name that can be finished as one of these.
			"b*", "bas?*", "ba?h *", "/usr/bin/p* *", ".venv/bin/py* *", "sudo ba* *", "npx ts* *", "pyth*", "sudo  ba* *",
			"?=1 *", "A?=1 *", "A_*=1 make *", "sudo A?=1 *", "?>x *", "gi*$x *", "gi?\"t *",
			"n?m exec *", "go* run *", "docke? run *", "s?do -u root *", "./b?n/sh *", "./b*/bash *", "?ash -x *", "b?sh -o x *",
		},
		false: {
			"git -C *", "git -C x *", "git -c a=b *", "git -C x status *", "git --no-pager log *", "git bisect start *", "git submodule update *", "git rebase *",
			"kubectl -n *", "npm --prefix *", "docker --context *", "aws --profile x s3 ls *", "sops -d *", "cargo --locked *", "tmux -L x ls *", "oc get *", "adb devices *", "rta kv list *",
			"rtk git *", "rtk git status *", "rtk -v ls *", "rtk bypass make *", "rtk read *", "rtk gain *", "setarch x86_64 make *", "bwrap --bind / / make *", "bwrap --bind bash sh make *", "bwrap --overlay env bash sh make *", "x86_64 make *", "mpirun -np 4 --mca btl self ./x *",
			"gtimeout 5 make *", "genv A=1 make *", "gosu ada make *", "taskset -c 0,1 make *", "taskset 0x3 make *", "rustup run stable cargo test *", "xcrun simctl list *",
			"doppler run -- npm test *", "chamber exec a b -- make *", "rtx x node@20 -- npm test *", "oc exec web -- ls *", "podman compose up *", "rta kv exec A=a -- make *",
			"g* status *", "nodenv *", "gitk *", "attach *", "batches *",
			"docker compose*", "docker execute *", "git bisect*", "kubectl exec-x *", "python3 -m pytest*", "bun ./x *", "bun ./x*", "mise ./x *", "npm --prefix ./x *",
			"git *", "git status *", "git  status *", "git log*", "git*", "ls*", "npm *", "npm*", "npm run *", "npm run test:*", "npm test -- --x=y *", "pnpm test *", "yarn *",
			"go test *", "go test -run=X *", "go build ./... *", "make *", "make CC=gcc *", "cargo test *", "cargo run *", "terraform plan*", "kubectl get *", "docker ps *", "docker compose up *",
			"kubectl -n x get *", "g?t status *", "g*t@2 status *", "n?m test *", "go* test *", "docke? ps *", "b?sh x.sh *", "python3.1? -m pytest *", "?it *", "shred *", "bashful *", "pythonic *", "perldoc *", "timeouts *", "pg_dump *", "tsc *", "phpunit *", "task *",
			"node x.js *", "node scripts/build.js *", "node --test x.js *", "node --import ./a.js x.js *", "python3 x.py *", "python3 -u x.py *", "bash -eux x.sh *", "bash dev/x.sh *",
			"bash scripts/b*", "python3 manage.py*", "source venv/bin/activate *", "./gradlew *", "./gradlew*", "./x/build.sh *", "/usr/bin/git *", "~/go/bin/x *", ".venv/bin/pytest *",
			"python3 -m pytest *", "python3 -W ignore -m pytest *", "python3 -Bm pytest *", "python3 -m venv *", "python3 -m pytes*",
			"timeout 5 make *", "timeout -k 5 10 make *", "timeout 5m go test *", "nice -n 10 make *", "nice -10 make *", "stdbuf -oL make *", "flock -n /x make *",
			"sudo apt *", "sudo -u root apt *", "sudo -E make *", "sudo systemctl status *", "env FOO=1 make *", "env -i FOO=1 make *", "time -p make *", "nohup make *",
			"xargs grep *", "xargs -n 1 grep *", "xargs -n1 grep *", "xargs -0 rm *", "xargs -I {} cp {} *", "command -v *", "arch -arm64 brew *",
			"npx prettier *", "npx -y prettier *", "npx prettier@3 *", "npx prettier*", "npm exec -- prettier *", "npm exec --package=x y *", "pnpm exec eslint *", "yarn dlx x *", "bunx x *",
			"uv run pytest *", "uv run --with x pytest *", "uv run -m pytest *", "uv run python -m pytest *", "uv tool run ruff *", "uvx ruff *", "poetry run pytest *",
			"mise exec -- npm test *", "mise x node@20 -- npm test *", "docker run --rm img ls *", "docker run --rm -v .:/x -w /x node:20 npm test *", "docker exec -it web ls *",
			"docker compose exec web php artisan *", "kubectl exec web -- ls *", "kubectl exec -n x web -- ls *", "go run . *", "go run ./cmd/x *", "go run -race ./cmd/x *", "deno run x.ts *", "deno test *",
			"bun test *", "bun run *",
			"docker-compose exec web ls *", "docker-compose up *", "conda run -n x pytest *", "conda install *", "op run -- make *", "op item get *", "nix build *", "nix flake check *", "dotnet test *",
			"tmux ls *", "gh pr view *", "gh codespace list *", "gcloud compute instances list *", "valgrind ./x *", "srun -n 4 ./x *", "entr make *", "R CMD check *", "racket x.rkt *", "swift build *", "java -jar x.jar *",
		},
	} {
		for _, pattern := range rules {
			c := openCodeConfig{tried: new(int)}
			rule := openCodeRule{action: "shell", resource: pattern, effect: "allow"}
			if _, open := c.letsShell([]openCodeRule{{action: "shell", resource: "*", effect: "ask"}, rule}); open != want {
				t.Errorf("%q lets any command: %v, want %v", pattern, open, want)
			}
		}
	}
}

// Claude Code's are read the same, but for what it does itself: it takes a command apart, and
// passes over a variable in front of one.
func TestARuleOfClaudeCodesSaysWhatRunsOrIsForAny(t *testing.T) {
	for want, rules := range map[int][]string{
		shellInterpreter: {
			"rtk:*", "rtk run -c:*", "timeout:*", "timeout 5:*", "nice -n 10 *", "sudo -u root:*", "xargs -n 1 sh:*", "docker run:*", "docker exec -it web:*", "npm exec:*", "npx tsx:*", "uv run *", "ssh:*",
			"BASH:*", "zsh-5.9:*", `"bash":*`, `b''ash:*`, `b\ash:*`, "$SHELL:*", "A=1 *", "A=1 bash:*", "source:*", "python3 -m:*", "bash /dev/stdin:*",
			"python3 -c 'import json:*", `node -e "x:*`, "sudo * status", "ba*", ".venv/bin/py*",
			"docker exec*", "kubectl exec*", `kubectl -n "$NS" exec*`, "uv run*", "go run*", "npm exec*", "python3 -m pdb*",
			`kubectl --context="a b" exec:*`, `kubectl --context='a "b' exec:*`, `kubectl --context=a\ b exec:*`, `kubectl --context='a\' exec:*`, `kubectl --context="a\" b" exec:*`, `kubectl "-n" x exec:*`, `kubectl "--context=x" ex"ec":*`,
			`env A="x y" bash:*`, `A="x y" bash:*`, `sudo "-u" root *`, `sudo "--" *`, `bash "-c":*`, `python3 "-c" *`, `python3 -c"import m" *`, `python3 -c"import m" x *`, `bash "/dev/stdin" *`,
			`bash "/dev/s*`, `docker exec "my web" *`, `docker exec "my web" sh:*`, `timeout 5 "/my x/bash":*`, `sudo "$X" *`, `sudo "a$X" *`, `sudo "a"'$X' *`, `sudo "a"&"b" *`,
			`"bash*`, `"/bin/ba*`, `nice "ba*`, `$SHELL*`, `"$SHELL*`, `sudo $S*`, "`x*",
			"gtimeout:*", "gtimeout*", "gosu*", "gosu ada:*", "git bisect run:*", `kubectl -n "$NS" exec:*`, `kubectl -n "a b" exec:*`,
		},
		shellAnyPath: {"./scripts/*", ".venv/bin/*", "bash scripts/*", "sudo ./*"},
		shellScoped: {
			"A=1 make:*", "A=$X psql *", `A="x y" psql *`, "timeout 5 make:*", "sudo -u root apt:*", "xargs -n 1 grep:*", "npx -y prettier:*", "npm:*", "npm run:*", "git * main", "docker compose up:*",
			"for f in:*", "do echo:*", "if:*", `git commit -m "x:*`, "curl -H 'A: b' *", "[ -f x ] *", "bas/h:*", "command -v:*", "./gradlew:*", "source venv/bin/activate && python *", "uv run pytest:*",
			"docker compose*", "docker ./exec *", "mise ./x *", "bun ./x*", `docker "my exec" *`, `kubectl --context="a exec b" get:*`, `kubectl --context="a b" get:*`, `kubectl -n "a exec *`, `kubectl -n "$NS" get exec:*`, `mise exec x "--" make:*`,
			`env A="x y" make:*`, `env A="x sh" make:*`, `A="x bash" make:*`, `sudo "/my x/make" *`, `docker exec "my web" ls:*`, `"/my x/make" *`, `"make*`, `git commit -m "bash *`,
			"git -C:*", `git -C "$DIR":*`, `git -C "$DIR" status:*`, `git -c "core.pager=less -R" log:*`, `kubectl -n "$NS" get:*`, "g* status", "go*", "git*", "gosu ada make:*",
		},
	} {
		for _, rule := range rules {
			if got := shellRule("Bash(" + rule + ")"); got != want {
				t.Errorf("%q is %d, want %d", rule, got, want)
			}
		}
	}
}

// Read word by word, so one of any length takes as long as it is long.
func TestARuleOfManyWordsIsReadToItsEnd(t *testing.T) {
	flags := strings.Repeat("-x ", 100_000)
	for rule, want := range map[string]reach{"sudo " + flags: reachAny, "sudo " + flags + "x make ": reachNamed, "env " + strings.Repeat("/", 100_000) + "x ": reachNamed} {
		if got := frontOf(rule, true).leaves(); got != want {
			t.Errorf("%.12s…: %v, want %v", rule, got, want)
		}
	}
}
