# 05 Game client (Cocos Creator)

English | [繁體中文](05-game-client.zh-TW.md)

A web game built with **Cocos Creator 3.8 LTS** (3.8.4, TypeScript), targeting the `web-mobile` platform. The game platform (lobby), the slot game and the member center live in one project. The client is a demo of the platform's features: shapes and effects stay simple.

| Part | Status |
|---|---|
| Sign-in screens (login, register + email verification, TOTP step, forgot password), lobby, game socket, English / 繁體中文 | Done (phase 4.1) |
| Slot screen: grid and tumble playback, bet, auto play, turbo, free spins, paytable | Done (phase 4.2) |
| Member center (profile, security with password and TOTP, wallet history, bet history with round details) and top-ups | Done (phase 4.3) |

## Approach: UI built in code

Cocos `.scene` and `.prefab` files are editor-generated and reference each other by UUID, which makes them a poor fit for hand editing and code review. So this project:

- Keeps **one minimal main scene** (`Main.scene`: a Canvas with its Camera) with the entry component `App` attached to the Canvas.
- Builds every screen (view) at runtime in TypeScript (`Node`, `Label`, `Button`, `EditBox`, `Graphics`).
- Needs no art assets: shapes are drawn with `Graphics` and text is rendered with the system font.

All UI logic is in `.ts` files, so it can be diffed, reviewed and refactored. The design resolution is 1280×720 (landscape), letterboxed on other aspect ratios.

## Directory layout

```
app/game-client/
├── assets/
│   ├── scenes/Main.scene          Canvas + Camera, App on the Canvas
│   └── scripts/
│       ├── App.ts                 entry: services, socket → store wiring, navigation, first view
│       ├── config.ts              runtime config (window.__APP_CONFIG__) with local defaults
│       ├── core/                  ViewManager (views, toasts, dialogs), Store, i18n, format, context
│       ├── net/
│       │   ├── http.ts            fetch wrapper: envelope, bearer token, one refresh-and-retry
│       │   ├── session.ts         tokens in localStorage, single-flight refresh
│       │   ├── ws.ts              game WebSocket: handshake, heartbeat, reconnect, spins by req_id
│       │   └── protocol/          frame codec and message types (mirror the backend)
│       ├── api/                   authApi, gameApi, paymentApi
│       ├── member/                orderWatch (follows a top-up order until it settles)
│       ├── slot/                  grid geometry and tumble playback steps, SlotController (spin / auto / free spin flow)
│       ├── ui/                    theme, widgets (label, button, input, panel)
│       └── views/
│           ├── auth/              LoginView, RegisterView, VerifyEmailView, MfaView, ForgotPasswordView
│           ├── lobby/             LobbyView (balance, connection state, announcements, games)
│           ├── slot/              SlotView (controls, free spins panel, banners, paytable), GridView, symbols
│           └── member/            MemberView (tabs) with Profile, Security, Ledger / Rounds (HistoryTabs) and Deposit tabs
├── build-templates/web-mobile/    index.ejs (loads config.js) and the default config.js
├── docker/                        nginx.conf, 40-generate-config.sh
├── tests/                         unit tests, e2e/ (net layer vs the stack), ui/ (headless Chrome)
├── Dockerfile                     nginx serving build/web-mobile
└── settings/, package.json        Cocos project settings, npm dependencies (@msgpack/msgpack)
```

The engine-free modules (`net/`, `slot/`, `member/`, `core/format.ts`, `core/Store.ts`) import nothing from `cc`, so Node runs their tests directly.

## Screen flow

```mermaid
flowchart LR
    start(["start"]) --> valid{"saved session?"}
    valid -- yes --> lobby["Lobby"]
    valid -- no --> login["Login"]
    login -- "TOTP enabled" --> mfa["MFA"] --> lobby
    login --> lobby
    login -- "email not verified" --> verify
    login -.->|no account| register["Register"] --> verify["VerifyEmail"] --> lobby
    login -.->|forgot password| forgot["ForgotPassword"] --> login
    lobby --> slot["Slot"]
    lobby --> member["MemberCenter"]
    lobby -->|Top up| member
```

- A saved session opens the lobby directly; if its tokens no longer work, the first request or the socket handshake ends the session and the login screen comes back with a notice.
- Signing in with an unverified email (right password) sends a new code and continues at the verification screen.
- `Kicked` shows a dialog: `duplicate_login` offers **Play here** (reconnect, which kicks the other tab), `maintenance` and `admin` offer **Reconnect**, `banned` ends the session. The client never reconnects on its own after a kick.

### Launched from the platform site (phase 4.6.2)

Opened with `?launch=<token>&lang=<en|zh-TW>` (see [11-platform-web.md](11-platform-web.md#game-launch)), the client skips the screens above: it removes the token from the address bar, trades it for a game session (`POST /api/game/v1/sessions`), and opens the slot in the given language. The game session token is kept in `sessionStorage` under `slotdemo.game`, apart from a signed-in player's tokens, so it stays with that tab and a reload goes on playing. **Lobby** closes the tab. The client also posts `{type: "close"}` to its parent page, which reaches the platform site only from the iframe of phase 4.6.3: in a new tab the site has cut the `opener`, so nothing arrives, and the site fetches the balance again when the player comes back to its tab. A session that ends, or a launch token that is refused, shows a message asking the player to press Play again on the platform site. Phase 4.6.3 removes the sign-in path.

## Slot screen (phase 4.2)

| Element | Behaviour |
|---|---|
| 6×5 grid | The old symbols fall out and the result's grid drops in, reel by reel |
| Tumble | Each step of `cascades`: the winning cells pulse and disappear, the cells above fall, new cells drop in from the top; the win meter adds up the steps |
| Multiplier orbs | Gold orbs show their value. When the spin's multiplier applies, the orbs pulse and the meter shows the multiplied win; in free spins the multiplier accumulates |
| Black holes | A scatter win pulses the black holes after the tumbles |
| Bet | Total bet `−`/`+` over the options from `GET /games/:code` (set by admins); locked during spins and free spins |
| Spin / auto | A single spin, or auto 10/50/100 (the spin button becomes **STOP (n)**). Auto play stops on insufficient balance, a spin error, a free spin trigger, or a single win of at least 20× the bet |
| Free spins | A trigger shows a banner, then the spins play by themselves at the trigger's bet. A panel shows spins left, the accumulated multiplier and the feature win; a retrigger adds spins; a closing banner shows the feature total. Spins left from an earlier session (lobby badge, `Welcome`) resume when the slot opens |
| Turbo | Shortens the animations and the pauses between spins |
| Paytable | From `GET /games/:code`: pays for the current bet, rules, scatter pays, max win, RTP |

**Server authority**: the client computes no wins; it only plays back the result from the server (`slot/grid.ts` turns a `SpinResult` into animation steps, and the server's `grid_after` always wins over the computed one). `SpinResult.balance` already includes the win, so the screen shows it minus the win until the playback has shown the win; deposits pushed during the playback still show at once. While a result is on its way the shown balance holds still, so a reconnect's `Welcome` (which may already include the spin) cannot reveal the win early.

- Back to the lobby and the language switch are locked while a spin sequence runs (they rebuild the screen).
- A spin unanswered at a disconnect is resent after the reconnect with the same `req_id`, so the screen waits for the result instead of failing.

## Member center (phase 4.3)

The lobby's **Member center** opens it on Profile, **Top up** on the Top up tab.

| Tab | What |
|---|---|
| Profile | Email, status, two-step state, member since, last sign-in (`GET /me`); change the nickname (`PATCH /me`, 2–32 characters) |
| Security | Change the password (`POST /me/password`): every other session is signed out and this one continues with the returned token pair. Two-step verification: **Set up** shows the key in groups of four for manual entry in an authenticator app (no QR code: the client draws no images), and a code enables it; when on, a code disables it |
| Wallet history | platform `GET /api/platform/v1/wallet/ledger`, 10 per page, filter by type (bet, payout, refund, top-up, signup bonus, adjustment) |
| Bet history | `GET /rounds`, 10 per page; the round number opens `GET /rounds/:id` with the bet, win, tumbles, multiplier, black holes and the starting grid |
| Top up | Packs from `GET /packs`. **Buy** creates an order (`POST /orders`); **Open payment page** opens its `pay_url` (the mock checkout) in a new window. A browser only opens windows from a click, so this is a button rather than a popup after the request. The tab then polls `GET /orders/:id` every 2 seconds (up to 10 minutes) until the order is credited, failed or expired, and lists the last top-ups |

The balance itself comes from game's `BalanceUpdate` push after payment credits the order on platform; App shows a toast for a top-up, an admin adjustment or a refunded bet wherever the player is. The client never marks an order paid: only the provider's callback to the payment service does.

## Networking

| Feature | How |
|---|---|
| Sign-in, queries, top-ups | REST (`http.ts`). On `TokenExpired` it refreshes once and retries. Concurrent requests share one refresh: refresh tokens rotate, and sending one twice would look like reuse and revoke the whole family |
| Spins, balance push, kick notices | WebSocket (`ws.ts`); the Hello handshake carries the access token, or the game session token after a launch |
| Heartbeat | Ping every 15 seconds; no frame for 45 seconds means disconnected |
| Reconnect | Exponential backoff (1 s → 30 s). `Welcome` after a reconnect re-syncs the balance and free spin state |
| Expired or revoked token on the socket | Refresh once and reconnect at once; if auth refuses the refresh, the session ends |
| Idempotency | Each spin gets a `req_id` (24 hex characters); a spin still unanswered at a disconnect is resent with the same `req_id` after the reconnect |

Tokens are stored in `localStorage` (a compromise for web games; the access token is short-lived, and refresh tokens are rotated with reuse detection).

The language follows the browser (`zh*` → 繁體中文, otherwise English) and can be switched on any screen; the choice is kept in `localStorage`. Error messages come from the stable error `code`, never from the server's `message`.

## Build and deployment

- **Development**: open `app/game-client` in Cocos Creator 3.8.4 and preview from the editor (`http://localhost:7456`). Without a `config.js` the client uses the docker-compose ports (auth 8081, game 8082 / WebSocket 8083, payment 8086, platform 8087).
- **Build**: `task client:build` runs the Cocos CLI (`COCOS_CREATOR` overrides the editor path; `task client:build -- debug=true` for a debug build). The CLI exits with 36 on success. A Cocos build needs a desktop session, so it runs on a developer machine, not in a CI container.
- **Serve**: `task client:up` builds the nginx image from `build/web-mobile` and serves it at `http://localhost:5173` (compose profile `client`, so the backend stack does not need Cocos). At start, `40-generate-config.sh` writes `config.js` from `AUTH_URL`, `GAME_URL`, `PAYMENT_URL`, `PLATFORM_URL` and `GAME_WS_URL` (compose sets them from `CLIENT_*_URL`, defaulting to the host ports).

## Tests

| Command | What |
|---|---|
| `task client:test` | `tsc` type check (the project needs `temp/` from one editor run or build) and unit tests (Node test runner via `tsx`): frame codec, msgpack payloads, HTTP envelope and refresh, session, socket handshake / heartbeat / backoff / resend / kick / auth loss (fake WebSocket and mocked timers), formatting and validation, tumble geometry and playback steps, the slot flow (bets, auto play stops, free spins, resume, errors) with a fake presenter, order polling |
| `task client:e2e` | The client's own `net/` code against the running stack: login and error codes, refresh rotation, `Welcome`, a spin decoded from msgpack, an idempotent retry over a second connection (which kicks the first), a rejected handshake, lobby `games_state`, game detail, ledger and rounds pages, round detail, nickname, TOTP setup, packs and orders |
| `task client:ui` | Headless Chrome against the served client (`?uitest=1` exposes `window.slotDemo`): register, verify with the code from Mailpit, lobby, sign out, wrong and right password, kicked by a second login, Play here, language switch. `slot.flow.mjs`: lobby → slot, paytable, bet, spin (the balance must match platform's wallet), turbo, auto play stopped early, back to the lobby. `member.flow.mjs`: nickname, two-step verification on (codes computed from the shown key), password change, bet history and round detail, wallet history, a top-up paid through the mock checkout (toast and credited order), then sign-in with the new password and a TOTP code. `CHROME_PATH`, `CLIENT_URL`; screenshots go to `UI_SHOTS` (default: the temp directory) |

## Engine notes

- **Spread of non-arrays**: the Cocos build compiles TypeScript with Babel in loose mode, which turns `[...x]` into `[].concat(x)`. That is only correct for arrays: a string, `Set` or iterator becomes a one-element array. Use `Array.from(x)`. Node tests do not see this; the UI test does.
- **npm packages**: the Cocos bundler cannot see the named exports of `@msgpack/msgpack`'s CommonJS entry, so `messages.ts` imports its ESM build by path (`@msgpack/msgpack/dist.esm/index.mjs`, typed by `types/msgpack.d.ts`).
- **Labels**: a label rendered to its own texture shows a faint box over its whole area. Regular-weight labels use `CacheMode.CHAR` (the shared glyph atlas, no box, no bold); bold labels keep the default mode. `label()` sets the cache mode last: changing it lays the text out at once, and with the default overflow that resizes the node to the text, which wrapping would then use as its width.
- **EditBox**: it adopts child nodes named `TEXT_LABEL` / `PLACEHOLDER_LABEL`, laid out from the top-left (anchor 0, 1); `ui/widgets.ts` creates and styles them first.
