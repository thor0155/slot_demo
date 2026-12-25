# 13 Provider integration

English | [繁體中文](13-provider-integration.zh-TW.md)

The platform runs no games of its own. Every game comes from a **game provider**, a third-party studio or one of our own, and reaches players through the same integration: the platform lists the game, opens it for a player, and keeps the player's money; the provider runs the game and asks the platform to take bets and pay wins. Slot Demo's own game service is the first provider (`slotdemo`, game `cosmic-cascade`) and has no access the next provider would not have.

> **Phase 4.6.4.** 4.6.4a adds providers, the signed provider API and its scope checks; 4.6.4b adds balance callbacks to providers; 4.6.4c adds the onboarding command (now `platformctl`, over platform's gRPC API since 7.5b) and the conformance checker `providercheck` (see [Tools](#tools)).

```mermaid
sequenceDiagram
    participant W as Platform site
    participant P as platform
    participant C as Game front end (provider)
    participant G as Game server (provider)
    W->>P: POST /api/platform/v1/games/:code/launch
    P-->>W: launch_url?launch=<token>&lang=
    W->>C: open in an iframe
    C->>G: the launch token
    G->>P: POST /provider/launch/redeem {token} (signed)
    P-->>G: {user_id, tv, game_code, lang}
    Note over P: the player is now linked to the provider
    loop each round
        G->>P: debit / credit / rollback (signed)
        P-->>G: balance
    end
```

## Onboarding

| Step | Who | How |
|---|---|---|
| 1. Create the provider | Platform | `platformctl provider put acme --name "Acme Games" --callback-url https://acme.example/callbacks` (`PutProvider`): `--callback-url` (optional) receives its [balance callbacks](#balance-callbacks) |
| 2. Issue its secret | Platform | `platformctl provider secret acme` (`SetProviderSecret`): platform makes a random secret and shows it once. Hand it over through a safe channel. `--secret-file` imports one instead (32-128 printable characters); a new secret replaces the old one at once |
| 3. Register its games | Provider | `PUT /provider/games/:code {name, launch_url}`: a new game is **hidden**. Then `PUT /provider/games/:code/icon` with the game's [icon](#game-icons), and `PUT /provider/games/:code/info` with its [info](#game-info) |
| 4. Test the integration | Both | With the game still hidden: the platform issues a test launch for a **test player** (`platformctl game test-launch acme-slots --user 42 --operator ops-amy`), and the provider runs `providercheck` with it, then plays through its own game. A test launch works **once, within an hour**: the check and each play-through need one of their own |
| 5. List the game | Platform | `platformctl game put acme-slots --provider acme --name "Acme Slots" --launch-url https://acme.example/play` (`PutGame`, status `active` by default) |

A provider can be **suspended** (`platformctl provider put acme --status suspended`): its calls are refused with `401`, and its games stay listed but cannot be opened (`503 Maintenance`). A provider is removed (`platformctl provider delete acme`) only once it has no games.

Steps 1, 2 and 5 can also be written down in a file and applied with `platformctl apply -f FILE`: it puts each provider (with the secret in its `secret_file`), game (with its `icon` and `info`) and test player in place, and running it again puts the same values back. In the local stack, the one-shot `platform-onboard` service (and on Kubernetes the `platform-onboard` Job) runs it on every start with [`app/infra/onboard/slotdemo.yaml`](../app/infra/onboard/slotdemo.yaml): provider `slotdemo` with the secret from `.secrets/provider-slotdemo.key` that game signs with and game's callback URL (`http://game:8080/callbacks/v1/balance`), and its game `cosmic-cascade` with its icon and info. The catalog otherwise starts empty.

**Upgrading an existing stack.** The 4.6.4a migration removes every game and links each player who has rounds to `slotdemo`. Rounds left open by the upgrade finish only after `slotdemo` and its game are onboarded again: until then, game's recovery keeps retrying their credit or rollback and the platform refuses it with 404. Run onboarding (in compose, `platform-onboard`) right after the migration.

## Tools

**`platformctl`** (`app/backend/platform/cmd/platformctl`) is the platform's side of onboarding, through platform's internal gRPC API ([10-platform.md](10-platform.md#api)). It reaches platform at `--addr` (`PLATFORM_GRPC_ADDR`, default `127.0.0.1:9087`) with the internal token in `--token-file` (`INTERNAL_TOKEN_FILE`, default `.secrets/internal.token`). Locally run it with `task provider:ctl` (file paths relative to `app/backend/platform`); in a stack it is in the `platform-migrate` image (`docker compose run --rm platform-onboard <command>`).

```bash
SECRETS_DIR=$PWD/.secrets task provider:ctl -- apply -f ../../infra/onboard/slotdemo.yaml     # providers, games and test players from a file, as platform-onboard does (from the repository root)
task provider:ctl -- provider put acme --name "Acme Games" --callback-url https://acme.example/callbacks   # step 1
task provider:ctl -- provider secret acme                                                      # step 2: prints the secret once
task provider:ctl -- test-player add 42 --operator ops-amy --note "acme sandbox"               # once: account 42 is kept for testing
task provider:ctl -- game test-launch acme-slots --user 42 --operator ops-amy                  # step 4: a launch URL for test player 42, once, within an hour
task provider:ctl -- game put acme-slots --provider acme --name "Acme Slots" --launch-url https://acme.example/play   # step 5
task provider:ctl -- game icon acme-slots acme-slots.png                                       # an icon the provider sent some other way
task provider:ctl -- provider list | provider callbacks acme --status failed | provider resend acme 17 | provider unlink acme 42 | provider delete acme | game list | game delete acme-slots
```

An apply file names what to put in place; nothing it does not name is changed. `${VAR}` and `${VAR:-default}` take the environment's values:

```yaml
providers:
  - code: acme
    name: Acme Games
    status: active                       # or suspended
    callback_url: https://acme.example/callbacks
    secret_file: /secrets/acme.key       # optional: imported on every apply
games:
  - code: acme-slots
    provider: acme
    name: Acme Slots
    status: active                       # active, maintenance or hidden
    sort: 10
    launch_url: ${ACME_LAUNCH_URL:-https://acme.example/play}
    icon: acme-slots.png                 # optional, relative to the file
    info:                                # optional: the lobby's info dialog
      rtp_bp: 9620                       # 96.20%
      volatility: high                   # low, medium, high or very_high
      max_win_x: 5000
      description: { en: "Acme's classic fruit slot." }
test_players:
  - { user_id: 42, operator: ops-amy, note: acme sandbox }
```

`providercheck` is in `app/backend/pkg/cmd` and runs with `go run` (or the tasks below, from the repository root).

**`providercheck`** is the provider's side: it runs the checks a provider must pass before its game is listed and prints one line per check (`PASS`, `FAIL` or `SKIP`), exiting 1 if one failed.

```bash
task provider:check -- -provider acme -secret-file acme.key -game acme-slots \
    -callback-url https://acme.example/callbacks -launch-token <the launch parameter of the test launch URL>
task provider:check:slotdemo    # our own game against the local stack
```

| Checks | Needs | What passes |
|---|---|---|
| credential, clock | provider code and secret | a signed `GET /games` is accepted; the clock is within half of the 5-minute window |
| game, launch URL | `-game` | the game is the provider's; its launch URL answers below 400 |
| callback: signed, retried | `-callback-url` | a signed callback gets 2xx, and so does the same callback again; a redirect fails, as the platform does not follow one. The sample's `type` is `conformance_test`: a provider acknowledges a callback it has no use for |
| callback: bad signature, stale time, other provider | `-callback-url` | each is refused (any non-2xx; 401 is usual) |
| money | `-game` and `-launch-token` | redeem (and a second redeem refused), wallet, debit and its retry (same answer), credit closing the round, a rollback before its debit (no money moved), the debit then refused and a final credit of 0 closing that round, settle and its retry. The test player bets and wins one credit, so its balance ends where it started |

**Test players.** Test launches are issued only for player accounts kept for testing (`platformctl test-player add`, `PutTestPlayer`); any other player is refused (`Forbidden`). Redeeming a launch links the player to the provider for good, so a mistyped ID must not hand a real player's wallet to a provider still being onboarded. Each test launch is logged with its `operator`. `platformctl provider unlink` (`UnlinkPlayer`) takes a player away from a provider again; it is refused (`Conflict`) while the player has an open round on the provider's games, since credit and rollback need the link.

The money checks make the calls themselves, so they show the provider's credential, scope and the platform's answers working; the provider's own game server is tested by playing the game through the test launch.

## Signing requests

The provider API is at `/api/platform/v1/provider` (reachable from the provider's servers; the paths below follow this prefix). Every request carries three headers:

| Header | Value |
|---|---|
| `X-Provider` | The provider code, e.g. `slotdemo` |
| `X-Timestamp` | Unix time in seconds |
| `X-Signature` | `hex(HMAC-SHA256(secret, provider + "\n" + timestamp + "\n" + method + "\n" + path + "\n" + hex(SHA-256(body))))` |

- `path` is the full path with the query string, as sent (`/api/platform/v1/provider/wallets/42`).
- The body is hashed as sent; an empty body hashes the empty string.
- The secret is used as text, as it was handed over (not decoded).
- A timestamp more than 5 minutes from the platform's clock is refused. Within that window a captured request could be replayed; that changes nothing, since every money call is idempotent.
- Every refusal (unknown or suspended provider, no secret, bad signature, stale time) is the same `401 Unauthorized`.

Test vector: secret `secret`, provider `acme`, timestamp `1765584000`, `POST /api/platform/v1/provider/rounds/debit`, body `{"a":1}` → `e6368a8bcf31ced29268d093790f758386034c606969eb446812d71e86bb1ec4`.

Go providers can use `slotdemo/pkg/providerapi`: `providerapi.Transport` signs every request of an `http.Client`.

## API

| Method | Path | Body → answer |
|---|---|---|
| POST | `/launch/redeem` | `{token}` → `{user_id, tv, game_code, lang, demo}`: use up a launch token. Links the player to the provider. A demo launch answers `demo: true` with no `user_id` (see below) |
| GET | `/wallets/:uid` | `{user_id, balance}` |
| POST | `/rounds/debit` | `{user_id, game_code, round_id, tx_id, amount}` → `{tx_id, balance, entry_id}`: take a bet |
| POST | `/rounds/credit` | `{user_id, game_code, round_id, tx_id, amount, final}` → the same: pay a win, `final` closes the round |
| POST | `/rounds/rollback` | `{user_id, game_code, round_id, tx_id, ref_tx_id}` → the same: reverse a debit |
| POST | `/rounds/settle` | `{user_id, game_code, round_id, bet, win}` → `{balance, bet_entry_id, win_entry_id}`: a whole round in one call |
| GET | `/games` | The provider's own games, hidden ones included |
| PUT | `/games/:code` | `{name, launch_url}`: add a game (hidden) or update its name and launch URL. Never changes its status |
| PUT | `/games/:code/icon` | The image itself as the body (any `Content-Type`) → the game, with `icon_url`: set the game's [icon](#game-icons) |
| PUT | `/games/:code/info` | `{rtp_bp, volatility, max_win_x, description: {en, zh-TW}}` → the game, with `info`: set the game's [info](#game-info) |

The money calls and their rules (idempotency on `tx_id` and `round_id`, rollback before debit, closed rounds) are in [10-platform.md](10-platform.md#debit-credit-and-rollback). Amounts are int64 cents; `user_id` is a string. Answers use the usual envelope (`{data}` or `{error: {code, message}}`, see [07-protocol.md](07-protocol.md)).

**Demo launches.** The platform site offers every listed game in demo, to visitors too ([11-platform-web.md](11-platform-web.md#demo-play)). Its token redeems to `{demo: true, game_code, lang}`, with no player and no token version, and links nobody. The provider then plays the game with its own virtual credits and must make no wallet or round call for it: there is no player to make them for. Platform has no per-game flag for demo yet, so a provider that offers none should answer a demo session with an error its client shows.

**Retries.** A 4xx means the call was refused and nothing was written: retrying the same call gets the same answer. A timeout, network error or 5xx is an unknown outcome: retry with the same `tx_id` until there is an answer, or roll the debit back.

## Game icons

Each game has an icon the lobby shows: the provider uploads it (`PUT /provider/games/:code/icon`, signed like every call), and the platform keeps a copy and serves it itself. Players' browsers never reach the provider for it: the icon stays up when the provider's servers are down, the provider learns nothing about who browses the lobby, and the image players see is the one uploaded, not whatever the provider's URL serves later. Aggregator platforms do the same with the asset packs providers send them, from their own CDN.

| Rule | Why |
|---|---|
| PNG, JPEG or WebP, told by the image's content, not by its `Content-Type` | SVG is refused: it can carry script, and platform serves icons from its own origin |
| Square, 256 to 1024 pixels a side (512 × 512 recommended) | The lobby shows square cards |
| At most 256 KB | Lobby pages stay light |

A refused image gets `400` with the reason; a game of another provider, or none, gets `404`. A new icon replaces the old one at once, as a new name does.

Players fetch an icon at `GET /api/platform/v1/games/:code/icon?v=<version>`, without signing in (an `<img>` sends no token). The lobby's `icon_url` gives that path, relative to platform's origin; `v` comes from the icon's hash, so a new icon has a new URL and browsers may keep each one for good (`Cache-Control: immutable`). The icon of a hidden game is not served: its art stays private until the game is listed. If the provider sent the image some other way, the platform sets it with `platformctl game icon` (`SetGameIcon`).

## Game info

The lobby's info dialog shows what the provider says about its game: the RTP, the volatility, the maximum win and a short description. As with an icon, the provider gives it (`PUT /provider/games/:code/info`) and the platform keeps it in its catalog, so the lobby never asks the provider. It is the provider's word on its own math, the figures it had certified; the game's rules screen gives the same numbers from the game itself.

| Field | Rule |
|---|---|
| `rtp_bp` | Return to player in basis points, 1 to 10000: `9600` is 96.00%. Whole numbers, so no rounding between the two sides |
| `volatility` | `low`, `medium`, `high` or `very_high` |
| `max_win_x` | The maximum win, in total bets, 1 to 1,000,000 |
| `description` | A short text by language: `en` (required) and `zh-TW`, 1 to 400 characters each. The lobby shows English when there is none in the player's language |

Info out of these rules gets `400` with the reason; a game of another provider, or none, gets `404`. It replaces the old info at once; renaming the game (`PUT /provider/games/:code`) keeps it, and so does an admin's change to the game. A game without info has no info button in the lobby. The platform can set it too: `info` in an apply file, or `SetGameInfo`. The local stack's onboarding gives `cosmic-cascade`'s, and a test in game (`TestOnboardInfo`) checks that its RTP and maximum win match the math model.

## Balance callbacks

A player's balance also changes outside the provider's rounds: a top-up, an admin bonus or correction, the signup bonus when the wallet is made. The platform tells each provider the player is linked to (it redeemed a launch token for them) by POSTing a callback to the provider's `callback_url`:

```json
{"event": "balance.changed", "ledger_id": "5797", "user_id": "2133", "type": "admin_adjust",
 "amount": 50000, "balance_after": 1050000, "ref_type": "admin", "ref_id": "…", "created_at": "2026-12-12T17:38:19.837Z"}
```

- **Signed like the provider's own requests**, with the provider's code in `X-Provider` and its secret; `path` is the callback URL's path and query. Check it with `providerapi.Verify` and refuse anything else.
- **Answer 2xx** once the change is taken. Any other answer, a redirect or no answer within 10 seconds is retried after 5s, 10s, 20s… (at most 10 minutes apart) for 24 hours; after that the callback is `failed`.
- **At least once and not in order**: deduplicate by `ledger_id`, and do not trust the `balance_after` of a late callback over a newer balance. Slot Demo's game reads the balance again (`GET /wallets/:uid`) before pushing it to the player.
- **On Kubernetes, the callback URL must be let out.** platform's network policy lets it call only the addresses it names (deploy/bootstrap/base/network-policies/services.yaml, an allow list): game, for provider `slotdemo`. For a provider outside the cluster, add its callback host's address and port to platform's egress there (an `ipBlock`, port 443) when onboarding it, or its callbacks time out, are retried for 24 hours and end `failed`, with only a timeout in `provider callbacks`. Docker compose has no policies.
- **Only changes outside rounds**: a round's debit, credit and rollback answer the provider that made them, and another provider's rounds are not told. A suspended provider, or one with no `callback_url`, gets no callbacks.

Each callback is written in the same transaction as the ledger entry, one per provider, so it exists if and only if the change committed. Each provider's callbacks are sent by a delivery of its own, up to 10 at once, so callbacks to one provider do not wait for another's.

| Internal API (`ProviderService`) | `platformctl` | |
|---|---|---|
| `ListCallbacks {code, status, limit}` | `provider callbacks CODE [--status] [--limit]` | The provider's latest callbacks: status (`pending`, `delivered`, `failed`), attempts, last error, payload |
| `ResendCallback {code, id}` | `provider resend CODE ID` | Send a `failed` callback again, for another 24 hours |

## Scope

| Rule | Refusal |
|---|---|
| A launch token can be redeemed only by the provider of its game | `401 InvalidToken` (the token is used up) |
| Round calls name a game of the calling provider. The game's status does not matter, so rounds started before maintenance can be finished | `404 NotFound` "game not found" |
| A provider reaches a player only after redeeming a launch token for them | `404 NotFound` "player not found" |
| A game code belongs to one provider for good | `409 Conflict` |

Refusals do not say whether a game or player exists elsewhere, so one provider learns nothing about another's.

## What the provider keeps

The platform keeps the money; everything about the game is the provider's: its math, rounds and their grids, feature state (free spins), its own player sessions and its maintenance. A provider's session should be bound to the game it was launched for, as game's is (see [02-game-service.md](02-game-service.md)).

The platform's player JWT never reaches a provider: it only gets the launch token, and the player ID and token version the token stands for. The token version lets a provider stop play when the player's tokens are revoked (ban, password change); Slot Demo's game reads it from the shared Redis, which a third-party provider would not have.
