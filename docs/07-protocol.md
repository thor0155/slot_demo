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
- Every response carries an `X-Request-Id` header for matching server logs.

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
| `MfaRequired` | 401 | Second step required |
| `InvalidOTP` | 400 | Wrong code |
| `Forbidden` | 403 | Insufficient permission |
| `AccountLocked` | 423 | Reserved. Login does **not** return it: a locked account answers `InvalidCredentials` (401) like an unknown email, so lockouts cannot reveal registered emails |
| `AccountBanned` | 403 | Account banned |
| `InsufficientBalance` | 409 | Not enough balance |
| `RoundClosed` | 409 | Internal (platform): a debit, credit or rollback on a closed round |
| `TransactionRolledBack` | 409 | Internal (platform): a debit that was already rolled back |
| `SpinCancelled` | 409 | A retried spin whose round was cancelled and its bet refunded (the wallet did not answer in time) |
| `WalletUnavailable` | 503 | game could not reach platform's wallet; the spin is cancelled (or finished) in the background, try again |
| `TooManyRequests` | 429 | Rate limited, or too many wrong TOTP codes (wait up to 15 minutes) |
| `Maintenance` | 503 | Under maintenance |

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
| 2 | S→C | `Welcome` | user_id, balance, games_state[] (game_code, free_spins_left, free_spin_bet, free_spin_total_win, free_spin_multiplier), server_time (unix ms) |
| 3 | C→S | `Ping` | (empty) |
| 4 | S→C | `Pong` | (empty) |
| 10 | C→S | `SpinRequest` | req_id (8–40 chars of `[A-Za-z0-9_-]`, reuse it to retry), game_code, bet (cents; ignored during free spins) |
| 11 | S→C | `SpinResult` | req_id, round_id, bet, is_free_spin, grid (30 cells, see the cell encoding in 02-game-service.md), cascades[] (each step: wins[] (symbol, count, amount, positions), removed[], drops[] (new cells per reel, top to bottom), grid_after), multipliers[] (pos, value: orbs on the final grid), multiplier_total (applied; 0 = none), base_win, scatter_win, total_win, scatters, max_win, free_spin (triggered, added, left, total_win, accumulated_multiplier; set when the spin was free or triggered the feature), balance, balance_pending (only when true: a free spin whose win is not paid yet; balance is then 0 and follows as `BalanceUpdate{payout}`) |
| 20 | S→C | `BalanceUpdate` | balance, reason (deposit / bonus / admin_adjust / bet_rollback / payout: a spin's win paid late), ref_id |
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
