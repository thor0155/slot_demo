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
    pending --> paid: callback confirmed by a query
    pending --> failed: callback confirmed by a query
    pending --> paid: expiry query finds it paid
    pending --> expired: unpaid after 30 minutes, the provider has no charge
    expired --> paid: late payment confirmed by a query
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
    Pay->>Pay: lock deposit_limits, check limits, create payment_orders (pending)
    Pay-->>C: {id, pay_url}
    C->>P: window.open(pay_url)
    P->>P: shows the order, [Pay] [Fail]
    P->>Pay: POST /mock/notify (simulated provider callback, HMAC signed)
    Pay->>Pay: verify the signature and amount
    Pay->>P: POST /mock/query {order_id, nonce, sig} (ask the provider)
    P-->>Pay: {order_id, nonce, status, amount, trade_no, sig}
    Pay->>Pay: the answer must match the callback
    rect rgba(128, 128, 128, 0.12)
        Note over Pay: one transaction
        Pay->>Pay: order FOR UPDATE, pending → paid, lease next_credit_at
    end
    Pay->>G: gRPC WalletService.Deposit (idempotent on payment:{order_id})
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

## Confirming with the provider

A valid signature only proves the callback was signed with our key. Before a pending order changes, payment also **asks the provider** about it, as real providers expect (their order query API), and acts only on what the provider says:

| Point | Approach |
|---|---|
| Query | `Provider.Query(order)` sends a signed request with a fresh nonce. The answer must be signed and echo the order ID and the nonce, so it cannot be replayed or belong to another order |
| Callback confirmed | The provider's status, amount and trade number must equal the callback's. Then the order is settled as paid or failed |
| Callback not confirmed | Logged as a warning ("callback not confirmed by the provider") and answered `0|InvalidRequest` with 400; the order stays pending |
| Provider unreachable | `0|ProviderUnavailable` with 503 (bounded by `queryTimeout`). The provider retries its callback, and expiry asks again later |
| Expiry | Before expiring an order, `payment-expiry-worker` asks the provider. Paid or failed charges are settled as if their callback had arrived (a lost callback still credits the player). Orders the provider has no charge for expire, and so do orders it charged another amount for: such a charge never settles the order, so it is left to provider reconciliation. If the provider cannot be asked, the order waits for the next run |
| Late payment | A callback for an `expired` order is queried too. If the provider confirms it was paid (the player paid just as the order expired), the order is paid and credited all the same and a warning is logged: the money was taken. A failed or unconfirmed one leaves it expired |
| Settled orders | Callbacks for orders that are paid, credited or failed are acknowledged without a query |
| Payment window | The provider must not take payment for an order after `orderTTL`, or a charge could land after expiry has been told "none". The mock provider's window is `orderTTL`: its page hides the buttons and refuses a stale page's Pay once the order is no longer pending or the window has passed. Should a late charge's callback be lost as well, provider reconciliation finds it |

The mock provider plays the provider's side inside payment: the checkout page's [Pay] / [Fail] records a charge in `mock_trades` (the first decision stands), then sends the signed callback. Its query and statement endpoints answer from that table. Two more buttons make mismatches on purpose, for reconciliation to find:

- **Pay, lose the callback** charges and sends nothing. The order stays `pending` until expiry asks the provider, then is paid and credited. A provider reconciliation run in between reports the charge, and the next run clears the issue.
- **Pay a wrong amount** charges 1 more than the price; the callback is rejected (amount mismatch) and the order expires. Reconciliation reports the charge until an admin resolves it.

After a decision the page shows the provider's side (status and amount) instead of the buttons.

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
| Expiry | Once a minute, `payment-expiry-worker` takes up to 50 orders still `pending` after `orderTTL` (30 minutes), asks the provider about each one, and settles or expires it (see above) |

## Deposit limits

Every top-up counts against rolling windows: the last 24 hours, 7 days and 30 days. Orders that are `pending`, `paid` or `credited` count, so a player cannot open many orders before paying any of them; failed and expired orders do not.

| Point | Approach |
|---|---|
| Platform limits | `depositLimits` (default 10,000 / 30,000 / 60,000 TWD per 24 h / 7 d / 30 d). They apply to every player |
| Own limits | A player may set a lower limit for any window (`PATCH /limits`, only the windows sent change). The effective limit is the lower of the two; none means the platform's |
| Lowering | Applies immediately and cancels a pending change for that window |
| Raising or removing | Waits `limitIncreaseDelay` (24 h), a cooling-off period. It is shown as pending with its effective time and applied on the next read or order after that. Each window waits on its own: changing one window never cancels or delays another's raise, and asking again for the raise already pending keeps its time. Sending the current value again cancels it |
| Validation | 1 up to the platform's limit for that window, otherwise 400 |
| Refusal | An order that would go over any window is refused with 409 `DepositLimitExceeded`, naming the window, what was used and the limit |
| Concurrency | Creating an order locks the player's `deposit_limits` row (`INSERT … ON DUPLICATE`, then `SELECT … FOR UPDATE`), checks and inserts in one transaction, so parallel orders cannot both slip under the limit |

## Key design points

| Point | Approach |
|---|---|
| Signature | Callback parameters sorted by key and signed with HMAC-SHA256 (provider secret). A bad signature is rejected outright |
| Provider confirmation | A signed callback alone never settles an order: the provider's answer to a query must agree with it ([above](#confirming-with-the-provider)) |
| Amount check | The callback amount must equal the order amount |
| Don't trust the client | The client's "payment finished" only triggers a query. Only the server-side callback marks an order paid |
| Checkout link | `pay_url` carries `t`, an HMAC of the order ID. Without it the checkout page answers 403, so nobody can pay or fail another player's order by guessing IDs |
| Notify answers | `1|OK` when accepted, including repeats and when crediting is still pending. `0|<code>` with 403 for a bad signature, 400 for bad fields, an amount mismatch or a callback the provider does not confirm, 404 for an unknown order, 503 when the provider cannot be asked and 500 for an internal error (the provider should retry both). Any other error code gets the same HTTP status as in the player API |
| Service boundary | payment has its own database and DB user and never touches another service's database. The wallet changes only through platform's internal gRPC API (`slotdemo.platform.v1.WalletService`) with the internal token |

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
    // Query asks the provider about an order: paid, failed or none.
    Query(ctx context.Context, order *entity.PaymentOrder) (*Trade, error)
    // Statement is the provider's record of the trades made in [from, to),
    // for reconciliation. Real providers publish a daily settlement file.
    Statement(ctx context.Context, from, to time.Time) ([]StatementLine, error)
}
```

## API (prefix `/api/payment/v1`)

| Method | Path | Description |
|---|---|---|
| GET | `/packs` | Top-up packs (player token required) |
| POST | `/orders` | Create an order, answers 201 with `pay_url` (player token required) |
| GET | `/orders/:id` | Order status. Other players' orders are 404 |
| GET | `/orders` | My top-up history, newest first, paged |
| GET | `/limits` | My deposit limits per window: platform limit, own limit, effective limit, used, remaining, pending change, and the delay in seconds |
| PATCH | `/limits` | Change my own limits: `{daily, weekly, monthly}`, each a limit or null for none; a window left out is unchanged. An empty body or another key is 400 |
| GET | `/mock/checkout/:id?t=…` | Mock payment page (HTML) with [Pay] / [Fail], and [Pay, lose the callback] / [Pay a wrong amount] |
| POST | `/mock/checkout/:id` | The page's buttons: the mock provider signs a callback and delivers it through the same verification as `/mock/notify`, then redirects back to the page |
| POST | `/mock/notify` | Mock callback (simulates the provider's server calling us). Form fields order_id, amount, status (success/fail), trade_no, sig |
| POST | `/mock/query` | The mock provider's order query (what payment calls back). Signed form order_id, nonce, sig; 403 when unsigned. Answers a signed form with order_id, nonce, status (paid/failed/none), amount, trade_no. Not rate limited |
| POST | `/mock/statement` | The mock provider's statement. Signed form from, to (RFC 3339, at most 4 days apart), nonce, sig; 403 when unsigned. Answers the trades of `[from, to)` as JSON (`trade_no`, `order_id`, `amount`, `status`, `charged_at`), signed over the nonce and the body in `X-Mock-Signature`. Not rate limited |

### Internal API

For admin only: gRPC package `slotdemo.payment.v1` ([proto/slotdemo/payment/v1](../app/backend/proto/slotdemo/payment/v1)) on port 9090 (`go run`: 9086), with the internal token. The Gateway never routes it, and payment serves no `/internal` HTTP route. Conventions in [07-protocol.md](07-protocol.md#internal-grpc-apis).

| Service | RPC | Description |
|---|---|---|
| `OrderService` | `ListOrders` | Every player's orders, newest first, paged. Filters `id`, `user_id`, `status`, and `from` / `to` (`[from, to)` on the creation time). Each order also has `user_id`, `provider_trade_no`, `credit_attempts`, `next_credit_at`, `credit_error` and `updated_at` |
| `ReportService`, `ReconciliationService` | | Cash report and reconciliation ([12-accounting.md](12-accounting.md#internal-api)) |

Order views carry `id`, `pack_code`, `amount`, `credits`, `status`, `provider`, `pay_url` (only when created), `paid_at`, `credited_at` and `created_at`. Pack and order credits are in cents, like every amount; `price` / `amount` are in (simulated) TWD. Creating orders is limited to 10 per player per minute, and the mock pages to 60 per IP per minute.

## Configuration

| Setting | Env | Default |
|---|---|---|
| `publicBaseURL` | `PAYMENT_PUBLIC_BASE_URL` | `http://localhost:8086` (where browsers reach the checkout page) |
| `platformGrpcAddr` | `PLATFORM_GRPC_ADDR` | `platform:9090` (`go run`: `127.0.0.1:9087`) |
| `orderTTL` | `PAYMENT_ORDER_TTL` | `30m` |
| `creditInterval` | `PAYMENT_CREDIT_INTERVAL` | `2s` |
| `creditTimeout` | `PAYMENT_CREDIT_TIMEOUT` | `5s` |
| `mockSecretFile` | `PAYMENT_MOCK_SECRET_FILE` | `/secrets/payment-mock.key` |
| `mockAPIURL` | `PAYMENT_MOCK_API_URL` | `http://localhost:8080` (where payment reaches the mock provider's query API, itself) |
| `queryTimeout` | `PAYMENT_QUERY_TIMEOUT` | `5s` |
| `depositLimits.daily` / `.weekly` / `.monthly` | `PAYMENT_LIMIT_DAILY` / `_WEEKLY` / `_MONTHLY` | `10000` / `30000` / `60000` (TWD) |
| `limitIncreaseDelay` | `PAYMENT_LIMIT_INCREASE_DELAY` | `24h` |
| `reportTimezone` | `REPORT_TIMEZONE` | `Asia/Taipei` (a report day runs midnight to midnight here; platform's too) |
| `reportInterval` | `PAYMENT_REPORT_INTERVAL` | `5m` (how often open report days are rebuilt; compose sets `5s`, so pages and UI tests show new orders soon) |
| `reportCloseAfter` | `PAYMENT_REPORT_CLOSE_AFTER` | `1h` (a report day closes this long after it ends) |
| `reconAt` | `PAYMENT_RECON_AT` | `01:30` (each day, reconcile the day before; not before both sides closed it) |
| `reconTimeout` | `PAYMENT_RECON_TIMEOUT` | `5m` (one run) |
| `internalTokenFile` | `INTERNAL_TOKEN_FILE` | `/secrets/internal.token` (sent to platform, and checked on admin's calls) |

## Tables (payment_db)

- `payment_orders`: id, user_id, pack_code, amount (price), credits (in cents), status (pending/paid/credited/failed/expired), provider, provider_trade_no, paid_at, credited_at, credit_attempts, next_credit_at, credit_error, created_at, updated_at.
- `deposit_limits` (migration `202612200000`): user_id, daily, weekly, monthly (own limits, 0 is none), pending_daily, pending_weekly, pending_monthly (pending raises, NULL is none, 0 removes), pending_daily_at, pending_weekly_at, pending_monthly_at (when each applies), updated_at.
- `mock_trades` (same migration): the mock provider's own charges, order_id, trade_no, amount, status (paid/failed), created_at. A real provider keeps these on its side.
- `report_days`, `report_payment_daily`, `recon_runs`, `recon_items` (migration `202612220000`, which also indexes `paid_at`, `credited_at`, `provider_trade_no` and `mock_trades.created_at`): the cash report and reconciliation ([12-accounting.md](12-accounting.md#payment-cash-reports-and-reconciliation)).

Before phase 3.5 game sold packs itself. Those orders were not migrated: game's migration `202612100000` drops its `payment_orders`. Their deposits are in game's former wallet ledger, archived in phase 4.5.2 as `wallet_ledger_legacy_202612` (balances were not carried over to platform).

## Reports and reconciliation (phase 5.4)

A daily cash report (orders and cash-in by pack and provider) is rebuilt every `PAYMENT_REPORT_INTERVAL` (5 minutes), and two reconciliation runs check each day at `PAYMENT_RECON_AT` (01:30):

- **provider:** the provider's statement against our paid orders, by trade number. The mock provider's `mock_trades` are its statement, and the two odd checkout buttons give it something to find.
- **platform:** our credited orders against platform's deposits, by order ID, and orders still waiting for their credit an hour after they were paid.

Admin shows both (phase 5.5). See [12-accounting.md](12-accounting.md#payment-cash-reports-and-reconciliation).

## Tests

- Unit: the platform client (token, path, body, error handling, paging the deposits), backoff, and the crediting state machine against MySQL in testcontainers (skipped with `-short` or without Docker): retry scheduling, crediting once, settled orders never credited, failure records never overwriting a credited order, leases and `SKIP LOCKED`, callbacks the provider does not confirm or cannot be asked about, expiry querying first (and expiring an order charged another amount), late payments, deposit limits (refusal, own limits and their delay, each window's raise kept apart, validation, five parallel orders of which exactly the allowed ones pass). `internal/handler`: the gRPC servers against a MySQL container: order filters and paging, the cash report and its rebuild, a reconciliation run with its issue resolved, the field rules, the error codes and the internal token.
- End-to-end: `task payment:e2e` against a running stack: packs, order creation and validation, the checkout token, paying through the checkout page (platform balance and deposit ledger entry), forged, unconfirmed, mismatched, unknown and repeated callbacks, the signed query endpoint, failed payments (a stale page's Pay records nothing), deposit limits, order privacy, the cash report, the signed statement, and reconciliation of today with both odd buttons (found, resolved, kept resolved). The internal API is called over gRPC (`PAYMENT_GRPC_ADDR`, 127.0.0.1:9086): the order search, the cash report and reconciliation, outsiders refused and the old HTTP route gone.
