# 06 Admin web (React)

English | [繁體中文](06-admin-web.zh-TW.md)

The back office used by operators. It calls the admin service API and receives live monitoring data over WebSocket.

Phase 5.1 built the frame: sign-in with TOTP (enrollment on a first login), the layout and its menu by role, admins, the audit log and the account page. Phase 5.2a added members, member details (ban and unban, balance adjustments) and the ledger, bets and top-up order queries. Phase 5.2b added the online players, kicking a member, the game catalog and the announcements. Phase 5.2c added the live dashboard, which replaced the overview as the home page. Phase 5.5 added the finance pages (revenue, top players, payments, reconciliation) and the finance role. Game settings are not built yet.

## Technology

| Purpose | Technology |
|---|---|
| Framework | React 19 + TypeScript + Vite |
| UI | Ant Design 6 (Table, Form, Layout, Modal) and its icons; the theme is in `src/theme.ts` |
| Server state | TanStack Query (caching, paging, refetching) |
| Client state | Zustand (the session); the dashboard keeps its live figures in its own state |
| Routing | React Router |
| Charts | ECharts (echarts-for-react, from ECharts' core with only the charts used), loaded with the dashboard |
| TOTP enrollment | qrcode.react (the QR code of the new secret) |
| Realtime | WebSocket + msgpack (@msgpack/msgpack), the same frames as the game client |

## Pages

| Page | Contents | Minimum role |
|---|---|---|
| Login | Email + password → TOTP; the first login guides TOTP enrollment (shows a QR code) | — |
| Dashboard (home) | Online players, today's bets, wins, GGR, RTP, rounds and active players; bets, wins and rounds per minute over the last hour; the latest rounds and big wins as they close; a Live / Reconnecting tag | viewer |
| Members | Search (email or nickname), status filter, paging | viewer |
| Member details | Profile and sign-in state, the latest sign-ins, wallet balance, and the member's ledger, bets and top-ups in tabs; actions: ban/unban, credit/debit, kick | viewer (actions need operator; finance may give a bonus) |
| Approvals | Adjustments over the threshold: pending (with when they expire), approved, rejected, expired; approve (step-up) or reject with a reason; whoever asked can only withdraw ([04-admin-service.md](04-admin-service.md#two-person-approval)) | operator or finance |
| Online players | Members connected to a game now, with the count; refreshes every 15 seconds; kick | viewer (kick needs operator) |
| Bets | Search by member, game, minimum win, dates; open a round to see its result | viewer |
| Ledger | Search by member, type, dates | viewer |
| Top-up orders | Search by member, order, status, dates; open an order for the provider's trade number and crediting | viewer |
| Revenue | Bets, wins, GGR, RTP, bonuses, NGR and active players by day, month or year; trend chart; by game; CSV export ([12-accounting.md](12-accounting.md#admin-finance-pages)) | finance |
| Top players | By GGR, bets or wins over a range | finance |
| Payments | Cash-in and orders by period and pack; CSV export | finance |
| Reconciliation | Runs against the provider and platform, their issues side by side, start a run, resolve an issue | finance |
| Games | The catalog with icons: add or edit a game (status, sort, launch URL), upload its icon, remove it | operator |
| Announcements | The lobby's lines, shown as scheduled, live or ended; add, edit (start, end, sort), delete | operator |
| Game settings | Bet options, maintenance mode switch | super_admin |
| Admins | Create/disable admins, assign roles, reset TOTP | super_admin |
| Audit logs | Record of every write | super_admin |

## Directory layout

```
app/admin-web/src/
├── api/          fetch wrapper (http.ts), the admin API (admin.ts), errors
├── session.ts    the session: in-memory access token, refresh by cookie, cross-tab lock and sign-out
├── context.tsx   the API, the session and the WebSocket factory for the components; useCan(permission)
├── live/         the dashboard's WebSocket: frames and messages (protocol.ts), the connection (client.ts)
├── pages/        Login, Shell (layout and menu), Dashboard, TrendChart, Members, MemberDetail, KickDialog,
│                 records (ledger, bets and top-up tables and pages), Online, Games,
│                 Announcements, Admins, AuditLogs, Account
├── dialogs.ts    what change dialogs share: locked while the change is on its way, the reason rule
├── theme.ts      the Ant Design theme
├── i18n.tsx      i18next set-up, error messages by code, the language hook
├── locales/      en.json and zh-TW.json: every text of the pages
├── format.ts     dates, credits, role labels
└── main.tsx, App.tsx (routes, pages by permission)
```

Later phases add shared components as they need them.

## Language

The pages are in English or 繁體中文. The language comes from the browser (`zh*` → 繁體中文, otherwise English) and can be switched with the button in the header or on the sign-in card; the choice is kept in `localStorage` (`slotdemo.admin.lang`). Dates, numbers and Ant Design's own texts (pagination, date pickers) follow it. Server errors are shown from their stable `code` in the chosen language, never from the server's English `message` ([07-protocol.md](07-protocol.md)); a code the page does not know shows a generic text naming it. The texts are in `src/locales/en.json` and `src/locales/zh-TW.json`, on i18next; a new text goes in both ([07-protocol.md](07-protocol.md#texts-and-translations)). A unit test checks that both languages have every key and the same placeholders, and a text for every code the backend's catalog lists for admin-web.

## Live dashboard

The dashboard reads `GET /dashboard/summary` and `GET /dashboard/feed` when it opens, and opens `/ws` on the page's own origin (`ws:` or `wss:` as the page). It sends `Hello` with the access token and then takes `DashboardTick`, `RoundFeed` and `BigWin` ([07-protocol.md](07-protocol.md#admin-web-opcodes)). It keeps the newer of the figures it read and was pushed. The feeds hold each round once, newest first, at most 50 rounds and 20 big wins. A lost connection is opened again after 1, 2, 4… seconds, at most 15. When the server refused the token (`Error{InvalidToken}`), the page refreshes the session first. A refused refresh signs the admin out, and the tag shows Disconnected. Leaving the page closes the connection.

## Security

- The access token is kept in memory; the refresh token is set by the admin service as an **HttpOnly, Secure, SameSite=Strict** cookie (the admin web and its API share a domain, so cookies are safe to use here). A page load restores the session with a refresh. Refreshes run one at a time across tabs (a Web Lock), since each rotates the cookie, and a sign-out reaches every tab (a BroadcastChannel).
- Every dangerous action (credit/debit, ban) requires a reason in a dialog and an explicit confirmation. An adjustment is a bonus (a credit, the default) or a correction (a credit or a debit), and is reviewed before it is sent: the kind, the change, and the balance before and after. The dialog keeps one idempotency key, so a retry after an unknown outcome (a timeout) is applied once. It cannot be closed while the change is on its way, and the success message and refresh run even if the page is left: a dialog closed early would hide a change already made and invite a retry with a new key. The form already holds the admin's limit per adjustment (`adjust_limit` from the session, the backend's `ADMIN_ADJUST_LIMIT`), and a debit is held to the balance. Over the approval threshold (`approval_threshold` from the session) the review step says the adjustment will wait for another admin, the button reads **Send for approval**, and the answer is reported as sent, not made.
- A sensitive change (an adjustment, a ban or unban, a new admin, a change of an admin, a TOTP reset) answered with `StepUpRequired` opens a dialog for a fresh TOTP code; the change is then sent again as it was ([step-up](04-admin-service.md#step-up)). Concurrent changes share one dialog. The grant is kept in memory with its end time and sent as `X-Step-Up` until then, so a few changes in a row ask once; it is dropped on sign-out and with a new session.
- Hiding buttons the user lacks permission for is only for usability; **permissions are always enforced by the backend**.
- **HTTP and HTTPS:** the compose stack serves plain HTTP (`ADMIN_COOKIE_SECURE=false`), also to other machines on the network. On Kubernetes the ingress terminates TLS and the cookie is Secure (the default). The admin web therefore uses no browser API that only exists in a secure context (HTTPS or localhost). Keys come from `crypto.getRandomValues`, not `crypto.randomUUID`, and the cross-tab refresh lock falls back to a plain call without Web Locks.

## Build and deployment

- Development: `task admin-web:dev` (Vite at `http://localhost:5174`, beside `task backend:up`, since `task docker:up` serves the built back office on that port; proxying `/api/admin` to `http://localhost:8084`, or `ADMIN_API`, and the dashboard's `/ws` to `ws://localhost:8085`, or `ADMIN_WS`).
- Deployment: static files served by an nginx container, which also proxies `/api/admin/` to the admin service so the API is same-origin, and `/ws` to admin's realtime port (`ADMIN_WS_URL`, `http://admin:8081/ws`) for the dashboard; it sets a Content Security Policy that allows its own origin only, and `X-Frame-Options: DENY` ([08-infrastructure.md](08-infrastructure.md#the-gateways-limits-and-headers)). nginx looks admin up on each request through a resolver (`NGINX_RESOLVER`, Docker's `127.0.0.11` by default; `ADMIN_API_URL` is `http://admin:8080`). It therefore starts while admin is down (the API answers 502 until admin is back) and follows a recreated admin to its new address. On Kubernetes, set the cluster DNS and the full service name, since nginx ignores search domains. `task admin-web:up` serves it at `http://localhost:5174` (compose profile `web`).
- Tests: `task admin-web:test` (type check and Vitest: the session, sign-in and enrollment, the menu by role, member details with the adjustment review, its key and limits, the ban reason, the finance pages (finance's menu and bonus-only form, the revenue tiles, CSV download, a run followed and an issue resolved), and the dashboard: its frames, reconnecting and refreshing a refused token, and the figures and feeds it reads and is pushed) and `task admin-web:test:browser` (Playwright in the installed Chrome: the first super admin signs in with TOTP, creates a viewer, finds it in the audit log; the viewer enrolls 2FA, sees only what a viewer may, and signs out. Then a player signs up through auth and Mailpit, and the super admin finds them, adjusts the balance, bans and unbans them, and finds both in the audit log. Then a test provider settles a big win for a new player, and the dashboard shows it in both feeds as it closes. Last, the finance pages: revenue with its CSV file, top players, payments by pack, and a provider reconciliation of today started from the page, whose wrong charge is resolved with a note). The first super admin's TOTP codes are computed from `.secrets/admin-bootstrap.totp`.
