# Slot Demo

Demonstrating the gameplay of a slot machine.

A slot game platform demo, built on the engineering skeleton of `k8s_training`:

- **Game client**: Cocos Creator web game (lobby + one cascade slot + member center)
- **Admin web**: React back office (members, wallets, bets, live monitoring)
- **Backend**: Go microservices (below), plus a generic `frameworks` module and a project `pkg` module, joined by `go.work`

### Backend services

| Service | Port | Database | Responsibilities | Status |
|---|---|---|---|---|
| `auth` | 8081 | `auth_db` | Registration with email verification, login, TOTP, JWT issuing and revocation, profile | ✅ |
| `game` | 8082 (HTTP), 8083 (WS) | `game_db` | Slot math engine, spins over WebSocket, round records, free spins. Still owns the wallet until 4.5.2 | ✅ |
| `payment` | 8086 | `payment_db` | Top-up packs and orders, mock payment provider and signed callbacks, crediting paid orders with retries | ✅ |
| `platform` | 8087 | `platform_db` | Player wallet and ledger (PAM): idempotent round settlement, deposits, adjustments, `platform.wallet.changed` events. Takes over the wallet in 4.5.2, lobby and catalog in 4.5.3 | 🚧 4.5.1 |
| `admin` | 8084 (HTTP), 8085 (WS) | `admin_db` | Admin accounts and roles, member management, wallet adjustments, live monitoring | ⏳ skeleton (phase 5) |

Each service owns its database; services talk over internal HTTP (`/internal/v1`, `X-Internal-Token`) and NATS events published through an outbox. Details: [00-overview](docs/00-overview.md), [10-platform](docs/10-platform.md).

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
| 4.5 | platform split: wallet out of game (4.5.1 platform service + wallet, 4.5.2 game and payment move over, 4.5.3 lobby and catalog) | 🚧 |
| 5 | admin service + React admin web | ⏳ |
| 6 | Kubernetes + GitHub Actions | ⏳ |

## Prerequisites

- Go 1.26+, [Task](https://taskfile.dev/) 3.x, Docker with Compose
- Node.js 22 LTS (game client tests, admin web)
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

# game client (needs the stack above)
task client:build            # Cocos CLI build (desktop session)
task client:up               # http://localhost:5173
task client:test && task client:e2e && task client:ui

# B. infra in containers, services with go run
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
| Game client (`task client:up`) | http://localhost:5173 |
| Mailpit (dev mail inbox) | http://127.0.0.1:8025 |
| MySQL / Redis / NATS / SMTP (`task docker:forward` only) | 127.0.0.1: 13306 / 16379 / 14222 / 11025 |

Data stores publish no ports. Use `task docker:mysql` / `task docker:redis` (exec) or
`task docker:forward` (like `kubectl port-forward`, loopback only).

## Layout

```
app/
├── backend/                  one shared Dockerfile; every service is its own Go module
│   ├── go.work               joins the modules below
│   ├── frameworks/           generic library: config, db, mq, obj (lifecycle), httpserver/httpx, authx, realtime, migrator
│   ├── pkg/                  project conventions: API error codes, token audiences, keygen command
│   ├── auth/                 each service: cmd/{server,migrate}, configs/, internal/{handler,service,dao,model}, e2e/
│   ├── game/                 + internal/slot (math engine)
│   ├── payment/              + mock provider and checkout page
│   ├── platform/             wallet, ledger, round settlement
│   └── admin/                skeleton (phase 5)
├── game-client/              Cocos Creator 3.8 project (assets/scripts; tests: unit, e2e/, ui/; nginx Dockerfile)
├── infra/mysql/              database and user init script
└── docker-compose.yaml       profiles: infra, app, client
docs/                         system design, one file per system (en + zh-TW)
resources/taskfiles/          Task includes (service, backend, docker, client)
taskfile.yaml                 entry point: task --list
.secrets/                     generated keys and tokens (task keys:generate, not committed)
```
