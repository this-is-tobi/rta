# How this repository is built, checked and released.
#
# `make help` lists every target with its description. The listing is read out
# of this file, so it cannot drift from what is actually here the way a
# hand-maintained one does.
#
# One module: rta itself, `./cmd/rta`, plus `examples/plugin-hello`, which has
# no go.mod of its own and compiles as part of it. The eleven first-party
# plugins are separate modules in github.com/this-is-tobi/rta-plugins — a
# first-party plugin consumes the SDK exactly as a stranger's would, from a
# released rta, and that repository's Makefile builds, checks and releases
# them.

.DEFAULT_GOAL := help

# ---------------------------------------------------------------------------
# Knobs
# ---------------------------------------------------------------------------

# Where `install` puts the binary: the same place `go install` uses.
BINDIR ?= $(shell go env GOBIN)
ifeq ($(BINDIR),)
BINDIR := $(shell go env GOPATH)/bin
endif

# Local build output. Deliberately not `dist/`, which is GoReleaser's and
# which `snapshot` empties.
BUILDDIR ?= bin

# `--tags` without `--always`: with no tag in reach this fails and the version
# stays `dev`, which is the honest answer for a build off a branch. The commit
# is reported separately — the Go toolchain records it in every binary built
# from a checkout and `rta --version` reads it back — so a bare hash here
# would only print the same thing twice.
VERSION ?= $(shell git describe --tags --dirty 2>/dev/null || echo dev)

# Release flags on the ordinary build, because the ordinary build is what
# people run and what a release ships. -w drops DWARF and -s the symbol table:
# 21 MB of a 71 MB binary, none of which a user of a CLI reads. A panic still
# prints a full stack trace with function names and line numbers — that comes
# from pclntab, which stays. -trimpath keeps the build machine's directory
# layout out of the artifact, which is both smaller and nobody else's
# business. Debugging with dlv wants a plain `go build` without these.
#
# One `-ldflags` holding every flag, not one per flag. `go build` keeps the
# last `-ldflags` and discards the rest, so the `-ldflags=-s -ldflags=-w` this
# variable used to hold applied `-w` alone and left the symbol table in. It
# cost nothing only because nothing referenced the variable either — the two
# build lines spelled the flags out correctly by hand.
# grpc's request tracing, which rta never turns on, imports html/template, and
# a template calls methods by name: one such call anywhere in a binary makes
# the linker keep every exported method of every type it can reach. grpc has a
# build tag to leave the tracing out, and with it the release binary is about
# a tenth smaller. Every build that ships passes it (buildtags_test.go).
BUILD_TAGS := grpcnotrace

GOBUILD_CORE := go build -trimpath -tags $(BUILD_TAGS) -ldflags "-s -w -X main.version=$(VERSION)"

# The trees that make up the root module.
#
# `./examples` is in this list and was missing from the one it replaces.
# examples/plugin-hello has no go.mod — it is part of this module, not a
# separate one — so it compiles under `go build ./...` and was the single
# directory nothing formatted. It is also the first Go a plugin author reads.
FMT_PATHS := ./builtin ./cmd ./examples ./internal ./pkg

# Every target a release ships. Cross compilation is host-independent, so this
# runs once rather than per runner, and it builds to /dev/null: what it checks
# is that the build constraints resolve, not that the binary runs.
#
# **A laptop can check this and nobody did.** Platform files come in pairs
# here, a `_linux.go` beside a `_darwin.go`, and each compiles on the machine
# it was written on and says nothing about its twin: a symbol only one of them
# defines, or a syscall type whose fields differ between the two kernels, is a
# package that does not build on the other platform at all. Nothing else builds
# for a platform other than the one the author is sitting on, so without this a
# break like that surfaces on release day.
CROSS_TARGETS := darwin/arm64 darwin/amd64 linux/arm64 linux/amd64

# The wire contract. buf compiles .proto in pure Go and both generator plugins
# are `go run`, so the only thing anybody needs installed is the Go toolchain —
# no protoc, no buf binary, no registry account. Versions are pinned in
# proto/buf.gen.yaml: generated code that moves because somebody's toolchain
# moved is a diff nobody authored.
BUF := go run github.com/bufbuild/buf/cmd/buf@v1.47.2

# Installed if you have it, downloaded on demand if you do not — the same deal
# as buf, so a release can be rehearsed on a clean machine.
GORELEASER ?= $(shell command -v goreleaser 2>/dev/null)
ifeq ($(GORELEASER),)
GORELEASER := go run github.com/goreleaser/goreleaser/v2@v2.18.0
endif

# The linter, at the version CI's reusable lint workflow is told to install
# (GOLANGCI_LINT_VERSION in ci.yml), so a finding here is a finding there and
# neither is a surprise about the tool's version. Installed under .tools on
# first use rather than run through `go run`: `make lint` also lints the tree
# as linux, and `go run` under GOOS=linux cross-builds the linter itself into
# a binary this machine cannot execute. Override GOLANGCI with a path to use
# another build.
# renovate: datasource=go depName=github.com/golangci/golangci-lint/v2
GOLANGCI_VERSION := v2.16.0
TOOLS := $(CURDIR)/.tools
GOLANGCI ?= $(TOOLS)/golangci-lint-$(GOLANGCI_VERSION)

# helm-docs, the same way: built from source at the release CI's lint-helm
# and update-helm-chart workflows build it at, so a README regenerated here
# is the README CI compares against. `go install` verifies the module
# against the Go checksum database, which is what a container image pulled
# by tag never was, and needs no Docker daemon. The footer of every README
# names the version, and a bare `go install` leaves that stamp empty — so
# the build carries the same -X main.version the upstream release does, or
# every regeneration would drop the last line.
# renovate: datasource=go depName=github.com/norwoodj/helm-docs
HELM_DOCS_VERSION := v1.16.1
HELM_DOCS ?= $(TOOLS)/helm-docs-$(HELM_DOCS_VERSION)

# Colours, unless the caller said not to. NO_COLOR is the convention, and
# `make help | tee NOTES` should not paste escape codes into somebody's notes.
ifdef NO_COLOR
CYAN  :=
BOLD  :=
RESET :=
else
CYAN  := \033[36m
BOLD  := \033[1m
RESET := \033[0m
endif

##@ General

help: ## Print this help
	@awk 'BEGIN {FS = ":.*##"} \
		/^##@/ { printf "\n$(BOLD)%s$(RESET)\n", substr($$0, 5); next } \
		/^[a-zA-Z0-9_-]+:.*##/ { printf "  $(CYAN)%-20s$(RESET) %s\n", $$1, $$2 }' \
		$(MAKEFILE_LIST)
	@printf "\n$(BOLD)Notes$(RESET)\n"
	@printf "  Installed here:                          %s\n" "$(BINDIR)"
	@printf "  Version this build would stamp:          %s\n\n" "$(VERSION)"

##@ Setup

setup: download ## Fetch the module's dependencies — the one command after cloning
	@printf "\nReady. $(CYAN)make build$(RESET) for ./rta, $(CYAN)make help$(RESET) for everything else.\n"

download:
	go mod download

tidy: ## Tidy go.mod and go.sum
	go mod tidy

fmt: ## Format every Go file in the repository
	gofmt -w $(FMT_PATHS)

##@ Build

build: ## Build ./rta
	$(GOBUILD_CORE) -o rta ./cmd/rta

install: ## Install rta where `go install` puts it
	go install -trimpath -tags $(BUILD_TAGS) -ldflags "-s -w -X main.version=$(VERSION)" ./cmd/rta

cross: ## Compile every release target and discard the output
	@for t in $(CROSS_TARGETS); do \
		os=$${t%/*}; arch=$${t#*/}; \
		echo "==> $$t"; \
		GOOS=$$os GOARCH=$$arch go build -tags $(BUILD_TAGS) -o /dev/null ./cmd/rta || exit 1; \
	done

# Needs a git remote, even though it publishes nothing: GoReleaser reads the
# remote to work out what it would be releasing against, and refuses with `no
# remote configured to list refs from` without one. Nothing else in this file
# cares, so on a checkout that has no remote yet this is the one target that
# will not run.
snapshot: ## Rehearse a release locally — every archive and package, no tag, nothing published
	$(GORELEASER) release --snapshot --clean

size: build ## Build rta and report what it weighs
	@printf "\n$(BOLD)%-26s %10s$(RESET)\n" "ARTIFACT" "SIZE"
	@ls -l rta | awk '{ printf "%-26s %7.2f MB\n", $$NF, $$5/1048576 }'
	@printf "\nEvery plugin is a separate binary from rta-plugins, so the ones nobody installs cost nothing.\n\n"

# Binary size is a stated constraint (AGENTS.md), and until now it was a
# constraint nobody could fail: `make size` reports, it does not refuse. This
# does. The ceiling is on the linux/amd64 release binary, stripped the way a
# release strips it, because that is the one that ships in the image and the
# one most people download — measured 35.5 MB at v0.18.0 with 20 built-in
# plugins and 37.0 MB at v0.28.0. A ceiling, not a budget: a change that adds
# weight says in its commit what the weight bought, and a capability that could
# be a plugin costs nothing to the people who never install it. Raise it here,
# on purpose, with what needed it named in the commit.
#
# It also holds what no other check sees. An import that calls methods by name
# (text/template, html/template, net/rpc's server, grpc's tracing) stops the
# linker from dropping the methods nothing calls, and the binary grows by
# megabytes that no line of the change explains. `go build -ldflags=-dumpdep
# ./cmd/rta 2>&1 | grep ReflectMethod` names who brought it back.
SIZE_LIMIT_MB ?= 40

size-check: ## Fail if the linux/amd64 release binary exceeds SIZE_LIMIT_MB
	@mkdir -p $(BUILDDIR)
	@GOOS=linux GOARCH=amd64 CGO_ENABLED=0 $(GOBUILD_CORE) -o $(BUILDDIR)/rta-size-probe ./cmd/rta
	@size=$$(wc -c < $(BUILDDIR)/rta-size-probe | tr -d ' '); \
	limit=$$(( $(SIZE_LIMIT_MB) * 1048576 )); \
	printf "linux/amd64 stripped: %d.%02d MB (ceiling %d MB)\n" $$((size/1048576)) $$((size%1048576*100/1048576)) $(SIZE_LIMIT_MB); \
	rm -f $(BUILDDIR)/rta-size-probe; \
	if [ "$$size" -gt "$$limit" ]; then \
	  echo "size-check: the binary exceeds SIZE_LIMIT_MB; raise the ceiling deliberately or drop what grew it"; exit 1; \
	fi

# Rewrites the official index's pin in Dockerfile.full's RTA_INDEXES line.
# Deciding *what* it should be is deliberately not this target's job — which
# commit of rta-plugins is newest is a question for whoever runs it, or for
# bump-plugins.yml, which asks GitHub — and keeping that lookup out of here
# is what lets the rewrite stay mechanical enough to trust. Only the official
# entry's ref moves; every other entry on the line is somebody's own and is
# left exactly as written.
#
# Through the environment rather than `$(REF)` in the recipe, because make
# expands a recipe's variables as *text* into the line it hands /bin/sh: a
# value spelled inline could close awk's quote and run. So it stays a value
# the shell expands rather than a string the shell parses, and awk takes it
# with -v for the same reason: never spliced into the program text.
bump-index: export BUMP_INDEX_REF := $(REF)
bump-index: ## Pin Dockerfile.full's official index at REF (a commit of rta-plugins)
	@test -n "$$BUMP_INDEX_REF" || { echo "bump-index needs REF=<commit>"; exit 1; }
	@printf '%s' "$$BUMP_INDEX_REF" | grep -qE '^[0-9a-f]{40}$$' || \
	  { echo "bump-index needs REF to be a 40-character commit sha, got '$$BUMP_INDEX_REF' — RTA_INDEXES is space-separated, so anything else in it would add an index rather than break the pin"; exit 1; }
	@awk -v ref="$$BUMP_INDEX_REF" '{ \
	  if ($$0 ~ /^ARG RTA_INDEXES="/) { \
	    n = split(substr($$0, 18, length($$0) - 18), entries, " "); line = ""; \
	    for (i = 1; i <= n; i++) { \
	      e = entries[i]; \
	      if (e ~ /^official(@|$$)/) e = "official@" ref; \
	      line = line (i > 1 ? " " : "") e; \
	    } \
	    print "ARG RTA_INDEXES=\"" line "\""; \
	  } else print }' Dockerfile.full > Dockerfile.full.tmp && mv Dockerfile.full.tmp Dockerfile.full

##@ Test

# -count=1 as everywhere below: a run whose result Go may use again writes a list of every
# file that its tests looked at, 200 MB of it for the large packages, and spends minutes on
# checking the one of the run before.
test: ## Run the root module's tests
	go test -count=1 ./...

# What a change to shared state should be checked against: no cached results,
# no ordering luck, no data races. All three have caught something real. CI
# runs this pass as the two halves below.
HARD_FLAGS := -count=1 -race -shuffle=on

hard: ## Run them with no cache, shuffled, under the race detector
	go test $(HARD_FLAGS) ./...

# The passes CI makes beside the race pass, on the machines that read the host
# and for the coverage profile: no race detector, and the slowhost tag for the
# wider bounds a busy machine needs on starting a plugin and on waiting for a
# lock (internal/pluginhost/slow.go and internal/filelock/slow.go say why).
PLAIN_FLAGS := -count=1 -shuffle=on -tags slowhost

test-plain: ## The suite as CI runs it on arm64 Linux, and on macOS in the three pieces below
	go test $(PLAIN_FLAGS) ./...

# `hard` and `test-plain`, in the pieces CI runs on machines of their own at
# once: two packages, sliced by SHARD below, and the rest. One package, the
# terminal screens' (internal/render/tui), is the longest by a wide margin:
# hundreds of in-process terminal programs, one after the other, and raced it is
# expected to take about as long as the rest of the module does on a runner of
# its own. The rest is taken as what is left, so the pieces are a partition of
# the module whatever is added to it and nothing can fall between them. If a
# package named here is renamed, its piece fails and the rest runs everything,
# which is slower and still complete.
#
# The plain pass is in the same three pieces on macOS alone. The runner there
# is the slowest by far (the suite took 8 minutes where arm64 took 3), and in
# one job it was the one the pipeline waited for. One partition for both
# passes, so a package moved between pieces moves for both.
SLICE_TUI := ./internal/render/tui
SLICE_APP := ./internal/app

# SHARD=i/n runs the i-th of n slices of one package's tests, dealt out by name
# in the order the files list them. The two packages named here are the race
# pass's longest by a wide margin, and they run serially — their tests set
# environment variables, which t.Parallel refuses — so the only way to make
# either shorter is to run part of it on another runner. The names come from
# the test files and not from `go test -list`, which would build the package
# once more for no other purpose; a name that does not run on this platform is
# one -run matches nothing with. Every top-level test, fuzz target and example
# is dealt into exactly one slice, so the slices together are the package.
# $(1) is the pass's flags and $(2) the package.
define test_slice
	@pattern=; \
	if [ -n "$(SHARD)" ]; then \
	  names=$$(grep -h -E '^func (Test|Fuzz|Example)[A-Za-z0-9_]*[(]' $(2)/*_test.go | \
	    sed -E 's/^func ([A-Za-z0-9_]+).*/\1/' | sort -u); \
	  slice=$$(printf '%s\n' "$$names" | \
	    awk -v s="$(SHARD)" 'BEGIN { split(s, p, "/") } (NR - 1) % p[2] == p[1] - 1' | paste -sd'|' -); \
	  test -n "$$slice" || { echo "SHARD=$(SHARD) of $(2) holds no test"; exit 1; }; \
	  pattern="^($$slice)$$"; \
	fi; \
	go test $(1) $${pattern:+-run "$$pattern"} $(2)
endef

# Every package but the two sliced ones. -e keeps a package that does not load
# in the list, so that `go test` fails on it by name instead of the list quietly
# leaving it out; an empty list is an error and not a pass. $(1) is the flags.
#
# PART=internal takes the packages under internal/ and PART=others the ones that
# are not, for two runners: raced, they are about as long as each other. The cut
# is a folder and not every second package as SHARD deals tests out, because a
# few packages hold most of the time and one package added would deal them all
# to the same side. The second part is what the first leaves, so here too
# nothing falls between them, and another word is an error.
define test_rest
	@case "$(PART)" in \
	  "") from=./...; less="" ;; \
	  internal) from=./internal/...; less="" ;; \
	  others) from=./...; less=./internal/... ;; \
	  *) echo "PART=$(PART): internal, others, or nothing for both"; exit 1 ;; \
	esac; \
	pkgs=$$(go list -e $$from | grep -v -x -F "$$(go list -e $(SLICE_TUI) $(SLICE_APP) $$less)"); \
	test -n "$$pkgs" && go test $(1) $$pkgs
endef

hard-tui: ## `hard` over the one package that takes longest (SHARD=i/n for a slice)
	$(call test_slice,$(HARD_FLAGS),$(SLICE_TUI))

hard-app: ## `hard` over the command tree's package (SHARD=i/n for a slice)
	$(call test_slice,$(HARD_FLAGS),$(SLICE_APP))

hard-rest: ## `hard` over every other package (PART=internal or others for half)
	$(call test_rest,$(HARD_FLAGS))

plain-tui: ## `test-plain` over the terminal screens' package (SHARD=i/n for a slice)
	$(call test_slice,$(PLAIN_FLAGS),$(SLICE_TUI))

plain-app: ## `test-plain` over the command tree's package (SHARD=i/n for a slice)
	$(call test_slice,$(PLAIN_FLAGS),$(SLICE_APP))

plain-rest: ## `test-plain` over every other package (PART=internal or others for half)
	$(call test_rest,$(PLAIN_FLAGS))

# The tests `hard` never builds. A bound on time or on allocations means nothing
# under the detector, so the files that hold one are tagged !race, and on a
# machine that makes the race pass alone nothing would run them. They are found
# by asking go for the test files with the detector and without, so a new one
# is in this pass by itself, and finding none is an error and not a pass.
TEST_FILES := {{range .TestGoFiles}}{{$$.Dir}}/{{.}}{{"\n"}}{{end}}{{range .XTestGoFiles}}{{$$.Dir}}/{{.}}{{"\n"}}{{end}}

plain-unraced: ## `test-plain` over the tests that `hard` leaves out (files tagged !race)
	@raced=$$(go list -e -race -f '$(TEST_FILES)' ./...); \
	files=$$(go list -e -tags slowhost -f '$(TEST_FILES)' ./... | grep -v -x -F "$$raced"); \
	test -n "$$files" || { echo "no test file is left out of the race pass"; exit 1; }; \
	names=$$(grep -h -E '^func (Test|Fuzz|Example)[A-Za-z0-9_]*[(]' $$files | \
	  sed -E 's/^func ([A-Za-z0-9_]+).*/\1/' | sort -u | paste -sd'|' -); \
	test -n "$$names" || { echo "the files tagged !race hold no test"; exit 1; }; \
	go test $(PLAIN_FLAGS) -run "^($$names)$$" $$(for f in $$files; do dirname "$$f"; done | sort -u)

# The example plugin in the languages that are not Go, each built by the tools of its own: Node with
# npm, Rust with cargo, Python with pip. Nothing else here needs any of them, so `test` leaves this
# out and says so. Everything they download is pinned by a lock file with its digest, and none of it
# runs a script of its own as it is installed.
examples: ## Build the example plugin in TypeScript, Rust and Python
	cd examples/plugin-hello-typescript && bun install --frozen-lockfile --ignore-scripts && bun run build
	cd examples/plugin-hello-rust && cargo build --release --locked
	examples/plugin-hello-python/build.sh

examples-test: examples ## Hold each of them to the one in Go, through rta
	RTA_EXAMPLES=1 go test $(PLAIN_FLAGS) -run '^TestTheExampleIsTheSamePluginInEveryLanguage$$' ./internal/pluginhost

# What CI's Go jobs compile, compiled and nothing run, for cache.yml to save on
# main: a pull request restores what main saved, and nothing another pull
# request did. One target for each set of flags, because go keeps a build for
# each: a job whose flags none of these has finds the cache and compiles
# everything all the same.
#
# -exec=true builds each test binary and hands it to `true`: no test runs, and go
# records no result that a later run could take for a pass.
cache-race: ## Compile what the race pass compiles, and run nothing
	go test $(HARD_FLAGS) -exec=true ./...

cache-plain: ## Compile what the plain passes compile, and run nothing
	go test $(PLAIN_FLAGS) -exec=true ./...

# The flags of a release (.goreleaser.yaml), which the size check has too, and
# vet for the linter.
cache-builds: vet ## Compile what the linter and the release builds compile
	@for t in $(CROSS_TARGETS); do \
		os=$${t%/*}; arch=$${t#*/}; \
		echo "==> $$t"; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch $(GOBUILD_CORE) -o /dev/null ./cmd/rta || exit 1; \
	done

vet: ## go vet the root module
	go vet ./...

$(TOOLS)/golangci-lint-%:
	GOBIN=$(TOOLS) go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$*
	mv $(TOOLS)/golangci-lint $@

$(TOOLS)/helm-docs-%:
	GOBIN=$(TOOLS) go install -trimpath -ldflags "-s -w -X main.version=$(patsubst v%,%,$*)" \
	  github.com/norwoodj/helm-docs/cmd/helm-docs@$*
	mv $(TOOLS)/helm-docs $@

# CI lints on linux and most of the work here happens on macOS. A conversion
# that one port's syscall types need and another's do not is a finding on
# exactly one of them, so the tree is linted as the host and as linux both.
lint: $(GOLANGCI) ## golangci-lint, with .golangci.yml's linters, as the host and as linux
	$(GOLANGCI) run ./...
	GOOS=linux $(GOLANGCI) run ./...

# Every fuzz target of the module: the parsers that read hostile bytes, the ones that
# decide what a question or a receipt says of a command, and the terminal UI, which is
# sent whatever a keyboard can. `go test` runs their seed corpora on every ordinary run;
# this is the mutating run, which a pull request does not pay for and the scheduled scan
# does.
#
# The targets are read from the test files, by the shape Go itself knows one by, and not
# from a list here. There was one, and a target written beside its parser and left off it
# was fuzzed by nobody, with nothing to say so.
#
# FUZZTIME is per target. FUZZ takes the targets whose name holds that text, to look into
# one; a text that no name holds is an error and not a pass. SHARD=i/n takes the i-th of n
# slices, dealt out by turns as the test slices above are, for as many runners: a target
# has every core of the one it runs on, so two on one runner would share its time and not
# save any. The slices together are every target.
FUZZTIME ?= 20s

# FUZZMINIMIZETIME bounds how long each new input is minimized. Go's default
# is 60 s for every input that finds new coverage, during which nothing is
# fuzzed and the progress line reads 0 execs/sec as if the run had hung: a
# target that keeps finding coverage spent whole runs that way. Five runs per
# input leave the time to fuzzing; what they cost is a corpus less reduced,
# and a failing input saved closer to how it was found.
FUZZMINIMIZETIME ?= 5x

# The targets after one that fails are fuzzed as well, or what it found hides what they
# would have, for as long as nobody has fixed it. What was found is printed: Go writes
# the input to a file beside the test and says its name, and a runner is thrown away with
# the file.
fuzz: ## Fuzz every target for FUZZTIME each (FUZZ=text for some, SHARD=i/n for a slice)
	@targets=$$(grep -r -E '^func Fuzz[A-Za-z0-9_]*[(]' --include='*_test.go' . | \
	    sed -E 's/^(.*)\/[^/]*_test\.go:func ([A-Za-z0-9_]+).*/\1:\2/' | \
	    grep -E ':[A-Za-z0-9_]*$(FUZZ)[A-Za-z0-9_]*$$' | sort | \
	    awk -v s="$(or $(SHARD),1/1)" 'BEGIN { split(s, p, "/") } (NR - 1) % p[2] == p[1] - 1'); \
	test -n "$$targets" || { echo "fuzz: FUZZ=$(FUZZ) SHARD=$(SHARD) holds no target"; exit 1; }; \
	failed=""; for t in $$targets; do \
		pkg=$${t%%:*}; name=$${t#*:}; \
		echo "==> $$pkg $$name"; \
		go test $$pkg -run '^$$' -fuzz="^$$name\$$" -fuzztime=$(FUZZTIME) \
			-fuzzminimizetime=$(FUZZMINIMIZETIME) || failed="$$failed $$t"; \
	done; \
	test -n "$$failed" || exit 0; \
	git ls-files --others --exclude-standard -- '*/testdata/fuzz/*' | \
		while IFS= read -r input; do echo "==> $$input"; cat "$$input"; done; \
	echo "fuzz: failed:$$failed"; exit 1

check: vet hard ## vet, then the hard test run

fmt-check: ## Fail if anything is unformatted — `make fmt` fixes it
	@out=$$(gofmt -l $(FMT_PATHS)); \
	if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out" | sed 's/^/  /'; exit 1; fi

# The profile a laptop writes comes from the one pass it makes: no cached
# results, shuffled, under the race detector, in one run, so the verdict and
# the numbers are one execution (`hard` is the same flags without the profile).
# CI asks the two questions apart and side by side, the detector without the
# profile and the profile without the detector, because the atomic profile the
# detector requires costs about a third on top of it and a plain one a few
# percent. -coverpkg because most of internal/ is exercised from other
# packages' tests; without it the shared code reads as untested when it is not.
#
# This was a second, plain `go test` after `hard`, and the one pass that ran
# without the race build's wider bounds on
# starting a plugin (internal/pluginhost/slow.go). On a loaded laptop the
# first run of a freshly built plugin outlasts the five seconds a real start
# is given, because macOS looks at a new executable the first time it runs,
# and the tests in internal/plugindist and internal/pluginhost that start one
# failed there and nowhere else, while the race pass before it, and CI, passed
# the same tests. The end-to-end binary in cmd/rta is built without -race in
# either pass, and gets the same bounds from the slowhost tag, which the plain
# passes CI makes now (`test-plain`) carry for the same reason.
coverage: ## Coverage across the whole root module, in one race-detector pass
	go test $(HARD_FLAGS) -coverpkg=./... -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out | tail -1

coverage-html: coverage ## ... and write coverage.html to open in a browser
	go tool cover -html=coverage.out -o coverage.html
	@echo "wrote coverage.html"

# Everything CI runs, so a green laptop means a green pipeline.
#
# That sentence was false in both directions and had been since the proto was
# frozen: this target called proto-lint, which the pipeline did not, and
# neither called proto-check — the gate that actually enforces the freeze. A
# renumbered field passed gofmt, vet, build and the full race suite.
#
# fmt-check runs first now rather than last. Learning that a file is
# unformatted after the whole race suite has run is learning it ten minutes
# too late.
#
# The tests run once, in `coverage`, which carries `hard`'s flags. CI asks the
# same questions in runs of their own: the race pass in two halves, the profile
# from a plain run, and the suite plain on the other two machines. Those plain
# passes are `test-plain`, which this target does not run, so a failure that
# exists only without the race detector shows on a laptop only when that is
# run.
ci: fmt-check vet lint coverage proto-lint proto-check cross size-check ## Everything CI runs but its plain test passes
	@printf "\nci: green — every gate the pipeline runs, but its plain test passes (make test-plain).\n\n"

##@ Protocol

# Generated files are committed. A plugin author must be able to build against
# the contract with `go get`, and `go install ./cmd/rta` must work on a machine
# that has never heard of protobuf.
proto: ## Regenerate the contract's Go code from proto/
	cd proto && $(BUF) generate

proto-lint: ## Lint the .proto files
	cd proto && $(BUF) lint

# Against main rather than the working tree, so it answers "is this release
# compatible" and not "did I edit anything since the last run".
proto-check: ## Refuse a change that breaks a plugin already compiled against v1
	cd proto && $(BUF) breaking --against '../.git#branch=main,subdir=proto'

##@ Chart

CHART_DIR ?= charts/rta

# The chart's values schema does not restate what a config file may hold — it
# embeds the schema rta already publishes.
#
# Without this there would be two hand-maintained descriptions of the same
# shape, in this repository and in the chart beside it, and they would drift the
# first time a config key was added and only one of them was updated. The
# failure that drift produces is the quiet kind: `helm install` accepts a values
# file whose config block rta will reject, or refuses one rta would have been
# happy with, and either way the message names the wrong thing.
#
# What is embedded is the envelope. A `plugins:` section holds keys each plugin
# declares about itself, and those stay open objects here exactly as they are
# there — `rta doctor` remains the deep validator, and the Kind-cluster install
# is where it gets to run against what the chart rendered.
#
# The `$$ref`s are rewritten because rta's schema refers to its own definitions
# from the document root (`#/$$defs/profile`), and nested under this chart's
# `rtaConfig` that path resolves against the chart's root instead — silently, to
# nothing, leaving those subtrees unvalidated rather than erroring.
define CHART_SCHEMA_PY
import json, pathlib, sys

check = "--check" in sys.argv
chart = pathlib.Path(sys.argv[1])
config = json.loads(pathlib.Path(sys.argv[2]).read_text())

config.pop("$$schema", None)


def rewrite(node):
    if isinstance(node, dict):
        ref = node.get("$$ref")
        if isinstance(ref, str) and ref.startswith("#/$$defs/"):
            node["$$ref"] = ref.replace("#/$$defs/", "#/$$defs/rtaConfig/$$defs/", 1)
        for value in node.values():
            rewrite(value)
    elif isinstance(node, list):
        for value in node:
            rewrite(value)


rewrite(config)

values = json.loads(chart.read_text())
if check:
    if values["$$defs"]["rtaConfig"] != config:
        sys.exit(
            "chart values schema is stale: its embedded config schema no longer "
            "matches `rta config schema`. Run `make chart-schema`."
        )
    print("chart-schema-check: the embedded config schema matches `rta config schema`.")
else:
    values["$$defs"]["rtaConfig"] = config
    chart.write_text(json.dumps(values, indent=2) + "\n")
    print("wrote", chart)
endef
export CHART_SCHEMA_PY

# `rta config schema` describes the machine it runs on as much as the checkout
# it was built from. Every plugin it finds — on $PATH, in the system root, in
# the data directory's store — and has been told to trust is launched and
# described, and its keys join the schema under `plugins:`. CI's runner has
# none, so the schema it compares with is the built-in catalogue alone, and a
# laptop with the first-party plugins installed generated several hundred
# lines more: `make chart-schema` wrote a file the pipeline then refused, and
# `make chart-schema-check` failed, blaming the checkout, on exactly the
# machines that had something installed and on no others.
#
# So the command runs on a machine of its own making: a data directory, a
# system root and a config file made empty for the run and removed after it.
# Nothing is trusted there, so nothing is launched, and what comes out is the
# same on every machine and the same as CI's. A plugin on $PATH is found and
# left alone for the same reason: trust is what launches it, and trust is
# recorded in the data directory and the system root, both of them empty here.
#
# The three variables are set on that one command and not exported. Exported,
# they would reach every other target a `make ci` runs, and the test suites that
# read them would run on an empty machine too.
#
# The directory goes when the shell exits, and a signal is turned into an exit
# first: dash, which is the sh Linux gives make, ends on SIGINT, SIGTERM or
# SIGHUP without running an EXIT trap, so a cancelled `make` left the directory
# behind there. SIGKILL cannot be caught, and `make clean` removes what that
# leaves.
#
# Regenerated on every run, which is why the name is among the phony targets at
# the end of this file: nothing about the file the last run left says the next
# one would be the same. The directory is made fresh and unique, under
# BUILDDIR, so two runs at once do not share it.
CONFIG_SCHEMA := $(BUILDDIR)/config.schema.json

$(CONFIG_SCHEMA):
	@mkdir -p $(BUILDDIR)
	@sealed=$$(mktemp -d "$(abspath $(BUILDDIR))/config-schema.XXXXXX") && trap 'rm -rf "$$sealed"' EXIT && trap 'exit 1' INT TERM HUP && \
	  mkdir "$$sealed/data" "$$sealed/system" && : > "$$sealed/config.yaml" && \
	  RTA_DATA_DIR="$$sealed/data" RTA_SYSTEM_DIR="$$sealed/system" RTA_CONFIG="$$sealed/config.yaml" \
	  go run ./cmd/rta config schema > $@

chart-schema: $(CONFIG_SCHEMA) ## Embed `rta config schema` into the chart's values schema
	@python3 -c "$$CHART_SCHEMA_PY" $(CHART_DIR)/values.schema.json $(CONFIG_SCHEMA)

chart-schema-check: $(CONFIG_SCHEMA) ## Fail if the chart's embedded config schema has drifted
	@python3 -c "$$CHART_SCHEMA_PY" $(CHART_DIR)/values.schema.json $(CONFIG_SCHEMA) --check

chart-lint: chart-schema-check ## Lint the chart and validate values.yaml against its schema
	helm lint $(CHART_DIR) --values $(CHART_DIR)/ci/test-values.yaml
	helm template rta $(CHART_DIR) --values $(CHART_DIR)/ci/test-values.yaml >/dev/null

chart-docs: $(HELM_DOCS) ## Regenerate the chart's README from values.yaml
	$(HELM_DOCS) --chart-search-root charts

##@ Housekeeping

clean: ## Remove build output and coverage artifacts
	rm -f rta coverage.out coverage.html
	rm -rf $(BUILDDIR) dist
	rm -rf $(addprefix examples/plugin-hello-,typescript/node_modules typescript/gen typescript/dist \
	  rust/target python/app python/dist python/tools)

# `proto` and `examples` have to be here: directories of those names exist, so
# without this make would find them up to date and report success for a target
# that ran nothing. `$(CONFIG_SCHEMA)` is here for the same reason: it names a file, the
# last run left one behind, and without this make would find it up to date and
# answer with the last run's schema.
.PHONY: help setup download tidy fmt build install \
	cross snapshot size size-check bump-index test hard hard-tui hard-app hard-rest \
	test-plain plain-tui plain-app plain-rest plain-unraced examples examples-test cache-race cache-plain cache-builds vet lint check \
	fmt-check coverage coverage-html ci proto proto-lint proto-check \
	chart-schema chart-schema-check chart-lint chart-docs \
	$(CONFIG_SCHEMA) \
	clean
