# 11 Platform web (React) and game launch

English | [繁體中文](11-platform-web.zh-TW.md)

> **Phase 4.5.3 is done** (the catalog, see [10-platform.md](10-platform.md#lobby-game-catalog-and-announcements)). **Phase 4.6 is planned**: the rest of this page is the plan, and becomes the reference once it lands.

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
- The game page tells its parent page when to close (`postMessage {type: "close"}`), and the platform site refreshes the balance then.

## Phases

| Phase | Scope |
|---|---|
| **4.5.3** platform catalog (done) | platform tables `games` (code, name, status, sort) and `announcements`; `GET /api/platform/v1/lobby` (games, announcements, balance); internal API to edit them (for admin, phase 5). game keeps its `/lobby` until 4.6.3 |
| **4.6.1** platform-web | `app/platform-web`: Vite + React + TypeScript, React Router, TanStack Query, i18n (en / zh-TW), plain CSS (visuals stay minimal). Sign-in with TOTP, register and email verification, password reset, lobby, member center (profile, security, wallet history, bet history from platform's rounds), top-ups through payment. nginx image with a generated `config.js`, compose service on port 5175. The **Play** button still opens the Cocos client as today |
| **4.6.2** game launch | `games.launch_url` and the platform launch API with Redis tokens; game `POST /sessions`, its own session key and the WS handshake on the game token; game-client starts from `?launch=` |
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
