# 10 Platform service (player account and wallet)

English | [繁體中文](10-platform.zh-TW.md)

The **platform service** (port 8087, database `platform_db`) is the player account management side of the system, the PAM in industry terms. It owns the player's credit wallet and its ledger. Game servers (RGS) keep game logic and round records only: they ask platform to settle each round and never touch the balance themselves. This is the "seamless wallet" model used between casino platforms and game providers.

> **Phase 4.5 is done.** 4.5.1 added platform with its own wallet. In 4.5.2 game plays every spin through debit, credit and rollback ([below](#debit-credit-and-rollback)), payment credits orders here, and game's wallet was retired (its balances were not carried over; its tables are archived). 4.5.3 moved the game catalog and announcements here ([lobby](#lobby-game-catalog-and-announcements)), and phase 4.6 adds the platform's own React site and game launch ([11-platform-web.md](11-platform-web.md)). Since 4.6.4 every game comes from a provider, game included, which calls platform through the signed provider API ([13-provider-integration.md](13-provider-integration.md)).

```mermaid
flowchart LR
    client["Cocos client"]
    game["game (RGS), provider slotdemo<br/>slot engine, rounds"]
    payment["payment<br/>top-up orders"]
    admin["admin"]
    platform["platform (PAM)<br/>wallet, ledger"]
    db[("MySQL<br/>platform_db")]
    nats(["NATS"])
    client -- "/api/platform/v1/wallet" --> platform
    game -- "provider API (signed)<br/>launches, rounds" --> platform
    payment -- "deposit" --> platform
    admin -- "adjust" --> platform
    platform --> db
    platform -- "platform.wallet.changed<br/>platform.round.closed" --> nats
    platform -- "balance callbacks (signed)" --> game
```

## Wallet

- One wallet per player, created on first use with the **signup bonus** (`PLATFORM_SIGNUP_BONUS`, default 10,000 credits). The bonus entry is idempotent on `signup:{user_id}`, so it is paid once even when the first requests race.
- Amounts are int64 **cents** (1 credit = 100), as everywhere in the API ([07-protocol.md](07-protocol.md)).
- Every change locks the wallet row (`SELECT … FOR UPDATE`) and writes one `wallet_ledger` entry with the signed amount and the balance after it. The balance never goes below zero: a debit that would do so fails with `409 InsufficientBalance` and writes nothing.
- Every entry carries a unique **idempotency key**, checked under the wallet lock. A retry returns the first entry, and the same key with other values is `409 Conflict`.

| Entry type | Written by | Idempotency key | Ref |
|---|---|---|---|
| `signup_bonus` | first use of the wallet | `signup:{user_id}` | `wallet` |
| `bet` | settle | `round:{game}:{round_id}:bet` | `round`, `{game}:{round_id}` |
| `payout` | settle | `round:{game}:{round_id}:win` | `round`, `{game}:{round_id}` |
| `bet`, `payout`, `bet_rollback` | debit, credit, rollback | `roundtx:{game}:{tx_id}` | `round`, `{game}:{round_id}` |
| `deposit` | payment, for a paid order | `payment:{order_id}` | `payment`, `{order_id}` |
| `bonus` | admin, a bonus (credit only) | `admin:{idempotency_key}` | `admin` |
| `admin_adjust` | admin, a correction (credit or debit) | `admin:{idempotency_key}` | `admin` |

> Keys must be unique across the whole system, not only within the caller's database. A key built from a per-database sequence (an order's auto-increment ID) collides as soon as that database is reset while the ledger is not. Callers send IDs that stay unique, such as round UUIDs.

## Settling a round

`POST /api/platform/v1/provider/rounds/settle` (provider API, see [13-provider-integration.md](13-provider-integration.md)) with `{user_id, game_code, round_id, bet, win}` debits the bet and credits the win **in one transaction**:

- A round is settled completely or not at all. If the bet cannot be paid, the win is not credited either, and the round is not recorded, so it can be settled later.
- `bet` is 0 for a free spin, which writes only the payout. A round with bet 0 and win 0 writes no ledger entry.
- Every settled round, including an empty one, is recorded in `rounds`, unique on `(game_code, round_id)`, so settlement is idempotent on it. Game retries with the same round ID until it gets an answer. A retry returns the **first** answer: the same entry IDs and the balance right after that settlement, even if the balance has moved since. A retry with another player, bet or win is `409 Conflict`, and when two players race on one round ID, one settles it and the other gets `409`.
- `game_code` is `[a-z0-9-]{1,32}`, `round_id` is `[A-Za-z0-9_-]{1,64}`. The same round ID in another game is another round.

```mermaid
sequenceDiagram
    participant G as game
    participant P as platform
    G->>P: POST /provider/rounds/settle {user_id, game_code, round_id, bet, win}
    rect rgba(128, 128, 128, 0.12)
        Note over P: one transaction
        P->>P: lock wallet
        P->>P: insert the round, or lock the existing row
        alt already settled
            P->>P: compare with the request (409 if different)
        else new round
            P->>P: bet entry (balance - bet), payout entry (balance + win), update the round
            P->>P: outbox rows
        end
    end
    P-->>G: {balance, bet_entry_id, win_entry_id}
```

## Debit, credit and rollback

A single settle call is enough when a round is one spin. Platform also has the three calls that game providers use in the seamless wallet model, so a round can take the bet before the result exists and pay in more than one step (bonus games, free spins). If something fails in between, the round can also undo its bet. game uses these calls since 4.5.2. Since 4.6.4 they are part of the signed provider API, limited to the calling provider's games and to the players who opened them ([13-provider-integration.md](13-provider-integration.md#scope)). Settle stays, as a shortcut for "debit and final credit in one transaction". A round is played either with settle or with these calls, never both: mixing them on one round is `409 Conflict`.

Every call carries a **transaction ID** (`tx_id`, `[A-Za-z0-9_-]{1,64}`, unique per game) as well as the round ID. A retry with the same `tx_id` returns the first answer, `{tx_id, balance, entry_id}` with the balance right after that call, and the same `tx_id` with other values is `409 Conflict`, as with settle. A round belongs to the player who opened it: a call on it for another player is `409 Conflict`.

| Call | Body | Ledger entry | Notes |
|---|---|---|---|
| `POST /provider/rounds/debit` | `{user_id, game_code, round_id, tx_id, amount}` | `bet` (−amount) | Opens the round if it is new. `409 InsufficientBalance` writes nothing. Refused on a closed round, and on a `tx_id` that was already rolled back |
| `POST /provider/rounds/credit` | `{user_id, game_code, round_id, tx_id, amount, final}` | `payout` (+amount, none when 0) | Never refused for balance. Opens the round if it is new (a free round has no debit). `final: true` closes the round |
| `POST /provider/rounds/rollback` | `{user_id, game_code, round_id, tx_id, ref_tx_id}` | `bet_rollback` (+amount of the debit) | Reverses one debit of an open round. Credits are never rolled back |

Rules for rollback:

- **Rollback before the debit arrives.** A debit can time out on game's side while it is still in flight. game then sends a rollback, which can reach platform before the debit does. Platform records the rollback anyway and answers success. When the debit arrives later with that `tx_id`, platform refuses it with `409`, so the player is never charged.
- **Repeats.** Rolling back the same debit again returns the first answer.
- **Closed rounds.** A rollback on a closed round is `409 RoundClosed`: once the result has been paid, the bet stands.

```mermaid
sequenceDiagram
    participant G as game
    participant P as platform
    G->>P: debit {round_id, tx_id: d1, amount: bet}
    P-->>G: balance
    G->>G: spin, save the round
    alt saved
        G->>P: credit {round_id, tx_id: c1, amount: win, final: true}
        P-->>G: balance
    else spin or save failed, or debit timed out
        G->>P: rollback {round_id, tx_id: r1, ref_tx_id: d1}
        P-->>G: balance (bet refunded)
    end
```

game keeps the state of each round in its own database (`pending`, `debited`, `settled`, `rolled_back`; see [02-game-service.md](02-game-service.md#spin-flow)). Its recovery worker retries credits and rollbacks that did not get an answer, with the same `tx_id`, until platform answers. A round never stays half paid.

Each call is stored in `round_transactions` with its answer. A settled round keeps its two entries there too, under the IDs `settle:{round_id}:bet` and `settle:{round_id}:win`, which callers cannot send since `:` is not allowed in a `tx_id`.

Every transaction that moves money (settle, the three calls, deposits, adjustments, a wallet's first use) runs through go-framework's `db.Transaction`. When InnoDB rolls one back for a deadlock (1213), which can happen between concurrent calls however the locks are ordered (for example several calls that are a player's first use of the wallet), or for a lock wait timeout (1205), the transaction runs again, up to three runs in all, instead of the call answering `500`. A lock wait timeout costs `innodb_lock_wait_timeout` per run, so in the worst case a call waits three times that long. The transactions write only to the database (the outbox and the callbacks included), so running one again is safe.

## Events

Each ledger entry, and each round that closes, writes an outbox row in the same transaction. A worker publishes the rows to the JetStream stream `PLATFORM` (`platform.>`, kept 7 days; see [08](08-infrastructure.md#jetstream-streams)) every `PLATFORM_OUTBOX_INTERVAL` (default 500 ms), and marks a row published once the stream has stored it, so an event is never lost and is published at least once. Message IDs `platform-<outbox id>` let the stream drop a row published again within 2 minutes. Payloads are JSON stored as bytes (MEDIUMBLOB), and published rows are deleted after 7 days.

| Subject | Payload |
|---|---|
| `platform.wallet.changed` | `{ledger_id, user_id, type, amount, balance_after, ref_type, ref_id, created_at}` |
| `platform.round.closed` | `{game_code, round_id, user_id, bet, win, closed_at}`: a settle, or the final credit of a round of calls; bet is net of rolled back debits. Consumers deduplicate by `(game_code, round_id)` |

admin's live dashboard counts `platform.round.closed` ([04-admin-service.md](04-admin-service.md#live-monitoring)). No service subscribes to `platform.wallet.changed` yet; it is there for platform's own consumers (accounting). Providers, game included, hear of balance changes through **balance callbacks** instead (phase 4.6.4b): each ledger entry outside a round writes, in the same transaction, one row in `provider_callbacks` per active provider with a `callback_url` that the player is linked to. A worker POSTs them, signed, every `PLATFORM_CALLBACK_INTERVAL` (default 1 s), and retries with a growing delay for `PLATFORM_CALLBACK_MAX_AGE` (default 24 h). They are not sent through the outbox: its worker hands rows over in order, so one provider that is down would hold back the others. See [13-provider-integration.md](13-provider-integration.md#balance-callbacks).

## Lobby (game catalog and announcements)

Platform lists the games it offers and the announcements players see (phase 4.5.3); admins edit both through the internal API, and the platform site's lobby reads them ([11-platform-web.md](11-platform-web.md)).

- A game is `active` (playable), `maintenance` (listed, not playable) or `hidden` (not listed). The lobby lists games by `sort`, then code.
- An announcement is shown from `starts_at` until `ends_at` (exclusive); either may be empty. The lobby lists the ones shown now by `sort`, newest first within a sort.
- Each game has an icon its provider uploaded, which platform keeps and serves itself ([13-provider-integration.md](13-provider-integration.md#game-icons)); a game without one shows its initial.
- Every game belongs to a provider (phase 4.6.4). The catalog starts empty: games come by onboarding their provider ([13-provider-integration.md](13-provider-integration.md#onboarding)); the local stack onboards `cosmic-cascade` of provider `slotdemo`. A migration added the welcome announcement game's lobby had shown. game's own `/lobby` was removed in phase 4.6.3.

## Reports (phase 5.3)

A worker rebuilds daily report rows from the ledger (bets, wins, GGR, bonuses, NGR, by game and by player) at start and every `PLATFORM_REPORT_INTERVAL` (5 minutes), closes a day `PLATFORM_REPORT_CLOSE_AFTER` (1 hour) after it ends, and catches up the days it missed while the stack was down. Days are in `REPORT_TIMEZONE` (`Asia/Taipei`). An internal report API serves the reports to admin and rebuilds a range on demand. Manual changes are split into `bonus` (a gift, which lowers NGR) and `admin_adjust` (a correction), and every round entry carries its `game_code`. See [12-accounting.md](12-accounting.md#platform-gaming-reports).

## API

Player API, with the access token from auth (`Authorization: Bearer`):

| Method | Path | Description |
|---|---|---|
| GET | `/api/platform/v1/lobby` | `{games: [{code, name, status, icon_url}], announcements: [{id, text}], balance}`: listed games, announcements shown now, balance. `icon_url` is a path from platform's origin, or null without an icon |
| GET | `/api/platform/v1/wallet` | Balance (creates the wallet with the signup bonus on first use) |
| GET | `/api/platform/v1/wallet/ledger` | Own ledger, newest first. `page`, `size`, `type`, `from`, `to` |
| GET | `/api/platform/v1/rounds` | Own rounds, newest first: `{id, game_code, round_id, status, bet, win, balance_after, created_at}`. `page`, `size`, `from`, `to` |
| POST | `/api/platform/v1/games/:code/launch` | `{lang}` → `{url, expires_in}`: the game's launch URL with a one-time token (see [11-platform-web.md](11-platform-web.md#game-launch)) |

`GET /api/platform/v1/games/:code/icon?v=` needs no token: a listed game's icon (`404` for a hidden game or one without an icon), cached for good when `v` is the current version.

Internal API, for payment and admin only: gRPC package `slotdemo.platform.v1` ([proto/slotdemo/platform/v1](../app/backend/proto/slotdemo/platform/v1)) on port 9090 (`go run`: 9087), with the internal token (a wrong or missing one is `PermissionDenied`). The Gateway never routes it. Game providers, ours included, use the provider API instead ([13-provider-integration.md](13-provider-integration.md#api)). Conventions in [07-protocol.md](07-protocol.md#internal-grpc-apis).

| Service | RPCs |
|---|---|
| `WalletService` | `GetWallet`, `Deposit` (payment), `AdjustWallet`, `ListLedger` |
| `GameService` | `ListGames`, `PutGame`, `SetGameIcon`, `DeleteGame`, `TestLaunch` |
| `AnnouncementService` | `ListAnnouncements`, `CreateAnnouncement`, `UpdateAnnouncement`, `DeleteAnnouncement` |
| `ProviderService` | `ListProviders`, `PutProvider`, `SetProviderSecret`, `DeleteProvider`, `UnlinkPlayer`, `ListCallbacks`, `ResendCallback`, `ListTestPlayers`, `PutTestPlayer`, `DeleteTestPlayer` |
| `ReportService` | Gaming reports and their rebuild, deposits for payment's reconciliation ([12-accounting.md](12-accounting.md#internal-report-api)) |

Each RPC does what the HTTP route of the same name below does, with the same rules; enums replace the status and type names, and a refusal's code carries over (`FailedPrecondition` with `InsufficientBalance`, `Conflict`, or `Maintenance` for a test launch while the provider is suspended; `NotFound`; `InvalidArgument`).

The same API over HTTP, kept until 7.5b for `providerctl`, the onboarding job and the end-to-end suites (`X-Internal-Token`, never routed by the gateway; a wrong or missing token is `403`):

| Method | Path | Description |
|---|---|---|
| GET | `/internal/v1/wallets/:uid` | A player's balance |
| POST | `/internal/v1/wallets/:uid/deposit` | `{order_id, amount, remark}`: credit a paid top-up order |
| POST | `/internal/v1/wallets/:uid/adjust` | `{kind, amount, reason, idempotency_key, operator}`: manual change. `kind` is `bonus` (a positive amount, written as `bonus`) or `correction` (signed, written as `admin_adjust`) |
| GET | `/internal/v1/ledger` | All ledgers. `user_id`, `type`, `from`, `to`, `page`, `size` |
| GET/POST | `/internal/v1/reports/*` | Gaming reports and their rebuild ([12-accounting.md](12-accounting.md#internal-report-api)) |
| GET | `/internal/v1/games` | Every game, hidden ones included |
| PUT | `/internal/v1/games/:code` | `{provider, name, status, sort, launch_url}`: add the game or replace these fields. The provider must exist, and a game never moves to another (`409`). Code: 1-32 characters of `[a-z0-9-]`; `launch_url` an http(s) URL, empty if the game cannot be launched |
| PUT | `/internal/v1/games/:code/icon` | The image as the body: set the game's icon for its provider (rules in [13-provider-integration.md](13-provider-integration.md#game-icons)) |
| DELETE | `/internal/v1/games/:code` | Remove a game and its icon from the catalog (`404` if there is none) |
| POST | `/internal/v1/games/:code/test-launch` | `{user_id, operator, lang}` → `{url, expires_in}`: a launch for a test player (`403` for any other), also of a hidden game or one in maintenance (`503` if its provider is suspended), so the provider can test it before it is listed. The token works once, within an hour (`expires_in` 3600) |
| GET | `/internal/v1/announcements` | Every announcement, past and future ones included |
| POST | `/internal/v1/announcements` | `{text, sort, starts_at, ends_at, operator, idempotency_key}`: add one; `ends_at` must be after `starts_at`. With a key (optional, 8–64 characters) a retry returns the first announcement, and the key with other content is `Conflict` |
| PUT | `/internal/v1/announcements/:id` | Same body: replace every field |
| DELETE | `/internal/v1/announcements/:id` | Remove one |
| GET | `/internal/v1/providers` | Every provider: `{code, name, status, has_secret}` (never the secret) |
| PUT | `/internal/v1/providers/:code` | `{name, status, callback_url}`: add a provider or replace these fields; `status` is `active` or `suspended`; `callback_url` (optional) receives its balance callbacks |
| POST | `/internal/v1/providers/:code/secret` | `{secret}` imports one; an empty body makes a random one. Answers `{provider, secret}`, the only time it is shown; the old secret stops working |
| DELETE | `/internal/v1/providers/:code` | Remove a provider without games (`409` while it has some) |
| DELETE | `/internal/v1/providers/:code/players/:uid` | Take a player away from a provider: its calls on the player get `404` until the player opens one of its games. `409` while the player has an open round on the provider's games |
| GET | `/internal/v1/test-players` | The player accounts kept for testing providers' games |
| PUT | `/internal/v1/test-players/:uid` | `{operator, note}`: keep the account for testing (test launches are issued for these only) |
| DELETE | `/internal/v1/test-players/:uid` | Stop keeping it |
| GET | `/internal/v1/providers/:code/callbacks` | `?status=pending\|delivered\|failed&limit=` (default 50): the provider's latest balance callbacks |
| POST | `/internal/v1/providers/:code/callbacks/:id/resend` | Send a `failed` callback again (`404` for any other) |

## Database

`platform_db`, user `platform`:

| Table | Content |
|---|---|
| `wallets` | `user_id` (PK), `balance`, timestamps |
| `wallet_ledger` | `user_id`, `type`, `amount`, `balance_after`, `ref_type`, `ref_id`, `game_code` (round entries only), `operator`, `remark`, `idempotency_key` (unique), `created_at` |
| `rounds` | One row per round: `game_code` + `round_id` (unique), `user_id`, `status` (`open` / `closed`), `mode` (`settle` / `tx`), net `bet`, `win`, `balance_after` |
| `round_transactions` | One row per call: `game_code` + `tx_id` (unique), `round_id`, `user_id`, `type` (`debit` / `credit` / `rollback`), `amount`, `ref_tx_id` (unique per game), `final`, ledger entry ID, `balance_after` |
| `games` | `code` (PK), `provider_code`, `name`, `status` (`active` / `maintenance` / `hidden`), `sort`, `launch_url`, `icon_hash` (SHA-256 of the icon; empty without one), timestamps |
| `game_icons` | `game_code` (PK), `content_type`, `data` (the image, MEDIUMBLOB), `hash`, `updated_at`. Apart from `games` so that listing games never reads images. On Kubernetes this can move to object storage behind a CDN without changing the API |
| `providers` | `code` (PK), `name`, `status` (`active` / `suspended`), `callback_url`, `secret_enc` (the API secret sealed with AES-256-GCM, key `.secrets/provider-secrets.key`: checking a signature needs the secret itself, so it is sealed rather than hashed), timestamps |
| `provider_players` | `provider_code` + `user_id` (PK): players who opened the provider's games, the only ones it reaches |
| `test_players` | `user_id` (PK), `operator`, `note`, `created_at`: the only players test launches are issued for |
| `provider_callbacks` | One balance callback to one provider: `provider_code` + `ledger_id` (unique), `payload`, `status` (`pending` / `delivered` / `failed`), `attempts`, `next_attempt_at`, `expires_at`, `last_error`, `delivered_at`. Delivered ones are deleted after 7 days |
| `announcements` | `text`, `sort`, `starts_at`, `ends_at` (both optional), `operator`, `idempotency_key` (unique, optional), timestamps |
| `report_days`, `report_player_daily`, `report_wallet_daily` | Daily report rows, rebuilt from the ledger ([12-accounting.md](12-accounting.md#tables-platform_db)) |
| `outbox` | Events waiting to be published |

## Running and testing

```bash
task backend:up         # includes platform-migrate and platform (8087)
task platform:e2e       # end-to-end tests against the stack

# the event test needs NATS on the host
task docker:forward
NATS_URL=nats://127.0.0.1:14222 task platform:e2e
task docker:forward:stop
```

On an existing MySQL volume, `task docker:mysql:init` creates `platform_db` and its user. Recreate the mysql container first (`docker compose --profile backend up -d mysql`) so it gets `PLATFORM_DB_PASSWORD`.
