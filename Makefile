# Smart Campaign Composer. Run `make help` for the targets.

SHELL := /bin/bash
.DEFAULT_GOAL := help

PKG       := github.com/ahmethakanbesel/smart-campaign-composer
COMMIT    ?= $(shell git rev-parse HEAD 2>/dev/null || echo unknown)
TAG       ?= $(shell echo $(COMMIT) | cut -c1-12)
BUILT_AT  ?= $(shell git log -1 --format=%cI 2>/dev/null || echo unknown)
LDFLAGS   := -s -w -X $(PKG)/internal/platform/buildinfo.commit=$(COMMIT) -X $(PKG)/internal/platform/buildinfo.builtAt=$(BUILT_AT)
BINARIES  := api sender segmentation mockprovider mockllm simulator seed
GOFLAGS   := -mod=vendor
export GOFLAGS COMMIT TAG BUILT_AT

GOLANGCI_LINT_VERSION := v2.15.0
LEFTHOOK_VERSION      := v2.2.4
GOLANGCI_LINT         := bin/golangci-lint
LEFTHOOK              := bin/lefthook
COMPOSE               := docker compose

##@ Development

.PHONY: help
help: ## Show this help
	@awk 'BEGIN {FS = ":.*##"} /^[a-zA-Z_-]+:.*##/ {printf "  \033[36m%-14s\033[0m %s\n", $$1, $$2} /^##@/ {printf "\n%s\n", substr($$0, 5)}' $(MAKEFILE_LIST)

.PHONY: tools
tools: $(GOLANGCI_LINT) $(LEFTHOOK) ## Install pinned dev tools into ./bin and the git hooks
	$(LEFTHOOK) install
	bun install --frozen-lockfile

$(GOLANGCI_LINT):
	GOFLAGS= GOBIN=$(CURDIR)/bin go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)

$(LEFTHOOK):
	GOFLAGS= GOBIN=$(CURDIR)/bin go install github.com/evilmartians/lefthook/v2@$(LEFTHOOK_VERSION)

.PHONY: build
build: ## Build every binary into ./bin with the commit stamped in
	@for b in $(BINARIES); do \
		echo "go build $$b"; \
		CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/$$b ./cmd/$$b || exit 1; \
	done

.PHONY: vendor
vendor: ## Tidy go.mod and refresh vendor/
	GOFLAGS= go mod tidy
	GOFLAGS= go mod vendor

.PHONY: gen
gen: ## Generate Go and TypeScript code from contracts/
	@if [ -d contracts ]; then go generate ./internal/gen/...; fi
	@if [ -f web/package.json ]; then cd web && bun run gen; fi

.PHONY: config-docs
config-docs: ## Write .env.example and check docs/configuration.md
	go run ./tools/configdocs

##@ Quality

.PHONY: lint
lint: $(GOLANGCI_LINT) ## Lint Go and the frontend
	$(GOLANGCI_LINT) run ./...
	go run ./tools/configdocs -check
	@if [ -f web/package.json ]; then cd web && bun run lint; fi

.PHONY: test
test: ## Unit and integration tests (integration tests need Docker)
	go test -race -count=1 ./...
	@if [ -f web/package.json ]; then cd web && bun run test; fi

.PHONY: test-short
test-short: ## Unit tests only, no containers
	go test -race -short -count=1 ./...

.PHONY: e2e
e2e: ## Playwright end-to-end test against the running stack
	cd web && bunx playwright install chromium && bun run e2e

.PHONY: smoke
smoke: ## Brief → sent messages against the running stack
	./scripts/smoke.sh

.PHONY: eval
eval: ## LLM evaluation set against the real Claude API (needs ANTHROPIC_API_KEY; LLM_MODEL_PLAN picks the model)
	EVAL_REAL=1 go test -count=1 -v -run TestEvaluationSet ./test/eval/

##@ Stack

.PHONY: up
up: ## Build and start the stack
	$(COMPOSE) up --build -d --wait

.PHONY: down
down: ## Stop the stack
	$(COMPOSE) down

.PHONY: clean
clean: ## Stop the stack and delete its data
	$(COMPOSE) down -v

.PHONY: logs
logs: ## Follow the logs of every service
	$(COMPOSE) logs -f

.PHONY: migrate
migrate: ## Run each service's migrations
	$(COMPOSE) run --rm api migrate
	$(COMPOSE) run --rm sender migrate
	$(COMPOSE) run --rm segmentation migrate

.PHONY: seed
seed: ## Seed synthetic tenants, users, customers and events
	$(COMPOSE) run --rm seed

.PHONY: images
images: ## Build every image tagged with the commit
	$(COMPOSE) build
