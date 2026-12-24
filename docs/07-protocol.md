# 07 API conventions and the realtime protocol

English | [繁體中文](07-protocol.zh-TW.md)

## REST API conventions

### Response format

Success:

```json
{ "data": { ... } }
```

Lists:

```json
{ "data": [ ... ], "page": { "page": 1, "size": 20, "total": 135 } }
```

Failure (HTTP status 4xx/5xx):

```json
{ "error": { "code": "InvalidOTP", "message": "invalid otp", "request_id": "..." } }
```

- `code` is a stable error code (generic codes in go-framework's `errorx`, slot platform codes in `pkg/apierr`). Clients branch on `code`, never on `message`.
- `message` is English, for developers and logs. What a person reads is the client's own text for the `code`, in the language they chose (platform-web, admin-web and the game client switch between English and Traditional Chinese; see [Texts and translations](#texts-and-translations)), so no API answer depends on the reader's language (only auth's mails do, see below). A code a client does not know shows a generic text naming it.
- Every response carries an `X-Request-Id` header for matching server logs.

### Texts and translations

The texts a person reads are in English and 繁體中文: the clients' own, and the mails auth sends:

| Where | Texts | Library |
|---|---|---|
| platform-web, admin-web | `src/locales/en.json`, `src/locales/zh-TW.json` | i18next and react-i18next. The browser language detector picks the first language; the choice is kept in `localStorage` |
| game client | `locales/en.json`, `locales/zh-TW.json`, compiled to `assets/scripts/core/messages.ts` by `npm run messages` (the Cocos build cannot import JSON into a script) | its own `t()` |
| auth's mails | `internal/service/mails/locales/en.json`, `zh-TW.json`, in the language of the player's account (`users.lang`, see [01-auth-service.md](01-auth-service.md#email)) | go-i18n |

- One flat key per text (`nav.members`), English the source. Placeholders are written `{{name}}`. In the web apps a text that changes with a number has a key per plural form of its language, as i18next expects: `security.codesLeft_one` and `_other` in English, only `_other` in Chinese. A page asks for it by its base key with `count`: `t('security.codesLeft', { count })`. The game client has no plural texts.
- An error's text is under `err.<code>`; `err.unknown` names a code the client has no text for.
- Unit tests check that both languages have the same texts and placeholders, that a plural text has exactly the forms its language's plural rules use (`Intl.PluralRules`), and that the game client's `messages.ts` is its locale files.

**The codes each client must translate.** `pkg/apierr/catalog.go` lists every code a service answers with (errorx's generic codes included) and the clients that show it. `go generate ./apierr` writes it to `pkg/apierr/codes.json`. Each client's unit test reads that file and fails when a code meant for it has no text in a language; CI runs a client's tests when the file changes. A Go test fails when a `Code*` constant is missing from the catalog or `codes.json` is stale. So a new code takes:

1. the constant and its HTTP status in `apierr.go`;
2. the clients that show it, in `catalog.go`, then `go generate ./apierr`;
3. its text in both locale files of each of those clients (and a row in the tables below).

### Conventions

| Item | Rule |
|---|---|
| Authentication | `Authorization: Bearer <access token>` |
| Money | Integers in cents (1 credit = 100) |
| Time | RFC 3339 (UTC) |
| IDs | Strings (avoids JavaScript number precision issues) |
| Paging | `?page=1&size=20`, size at most 100 |
| Idempotency | Requests that move money carry an `Idempotency-Key` header or field |

### Common error codes

| code | HTTP | Meaning |
|---|---|---|
| `InvalidRequest` | 400 | Bad parameters |
| `Unauthorized` | 401 | Not logged in or invalid token |
| `TokenExpired` | 401 | Access token expired (client should refresh) |
| `InvalidToken` | 401 | A token that is malformed, revoked or of the wrong kind |
| `InvalidCredentials` | 401 | Wrong email or password, or a locked account (see `AccountLocked`) |
| `MfaRequired` | 401 | Second step required |
| `StepUpRequired` | 403 | A sensitive admin action needs a fresh TOTP code ([step-up](04-admin-service.md#step-up)) |
| `InvalidOTP` | 400 | Wrong code |
| `InvalidPassword` | 400 | The current password is wrong (changing it, a step that asks for it) |
| `WeakPassword` | 400 | A new password that is not 8–128 characters with letters and digits |
| `EmailNotVerified` | 403 | The email is not verified yet |
| `Forbidden` | 403 | Insufficient permission |
| `NotFound` | 404 | No such resource |
| `Conflict` | 409 | The state does not allow it, or the same request is already in progress |
| `AccountLocked` | 423 | Reserved. Login does **not** return it: a locked account answers `InvalidCredentials` (401) like an unknown email, so lockouts cannot reveal registered emails |
| `AccountBanned` | 403 | Account banned |
| `InsufficientBalance` | 409 | Not enough balance |
| `RoundClosed` | 409 | Internal (platform): a debit, credit or rollback on a closed round |
| `TransactionRolledBack` | 409 | Internal (platform): a debit that was already rolled back |
| `SpinCancelled` | 409 | A retried spin whose round was cancelled and its bet refunded (the wallet did not answer in time) |
| `WalletUnavailable` | 503 | game could not reach platform's wallet; the spin is cancelled (or finished) in the background, try again |
| `TooManyRequests` | 429 | Rate limited, or too many wrong TOTP codes (wait up to 15 minutes) |
| `Maintenance` | 503 | Under maintenance |
| `DepositLimitExceeded` | 409 | A top-up over the player's deposit limit ([03](03-payment.md)) |
| `ProviderUnavailable` | 503 | The payment provider did not answer; try again |
| `Failure` | 500 | Any other error: the server's fault, logged with the request id |

### Admin refusals

The admin API refuses some actions for a reason the admin can act on. Each such reason has its own code, with the status of the generic code it refines (`Conflict` or `Forbidden`), so admin-web shows the reason in the admin's language. An admin refusal not listed here keeps the generic code.

| code | HTTP | Meaning |
|---|---|---|
| `EmailTaken` | 409 | The email already has a player account (registration), or another admin uses it |
| `LastSuperAdmin` | 409 | The last active super admin cannot be demoted or disabled |
| `SelfChange` | 403 | An admin changing their own role or status, or resetting their own TOTP |
| `GameExists` | 409 | A new game with the code of an existing one |
| `MemberNotVerified` | 409 | An adjustment for a member whose email is not verified |
| `BonusOnly` | 403 | A correction by a role that may only give bonuses |
| `AdjustLimitExceeded` | 403 | An adjustment over the admin's limit (`ADMIN_ADJUST_LIMIT`) |
| `OwnRequest` | 403 | An admin approving the adjustment request they made |
| `ApprovalInProgress` | 409 | A request another admin is approving now; try again in a minute |
| `RequestClosed` | 409 | A request already approved, rejected or expired |

## Internal gRPC APIs

The internal service-to-service APIs are gRPC only. Phase 7 moved them from HTTP (`/internal/v1/*`, `X-Internal-Token`) one service at a time (see the [roadmap](00-overview.md#development-phases)); no service serves an internal HTTP route any more.

**What moves and what stays.** gRPC serves calls between our own services: admin to auth, game, payment and platform, and payment to platform. These stay as they are:

- the public APIs and WebSockets of the sites and the game client (REST/JSON, WebSocket);
- game ⇄ platform: the provider API and its balance callbacks ([13-provider-integration.md](13-provider-integration.md)). It models how an outside game provider integrates over HTTPS with signed requests, which an outside provider could not do over our internal gRPC;
- events (NATS JetStream, through the outbox).

**Layout and tools.**

- `app/backend/proto/` is one [buf](https://buf.build) module. A service's API lives in package `slotdemo.<service>.v1` (directory `proto/slotdemo/<service>/v1/`); messages several services use live in `slotdemo.common.v1` (for example `PageRequest` and `PageInfo`).
- `task backend:proto` formats and lints the files and generates the Go code into `app/backend/pkg/pb/` (Go package `<service>v1`). The generated code is committed, so a build needs no buf, and `pkg/pb` holds generated code only: generation empties it first.
- buf and the plugins (`protoc-gen-go`, `protoc-gen-go-grpc`) run with `go run` at pinned versions, as wire and golangci-lint do.
- CI's `proto` job checks the format, the lint rules (buf's `STANDARD`), that `pkg/pb` is what `proto/` generates, and breaking changes against the base branch (buf's `FILE` rules). `task backend:proto:breaking` runs the last check locally, against `main`.
- A field's rules (ranges, lengths, required) are written in the `.proto` file with [protovalidate](https://github.com/bufbuild/protovalidate). The server checks them before the handler runs and answers `InvalidArgument`.
- [protobuf-go-guide.md](protobuf-go-guide.md) explains the Protobuf tools (protoc, its Go plugins, buf) and this project's buf configuration.

**Conventions.**

- **Unary calls only.** Every internal call is a command or a query with one answer, as the HTTP API was. Pushing live data stays with NATS events. Lists are pages (`PageRequest` in, `PageInfo` out), not streams. A long job that outgrows one call would return an id to poll rather than hold a stream open. Streaming stays for bulk transfers, such as exporting many rounds.
- **Errors.** A handler returns errors as an HTTP handler does. go-framework's `grpcx` carries the errorx code in the status (gRPC code plus an `ErrorInfo` detail), so the caller reads the same codes as today (`errorx.GetCode`). The generic codes map to gRPC codes: `InvalidRequest` → `InvalidArgument`, `NotFound` → `NotFound`, `Conflict` → `FailedPrecondition`, `Forbidden` → `PermissionDenied`, `Unauthorized` → `Unauthenticated`, `TooManyRequests` → `ResourceExhausted`. A service registers its own codes with `grpcx.RegisterCode`. An error without a registered code is logged, and the caller gets `Internal` and "internal error".
- **Refused or unknown.** On the client, an error is either a refusal (`*grpcx.Refused`: the server did not apply the call) or an unknown outcome (unavailable, timeout, internal error). The caller retries an unknown outcome only when the call is idempotent (queries, calls with an idempotency key) and otherwise reports or compensates, as with the HTTP client.
- **Authentication.** The shared internal token goes in the `authorization: Bearer <token>` metadata and is checked in constant time. The proto contract fixes the shape of a call, not who may make it; the token does that. The health service needs no token.
- **Deadlines.** Every call has one: the caller's context, or the client connection's default timeout.

**Ports and networking.**

- A service that serves gRPC listens on **9090** in its container. Locally (`go run`) the port follows its HTTP port: auth 9081, game 9082, payment 9086, platform 9087. admin only calls; it serves no gRPC.
- The gRPC port is internal only. The Envoy Gateway has no route to it, so on Kubernetes the internal APIs cannot be reached from outside at the network level. Compose publishes it on 127.0.0.1 only (auth: 127.0.0.1:9081, game: 127.0.0.1:9082, payment: 127.0.0.1:9086, platform: 127.0.0.1:9087), for the end-to-end suites and grpcurl (reflection is on there), never on the network.
- Each port is added together with the service's own gRPC server (7.2 to 7.5), so no port is declared before something listens on it.
- **Load balancing.** A Kubernetes ClusterIP Service balances connections, not calls, and a gRPC connection lasts. The server therefore closes each connection after 30 minutes (go-framework `grpcserver`'s `maxConnectionAge`), and the client connects again, possibly to another pod. With one replica per service this changes nothing today. With more replicas, a headless Service and a `dns:///` target let the client spread its calls over every pod (round robin); a service mesh does this for every service.

## WebSocket realtime protocol

Uses the realtime framework and binary frame format of `k8s_training` (header + opcode + msgpack payload), with the transport set to WebSocket.

### Connection flow

```mermaid
sequenceDiagram
    participant C as Client
    participant G as game
    C->>G: WS connect /ws
    C->>G: Hello {token, client_version}
    G->>G: verify the token (signature, aud, tv)
    alt bad Hello
        G-->>C: Error, then close ("handshake rejected")
    else valid
        G->>G: player already connected → kick the old connection
        G-->>C: Welcome {user, balance, state}
        Note right of G: state: free spins left etc.
        loop every 15 seconds
            C->>G: Ping
            G-->>C: Pong
        end
        C->>G: SpinRequest {req_id, game, bet}
        G-->>C: SpinResult {...}
        G--)C: BalanceUpdate {balance, reason} (pushed on top-ups, admin adjustments, refunded bets and wins paid late)
        G--)C: Kicked {reason} (duplicate login, banned, maintenance, admin)
    end
```

### Game messages (game `/ws`)

Each WebSocket binary message is one frame: a 9-byte header (magic `0x5754`, version 1, type, flags, payload length u32 big-endian) followed by a msgpack payload. Type numbers are fixed; the client must match `internal/protocol/protocol.go`.

| Type | Direction | Name | Payload |
|---|---|---|---|
| 1 | C→S | `Hello` | token, client_version |
| 2 | S→C | `Welcome` | user_id (empty in demo), demo (only when true: [demo play](02-game-service.md#demo-play), virtual credits), balance, games_state[] (game_code, free_spins_left, free_spin_bet, free_spin_total_win, free_spin_multiplier), server_time (unix ms) |
| 3 | C→S | `Ping` | (empty) |
| 4 | S→C | `Pong` | (empty) |
| 10 | C→S | `SpinRequest` | req_id (8–40 chars of `[A-Za-z0-9_-]`, reuse it to retry), game_code, bet (cents; ignored during free spins) |
| 11 | S→C | `SpinResult` | req_id, round_id, bet, is_free_spin, grid (30 cells, see the cell encoding in 02-game-service.md), cascades[] (each step: wins[] (symbol, count, amount, positions), removed[], drops[] (new cells per reel, top to bottom), grid_after), multipliers[] (pos, value: orbs on the final grid), multiplier_total (applied; 0 = none), base_win, scatter_win, total_win, scatters, max_win, free_spin (triggered, added, left, total_win, accumulated_multiplier; set when the spin was free or triggered the feature), balance, balance_pending (only when true: a free spin whose win is not paid yet; balance is then 0 and follows as `BalanceUpdate{payout}`) |
| 12 | C→S | `DemoRefill` | (empty): a demo session out of credits puts its virtual balance back; answered by `BalanceUpdate{demo_refill}`, or `Error` (`Conflict` with credits left, `Forbidden` outside demo) |
| 20 | S→C | `BalanceUpdate` | balance, reason (deposit / bonus / admin_adjust / bet_rollback / payout: a spin's win paid late / demo_refill), ref_id |
| 30 | S→C | `Kicked` | reason (duplicate_login / banned / maintenance / admin) |
| 99 | S→C | `Error` | code, message, req_id |

- **Handshake**: the first message must be `Hello` with a valid game session token (from a platform launch, see [11-platform-web.md](11-platform-web.md#game-launch)); auth's player tokens are refused. Otherwise the server sends `Error` (`InvalidRequest`, `InvalidToken`, `TokenExpired`, …) and closes the connection with the close notice "handshake rejected". The handshake times out after 10 seconds.
- **Spin errors** (`InvalidRequest`, `InsufficientBalance`, `Maintenance`, `WalletUnavailable`, `SpinCancelled`, `Conflict` for a spin already in progress) come back as `Error` with the `req_id`; the connection stays open.
- **Revoked token**: if the player was banned or changed their password since the handshake, a spin gets `Error{InvalidToken}` and the connection closes. The client should refresh its token and reconnect.
- **Kicked**: after `Kicked` the server closes the connection (close code `CloseNormal`). The client must not reconnect on its own; show the reason instead, or two tabs would keep kicking each other.
- **Delivery**: `BalanceUpdate` and `Kicked` are at most once. On reconnect, re-read the balance (`Welcome` or platform `GET /api/platform/v1/wallet`) and the order status over HTTP.

### Admin web opcodes (admin `/ws`)

The live dashboard ([04-admin-service.md](04-admin-service.md#live-monitoring)). Frames are the same as the game's. Amounts are cents and times are unix milliseconds.

| Type | Direction | Name | Payload |
|---|---|---|---|
| 1 | C→S | `Hello` | token (the admin's access token) |
| 2 | S→C | `Welcome` | admin_id, server_time |
| 3 | C→S | `Ping` | (empty) |
| 4 | S→C | `Pong` | (empty) |
| 40 | S→C | `DashboardTick` | at, online (−1: unknown), today (date, bet, win, ggr, rtp, rounds, players), minutes[] (at, bet, win, rounds; the last 60, the current one last); every second |
| 41 | S→C | `RoundFeed` | game_code, round_id, user_id, nickname, bet, win, multiple (win ÷ bet, 0 without a bet), big, closed_at |
| 42 | S→C | `BigWin` | as `RoundFeed` |
| 99 | S→C | `Error` | code, message |

- **Handshake**: the first message must be `Hello` with a valid admin access token whose role has `members.view`. Otherwise the server sends `Error` (`InvalidToken`, `TokenExpired`, `Forbidden`, …) and closes the connection.
- **Later checks**: every 15 seconds the server checks the admin again. A dashboard whose sessions ended, or whose admin was disabled, gets `Error{InvalidToken}` and is closed. Refresh the token, then connect again.
- **Delivery**: at most once. A dashboard that opens or reconnects reads `GET /api/admin/v1/dashboard/summary` and `/dashboard/feed`.

The game's types are defined in game's `internal/protocol/` and the client's `net/protocol/`; the dashboard's in admin's `internal/protocol/` and admin-web's `src/live/protocol.ts`. Both sides must match.
