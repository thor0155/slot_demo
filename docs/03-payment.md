# 03 Payments (virtual credit top-ups)

English | [繁體中文](03-payment.zh-TW.md)

> This project **does not handle real money**. The payment module is behind an interface and currently implements only a `mock` provider. The flow follows real payment providers (create order → redirect to the payment page → asynchronous callback → verify the signature → credit idempotently); sandbox implementations of other providers can be added later.

The payment module lives in the **game service**, because crediting must happen in the same transaction as the wallet.

> **Migrating (roadmap 3.5).** Payments are moving to their own **payment service** (port 8086, database `payment_db`). It runs alongside game's payment endpoints until they are removed in the next step, when this page is rewritten. What changes:
>
> - Endpoints move to `/api/payment/v1`: `GET /packs`, `POST /orders`, `GET /orders`, `GET /orders/:id`. The mock provider moves to `/api/payment/v1/mock/checkout/:id` and `/api/payment/v1/mock/notify`.
> - Crediting can no longer share the wallet's transaction. The callback marks the order `paid` and is acknowledged. The payment service then calls game's `POST /internal/v1/wallets/:uid/deposit`, which is idempotent on the order ID, and marks the order `credited`.
> - Statuses: `pending → paid → credited`, or `failed` / `expired`.
> - If game cannot be reached, the order stays `paid` and the `payment-credit-worker` retries it. The wait starts at 1s and doubles, up to 5 minutes. The attempt count and last error are stored on the order.

## Top-up packs

Defined in configuration, for example:

| Pack | Price (simulated TWD) | Credits |
|---|---|---|
| `pack_100` | 100 | 1,000 |
| `pack_500` | 500 | 5,500 |
| `pack_1000` | 1,000 | 12,000 |

## Flow

```mermaid
sequenceDiagram
    participant C as Cocos client
    participant G as game (payments)
    participant P as Mock payment page (served by game)
    C->>G: POST /payments {pack}
    G->>G: create payment_orders (pending)
    G-->>C: {order_id, pay_url}
    C->>P: window.open(pay_url)
    P->>P: shows the order, [Pay] [Fail]
    P->>G: POST /payments/mock/notify (server-side simulated provider callback, HMAC signed)
    G->>G: 1. verify the signature and amount
    rect rgba(128, 128, 128, 0.12)
        Note over G: 2. one transaction
        G->>G: order FOR UPDATE, pending → paid
        G->>G: wallet deposit entry (idempotency = order_id)
    end
    G-->>P: 3. respond 1|OK
    G-->>C: WS BalanceUpdate
    opt polling fallback
        C->>G: GET /payments/:id
    end
```

## Key design points

| Point | Approach |
|---|---|
| Signature | Callback parameters sorted by key and signed with HMAC-SHA256 (provider secret); a bad signature is rejected outright |
| Amount check | The callback amount must equal the order amount |
| Idempotency | Only `pending → paid/failed` transitions are allowed; a repeated callback returns `1|OK` without crediting again |
| Consistency | Order status and wallet credit are in the same MySQL transaction |
| Expiry | Orders unpaid after 30 minutes are marked `expired` by a background job |
| Don't trust the client | The client's "payment finished" only triggers a query; crediting happens only on the server-side callback |
| Checkout link | `pay_url` carries `t`, an HMAC of the order ID: without it the checkout page answers 403, so nobody can pay or fail another player's order by guessing IDs |
| Notify answers | `1|OK` when accepted (including repeats); `0|<code>` with 403 for a bad signature, 400 for bad fields or an amount mismatch, 404 for an unknown order, 500 for an internal error (the provider should retry). Any other error code gets the same HTTP status as in the player API |

## Provider interface

```go
type Provider interface {
    Name() string
    // Create a payment and return the URL the user is redirected to.
    CreatePayment(ctx context.Context, order *Order) (payURL string, err error)
    // Parse and verify a callback: order number, amount, success or not.
    ParseNotify(r *http.Request) (*Notify, error)
    // Body to return to the provider when a callback is accepted.
    AckBody() string
}
```

## API (prefix `/api/game/v1`)

| Method | Path | Description |
|---|---|---|
| GET | `/payments/packs` | Top-up packs |
| POST | `/payments` | Create an order (player token required) |
| GET | `/payments/:id` | Order status |
| GET | `/payments` | My top-up history |
| GET | `/payments/mock/checkout/:id?t=…` | Mock payment page (HTML) with [Pay] / [Fail] |
| POST | `/payments/mock/checkout/:id` | The page's buttons: the mock provider signs a callback and delivers it through the same verification as `/notify`, then redirects back to the page |
| POST | `/payments/mock/notify` | Mock callback (simulates the provider's server calling us); form fields order_id, amount, status (success/fail), trade_no, sig |

Pack credits and order credits in the API are in cents, like every amount; `price` / `amount` are in (simulated) TWD. Creating orders is limited to 10 per player per minute; the mock pages to 60 per IP per minute.

## Table `payment_orders` (game_db)

id, user_id, pack_code, amount (price), credits (in cents), status (pending/paid/failed/expired), provider, provider_trade_no, paid_at, created_at, updated_at.
