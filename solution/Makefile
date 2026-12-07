# Build, test and lint the continual-learning program. Run from solution/,
# or from the repository root with make -C solution <target>.

GO ?= go

# Development tools come from the PATH, or else from where go install puts
# them: GOBIN, or the first GOPATH entry's bin. They are called by full path,
# because GNU make 3.81, the one macOS ships, ignores an exported PATH when it
# runs a recipe line without a shell.
TOOLBIN := $(or $(shell $(GO) env GOBIN),$(firstword $(subst :, ,$(shell $(GO) env GOPATH)))/bin)
tool = $(or $(shell command -v $(1) 2>/dev/null),$(TOOLBIN)/$(1))
GOLANGCI_LINT ?= $(call tool,golangci-lint)
STATICCHECK ?= $(call tool,staticcheck)
GOVULNCHECK ?= $(call tool,govulncheck)

BINARY := continual-learning
DIST := dist

# Reproducible build flags: docs/technical-spec.md, "Distribution and the launcher".
BUILD_FLAGS := -trimpath -buildvcs=false -ldflags "-s -w -buildid="

# Release builds run exactly the Go that go.mod's toolchain line names, and
# override every setting of the caller's that could change the bytes: GOFLAGS
# and the go env file, cgo, and the instruction set levels.
TOOLCHAIN := $(shell sed -n 's/^toolchain //p' go.mod)
RELEASE_ENV := GOTOOLCHAIN=$(TOOLCHAIN) GOENV=off GOFLAGS= GOEXPERIMENT= CGO_ENABLED=0 GOAMD64=v1 GOARM64=v8.0

# The release targets, as GOOS/GOARCH: docs/technical-spec.md, "Distribution and the launcher".
TARGETS := darwin/arm64 darwin/amd64 linux/amd64 linux/arm64
RELEASE_FILES := $(sort $(foreach target,$(TARGETS),$(BINARY)_$(subst /,_,$(target))))

# GNU coreutils and macOS 15 have sha256sum; older macOS has shasum. Both
# print the same "<sha256>  <name>" lines.
SHA256 := $(if $(shell command -v sha256sum 2>/dev/null),sha256sum,shasum -a 256)

# How long each fuzz target runs in make fuzz.
FUZZTIME ?= 20s

.PHONY: build cross checksums test lint fmt-check vet golangci-lint staticcheck govulncheck fuzz e2e evals record-payloads release-prep release-verify clean

build:
	CGO_ENABLED=0 $(GO) build $(BUILD_FLAGS) -o $(DIST)/$(BINARY) ./cmd/$(BINARY)

# Builds every release target into dist/ as continual-learning_<os>_<arch>,
# then reads each binary's build information to check its platform.
cross:
	@set -e; \
	mkdir -p "$(DIST)"; \
	for target in $(TARGETS); do \
		os=$${target%/*}; arch=$${target#*/}; out=$(DIST)/$(BINARY)_$${os}_$${arch}; \
		echo "build $$out"; \
		$(RELEASE_ENV) GOOS=$$os GOARCH=$$arch $(GO) build $(BUILD_FLAGS) -o "$$out" ./cmd/$(BINARY); \
		info="$$($(GO) version -m "$$out")"; \
		if ! printf '%s\n' "$$info" | grep -q "GOOS=$$os\$$" || \
		   ! printf '%s\n' "$$info" | grep -q "GOARCH=$$arch\$$"; then \
			echo "$$out was not built for $$os/$$arch:"; printf '%s\n' "$$info"; exit 1; \
		fi; \
	done

# Writes $(DIST)/checksums.txt for the binaries make cross built, sorted by
# name, in the format sha256sum -c and shasum -a 256 -c read.
checksums: cross
	cd "$(DIST)" && LC_ALL=C $(SHA256) $(RELEASE_FILES) > checksums.txt

# make release-prep VERSION=x.y.z sets the version in VERSION and plugin.json,
# builds the release binaries and writes checksums.txt beside go.mod. VERSION
# reaches the script through the environment, never through a command line.
release-prep:
	@MAKE='$(MAKE)' DIST='$(DIST)' sh scripts/release-prep.sh

# TAG=vx.y.z make release-verify builds the four binaries again and fails
# unless TAG names VERSION and their checksums equal checksums.txt. The
# release workflow runs it before it publishes anything.
release-verify:
	@MAKE='$(MAKE)' DIST='$(DIST)' sh scripts/release-verify.sh

# -count=1: some tests read files through the go command, which the test
# cache does not track, so a cached result could be stale. Tests named
# ...Budget measure time, so they run once more without the race detector,
# which slows the code several times over, and one package at a time, so
# that they do not share the processor with each other.
test:
	$(GO) test -race -shuffle=on -count=1 ./...
	$(GO) test -p 1 -count=1 -run 'Budget$$' ./...

# Each check is its own target, so CI can show which one failed.
lint: fmt-check vet golangci-lint staticcheck govulncheck

fmt-check:
	@unformatted="$$(gofmt -l .)"; \
	if [ -n "$$unformatted" ]; then echo "gofmt would change:"; echo "$$unformatted"; exit 1; fi

# Each check also runs on the code behind the e2e and record build tags.
vet:
	$(GO) vet ./...
	$(GO) vet -tags e2e,record ./...

golangci-lint:
	$(GOLANGCI_LINT) run ./...
	$(GOLANGCI_LINT) run --build-tags e2e,record ./...

staticcheck:
	$(STATICCHECK) ./...
	$(STATICCHECK) -tags e2e,record ./...

govulncheck:
	$(GOVULNCHECK) ./...

# Runs every Fuzz function in every package for FUZZTIME each. Go fuzzes one
# target per go test call, hence the loop. Go spends up to a minute shrinking
# each new input that adds coverage; capped at a second, a 20-second run
# tries about 25 times as many inputs.
fuzz:
	@set -e; \
	for pkg in $$($(GO) list ./...); do \
		for target in $$($(GO) test -list '^Fuzz' "$$pkg" | grep '^Fuzz' || true); do \
			echo "fuzz $$pkg $$target for $(FUZZTIME)"; \
			$(GO) test -run '^$$' -fuzz "^$$target\$$" -fuzztime $(FUZZTIME) -fuzzminimizetime 1s "$$pkg"; \
		done; \
	done

# Runs real Claude Code sessions: needs a Claude login and makes model calls.
e2e:
	$(GO) test -tags e2e -count=1 -timeout 60m -v ./e2e/...

# Runs the cases in evals/ with claude plugin eval, each with the plugin and
# without it, and reports both scores. Needs a Claude login and makes model
# calls. Each case's seed.sh builds its project, and the plugin's own tool
# server runs. EVAL_FLAGS adds flags, such as --model sonnet or --runs 1.
# The report stays local; the results go to evals/results/.
evals:
	claude plugin eval . --scaffold --trust-plugin --mocks off \
		--allow-tools Edit Write Bash 'mcp__plugin_continual-learning_learnings__*' \
		--no-publish $(EVAL_FLAGS)

# Records the hook events of real Claude Code sessions into
# internal/hook/testdata/payloads, then checks them: needs a Claude login and
# makes model calls. internal/hook/testdata/payloads/README.md says more.
record-payloads:
	$(GO) test -tags record -count=1 -timeout 20m -run '^TestRecordPayloads$$' -v ./e2e/
	$(GO) test -count=1 -run '^TestPayloads|^TestPrivacyProblems$$' ./internal/hook/

clean:
	rm -rf $(DIST)
