# SenseScrub — build targets
#
# The same Go engine backs the CLI, the Wails GUI, and the menu-bar tray.
# Targets are grouped: core (build/test/vet), safety (fake/sandbox), GUI (M2+).
#
# NOTE on `sandbox`: macOS sandbox-exec rejects `-D VAR=val` params on this
# host ("unbound variable"), so `make sandbox` BAKES the scratch path into a
# generated profile via sed rather than passing it as a param. The generated
# profile lives in .scratch/ and is gitignored.

BINARY := sensesearch
VERSION ?= $(shell date -u +%Y%m%d 2>/dev/null || echo dev)
PKG := github.com/HanoCode/agent-cache-clean/internal/cli

FAKE_ROOT_DIR := $(CURDIR)/internal/testdata/fakeroot
SCRATCH_DIR := $(CURDIR)/.scratch
SB_TEMPLATE := etc/sandbox-dev.sb
SB_GENERATED := $(SCRATCH_DIR)/sandbox-gen.sb

.PHONY: help build cli test vet fmt run clean fake sandbox race all

help: ## Show this help
	@grep -hE '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | \
		awk 'BEGIN{FS=":.*?## "}{printf "  %-12s %s\n",$$1,$$2}'

# ---- core ----------------------------------------------------------------

build: cli ## Build the headless CLI into ./bin

cli: ## Compile ./bin/sensesearch
	@mkdir -p bin
	go build -ldflags "-X $(PKG).Version=$(VERSION)" -o bin/$(BINARY) .

test: ## Run the whole unit + fixture test suite
	go test ./...

race: ## Run tests under the race detector (scanner/policy are concurrent)
	go test -race ./internal/scan/ ./internal/policy/ ./internal/safety/

vet: ## go vet + gofmt check (the CI floor)
	go vet ./...
	@echo "--- gofmt issues (empty = clean) ---"
	@gofmt -l main.go internal/

fmt: ## Format all Go sources
	gofmt -w main.go internal/

# ---- safety / zero-risk testing ------------------------------------------

fake: cli ## Scan the FAKE_ROOT fixture (never touches real data)
	FAKE_ROOT=$(FAKE_ROOT_DIR) ./bin/$(BINARY) scan

sandbox: cli ## Scan inside a deny-by-default sandbox (writes confined to .scratch/)
	@mkdir -p $(SCRATCH_DIR)
	@# Bake HOME and SCRATCH into a concrete profile (params unsupported).
	sed -e 's|@HOME@|$(HOME)|g' \
	    -e 's|@SCRATCH@|$(SCRATCH_DIR)|g' \
	    $(SB_TEMPLATE) > $(SB_GENERATED)
	sandbox-exec -f $(SB_GENERATED) \
		env FAKE_ROOT=$(FAKE_ROOT_DIR) ./bin/$(BINARY) scan
	@echo "  (sandboxed: writes confined to $(SCRATCH_DIR))"

run: cli ## Scan the real machine (read-only)
	./bin/$(BINARY) scan --agent claude,codex,cursor

# ---- meta ----------------------------------------------------------------

all: vet test race build ## vet + test + race + build (what CI runs)

clean: ## Remove build artifacts and scratch
	rm -rf bin $(SCRATCH_DIR)
