# 11 Platform web (React) and game launch

English | [繁體中文](11-platform-web.zh-TW.md)

> **Phases 4.5.3, 4.6.1 and 4.6.2 are done**: the catalog (see [10-platform.md](10-platform.md#lobby-game-catalog-and-announcements)), the site and the game launch (below). **4.6.3 is planned**: the Cocos client still has its own sign-in, lobby and member center, and the game opens in a new tab rather than an iframe.

Today the Cocos client is both the platform (sign-in, lobby, member center, top-ups) and the game. Casino platforms split these. The **platform site** is an ordinary web app that owns the player's account, wallet and cashier and lists games. Each **game** is its own front end from a game provider, opened by a **launch URL** that carries a one-time token. This phase does the same:

- **platform-web** (new, React): sign-in, lobby, member center, top-ups. It talks to auth, platform and payment.
- **game-client** (Cocos): the slot game only. The platform site opens it with a launch URL, and it talks only to game.
- **game** no longer trusts the platform's player tokens: it redeems the launch token with platform and issues its own game session.

```mermaid
flowchart LR
    web["platform-web (React)<br/>sign-in, lobby, member, top-up"]
    cocos["game-client (Cocos)<br/>slot only"]
    auth["auth"]
    platform["platform"]
    payment["payment"]
    game["game"]
    web -- "/api/auth" --> auth
    web -- "/api/platform<br/>wallet, catalog, launch" --> platform
    web -- "/api/payment" --> payment
    web -- "opens launch URL<br/>(iframe)" --> cocos
    cocos -- "redeem launch token, WS spins" --> game
    game -- "internal: redeem, debit/credit" --> platform
```

## The site (4.6.1)

`app/platform-web` is a Vite + React + TypeScript app with React Router and TanStack Query. Texts are in English and Traditional Chinese, following the browser and switchable in the header. The CSS is plain and minimal.

| Route | Page |
|---|---|
| `/login`, `/register`, `/forgot` | Sign-in with a TOTP step, registration with the email code, password reset. A sign-in with an unverified email shows the code step on the sign-in page; the password stays in the page's state, never in the URL or the history state. A signed-out visitor is sent to `/login` from any other route |
| `/` | Lobby from `GET /api/platform/v1/lobby`: announcements and games. **Play** asks platform for the game's launch URL and opens it in a new tab (an iframe from 4.6.3); a game in maintenance shows a tag instead |
| `/member/profile`, `/member/security` | Nickname, password, TOTP setup and removal |
| `/member/wallet` | Ledger, filtered by type, 10 per page |
| `/member/bets` | Rounds from `GET /api/platform/v1/rounds` |
| `/member/topup` | Packs from payment; the order is polled every 2 s until it is credited, failed or expired. The header balance and the wallet pages refresh when it is credited |

**Tokens.** The access token lives in memory only. The refresh token and the user are kept in `localStorage`, so a reload or a new tab stays signed in: the first request after a page load refreshes first. Refresh tokens rotate, and a second refresh with the same token would look like reuse and revoke the whole family. So concurrent requests share one refresh, and across tabs refreshes run one at a time under a Web Lock, each reading the latest token from storage first. Tabs follow each other through the `storage` event: a sign-out in one tab signs out all of them. A request that gets `TokenExpired` refreshes once and retries. A refresh the server refuses (4xx) ends the session; a network failure keeps it.

**Runtime config.** The nginx image writes `config.js` (`window.__APP_CONFIG__`) at container start from `AUTH_URL`, `PLATFORM_URL` and `PAYMENT_URL`, so one image runs everywhere. An empty value keeps the docker-compose default on localhost. In compose they are set by `WEB_AUTH_URL`, `WEB_PLATFORM_URL` and `WEB_PAYMENT_URL`. A game's address is not part of it: it is the game's `launch_url` in platform's catalog. nginx sends every unknown path to `index.html` (client-side routes) and never caches `config.js`.

```bash
task web:dev     # Vite dev server at http://localhost:5175 (stack from task docker:up)
task web:test    # type check and unit tests (session, HTTP refresh, i18n, sign-in)
task web:up      # nginx image at http://localhost:5175 (compose profile web)
task web:ui      # Playwright in the installed Chrome: sign up, lobby, wallet, top-up, reload, sign out and in
```

## Game launch

```mermaid
sequenceDiagram
    participant W as platform-web
    participant P as platform
    participant C as game-client
    participant G as game
    W->>P: POST /api/platform/v1/games/:code/launch (player token)
    P->>P: one-time launch token in Redis (60 s: user, token version tv of the player's JWT, game, language)
    P-->>W: {url: "{game launch_url}?launch=…&lang=…"}
    W->>C: open the URL in an iframe
    C->>G: POST /api/game/v1/sessions {launch_token}
    G->>P: POST /internal/v1/launch/redeem {token}
    P->>P: delete the token (single use); refuse if tv ≠ auth:tv:{uid}
    P-->>G: {user_id, tv, game_code, lang}
    G-->>C: game session token (JWT signed by game, 2 h, carries tv)
    C->>G: WS Hello {game session token}, spins as today
```

- The launch token is random, single use and short lived, so a leaked URL is worth little; it never carries the player's auth token.
- The game session token is issued and checked by game alone (its own Ed25519 key). It carries the token version (`tv`) of the player JWT that asked for the launch, never a version read later: platform stores that `tv` with the launch token, refuses to redeem it if `auth:tv:{uid}` has moved on since, and returns it to game. Each spin still compares the session's `tv` with `auth:tv:{uid}`, so a ban or password change stops play, also for a launch token obtained with a stolen access token and redeemed after the change.
- Platform checks the game in its catalog (`games.status`, maintenance) before it issues a token.
- The game page tells its parent page when to close (`postMessage {type: "close"}`), and the platform site refreshes the balance then (with the iframe of 4.6.3; until then the game has its own tab).

### How it is built (4.6.2)

- **Catalog.** `games.launch_url` is the game's front end. The migration points `cosmic-cascade` at the local game client, `http://localhost:5173`; other environments set it with `PUT /internal/v1/games/:code` (`launch_url`). A game without one cannot be launched. The URL may carry its own query; the launch adds `launch` and `lang` to it.
- **Launch.** `POST /api/platform/v1/games/:code/launch` with `{lang}` (`en` or `zh-TW`, default `en`) answers `{url, expires_in: 60}`. A hidden or unknown game, or one without a launch URL, is `404 NotFound`; a game in maintenance is `503 Maintenance`. The token is 32 random bytes; Redis keeps the ticket `{user_id, tv, game_code, lang}` under `platform:launch:{SHA-256 of the token}`, so a copy of Redis holds no usable token.
- **Redeem.** `POST /internal/v1/launch/redeem {token}` reads and deletes the key in one step (`GETDEL`), then compares `tv` with `auth:tv:{uid}`. Every refusal is `401 InvalidToken`. The game's status is not checked again: it was checked at launch, a minute at most before, and game enforces its own maintenance on every spin.
- **Game session.** `POST /api/game/v1/sessions {launch_token}` needs no token of its own and is limited to 30 calls a minute per IP. It answers `{token, token_type, expires_in: 7200, user_id, game_code, lang}`; a token platform refuses is `401 InvalidToken`. The token is signed with `game-jwt.key` (issuer `slotdemo-game`, audience `game-session`). game's REST API and the WebSocket `Hello` accept it, and until 4.6.3 also auth's player token, so the Cocos sign-in keeps working. Platform does not accept game session tokens.
- **Game client.** Opened with `?launch=`, it removes the token and language from the address bar, starts the session and opens the slot. The session token is kept in `sessionStorage`, so it stays with that tab and a reload goes on playing. The **Lobby** button closes the tab, and when the session ends the client asks the player to press Play again on the platform site.
- **Platform site.** Play opens the tab in the click itself (so popup blockers let it through), cuts its `opener` so the game page cannot reach back into the site, and then sends it to the launch URL. Until the iframe of 4.6.3, the balance is fetched again when the player comes back to the site's tab.

## Phases

| Phase | Scope |
|---|---|
| **4.5.3** platform catalog (done) | platform tables `games` (code, name, status, sort) and `announcements`; `GET /api/platform/v1/lobby` (games, announcements, balance); internal API to edit them (for admin, phase 5). game keeps its `/lobby` until 4.6.3 |
| **4.6.1** platform-web (done) | `app/platform-web`: Vite + React + TypeScript, React Router, TanStack Query, i18n (en / zh-TW), plain CSS (visuals stay minimal). Sign-in with TOTP, register and email verification, password reset, lobby, member center (profile, security, wallet history, bet history from platform's rounds), top-ups through payment. nginx image with a generated `config.js`, compose service on port 5175. The **Play** button still opens the Cocos client as today |
| **4.6.2** game launch (done) | `games.launch_url` and the platform launch API with Redis tokens; game `POST /sessions`, its own session key and the WS handshake on the game token; game-client starts from `?launch=` |
| **4.6.3** game only | game-client drops its sign-in, lobby, member center and top-up screens (and `auth`, `platform`, `payment` APIs); the platform site opens it in an iframe; a balance push reaches the game over its WebSocket as today. game's `/lobby` is removed. Bet history with the grid stays in the game (an in-game history panel) |

Each phase is one PR. 4.5.3 and 4.6.1 do not change what players see in the Cocos client, so they can land in either order.

## Decisions

| Question | Choice | Why |
|---|---|---|
| Framework | React + Vite + TypeScript | Same stack as the admin web in phase 5 |
| Server state | TanStack Query | Caching, retries and refetch on focus without hand-written effects |
| Tokens in the browser | Access token in memory, refresh token in `localStorage`, as the Cocos client does today | Moving the refresh token to an `HttpOnly` cookie needs auth to set cookies and handle CSRF; noted as later hardening |
| Embedding the game | iframe on the platform site | Keeps the player on the platform's page and header; a phone layout may open it full page instead |
| Bet history | Platform shows its rounds (bet, win, time); the grid replay stays in the game | Platform owns money, game owns game detail, as between real platforms and providers |
| Balance while playing | The game shows it from spin results and its push; the platform site refetches on focus and when the game closes | No second push channel needed for a demo |
| Tests | Vitest + Testing Library for components; browser flows with Playwright on the installed Chrome (no browser download) | Replaces the Cocos UI flows for the screens that move |

## Not in scope

- A second game or provider (the catalog supports it; one game is enough to show the flow).
- Server-side rendering and SEO.
- Moving the refresh token to a cookie (see above).
