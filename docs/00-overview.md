# 00 System overview

English | [繁體中文](00-overview.zh-TW.md)

## Goals

Spinstack is a simulated iGaming platform, built on Go with wire DI and the lifecycle and realtime framework of [go-framework](https://github.com/thor0155/go-framework), docker-compose and Kustomize:

- **Game client**: a Cocos Creator web game, the slot game only; the platform site opens it in an iframe.
- **Admin web**: React, for managing members, watching play activity and looking up bets and wallets.
- **Backend**: Go microservices, split into five services: `auth`, `platform`, `game`, `payment` and `admin`. `platform` was split out of game in phase 4.5 and owns the wallet (see [10-platform.md](10-platform.md)).

## Architecture

```mermaid
flowchart TB
    web["React platform site<br/>sign-in / lobby / member / top-up"]
    client["Cocos game client (web)<br/>slot game"]
    adminweb["React admin web<br/>members / bets / wallets / monitoring"]
    gw["Gateway<br/>compose: direct · K8s: Envoy Gateway"]
    auth["auth<br/>register / login<br/>OTP / JWT"]
    game["game<br/>slot engine / rounds<br/>WS push"]
    admin["admin<br/>admins / members<br/>wallet adjust / monitoring"]
    payment["payment<br/>top-up orders<br/>mock provider / crediting"]
    platform["platform<br/>wallet / ledger"]
    nats[["NATS"]]
    authdb[("MySQL<br/>auth_db")]
    gamedb[("MySQL<br/>game_db")]
    admindb[("MySQL<br/>admin_db")]
    paymentdb[("MySQL<br/>payment_db")]
    platformdb[("MySQL<br/>platform_db")]
    redis[("Redis<br/>shared, a user per key prefix")]

    web -- "HTTPS REST" --> gw
    web -- "iframe, launch URL" --> client
    client -- "HTTPS REST / WS" --> gw
    adminweb -- "HTTPS REST / WS" --> gw
    gw -- "/api/auth/*" --> auth
    gw -- "/api/game/*, /ws" --> game
    gw -- "/api/admin/*, /ws" --> admin
    gw -- "/api/payment/*" --> payment
    gw -- "/api/platform/*" --> platform
    game -- internal --> auth
    admin -- internal --> game
    admin -- "internal adjust" --> platform
    game -- "debit / credit / rollback" --> platform
    payment -- "internal deposit" --> platform
    game -- "outbox → publish" --> nats
    nats -- subscribe --> admin
    platform -- "balance callbacks" --> game
    auth --> authdb
    game --> gamedb
    admin --> admindb
    payment --> paymentdb
    platform --> platformdb
    platform -- "outbox → publish" --> nats
    auth & game & payment & admin & platform --> redis
```

## Services and responsibilities

| Service | Responsibilities | Data it owns |
|---|---|---|
| **auth** | Player registration, email verification, login, TOTP, issuing and revoking tokens, profile | `auth_db`: users, refresh_tokens, login_logs |
| **game** | Slot math engine, round records (bets and wins go through platform), player WebSocket | `game_db`: rounds, player_game_state, outbox, settings |
| **payment** | Top-up packs and orders, the payment provider (mock) and its callbacks, crediting paid orders through platform with retries | `payment_db`: payment_orders |
| **platform** | Player wallet and ledger: debits, credits and rolls back game rounds, credits deposits and adjustments; game catalog, announcements and the lobby | `platform_db`: wallets, wallet_ledger, rounds, round_transactions, games, announcements, outbox |
| **admin** | Admin accounts, roles and TOTP; member management (via auth); wallet adjustments (via platform); live monitoring; audit | `admin_db`: admin_users, admin_refresh_tokens, audit_logs |

### Core principles

1. **Data ownership**: each service reads and writes only its own database. Anything across services goes through an API or an event, never a cross-database query.
2. **The wallet has a single writer**: every balance change (bet, payout, rollback, top-up, admin adjustment) happens in one MySQL transaction in the platform service and writes a ledger entry. Other services call platform with an idempotency key.
3. **Server authority**: slot outcomes are generated only on the server with `crypto/rand`. The client only presents them.
4. **Money is always an integer**: `int64` in cents (1/100 of a credit), never floating point.

## Communication

| Type | Used for | Technology |
|---|---|---|
| Client → service | Ordinary requests (login, queries, top-ups) | HTTPS REST/JSON |
| Client ⇄ game | Spins, balance push, kicks | WebSocket (realtime framework, binary frames + msgpack) |
| Admin web ⇄ admin | Live monitoring push | WebSocket (realtime framework) |
| Service → service (sync) | admin looks up members and adjusts wallets; payment credits paid orders | Internal gRPC (port 9090, the internal token; [07](07-protocol.md#internal-grpc-apis)) |
| Game provider → platform | game, as provider `slotdemo`, redeems launches and debits and credits rounds ([13-provider-integration.md](13-provider-integration.md)) | Provider API (`/api/platform/v1/provider/*`, signed per provider) |
| Service → service (async) | Round settlement and wallet change events | NATS (game and platform publish through a transactional outbox) |

> Why the client does not use WebTransport: Cocos Creator officially provides only HTTP and WebSocket, native platforms do not support WebTransport, and a slot game is request/response and not latency-sensitive. The realtime framework keeps its WebTransport implementation; it is just configured as `websocket`.

## Ports

| Component | Local `go run` | In container | Published by compose |
|---|---|---|---|
| auth HTTP | 8081 | 8080 | 8081 |
| auth gRPC (internal) | 9081 | 9090 | 127.0.0.1:9081 |
| game HTTP | 8082 | 8080 | 8082 |
| game WebSocket | 8083 | 8081 | 8083 |
| game gRPC (internal) | 9082 | 9090 | 127.0.0.1:9082 |
| admin HTTP | 8084 | 8080 | 8084 |
| admin WebSocket | 8085 | 8081 | 8085 |
| payment HTTP | 8086 | 8080 | 8086 |
| payment gRPC (internal) | 9086 | 9090 | 127.0.0.1:9086 |
| platform HTTP | 8087 | 8080 | 8087 |
| platform gRPC (internal) | 9087 | 9090 | 127.0.0.1:9087 |
| game-client (Cocos web build, nginx) | 7456 (Cocos preview) | 8080 | 5173 |
| platform-web (React, nginx) | 5175 (Vite) | 8080 | 5175 |
| admin-web (React) | 5174 (Vite) | 8080 | 5174 |
| MySQL / Redis / NATS / SMTP | 13306 / 16379 / 14222 / 11025 (via `task docker:forward`, 127.0.0.1 only) | 3306 / 6379 / 4222 / 1025 | **not published** |
| Mailpit web (dev mail inbox) | — | 8025 | 127.0.0.1:8025 |

> The data stores publish no ports in compose. Reach them with `docker exec` (`task docker:mysql`, `task docker:redis`) or `task docker:forward` (like `kubectl port-forward`). The forwarded host ports are deliberately offset from the defaults to avoid clashing with other local stacks, and can be changed in `.env`.

## Route prefixes

- Each service's **public API carries its own prefix**: `/api/auth/v1/*`, `/api/game/v1/*`, `/api/payment/v1/*`, `/api/platform/v1/*`, `/api/admin/v1/*`. The gateway forwards by prefix only and **does not rewrite paths**.
- **Internal APIs** are gRPC on port 9090, never HTTP: the gateway has no route to them, and the services check the internal token ([07](07-protocol.md#internal-grpc-apis)).
- Health checks: `/healthz`, `/readyz`, `/livez`; Prometheus metrics at `/metrics`, not routed by the gateway.

## Directory layout

```
slot_demo/
├── app/
│   ├── backend/
│   │   ├── go.work.example    # local workspace template (see 08-infrastructure)
│   │   ├── buf.yaml, buf.gen.yaml  # internal gRPC APIs: buf module, code generation
│   │   ├── proto/             # .proto files (slotdemo.<service>.v1)
│   │   ├── pkg/               # this project's shared rules: error codes, token audiences, e2e test kit, keygen; pb/ generated from proto/
│   │   ├── auth/              # cmd/{server,migrate}, configs, internal/{handler,service,dao,model}
│   │   ├── game/              # same, plus internal/slot (math engine)
│   │   ├── payment/           # top-up orders, mock provider
│   │   ├── platform/          # wallet and ledger (PAM)
│   │   └── admin/
│   ├── game-client/           # Cocos Creator 3.8 project
│   ├── platform-web/          # React + Vite: sign-in, lobby, member center
│   ├── admin-web/             # React + Vite
│   ├── compose/               # infra, backend, web: the local stack's parts
│   └── docker-compose.yaml    # includes them
├── deploy/                    # Kubernetes (Kustomize), namespace slot-demo
├── docs/                      # these documents
└── resources/taskfiles/       # Task includes
```

## Data stores

Each service owns its data and reaches no one else's. MySQL is one server with a database and an account per service (`auth_db`, `game_db` and so on). Redis is one shared instance too, with an ACL user per service that reaches only the keys under its own prefix (`auth:`, `game:` and so on) and none of the commands that list or wipe every key ([08-infrastructure.md](08-infrastructure.md#redis-users)). So a compromised service cannot read or change another's sessions or rate limits.

- **What is shared** is the instance, not the data: a Redis outage stops every service, one service's load or memory slows the others, and they cannot have their own eviction policy or scale apart. For a demo on one machine that trade is worth it.
- **One exception**: game, payment and platform read `auth:tv:*`, auth's token versions, so a blocked player's access token stops working at once ([01-auth-service.md](01-auth-service.md)). It is read-only, and keeps a check that runs on every request free of a call to auth; done strictly, auth would publish the versions as events or serve them over its API.
- **In production** each service, or at least the critical ones such as auth and game, would get its own Redis (often a managed one), and the `auth:tv` read would become an event or an API call.

## Technology choices

| Layer | Technology |
|---|---|
| Backend | Go 1.27, Gin, google/wire, GORM (MySQL), go-redis v9, nats.go, Viper; gRPC (grpc-go, buf, protovalidate) between services |
| Game client | Cocos Creator 3.8 (TypeScript), @msgpack/msgpack |
| Admin web | React 19, TypeScript, Vite, Ant Design, TanStack Query, Zustand, ECharts |
| Platform web | React 19, TypeScript, Vite, Ant Design, React Router, TanStack Query |
| Data | MySQL 8.4, Redis 7, NATS 2 |
| Deployment | Docker Compose → Kubernetes (Kustomize, Envoy Gateway), GitHub Actions |
| Tasks | Task (`taskfile.yaml`) |

## Development phases

1. Backend skeleton + docker-compose (health checks of all services run)
2. auth service
3. game service (slot engine + RTP simulation → wallet → spin → push → mock payments)
   - **3.5** payment service: split out of game (orders, mock provider, callbacks, expiry); credits paid orders through game's internal deposit API, retrying until it succeeds
4. Cocos game client
   - **4.1** project, networking (REST, WebSocket protocol), sign-in screens, lobby, nginx image
   - **4.2** slot screen
   - **4.3** member center and top-ups

   4.5. platform split (see [10-platform.md](10-platform.md)): the wallet moves out of game, which keeps game logic only
   - **4.5.1** platform service: wallet, ledger, round settlement, deposits and adjustments, NATS events
   - **4.5.2** separate debit and credit calls and bet rollback; game settles rounds through platform, payment credits through platform, game's wallet is removed
   - **4.5.3** lobby, game catalog and announcements move to platform

   4.6. platform web in React and game launch (see [11-platform-web.md](11-platform-web.md)): the platform site owns sign-in, lobby, member center and top-ups; the Cocos client becomes the game only
   - **4.6.1** platform-web: sign-in, lobby, member center, top-ups ✅
   - **4.6.2** game launch: one-time launch token from platform, game issues its own session ✅
   - **4.6.3** game-client keeps the game only, opened in an iframe from the platform site ✅
   - **4.6.4** provider integration: any game, third-party or our own, joins through one flow (see [13-provider-integration.md](13-provider-integration.md))
     - **4.6.4a** providers and the signed provider API, scope checks, game as provider `slotdemo`, sessions bound to their game ✅
     - **4.6.4b** balance callbacks to providers, replacing game's NATS subscription ✅
     - **4.6.4c** onboarding command, conformance checker ✅
5. admin service + React admin web, with the accounting reports (see [12-accounting.md](12-accounting.md))
   - **5.1** admin base: admin accounts, TOTP, roles, audit log, admin web shell ✅
   - **5.2** operations
     - **5.2a** members and money: members, ban/unban, wallets and adjustments, ledger, bets and top-up order queries ✅
     - **5.2b** catalog and announcements, online players and kick ✅
     - **5.2c** live dashboard: platform's round.closed events counted in Redis, pushed over admin's WebSocket ✅
   - **5.3** platform gaming reports: daily bets, wins, GGR, bonuses and NGR, internal report API, bonuses apart from corrections ✅
   - **5.4** payment cash reports and reconciliation, against the mock provider's statement and against platform's deposits ✅
   - **5.5** admin finance pages: revenue, top players, payments, reconciliation, and a finance role ✅
6. Kubernetes + GitHub Actions
   - **6.1** CI: lint, vulnerabilities, unit tests with testcontainers, front ends, end-to-end suites ✅
   - **6.2** releases: tagged images on Docker Hub ✅
   - **6.3** Kubernetes bootstrap, data stores and migrations ✅
   - **6.4** Kubernetes services, sites and the Envoy Gateway ✅
7. Internal service APIs over gRPC (see [07-protocol.md](07-protocol.md#internal-grpc-apis)); needs go-framework v0.3.0 (`grpcserver`, `grpcx`)
   - **7.1** tooling: buf module `proto/`, generated `pkg/pb`, `task backend:proto`, CI checks (format, lint, generated code, breaking changes) ✅
   - **7.2** auth: user queries and status, called by admin ✅
   - **7.3** game: rounds, statistics, online players and kicks, settings, called by admin ✅
   - **7.4** payment: orders, payment reports and reconciliation, called by admin ✅
   - **7.5a** platform: wallets, ledger, catalog, providers, announcements, reports, test players over gRPC, called by admin and payment ✅
   - **7.5b** the provider CLI moves into platform (`platformctl`, over gRPC) and onboarding becomes `platformctl apply`; the end-to-end suites move to gRPC and platform's internal HTTP routes are removed ✅
   - **7.6** cleanup: admin's leftover HTTP client of the internal APIs removed (it now reads only platform's public icons), documents updated ✅
8. TOTP recovery codes for players: a player who loses the authenticator signs in and turns TOTP off without support
   - **8.1** auth: turning TOTP on also issues 10 single-use recovery codes, shown once and stored as hashes; `/login/mfa` and `/me/totp/disable` take a recovery code in place of a TOTP code (the same attempt limits); the player can issue a new set (with a TOTP code), which voids the old one; the profile tells how many are left; using one is written to `login_logs` and emails the player ✅
   - **8.2** platform-web: the codes after turning TOTP on (copy, download), "use a recovery code" on the sign-in TOTP step, a new set and the count on the security page; UI tests ✅
9. Admin hardening, as back offices usually are
   - **9.1** step-up: a sensitive action (a wallet adjustment, a member's ban or unban, a new admin, an admin's new role or status, a TOTP reset) needs a fresh TOTP code, good for 5 minutes, even within a session; the admin web asks for it when the API says so ✅
   - **9.2** two-person approval: an adjustment above a threshold becomes a request another admin with the permission approves or rejects (never the one who asked); only the approval moves money; requests expire; both steps are audited ✅
   - **9.3** network: the admin site reachable only from allowed addresses (an allowlist on its Gateway route on Kubernetes, configurable per overlay), so a stolen password and code are not enough from anywhere else ✅
   - **9.4** player TOTP reset by admin: for a player with no recovery code left, an admin with the permission turns the player's TOTP off after checking who they are (step-up, a reason, audited, the player mailed) ✅
   - **9.5** player TOTP reset by email: a player with no recovery code asks to turn TOTP off from the sign-in page; it happens only after a 72-hour wait, mails tell the player, and any signed-in session can cancel it ✅

   Order of work: 9.1, 9.4, 9.5, 9.2, 9.3.
10. Observability with Grafana: knowing when a service or an internal API goes wrong, on Kubernetes first (compose can run the same stack later)
   - **10.1** metrics: go-framework's `grpcserver`, `grpcx` and HTTP server count calls, errors and latency per method (Prometheus format, `/metrics` on each service); kube-prometheus-stack (Prometheus, Grafana, Alertmanager) in the cluster; Grafana dashboards of the services and their internal RPCs ✅
   - **10.2** alerts: Alertmanager rules on error rate and latency, first for the money paths (debits, credits, deposits, adjustments) and the onboarding and migration Jobs, mailed to Mailpit ✅
   - **10.3** central logs: Alloy collects every pod's logs into Loki, searched from Grafana next to the metrics; a logs dashboard ✅
   - **10.4** traces: OpenTelemetry carries a trace id through HTTP, gRPC and NATS; Tempo stores the traces, opened from Grafana ✅
11. Game rules for players: a player learns how the game plays before and while playing, as slot providers usually do
   - **11.1** game rules in the game client: the paytable becomes a paged rules screen (the paytable at the current bet; how a win is formed; cascades and multiplier orbs; free spins, how they trigger and retrigger; the buttons; RTP, maximum win, "a malfunction voids all pays and plays", the game version), its numbers from `GET /games/:code` so they match the server's math ✅
   - **11.2** game client intro and hints: two or three feature cards when the game first opens, with "don't show again" (kept in local storage); short banners when a feature first happens (free spins triggered, a multiplier landing) ✅
   - **11.3** game info on the platform site: an info dialog from the lobby with a short description, RTP, volatility and maximum win ✅
   - **11.4** demo mode: play for fun with virtual credits, from the lobby without signing in; a demo session and wallet that never touch real balances, the ledger or reports ✅
12. Security hardening: each part of the cluster reaches, and is reached by, only what it needs, and a part broken into can do little more
   - **12.1** network policies and NATS users: `k8s:apply` first checks that the cluster enforces NetworkPolicies (on Docker Desktop, WSL 2's kernel 6.6 or later, and kindnet restarted when its controller hangs); every workload in `slot-demo` denied by default both ways and allowed only what it serves and calls, egress included; NATS lets in only game, platform and admin (passwords) and NACK (NKEY), each allowed only its own subjects ([08-infrastructure.md](08-infrastructure.md#network-policies)) ✅
   - **12.2** NATS reply inboxes per user: go-framework's NATS client takes an inbox prefix, so each user subscribes to its own replies only (`_INBOX_<user>.>`), not the others' (go-framework v0.7.0) ✅
   - **12.3** Redis: an ACL user per service with its own key prefix (`game:`, `admin:` and so on; game, payment and platform also read `auth:tv:` only), in compose as on Kubernetes, so one service cannot read or change another's sessions and limits ✅
   - **12.4** Pod Security Admission: the `slot-demo` namespace enforces the `restricted` profile (non-root, no privilege escalation, dropped capabilities, a seccomp profile), so the cluster refuses a pod that does not, not only the manifests' own settings; the sites on nginx's unprivileged image, the data stores and NATS as users of their own ✅
   - **12.5** the Gateway and the sites: a rate limit per client address on each site (Envoy Gateway's `BackendTrafficPolicy`, counted by each Envoy replica: a ceiling in front of the services' exact limits, which need no shared count) and HSTS on every response; each site's nginx sets a Content Security Policy, in compose too, with frame rules that keep the game's iframe working, and the browser tests fail on anything it refuses ([08-infrastructure.md](08-infrastructure.md#the-gateways-limits-and-headers)) ✅
   - **12.6** secrets: the Secrets come from Infisical, a secrets manager, through External Secrets Operator, instead of files generated and applied from a developer machine; the development passwords of the overlays are gone, replaced by random ones (`task k8s:secrets:upload`, and `k8s:secrets:renew` for new MySQL and Redis passwords on a running cluster) ([08-infrastructure.md](08-infrastructure.md#secrets)) ✅
   - **12.7** mutual TLS between the pods: Istio's ambient mesh (no sidecars; Pod Security restricted kept) encrypts every connection inside `slot-demo` and refuses one that does not come through it; each workload has its own ServiceAccount, and AuthorizationPolicies allow each caller by that identity and port ([08-infrastructure.md](08-infrastructure.md#mutual-tls-between-the-pods)) ✅
