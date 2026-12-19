# 12 Accounting and reports (phase 5)

English | [繁體中文](12-accounting.zh-TW.md)

> **Phase 5.** platform's gaming reports (5.3), payment's cash reports and reconciliation (5.4) and admin's finance pages (5.5) are built. Top-ups stay simulated: the only provider is `mock`, so anyone can top up and play without paying real money ([03-payment.md](03-payment.md)).

The books answer three questions:

1. How much did players bet and win, and what did the house keep (by day, month and year, by game)?
2. How much money came in through top-ups?
3. Do the provider, payment and platform agree on every top-up?

Each service reports on the money it owns, and admin only shows the reports:

| Service | Owns | Reports |
|---|---|---|
| **platform** | Credits: wallet ledger, rounds, bonuses | Daily bets, wins, GGR, bonuses, NGR, by game and by player |
| **payment** | (Simulated) real money: top-up orders, the provider | Daily cash-in by pack and provider; reconciliation with the provider and with platform |
| **admin** | Nothing | Pages and CSV export over both internal report APIs, limited by role |

This is how game distribution platforms split it. The wallet owner (the PAM) keeps the gaming books, and the cashier keeps the money books. The back office never computes figures from another service's tables. admin has no access to those databases anyway ([00-overview.md](00-overview.md)).

```mermaid
flowchart LR
    ledger[("platform_db<br/>wallet_ledger")] -- aggregate --> pr[("platform_db<br/>report tables")]
    orders[("payment_db<br/>payment_orders")] -- aggregate --> payr[("payment_db<br/>report tables")]
    provider["mock provider<br/>daily statement"] -- reconcile --> recon[("payment_db<br/>recon runs and items")]
    orders -- reconcile --> recon
    pr -- "deposits by order" --> recon
    pr -- "gRPC ReportService" --> admin["admin"]
    payr -- "gRPC ReportService" --> admin
    recon -- "gRPC ReconciliationService" --> admin
    admin --> web["admin web<br/>revenue, payments, reconciliation"]
```

## Measures

Amounts are int64 cents, as everywhere ([07-protocol.md](07-protocol.md)). Cash amounts in payment are simulated TWD.

| Measure | Definition | From |
|---|---|---|
| Bets | `bet` entries minus `bet_rollback` entries (the stake that stood) | platform ledger |
| Wins | `payout` entries, free spin wins included (they come from the game's math) | platform ledger |
| **GGR** | Bets − Wins | |
| RTP | Wins ÷ Bets | |
| Bonuses | `signup_bonus` and the new `bonus` entry (credits the operator gives away) | platform ledger |
| **NGR** | GGR − Bonuses | |
| Adjustments | `admin_adjust` entries: corrections, shown apart and not in NGR | platform ledger |
| Deposits (credits) | `deposit` entries | platform ledger |
| Rounds | Rounds opened that day (`rounds.created_at`), so a round over midnight counts once | platform `rounds` |
| Active players | Distinct players with a round opened that day, or in the period (rows of `report_player_daily` with `rounds > 0`) | platform `rounds` |
| Cash-in | Amount of orders paid, by the day they were paid | payment orders |
| Orders | Created, paid, credited, failed and expired | payment orders |

- **Bonus or correction.** Until 5.3 every manual credit was `admin_adjust`. Now they are split:
  - Admin's adjust form asks whether a change is a bonus or a correction.
  - Platform's adjust call takes `kind: bonus | correction` (required). A bonus is positive only and writes a `bonus` entry; a correction writes `admin_adjust`, credit or debit.
  - Only bonuses lower NGR.
- **By entry time.** A figure belongs to the day its ledger entry was written, not the day its round started. A round over midnight splits its bet and win across two days, the way wallet-based books work.
- **Reporting day.** A day runs from midnight to midnight in `REPORT_TIMEZONE` (default `Asia/Taipei`). Timestamps stay in UTC.
- **Months and years.** Amounts and rounds are sums of days, so they always match the daily rows. Active players are not: one player on 30 days is one player in the month. A day, month or year counts distinct `user_id`s in `report_player_daily` with `rounds > 0` over its days. A row with only a win or a rollback (a round opened the day before) does not make the player active again.
- **Not counted.** Withdrawals (there are none: credits cannot be cashed out), taxes, provider fees and currencies other than credits.

## platform: gaming reports

### Aggregation

The ledger is append-only and every entry carries its type, amount and round. Report rows are therefore rebuilt from it, not counted from events:

- **Rebuild a day.** A worker recomputes a day from the ledger and replaces that day's report rows in one transaction. Running it twice gives the same rows, so retries and several replicas are harmless. The transaction first locks the day's row in `report_days` (`SELECT ... FOR UPDATE`, inserted as `open` if missing), so two replicas never rebuild the same day at once. Unlike a named lock, the row lock is released with the transaction and needs no connection of its own.
- **When it runs.** At start and then every `PLATFORM_REPORT_INTERVAL` (default 5 minutes), for today and yesterday, so entries written around midnight land in the right day. Today's figures in the reports can therefore be up to 5 minutes old. The live dashboard is the real-time view ([04-admin-service.md](04-admin-service.md#live-monitoring)), but it counts from events, so its figures can differ slightly.
- **Closed days.** One hour after a day ends (`PLATFORM_REPORT_CLOSE_AFTER`), the next rebuild marks it `closed` in `report_days`. Closed days are not rebuilt by the worker, so the books for a past day stop changing.
- **Catching up.** The stack can be down for days, as a local demo often is. Each pass therefore also rebuilds and closes every day before yesterday that is still `open`, and every missing day from the last one in `report_days` up to yesterday. A day is never closed without a rebuild after its end.
- **First run.** With no `report_days` yet, the worker starts at the day of the earliest ledger entry (today on an empty ledger) and builds every day from there.
- **Rebuild a range.** `RebuildReport {from, to}` rebuilds closed days too, after a fix or a restore, or to see today's figures without waiting for the next pass. A day after today is refused. Rebuilding a closed day writes a line to the log with the old and new totals.
- **Game on the entry.** The ledger has a `game_code` column (empty for entries without a round), written by every round entry. The migration filled it for older entries from `ref_id` (`{game}:{round_id}`), so the rebuild needs no join with `rounds` for the amounts. Rounds are counted from `rounds`, by `created_at` (indexed).

Phase 4.6.4 adds providers to the catalog. The report rows keep `game_code`, and the report API also groups by provider: per-provider GGR is what a platform's revenue share with each provider is billed on.

### Tables (platform_db)

| Table | Grain and columns |
|---|---|
| `report_days` | `day` (PK), `status` (`open` / `closed`), `rebuilt_at`, `new_wallets`, totals of the day for a quick check (`bets`, `wins`, `rounds`, `players`) |
| `report_player_daily` | `day`, `user_id`, `game_code`: `bets`, `wins`, `rollbacks` (by entry time), `rounds` (opened that day). Unique on the three keys; a row exists when the player had an entry or a round that day. Game totals and active players come from this table |
| `report_wallet_daily` | `day`, `type` (every ledger entry type): `entries`, `amount`. Bonuses, adjustments and deposits come from here |

### Internal report API

For admin and payment: platform's gRPC `slotdemo.platform.v1.ReportService` ([proto](../app/backend/proto/slotdemo/platform/v1/report.proto)), with the internal token. `from` and `to` are reporting days (`YYYY-MM-DD`, both included); a malformed, reversed or too long range is `InvalidArgument`. Until 7.5b the same calls are also served over HTTP at the paths given.

| RPC (HTTP path) | Answer |
|---|---|
| `GetSummary` (`/internal/v1/reports/summary?from&to&group=day\|month\|year`) | One row per period: `bets`, `wins`, `ggr`, `rtp`, `bonuses`, `ngr`, `adjustments`, `deposits`, `rounds`, `players`, `new_wallets`, `closed` |
| `GetGameFigures` (`/internal/v1/reports/games?from&to&group`) | One row per game (per provider after 4.6.4) with the same gaming measures, over the whole range. `group` (`day`, `month` or `year`) is that of the summary it goes with and only sets the range's limit |
| `GetTopPlayers` (`/internal/v1/reports/players?from&to&sort=ggr\|bets\|wins&limit`) | Top players for the range: `user_id`, `bets`, `wins`, `ggr`, `rounds`. `limit` ≤ 100 |
| `ListDeposits` (`/internal/v1/reports/deposits?from&to&after&limit`) | The `deposit` entries of those days in ledger order, a page at a time: `{deposits: [{order_id, user_id, amount, ledger_id, created_at}], next_after}`. `limit` ≤ 1000 (default 500); pass `next_after` as `after` for the next page, until it is empty (0 over gRPC). Paged by ledger ID, not offset, so no entry is seen twice. On closed days (over for `PLATFORM_REPORT_CLOSE_AFTER`) none is skipped either. A day not yet closed, even one just past midnight, can miss an entry that commits after a later ID was read: IDs are given at insert, not at commit. Used by payment's reconciliation, which checks a day after it closes (its look at the next day is only to match records across midnight) |
| `RebuildReport` (`POST /internal/v1/reports/rebuild`) | `{from, to}`: rebuild those days now, closed ones too. Answers each day's `day`, `status` and totals |

`group` defaults to `day`, `sort` to `ggr` and `limit` to 20. A range is limited to 400 days by day, 36 months by month and 10 years by year.

## payment: cash reports and reconciliation

### Cash report

Rebuilt the same way, from `payment_orders`: at start and every `PAYMENT_REPORT_INTERVAL` (5 minutes), in the same reporting timezone. payment keeps its own `report_days`, and closes days, catches up missed ones and starts at its first order's day the same way (the day logic is shared, `pkg/reportday`). Orders expire within their TTL (30 minutes), so every order created on a day has its outcome by the time the day closes.

| Table | Grain and columns |
|---|---|
| `report_days` | `day` (PK), `status` (`open` / `closed`), `rebuilt_at`, totals of the day (`created`, `paid`, `paid_amount`, `credited`, `credited_credits`) |
| `report_payment_daily` | `day`, `provider`, `pack_code`: `created`, `paid`, `paid_amount`, `credited`, `credited_credits`, `failed`, `expired`. Created, failed and expired orders go to the day they were created; paid figures to the day they were paid; credited figures to the day they were credited |

### Reconciliation

Money is checked across both boundaries it crosses:

| Run | Compares | Key | Issues found |
|---|---|---|---|
| `provider` | The provider's paid trades against our paid orders | trade number | `not_paid_here`: charged by the provider, no paid order here (callback lost, or a wrong amount); `not_on_statement`: paid here, not on the statement; `amount_differs` |
| `platform` | Our `credited` orders against platform's deposits | order ID | `no_deposit`: credited here, no deposit; `no_credited_order`: a deposit with no credited order; `credits_differ`; `not_credited`: an order still `paid` an hour after it was paid |

- **Matching across midnight.** A payment crosses midnight easily: platform writes the deposit at 23:59:59.95 and payment marks the order credited at 00:00:00.1. Each side's records are therefore matched by key, not by day:
  - A run for day D takes the records of D on each side and looks each key up on the other side over D−1 to D+1.
  - A record found on an adjacent day is a match, not an issue. Each pair is checked once, in the run for the earlier of its two days.
  - The provider's charge time and our `paid_at` are matched the same way; so are our `credited_at` and the deposit's time.
- **Provider statement.** The `Provider` interface has `Statement(ctx, from, to) ([]StatementLine, error)`: the trades of a span, each with the trade number, the order ID, the amount, the status and the time. A run asks for D−1 to D+1 and compares the paid ones.
  - Real providers publish a settlement file each day.
  - The mock provider answers from its own records, `mock_trades`, written when its checkout page charges; not from our orders. This keeps the two sides independent. Its statement endpoint is signed like its order query.
- **Platform deposits.** A run reads platform's deposits of D−1 to D+1 a page at a time (`ListDeposits`). They are complete for D, which platform has closed by the time the run starts.
- **Making mismatches on purpose.** So reconciliation has something to find, the mock checkout page has two more buttons ([03-payment.md](03-payment.md#confirming-with-the-provider)):
  - **Pay, lose the callback**: charged, but no callback arrives. The order stays pending until expiry asks the provider, after its TTL (30 minutes), and then is paid and credited. A run in between reports `not_paid_here`; the next run clears it.
  - **Pay a wrong amount**: charged 1 more than the price. The callback is rejected and the order expires. Runs report `not_paid_here` until an admin resolves it.
- **When it runs.** Each day at `PAYMENT_RECON_AT` (default 01:30 in the reporting timezone), both kinds for the day before. It must not come before both services closed that day (`PAYMENT_REPORT_CLOSE_AFTER`, `PLATFORM_REPORT_CLOSE_AFTER`, 1 hour); payment checks this at start. Days missed while payment was down run when it is back, from the day after the last scheduled run that finished. A new deployment starts with the latest due day, not its whole past. A failed scheduled run is tried again after 10 minutes, and the days after it wait for it, so no day is skipped. An admin can also start a run for any day up to today, as often as needed.
- **One run at a time.** A run of a day and kind holds a unique `running_key` until it finishes, so a second one is `409`. A run left running by a stopped process is failed by the next start, once it is older than twice `PAYMENT_RECON_TIMEOUT` (5 minutes).
- **Issues outlive runs.** An issue is one row per day, kind, issue type and key (trade number or order ID), unique on those four, and a run updates the rows it finds instead of adding new ones:
  - found again while open: it stays open, with the latest values and run.
  - found again after being resolved: it stays resolved. The fix usually leaves the mismatch in place (a manual credit does not make an expired order paid), so finance never has to resolve it twice, nor credit twice.
  - no longer found while open: the run closes it as `cleared`, for example when a late callback finally credited the order. Found again later, it opens again.
  - A failed run changes no issue.
- **Resolving.** An issue stays open until an admin resolves it with a note; a resolved or cleared one cannot be resolved. The fix itself goes through existing tools, for example a manual credit in platform for a charge that never reached the wallet. Refunds and chargebacks are out of scope.

| Table (payment_db) | Columns |
|---|---|
| `recon_runs` | `id`, `day`, `kind` (`provider` / `platform`), `status` (`running` / `done` / `failed`), `matched`, `issues`, `cleared`, `started_by` (`schedule` or the admin), `running_key` (unique, only while running), `error`, `started_at`, `finished_at` |
| `recon_items` | `id`, `day`, `kind`, `issue`, `item_key`, `order_id`, `trade_no`, `ours` (JSON), `theirs` (JSON), `status` (`open` / `resolved` / `cleared`), `first_run_id`, `last_run_id`, `resolved_by`, `resolved_at`, `note`. Unique on `day`, `kind`, `issue`, `item_key` |
| `mock_trades` | The mock provider's own records: `order_id`, `trade_no`, `amount`, `status`, `created_at` (the charge time) |

### Internal API

For admin only: gRPC package `slotdemo.payment.v1` ([proto/slotdemo/payment/v1](../app/backend/proto/slotdemo/payment/v1)), with the internal token. Days are reporting days (`YYYY-MM-DD`); a malformed, reversed or too long range is `InvalidArgument`.

| Service | RPC | Answer |
|---|---|---|
| `ReportService` | `GetPaymentReport` | `{from, to, group, by_pack}`: per period (every period listed), orders `created`, `paid`, `credited`, `failed`, `expired`, `paid_amount` (TWD), `credited_credits` (cents), `closed`. With `by_pack`, one row per period and pack sold in it. Ranges as in platform's report API |
| | `RebuildReport` | `{from, to}`: rebuild those days now, closed ones too; each day's `day`, `status` and totals |
| `OrderService` | `ListOrders` | Every order, filtered by `id`, `user_id`, `status`, `from`, `to` (the admin order list) |
| `ReconciliationService` | `ListRuns` | `{from, to, kind, page}`: runs, newest first |
| | `StartRun` | `{day, kind, operator}`: start a run. Answers the run, `RUNNING`; it goes on in the background. `FailedPrecondition` (`Conflict`) while one for that day and kind is running |
| | `GetRun` | One run, to follow it until `DONE` or `FAILED`; `NotFound` |
| | `ListItems` | `{run_id, status}`: the issues of the run's day and kind as they stand, each with `ours_json` and `theirs_json` (each side's record, empty when it has none) |
| | `ResolveItem` | `{id, note, operator}`: resolve an open issue; `FailedPrecondition` (`Conflict`) if it is not open |

## admin: finance pages

admin calls the two report APIs and keeps nothing but its audit log. Its figures are always the services' figures.

| Page | Contents |
|---|---|
| Revenue | Period picker (day, month or year, and a range); tiles for bets, wins, GGR, RTP, bonuses, NGR and active players; a trend chart; a table by game (by provider after 4.6.4); open days marked "still changing"; CSV export |
| Top players | Range and sort by GGR, bets or wins; each row opens the member's details |
| Payments | Cash-in, credits issued, paid, failed and expired orders by period and by pack; CSV export |
| Reconciliation | Runs by day and kind with matched and issue counts; a run's issues side by side (ours and theirs); start a run; resolve an issue with a note |

- **Tiles.** The figures of the range are the periods' figures summed. Active players cannot be summed (a player of two days is one player), so over several periods the tile shows the most in one period.
- **Still changing.** A period with a day not closed yet is tagged; its figures change at the next report run (every 5 minutes).
- **CSV.** UTF-8 with a byte order mark, so spreadsheets read it as such. Credits are decimals (`1500.00`), cash is whole TWD. A text cell starting with `=`, `+`, `-` or `@` (a nickname, say) gets a leading `'`, so a spreadsheet never runs it as a formula. The export is written to the audit log (`report.export`, the report's name as target, the range and the row count) before the file is sent.
- **A run started here** goes on in payment; the page follows it every second until it is done or failed. It is written to the audit log as `recon.start` (target `recon_run`). Resolving an issue is `recon.resolve` (target `recon_item`, the note as reason). payment keeps who started a run and who resolved an issue (`admin:<id>`) with its own records, so an answer lost on the way still leaves them there; resolving again is a `409`.

### Roles

A **finance** role joins the three in [04-admin-service.md](04-admin-service.md#roles-rbac), which shows it too. Its bonus limit is the operator's adjustment limit; bigger bonuses need a super admin:

| Permission | super_admin | finance | operator | viewer |
|---|:-:|:-:|:-:|:-:|
| Revenue, top players and payment reports, CSV export (`reports.view`) | ✓ | ✓ | | |
| Reconciliation: view, start a run, resolve an issue (`recon.manage`) | ✓ | ✓ | | |
| Give a bonus (≤ 100,000 credits per entry, `wallet.bonus`; an operator's `wallet.adjust` gives one too) | ✓ | ✓ | ✓ | |
| Give a bonus (no limit) | ✓ | | | |
| The live dashboard (today, from events) | ✓ | ✓ | ✓ | ✓ |
| Members, bets, wallets and orders, as now | ✓ | ✓ (view) | ✓ | ✓ (view) |

finance makes no corrections: its adjust form offers a bonus only, and admin refuses a correction from it (`403`). Starting a run, resolving an issue, giving a bonus and every CSV export are written to `audit_logs`.

### Admin API (prefix `/api/admin/v1`)

| Method | Path |
|---|---|
| GET | `/reports/revenue`, `/reports/games`, `/reports/players`, `/reports/payments` (each also `?format=csv`) |
| GET | `/reconciliations?from&to&kind&page&size`, `/reconciliations/:id`, `/reconciliations/:id/items?status` |
| POST | `/reconciliations` `{day, kind}`, `/reconciliations/items/:id/resolve` `{note}` |

## Playing with it

1. Sign up on the platform site, top up a few packs through the mock checkout, and play.
2. Sign in to admin as the first super admin, or as an admin with the finance role, and open the Revenue page: the bets, wins and GGR of today appear within 5 minutes, and the deposits match the packs bought.
3. Pay one order with **Pay, lose the callback** and one with **Pay a wrong amount**, then start a provider reconciliation for today: it lists both charges that never reached the wallet. Half an hour later expiry has credited the first, and the next run clears its issue. Refund or credit the second (a correction) and resolve its issue with a note.

## Tests

- **platform:** unit tests of the measures on a hand-built ledger:
  - rollbacks, free spins, a round over midnight, bonus against correction, the reporting timezone.
  - A rebuild run twice gives the same rows.
  - Closed days are left alone by the worker and changed by a rebuild of the range.
  - After the worker was stopped for more than a day, the next pass rebuilds and closes the days in between.
  - A player whose only entry of a day is the win of a round opened the day before is not active that day.
- **payment:** unit tests against MySQL:
  - the cash report by day, month and pack, with orders paid and credited across midnight; closed days kept; catching up after a stop.
  - reconciliation against a made-up statement and made-up platform deposits: one case for each issue, a payment over midnight that is a match counted once, a resolved issue that stays resolved, an issue that clears and opens again, a failed run that changes nothing, one run of a day and kind at a time, stale runs, and the schedule's due days.
  - the shared day logic (`pkg/reportday`): days in the timezone, closing, due days, ranges.
- **e2e:**
  - Play rounds and pay orders on the stack, rebuild today, and check the summary against the ledger and the orders.
  - The two mock checkout buttons produce the expected reconciliation issues; one resolved stays resolved; a credited order matches its deposit.
- **admin:**
  - unit: the roles and permissions; CSV values (decimals, formula-looking text quoted).
  - e2e: a viewer and an operator get `403` on every report and reconciliation call; finance gives a bonus within the limit but no correction; the reports by day and month, a top player with the member's email, the cash report by pack; CSV files and their audit entries; a run started from admin, followed until done, and a `pay_wrong` charge resolved once (a second resolve is `409`), each in the audit log.
- **admin web:**
  - unit: the menu and pages by role; the revenue tiles; a CSV download with the token; a run followed until done; an issue resolved with a note; a run already under way; finance's bonus-only form.
  - UI (Playwright): a round and a wrong charge on the stack; the revenue page (today still changing, the game, the CSV file, by month), top players, payments by pack; a provider run of today started from the page, and the wrong charge resolved.

## Not in this phase

- Real payment providers, refunds and chargebacks.
- Withdrawals and player cash-out, and so cash-out reconciliation.
- Taxes, invoices and revenue share billing with providers (the per-provider GGR it would use is reported).
- A data warehouse or BI tool: the daily tables are small enough to serve directly.
