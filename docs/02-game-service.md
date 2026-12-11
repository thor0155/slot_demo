# 02 Game service (game)

English | [繁體中文](02-game-service.zh-TW.md)

The core of the platform: the slot math engine, the wallet (sole writer), round records, and the players' WebSocket connections. Top-up orders belong to the [payment service](03-payment.md), which credits paid orders through game's internal deposit API.

## Modules

```
game/internal/
├── slot/        pure-function math engine (no I/O): grid generation, win evaluation, free spins, RTP simulation
├── service/
│   ├── wallets/   wallet: get/create, ledger (the only entry point for any balance change)
│   ├── spins/     spin flow: validate → transaction (debit bet, credit win, round record, outbox) → push
│   └── outbox/    background worker: outbox → NATS
├── handler/     HTTP (lobby, history), WebSocket (spin), internal (for admin)
└── dao/
```

## Slot game spec: Cosmic Cascade (game code `cosmic-cascade`)

The platform offers **one** slot game, using the most popular mechanic combination on the market today: **6×5 pay anywhere + tumble/cascade + multiplier symbols + free spins with an accumulating multiplier**. The theme, symbols and paytable are original.

| Item | Spec |
|---|---|
| Grid | 6 reels × 5 rows (30 cells) |
| Winning | 8 or more identical symbols **anywhere** on the grid win; no paylines, position does not matter |
| Regular symbols | Low (4 crystals): `CRYSTAL_BLUE` `CRYSTAL_GREEN` `CRYSTAL_PURPLE` `CRYSTAL_RED`; high (5): `PLANET` `COMET` `ROCKET` `UFO` `STAR` |
| SCATTER (black hole) | Counted on the final grid of a spin. In the base game, 4/5/6+ scatters trigger 10 free spins and pay 3× / 5× / 100× the total bet; during free spins, 3+ scatters add 5 more spins (and pay nothing) |
| Multiplier symbol (energy orb) | Appears at random with a value of ×2 to ×100 (decreasing weights). Orbs are never removed by a tumble. After all cascades of a spin finish, if the tumbles won anything, all orbs on the grid are **summed** and applied to the tumble win (not to the scatter pay) |
| Tumble | Winning symbols disappear, symbols above fall down, and empty cells are refilled from the top; evaluation repeats until there are no new wins. The whole cascade sequence is **one round** |
| Free spins | No charge, same bet as the triggering spin; the multiplier **accumulates across spins** (on each winning free spin, that spin's multipliers are added to the accumulated multiplier, which is then applied to that spin's win) |
| Bet | The player picks the total bet; options come from configuration (default 1, 2, 5, 10, 20, 50, 100 credits) |
| Target RTP | About 96% (verified by simulation, see below), high volatility |
| Max win | 5000 × total bet per paid spin, or per free spin feature including the spin that triggered it (when reached, the win is capped and any remaining free spins end immediately) |

### Paytable (multiplier × total bet)

| Symbol | 8–9 | 10–11 | 12+ |
|---|---|---|---|
| STAR | 10 | 25 | 50 |
| UFO | 2.5 | 10 | 25 |
| ROCKET | 2 | 5 | 15 |
| COMET | 1.5 | 2 | 12 |
| PLANET | 1 | 1.5 | 10 |
| CRYSTAL_RED | 0.8 | 1.2 | 8 |
| CRYSTAL_PURPLE | 0.5 | 1 | 5 |
| CRYSTAL_GREEN | 0.4 | 0.9 | 4 |
| CRYSTAL_BLUE | 0.25 | 0.75 | 2 |

(This is the initial table. Final values will be tuned by RTP simulation; `slot/model.go` is authoritative.)

### Math model

- Each cell (including refills after a tumble) is drawn from a **weight table**; the base game and free spins use different tables. This is equivalent to virtual reel strips and easier to tune. Free spins have fewer distinct symbols (more tumbles) and more orbs, which feed the accumulating multiplier. Orb values have their own weight table.
- All random numbers come from `crypto/rand` (rejection sampling, so every value is equally likely). Simulations use a seeded PCG generator instead.
- The `slot` package is pure: `Model.Spin(rng, bet, state) → Result`, no I/O. Tests settle fixed grids through the same code to check tumbles, multipliers, scatters, retriggers and the max-win cap.
- The result contains the complete cascade sequence (wins, removed positions, the cells that fell into each reel, and the grid after each step); the client just plays it back without computing anything.
- **Cell encoding**: grids are arrays of 30 cells, reel-major (`pos = reel*5 + row`, row 0 at the top). A cell is a symbol id 1–10 (`CRYSTAL_BLUE` = 1 … `STAR` = 9, `SCATTER` = 10) or a multiplier orb encoded as `1000 + value`. `GET /games/:code` returns the symbol table.
- `slot/model.go` is authoritative for the paytable and weights.

### Measured figures (100 million paid spins, `go run ./cmd/rtpsim -rounds 100000000`)

| Figure | Value |
|---|---|
| RTP | **96.28%** (standard error about 0.11%) |
| from paid spins / from free spins | 61.4% / 34.9% |
| Hit rate (paid spins with any win) | 36.5% |
| Free spins | 1 in 382 paid spins |
| Average tumbles per spin | 0.60 |
| Top win in the run | 3,629× |

- **`TestRTP`** (`go test ./internal/slot -run TestRTP`, skipped with `-short`) plays 10 million paid spins with fixed seeds and asserts the target band 95.5%–96.5%, widened by 3 standard errors: a high-volatility game still has about ±0.34% standard error at 10 million rounds, so a fixed ±0.5% would fail correct models by chance. `SLOT_RTP_ROUNDS` changes the count.
- **`cmd/rtpsim`** runs the model in parallel for tuning and prints RTP with its standard error, hit rate, trigger rate, average tumbles, top win and top multiplier.

## Wallet

### Tables (game_db)

| Table | Main columns |
|---|---|
| `wallets` | user_id (PK), balance (int64, in cents), version, updated_at |
| `wallet_ledger` | id, user_id, type, amount (signed), balance_after, ref_type, ref_id, idempotency_key (unique), operator, remark, created_at |

Ledger `type`: `signup_bonus` (trial credits when the wallet is first created), `bet`, `payout`, `deposit`, `admin_adjust`.

### Rules

- The wallet is **created lazily** on the player's first use, together with a `signup_bonus` entry (10,000 credits by default).
- Every balance change: lock the wallet row with `SELECT … FOR UPDATE` → check the balance → update → write the ledger entry, all in one transaction.
- Unique index on `idempotency_key`: a retried request does not debit twice; it returns the first result.
- The ledger is append-only; the balance can be rebuilt by summing it (for reconciliation).

## Spin flow

```mermaid
sequenceDiagram
    participant C as Client
    participant G as game
    participant R as Redis
    participant DB as MySQL
    participant N as NATS
    C->>G: WS SpinRequest {req_id, bet}
    G->>G: validate req_id and game
    G->>DB: a round with this req_id already?
    alt retry of a played spin
        G-->>C: SpinResult of the stored round
    else maintenance mode
        G-->>C: Error{Maintenance}
    else new spin
        G->>R: spin lock (one spin at a time per player)
        rect rgba(128, 128, 128, 0.12)
            Note over G,DB: one MySQL transaction
            G->>DB: player_game_state FOR UPDATE (created if missing)
            G->>DB: wallet FOR UPDATE (created with the signup bonus on first use)
            G->>DB: check req_id again under the locks
            G->>G: paid spin: the bet must be allowed and affordable
            G->>G: slot.Spin() produces the result
            G->>DB: insert rounds (summary + result JSON, bet = amount charged, 0 in free spins)
            G->>DB: paid spin: debit the bet (bet entry, key bet:{uid}:{req_id})
            G->>DB: win > 0: credit the win (payout entry, key win:{uid}:{req_id})
            G->>DB: update player_game_state (free spins left, bet, feature win, multiplier)
            G->>DB: write outbox (round.settled, wallet.changed per ledger entry)
        end
        G->>R: release the lock
        G-->>C: SpinResult (see 07-protocol.md)
        G-)N: outbox worker publishes the events (in the background)
    end
```

- A retry with the same `req_id` returns the existing round result and moves no money (idempotent). `req_id` is namespaced per player (`rounds.req_id` stores `{user_id}:{req_id}`).
- During free spins the requested bet is ignored: the spin is free and uses the bet that triggered the feature.
- Lock order is always state → wallet (deposits and admin adjustments lock only the wallet), so the transactions cannot deadlock.
- A WebSocket outlives the 15-minute access token, so before every spin the session's token version is compared with auth's current one (`auth:tv:{uid}` in Redis): a banned player, or one who changed their password, gets `InvalidToken` and is disconnected.
- A player may have only one WebSocket connection at a time; a new connection kicks the old one (`Kicked{duplicate_login}`).
- Settings (bet options, maintenance) live in the `settings` table, editable through the internal API, cached for 2 seconds; config provides the defaults. In maintenance mode spins fail with `Maintenance`.

### Other tables

| Table | Main columns |
|---|---|
| `rounds` | id, user_id, game_code, req_id (unique), bet, win, is_free_spin, result (JSON), balance_after, created_at |
| `player_game_state` | user_id + game_code (PK), free_spins_left, free_spin_bet, free_spin_total_win, free_spin_multiplier (accumulated), updated_at |
| `outbox` | id, topic, payload (JSON), created_at, published_at |

`rounds` is also the data source for the member center's bet history and for admin bet queries (indexed on user_id + created_at and on created_at).

## API

Public (prefix `/api/game/v1`, player token required):

| Method | Path | Description |
|---|---|---|
| GET | `/lobby` | Lobby info: game list, announcements, balance, maintenance flag, free spin state per game (`games_state`, same fields as in `Welcome`) |
| GET | `/games/:code` | Game config: bet options, symbols with pays (hundredths of the total bet), orb values, scatter pays, cell encoding |
| GET | `/wallet` | Balance |
| GET | `/wallet/ledger` | Ledger (paging, type, date range) |
| GET | `/rounds` | Bet history (paging, date range) |
| GET | `/rounds/:id` | Round details (grid, cascades, wins) |

WebSocket (`/ws`; the first message after connecting is a Hello handshake carrying the access token): see [07-protocol.md](07-protocol.md).

Internal (prefix `/internal/v1`, for the admin and payment services; requires `X-Internal-Token`):

| Method | Path | Description |
|---|---|---|
| GET | `/wallets/:uid` | Wallet balance |
| POST | `/wallets/:uid/adjust` | Admin credit/debit (amount, reason, idempotency_key, operator) |
| POST | `/wallets/:uid/deposit` | Credit a paid top-up order (order_id, amount in cents, remark). Idempotent on `payment:{order_id}`: a retry returns the first entry without crediting or pushing again; the same order with another player or amount is 409. The prefix differs from the `deposit:{id}` under which game's ledger still holds the deposits of its own former orders, because the payment service numbers its orders independently. For the payment service |
| GET | `/ledger` | Ledger search (across players) |
| GET | `/rounds` | Bet search (across players; user_id, game_code, min_win, date range) |
| GET | `/rounds/:id` | Round details |
| GET | `/stats/summary` | Rounds, players, total bet, total win, GGR, RTP, free spins and biggest win for a time range (default: last 24 hours) |
| GET | `/players/online` | Online players (realtime presence) |
| POST | `/players/:uid/kick` | Kick a player (optional reason: banned / maintenance / admin) |
| GET/PUT | `/settings` | Bet options (cents, ascending whole credits), maintenance mode |

## NATS events

| Subject | When | Payload |
|---|---|---|
| `game.round.settled` | Every settled round | round_id, user_id, game_code, bet, win, multiplier, is_free_spin, created_at |
| `game.wallet.changed` | Every ledger entry | ledger_id, user_id, type, amount, balance_after, ref_id, created_at |

Events are published through a **transactional outbox**: written to `outbox` in the same transaction as the business data and sent by a background worker, so "data written means event sent" (at least once). The worker locks pending rows with `FOR UPDATE SKIP LOCKED`, so several replicas can run it, and marks them published only after NATS has flushed them. Consumers must deduplicate by round_id / ledger_id.

## Tests

- Unit: `internal/slot` (fixed-grid tests and `TestRTP`).
- End-to-end: `task game:e2e` against a running stack: wallet and signup bonus, spins over WebSocket (idempotent retry, history, ledger, invalid requests), handshake rejection, latest-login-wins, revoked tokens, the internal deposit API (concurrent retries credit and push once, conflicts), the internal admin API and maintenance mode. `NATS_URL=nats://127.0.0.1:14222` (after `task docker:forward`) also checks the outbox events; `E2E_LONG=1` plays a free spin feature through.
