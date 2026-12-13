# 06 Admin web (React)

English | [繁體中文](06-admin-web.zh-TW.md)

The back office used by operators. It calls the admin service API and receives live monitoring data over WebSocket.

Phase 5.1 built the frame: sign-in with TOTP (enrollment on a first login), the layout and its menu by role, the overview, admins, the audit log and the account page. The other pages come with their phases.

## Technology

| Purpose | Technology |
|---|---|
| Framework | React 19 + TypeScript + Vite |
| UI | Ant Design 6 (Table, Form, Layout, Modal) and its icons; the theme is in `src/theme.ts` |
| Server state | TanStack Query (caching, paging, refetching) |
| Client state | Zustand (the session; later the live statistics) |
| Routing | React Router |
| Charts | ECharts (echarts-for-react), from phase 5.2 |
| TOTP enrollment | qrcode.react (the QR code of the new secret) |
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
├── api/          fetch wrapper (http.ts), the admin API (admin.ts), errors
├── session.ts    the session: in-memory access token, refresh by cookie, cross-tab lock and sign-out
├── context.tsx   the API and session for the components; useCan(permission)
├── pages/        Login, Shell (layout and menu), Overview, Admins, AuditLogs, Account
├── theme.ts      the Ant Design theme
├── format.ts     dates, role labels, error messages
└── main.tsx, App.tsx (routes, pages by permission)
```

Later phases add `realtime/` (WebSocket) and shared components as they need them.

## Security

- The access token is kept in memory; the refresh token is set by the admin service as an **HttpOnly, Secure, SameSite=Strict** cookie (the admin web and its API share a domain, so cookies are safe to use here). A page load restores the session with a refresh. Refreshes run one at a time across tabs (a Web Lock), since each rotates the cookie, and a sign-out reaches every tab (a BroadcastChannel).
- Every dangerous action (credit/debit, ban) requires a reason in a dialog and an explicit confirmation.
- Hiding buttons the user lacks permission for is only for usability; **permissions are always enforced by the backend**.

## Build and deployment

- Development: `task admin-web:dev` (Vite at `http://localhost:5174`, proxying `/api/admin` to `http://localhost:8084`, or `ADMIN_API`).
- Deployment: static files served by an nginx container, which also proxies `/api/admin/` to the admin service so the API is same-origin; it sets `X-Frame-Options: DENY`. `task admin-web:up` serves it at `http://localhost:5174` (compose profile `web`).
- Tests: `task admin-web:test` (type check and Vitest: the session, sign-in and enrollment, the menu by role) and `task admin-web:ui` (Playwright in the installed Chrome: the first super admin signs in with TOTP, creates a viewer, finds it in the audit log; the viewer enrolls 2FA, sees only what a viewer may, and signs out). The first super admin's TOTP codes are computed from `.secrets/admin-bootstrap.totp`.
