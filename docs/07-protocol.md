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

- `code` is a stable error code (defined in `pkg/frameworks/errorx`). Clients branch on `code`, never on `message`.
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
| `TooManyRequests` | 429 | Rate limited, or too many wrong TOTP codes (wait up to 15 minutes) |
| `Maintenance` | 503 | Under maintenance |

## WebSocket realtime protocol

Uses the realtime framework and binary frame format of `k8s_training` (header + opcode + msgpack payload), with the transport set to WebSocket.

### Connection flow

```
Client                                  game
  │── WS connect /ws ──────────────────►│
  │── Hello {token, client_version} ───►│ verify token (signature, aud, tv)
  │                                     │ player already connected → kick the old connection
  │◄── Welcome {user, balance, state} ──│ state: free spins left etc.
  │── Ping ─────────────────────────────►│ (every 15 seconds)
  │◄── Pong ────────────────────────────│
  │── SpinRequest {req_id, game, bet} ──►│
  │◄── SpinResult {...} ────────────────│
  │◄── BalanceUpdate {balance, reason} ─│ (pushed on top-ups and admin adjustments)
  │◄── Kicked {reason} ─────────────────│ (duplicate login, banned, maintenance)
```

### Game opcodes (game `/ws`)

| Direction | Type | Payload |
|---|---|---|
| C→S | `Hello` | token, client_version |
| S→C | `Welcome` | user_id, nickname, balance, games_state |
| C→S | `SpinRequest` | req_id, game_code, bet |
| S→C | `SpinResult` | req_id, round_id, grid (initial 6×5 grid), cascades[] (each step: wins[] (symbol, count, amount, positions), removed[], drops[] (refill symbols per reel), grid_after), multipliers[] (position, value), multiplier_total, base_win, scatter_win, total_win, balance, free_spin (triggered, added, left, total_win, accumulated_multiplier) |
| S→C | `BalanceUpdate` | balance, reason (deposit / admin_adjust), ref_id |
| S→C | `Kicked` | reason (duplicate_login / banned / maintenance) |
| S→C | `Error` | code, message, req_id |

### Admin web opcodes (admin `/ws`)

| Direction | Type | Payload |
|---|---|---|
| C→S | `Hello` | admin token |
| S→C | `DashboardTick` | online, today (bet, win, ggr, rtp, rounds, players), pushed every second |
| S→C | `RoundFeed` | user_id, nickname, game_code, bet, win, created_at |
| S→C | `BigWin` | as above, plus multiplier |

The actual opcode numbers and payload types are defined in the backend `protocol/` and the client `net/protocol/`; both sides must match.
