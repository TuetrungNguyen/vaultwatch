# VaultWatch developer commands. Run `make help` for a list.

MODULE  := github.com/TuetrungNguyen/vaultwatch
VERSION ?= $(shell git describe --tags --exact-match 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
LDFLAGS := -s -w -X $(MODULE)/internal/version.Version=$(VERSION) -X $(MODULE)/internal/version.Commit=$(COMMIT)

COMPOSE := docker compose --env-file .env -f deploy/compose/docker-compose.yml
CMDS    := vw vw-server vw-devca

.DEFAULT_GOAL := help
.PHONY: help build test lint vuln sec check certs env up down logs ps clean

help: ## Show this help
	@awk 'BEGIN {FS = ":.*## "} /^[a-zA-Z_-]+:.*## / {printf "  \033[1m%-8s\033[0m %s\n", $$1, $$2}' $(MAKEFILE_LIST)

build: ## Build all Go binaries into ./bin
	@mkdir -p bin
	@for c in $(CMDS); do \
		CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/$$c ./cmd/$$c || exit 1; \
	done
	@echo "built: $(addprefix bin/,$(CMDS))"

test: ## Run unit tests with the race detector
	go test -race -count=1 ./...

lint: ## go vet + golangci-lint (if installed)
	go vet ./...
	@if command -v golangci-lint >/dev/null; then golangci-lint run; \
	else echo "golangci-lint not installed; skipping (CI runs it)"; fi

vuln: ## Check dependencies for known vulnerabilities
	go run golang.org/x/vuln/cmd/govulncheck@latest ./...

sec: ## Static security scan
	go run github.com/securego/gosec/v2/cmd/gosec@latest -quiet ./...

check: lint test vuln sec ## Everything CI runs

certs: ## Generate dev CA + component certs into ./.certs
	go run ./cmd/vw-devca -out .certs

env: ## Create .env with random dev credentials (never committed)
	@if [ ! -f .env ]; then \
		umask 077; \
		echo "POSTGRES_PASSWORD=$$(head -c 24 /dev/urandom | base64 | tr -dc 'A-Za-z0-9')" > .env; \
		echo "created .env with a random Postgres password"; \
	fi

up: env ## Start the local stack (vw-server, NATS, Postgres)
	VW_VERSION=$(VERSION) VW_COMMIT=$(COMMIT) $(COMPOSE) up -d --build --wait

down: ## Stop the local stack (keeps data volumes)
	$(COMPOSE) down

logs: ## Follow logs from the stack
	$(COMPOSE) logs -f

ps: ## Show stack status
	$(COMPOSE) ps

clean: ## Remove build output
	rm -rf bin coverage.*
