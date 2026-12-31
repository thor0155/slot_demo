# Spinstack

A simulated iGaming platform: player site, game provider integration, wallet and back office on Go microservices.

It started as a slot machine demo and grew into the whole platform around the game:

| Part | What it is |
|---|---|
| **Platform site** | React web app (sign-in, lobby, member center, top-ups); opens games in an iframe |
| **Game client** | Cocos Creator web game (one cascade slot), launched from the platform site |
| **Admin web** | React back office (members, wallets, bets, live monitoring, finance reports) |
| **Backend** | Go microservices on [go-framework](https://github.com/thor0155/go-framework) (a separate repository), plus a project `pkg` module |

| Service | Responsibility |
|---|---|
| `auth` | registration, login, two-factor authentication |
| `game` | slot engine and spins; the platform's own game provider |
| `payment` | credit top-ups (mock provider), reconciliation |
| `platform` | player wallet and ledger, lobby and catalog, provider API |
| `admin` | back office API |

> Virtual credits only. No real money is involved; payments use a mock provider.

System design documents live in [docs/](docs/README.md) ([繁體中文](docs/README.zh-TW.md)), one file per system.

## Roadmap

| Phase | Scope | Status |
|---|---|---|
| 1 | Backend skeleton, migrations, docker-compose | ✅ |
| 2 | auth service | ✅ |
| 3 | game service (slot engine, wallet, spin, mock payment) | ✅ |
| 3.5 | payment service, split out of game (orders, mock provider, callbacks) | ✅ |
| 4 | Cocos game client (sign-in screens and lobby, slot, member center and top-ups) | ✅ |
| 4.5 | platform service: the wallet moves out of game (debit, credit, rollback; lobby and catalog) | ✅ |
| 4.6 | React platform site and game launch (launch token, game session, the Cocos client as the game only in an iframe, provider integration) | ✅ |
| 5 | admin service and React admin web (operations, gaming and cash reports, reconciliation, finance pages; [docs/12-accounting.md](docs/12-accounting.md)) | ✅ |
| 6 | Kubernetes and GitHub Actions | ✅ |
| 7 | Internal service APIs over gRPC (buf, protovalidate; the provider wallet API stays HTTP; [docs/07-protocol.md](docs/07-protocol.md#internal-grpc-apis)) | ✅ |
| 8 | TOTP recovery codes for players: sign in and turn TOTP off when the authenticator is lost ([docs/01-auth-service.md](docs/01-auth-service.md)) | ✅ |
| 9 | Admin hardening: step-up TOTP for sensitive actions, two-person approval of large adjustments, admin site restricted by network; player TOTP reset by an admin or by email after a 72-hour wait ([docs/04-admin-service.md](docs/04-admin-service.md)) | ✅ |
| 10 | Observability with Grafana: metrics and dashboards of every service and its internal RPCs, alerts, central logs, traces | ✅ |
| 11 | Game rules for players: a paged rules screen and first-run intro in the game, game info on the platform site, demo mode with virtual credits ([docs/00-overview.md](docs/00-overview.md#development-phases)) | ✅ |
| 12 | Security hardening: network policies that deny by default (egress included) and NATS users with their own subjects; then per-user NATS inboxes, Redis ACLs, Pod Security, Gateway rate limits and security headers, a secret store, mutual TLS between the pods (Istio ambient) ([docs/00-overview.md](docs/00-overview.md#development-phases)) | ✅ |

✅ done · 🚧 in progress · 📋 planned

## Prerequisites

- Go 1.27.5+, [Task](https://taskfile.dev/) 3.x, Docker with Compose
- Node.js 22 LTS (game client tests, platform site, admin web) and Google Chrome (UI tests)
- Cocos Creator 3.8.4 via Cocos Dashboard (game client build)

## Quick start

### A. Everything in containers

```bash
cp .env.example .env          # optional: development defaults are built in
task client:build             # optional: Cocos CLI build of the game client (desktop session)
task docker:up                # builds every image, then starts the backend and every front end
curl localhost:8081/readyz    # auth (game: 8082, admin: 8084, payment: 8086, platform: 8087)
```

`task docker:up` builds every image, then starts the backend (keys, data stores, migrations, then auth / game / admin / payment / platform), the platform site at http://localhost:5175 and the back office at http://localhost:5174. The game client at http://localhost:5173 comes from its Cocos build, which `task docker:up` makes first when there is none (`task client:build`: Windows or macOS with Cocos Creator; `CLIENT=false` leaves the client out). `task backend:build` and `task backend:up` do the backend alone. After a front-end change, rebuild and restart just that one:

```bash
task web:up                   # platform site
task admin-web:up             # back office
task client:up                # game client (opened by Play on the platform site)
```

The compose stack creates the first super admin `admin@slotdemo.local` / `admin_dev_pw1`, already enrolled in TOTP with the secret in `.secrets/admin-bootstrap.totp`. Elsewhere, see [docs/04-admin-service.md](docs/04-admin-service.md) for `ADMIN_BOOTSTRAP_EMAIL` and the `admin create` command.

### B. Infra in containers, services with `go run`

```bash
task backend:work             # local go.work: gopls, and a go-framework checkout next to slot_demo
task docker:infra
task docker:forward           # port-forward data stores to 127.0.0.1
task auth:migrate && task auth:run
task game:migrate && task game:run
task admin:migrate && task admin:run
task payment:migrate && task payment:run
task platform:migrate && task platform:run
```

A MySQL volume created before a service's database existed: `task docker:mysql:init` re-runs the (idempotent) init script that creates the databases and users.

### C. Kubernetes (local)

On Docker Desktop's Kubernetes (kind), with the release images from Docker Hub:

```bash
task k8s:apply                # certificate (Let's Encrypt staging; ISSUER=production for a trusted one), data stores, migrations, services and Gateway, monitoring (needs DNS_API_TOKEN once)
task k8s:upgrade              # after a release: the same, with the services restarted on the new images
task k8s:status
task k8s:grafana              # Grafana's address (https://grafana.<K8S_DOMAIN>) and password: the services', internal RPCs', logs and traces dashboards
```

First set your own domain in `.env`: `K8S_DOMAIN` (the sites go under it), `K8S_DNS_ZONE` (the Cloudflare zone it is in) and `DNS_API_TOKEN` (see `.env.example`). Point `platform.<K8S_DOMAIN>`, `play.<K8S_DOMAIN>`, `admin.<K8S_DOMAIN>` and `grafana.<K8S_DOMAIN>` at `127.0.0.1` in the hosts file (`task k8s:hosts` prints the line), then open https://platform.<K8S_DOMAIN> (back office: https://admin.<K8S_DOMAIN>). `task k8s:delete` removes the project but keeps its data (the MySQL and NATS volumes) for the next apply; `task k8s:delete:all` also deletes the data, and the shared cert-manager, Envoy Gateway and monitoring stack. See [docs/08-infrastructure.md](docs/08-infrastructure.md#kubernetes).

### Tests

```bash
task backend:test                                   # unit tests of every Go module (MySQL, Redis and NATS in testcontainers)
task backend:lint                                   # golangci-lint, the version CI runs; task backend:vuln for govulncheck
task auth:e2e                                       # end-to-end, against the running stack; also game, payment, platform, admin
task provider:check:slotdemo                        # conformance checks of our own game as a provider (docs/13)
task web:test && task web:test:browser              # platform site: unit tests, Playwright flows
task admin-web:test && task admin-web:test:browser  # back office: unit tests, Playwright flows
task client:test && task client:e2e && task client:test:browser
```

Run `task --list` for every task. [docs/08-infrastructure.md](docs/08-infrastructure.md#tests) lists the test options.

### Release

Pushing a `v*` tag runs every check and the end-to-end suites, then pushes the tested images to Docker Hub (`thorlin/slot-demo-*`). The game client image is built on a developer machine, since the Cocos build needs a GUI. `task release TAG=vX.Y.Z` runs the whole pipeline from `main`: builds and tests the client, tags and pushes, waits for the workflow, then pushes the client image (`UPGRADE=true` then runs `k8s:upgrade`). See [docs/08-infrastructure.md](docs/08-infrastructure.md#ci-github-actions).

## Endpoints

| Endpoint | URL |
|---|---|
| auth / game / admin / payment / platform HTTP | http://localhost:8081 / 8082 / 8084 / 8086 / 8087 |
| game / admin WebSocket | ws://localhost:8083 / 8085 |
| Platform site (`task web:up`) | http://localhost:5175 |
| Admin web (`task admin-web:up`) | http://localhost:5174 |
| Game client (`task client:up`) | http://localhost:5173, opened by Play on the platform site (it needs a launch token) |
| Mailpit (dev mail inbox) | http://127.0.0.1:8025 |
| MySQL / Redis / NATS / SMTP (`task docker:forward` only) | 127.0.0.1: 13306 / 16379 / 14222 / 11025 |

Data stores publish no ports. Use `task docker:mysql` / `task docker:redis` (exec) or `task docker:forward` (like `kubectl port-forward`, loopback only).

## Layout

```
app/
├── backend/                  one shared Dockerfile; every service is its own Go module
│   ├── go.work.example       local workspace template: task backend:work
│   ├── buf.yaml, buf.gen.yaml  internal gRPC APIs: buf module and code generation (task backend:proto)
│   ├── proto/                .proto files, packages slotdemo.<service>.v1
│   ├── pkg/                  project conventions: API error codes, token audiences, e2e helpers, keygen; pb/ (generated from proto/)
│   ├── auth/                 each service: cmd/{server,migrate}, configs/, internal/{handler,service,dao,model}, e2e/
│   ├── game/                 + internal/slot (math engine)
│   ├── payment/              + mock provider, checkout page, reconciliation
│   ├── platform/             wallet, ledger, catalog, provider API
│   └── admin/                back office API; migrate also holds the admin CLI
├── platform-web/             React site (tests: unit, ui/; nginx Dockerfile)
├── admin-web/                React back office (tests: unit, ui/; nginx Dockerfile)
├── game-client/              Cocos Creator 3.8 project (tests: unit, e2e/, ui/; nginx Dockerfile)
├── infra/                    mysql/ init script, nats/ streams, onboard/ (provider slotdemo and its game)
├── compose/                  infra.yaml, backend.yaml, web.yaml: the stack's parts
└── docker-compose.yaml       includes them; profiles: infra, backend, web, client
deploy/                       Kubernetes (Kustomize): bootstrap, data, migration, apps; namespace slot-demo
docs/                         system design, one file per system (en + zh-TW)
resources/taskfiles/          Task includes (backend, service, docker, client, web, admin-web, k8s)
resources/helm/               values of the NATS and NACK charts
taskfile.yaml                 entry point: task --list
.secrets/                     development keys and tokens for compose and go run (task keys:generate, not committed); Kubernetes takes its own from Infisical
```

## Screenshots

### Gameplay
![Gameplay](resources/images/play_screenshot.png)

### Platform
![Platform](resources/images/platform_screenshot.png)

### Admin
![Gameplay](resources/images/admin_screenshot.png)