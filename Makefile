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
