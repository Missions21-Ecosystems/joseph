export JOSEPH_VERSION    ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
export JOSEPH_GIT_COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
export JOSEPH_BUILD_TIME ?= $(shell date -u +%FT%TZ)

PKG     := github.com/Missions21-Ecosystems/joseph/internal/build
LDFLAGS := -ldflags "-s -w -X $(PKG).Version=$(JOSEPH_VERSION) -X $(PKG).GitCommit=$(JOSEPH_GIT_COMMIT) -X $(PKG).BuildTime=$(JOSEPH_BUILD_TIME)"
BINDIR  ?= $(HOME)/.local/bin

.DEFAULT_GOAL := help
.PHONY: help env build run demo test vet fmt check install dist clean docker-build docker-up docker-down docker-logs docker-backup

help: ## Show available targets
	@awk 'BEGIN {FS = ":.*##"} /^[a-zA-Z_-]+:.*?##/ { printf "  \033[36m%-15s\033[0m %s\n", $$1, $$2 }' $(MAKEFILE_LIST)

env: ## Create .env with new random secrets (never replaces one)
	@test ! -e .env || (echo ".env already exists"; exit 1)
	@umask 077; sed -e "s/^JOSEPH_PASSWORD=.*/JOSEPH_PASSWORD=$$(openssl rand -hex 8)/" \
	  -e "s/^JOSEPH_HOOK_TOKEN=.*/JOSEPH_HOOK_TOKEN=$$(openssl rand -hex 24)/" .env.example > .env
	@echo "Created .env"

build: ## Build both programs into bin/
	CGO_ENABLED=0 go build $(LDFLAGS) -o bin/ ./cmd/...

run: ## Run the server without Docker, using .env
	set -a; . ./.env; set +a; go run $(LDFLAGS) ./cmd/josephd

demo: ## Try the pages with invented sessions, without Docker or Claude Code
	go run ./tools/demo

test: ## Run all tests
	go test ./...

vet: ## Run go vet
	go vet ./...

fmt: ## Fail if anything needs gofmt
	@test -z "$$(gofmt -l cmd internal migrations tools)" || (gofmt -l cmd internal migrations tools; exit 1)

check: fmt vet test ## Everything to run before committing

install: ## Install josephctl for this machine (BINDIR=~/.local/bin)
	@mkdir -p $(BINDIR)
	CGO_ENABLED=0 go build $(LDFLAGS) -o $(BINDIR)/josephctl ./cmd/josephctl

dist: ## Build josephctl for other machines into bin/dist/
	@for t in "linux amd64" "linux arm64" "darwin arm64" "darwin amd64" "windows amd64 .exe"; do \
	  set -- $$t; echo "bin/dist/$$1-$$2/josephctl$$3"; \
	  CGO_ENABLED=0 GOOS=$$1 GOARCH=$$2 go build $(LDFLAGS) -o "bin/dist/$$1-$$2/josephctl$$3" ./cmd/josephctl || exit 1; \
	done

clean: ## Remove built programs
	rm -rf bin

docker-build: ## Build the image with version information from git
	docker compose build

docker-up: ## Start Joseph in the background
	docker compose up -d

docker-down: ## Stop Joseph (its data is kept)
	docker compose down

docker-logs: ## Follow the log
	docker compose logs -f

docker-backup: ## Copy the database volume to tmp/
	@mkdir -p tmp
	docker compose stop
	docker run --rm -v joseph_joseph_data:/data:ro -v "$(CURDIR)/tmp:/out" alpine \
	  sh -c 'umask 077; tar czf /out/joseph-data-$(shell date +%Y%m%d-%H%M%S).tgz -C /data .'
	docker compose start
