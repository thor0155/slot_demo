# 02 Game service (game)

English | [繁體中文](02-game-service.zh-TW.md)

The game server: the slot math engine, round records, and the players' WebSocket connections. It holds no money: since phase 4.5.2 every bet and win goes through the [platform service](10-platform.md)'s seamless wallet (debit, credit, rollback). Top-up orders belong to the [payment service](03-payment.md), which credits paid orders through platform.

## Modules

```
game/internal/
├── slot/        pure-function math engine (no I/O): grid generation, win evaluation, free spins, RTP simulation
├── service/
│   ├── platformclient/ HTTP client for platform's wallet (debit, credit, rollback, balance)
│   ├── spins/     spin flow: record the round → debit → credit → push; recovery worker for unfinished rounds
│   ├── balancecb/ platform's balance callbacks → BalanceUpdate push
│   └── events/    NATS events: written to the outbox in the business transaction, published by go-framework's outbox worker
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

## Wallet (on platform)

Game keeps no balances. The wallet, its ledger and its locking live in platform's `platform_db` ([10-platform.md](10-platform.md)); game is a provider on the platform (`slotdemo`, see [13-provider-integration.md](13-provider-integration.md)) and calls platform's signed provider API for every spin, with the secret in `game.providerSecretFile` (`GAME_PROVIDER_SECRET_FILE`, `.secrets/provider-slotdemo.key`) at `game.platformURL` (`PLATFORM_URL`):

| Call | When | Platform transaction ID |
|---|---|---|
| `POST /provider/rounds/debit` | A paid spin takes its bet (free spins skip it) | `{round_ref}-bet` |
| `POST /provider/rounds/credit` (`final: true`) | Every spin pays its win, 0 included, which closes the round on platform | `{round_ref}-win` |
| `POST /provider/rounds/rollback` | A debit whose outcome is unknown is cancelled | `{round_ref}-rb` |

`round_ref` is a random 24-character token stored on the round, and platform's round ID too. Every call is idempotent on its transaction ID, so game may retry any of them. A refusal (4xx: insufficient balance, round closed, rolled back) is final; a timeout or 5xx is an unknown outcome. Game's own wallet was retired by the 4.5.2 migration without carrying its balances over: its tables are archived as `wallets_legacy_202612` and `wallet_ledger_legacy_202612` (kept for reconciliation; the down migration restores them). Platform creates a wallet, with its signup bonus, on first use.

## Demo play

A demo session (phase 11.4) plays the same game with virtual credits and touches nothing of the real money. The platform site opens it for anyone, signed in or not ([11-platform-web.md](11-platform-web.md#demo-play)); platform's launch ticket says `demo: true` and names no player.

- **Session.** `POST /sessions` with a demo launch opens a demo wallet and signs a token with the same key, audience `game-demo` (a player session's is `game-session`), its subject the wallet's random ID. A demo token is refused where a player's is needed (`GET /rounds`), and the other way round nothing changes: the WebSocket and `GET /games/:code` take either.
- **Wallet.** Redis, `game:demo:<id>`, one key: the balance, the feature state (free spins), a spin counter and the last spin's answer, all of it expiring with the session (`game.sessionTTL`). It starts with `game.demoBalance` credits (`GAME_DEMO_BALANCE`, default 10000). A wallet that has expired ends the session (`InvalidToken`), as a revoked player token does.
- **Spins.** The same math, bets and maintenance as a paid spin, under the same lock and with `req_id` idempotency for the last spin (a session plays one at a time, so a retry is of the last; its answer is written with the wallet, and an anonymous player spinning on refills leaves no trail of answers). No platform call, no MySQL round, no outbox event, so nothing reaches platform's ledger, its rounds or the reports. Round IDs are `demo-<n>`.
- **Refill.** Out of credits (less than the smallest bet, outside free spins) the client may send `DemoRefill`, which puts the wallet back to `game.demoBalance`; with credits left it is `Conflict`. Player sessions get `Forbidden`.
- **Realtime.** A demo socket binds the identity `demo:<id>` (a second socket on the same session kicks the first) and is not in the players group, so it is neither listed online nor kicked by admin's `KickPlayer`; maintenance still refuses its spins.

## Spin flow

A spin spans two databases, so a round moves through statuses instead of one transaction:

```mermaid
stateDiagram-v2
    [*] --> pending: round recorded with its result
    pending --> [*]: debit refused (round deleted)
    pending --> debited: debit ok, feature state advanced
    pending --> rolled_back: debit outcome unknown → rollback
    debited --> settled: credit (final) ok, round.settled event
```

```mermaid
sequenceDiagram
    participant C as Client
    participant G as game
    participant R as Redis
    participant DB as game_db
    participant P as platform
    participant N as NATS
    C->>G: WS SpinRequest {req_id, bet}
    G->>G: validate req_id and game
    G->>DB: a round with this req_id already?
    alt retry of a played spin
        G-->>C: SpinResult of the stored round (or SpinCancelled / in progress)
    else maintenance mode
        G-->>C: Error{Maintenance}
    else new spin
        G->>R: spin lock (one spin at a time per player)
        G->>DB: tx: lock player_game_state, slot.Spin(), insert round (pending)
        G->>P: debit {round_ref}-bet (paid spins)
        alt refused (e.g. insufficient balance)
            G->>DB: delete the pending round
            G-->>C: Error (InsufficientBalance, ...)
        else unknown outcome
            G->>P: rollback {round_ref}-rb
            G->>DB: round → rolled_back
            G-->>C: Error{WalletUnavailable}
        else ok
            G->>DB: tx: advance player_game_state, round → debited
            G->>P: credit {round_ref}-win, final
            G->>DB: tx: round → settled, outbox (round.settled)
            G->>R: release the lock
            G-->>C: SpinResult (see 07-protocol.md)
            G-)N: outbox worker publishes the event (in the background)
        end
    end
```

- **Recovery worker**: every `recoveryInterval` (5s) it picks rounds still `pending` or `debited` after `recoveryAge` (30s), from a crash, a timeout or a failed rollback. It rolls `pending` rounds back and settles `debited` ones; both are idempotent, so several replicas may run it.
- A retry of a round rolled back gets `SpinCancelled`; a retry while the round is still pending gets a conflict "spin in progress" and may try again.
- Once the bet is taken the spin has happened, so a failed credit still answers with the result: a paid spin with the balance it will make, a free spin with `balance_pending` (no balance is known yet). The recovery worker pays the win, then reads the player's current balance from platform and pushes it as `BalanceUpdate{payout}` (not the credit's answer: a retried credit answers the balance of its first attempt).
- Balance pushes: platform sends game, as provider `slotdemo`, a signed balance callback for each change outside its rounds (`POST /callbacks/v1/balance`, see [13-provider-integration.md](13-provider-integration.md#balance-callbacks)). game checks the signature, reads the balance again (a retried callback can be late), deduplicates by `ledger_id` in Redis and pushes a `BalanceUpdate` for deposits, admin bonuses and admin corrections. Bets and wins are reported in `SpinResult`; a refunded bet (rollback) and a win paid late by the recovery worker are pushed by game itself.
- A retry with the same `req_id` returns the existing round result and moves no money (idempotent). `req_id` is namespaced per player (`rounds.req_id` stores `{user_id}:{req_id}`).
- During free spins the requested bet is ignored: the spin is free and uses the bet that triggered the feature.
- A game session carries the token version of the player token that launched it, and a WebSocket can stay open for hours, so before every spin that version is compared with auth's current one (`auth:tv:{uid}` in Redis): a banned player, or one who changed their password, gets `InvalidToken` and is disconnected.
- A game session plays the game it was launched for (phase 4.6.4). The token carries no game, so game keeps `game:session:{sha256(token)}` → game code in Redis for the token's lifetime. REST calls for another game are `404`, the round history lists that game only, the `Welcome` carries that game's state only, and a spin for another game is `Forbidden`. A session whose binding is gone is `InvalidToken`.
- A player may have only one WebSocket connection at a time; a new connection kicks the old one (`Kicked{duplicate_login}`).
- Settings (bet options, maintenance) live in the `settings` table, editable through the internal API, cached for 2 seconds; config provides the defaults. In maintenance mode spins fail with `Maintenance`.

### Other tables

| Table | Main columns |
|---|---|
| `rounds` | id, round_ref (unique, platform's round ID), user_id, game_code, req_id (unique), status (pending / debited / settled / rolled_back), bet, win, is_free_spin, result (JSON), balance_after, created_at, updated_at |
| `player_game_state` | user_id + game_code (PK), free_spins_left, free_spin_bet, free_spin_total_win, free_spin_multiplier (accumulated), updated_at |
| `outbox` | id, topic, payload (JSON bytes in a MEDIUMBLOB; read with `CONVERT(payload USING utf8mb4)`), created_at, published_at |

Only `settled` rounds are listed. `rounds` is also the data source for the in-game bet history and for admin bet queries (indexed on user_id + created_at and on created_at).

## API

Public (prefix `/api/game/v1`; the balance and ledger are on platform, `/api/platform/v1/wallet*`). `POST /sessions {launch_token}` starts a game session from a platform launch and needs no token (see [11-platform-web.md](11-platform-web.md#game-launch)). The rest takes the game session token, and nothing else (since phase 4.6.3 auth's player token is `401 InvalidToken`; the lobby is platform's, `GET /api/platform/v1/lobby`):

| Method | Path | Description |
|---|---|---|
| GET | `/games/:code` | Game config: the math model's version, bet options, symbols with pays (hundredths of the total bet), orb values, scatter pays, the scatters that trigger and retrigger free spins, cell encoding |
| GET | `/rounds` | Bet history (paging, date range); a demo session is `401 InvalidToken` |
| GET | `/rounds/:id` | Round details (grid, cascades, wins) |

WebSocket (`/ws`; the first message after connecting is a Hello handshake carrying the game session token): see [07-protocol.md](07-protocol.md). Game session tokens are signed with `game.sessionKeyFile` (`GAME_SESSION_KEY_FILE`, `.secrets/game-jwt.key`) and last `game.sessionTTL` (2 hours).

Internal, for admin: gRPC package `slotdemo.game.v1` ([proto/slotdemo/game/v1](../app/backend/proto/slotdemo/game/v1)) on port 9090 (`go run`: 9082), with the internal token. The Gateway never routes it, and game serves no `/internal` HTTP route. Wallet adjustments and deposits are on platform. Conventions in [07-protocol.md](07-protocol.md#internal-grpc-apis).

| Service | RPC | Description |
|---|---|---|
| `RoundService` | `ListRounds` | Bet search across players (user_id, game_code, min_win, time range, paging); settled rounds only, without results |
| | `GetRound` | Round details with the result as JSON; `NotFound` |
| | `GetSummary` | Rounds, players, total bet, total win, GGR, RTP, free spins and biggest win for a time range (default: the 24 hours before `to`, which defaults to now); `InvalidArgument` unless from < to |
| `PlayerService` | `ListOnlinePlayers` | Online players' IDs (realtime presence) |
| | `KickPlayer` | Close every session of a player, telling the client why (`BANNED`, `MAINTENANCE`, `ADMIN`; unset is `ADMIN`); answers the sessions closed |
| `SettingsService` | `GetSettings` / `UpdateSettings` | Bet options (cents, 1 to 20 ascending whole credits) and maintenance mode; an update replaces both |

## NATS events

| Subject | When | Payload |
|---|---|---|
| `game.round.settled` | Every settled round | round_id, user_id, game_code, bet, win, multiplier, is_free_spin, created_at |

Events are published through a **transactional outbox**: written to `outbox` in the same transaction as the business data and sent by a background worker, so "data written means event sent" (at least once). The worker locks pending rows with `FOR UPDATE SKIP LOCKED`, so several replicas can run it, and publishes them to the JetStream stream `GAME` (`game.>`, kept 7 days; defined in `app/infra/nats/streams/`, see [08](08-infrastructure.md#jetstream-streams)), marking them published only once the stream has stored them. Each message carries the ID `game-<outbox id>`, so a row published again after a crash is dropped within the stream's 2-minute duplicate window. Published rows are deleted after 7 days. Consumers must still deduplicate by round_id. Wallet events (`platform.wallet.changed`) come from platform, and so does `platform.round.closed`, for the rounds of every provider, which admin's live dashboard counts.

## Tests

- Unit: `internal/slot` (fixed-grid tests and `TestRTP`); `internal/service/spins`: the round state machine against MySQL and Redis in testcontainers and a fake platform (skipped with `-short` or without Docker): settled spins and retries, a refused debit dropping the round, an unknown debit rolled back, a failed rollback or credit finished by the recovery worker (one credit, one event), free spins never debited. `internal/handler`: the gRPC servers against a MySQL container and a fake realtime cluster: filters, paging, field rules, error codes, kicks, settings and the internal token.
- Unit, demo play: `internal/service/spins` (`demo_test.go`): a demo spin writes no round and calls no platform, its retry answers the same, refusals (bet, credits, a gone wallet) and refill; `internal/service/sessions`: a demo launch opens a wallet and signs a `game-demo` token for it.
- End-to-end: `task game:e2e` against a running stack: a demo session (no platform ledger entry, no round, its socket and refill, the player-only routes refused); lobby balance from platform (also on concurrent first use), spins over WebSocket (idempotent retry, history, platform ledger, invalid requests, a refused spin leaves no round), handshake rejection, latest-login-wins, revoked tokens, deposits on platform pushed as `BalanceUpdate`, the internal admin API over gRPC (`GAME_GRPC_ADDR`, 127.0.0.1:9082; the token is required and the old HTTP route is gone) and maintenance mode. `NATS_URL=nats://127.0.0.1:14222` (after `task docker:forward`) also checks the outbox events; `E2E_LONG=1` plays a free spin feature through.
