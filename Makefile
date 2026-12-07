# KubeShip developer workflows.
#
# Recipes start with ">" instead of a TAB (see .RECIPEPREFIX below),
# so the file survives copy and paste without whitespace problems.

SHELL := /usr/bin/env bash
.SHELLFLAGS := -eu -o pipefail -c
.DEFAULT_GOAL := help
.RECIPEPREFIX := >

# Every kubectl/helm call in this project uses an explicit context,
# so other clusters on the same machine are never touched by mistake.
CLUSTER_NAME ?= kubeship
KUBE_CONTEXT := kind-$(CLUSTER_NAME)

TOOLS := docker kind kubectl helm go golangci-lint kubeconform trivy k6

.PHONY: help
help: ## Show this help
> @awk 'BEGIN {FS = ":.*##"; printf "KubeShip developer workflows\n\nUsage: make <target>\n\n"} /^[a-zA-Z_-]+:.*##/ {printf "  %-18s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

.PHONY: tools-check
tools-check: ## Verify that all required tools are installed
> @missing=0; \
> for t in $(TOOLS); do \
>   if command -v $$t >/dev/null 2>&1; then \
>     printf '  %-15s ok\n' "$$t"; \
>   else \
>     printf '  %-15s MISSING\n' "$$t"; missing=1; \
>   fi; \
> done; \
> exit $$missing

APP_DIR := app

.PHONY: tidy
tidy: ## Sync go.mod and go.sum with the code
> cd $(APP_DIR) && go mod tidy

.PHONY: fmt
fmt: ## Format Go code
> cd $(APP_DIR) && gofmt -w .

.PHONY: lint-go
lint-go: ## Run golangci-lint on the Go code
> cd $(APP_DIR) && golangci-lint run ./...

.PHONY: test
test: ## Run unit tests with the race detector
> cd $(APP_DIR) && go test -race -cover ./...

.PHONY: build
build: ## Build the API binary into bin/shortly
> cd $(APP_DIR) && go build -o ../bin/shortly ./cmd/shortly

.PHONY: run
run: ## Run the API locally on port 8080
> cd $(APP_DIR) && go run ./cmd/shortly

COMPOSE := docker compose -p kubeship-local -f docker-compose.yml
IMAGE ?= kubeship/shortly:dev
TEST_DATABASE_URL ?= postgres://shortly:shortly-dev-only@localhost:5434/shortly?sslmode=disable

.PHONY: docker-build
docker-build: ## Build the API container image
> docker build -t $(IMAGE) $(APP_DIR)

.PHONY: compose-up
compose-up: ## Start the local stack (API, PostgreSQL, Redis)
> $(COMPOSE) up -d --build

.PHONY: compose-down
compose-down: ## Stop the local stack (the database volume is kept)
> $(COMPOSE) down

.PHONY: compose-logs
compose-logs: ## Follow the logs of the local stack
> $(COMPOSE) logs -f

.PHONY: compose-ps
compose-ps: ## Show the status of the local stack
> $(COMPOSE) ps

.PHONY: test-integration
test-integration: ## Run PostgreSQL integration tests (needs make compose-up)
> cd $(APP_DIR) && TEST_DATABASE_URL='$(TEST_DATABASE_URL)' go test -race -count=1 -v -run 'TestPostgres' ./internal/store/
