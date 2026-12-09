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

CLUSTER_CONFIG := cluster/kind-config.yaml
INGRESS_NGINX_VERSION ?= controller-v1.15.1
INGRESS_NGINX_URL := https://raw.githubusercontent.com/kubernetes/ingress-nginx/$(INGRESS_NGINX_VERSION)/deploy/static/provider/kind/deploy.yaml

.PHONY: cluster-up
cluster-up: ## Create the kind cluster (1 control plane, 2 workers)
> @clusters=$$(kind get clusters 2>/dev/null || true); \
> if echo "$$clusters" | grep -qx '$(CLUSTER_NAME)'; then \
>   echo "cluster '$(CLUSTER_NAME)' already exists, nothing to do"; exit 1; \
> fi
> kind create cluster --config $(CLUSTER_CONFIG)
> kubectl --context $(KUBE_CONTEXT) get nodes

.PHONY: cluster-down
cluster-down: ## Preview cluster deletion; add CONFIRM=yes to really delete
> @[ "$(CLUSTER_NAME)" = "kubeship" ] || { echo "refusing: this target only manages the 'kubeship' cluster"; exit 1; }
> @if [ "$(CONFIRM)" != "yes" ]; then \
>   echo "Preview only. This would delete the kind cluster '$(CLUSTER_NAME)' and these node containers:"; \
>   docker ps -a --filter "label=io.x-k8s.kind.cluster=$(CLUSTER_NAME)" --format '  {{.Names}}'; \
>   echo "To delete for real: make cluster-down CONFIRM=yes"; \
> else \
>   kind delete cluster --name $(CLUSTER_NAME); \
> fi

.PHONY: cluster-status
cluster-status: ## Show nodes and any pod that is not Running or Completed
> kubectl --context $(KUBE_CONTEXT) get nodes -o wide
> @echo "--- pods that are not Running/Completed (empty list is good) ---"
> @kubectl --context $(KUBE_CONTEXT) get pods -A --field-selector=status.phase!=Running,status.phase!=Succeeded

.PHONY: ingress-install
ingress-install: ## Install ingress-nginx (pinned version) and wait until ready
> kubectl --context $(KUBE_CONTEXT) apply -f $(INGRESS_NGINX_URL)
> kubectl --context $(KUBE_CONTEXT) -n ingress-nginx patch deployment ingress-nginx-controller -p '{"spec":{"template":{"spec":{"nodeSelector":{"ingress-ready":"true"}}}}}'
> kubectl --context $(KUBE_CONTEXT) -n ingress-nginx rollout status deployment/ingress-nginx-controller --timeout=180s

HELM_CHART := charts/shortly
ENV ?= dev
KUBECONFORM := kubeconform -strict -summary -kubernetes-version 1.34.0 -schema-location default -schema-location 'https://raw.githubusercontent.com/datreeio/CRDs-catalog/main/{{.Group}}/{{.ResourceKind}}_{{.ResourceAPIVersion}}.json'

.PHONY: helm-lint
helm-lint: ## Lint the Helm chart (dev, staging and all optional features)
> helm lint --strict $(HELM_CHART) -f $(HELM_CHART)/values-dev.yaml
> helm lint --strict $(HELM_CHART) -f $(HELM_CHART)/values-staging.yaml
> helm lint --strict $(HELM_CHART) -f $(HELM_CHART)/values-dev.yaml --set hpa.enabled=true --set serviceMonitor.enabled=true

.PHONY: helm-template
helm-template: ## Render the chart for one environment (ENV=dev|staging)
> helm template shortly-$(ENV) $(HELM_CHART) -n $(ENV) -f $(HELM_CHART)/values-$(ENV).yaml

.PHONY: helm-validate
helm-validate: ## Render the chart and validate it against Kubernetes schemas
> @for env in dev staging; do \
>   echo "== $$env =="; \
>   helm template shortly-$$env $(HELM_CHART) -n $$env -f $(HELM_CHART)/values-$$env.yaml | $(KUBECONFORM); \
> done
> @echo "== dev with HPA and ServiceMonitor =="
> @helm template shortly-dev $(HELM_CHART) -n dev -f $(HELM_CHART)/values-dev.yaml --set hpa.enabled=true --set serviceMonitor.enabled=true | $(KUBECONFORM)

.PHONY: kind-load
kind-load: ## Load the API image into the kind nodes (public images are pulled by the nodes)
> kind load docker-image $(IMAGE) --name $(CLUSTER_NAME)

.PHONY: helm-install
helm-install: ## Install or upgrade the chart (ENV=dev|staging)
> @[ "$(ENV)" = "dev" ] || [ "$(ENV)" = "staging" ] || { echo "ENV must be dev or staging"; exit 1; }
> helm upgrade --install shortly-$(ENV) $(HELM_CHART) --kube-context $(KUBE_CONTEXT) -n $(ENV) --create-namespace -f $(HELM_CHART)/values-$(ENV).yaml --wait --timeout 5m

.PHONY: helm-uninstall
helm-uninstall: ## Preview removing a release; add CONFIRM=yes to really remove it
> @[ "$(ENV)" = "dev" ] || [ "$(ENV)" = "staging" ] || { echo "ENV must be dev or staging"; exit 1; }
> @if [ "$(CONFIRM)" != "yes" ]; then \
>   echo "Preview only. This would uninstall release shortly-$(ENV) from namespace $(ENV):"; \
>   helm list --kube-context $(KUBE_CONTEXT) -n $(ENV) -f '^shortly-$(ENV)$$'; \
>   echo "The PostgreSQL volume (PVC) is kept by Helm. To uninstall: make helm-uninstall ENV=$(ENV) CONFIRM=yes"; \
> else \
>   helm uninstall shortly-$(ENV) --kube-context $(KUBE_CONTEXT) -n $(ENV); \
> fi

ARGOCD_VERSION ?= v3.4.12
ARGOCD_URL := https://raw.githubusercontent.com/argoproj/argo-cd/$(ARGOCD_VERSION)/manifests/install.yaml

.PHONY: argocd-validate
argocd-validate: ## Validate the Argo CD manifests in deploy/ against their schemas
> $(KUBECONFORM) deploy/root-app.yaml deploy/apps/

.PHONY: argocd-install
argocd-install: ## Install Argo CD (pinned version) and wait until it is ready
> kubectl --context $(KUBE_CONTEXT) create namespace argocd --dry-run=client -o yaml | kubectl --context $(KUBE_CONTEXT) apply -f -
> kubectl --context $(KUBE_CONTEXT) apply -n argocd --server-side --force-conflicts -f $(ARGOCD_URL)
> kubectl --context $(KUBE_CONTEXT) -n argocd rollout status deployment/argocd-redis --timeout=600s
> kubectl --context $(KUBE_CONTEXT) -n argocd rollout status deployment/argocd-repo-server --timeout=600s
> kubectl --context $(KUBE_CONTEXT) -n argocd rollout status deployment/argocd-applicationset-controller --timeout=600s
> kubectl --context $(KUBE_CONTEXT) -n argocd rollout status deployment/argocd-server --timeout=600s
> kubectl --context $(KUBE_CONTEXT) -n argocd rollout status statefulset/argocd-application-controller --timeout=600s

.PHONY: argocd-bootstrap
argocd-bootstrap: ## Apply the root application (Argo CD then manages everything in deploy/apps)
> kubectl --context $(KUBE_CONTEXT) apply -f deploy/root-app.yaml

.PHONY: argocd-status
argocd-status: ## Show sync and health status of all Argo CD applications
> kubectl --context $(KUBE_CONTEXT) -n argocd get applications -o custom-columns=NAME:.metadata.name,SYNC:.status.sync.status,HEALTH:.status.health.status,REVISION:.status.sync.revision

KPS_VERSION := $(shell awk '/chart: kube-prometheus-stack/ {getline; print $$2}' deploy/apps/kube-prometheus-stack.yaml 2>/dev/null)
KPS_REPO := https://prometheus-community.github.io/helm-charts
# The upstream chart is validated without -strict: its CRD schemas in the public catalog can lag behind the operator.
KUBECONFORM_LOOSE := $(subst -strict ,,$(KUBECONFORM))

.PHONY: monitoring-validate
monitoring-validate: ## Render and validate the monitoring stack, alerts and dashboard
> @echo "== kube-prometheus-stack $(KPS_VERSION) rendered with our values =="
> helm template kube-prometheus-stack kube-prometheus-stack --repo $(KPS_REPO) --version $(KPS_VERSION) -n monitoring -f deploy/platform/monitoring/values.yaml | $(KUBECONFORM_LOOSE) -ignore-missing-schemas
> @echo "== Argo CD applications =="
> $(KUBECONFORM) deploy/root-app.yaml deploy/apps/
> @if [ -d deploy/platform/monitoring-config ]; then \
>   echo "== Shortly alerts and dashboard =="; \
>   jq empty deploy/platform/monitoring-config/shortly-dashboard.json && echo "dashboard JSON is valid"; \
>   kubectl kustomize deploy/platform/monitoring-config | $(KUBECONFORM); \
> fi

# Chart repository and version are read from the Argo CD application files, so
# they have a single source of truth. Each file lists repoURL, chart and
# targetRevision on consecutive lines.
LOKI_REPO := $(shell awk '/repoURL:/ {r=$$NF} /chart: loki/ {print r}' deploy/apps/loki.yaml 2>/dev/null)
LOKI_VERSION := $(shell awk '/chart: loki/ {getline; print $$NF}' deploy/apps/loki.yaml 2>/dev/null)
ALLOY_REPO := $(shell awk '/repoURL:/ {r=$$NF} /chart: alloy/ {print r}' deploy/apps/alloy.yaml 2>/dev/null)
ALLOY_VERSION := $(shell awk '/chart: alloy/ {getline; print $$NF}' deploy/apps/alloy.yaml 2>/dev/null)

.PHONY: logging-template
logging-template: ## Render Loki or Alloy with our values (COMPONENT=loki|alloy)
> @case "$(COMPONENT)" in \
>   loki)  helm template loki loki --repo $(LOKI_REPO) --version $(LOKI_VERSION) -n logging -f deploy/platform/logging/loki-values.yaml ;; \
>   alloy) helm template alloy alloy --repo $(ALLOY_REPO) --version $(ALLOY_VERSION) -n logging -f deploy/platform/logging/alloy-values.yaml ;; \
>   *) echo "COMPONENT must be loki or alloy"; exit 1 ;; \
> esac

.PHONY: logging-validate
logging-validate: ## Render and validate Loki, Alloy and the Argo CD applications
> @echo "== loki $(LOKI_VERSION) =="
> @$(MAKE) --no-print-directory -s logging-template COMPONENT=loki | $(KUBECONFORM_LOOSE) -ignore-missing-schemas
> @echo "== alloy $(ALLOY_VERSION) =="
> @$(MAKE) --no-print-directory -s logging-template COMPONENT=alloy | $(KUBECONFORM_LOOSE) -ignore-missing-schemas
> @echo "== Argo CD applications =="
> @$(KUBECONFORM) deploy/root-app.yaml deploy/apps/

KYVERNO_REPO := $(shell awk '/repoURL:/ {r=$$NF} /chart: kyverno/ {print r}' deploy/apps/kyverno.yaml 2>/dev/null)
KYVERNO_VERSION := $(shell awk '/chart: kyverno/ {getline; print $$NF}' deploy/apps/kyverno.yaml 2>/dev/null)

.PHONY: kyverno-template
kyverno-template: ## Render Kyverno with our values
> @helm template kyverno kyverno --repo $(KYVERNO_REPO) --version $(KYVERNO_VERSION) -n kyverno -f deploy/platform/kyverno/values.yaml

.PHONY: kyverno-validate
kyverno-validate: ## Render and validate Kyverno and the Argo CD applications
> @echo "== kyverno $(KYVERNO_VERSION) =="
> @$(MAKE) --no-print-directory -s kyverno-template | $(KUBECONFORM_LOOSE) -ignore-missing-schemas
> @echo "== Argo CD applications =="
> @$(KUBECONFORM) deploy/root-app.yaml deploy/apps/

MODE ?= warn

.PHONY: policy-validate
policy-validate: ## Check the policies against the live Kyverno API (server-side dry-run)
> @echo "== server-side dry-run of the policies =="
> @kubectl --context $(KUBE_CONTEXT) apply --dry-run=server -f policies/
> @echo "== test pods are valid Pod manifests =="
> @$(KUBECONFORM) policies/tests/

.PHONY: policy-test
policy-test: ## Test the policies with server-side dry-runs, nothing is created (MODE=warn|deny)
> @KUBE_CONTEXT=$(KUBE_CONTEXT) bash policies/tests/run.sh $(MODE)
