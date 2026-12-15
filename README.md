# Slot Demo

Demonstrating the gameplay of a slot machine.

This also encompasses applications offering more comprehensive services, such as:

- **Platform site**: React web app (sign-in, lobby, member center, top-ups); opens games in an iframe
- **Game client**: Cocos Creator web game (one cascade slot), launched from the platform site
- **Admin web**: React back office (members, wallets, bets, live monitoring)
- **Backend**: Go microservices on [go-framework](https://github.com/thor0155/go-framework) (a separate repository), plus a project `pkg` module
  - `auth`: registration, login, two-factor authentication
  - `game`: slot engine and spins
  - `payment`: credit top-ups (mock provider)
  - `platform`: player wallet and ledger (split out of game in phase 4.5)
  - `admin`: back office API (phase 5)

> Virtual credits only. No real money is involved; payments use a mock provider.

System design documents live in [docs/](docs/README.md) ([繁體中文](docs/README.zh-TW.md)), one file per system.

## Roadmap

| Phase | Scope | Status |
|---|---|---|
| 1 | Backend skeleton, migrations, docker-compose | ✅ done |
| 2 | auth service | ✅ done |
| 3 | game service (slot engine, wallet, spin, mock payment) | ✅ done |
| 3.5 | payment service, split out of game (orders, mock provider, callbacks; credits the wallet through game) | ✅ done |
| 4 | Cocos game client (4.1 sign-in screens + lobby, 4.2 slot, 4.3 member center and top-ups) | ✅ |
| 4.5 | platform split: wallet out of game (4.5.1 platform service + wallet, 4.5.2 debit/credit/rollback, game and payment move over, 4.5.3 lobby and catalog) | ✅ done |
| 4.6 | platform web in React and game launch (4.6.1 platform-web ✅, 4.6.2 launch token and game session ✅, 4.6.3 Cocos client becomes the game only, in an iframe ✅, 4.6.4 provider integration: 4.6.4a providers and the signed provider API ✅, 4.6.4b balance callbacks ✅, 4.6.4c onboarding tools ✅) | ✅ |
| 5 | admin service + React admin web (5.1 admin base, 5.2 operations, 5.3 platform gaming reports, 5.4 payment cash reports and reconciliation, 5.5 finance pages; see [docs/12-accounting.md](docs/12-accounting.md)) | ✅ |
| 6 | Kubernetes + GitHub Actions | ⏳ |

## Prerequisites

- Go 1.26+, [Task](https://taskfile.dev/) 3.x, Docker with Compose
- Node.js 22 LTS (game client tests, platform web, admin web) and Google Chrome (UI tests)
- Cocos Creator 3.8.4 via Cocos Dashboard (game client build)

## Quick start

```bash
cp .env.example .env          # optional: development defaults are built in

# A. everything in containers
task docker:build
task docker:up                # keys -> infra -> migrations -> auth / game / admin / payment / platform
curl localhost:8081/readyz    # auth   (game: 8082, admin: 8084, payment: 8086, platform: 8087)
task auth:e2e                 # end-to-end tests of the auth service
task game:e2e                 # end-to-end tests of the game service
task payment:e2e              # end-to-end tests of the payment service
task platform:e2e             # end-to-end tests of the platform service
task provider:check:slotdemo  # conformance checks of our own game as a provider (docs/13)

# game client (needs the stack above)
task client:build            # Cocos CLI build (desktop session)
task client:up               # http://localhost:5173
task client:test && task client:e2e && task client:ui

# platform site (needs the stack above)
task web:up                  # http://localhost:5175
task web:test && task web:ui

# B. infra in containers, services with go run
task backend:work             # local go.work: gopls, and a go-framework checkout next to slot_demo
task docker:infra
task docker:forward           # port-forward data stores to 127.0.0.1
task auth:migrate && task auth:run
task game:migrate && task game:run
task admin:migrate && task admin:run
task payment:migrate && task payment:run
task platform:migrate && task platform:run
```

A MySQL volume created before a service's database existed: `task docker:mysql:init`
re-runs the (idempotent) init script that creates the databases and users.

Run `task --list` for every task.

| Endpoint | URL |
|---|---|
| auth / game / admin / payment / platform HTTP | http://localhost:8081 / 8082 / 8084 / 8086 / 8087 |
| game / admin WebSocket | ws://localhost:8083 / 8085 |
| Platform site (`task web:up`) | http://localhost:5175 |
| Game client (`task client:up`) | http://localhost:5173, opened by Play on the platform site (it needs a launch token) |
| Mailpit (dev mail inbox) | http://127.0.0.1:8025 |
| MySQL / Redis / NATS / SMTP (`task docker:forward` only) | 127.0.0.1: 13306 / 16379 / 14222 / 11025 |

Data stores publish no ports. Use `task docker:mysql` / `task docker:redis` (exec) or
`task docker:forward` (like `kubectl port-forward`, loopback only).

## Layout

```
app/
├── backend/                  one shared Dockerfile; every service is its own Go module
│   ├── go.work.example       local workspace template: task backend:work
│   ├── pkg/                  project conventions: API error codes, token audiences, keygen command
│   ├── auth/                 each service: cmd/{server,migrate}, configs/, internal/{handler,service,dao,model}, e2e/
│   ├── game/                 + internal/slot (math engine)
│   ├── payment/              + mock provider and checkout page
│   ├── platform/             wallet, ledger, round settlement
│   └── admin/                skeleton (phase 5)
├── platform-web/             React site: sign-in, lobby, member center, top-ups (tests: unit, ui/; nginx Dockerfile)
├── game-client/              Cocos Creator 3.8 project (assets/scripts; tests: unit, e2e/, ui/; nginx Dockerfile)
├── infra/mysql/              database and user init script
└── docker-compose.yaml       profiles: infra, app, client, web
docs/                         system design, one file per system (en + zh-TW)
resources/taskfiles/          Task includes (service, backend, docker, client, web)
taskfile.yaml                 entry point: task --list
.secrets/                     generated keys and tokens (task keys:generate, not committed)
```
