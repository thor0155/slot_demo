# 00 System overview

English | [繁體中文](00-overview.zh-TW.md)

## Goals

Build a complete slot game platform demo on top of the engineering skeleton of `k8s_training` (Go with wire DI and lifecycle, the realtime framework, docker-compose, Kustomize):

- **Game client**: a Cocos Creator web game containing the game platform (lobby), the slot game and the member center.
- **Admin web**: React, for managing members, watching play activity and looking up bets and wallets.
- **Backend**: Go microservices, split into three services: `auth`, `game` and `admin`.

## Architecture

```
   ┌───────────────────────────┐            ┌──────────────────────────┐
   │ Cocos game client (web)    │            │ React admin web           │
   │ lobby / slot / member      │            │ members / bets / wallets  │
   │ center                     │            │ / monitoring              │
   └──────┬──────────────┬──────┘            └────┬────────────┬────────┘
     HTTPS│REST      WS  │                   HTTPS│REST     WS │
          ▼              ▼                        ▼            ▼
   ┌──────────────── Gateway (compose: direct; K8s: Envoy Gateway) ──────────────┐
   │ /api/auth/*  → auth    /api/game/*, /ws → game    /api/admin/*, /ws → admin │
   └──────────────────────────────────────────────────────────────────────────────┘
        │                       │                                   │
   ┌────▼──────┐  internal  ┌───▼─────────────────┐   internal   ┌──▼────────────┐
   │ auth      │◄───────────┤ game                │◄─────────────┤ admin         │
   │ register/ │            │ slot engine / wallet│              │ admins /      │
   │ login     │            │ (owner) / rounds /  │              │ members /     │
   │ OTP/JWT   │            │ payments / WS push  │              │ wallet adjust │
   └────┬──────┘            └───┬──────────┬──────┘              └──┬─────────┬──┘
        │                       │ outbox   │ publish                 │subscribe│
        │                       │          └────────► NATS ──────────┘         │
   ┌────▼────┐ ┌──────────┐ ┌────▼────┐                            ┌─────────▼┐
   │ MySQL   │ │ Redis    │ │ MySQL   │                            │ MySQL    │
   │ auth_db │ │ (shared, │ │ game_db │                            │ admin_db │
   └─────────┘ │ key      │ └─────────┘                            └──────────┘
               │ prefixes)│
               └──────────┘
```

## Services and responsibilities

| Service | Responsibilities | Data it owns |
|---|---|---|
| **auth** | Player registration, email verification, login, TOTP, issuing and revoking tokens, profile | `auth_db`: users, refresh_tokens, login_logs |
| **game** | Slot math engine, wallet (sole writer), ledger, round records, payment orders, player WebSocket | `game_db`: wallets, wallet_ledger, rounds, player_game_state, payment_orders, outbox, settings |
| **admin** | Admin accounts, roles and TOTP; member management (via auth); wallet adjustments (via game); live monitoring; audit | `admin_db`: admin_users, admin_refresh_tokens, audit_logs |

### Core principles

1. **Data ownership**: each service reads and writes only its own database. Anything across services goes through an API or an event, never a cross-database query.
2. **The wallet has a single writer**: every balance change (bet, payout, top-up, admin adjustment) happens in one MySQL transaction in the game service and writes a ledger entry.
3. **Server authority**: slot outcomes are generated only on the server with `crypto/rand`. The client only presents them.
4. **Money is always an integer**: `int64` in cents (1/100 of a credit), never floating point.

## Communication

| Type | Used for | Technology |
|---|---|---|
| Client → service | Ordinary requests (login, queries, top-ups) | HTTPS REST/JSON |
| Client ⇄ game | Spins, balance push, kicks | WebSocket (realtime framework, binary frames + msgpack) |
| Admin web ⇄ admin | Live monitoring push | WebSocket (realtime framework) |
| Service → service (sync) | admin looks up members and adjusts wallets; game looks up player status | Internal HTTP (`/internal/v1/*`, `X-Internal-Token`) |
| Service → service (async) | Round settlement and wallet change events | NATS (game publishes through a transactional outbox) |

> Why the client does not use WebTransport: Cocos Creator officially provides only HTTP and WebSocket, native platforms do not support WebTransport, and a slot game is request/response and not latency-sensitive. The realtime framework keeps its WebTransport implementation; it is just configured as `websocket`.

## Ports

| Component | Local `go run` | In container | Published by compose |
|---|---|---|---|
| auth HTTP | 8081 | 8080 | 8081 |
| game HTTP | 8082 | 8080 | 8082 |
| game WebSocket | 8083 | 8081 | 8083 |
| admin HTTP | 8084 | 8080 | 8084 |
| admin WebSocket | 8085 | 8081 | 8085 |
| game-client (Cocos web build, nginx) | 7456 (Cocos preview) | 80 | 5173 |
| admin-web (React) | 5174 (Vite) | 80 | 5174 |
| MySQL / Redis / NATS / SMTP | 13306 / 16379 / 14222 / 11025 (via `task docker:forward`, 127.0.0.1 only) | 3306 / 6379 / 4222 / 1025 | **not published** |
| Mailpit web (dev mail inbox) | — | 8025 | 127.0.0.1:8025 |

> The data stores publish no ports in compose. Reach them with `docker exec` (`task docker:mysql`, `task docker:redis`) or `task docker:forward` (like `kubectl port-forward`). The forwarded host ports are deliberately offset from the defaults to avoid clashing with other local stacks, and can be changed in `.env`.

## Route prefixes

- Each service's **public API carries its own prefix**: `/api/auth/v1/*`, `/api/game/v1/*`, `/api/admin/v1/*`. The gateway forwards by prefix only and **does not rewrite paths**.
- **Internal APIs** live under `/internal/v1/*`. The gateway never forwards this prefix, and the services also check `X-Internal-Token`.
- Health checks: `/healthz`, `/readyz`, `/livez`.

## Directory layout

```
slot_demo/
├── app/
│   ├── backend/
│   │   ├── go.work            # joins the modules below
│   │   ├── frameworks/        # generic library: config/db/obj/realtime, http server, JWT, security
│   │   ├── pkg/               # this project's shared rules: error codes, token audiences, keygen
│   │   ├── auth/              # cmd/{server,migrate}, configs, internal/{handler,service,dao,model}
│   │   ├── game/              # same, plus internal/slot (math engine)
│   │   └── admin/
│   ├── game-client/           # Cocos Creator 3.8 project
│   ├── admin-web/             # React + Vite
│   └── docker-compose.yaml
├── deploy/                    # Kustomize (later phase)
├── docs/                      # these documents
└── resources/taskfiles/       # Task includes
```

## Why no MongoDB

`k8s_training` stores chat messages in MongoDB. In this project, round records and ledger entries must be written in the same transaction as the wallet, so everything lives in MySQL. The `rounds` table (with the result JSON and indexes) is the source for round history, and live statistics use Redis. If bet volume ever grows to need analytical storage, round records can be synced to a system such as ClickHouse through outbox events. The `frameworks` module still supports MongoDB.

## Technology choices

| Layer | Technology |
|---|---|
| Backend | Go 1.26, Gin, google/wire, GORM (MySQL), go-redis v9, nats.go, Viper |
| Game client | Cocos Creator 3.8 (TypeScript), @msgpack/msgpack |
| Admin web | React 19, TypeScript, Vite, Ant Design, TanStack Query, Zustand, ECharts |
| Data | MySQL 8.4, Redis 7, NATS 2 |
| Deployment | Docker Compose → Kubernetes (Kustomize, Envoy Gateway), GitHub Actions |
| Tasks | Task (`taskfile.yaml`) |

## Development phases

1. Backend skeleton + docker-compose (health checks of all three services run)
2. auth service
3. game service (slot engine + RTP simulation → wallet → spin → push → mock payments)
4. Cocos game client
5. admin service + React admin web
6. Kubernetes + GitHub Actions
