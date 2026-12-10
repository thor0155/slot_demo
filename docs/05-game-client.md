# 05 Game client (Cocos Creator)

English | [繁體中文](05-game-client.zh-TW.md)

A web game built with **Cocos Creator 3.8 LTS** (3.8.4, TypeScript), targeting the `web-mobile` platform. The game platform (lobby), the slot game and the member center live in one project. The client is a demo of the platform's features: shapes and effects stay simple.

| Part | Status |
|---|---|
| Sign-in screens (login, register + email verification, TOTP step, forgot password), lobby, game socket, English / 繁體中文 | Done (phase 4.1) |
| Slot screen | Phase 4.2 |
| Member center and top-ups | Phase 4.3 |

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
│       ├── api/                   authApi, gameApi (paymentApi in 4.3)
│       ├── ui/                    theme, widgets (label, button, input, panel)
│       └── views/
│           ├── auth/              LoginView, RegisterView, VerifyEmailView, MfaView, ForgotPasswordView
│           ├── lobby/             LobbyView (balance, connection state, announcements, games)
│           ├── slot/              (4.2) SlotView, grid, cascade playback, free spins, paytable
│           └── member/            (4.3) profile, security (password, TOTP), ledger, bet history, top-up
├── build-templates/web-mobile/    index.ejs (loads config.js) and the default config.js
├── docker/                        nginx.conf, 40-generate-config.sh
├── tests/                         unit tests, e2e/ (net layer vs the stack), ui/ (headless Chrome)
├── Dockerfile                     nginx serving build/web-mobile
└── settings/, package.json        Cocos project settings, npm dependencies (@msgpack/msgpack)
```

The engine-free modules (`net/`, `core/format.ts`, `core/Store.ts`) import nothing from `cc`, so Node runs their tests directly.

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
    lobby --> slot["Slot (4.2)"]
    lobby --> member["MemberCenter (4.3)"]
    lobby --> deposit["Top-up (4.3)"]
```

- A saved session opens the lobby directly; if its tokens no longer work, the first request or the socket handshake ends the session and the login screen comes back with a notice.
- Signing in with an unverified email (right password) sends a new code and continues at the verification screen.
- `Kicked` shows a dialog: `duplicate_login` offers **Play here** (reconnect, which kicks the other tab), `maintenance` and `admin` offer **Reconnect**, `banned` ends the session. The client never reconnects on its own after a kick.

## Slot screen (phase 4.2)

| Element | Behaviour |
|---|---|
| 6×5 grid | When `SpinResult` arrives, the initial grid drops in from the top |
| Tumble | Plays `cascades` step by step: winning symbols highlight and disappear → symbols above fall → new symbols fill in → the step's win is shown |
| Multiplier symbols | Orbs show their value; after the cascades they are summed and applied |
| Bet | Total bet `−`/`+` |
| Spin / auto | Single spin or auto 10/50/100; stops automatically on insufficient balance, a free spin trigger, or a single win above a threshold |
| Free spins | Shows spins left, the accumulated multiplier and the accumulated win; plays automatically |
| Turbo | Speeds up the drop and cascade animations |
| Paytable | Fetched from `GET /games/:code` |

**Server authority**: the client computes no wins; it only plays back the result from the server. The balance shown is always the one returned or pushed by the server.

## Networking

| Feature | How |
|---|---|
| Sign-in, queries, top-ups | REST (`http.ts`). On `TokenExpired` it refreshes once and retries. Concurrent requests share one refresh: refresh tokens rotate, and sending one twice would look like reuse and revoke the whole family |
| Spins, balance push, kick notices | WebSocket (`ws.ts`); the Hello handshake carries the access token |
| Heartbeat | Ping every 15 seconds; no frame for 45 seconds means disconnected |
| Reconnect | Exponential backoff (1 s → 30 s). `Welcome` after a reconnect re-syncs the balance and free spin state |
| Expired or revoked token on the socket | Refresh once and reconnect at once; if auth refuses the refresh, the session ends |
| Idempotency | Each spin gets a `req_id` (24 hex characters); a spin still unanswered at a disconnect is resent with the same `req_id` after the reconnect |

Tokens are stored in `localStorage` (a compromise for web games; the access token is short-lived, and refresh tokens are rotated with reuse detection).

The language follows the browser (`zh*` → 繁體中文, otherwise English) and can be switched on any screen; the choice is kept in `localStorage`. Error messages come from the stable error `code`, never from the server's `message`.

## Build and deployment

- **Development**: open `app/game-client` in Cocos Creator 3.8.4 and preview from the editor (`http://localhost:7456`). Without a `config.js` the client uses the docker-compose ports (auth 8081, game 8082 / WebSocket 8083, payment 8086).
- **Build**: `task client:build` runs the Cocos CLI (`COCOS_CREATOR` overrides the editor path; `task client:build -- debug=true` for a debug build). The CLI exits with 36 on success. A Cocos build needs a desktop session, so it runs on a developer machine, not in a CI container.
- **Serve**: `task client:up` builds the nginx image from `build/web-mobile` and serves it at `http://localhost:5173` (compose profile `client`, so the backend stack does not need Cocos). At start, `40-generate-config.sh` writes `config.js` from `AUTH_URL`, `GAME_URL`, `PAYMENT_URL` and `GAME_WS_URL` (compose sets them from `CLIENT_*_URL`, defaulting to the host ports).

## Tests

| Command | What |
|---|---|
| `task client:test` | `tsc` type check (the project needs `temp/` from one editor run or build) and unit tests (Node test runner via `tsx`): frame codec, msgpack payloads, HTTP envelope and refresh, session, socket handshake / heartbeat / backoff / resend / kick / auth loss (fake WebSocket and mocked timers), formatting and validation |
| `task client:e2e` | The client's own `net/` code against the running stack: login and error codes, refresh rotation, `Welcome`, a spin decoded from msgpack, an idempotent retry over a second connection (which kicks the first), a rejected handshake |
| `task client:ui` | Headless Chrome against the served client (`?uitest=1` exposes `window.slotDemo`): register, verify with the code from Mailpit, lobby, sign out, wrong and right password, kicked by a second login, Play here, language switch. `CHROME_PATH`, `CLIENT_URL`; screenshots go to `UI_SHOTS` (default: the temp directory) |

## Engine notes

- **Spread of non-arrays**: the Cocos build compiles TypeScript with Babel in loose mode, which turns `[...x]` into `[].concat(x)`. That is only correct for arrays: a string, `Set` or iterator becomes a one-element array. Use `Array.from(x)`. Node tests do not see this; the UI test does.
- **npm packages**: the Cocos bundler cannot see the named exports of `@msgpack/msgpack`'s CommonJS entry, so `messages.ts` imports its ESM build by path (`@msgpack/msgpack/dist.esm/index.mjs`, typed by `types/msgpack.d.ts`).
- **Labels**: a label rendered to its own texture shows a faint box over its whole area. Regular-weight labels use `CacheMode.CHAR` (the shared glyph atlas, no box, no bold); bold labels keep the default mode.
- **EditBox**: it adopts child nodes named `TEXT_LABEL` / `PLACEHOLDER_LABEL`, laid out from the top-left (anchor 0, 1); `ui/widgets.ts` creates and styles them first.
