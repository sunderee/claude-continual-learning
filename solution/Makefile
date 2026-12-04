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

# The release targets, as GOOS/GOARCH: docs/technical-spec.md, "Distribution and the launcher".
TARGETS := darwin/arm64 darwin/amd64 linux/amd64 linux/arm64

# How long each fuzz target runs in make fuzz.
FUZZTIME ?= 20s

.PHONY: build cross test lint fmt-check vet golangci-lint staticcheck govulncheck fuzz e2e release-prep clean

build:
	CGO_ENABLED=0 $(GO) build $(BUILD_FLAGS) -o $(DIST)/$(BINARY) ./cmd/$(BINARY)

# Builds every release target into dist/ as continual-learning_<os>_<arch>,
# then reads each binary's build information to check its platform.
cross:
	@set -e; \
	for target in $(TARGETS); do \
		os=$${target%/*}; arch=$${target#*/}; out=$(DIST)/$(BINARY)_$${os}_$${arch}; \
		echo "build $$out"; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch $(GO) build $(BUILD_FLAGS) -o "$$out" ./cmd/$(BINARY); \
		info="$$($(GO) version -m "$$out")"; \
		if ! printf '%s\n' "$$info" | grep -q "GOOS=$$os\$$" || \
		   ! printf '%s\n' "$$info" | grep -q "GOARCH=$$arch\$$"; then \
			echo "$$out was not built for $$os/$$arch:"; printf '%s\n' "$$info"; exit 1; \
		fi; \
	done

# -count=1: some tests read files through the go command, which the test
# cache does not track, so a cached result could be stale.
test:
	$(GO) test -race -shuffle=on -count=1 ./...

# Each check is its own target, so CI can show which one failed.
lint: fmt-check vet golangci-lint staticcheck govulncheck

fmt-check:
	@unformatted="$$(gofmt -l .)"; \
	if [ -n "$$unformatted" ]; then echo "gofmt would change:"; echo "$$unformatted"; exit 1; fi

vet:
	$(GO) vet ./...
	$(GO) vet -tags e2e ./...

golangci-lint:
	$(GOLANGCI_LINT) run ./...
	$(GOLANGCI_LINT) run --build-tags e2e ./...

staticcheck:
	$(STATICCHECK) ./...
	$(STATICCHECK) -tags e2e ./...

govulncheck:
	$(GOVULNCHECK) ./...

# Runs every Fuzz function in every package for FUZZTIME each. Go fuzzes one
# target per go test call, hence the loop.
fuzz:
	@set -e; \
	for pkg in $$($(GO) list ./...); do \
		for target in $$($(GO) test -list '^Fuzz' "$$pkg" | grep '^Fuzz' || true); do \
			echo "fuzz $$pkg $$target for $(FUZZTIME)"; \
			$(GO) test -run '^$$' -fuzz "^$$target\$$" -fuzztime $(FUZZTIME) "$$pkg"; \
		done; \
	done

# Runs real Claude Code sessions: needs a Claude login and makes model calls.
e2e:
	$(GO) test -tags e2e -count=1 -v ./e2e/...

release-prep:
	@echo "release-prep is not built yet: issue #5 adds it." >&2; exit 1

clean:
	rm -rf $(DIST)
