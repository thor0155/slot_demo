# 05 Game client (Cocos Creator)

English | [繁體中文](05-game-client.zh-TW.md)

A web game built with **Cocos Creator 3.8 LTS** (3.8.4, TypeScript), targeting the `web-mobile` platform. Since phase 4.6.3 it is **the game only**: the platform site ([11-platform-web.md](11-platform-web.md)) owns sign-in, lobby, member center and top-ups, and opens the game in an iframe with a launch URL. The client talks to game alone. It is a demo: shapes and effects stay simple.

| Part | Status |
|---|---|
| Game socket, English / 繁體中文 | Done (phase 4.1) |
| Slot screen: grid and tumble playback, bet, auto play, turbo, free spins, paytable | Done (phase 4.2) |
| Game rules: the paytable became a paged rules screen | Done (phase 11.1) |
| Intro cards when the game opens, hints when a feature first happens | Done (phase 11.2) |
| Loading screen: the game opens on its logo, not on a half-ready screen | Done |
| Start from a platform launch, game session | Done (phase 4.6.2) |
| Game only: sign-in, lobby, member center and top-up screens removed; in-game bet history | Done (phase 4.6.3) |

## Approach: UI built in code

Cocos `.scene` and `.prefab` files are editor-generated and reference each other by UUID, which makes them a poor fit for hand editing and code review. So this project:

- Keeps **one minimal main scene** (`Main.scene`: a Canvas with its Camera) with the entry component `App` attached to the Canvas.
- Builds every screen (view) at runtime in TypeScript (`Node`, `Label`, `Button`, `Graphics`).
- Needs no art assets: shapes are drawn with `Graphics` and text is rendered with the system font. `Graphics` bakes its colours when drawn, so a parent's `UIOpacity` does not fade it; what has to fade as a whole (the loading screen) uses `Label`s and `fadingFill` (a tinted white `Sprite`, `ui/widgets.ts`).

All UI logic is in `.ts` files, so it can be diffed, reviewed and refactored. The design resolution is 1280×720 (landscape), letterboxed on other aspect ratios.

## Directory layout

```
app/game-client/
├── assets/
│   ├── scenes/Main.scene          Canvas + Camera, App on the Canvas
│   └── scripts/
│       ├── App.ts                 entry: launch → game session, socket → store wiring, close message
│       ├── config.ts              runtime config (window.__APP_CONFIG__) with local defaults
│       ├── core/                  ViewManager (views, toasts, dialogs), Store, i18n, format, context
│       ├── net/
│       │   ├── launch.ts          reads and strips ?launch=…&lang=…
│       │   ├── session.ts         the game session token in sessionStorage
│       │   ├── http.ts            fetch wrapper: envelope, bearer token; a refused token ends the session
│       │   ├── ws.ts              game WebSocket: handshake, heartbeat, reconnect, spins by req_id
│       │   └── protocol/          frame codec and message types (mirror the backend)
│       ├── api/gameApi.ts         game's REST API: sessions, game detail, rounds
│       ├── slot/                  grid geometry and tumble playback steps, SlotController (spin / auto / free spin flow)
│       ├── ui/                    theme, widgets (label, button, panel, table)
│       └── views/slot/            SlotView (controls, free spins panel, banners, hints), LoadingScreen, IntroPanel, RulesPanel, HistoryPanel, GridView, symbols
├── build-templates/web-mobile/    index.ejs (loads config.js, then Cocos with boot.js), theme.css and the default config.js
├── docker/                        default.conf.template, 18-csp.envsh, 40-generate-config.sh
├── tests/                         unit tests, e2e/ (net layer vs the stack), ui/ (headless Chrome)
├── Dockerfile                     nginx serving build/web-mobile
└── settings/, package.json        Cocos project settings, npm dependencies (@msgpack/msgpack)
```

The engine-free modules (`net/`, `slot/`, `core/format.ts`, `core/Store.ts`) import nothing from `cc`, so Node runs their tests directly.

## Start and close

```mermaid
flowchart LR
    start(["start"]) --> launch{"?launch= in the URL?"}
    launch -- yes --> session["POST /sessions"]
    session -- ok --> slot["Slot"]
    session -- refused --> ended["'Press Play again' dialog"]
    launch -- no --> saved{"game session in sessionStorage?"}
    saved -- "yes (a reload)" --> slot
    saved -- no --> ended
    slot -- "Close" --> exit(["postMessage {type: close}"])
    ended -- "Close" --> exit
```

- **Launch.** The platform site opens the client with `?launch=<token>&lang=<en|zh-TW>` (see [11-platform-web.md](11-platform-web.md#game-launch)). The client removes both from the address bar, trades the token for a game session (`POST /api/game/v1/sessions`) and opens the slot in that language.
- **Session.** The game session token (2 hours, no refresh token) is kept in `sessionStorage` under `slotdemo.game` with the game it was launched for (`{access, game}`; the slot opens that game, and a kept session without its game counts as none), so it stays with that tab or iframe and a reload goes on playing. When game refuses it (expired, or revoked by a ban or a password change: `TokenExpired` / `InvalidToken` over REST or at the socket handshake), the session ends and a dialog asks the player to press Play again on the platform site. A launch token that is refused shows the same kind of dialog.
- **Close.** **Close** in the top bar, and the button of those dialogs, stop the socket and post `{type: "close"}` to the parent page; the platform site then removes the iframe and fetches the balance again. Opened on its own rather than in an iframe (a phone opening the launch URL full page), the client tries `window.close()` and says the tab can be closed.
- **Kicked.** `duplicate_login` offers **Play here** (reconnect, which kicks the other one), `maintenance` and `admin` offer **Reconnect**, and each offers **Close**. `banned` ends the session. The client never reconnects on its own after a kick.

## Slot screen (phase 4.2)

| Element | Behaviour |
|---|---|
| 6×5 grid | The old symbols fall out and the result's grid drops in, reel by reel |
| Tumble | Each step of `cascades`: the winning cells pulse and disappear, the cells above fall, new cells drop in from the top; the win meter adds up the steps |
| Multiplier orbs | Gold orbs show their value. When the spin's multiplier applies, the orbs pulse and the meter shows the multiplied win; in free spins the multiplier accumulates |
| Black holes | A scatter win pulses the black holes after the tumbles |
| Bet | Total bet `−`/`+` over the options from `GET /games/:code` (set by admins); locked during spins and free spins |
| Spin / auto | A single spin, or auto 10/50/100 (the spin button becomes **STOP (n)**). Auto play stops on insufficient balance, a spin error, a free spin trigger, or a single win of at least 20× the bet |
| Free spins | A trigger shows a banner, then the spins play by themselves at the trigger's bet. A panel shows spins left, the accumulated multiplier and the feature win; a retrigger adds spins; a closing banner shows the feature total. Spins left from an earlier session (in `Welcome`) resume when the slot opens |
| Turbo | Shortens the animations and the pauses between spins |
| Loading screen | From the first frame, the game's logo fades in over the slot's background and covers the slot while the client trades the launch token, connects and loads the rules. Once that is done and the logo has shown for its hold time, it fades out onto the intro, or onto a slot ready to play, so no half-built screen shows. The timing is configurable (see the table below). Dialogs and toasts show above it; if the rules fail to load it fades and the error shows. Before it: the page's background is the game's (`build-templates/web-mobile/index.ejs`), and the engine's splash is shortened to its 0.5 s minimum on the same colour (`settings/v2/packages/builder.json`). `ViewManager.cover()` / `uncover()`, `views/slot/LoadingScreen.ts` |
| Intro | When the game opens: three cards (pay anywhere, multiplier orbs, free spins) with the game's numbers, a "Don't show again" tick box and Play; the game starts, or resumes free spins, once it is closed. It shows once per page load (switching language does not bring it back); ticked, it never shows again in this browser (`localStorage`, per game) |
| Hints | The first time multiplier orbs pay, and the first time free spins start, a short hint at the top of the grid explains them; it fades by itself and does not hold up play. A second hint waits for the first to fade; with Rules or History open none is shown, and it comes the next time instead. Each shows once per browser (`localStorage`, per game). Cards and hints: `slot/hints.ts`, tested without the engine |
| Rules | Six pages, ‹ Previous and Next ›: the paytable at the bet being played (a free spin's is the one that triggered it) with the black holes' pays; how a win is formed and tumbles; multiplier orbs in the base game and in free spins; free spins, their trigger and retrigger; the buttons; RTP, maximum win, "a malfunction voids all pays and plays", the game and client versions. Every number comes from `GET /games/:code` (`slot/rules.ts`, tested without the engine), so the pages match the server's math |
| History | The player's rounds of this game (`GET /rounds`, 10 per page); a round number opens `GET /rounds/:id` with the bet, win, tumbles, multiplier, black holes and the starting grid. The platform site lists the same rounds as money; the grid is game detail and stays here |

**Demo play** ([02-game-service.md](02-game-service.md#demo-play)): when `Welcome.demo` is set the top bar shows a DEMO badge and History is hidden (a demo writes no rounds). A spin refused for `InsufficientBalance` with less than the smallest bet left (the server refills only then; short of a higher bet, the error shows and a lower bet still plays) opens "Out of demo credits" with Close and **Refill demo credits**, which sends `DemoRefill`; the new balance comes back as `BalanceUpdate{demo_refill}` with a toast, and a refusal (an `Error` without `req_id`) shows as a toast too.

**Server authority**: the client computes no wins; it only plays back the result from the server (`slot/grid.ts` turns a `SpinResult` into animation steps, and the server's `grid_after` always wins over the computed one). `SpinResult.balance` already includes the win, so the screen shows it minus the win until the playback has shown the win; deposits pushed during the playback still show at once. While a result is on its way the shown balance holds still, so a reconnect's `Welcome` (which may already include the spin) cannot reveal the win early.

- Close, History and the language switch are locked while a spin sequence runs.
- A spin unanswered at a disconnect is resent after the reconnect with the same `req_id`, so the screen waits for the result instead of failing.

## Balance

The slot shows the balance from `Welcome`, from each `SpinResult` and from game's `BalanceUpdate` push. A top-up made on the platform site (in another tab), an admin bonus or adjustment or a refunded bet shows a toast. The platform site's own header refetches the balance when its tab gets the focus and when the player leaves the game.

## Networking

| Feature | How |
|---|---|
| Session, game detail, rounds | REST to game (`http.ts`) with the game session token. There is nothing to refresh: `TokenExpired` or `InvalidToken` ends the session |
| Spins, balance push, kick notices | WebSocket (`ws.ts`); the Hello handshake carries the game session token |
| Heartbeat | Ping every 15 seconds; no frame for 45 seconds means disconnected |
| Reconnect | Exponential backoff (1 s → 30 s). `Welcome` after a reconnect re-syncs the balance and free spin state |
| Expired or revoked token on the socket | The socket stops, pending spins fail and the session ends |
| Idempotency | Each spin gets a `req_id` (24 hex characters); a spin still unanswered at a disconnect is resent with the same `req_id` after the reconnect |

The language comes from the launch (`lang`), otherwise from the browser (`zh*` → 繁體中文, otherwise English), and can be switched in the top bar; the choice is kept in `localStorage`. Error messages come from the stable error `code`, never from the server's `message`. The texts are in `locales/en.json` and `locales/zh-TW.json`; after editing them, `npm run messages` compiles them to `assets/scripts/core/messages.ts`, and a test fails while the two differ ([07-protocol.md](07-protocol.md#texts-and-translations)).

## Build and deployment

- **Development**: open `app/game-client` in Cocos Creator 3.8.4 and preview from the editor (`http://localhost:7456`). Without a `config.js` the client uses the docker-compose ports (game 8082 / WebSocket 8083). It needs a launch token: press Play on the platform site, or ask platform for a launch URL and replace its address with the editor's.
- **Build**: `task client:build` runs the Cocos CLI (`COCOS_CREATOR` overrides the editor path; `task client:build -- debug=true` for a debug build). It first runs `task client:check`: Windows or macOS, and the editor of the project's version at `COCOS_CREATOR` (by default where Cocos Dashboard installs it on each). The options after `--` go to the CLI as its own (`key=value`, several at once). The CLI exits with 36 on success; the task then checks that every file the page loads is in the build, which fails a build with `md5Cache`: it renames `config.js`, which nginx writes at start, and not the entry `boot.js` imports. A Cocos build needs a desktop session, so it runs on a developer machine, not in a CI container.
- **Serve**: `task client:up` builds the nginx image from `build/web-mobile` and serves it at `http://localhost:5173` (compose profile `client`, so the backend stack does not need Cocos). At start, `40-generate-config.sh` writes `config.js` from `GAME_URL` and `GAME_WS_URL` (compose sets them from `CLIENT_GAME_URL` and `CLIENT_GAME_WS_URL`, defaulting to the host ports), and the loading screen's timing from the variables below (compose: the same names prefixed `CLIENT_`, e.g. `CLIENT_LOADING_HOLD_MS`). Changing them needs a container restart, not a Cocos build. An empty or invalid value (not a whole number of ms from 0 to 60000) keeps the default.

  | Variable | `config.loading` | Default | What it sets |
  |---|---|---|---|
  | `LOADING_FADE_IN_MS` | `fadeInMs` | 500 | The logo fades in |
  | `LOADING_HOLD_MS` | `holdMs` | 2000 | The logo stays at least this long once fully in, even when the game is ready sooner |
  | `LOADING_FADE_OUT_MS` | `fadeOutMs` | 600 | The fade out onto the game |
  | `LOADING_CONNECT_WAIT_MS` | `connectWaitMs` | 6000 | How long it waits for the first connection before lifting anyway (the slot then shows "Reconnecting…") |

  The platform site embeds the game in an iframe, so nginx sends no `X-Frame-Options`: its Content Security Policy lets only the platform sites of `PLATFORM_ORIGINS` frame it (compose: `CLIENT_PLATFORM_ORIGINS`, `http://localhost:5175` by default), and allows no inline script or style, so the page template (`build-templates/web-mobile/index.ejs`) loads Cocos with `boot.js` and its background with `theme.css` ([08-infrastructure.md](08-infrastructure.md#the-gateways-limits-and-headers)).

## Tests

| Command | What |
|---|---|
| `task client:test` | `tsc` type check (the project needs `temp/` from one editor run or build) and unit tests (Node test runner via `tsx`): frame codec, msgpack payloads, HTTP envelope, the game session (reload, a refused token ends it), launch parameters, socket handshake / heartbeat / backoff / resend / kick / auth loss (fake WebSocket and mocked timers), formatting, waiting on the store, the runtime config and the loading screen's hold, tumble geometry and playback steps, the slot flow (bets, auto play stops, free spins, resume, errors) with a fake presenter |
| `task client:e2e` | The client's own `net/` code against the running stack: a platform launch traded for a game session (once), game detail, `Welcome`, a spin decoded from msgpack, an idempotent retry over a second connection (which kicks the first), rounds and round detail, auth's player token refused, a rejected handshake |
| `task client:test:browser` | Headless Chrome against the served client, opened from a real launch URL (`?uitest=1` exposes `window.slotDemo`): the token leaves the address bar, the loading screen held for `holdMs` and gone before the intro is used, the intro and "Don't show again" (gone after a reload), a hint shown once, slot, the rules pages, bet, spin (the balance must match platform's wallet), turbo, auto play stopped early, bet history, Close; then a demo launch (`demo.flow.mjs`): the DEMO badge, no History, 10,000.00 credits, a spin, insufficient balance with credits left (no refill offered), the out-of-credits dialog and a refill the server refuses, shown. `CHROME_PATH`, `CLIENT_URL`; screenshots go to `UI_SHOTS` (default: the temp directory). The iframe on the platform site is tested by `task web:test:browser` |

## Engine notes

- **Spread of non-arrays**: the Cocos build compiles TypeScript with Babel in loose mode, which turns `[...x]` into `[].concat(x)`. That is only correct for arrays: a string, `Set` or iterator becomes a one-element array. Use `Array.from(x)`. Node tests do not see this; the UI test does.
- **npm packages**: the Cocos bundler cannot see the named exports of `@msgpack/msgpack`'s CommonJS entry, so `messages.ts` imports its ESM build by path (`@msgpack/msgpack/dist.esm/index.mjs`, typed by `types/msgpack.d.ts`).
- **Labels**: a label rendered to its own texture shows a faint box over its whole area. Regular-weight labels use `CacheMode.CHAR` (the shared glyph atlas, no box, no bold); bold labels keep the default mode. `label()` sets the cache mode last: changing it lays the text out at once, and with the default overflow that resizes the node to the text, which wrapping would then use as its width.
