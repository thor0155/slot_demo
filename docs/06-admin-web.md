# 06 Admin web (React)

English | [繁體中文](06-admin-web.zh-TW.md)

The back office used by operators. It calls the admin service API and receives live monitoring data over WebSocket.

## Technology

| Purpose | Technology |
|---|---|
| Framework | React 19 + TypeScript + Vite |
| UI | Ant Design 5 (Table, Form, Layout) |
| Server state | TanStack Query (caching, paging, refetching) |
| Client state | Zustand (login state, live statistics) |
| Routing | React Router |
| Charts | ECharts (echarts-for-react) |
| Realtime | WebSocket + msgpack (protocol definitions shared with the game client) |

## Pages

| Page | Contents | Minimum role |
|---|---|---|
| Login | Email + password → TOTP; the first login guides TOTP enrollment (shows a QR code) | — |
| Dashboard | Online players, today's bets/wins/GGR/RTP, per-minute trend chart, live bet and big win feeds | viewer |
| Members | Search (email/nickname/ID), status filter, paging | viewer |
| Member details | Profile, login history, wallet balance, ledger, bet history, top-up orders; actions: ban/unban, kick, credit/debit | viewer (actions need operator) |
| Bets | Search by player, time, amount range; open a round to see its grid | viewer |
| Ledger | Search by player, type, time | viewer |
| Top-up orders | Search by status, time | viewer |
| Revenue | Bets, wins, GGR, RTP, bonuses, NGR and active players by day, month or year; trend chart; by game; CSV export ([12-accounting.md](12-accounting.md#admin-finance-pages)) | finance |
| Top players | By GGR, bets or wins over a range | finance |
| Payments | Cash-in and orders by period and pack; CSV export | finance |
| Reconciliation | Runs against the provider and platform, their issues side by side, start a run, resolve an issue | finance |
| Game settings | Bet options, maintenance mode switch | super_admin |
| Admins | Create/disable admins, assign roles, reset TOTP | super_admin |
| Audit logs | Record of every write | super_admin |

## Directory layout

```
app/admin-web/src/
├── api/          fetch wrapper and per-resource APIs (members, wallet, rounds…)
├── auth/         login flow, token handling, permission checks (RequireRole)
├── realtime/     WebSocket connection and protocol (frame, opcode, msgpack)
├── pages/        one folder per page above
├── components/   shared components (MoneyText, StatusTag, RoundGrid…)
├── stores/       Zustand stores
└── main.tsx, App.tsx, router.tsx
```

## Security

- The access token is kept in memory; the refresh token is set by the admin service as an **HttpOnly, Secure, SameSite=Strict** cookie (the admin web and its API share a domain, so cookies are safe to use here).
- Every dangerous action (credit/debit, ban) requires a reason in a dialog and an explicit confirmation.
- Hiding buttons the user lacks permission for is only for usability; **permissions are always enforced by the backend**.

## Build and deployment

- Development: `task admin-web:dev` (Vite, `http://localhost:5174`).
- Deployment: static files served by an nginx container; `config.js` is generated from environment variables at start.
