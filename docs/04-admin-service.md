# 04 Admin service (admin)

English | [繁體中文](04-admin-service.zh-TW.md)

Provides the API for the admin web: the admins' own account system, member management, wallet adjustments, bet queries and live monitoring. admin **never accesses** the auth, game or platform databases directly; it uses their internal APIs and NATS events.

## Admin accounts and permissions

- Fully separate from players: its own `admin_users` table and its own JWT key (`aud: admin`).
- **TOTP is mandatory**: the first login must enroll TOTP, and every login after that requires a code.
- The first super admin is created by migrate from the environment variables `ADMIN_BOOTSTRAP_EMAIL` and `ADMIN_BOOTSTRAP_PASSWORD`.

### Roles (RBAC)

| Permission | super_admin | finance | operator | viewer |
|---|:-:|:-:|:-:|:-:|
| View dashboard, members, bets, ledger, orders | ✓ | ✓ | ✓ | ✓ |
| Ban/unban, kick | ✓ | | ✓ | |
| Wallet correction (≤ 100,000 credits per entry) | ✓ | | ✓ | |
| Wallet correction (no limit) | ✓ | | | |
| Bonus (≤ 100,000 credits per entry) | ✓ | ✓ | | |
| Bonus (no limit) | ✓ | | | |
| Revenue and payment reports, reconciliation, CSV export | ✓ | ✓ | | |
| Game settings (bet options, maintenance mode) | ✓ | | | |
| Game catalog and announcements | ✓ | | ✓ | |
| Manage admin accounts, view audit logs | ✓ | | | |

The **finance** role, bonuses and the reports come in phase 5 ([12-accounting.md](12-accounting.md#roles)).

## Features and data sources

| Feature | Data source |
|---|---|
| Member list/details, ban/unban | auth `/internal/v1/users*` |
| Wallet balance, credit/debit | platform `/internal/v1/wallets*` |
| Ledger and bet queries | platform `/internal/v1/ledger`, game `/internal/v1/rounds` |
| Game catalog, announcements | platform `/internal/v1/games*`, `/internal/v1/announcements*` |
| Top-up orders | payment `/internal/v1/orders` (added in phase 5) |
| Online players, kick | game `/internal/v1/players*` |
| Live monitoring | NATS `game.round.settled`, `platform.wallet.changed` |
| Revenue and payment reports, reconciliation | platform and payment `/internal/v1/reports/*`, payment `/internal/v1/reconciliations*` ([12-accounting.md](12-accounting.md)) |
| Audit logs | admin's own `audit_logs` |

Every write (ban, wallet adjustment, settings change, admin account change) is written to `audit_logs`: who, what, target, before/after values, reason, IP and time.

## Live monitoring

```mermaid
flowchart LR
    game["game"] -- outbox --> nats[["NATS<br/>game.round.settled"]]
    nats --> mon["admin<br/>monitor subscriber"]
    mon -- "per-minute statistics" --> redis[("Redis<br/>admin:stat:{yyyymmddHHMM} → bet/win/rounds<br/>admin:stat:players:{yyyymmdd} → HyperLogLog")]
    mon -- "big wins (win ≥ total bet × 50) to the live feed" --> hub["admin realtime hub"]
    hub -- WS --> dash["React dashboard"]
```

The dashboard shows:

- Online players
- Today's total bets, total wins, GGR (bets − wins), actual RTP, rounds, active players
- Per-minute bets/wins over the last 60 minutes
- Live bet feed and big win feed

admin can run with multiple replicas: each replica subscribes to NATS and writes the same Redis statistics (deduplicated by round_id), and pushes reach every node through the realtime framework's broker.

## API (prefix `/api/admin/v1`)

| Area | Method | Path |
|---|---|---|
| Auth | POST | `/auth/login`, `/auth/login/mfa`, `/auth/totp/setup`, `/auth/totp/enable`, `/auth/refresh`, `/auth/logout` |
| Self | GET | `/me` |
| Dashboard | GET | `/dashboard/summary`, `/dashboard/timeseries` |
| Members | GET | `/members`, `/members/:id` |
| | PUT | `/members/:id/status` |
| | POST | `/members/:id/kick` |
| Wallet | GET | `/members/:id/wallet` |
| | POST | `/members/:id/wallet/adjust` |
| Queries | GET | `/ledger`, `/rounds`, `/rounds/:id`, `/payments` |
| Reports | GET | `/reports/revenue`, `/reports/games`, `/reports/players`, `/reports/payments` |
| Reconciliation | GET/POST | `/reconciliations`, `/reconciliations/:id/items`, `/reconciliations/items/:id/resolve` |
| Settings | GET/PUT | `/settings` |
| Admins | GET/POST/PUT | `/admins`, `/admins/:id` |
| Audit | GET | `/audit-logs` |

WebSocket (`/ws`): Hello carries the admin token; the server then pushes `DashboardTick` (statistics every second), `RoundFeed` (bet feed) and `BigWin`.

## Tables (admin_db)

| Table | Main columns |
|---|---|
| `admin_users` | id, email, password_hash, name, role, totp_secret_enc, totp_enabled, status, token_version, last_login_at, created_at |
| `admin_refresh_tokens` | Same design as auth's refresh_tokens |
| `audit_logs` | id, admin_id, action, target_type, target_id, before (JSON), after (JSON), reason, ip, created_at |
