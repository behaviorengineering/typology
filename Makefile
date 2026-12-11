.PHONY: help build test vet lint format smoke corpus corpus-update cable-board-sample cable-board-slices cable-board-dist cable-board-dev hooks-install

.DEFAULT_GOAL := help

BINARY := bin/typology
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -X github.com/behaviorengineering/typology/internal/cli.version=$(VERSION)
SMOKE_REPO := testdata/tiny-module
SMOKE_CATALOG := $(SMOKE_REPO)/.typology/typology.yaml
VIEWER := pkg/viewer/cable-board
VIEWER_DIST := internal/boardsviewer/dist

help:
	@echo "typology — architecture discover, validate, emit"
	@echo ""
	@echo "  make build               Build $(BINARY)"
	@echo "  make test                go test ./..."
	@echo "  make vet                 go vet ./..."
	@echo "  make lint                Run golangci-lint (or: go tool task lint)"
	@echo "  make format              Format with gofumpt (or: go tool task format)"
	@echo "  make smoke               Build + read-only CLI checks on $(SMOKE_REPO)"
	@echo "  make corpus              Compare typology on the pinned public corpus with its baselines"
	@echo "  make corpus-update       Rewrite the corpus baselines after a reviewed change"
	@echo "  make hooks-install       Install Lefthook git hooks (once per clone)"
	@echo "  make cable-board-dist    Build Vite SPA into $(VIEWER_DIST) for embed"
	@echo "  make cable-board-dev     Build + boards serve --dev (Vite HMR + XDG boards)"
	@echo "  make cable-board-sample  Harvest $(SMOKE_REPO) into named tiny-module board"
	@echo "  make cable-board-slices  Project every catalog slice into named boards"

build:
	@mkdir -p $(dir $(BINARY))
	go build -ldflags "$(LDFLAGS)" -o $(BINARY) ./cmd/typology

test:
	go test ./...

vet: ## Run go vet
	go vet ./...

# Corpus check: fetches each pinned repo in every testdata/corpus/<language>.yaml (network,
# several minutes on a cold cache). Cache: TYPOLOGY_CORPUS_CACHE or the user cache dir.
corpus: ## Compare the pinned public corpus with its baselines
	TYPOLOGY_CORPUS=1 go test ./internal/corpus -run TestCorpus -v -timeout 70m

corpus-update: ## Rewrite the corpus baselines (review the diff before committing)
	TYPOLOGY_CORPUS=1 go test ./internal/corpus -run TestCorpus -v -timeout 70m -update

lint: ## Run golangci-lint
	go tool golangci-lint run --timeout 5m ./cmd/... ./internal/... ./pkg/...

format: ## Format with gofumpt
	go tool gofumpt -w ./cmd ./internal ./pkg

# Production SPA for typology boards serve (go:embed). Requires Node/npm.
cable-board-dist:
	cd $(VIEWER) && npm ci && npm run build
	rm -rf $(VIEWER_DIST)
	mkdir -p $(VIEWER_DIST)
	cp -R $(VIEWER)/dist/. $(VIEWER_DIST)/
	# Board JSON is served from XDG/--viewer at runtime, not from the embed.
	rm -rf $(VIEWER_DIST)/boards $(VIEWER_DIST)/boards.json $(VIEWER_DIST)/assembly-graph.json
	@test -f $(VIEWER_DIST)/index.html
	@test -d $(VIEWER_DIST)/assets
	@echo "cable-board-dist: wrote $(VIEWER_DIST)"

# Vite HMR against XDG (or --viewer) registered boards. Requires Node/npm.
# Builds the CLI first so --dev always runs the current binary.
cable-board-dev: build
	./$(BINARY) boards serve --dev --viewer-src $(CURDIR)/$(VIEWER)

smoke: build
	@tmp=$$(mktemp -d) && \
	trap 'rm -rf "$$tmp"' EXIT && \
	./$(BINARY) validate $(SMOKE_REPO) && \
	./$(BINARY) show graph --catalog $(SMOKE_CATALOG) --json > "$$tmp/graph.json" && \
	python3 -c 'import json,sys; d=json.load(open(sys.argv[1])); assert d.get("nodes"), "graph nodes empty"' "$$tmp/graph.json" && \
	./$(BINARY) assembly-graph $(SMOKE_REPO) --out "$$tmp/assembly-graph.json" && \
	python3 scripts/check-assembly-graph.py "$$tmp/assembly-graph.json" && \
	./$(BINARY) symbols testdata/typescript_symbols --out "$$tmp/package_symbols.json" && \
	python3 -c 'import json,sys; d=json.load(open(sys.argv[1])); assert d.get("facts"), "symbol facts empty"' "$$tmp/package_symbols.json" && \
	./$(BINARY) assembly-graph $(SMOKE_REPO) --catalog $(SMOKE_CATALOG) --slice billing --out "$$tmp/billing.json" && \
	python3 -c 'import json,sys; d=json.load(open(sys.argv[1])); assert d.get("slice")=="billing"; assert d.get("nodes")' "$$tmp/billing.json" && \
	bash scripts/check-prefix-boards.sh && \
	echo "smoke: ok"

cable-board-sample: build
	./$(BINARY) boards register $(SMOKE_REPO) tiny-module \
		--label "Tiny module sample" --make-default --viewer $(VIEWER)/public

cable-board-slices: build
	./$(BINARY) boards register $(SMOKE_REPO) --all-slices \
		--prefix tiny --catalog $(SMOKE_CATALOG) --viewer $(VIEWER)/public

hooks-install:
	@command -v lefthook >/dev/null 2>&1 || { \
		if command -v brew >/dev/null 2>&1; then brew install lefthook; \
		else go install github.com/evilmartians/lefthook@latest; fi; }
	@command -v lefthook >/dev/null 2>&1 || { echo "lefthook not on PATH; add $$(go env GOPATH)/bin"; exit 1; }
	lefthook install
