# 02 Game service (game)

English | [繁體中文](02-game-service.zh-TW.md)

The core of the platform: the slot math engine, the wallet (sole writer), round records, payment orders, and the players' WebSocket connections.

## Modules

```
game/internal/
├── slot/        pure-function math engine (no I/O): grid generation, win evaluation, free spins, RTP simulation
├── service/
│   ├── wallets/   wallet: get/create, ledger (the only entry point for any balance change)
│   ├── spins/     spin flow: validate → transaction (debit bet, credit win, round record, outbox) → push
│   ├── payments/  payment orders (see 03-payment.md)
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
| SCATTER (black hole) | In the base game, 4/5/6+ scatters trigger 10 free spins and pay 3× / 5× / 100× the total bet; during free spins, 3+ scatters add 5 more spins |
| Multiplier symbol (energy orb) | Appears at random with a value of ×2 to ×100 (decreasing weights). After all cascades of a spin finish, if there is a win, all multipliers on the grid are **summed** and applied to the spin's total win |
| Tumble | Winning symbols disappear, symbols above fall down, and empty cells are refilled from the top; evaluation repeats until there are no new wins. The whole cascade sequence is **one round** |
| Free spins | No charge, same bet as the triggering spin; the multiplier **accumulates across spins** (on each winning free spin, that spin's multipliers are added to the accumulated multiplier, which is then applied to that spin's win) |
| Bet | The player picks the total bet; options come from configuration (default 1, 2, 5, 10, 20, 50, 100 credits) |
| Target RTP | About 96% (verified by simulation, see below), high volatility |
| Max win per round | 5000 × total bet (when reached, the round and any remaining free spins end immediately) |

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

- Each reel has a **reel strip**; the base game and free spins use different strips. Refill symbols continue from the same strip. Multiplier values have their own weight table.
- All random numbers come from `crypto/rand`.
- The `slot` package is pure: `Spin(model, rng, bet, state) → Result`, so tests can inject a fixed RNG (for example a fixed grid to check cascade and multiplier maths).
- The result contains the complete cascade sequence (wins, removed positions and refill symbols of each step); the client just plays it back without computing anything.
- **RTP simulation test**: `go test ./internal/slot -run TestRTP` plays 10 million rounds (including free spins), asserts that RTP is within 95.5%–96.5%, and reports hit rate, free spin trigger rate, average cascades, top multiplier and similar statistics.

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

```
Client ──WS SpinRequest{req_id, bet}──► game
  1. Validate: logged in, bet allowed, no spin in progress for this player (Redis lock)
  2. Read player_game_state (in free spins or not)
  3. slot.Spin() produces the result
  4. MySQL transaction:
       - wallet FOR UPDATE
       - base round: debit the total bet (bet entry, idempotency = req_id)
       - win > 0: credit the win (payout entry)
       - write rounds (summary + result JSON)
       - update player_game_state (free spins left, accumulated win)
       - write outbox (round.settled event)
  5. Reply SpinResult{round_id, grid, cascades, multiplier, total_win, balance, free_spin}
  6. Outbox worker: publish NATS `game.round.settled`
```

- A retry with the same `req_id` returns the existing round result (idempotent).
- A player may have only one WebSocket connection at a time; a new connection kicks the old one.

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
| GET | `/lobby` | Lobby info: game list, announcements, balance |
| GET | `/games/:code` | Game config: bet options, paytable (for the client's help screen) |
| GET | `/wallet` | Balance |
| GET | `/wallet/ledger` | Ledger (paging, type, date range) |
| GET | `/rounds` | Bet history (paging, date range) |
| GET | `/rounds/:id` | Round details (grid, cascades, wins) |
| POST | `/payments` etc. | See [03-payment.md](03-payment.md) |

WebSocket (`/ws`; the first message after connecting is a Hello handshake carrying the access token): see [07-protocol.md](07-protocol.md).

Internal (prefix `/internal/v1`, for admin only):

| Method | Path | Description |
|---|---|---|
| GET | `/wallets/:uid` | Wallet balance |
| POST | `/wallets/:uid/adjust` | Admin credit/debit (amount, reason, idempotency_key, operator) |
| GET | `/ledger` | Ledger search (across players) |
| GET | `/rounds` | Bet search (across players) |
| GET | `/stats/summary` | Total bets, total wins, rounds and players for a time range |
| GET | `/players/online` | Online players (realtime presence) |
| POST | `/players/:uid/kick` | Kick a player |
| GET/PUT | `/settings` | Bet options, maintenance mode |

## NATS events

| Subject | When | Payload |
|---|---|---|
| `game.round.settled` | Every settled round | round_id, user_id, game_code, bet, win, is_free_spin, created_at |
| `game.wallet.changed` | Every ledger entry | user_id, type, amount, balance_after, ref_id |

Events are published through a **transactional outbox**: written to `outbox` in the same transaction as the business data and sent by a background worker, so "data written means event sent" (at least once). Consumers must deduplicate by round_id / ledger id.
