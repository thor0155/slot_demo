# 03 Payment service (virtual credit top-ups)

English | [繁體中文](03-payment.zh-TW.md)

> This project **does not handle real money**. Providers sit behind an interface, and only a `mock` provider is implemented. The flow follows real payment providers (create order → redirect to the payment page → asynchronous callback → verify the signature → credit idempotently). Sandbox implementations of other providers can be added later.

The **payment service** (port 8086, database `payment_db`) owns top-up orders and talks to the provider. It does not own the wallet: platform is the wallet's sole writer, so a paid order is credited through platform's internal deposit API (game until phase 4.5.2). That call crosses services and cannot share a transaction with the order. The order therefore records the payment first, and crediting is retried until platform confirms it. Platform's deposit is idempotent on the order ID, so a retry never credits twice.

## Top-up packs

Defined in configuration, for example:

| Pack | Price (simulated TWD) | Credits |
|---|---|---|
| `pack_100` | 100 | 1,000 |
| `pack_500` | 500 | 5,500 |
| `pack_1000` | 1,000 | 12,000 |

## Order statuses

```mermaid
stateDiagram-v2
    [*] --> pending: POST /orders
    pending --> paid: success callback
    pending --> failed: fail callback
    pending --> expired: unpaid after 30 minutes
    paid --> credited: platform deposit succeeded
    paid --> paid: platform unreachable, retry with backoff
    credited --> [*]
    failed --> [*]
    expired --> [*]
```

Only `pending` orders react to callbacks. A callback for any other status is acknowledged and changes nothing.

## Flow

```mermaid
sequenceDiagram
    participant C as Cocos client
    participant Pay as payment
    participant P as Mock payment page (served by payment)
    participant G as platform
    C->>Pay: POST /api/payment/v1/orders {pack}
    Pay->>Pay: create payment_orders (pending)
    Pay-->>C: {id, pay_url}
    C->>P: window.open(pay_url)
    P->>P: shows the order, [Pay] [Fail]
    P->>Pay: POST /mock/notify (simulated provider callback, HMAC signed)
    Pay->>Pay: verify the signature and amount
    rect rgba(128, 128, 128, 0.12)
        Note over Pay: one transaction
        Pay->>Pay: order FOR UPDATE, pending → paid, lease next_credit_at
    end
    Pay->>G: POST /internal/v1/wallets/:uid/deposit (idempotent on payment:{order_id})
    alt platform credited it
        G-->>Pay: 200 ledger entry
        Pay->>Pay: paid → credited
        G-->>C: WS BalanceUpdate (reason deposit)
    else platform unreachable or timed out
        Pay->>Pay: stays paid, credit_attempts + 1, next_credit_at = now + backoff
        Note over Pay,G: payment-credit-worker retries until platform answers
    end
    Pay-->>P: 1|OK (in both cases)
    opt polling fallback
        C->>Pay: GET /api/payment/v1/orders/:id
    end
```

The callback is acknowledged once the order is recorded as `paid`. Crediting is the payment service's job, so the provider never has to retry because platform was down.

## Crediting and retries

| Point | Approach |
|---|---|
| Synchronous attempt | Right after the callback commits, payment calls platform once. The call is detached from the provider's request and bounded by `creditTimeout` (5s) |
| Credit worker | `payment-credit-worker` runs every `creditInterval` (2s). It claims up to 20 due `paid` orders with `FOR UPDATE SKIP LOCKED` and sets their `next_credit_at` to a lease, so other replicas skip them |
| Lease | `2 × creditTimeout + 1s`, longer than one call. The callback takes the same lease, so the worker never credits an order the callback is still crediting |
| Backoff | After the n-th failure the next attempt waits 1s · 2^(n-1), capped at 5 minutes. `credit_attempts` and `credit_error` (last error, 255 bytes) are stored on the order |
| Outcome guards | `credited` and failure records only apply while the order is `paid`, so a late failure never overwrites a credited order |
| Idempotency in platform | Key `payment:{order_id}`. A retry returns the first ledger entry without crediting or pushing again. The same order with another player or amount is 409 |
| Credited in platform, not marked here | The worker retries, platform answers with the first entry, and the order becomes `credited` |
| Expiry | `payment-expiry-worker` marks orders still `pending` after `orderTTL` (30 minutes) as `expired`, once a minute |

## Key design points

| Point | Approach |
|---|---|
| Signature | Callback parameters sorted by key and signed with HMAC-SHA256 (provider secret). A bad signature is rejected outright |
| Amount check | The callback amount must equal the order amount |
| Don't trust the client | The client's "payment finished" only triggers a query. Only the server-side callback marks an order paid |
| Checkout link | `pay_url` carries `t`, an HMAC of the order ID. Without it the checkout page answers 403, so nobody can pay or fail another player's order by guessing IDs |
| Notify answers | `1|OK` when accepted, including repeats and when crediting is still pending. `0|<code>` with 403 for a bad signature, 400 for bad fields or an amount mismatch, 404 for an unknown order, 500 for an internal error (the provider should retry). Any other error code gets the same HTTP status as in the player API |
| Service boundary | payment has its own database and DB user and never touches another service's database. The wallet changes only through platform's `/internal/v1` API with `X-Internal-Token` |

## Provider interface

```go
type Provider interface {
    Name() string
    // CreatePayment returns the URL the player is sent to.
    CreatePayment(ctx context.Context, order *entity.PaymentOrder) (payURL string, err error)
    // ParseNotify parses and verifies a provider callback.
    ParseNotify(r *http.Request) (*Notify, error)
    // AckBody is returned to the provider when a callback is accepted.
    AckBody() string
}
```

## API (prefix `/api/payment/v1`)

| Method | Path | Description |
|---|---|---|
| GET | `/packs` | Top-up packs (player token required) |
| POST | `/orders` | Create an order, answers 201 with `pay_url` (player token required) |
| GET | `/orders/:id` | Order status. Other players' orders are 404 |
| GET | `/orders` | My top-up history, newest first, paged |
| GET | `/mock/checkout/:id?t=…` | Mock payment page (HTML) with [Pay] / [Fail] |
| POST | `/mock/checkout/:id` | The page's buttons: the mock provider signs a callback and delivers it through the same verification as `/mock/notify`, then redirects back to the page |
| POST | `/mock/notify` | Mock callback (simulates the provider's server calling us). Form fields order_id, amount, status (success/fail), trade_no, sig |

Order views carry `id`, `pack_code`, `amount`, `credits`, `status`, `provider`, `pay_url` (only when created), `paid_at`, `credited_at` and `created_at`. Pack and order credits are in cents, like every amount; `price` / `amount` are in (simulated) TWD. Creating orders is limited to 10 per player per minute, and the mock pages to 60 per IP per minute.

## Configuration

| Setting | Env | Default |
|---|---|---|
| `publicBaseURL` | `PAYMENT_PUBLIC_BASE_URL` | `http://localhost:8086` (where browsers reach the checkout page) |
| `platformInternalURL` | `PLATFORM_INTERNAL_URL` | `http://platform:8080` |
| `orderTTL` | `PAYMENT_ORDER_TTL` | `30m` |
| `creditInterval` | `PAYMENT_CREDIT_INTERVAL` | `2s` |
| `creditTimeout` | `PAYMENT_CREDIT_TIMEOUT` | `5s` |
| `mockSecretFile` | `PAYMENT_MOCK_SECRET_FILE` | `/secrets/payment-mock.key` |
| `internalTokenFile` | `INTERNAL_TOKEN_FILE` | `/secrets/internal.token` (sent to platform) |

## Table `payment_orders` (payment_db)

id, user_id, pack_code, amount (price), credits (in cents), status (pending/paid/credited/failed/expired), provider, provider_trade_no, paid_at, credited_at, credit_attempts, next_credit_at, credit_error, created_at, updated_at.

Before phase 3.5 game sold packs itself. Those orders were not migrated: game's migration `202612100000` drops its `payment_orders`. Their deposits are in game's former wallet ledger, archived in phase 4.5.2 as `wallet_ledger_legacy_202612` (balances were not carried over to platform).

## Reports and reconciliation (phase 5)

Phase 5 adds a daily cash report (orders and cash-in by pack and provider) and two reconciliation runs:

- **provider:** the provider's daily statement against our orders. The mock provider keeps its own charges for this, and its checkout page gets buttons that lose the callback or pay a wrong amount, so there is something to find.
- **platform:** our credited orders against platform's deposits.

Admin shows both. See [12-accounting.md](12-accounting.md#payment-cash-reports-and-reconciliation).

## Tests

- Unit: the platform client (token, path, body, error handling), backoff, and the crediting state machine against MySQL in testcontainers (skipped with `-short` or without Docker): retry scheduling, crediting once, settled orders never credited, failure records never overwriting a credited order, leases and `SKIP LOCKED`, expiry.
- End-to-end: `task payment:e2e` against a running stack: packs, order creation and validation, the checkout token, paying through the checkout page (platform balance and deposit ledger entry), forged, mismatched, unknown and repeated callbacks, failed payments, order privacy.
