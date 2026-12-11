# 10 Platform service (player account and wallet)

English | [繁體中文](10-platform.zh-TW.md)

The **platform service** (port 8087, database `platform_db`) is the player account management side of the system, the PAM in industry terms. It owns the player's credit wallet and its ledger. Game servers (RGS) keep game logic and round records only: they ask platform to settle each round and never touch the balance themselves. This is the "seamless wallet" model used between casino platforms and game providers.

> **Phase 4.5 is in progress.** In 4.5.1 platform runs alongside the existing services with its own wallet. game and payment still use game's wallet. 4.5.2 moves them over and removes game's wallet, and 4.5.3 moves the lobby, catalog and announcements to platform.

```mermaid
flowchart LR
    client["Cocos client"]
    game["game (RGS)<br/>slot engine, rounds"]
    payment["payment<br/>top-up orders"]
    admin["admin"]
    platform["platform (PAM)<br/>wallet, ledger"]
    db[("MySQL<br/>platform_db")]
    nats(["NATS"])
    client -- "/api/platform/v1/wallet" --> platform
    game -- "settle round" --> platform
    payment -- "deposit" --> platform
    admin -- "adjust" --> platform
    platform --> db
    platform -- "platform.wallet.changed" --> nats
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
| `deposit` | payment, for a paid order | `payment:{order_id}` | `payment`, `{order_id}` |
| `admin_adjust` | admin | `admin:{idempotency_key}` | `admin` |

> Keys must be unique across the whole system, not only within the caller's database. A key built from a per-database sequence (an order's auto-increment ID) collides as soon as that database is reset while the ledger is not. Callers send IDs that stay unique, such as round UUIDs.

## Settling a round

`POST /internal/v1/rounds/settle` with `{user_id, game_code, round_id, bet, win}` debits the bet and credits the win **in one transaction**:

- A round is settled completely or not at all. If the bet cannot be paid, the win is not credited either, and the round is not recorded, so it can be settled later.
- `bet` is 0 for a free spin, which writes only the payout. A round with bet 0 and win 0 writes no ledger entry.
- Every settled round, including an empty one, is recorded in `settled_rounds`, unique on `(game_code, round_id)`, so settlement is idempotent on it. Game retries with the same round ID until it gets an answer. A retry returns the **first** answer: the same entry IDs and the balance right after that settlement, even if the balance has moved since. A retry with another player, bet or win is `409 Conflict`, and when two players race on one round ID, one settles it and the other gets `409`.
- `game_code` is `[a-z0-9-]{1,32}`, `round_id` is `[A-Za-z0-9_-]{1,64}`. The same round ID in another game is another round.

```mermaid
sequenceDiagram
    participant G as game
    participant P as platform
    G->>P: POST /internal/v1/rounds/settle {user_id, game_code, round_id, bet, win}
    rect rgba(128, 128, 128, 0.12)
        Note over P: one transaction
        P->>P: lock wallet
        P->>P: insert settled_rounds, or lock the existing row
        alt already settled
            P->>P: compare with the request (409 if different)
        else new round
            P->>P: bet entry (balance - bet), payout entry (balance + win), update settled_rounds
            P->>P: outbox rows
        end
    end
    P-->>G: {balance, bet_entry_id, win_entry_id}
```

## Events

Each ledger entry writes an outbox row in the same transaction. A worker publishes the rows to NATS every `PLATFORM_OUTBOX_INTERVAL` (default 500 ms), so an event is never lost and is published at least once.

| Subject | Payload |
|---|---|
| `platform.wallet.changed` | `{ledger_id, user_id, type, amount, balance_after, ref_type, ref_id, created_at}` |

In 4.5.2, game subscribes to this subject and pushes deposits and admin adjustments to the player's WebSocket as `BalanceUpdate`. Round settlements need no push, since the spin result already carries the balance.

## API

Player API, with the access token from auth (`Authorization: Bearer`):

| Method | Path | Description |
|---|---|---|
| GET | `/api/platform/v1/wallet` | Balance (creates the wallet with the signup bonus on first use) |
| GET | `/api/platform/v1/wallet/ledger` | Own ledger, newest first. `page`, `size`, `type`, `from`, `to` |

Internal API, for game, payment and admin only (`X-Internal-Token`, never routed by the gateway; a wrong or missing token is `403`):

| Method | Path | Description |
|---|---|---|
| GET | `/internal/v1/wallets/:uid` | A player's balance |
| POST | `/internal/v1/rounds/settle` | Settle a round (above). `user_id` is a string |
| POST | `/internal/v1/wallets/:uid/deposit` | `{order_id, amount, remark}`: credit a paid top-up order |
| POST | `/internal/v1/wallets/:uid/adjust` | `{amount, reason, idempotency_key, operator}`: signed manual adjustment |
| GET | `/internal/v1/ledger` | All ledgers. `user_id`, `type`, `from`, `to`, `page`, `size` |

## Database

`platform_db`, user `platform`:

| Table | Content |
|---|---|
| `wallets` | `user_id` (PK), `balance`, timestamps |
| `wallet_ledger` | `user_id`, `type`, `amount`, `balance_after`, `ref_type`, `ref_id`, `operator`, `remark`, `idempotency_key` (unique), `created_at` |
| `settled_rounds` | One row per settled round: `game_code` + `round_id` (unique), `user_id`, `bet`, `win`, `balance_after`, entry IDs |
| `outbox` | Events waiting to be published |

## Running and testing

```bash
task docker:up          # includes platform-migrate and platform (8087)
task platform:e2e       # end-to-end tests against the stack

# the event test needs NATS on the host
task docker:forward
NATS_URL=nats://127.0.0.1:14222 task platform:e2e
task docker:forward:stop
```

On an existing MySQL volume, `task docker:mysql:init` creates `platform_db` and its user. Recreate the mysql container first (`docker compose --profile app up -d mysql`) so it gets `PLATFORM_DB_PASSWORD`.
