# 11 Platform web (React) and game launch

English | [繁體中文](11-platform-web.zh-TW.md)

> **Phases 4.5.3 to 4.6.4 are done**: the catalog (see [10-platform.md](10-platform.md#lobby-game-catalog-and-announcements)), the site, the game launch and the game-only client in an iframe (below). **4.6.4** brings games in through providers ([13-provider-integration.md](13-provider-integration.md)); 4.6.4a, 4.6.4b and 4.6.4c are done.

Until phase 4.6 the Cocos client was both the platform (sign-in, lobby, member center, top-ups) and the game. Casino platforms split these. The **platform site** is an ordinary web app that owns the player's account, wallet and cashier and lists games. Each **game** is its own front end from a game provider, opened by a **launch URL** that carries a one-time token. This phase does the same:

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

`app/platform-web` is a Vite + React + TypeScript app with React Router and TanStack Query. Texts are in English and Traditional Chinese, following the browser and switchable in the header. The UI is built on Ant Design 6, styled like admin-web: one theme (violet primary, dark header) in `src/theme.ts`, an antd locale that follows the chosen language, and a small `styles.css` for the layout, the lobby cards and the mobile header.

| Route | Page |
|---|---|
| `/login`, `/register`, `/forgot` | Sign-in with a TOTP step (or a recovery code instead), registration with the email code, password reset. A sign-in with an unverified email shows the code step on the sign-in page; the password stays in the page's state, never in the URL or the history state. A signed-out visitor is sent to `/login` from any route but the lobby and demo play; at the top left, **Games** goes back to the lobby |
| `/` | Lobby from `GET /api/platform/v1/lobby` (signed out: `GET /api/platform/v1/games`, the same without the balance, under a header with Sign in and Register): announcements and games, each a card with its provider's icon (its initial without one). **Play** opens `/play/:code` (signed out, it signs in first and then opens the game); **Demo** opens `/demo/:code`; a game in maintenance shows a tag instead. A game whose provider gave its [info](13-provider-integration.md#game-info) has an ⓘ button: a dialog with its description (English when there is none in the language shown), RTP, volatility and maximum win, and Play |
| `/play/:code` | The game in an iframe under the site's header (phase 4.6.3, see [Playing in an iframe](#playing-in-an-iframe-463)) |
| `/demo/:code` | The same, in [demo play](#demo-play), signed in or not |
| `/member/profile`, `/member/security` | Nickname, password, TOTP setup and removal. Turning TOTP on shows the 10 recovery codes once, to copy, download (a text file) or print (only the codes and the account's email reach the paper). To close them the player types back one code, picked at random, from the saved copy with the list hidden; a wrong one keeps asking, and the list can be shown again. The check is in the browser and compares as auth does (case, dashes and spaces ignored, O as 0, I/L as 1); the codes are never stored in the browser. While TOTP is on the page shows how many codes are left (a warning at 3 or fewer), makes a new set with an app code, and turns TOTP off with an app code or a recovery code. A sign-in with a recovery code opens this page, which offers to set up a new authenticator in place of the lost one until the re-enroll window ends (the time is shown). The window's token is kept with the session, survives a token refresh and ends with a sign-out |
| `/member/wallet` | Ledger, filtered by type, 10 per page |
| `/member/bets` | Rounds from `GET /api/platform/v1/rounds` |
| `/member/topup` | Packs from payment; the order is polled every 2 s until it is credited, failed or expired. The header balance and the wallet pages refresh when it is credited. It shows how much the deposit limits still allow, and packs above that are marked instead of offered |
| `/member/limits` | Deposit limits per window (24 hours, 7 days, 30 days): the limit, used and remaining, and a pending raise with its time. The player sets or clears their own limits here (see [03-payment.md](03-payment.md#deposit-limits)) |

**Tokens.** The access token lives in memory only. The refresh token and the user are kept in `localStorage`, so a reload or a new tab stays signed in: the first request after a page load refreshes first. Refresh tokens rotate, and a second refresh with the same token would look like reuse and revoke the whole family. So concurrent requests share one refresh, and across tabs refreshes run one at a time under a Web Lock, each reading the latest token from storage first. Tabs follow each other through the `storage` event: a sign-out in one tab signs out all of them. A request that gets `TokenExpired` refreshes once and retries. A refresh the server refuses (4xx) ends the session; a network failure keeps it.

**Language.** English or 繁體中文: the browser's language at first (`zh*` → 繁體中文), then the one chosen in the header, kept in `localStorage` (`slotdemo.platform.lang`). The texts are in `src/locales/en.json` and `src/locales/zh-TW.json`, on i18next; errors are shown from their `code` ([07-protocol.md](07-protocol.md#texts-and-translations)).

**Runtime config.** The nginx image writes `config.js` (`window.__APP_CONFIG__`) at container start from `AUTH_URL`, `PLATFORM_URL` and `PAYMENT_URL`, so one image runs everywhere. An empty value keeps the docker-compose default on localhost. In compose they are set by `WEB_AUTH_URL`, `WEB_PLATFORM_URL` and `WEB_PAYMENT_URL`. A game's address is not part of it: it is the game's `launch_url` in platform's catalog. The site may frame only the games of `GAME_ORIGINS`, the launch URLs' origins (compose: `WEB_GAME_ORIGINS`, `http://localhost:5173` by default), so a new game host goes there too; the same start script builds the site's Content Security Policy from these URLs ([08-infrastructure.md](08-infrastructure.md#the-gateways-limits-and-headers)). nginx sends every unknown path to `index.html` (client-side routes) and never caches `config.js`.

```bash
task web:dev           # Vite dev server at http://localhost:5175 (backend from task backend:up; task docker:up serves the built site on this port)
task web:test          # type check and unit tests (session, HTTP refresh, i18n, sign-in with TOTP or a recovery code, recovery codes on the security page, lobby, game page)
task web:up            # nginx image at http://localhost:5175 (compose profile web)
task web:test:browser  # Playwright in the installed Chrome: a visitor's lobby and a demo launch (no token sent, a demo game session, the socket answered), then Play asking to sign in; sign up, lobby, wallet, top-up, reload, sign out and in, play in the iframe and close; TOTP with recovery codes (download, print, type one back, sign in with a code, replace the authenticator, a new set, turn off with a code)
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
    G->>P: POST /provider/launch/redeem {token} (signed)
    P->>P: delete the token (single use); refuse if tv ≠ auth:tv:{uid}
    P-->>G: {user_id, tv, game_code, lang}
    G-->>C: game session token (JWT signed by game, 2 h, carries tv)
    C->>G: WS Hello {game session token}, spins as today
```

- The launch token is random, single use and short lived, so a leaked URL is worth little; it never carries the player's auth token.
- The game session token is issued and checked by game alone (its own Ed25519 key). It carries the token version (`tv`) of the player JWT that asked for the launch, never a version read later: platform stores that `tv` with the launch token, refuses to redeem it if `auth:tv:{uid}` has moved on since, and returns it to game. Each spin still compares the session's `tv` with `auth:tv:{uid}`, so a ban or password change stops play, also for a launch token obtained with a stolen access token and redeemed after the change.
- Platform checks the game in its catalog (`games.status`, maintenance) before it issues a token.
- The game page tells its parent page when to close (`postMessage {type: "close"}`), and the platform site removes the iframe and refreshes the balance then.

### How it is built (4.6.2)

- **Catalog.** `games.launch_url` is the game's front end. The migration points `cosmic-cascade` at the local game client, `http://localhost:5173`; other environments set it with `platformctl game put` (`--launch-url`) or in the onboarding file. A game without one cannot be launched. The URL may carry its own query; the launch adds `launch` and `lang` to it.
- **Launch.** `POST /api/platform/v1/games/:code/launch` with `{lang}` (`en` or `zh-TW`, default `en`) answers `{url, expires_in: 60}`. A hidden or unknown game, or one without a launch URL, is `404 NotFound`; a game in maintenance is `503 Maintenance`. The token is 32 random bytes; Redis keeps the ticket `{user_id, tv, game_code, lang}` under `platform:launch:{SHA-256 of the token}`, so a copy of Redis holds no usable token.
- **Redeem.** `POST /api/platform/v1/provider/launch/redeem {token}`, signed by the game's provider ([13-provider-integration.md](13-provider-integration.md)), reads and deletes the key in one step (`GETDEL`), then compares `tv` with `auth:tv:{uid}`. Every refusal is `401 InvalidToken`, also a token for another provider's game. A redeemed token links the player to the provider. The game's status is not checked again: it was checked at launch, a minute at most before, and game enforces its own maintenance on every spin.
- **Game session.** `POST /api/game/v1/sessions {launch_token}` needs no token of its own and is limited to 30 calls a minute per IP. It answers `{token, token_type, expires_in: 7200, user_id, game_code, lang}`; a token platform refuses is `401 InvalidToken`. The token is signed with `game-jwt.key` (issuer `slotdemo-game`, audience `game-session`). game's REST API and the WebSocket `Hello` accept it; since 4.6.3 they accept nothing else (auth's player token is `401 InvalidToken`). Platform does not accept game session tokens.
- **Game client.** Opened with `?launch=`, it removes the token and language from the address bar, starts the session and opens the slot. The session token and its game are kept in `sessionStorage`, so it stays with that tab and a reload goes on playing. When the session ends the client asks the player to press Play again on the platform site.

### Playing in an iframe (4.6.3)

- **Play page.** `/play/:code` asks platform for the launch URL once per visit and shows the game in an iframe (16:9, the game's 1280×720 layout scaled to the page width) under the site's header, so the balance and the menu stay in view. **Back to the lobby** leaves it too.
- **Sandbox.** The iframe has `sandbox="allow-scripts allow-same-origin"`: the game runs scripts and keeps its own origin (its `sessionStorage` and the CORS calls to game need it), but cannot open popups or navigate the site's page.
- **Close message.** The site takes `{type: "close"}` only when it comes from its game iframe (`event.source` is the iframe's window) and from the launch URL's origin. It then goes back to the lobby, which removes the iframe and ends the game's socket. However the player leaves the play page (the close message, the back link, the browser's back or a header link), the site refetches the wallet, lobby, ledger and rounds. The message carries nothing secret, so the game posts it with target `*`.
- **Game only.** The Cocos client has no sign-in, lobby, member center or top-up screens any more, and calls game alone (see [05-game-client.md](05-game-client.md)). It keeps a bet history panel: the grid of a round is game detail, while the site's bet history lists the same rounds as money.
- **game.** It accepts only its own session tokens; `GET /api/game/v1/lobby` is gone (the lobby is platform's).
- **Phones.** The page is the same on a phone; opening the launch URL full page instead is possible (the client then closes its tab), but the site does not do it yet.

### Demo play

Phase 11.4: any listed game can be played for fun with virtual credits, without signing in.

- **Launch.** `POST /api/platform/v1/games/:code/demo {lang}` needs no token (30 a minute per IP) and answers a launch URL like a launch does. Its one-time ticket is `{demo: true, game_code, lang}`: no player, no token version. Redeemed, it links nobody to the provider ([13-provider-integration.md](13-provider-integration.md#api)).
- **Game.** game opens a demo session with its own virtual wallet of 10,000.00 credits, which expires with the session ([02-game-service.md](02-game-service.md#demo-play)). No spin reaches platform's wallet, ledger, rounds or reports. The client shows a DEMO badge, hides its bet history, and when the credits run out offers to refill them ([05-game-client.md](05-game-client.md)).
- **Site.** The play page is the same, with a "Demo · virtual credits" tag. Signed in, both buttons are on each card and in the info dialog; the header balance stays the real one.
- **Limits.** Every listed game is offered in demo: platform has no per-game flag yet, which a provider without demo play would need.

## Phases

| Phase | Scope |
|---|---|
| **4.5.3** platform catalog (done) | platform tables `games` (code, name, status, sort) and `announcements`; `GET /api/platform/v1/lobby` (games, announcements, balance); internal API to edit them (for admin, phase 5). game keeps its `/lobby` until 4.6.3 |
| **4.6.1** platform-web (done) | `app/platform-web`: Vite + React + TypeScript, React Router, TanStack Query, i18n (en / zh-TW), plain CSS (visuals stay minimal; later restyled with Ant Design). Sign-in with TOTP, register and email verification, password reset, lobby, member center (profile, security, wallet history, bet history from platform's rounds), top-ups through payment. nginx image with a generated `config.js`, compose service on port 5175. The **Play** button still opens the Cocos client as today |
| **4.6.2** game launch (done) | `games.launch_url` and the platform launch API with Redis tokens; game `POST /sessions`, its own session key and the WS handshake on the game token; game-client starts from `?launch=` |
| **4.6.3** game only (done) | game-client drops its sign-in, lobby, member center and top-up screens (and `auth`, `platform`, `payment` APIs); the platform site opens it in an iframe; a balance push reaches the game over its WebSocket as today. game accepts only game session tokens and its `/lobby` is removed. Bet history with the grid stays in the game (an in-game history panel) |
| **4.6.4a** providers (done) | `providers` and `games.provider_code`; the signed provider API (redeem, wallet, debit, credit, rollback, settle, own games), limited to the provider's games and the players it was sent; game calls it as provider `slotdemo`; a game session is bound to its game, and the client opens the game named by its session. See [13-provider-integration.md](13-provider-integration.md) |
| **4.6.4b** balance callbacks (done) | Platform sends providers the balance changes made outside their rounds (top-ups, adjustments) as signed callbacks, retried until taken; game takes them instead of subscribing to NATS |
| **4.6.4c** onboarding tools (done) | `providerctl`, now `platformctl` (onboarding through the internal API, test launches of games not listed yet) and `providercheck`, the conformance checker a provider runs against the platform |

Each phase is one PR. 4.5.3 and 4.6.1 do not change what players see in the Cocos client, so they can land in either order.

## Decisions

| Question | Choice | Why |
|---|---|---|
| Framework | React + Vite + TypeScript | Same stack as the admin web in phase 5 |
| Server state | TanStack Query | Caching, retries and refetch on focus without hand-written effects |
| Tokens in the browser | Access token in memory, refresh token in `localStorage`, as the Cocos client does today | Moving the refresh token to an `HttpOnly` cookie needs auth to set cookies and handle CSRF; noted as later hardening |
| Embedding the game | iframe on the platform site | Keeps the player on the platform's page and header; a phone layout may open it full page instead |
| Bet history | Platform shows its rounds (bet, win, time); the grid replay stays in the game | Platform owns money, game owns game detail, as between real platforms and providers |
| Balance while playing | The game shows it from spin results and its push; the platform site refetches on focus and when the player leaves the game | No second push channel needed for a demo |
| Tests | Vitest + Testing Library for components; browser flows with Playwright on the installed Chrome (no browser download) | Replaces the Cocos UI flows for the screens that move |

## Not in scope

- Server-side rendering and SEO.
- Moving the refresh token to a cookie (see above).
