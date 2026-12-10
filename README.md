# KubeShip

**A local GitOps delivery platform on Kubernetes.** A Go URL shortener, a Helm chart, Argo CD, metrics and logs, policy as code and network policies, all running on one laptop with no cloud account.

![Kubernetes](https://img.shields.io/badge/Kubernetes-v1.34-326CE5?logo=kubernetes&logoColor=white)
![kind](https://img.shields.io/badge/kind-v0.30-326CE5?logo=kubernetes&logoColor=white)
![Helm](https://img.shields.io/badge/Helm-4.x-0F1689?logo=helm&logoColor=white)
![Argo CD](https://img.shields.io/badge/Argo_CD-v3.4-EF7B4D?logo=argo&logoColor=white)
![Go](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white)
![PostgreSQL](https://img.shields.io/badge/PostgreSQL-17-4169E1?logo=postgresql&logoColor=white)
![Redis](https://img.shields.io/badge/Redis-7-DC382D?logo=redis&logoColor=white)
![Prometheus](https://img.shields.io/badge/Prometheus-E6522C?logo=prometheus&logoColor=white)
![Grafana](https://img.shields.io/badge/Grafana-F46800?logo=grafana&logoColor=white)
![Loki](https://img.shields.io/badge/Loki-3.7-F46800?logo=grafana&logoColor=white)
![Kyverno](https://img.shields.io/badge/Kyverno-v1.20-1B6AC9)
![License](https://img.shields.io/badge/License-MIT-green)

## Table of contents

1. [What is KubeShip](#1-what-is-kubeship)
2. [Project status](#2-project-status)
3. [Architecture](#3-architecture)
4. [Repository layout](#4-repository-layout)
5. [Prerequisites](#5-prerequisites)
6. [Quick start](#6-quick-start)
7. [Step-by-step build guide](#7-step-by-step-build-guide)
8. [Component reference](#8-component-reference)
9. [Tests and quality gates](#9-tests-and-quality-gates)
10. [GitOps demonstrations](#10-gitops-demonstrations)
11. [Resilience tests](#11-resilience-tests)
12. [Security considerations](#12-security-considerations)
13. [Operations runbook](#13-operations-runbook)
14. [Troubleshooting](#14-troubleshooting)
15. [Lessons learned](#15-lessons-learned)
16. [Cleanup](#16-cleanup)
17. [Roadmap](#17-roadmap)
18. [License](#18-license)

---

## 1. What is KubeShip

KubeShip shows how a modern team ships software to Kubernetes without running `kubectl apply` by hand. A Git repository is the single source of truth. Every change to the application or to the platform is a commit, and Argo CD continuously makes the cluster match what is in Git.

The problem it addresses is the one every hand-managed cluster runs into:

| Problem | How KubeShip handles it |
|---|---|
| The live cluster drifts away from the repository | Argo CD auto-sync with self-heal puts the Git state back |
| Nobody knows exactly what is deployed | Git history is the deployment history, and Argo CD records every synced revision |
| Rollbacks are manual and risky | `git revert`, and the cluster converges to the previous state |
| Misconfigured workloads reach production (root, no limits, `latest` tags) | Kyverno policies deny them at admission |
| Failures are hard to diagnose | Prometheus metrics, alerts, Grafana dashboards, and Loki logs for platform and application |
| Any pod can talk to any pod | Default-deny NetworkPolicies with explicit allow rules |

It is a hands-on platform engineering project. Everything runs locally and costs nothing.

---

## 2. Project status

The original plan had more parts than were built. This table is the honest state of the repository.

| Area | Status | Evidence |
|---|---|---|
| Multi-node kind cluster, one command to create and delete | Built and tested | `make cluster-up`, `make cluster-down CONFIRM=yes` |
| Go service with PostgreSQL, Redis cache, metrics, graceful shutdown | Built and tested | 33 test functions, `go test -race`, smoke and failure tests |
| Helm chart with dev and staging values | Built and tested | `helm lint --strict`, kubeconform, installed on the cluster |
| Argo CD, app-of-apps, ApplicationSet, self-heal, rollback | Built and tested | Drift, deleted resource, and `git revert` demonstrations |
| Metrics, alert rules, dashboards | Built and tested | A real alert fired and reached Alertmanager |
| Centralised logs (Loki and Alloy) | Built and tested | Exact line counts verified end to end |
| Kyverno policies (non-root, resource limits, no `latest` tag) | Built and tested | 8 dry-run checks in warn and in deny mode (a later re-run failed after the cluster had been restarted, see [Troubleshooting](#14-troubleshooting)) |
| NetworkPolicies (default deny plus allow rules) | Built and tested | Negative tests: blocked paths time out, allowed paths work |
| ingress-nginx | Installed with `make`, **not** managed by Argo CD | See [Roadmap](#17-roadmap) |
| HorizontalPodAutoscaler | Template only. Disabled by default, schema-validated, **never run** | Needs metrics-server |
| Load test with k6 | **Not built** | `loadtest/` is an empty placeholder |
| Trivy image and manifest scanning | **Not built** | Tool was installed, no scan was run |
| GitHub Actions CI pipeline | **Not built** | `.github/workflows/` is an empty placeholder, so there is no CI badge |

Every check described in this README was run on a real cluster, and its result is recorded in the sections below.

---

## 3. Architecture

### 3.1 Runtime view

```mermaid
flowchart TB
    user["Browser or curl<br/>127.0.0.1 port 80 and 443"]

    subgraph laptop["Laptop - Docker"]
      subgraph cluster["kind cluster kubeship - 1 control plane and 2 workers"]
        ingress["ingress-nginx<br/>runs on the control-plane node"]

        subgraph argons["namespace argocd"]
          argo["Argo CD<br/>root app and ApplicationSet"]
        end

        subgraph envs["namespaces dev and staging"]
          api["Shortly API<br/>Deployment"]
          redis["Redis<br/>cache"]
          pg[("PostgreSQL<br/>StatefulSet and PVC")]
        end

        subgraph mon["namespace monitoring"]
          prom["Prometheus"]
          am["Alertmanager"]
          graf["Grafana"]
        end

        subgraph logns["namespace logging"]
          alloy["Grafana Alloy"]
          loki[("Loki<br/>PVC")]
        end

        subgraph kyv["namespace kyverno"]
          kyverno["Kyverno<br/>ValidatingPolicies"]
        end
      end
    end

    user --> ingress
    ingress --> api
    ingress --> graf
    api --> redis
    api --> pg
    prom -- "scrapes /metrics" --> api
    prom --> am
    graf --> prom
    graf --> loki
    alloy -- "reads pod logs through the API server" --> loki
    kyverno -. "admission webhook" .-> envs
    argo -. "syncs from Git" .-> envs
```

### 3.2 App-of-apps

One `root` Application is applied by hand. It watches `deploy/apps/`, so adding a platform component means adding one file there.

```mermaid
flowchart LR
    root["root Application<br/>path deploy/apps"] --> appset["ApplicationSet shortly<br/>list: dev and staging"]
    root --> kps["kube-prometheus-stack<br/>sync-wave -1"]
    root --> mc["monitoring-config<br/>alerts, dashboards, datasource"]
    root --> loki["loki"]
    root --> alloy["alloy"]
    root --> kyv["kyverno"]
    root --> kp["kyverno-policies<br/>path policies"]
    appset --> dev["shortly-dev"]
    appset --> stg["shortly-staging"]
```

That makes nine Argo CD Applications: `root`, `shortly-dev`, `shortly-staging`, `kube-prometheus-stack`, `monitoring-config`, `loki`, `alloy`, `kyverno`, `kyverno-policies`.

### 3.3 Delivery flow

```mermaid
sequenceDiagram
    actor Dev as Developer
    participant Git as Git repository
    participant Argo as Argo CD
    participant K8s as Kubernetes API

    Dev->>Git: git push (chart, values, policies)
    Argo->>Git: poll every ~3 minutes, or hard refresh
    Git-->>Argo: new commit
    Argo->>Argo: render the chart and compare with the live state
    Argo->>K8s: server-side apply (auto-sync, prune)
    K8s-->>Argo: live state
    Note over Argo,K8s: self-heal re-applies the Git state when the cluster is changed by hand
    Dev->>Git: git revert
    Argo->>K8s: converge to the previous state
```

### 3.4 Redirect request flow

```mermaid
sequenceDiagram
    participant C as Client
    participant I as ingress-nginx
    participant A as Shortly API
    participant R as Redis
    participant P as PostgreSQL

    C->>I: GET /code (the Host header selects the environment)
    I->>A: forward
    A->>R: GET link:code (200 ms budget)
    alt cache hit
        R-->>A: target URL
    else cache miss or Redis down
        A->>P: SELECT url
        P-->>A: target URL
        A->>R: SET with TTL (best effort)
    end
    A->>P: UPDATE clicks = clicks + 1
    A-->>C: 302 Location target URL
```

The cache only holds the target URL. Click counters always come from PostgreSQL, so statistics are never stale. A failing Redis never blocks a redirect.

### 3.5 Observability data flow

```mermaid
flowchart LR
    subgraph pods["Pods in dev and staging"]
      a1["Shortly API /metrics"]
      a2["stdout logs"]
    end
    kubelet["kubelet cAdvisor"] --> prom
    ksm["kube-state-metrics"] --> prom
    a1 -- "ServiceMonitor" --> prom["Prometheus"]
    prom --> rules["PrometheusRule<br/>5 Shortly alerts"]
    rules --> am["Alertmanager"]
    a2 -- "pod log API" --> alloy["Grafana Alloy"]
    alloy -- "push" --> loki["Loki"]
    prom --> graf["Grafana"]
    loki --> graf
```

### 3.6 Admission flow

```mermaid
flowchart LR
    rs["ReplicaSet, StatefulSet or kubectl"] --> apiserver["Kubernetes API server"]
    apiserver --> webhook["Kyverno validating webhook"]
    webhook --> cel{"CEL expressions<br/>of 3 ValidatingPolicies"}
    cel -- "all pass" --> allow["Pod admitted"]
    cel -- "any fails" --> deny["Request denied with the policy message"]
    cel -. "Audit action" .-> report["PolicyReport"]
```

The policies only match pods in the `dev` and `staging` namespaces.

### 3.7 Network policy paths

```mermaid
flowchart LR
    ing["ingress-nginx namespace"] -- "8080" --> api["Shortly API pod"]
    mon["monitoring namespace"] -- "8080" --> api
    api -- "5432" --> pg["PostgreSQL pod"]
    api -- "6379" --> rd["Redis pod"]
    api -- "53" --> dns["CoreDNS"]
    other["any other pod or namespace"] -. "blocked" .-> pg
    other -. "blocked" .-> rd
    other -. "blocked" .-> api
```

---

## 4. Repository layout

```text
app/                    Go service (cmd, internal packages, Dockerfile, lint config)
charts/shortly/         Helm chart: API, PostgreSQL, Redis, Ingress, NetworkPolicies, HPA, ServiceMonitor
cluster/                kind configuration and the ingress smoke-test manifest
deploy/
  root-app.yaml         Argo CD root application (applied by hand)
  apps/                 One Argo CD Application or ApplicationSet per platform component
  platform/
    monitoring/         Values for kube-prometheus-stack
    monitoring-config/  Alert rules, Grafana dashboards, Loki datasource (Kustomize)
    logging/            Values for Loki and Alloy
    kyverno/            Values for Kyverno
policies/               Kyverno ValidatingPolicy resources
policies/tests/         Admission test pods and the test runner (not synced by Argo CD)
loadtest/               Placeholder, empty
.github/workflows/      Placeholder, empty
docker-compose.yml      Local API, PostgreSQL and Redis without Kubernetes
Makefile                All workflows
docs/                   Placeholder
```

---

## 5. Prerequisites

| Tool | Tested version | Used for |
|---|---|---|
| Docker | 29.1.3 | kind nodes, image builds, local compose stack |
| kind | v0.30.0 | local Kubernetes cluster |
| kubectl | v1.35 | cluster access |
| Helm | 4.3.2 | chart lint, render, install |
| Go | 1.27.4 | build and test the service (`go.mod` says 1.27) |
| golangci-lint | 2.15.0 | Go linting, with gosec |
| kubeconform | 0.8.0 | Kubernetes schema validation |
| make, jq, curl | system packages | workflows and verification |
| gcc | system package | the Go race detector needs cgo |

**Resources.** Tested on 12 CPUs and 15 GB of RAM. With the whole platform running, 5.5 to 6.4 GiB of RAM stayed available, next to other unrelated workloads. Ports 80 and 443 must be free on the host.

**Names.** The ingress hosts use `localtest.me`, a public domain that resolves to `127.0.0.1`. Without internet DNS, add the hosts to `/etc/hosts`.

Tested on Ubuntu 26.04 LTS.

---

## 6. Quick start

```bash
git clone <this repository>
cd kubeship

make tools-check          # all required tools are installed
make docker-build         # builds kubeship/shortly:dev
make cluster-up           # kind cluster: 1 control plane, 2 workers
make ingress-install      # ingress-nginx, pinned, scheduled on the control plane
make kind-load            # loads the API image into the kind nodes
make argocd-install       # Argo CD, pinned version, server-side apply
```

Argo CD reads from Git, not from your working directory. Every manifest in `deploy/` has a `repoURL` that points at the repository Argo CD should watch.

```bash
grep -rn repoURL deploy/     # change the Git repository URL to your own, commit, push
```

Then hand over control:

```bash
make argocd-bootstrap     # applies the root application
make argocd-status        # all nine applications should become Synced and Healthy
```

Argo CD installs the monitoring stack, logging stack, Kyverno, the policies, and the dev and staging environments. The first run pulls many images, so allow several minutes.

Try it:

```bash
curl -s -X POST -H 'Host: dev.shortly.localtest.me' -H 'Content-Type: application/json' \
  -d '{"url":"https://example.com/docs"}' http://127.0.0.1/api/links
```

| URL (port 80 on 127.0.0.1) | What |
|---|---|
| `dev.shortly.localtest.me` | Shortly, dev environment |
| `staging.shortly.localtest.me` | Shortly, staging environment |
| `grafana.localtest.me` | Grafana |
| `prometheus.localtest.me` | Prometheus |
| `alertmanager.localtest.me` | Alertmanager |

Nothing is exposed beyond `127.0.0.1`.

---

## 7. Step-by-step build guide

The project was built in small steps. Each step was tested and then committed on its own, and bug fixes are separate commits.

### Phase 1. Repository skeleton and Makefile
Folders from the planned layout, `.gitignore`, `.editorconfig`, and a Makefile with `help` and `tools-check`. The Makefile uses `.RECIPEPREFIX := >`, so recipe lines survive copy and paste (no tab problems).
Commit: `feat: add repository skeleton, gitignore and Makefile`

### Phase 2. Go service with unit tests
The Shortly API with an in-memory store behind a `Store` interface, so PostgreSQL could be plugged in later without touching the handlers. Health, readiness, Prometheus metrics, structured JSON logs, and graceful shutdown on SIGTERM.
Verification: `gofmt`, `go vet`, `golangci-lint` (0 issues), `go test -race`, and a real run with `curl`, including `exit code: 0` after SIGTERM.
Commit: `feat: add Shortly Go API with in-memory store and unit tests`

### Phase 3. PostgreSQL, Redis, container image, compose stack
A PostgreSQL store (schema created under an advisory lock, so replicas starting together do not race), a Redis cache decorator, a multi-stage `scratch` image that runs as user 65532, and a compose stack bound to `127.0.0.1`.
Verification: 6 PostgreSQL integration tests against a real database, an end-to-end smoke test (3 redirects, 3 clicks, cache hit and miss counted, data survives an API restart), and failure tests for PostgreSQL down, Redis down, and graceful container stop. The image is 5.8 MB.
Commits: `feat: add PostgreSQL store, Redis cache, Dockerfile and compose stack` and the fix `fix: wait up to 60s for PostgreSQL at startup`.

### Phase 4. kind cluster and ingress
A kind configuration with one control plane (labelled `ingress-ready=true`, ports 80 and 443 mapped to `127.0.0.1`) and two workers, plus an ingress-nginx install pinned to `controller-v1.15.1`. `cluster-down` only previews unless `CONFIRM=yes` is given, and it refuses to touch any cluster other than `kubeship`.
Verification: the API image was loaded into the nodes and reached through the ingress (create, redirect, stats). A request with the wrong `Host` header never reached the application.
Commit: `feat: add kind cluster config and ingress-nginx install`

### Phase 5. Helm chart
One chart with the API, a PostgreSQL StatefulSet with a persistent volume, Redis, an Ingress, NetworkPolicies, and optional HPA and ServiceMonitor. Values files for dev and staging only change what differs.
Verification: `helm lint --strict`, kubeconform in strict mode on three renderings, and a real install. Data survived deleting the PostgreSQL pod. Cross-namespace connections to PostgreSQL and Redis timed out (4 seconds), while ingress-nginx was reachable immediately.
Commit: `feat: add Shortly Helm chart with dev and staging values`

### Phase 6. Argo CD, app-of-apps, ApplicationSet
Argo CD installed with server-side apply, a `root` Application, and an ApplicationSet that creates `shortly-dev` and `shortly-staging`. The two Helm releases were removed with `helm uninstall`, and Argo CD took over. The PostgreSQL volumes were reused and the stored links survived.
Commit: `feat: add Argo CD bootstrap, app-of-apps root and Shortly ApplicationSet`

### Phase 7. GitOps demonstrations
Drift correction, a deleted resource, and a rollback with `git revert`. Details in [section 10](#10-gitops-demonstrations).
Commits: `test: simulate a bad cacheTTL rollout in dev for the rollback demo` and `revert: roll back invalid cacheTTL in dev`.

### Phase 8. Metrics, alerts, dashboards
kube-prometheus-stack through Argo CD (chart and values from different sources), ServiceMonitors in both environments, five alert rules, and a Shortly dashboard. The alert rules and dashboard sit in a Kustomize directory managed by their own Argo CD Application.
Commits: `feat: add kube-prometheus-stack managed by Argo CD`, `feat: add Shortly alert rules, Grafana dashboard and ServiceMonitor`, and the fix `fix: pin the Grafana admin password so Argo CD stops rotating it`.

### Phase 9. Centralised logging
Loki in monolithic mode with filesystem storage and 24 hour retention, and Grafana Alloy reading pod logs through the Kubernetes API. A Loki datasource and a "Shortly logs" dashboard.
Commits: `feat: add Loki and Grafana Alloy for centralised logging` and `feat: add Loki datasource and a Shortly logs dashboard`.

### Phase 10. Kyverno
Kyverno installed through Argo CD with one replica per controller and no policies, so install problems and policy problems could be told apart.
Commit: `feat: add Kyverno managed by Argo CD`

### Phase 11. Policies, warn first, then deny
Three `ValidatingPolicy` resources, first with `Warn` and `Audit`. PolicyReports had to show zero failures for the existing workloads before the switch to `Deny`. The tests use server-side dry-runs, so nothing is created.
Commits: `feat: add Kyverno policies in warn and audit mode` and `feat: enforce Kyverno policies in dev and staging`.

---

## 8. Component reference

### 8.1 Shortly API

| Method and path | Result |
|---|---|
| `POST /api/links` | Body `{"url": "..."}`. `201` with `code`, `short_url`, `url`. Only `http` and `https` URLs are accepted (`400` otherwise) |
| `GET /{code}` | `302` to the target URL, and one click is counted. `404` for an unknown code |
| `GET /api/links/{code}/stats` | `200` with `code`, `url`, `clicks`, `created_at` |
| `GET /healthz` | Liveness. Always `200` while the process runs, it does not depend on any database |
| `GET /readyz` | Readiness. `200` when PostgreSQL answers, `503` otherwise. Redis is optional and does not affect it |
| `GET /metrics` | Prometheus metrics |

**Configuration** (environment variables):

| Variable | Default | Meaning |
|---|---|---|
| `PORT` | `8080` | Listen port |
| `BASE_URL` | `http://localhost:<PORT>` | Public URL used to build short links |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `SHUTDOWN_TIMEOUT` | `10s` | Time allowed for in-flight requests after SIGTERM |
| `DATABASE_URL` | empty | PostgreSQL connection string. Empty means an in-memory store, and links are lost on restart |
| `REDIS_ADDR` | empty | `host:port` of Redis. Empty disables the cache |
| `CACHE_TTL` | `10m` | How long a redirect target stays cached |

The API waits up to 60 seconds for PostgreSQL at startup instead of crashing.

**Metrics:**

| Metric | Labels |
|---|---|
| `shortly_http_requests_total` | `method`, `route`, `status` |
| `shortly_http_request_duration_seconds` (histogram) | `method`, `route` |
| `shortly_links_created_total` | none |
| `shortly_redirects_total` | none |
| `shortly_cache_requests_total` | `result` = `hit`, `miss`, `error` |

The `route` label is the route pattern (`/{code}`), not the real path, so the label has low cardinality.

### 8.2 Helm chart (`charts/shortly`)

| Value | Default | Meaning |
|---|---|---|
| `image.repository`, `image.tag` | `kubeship/shortly`, `dev` | API image. Always a fixed tag |
| `replicaCount` | `1` | Ignored when `hpa.enabled` is true |
| `logLevel`, `cacheTTL` | `info`, `10m` | Passed to the API |
| `ingress.enabled`, `ingress.className`, `ingress.host` | `true`, `nginx`, `shortly.localtest.me` | Ingress |
| `resources` | requests 25m CPU and 32Mi, limit 128Mi memory | API resources |
| `hpa.*` | disabled, 1 to 5 replicas, 70% CPU | HorizontalPodAutoscaler (never run in this project) |
| `serviceMonitor.enabled` | `false` (`true` in dev and staging) | Prometheus Operator ServiceMonitor |
| `postgres.auth.*` | user and database `shortly`, throwaway password | Set `existingSecret` to use your own Secret |
| `postgres.persistence.size` | `1Gi` | PVC size |
| `redis.*` | `redis:7-alpine`, 64Mi limit | Cache, no persistence |
| `networkPolicy.*` | enabled, `ingress-nginx`, `monitoring` | Namespaces allowed to reach the API |

**Environment differences:**

| | dev | staging |
|---|---|---|
| Host | `dev.shortly.localtest.me` | `staging.shortly.localtest.me` |
| API replicas | 1 | 2 |
| Log level | `debug` | `info` |
| API resources | 25m CPU and 32Mi, limit 128Mi | 50m CPU and 64Mi, limit 128Mi |
| PostgreSQL volume | 1Gi | 2Gi |
| ServiceMonitor | on | on |

The API pod runs as user 65532 with a read-only root filesystem, no privilege escalation, all capabilities dropped, the `RuntimeDefault` seccomp profile, and no service account token. It has a startup probe (up to 90 seconds), a liveness probe, a readiness probe, and a rolling update with `maxUnavailable: 0`.

**NetworkPolicies** (four per environment):

| Policy | Effect |
|---|---|
| `default-deny` | Denies all ingress and egress for every pod in the namespace |
| `api` | Ingress on 8080 from the `ingress-nginx` and `monitoring` namespaces. Egress to PostgreSQL (5432), Redis (6379), and CoreDNS (53) |
| `postgres` | Ingress on 5432 from the API only |
| `redis` | Ingress on 6379 from the API only |

### 8.3 Argo CD applications

| Application | Source | Namespace | Notes |
|---|---|---|---|
| `root` | `deploy/apps` | `argocd` | Applied by hand |
| `shortly-dev`, `shortly-staging` | `charts/shortly` with `values-<env>.yaml` | `dev`, `staging` | Generated by the ApplicationSet |
| `kube-prometheus-stack` | Helm chart 94.5.0 and `deploy/platform/monitoring/values.yaml` | `monitoring` | Sync wave -1, server-side apply |
| `monitoring-config` | `deploy/platform/monitoring-config` (Kustomize) | `monitoring` | Alerts, dashboards, Loki datasource |
| `loki` | Helm chart 21.6.6 (Loki 3.7.11) | `logging` | Monolithic, 2Gi PVC |
| `alloy` | Helm chart 1.16.0 (Alloy v1.22.0) | `logging` | One replica |
| `kyverno` | Helm chart 3.10.0 (Kyverno v1.20.0) | `kyverno` | One replica per controller |
| `kyverno-policies` | `policies` | `kyverno` | Policies in `Deny` and `Audit` mode |

All applications use automated sync with prune and self-heal, and retry with backoff.

### 8.4 Alert rules

| Alert | Condition | For | Severity |
|---|---|---|---|
| `ShortlyHighErrorRate` | More than 5% of requests return 5xx over 5 minutes | 5m | critical |
| `ShortlyHighLatency` | p95 latency above 500 ms (probe routes excluded) | 10m | warning |
| `ShortlyPodRestarting` | More than 2 container restarts in 15 minutes | 1m | warning |
| `ShortlyDatabaseDown` | PostgreSQL StatefulSet has no ready replica | 1m | critical |
| `ShortlyApiTargetDown` | Prometheus cannot scrape an API pod | 2m | critical |

### 8.5 Dashboards

| Dashboard | Panels |
|---|---|
| Shortly | Links created, redirects served, 5xx ratio, cache hit ratio, request rate by route, latency p50/p95/p99, responses by status, cache lookups, CPU and memory per pod, container restarts. Eleven panels in total, with a namespace selector |
| Shortly logs | Log lines per minute by level, Shortly API logs, warnings and errors, all logs of the selected namespaces. A free-text search box filters every panel |

### 8.6 Logging

Alloy tails every pod through the Kubernetes API (no host mounts) and pushes to Loki. Labels:

| Label | Source |
|---|---|
| `namespace`, `pod`, `container` | Pod metadata |
| `app`, `component` | `app.kubernetes.io/name` and `app.kubernetes.io/component` |
| `level` | The `level` field of JSON log lines, lowercased (`INFO` and `info` end up in the same stream) |

Loki keeps logs for 24 hours on a 2Gi volume. The retention is configured. Deletion of old data was not observed, because that needs more than 24 hours.

### 8.7 Kyverno policies

All three are `ValidatingPolicy` resources (CEL), cluster-scoped, matching pod `CREATE` in the `dev` and `staging` namespaces, with `failurePolicy: Fail` and actions `Deny` and `Audit`.

| Policy | Rule |
|---|---|
| `require-run-as-non-root` | `runAsNonRoot` must be true on the pod or on every container (container wins) |
| `require-resource-limits` | Every container needs `limits.memory` and `requests.cpu` and `requests.memory` |
| `disallow-latest-tag` | Images need an explicit tag or a digest, and the tag must not be `latest` |

Kyverno also evaluated Deployments, ReplicaSets, and StatefulSets, so PolicyReports cover controllers as well as pods.

### 8.8 Makefile targets

| Target | What it does |
|---|---|
| `tools-check` | Checks the required tools |
| `fmt`, `lint-go`, `test`, `build`, `run`, `tidy` | Go workflows (`test` uses the race detector) |
| `test-integration` | PostgreSQL integration tests against the compose database |
| `docker-build`, `compose-up`, `compose-down`, `compose-ps`, `compose-logs` | Container image and local stack |
| `cluster-up`, `cluster-down`, `cluster-status` | kind cluster. `cluster-down` previews unless `CONFIRM=yes` |
| `ingress-install` | ingress-nginx, pinned, pinned to the control-plane node |
| `kind-load` | Loads the API image into the kind nodes |
| `helm-lint`, `helm-template`, `helm-validate` | Chart checks (`helm-template ENV=dev` renders one environment) |
| `helm-install`, `helm-uninstall` | Direct Helm release of one environment. `helm-uninstall` previews unless `CONFIRM=yes` |
| `argocd-install`, `argocd-bootstrap`, `argocd-status`, `argocd-validate` | Argo CD |
| `monitoring-validate`, `logging-validate`, `kyverno-validate` | Render and validate each platform component |
| `policy-validate`, `policy-test` | Policies: server-side dry-run, and admission tests (`MODE=warn` or `MODE=deny`) |

### 8.9 Versions

| Component | Version |
|---|---|
| Kubernetes (kind node image) | v1.34.0 |
| ingress-nginx | controller-v1.15.1 (the project is retired, see [Security](#12-security-considerations)) |
| Argo CD | v3.4.12 |
| kube-prometheus-stack chart | 94.5.0 |
| Grafana | 13.3.2 |
| Loki chart | 21.6.6 |
| Alloy chart | 1.16.0 |
| Kyverno chart | 3.10.0 |
| PostgreSQL, Redis | 17, 7-alpine |
| Go dependencies | pgx v5.13.0, go-redis v9.24.1, Prometheus client_golang v1.25.0, miniredis v2.41.0 |

---

## 9. Tests and quality gates

All gates run locally through `make`. They are **not** wired into a CI pipeline yet.

### 9.1 Go

| Package | Result |
|---|---|
| `config` | 4 tests, 100% coverage |
| `server` | 13 tests, 89.4% coverage |
| `store` | 6 in-memory tests, 4 cache tests (miniredis), 6 PostgreSQL integration tests. Coverage 44.4% without a database, because the PostgreSQL tests are skipped unless `TEST_DATABASE_URL` is set |
| Total | 33 test functions, 27 unit tests and 6 integration tests, run with `-race` |

`golangci-lint` runs the standard linters plus `errorlint`, `gosec`, `misspell`, and `unconvert`, with formatters `gofmt` and `goimports`. The result is 0 issues. The one deliberate exception is a `//nolint:gosec` on the redirect, with the reason written next to it: redirecting to a stored URL is the purpose of a URL shortener, and only `http` and `https` URLs are accepted when a link is created.

### 9.2 Helm and manifests

| Gate | Scope |
|---|---|
| `helm lint --strict` | dev, staging, and dev with HPA and ServiceMonitor on |
| `kubeconform -strict` | the same three renderings (13, 13, and 14 resources) |
| `kubeconform` | the rendered kube-prometheus-stack (94 valid), Loki (10 valid), Alloy (6 valid), Kyverno (50 valid, 22 skipped because no schema is published for them), and the Argo CD applications |
| Server-side dry-run | every Kyverno policy against the live Kyverno API, which also compiles the CEL expressions |

### 9.3 Policy admission tests

`make policy-test MODE=warn|deny` runs 8 server-side dry-runs (nothing is created) and checks that only the expected policy fires:

| Test | Warn mode | Deny mode |
|---|---|---|
| Compliant pod in `dev` and in `staging` | accepted | accepted |
| Root pod, pod without limits, `:latest` image, image without tag (`dev`) | warned | rejected |
| `:latest` image in `staging` | warned | rejected |
| Pod that breaks every rule, in the `default` namespace | accepted | accepted |

All 8 passed in both modes. The last row proves that the policies do not reach outside `dev` and `staging`.

### 9.4 End-to-end and negative tests

| Test | Result |
|---|---|
| Create, 3 redirects, stats | Clicks equal 3. The Redis entry exists. Cache metrics show 1 miss and 2 hits |
| API restart | Stored clicks unchanged (PostgreSQL persistence) |
| Metrics accuracy | Per-environment redirect counters matched the number of requests sent |
| Alert firing | See [section 11](#11-resilience-tests) |
| Log pipeline | 9 requests produced exactly 9 log lines in each environment, and the `level` label was lowercase |
| NetworkPolicies | Cross-namespace access to PostgreSQL and Redis timed out after 4 seconds. The ingress controller was reachable immediately. Prometheus still scraped the API |

---

## 10. GitOps demonstrations

| Demonstration | What was done | Result |
|---|---|---|
| Replica drift | `kubectl scale` the dev API to 3 replicas | Argo CD set it back to 1 within 2 seconds |
| Deleted resource | Deleted the Redis Service in dev | Recreated within 2 seconds, and the API stayed ready |
| Bad rollout | Committed `cacheTTL: forever` (it passes `helm lint` and kubeconform) | The new pod crash-looped with `invalid CACHE_TTL`. The old pod kept serving, and 20 of 20 requests returned 200 (`maxUnavailable: 0`) |
| Rollback | `git revert` of that commit | Argo CD converged to the old state. The original pod had not been restarted, the failed ReplicaSet was scaled to 0, and the Argo CD history lists the three revisions |
| Helm to Argo CD migration | Uninstalled both Helm releases, then handed over to Argo CD | PostgreSQL reused the same persistent volumes, and the stored links survived |

Argo CD polls Git about every 3 minutes. Locally there is no webhook, so after a push the sync is triggered with:

```bash
kubectl --context kind-kubeship -n argocd annotate application root argocd.argoproj.io/refresh=hard --overwrite
```

---

## 11. Resilience tests

| Failure | Observed behaviour |
|---|---|
| PostgreSQL stopped | `readyz` returns 503 and `healthz` stays 200, so Kubernetes stops routing traffic but does not restart the pod. After PostgreSQL returned, `readyz` was 200 again |
| Redis stopped | Redirects kept returning 302 through PostgreSQL. `readyz` stayed 200 and the `error` cache counter increased |
| Container stopped | SIGTERM was handled: `shutdown signal received`, `server stopped`, exit code 0 |
| PostgreSQL down for 40 seconds while an API pod starts | The pod did not restart (RESTARTS 0), waited, and became ready after PostgreSQL returned |
| Container restarted 4 times (Redis in dev) | `ShortlyPodRestarting` went from pending to firing in about 45 seconds, and the alert was active in Alertmanager |

---

## 12. Security considerations

**What is in place**

- Containers run as non-root. The API image is `scratch` with a single static binary, and the API pod has a read-only root filesystem, dropped capabilities, `RuntimeDefault` seccomp, and no service account token.
- Default-deny NetworkPolicies with explicit allows, verified with negative tests.
- Kyverno denies root containers, missing limits, and `latest` tags in `dev` and `staging`.
- Everything that listens on the host is bound to `127.0.0.1`.
- The PostgreSQL password comes from a Secret. The chart can use an existing Secret.
- Images use fixed tags, and Helm charts are pinned to exact versions.

**Known limitations. Read these before reusing anything.**

- **The passwords in this repository are throwaway values for a local cluster**: the PostgreSQL passwords in the Helm values and compose file, and the pinned Grafana admin password. They are plain text in Git. Use a secret manager (External Secrets, Sealed Secrets, SOPS) for anything real.
- **No TLS.** Traffic to the ingress is plain HTTP on localhost.
- **ingress-nginx is retired.** The Kubernetes project retired it in March 2026, so it gets no further fixes. It is pinned to its last release and exposed only on `127.0.0.1`. A replacement (for example Gateway API) is on the roadmap.
- **The PostgreSQL pod does not use a read-only root filesystem.** The image needs writable paths, and this was not tuned.
- **The Kyverno policies use `failurePolicy: Fail`.** If Kyverno is down, new pods in `dev` and `staging` cannot be created. The blast radius is limited to those two namespaces, but it is a trade-off.
- **Alloy can read the logs of every pod** through cluster-wide RBAC.
- **The Prometheus operator admission webhook is disabled** (it needs certificate jobs that do not mix well with GitOps). Alert rules are therefore validated by Prometheus when it loads them, not when they are applied. The loaded rules were checked in the Prometheus API (`health: ok`).
- **No image scanning** has been run yet (see roadmap).
- Argo CD uses the default `admin` account, and its UI was not exercised.

---

## 13. Operations runbook

**Status**

```bash
make argocd-status                                   # sync and health of all applications
make cluster-status                                  # nodes, and any pod that is not Running or Completed
kubectl --context kind-kubeship -n dev get pods
```

**Force Argo CD to look at Git now**

```bash
kubectl --context kind-kubeship -n argocd annotate application root argocd.argoproj.io/refresh=hard --overwrite
```

After a push, wait until the application shows the new revision, not just `Synced/Healthy`. An old revision can also be `Synced`.

**Roll back a change**

```bash
git revert <commit>
git push origin main
# then refresh as above
```

**Find out why an application is not Synced**

```bash
kubectl --context kind-kubeship -n argocd get application <name> -o jsonpath='{.status.conditions}'
kubectl --context kind-kubeship -n argocd logs deploy/argocd-repo-server --since=15m | grep -i error
```

**Logs and metrics**: open `grafana.localtest.me`, then the `Shortly` and `Shortly logs` dashboards. The Grafana user is `admin`, and the password is pinned in `deploy/platform/monitoring/values.yaml` (throwaway value).

**Test the policies**

```bash
make policy-test MODE=deny
```

**Recreate the cluster**

```bash
make cluster-down              # preview
make cluster-down CONFIRM=yes  # delete
make cluster-up && make ingress-install && make kind-load && make argocd-install && make argocd-bootstrap
```

Data in the PostgreSQL and Loki volumes is lost with the cluster.

---

## 14. Troubleshooting

| Symptom | Cause | Fix |
|---|---|---|
| `curl` to `127.0.0.1` is refused, or nginx answers for the wrong host | The ingress controller is not on the control-plane node, where ports 80 and 443 are mapped | `make ingress-install` pins it to the node labelled `ingress-ready=true` |
| `404` or `503` right after an Ingress is created or a pod restarts | nginx needs a few seconds to load the rule or to see a ready endpoint | Retry for a few seconds |
| An Argo CD application shows `Unknown` | Argo CD cannot reach GitHub or the Helm repository (DNS or network hiccup), or it is re-rendering a chart after a hard refresh | Wait, then check `argocd-repo-server` logs. It recovered by itself each time |
| `Synced` and `Healthy`, but the old revision | Argo CD has not seen the new commit yet | Hard refresh, and compare the revision with `git rev-parse HEAD` |
| `kind load docker-image` fails with `content digest ... not found` for a public image | Docker's containerd image store does not keep all blobs of multi-platform images | Load only your own image. The nodes pull public images themselves |
| API pod restarts at startup while PostgreSQL starts | The database was not reachable within the wait window | The wait is 60 seconds. Check the PostgreSQL pod and its image pull |
| Grafana restarts at every Argo CD refresh | The chart generated a random admin password at each render | Pin `grafana.adminPassword` |
| Kyverno does not enforce a `ClusterPolicy` | Kyverno 1.20 no longer runs the legacy policy types | Use `ValidatingPolicy` (CEL) |
| Pod creation denied in `dev` or `staging` | A Kyverno policy matched | Read the message: it names the policy. Fix the manifest |
| `make policy-test` fails with `failed calling webhook "vpol.validate.kyverno.svc-fail"` | The API server cannot reach Kyverno. Seen once, after the kind node containers and the Kyverno pods had been restarted. The policies use `failurePolicy: Fail`, so new pods in `dev` and `staging` are rejected until the webhook answers. The cause was not investigated | Check the Kyverno pods, the `kyverno-svc` endpoints and the admission controller log. `failurePolicy: Ignore` would trade safety for availability |
| `docker` reports a name or port conflict on 5434, 6380, 18080 | Another local service uses it | Change the host ports in `docker-compose.yml` |

---

## 15. Lessons learned

These are real problems hit while building the project.

1. **A "starting" pod is not a healthy pod.** Each component was checked with readiness, a real request, or a counter, not just `Running`.
2. **`kind load` can fail on public images with Docker's containerd image store** (`ctr: content digest ... not found`). Only the project's own image is loaded. The nodes pull the rest.
3. **A comment and a constant disagreed.** The code said it waited 60 seconds for PostgreSQL but made 30 attempts. A slow image pull showed it, with a crash loop. Fixed in its own commit, and verified with a test that waits longer than the old limit.
4. **The kind manifest of ingress-nginx did not pin the controller to the node with the host ports.** The controller landed on a worker, and the connection was accepted by Docker but went nowhere. The install target now patches a node selector.
5. **`helm lint` and kubeconform do not catch meaning.** `cacheTTL: forever` passed both. The application rejected it at startup, and `maxUnavailable: 0` kept the old pod serving. Admission and runtime checks are needed as well.
6. **`Synced/Healthy` can describe an old commit.** Wait loops compare the application's revision with `git rev-parse HEAD`.
7. **Random values and GitOps do not mix.** The Grafana chart generated a password at every render, and Argo CD renders with `helm template`, so the Secret changed and Grafana restarted. Pinning the value fixed it.
8. **Chart schemas move.** Loki chart 21 dropped keys the older documentation still showed, and Alloy runs its config text through Helm's `tpl`, so Go template braces had to be escaped.
9. **Kyverno 1.20 removed `ClusterPolicy`.** The policies are CEL `ValidatingPolicy` resources, and each was validated with a server-side dry-run against the live API.
10. **Lint caught real findings.** gosec flagged a fake credential in a test and the open redirect. The first was changed, the second was documented where it occurs.
11. **Roll out policies in two phases.** Warn and Audit first, then PolicyReports must show zero failures for the existing workloads, then Deny.
12. **Retired projects are still in tutorials.** ingress-nginx was retired in March 2026, and the project documents the choice and the plan.
13. **A pasted shell block does not stop at `false`.** A chart download timed out, the version variable stayed empty, and empty values were written into the Application files. Guards now check the result before writing, and a check that prints nothing or `0` is never read as a pass.
14. **Counts beat impressions.** Sending exactly 9 requests and finding exactly 9 log lines proved the whole log pipeline.
15. **A webhook that fails closed can block the cluster it protects.** After the cluster nodes had been restarted, the API server could not reach the Kyverno webhook and the policy tests failed with `failed calling webhook`. This is the `failurePolicy: Fail` trade-off from the security section, seen in practice. kube-controller-manager also logged a few `Unauthorized` errors (8 lines in 24 hours) while syncing a StatefulSet and EndpointSlices. Neither problem was investigated before the cluster was deleted.

---

## 16. Cleanup

Everything this project creates has a fixed name. Do not use broad prune commands.

```bash
make cluster-down CONFIRM=yes                          # kind cluster kubeship, and with it everything inside
make compose-down                                      # only if the local compose stack was started
docker volume rm kubeship-local_pgdata                 # compose database volume
docker image rm kubeship/shortly:dev                   # the API image
```

Check images first, because other projects on the same machine may use the same public images (`postgres`, `redis`, `golang`, and the kind node image):

```bash
docker image ls
docker ps -a --filter ancestor=<image>
```

Then remove the repository folder. Remove tools you installed only for this project (kind, golangci-lint, kubeconform, and a project-specific Go toolchain) if you do not need them elsewhere.

---

## 17. Roadmap

Planned in the original design, not built yet:

- **Trivy** scans of the API image and of the Kubernetes manifests (the tool was installed but no scan was run).
- **Autoscaling and a load test:** metrics-server, the HPA that is already in the chart, and a k6 script showing replicas grow under load and shrink afterwards.
- **GitHub Actions CI:** golangci-lint, `go test -race`, Helm lint and render, kubeconform, Trivy, and an image build, and a CI badge.

Beyond that:

- Move **ingress-nginx under Argo CD** (it needs care with its admission jobs), or replace it with a maintained controller or Gateway API.
- **Secrets** with Sealed Secrets, SOPS, or External Secrets instead of values in Git.
- **TLS** with cert-manager.
- A **PostgreSQL exporter**, so the database alert uses database metrics and not only pod readiness.
- Versioned image tags and digests produced by CI, instead of the `dev` tag.
- Kyverno CLI tests in CI, and policy exceptions where needed.
- Backups of the PostgreSQL volumes.

---

## 18. License

MIT. See the `LICENSE` file.
