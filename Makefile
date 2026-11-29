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

# ---- plugins ---------------------------------------------------------------

DEMO_NATIVE_SRC := ./plugins/demo-native-src
DEMO_NATIVE_DIR := ./plugins/demo-native
# Platforms the demo native plugin ships a binary for. The host picks the one
# matching the running GOOS/GOARCH (see plugin.NativeEntry).
DEMO_NATIVE_PLATFORMS := darwin/arm64 darwin/amd64 linux/amd64 windows/amd64

# plugins-demo-native cross-compiles the demo native plugin's executable into
# each platform's bin/ dir. The binary is an ordinary Go program built on
# pluginsdk; the host runs it as an isolated subprocess and re-verifies the
# package sha512 at install/launch.
plugins-demo-native:
	@set -e; for p in $(DEMO_NATIVE_PLATFORMS); do \
		os=$${p%/*}; arch=$${p#*/}; \
		out="$(DEMO_NATIVE_DIR)/bin/$${os}_$${arch}/agent"; \
		if [ "$$os" = "windows" ]; then out="$${out}.exe"; fi; \
		mkdir -p "$$(dirname "$$out")"; \
		echo "  build $${os}/$${arch} -> $$out"; \
		GOOS=$$os GOARCH=$$arch go build -o "$$out" $(DEMO_NATIVE_SRC); \
	done

# plugins-pack tars each in-repo demo package and prints its sha512, the value a
# market registry.json pins (see plugins.md "Marketplace"). Used to build the
# offline market listing without ever trusting an unpinned artifact.
plugins-pack:
	@set -e; for d in plugins/*/; do \
		[ -f "$$d/plugin.yaml" ] || continue; \
		id=$$(basename "$$d"); \
		tar="$$id.tar.gz"; \
		tar -czf "$$tar" -C plugins "$$id"; \
		echo "$$id  $$tar  sha512=$$(shasum -a 512 "$$tar" | cut -d' ' -f1)"; \
	done

# ---- help --------------------------------------------------------------

.PHONY: help build cli test vet fmt run clean fake sandbox race all plugins-demo-native plugins-pack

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

race: ## Run tests under the race detector (scanner/policy/safety/plugin store are concurrent)
	go test -race ./internal/scan/ ./internal/policy/ ./internal/safety/ ./internal/plugin/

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
