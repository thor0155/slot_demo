# 04 Admin service (admin)

English | [繁體中文](04-admin-service.zh-TW.md)

Provides the API for the admin web: the admins' own account system, member management, wallet adjustments, bet queries and live monitoring. admin **never accesses** the auth or game databases directly; it uses their internal APIs and NATS events.

## Admin accounts and permissions

- Fully separate from players: its own `admin_users` table and its own JWT key (`aud: admin`).
- **TOTP is mandatory**: the first login must enroll TOTP, and every login after that requires a code.
- The first super admin is created by migrate from the environment variables `ADMIN_BOOTSTRAP_EMAIL` and `ADMIN_BOOTSTRAP_PASSWORD`.

### Roles (RBAC)

| Permission | super_admin | operator | viewer |
|---|:-:|:-:|:-:|
| View dashboard, members, bets, ledger, orders | ✓ | ✓ | ✓ |
| Ban/unban, kick | ✓ | ✓ | |
| Wallet adjustment (≤ 100,000 credits per entry) | ✓ | ✓ | |
| Wallet adjustment (no limit) | ✓ | | |
| Game settings (bet options, maintenance mode) | ✓ | | |
| Manage admin accounts, view audit logs | ✓ | | |

## Features and data sources

| Feature | Data source |
|---|---|
| Member list/details, ban/unban | auth `/internal/v1/users*` |
| Wallet balance, credit/debit | game `/internal/v1/wallets*` |
| Ledger and bet queries | game `/internal/v1/ledger`, `/internal/v1/rounds` |
| Top-up orders | game `/internal/v1/payments` |
| Online players, kick | game `/internal/v1/players*` |
| Live monitoring | NATS `game.round.settled`, `game.wallet.changed` |
| Audit logs | admin's own `audit_logs` |

Every write (ban, wallet adjustment, settings change, admin account change) is written to `audit_logs`: who, what, target, before/after values, reason, IP and time.

## Live monitoring

```
game ──outbox──► NATS game.round.settled ──► admin (monitor subscriber)
                                              │ 1. update per-minute statistics in Redis
                                              │    admin:stat:{yyyymmddHHMM} → bet/win/rounds
                                              │    admin:stat:players:{yyyymmdd} → HyperLogLog
                                              │ 2. big wins (win ≥ total bet × 50) go to the live feed
                                              ▼
                                   admin realtime hub ──WS──► React dashboard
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
