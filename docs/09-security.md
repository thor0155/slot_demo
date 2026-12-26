# 09 Security design

English | [繁體中文](09-security.zh-TW.md)

A summary of the security measures across systems; see each service's document for details.

## Authentication

| Item | Approach |
|---|---|
| Password hashing | Argon2id with the OWASP baseline (m=19 MiB, t=2, p=1), a unique salt per password; unknown accounts cost the same time as wrong passwords |
| Password rules | At least 8 characters, with letters and digits |
| Email verification | 6-digit code, valid for 10 minutes, stored only as a hash, at most 5 attempts; activation also requires the account's current password, so re-registering a pending email cannot plant someone else's password |
| Two-factor authentication | TOTP (RFC 6238): optional for players, mandatory for admins; secrets encrypted with AES-256-GCM; replay protection; 5 consecutive wrong codes per user block TOTP checks for 15 minutes |
| Login protection | 5 consecutive failures lock the account for 15 minutes (a locked account answers like an unknown email); per-IP rate limits, plus per-player limits on password change and TOTP endpoints (the client IP comes from the TCP peer unless the proxy is listed in `trustedProxies`, so `X-Forwarded-For` cannot be spoofed); login history |
| Account enumeration | Forgot password and resend code return the same response for unknown emails, and a locked account signs in like an unknown one. Registration does not: an email that has an account is refused at once (`EmailTaken`), so a player who forgot learns it and signs in. That tells anyone whether an email is registered, a trade-off most sites make; registration's rate limit keeps such probing slow |

## Tokens

| Item | Approach |
|---|---|
| Signing | Ed25519 (EdDSA); players and admins use different keys and `aud` values |
| Access token | 15 minutes |
| Refresh token | 7 days, rotated on every use; reuse detection revokes the whole family; only hashes are stored |
| Immediate revocation | `token_version` kept in Redis, incremented on ban or password change/reset; the store only ever raises a version, so a login racing a ban cannot revive old tokens |

## Between services

| Item | Approach |
|---|---|
| Internal APIs | gRPC on port 9090, which the gateway never routes; requires the internal token (`authorization: Bearer`, compared in constant time) |
| Provider API | Each game provider signs every request with its own secret (HMAC-SHA256 over provider, time, method, path and body; 5-minute window). Secrets are sealed at rest with AES-256-GCM. A provider reaches only its own games and the players who opened them ([13-provider-integration.md](13-provider-integration.md)) |
| K8s | Network policies deny everything in `slot-demo` by default, both ways; each workload is allowed only what it serves and calls ([08-infrastructure.md](08-infrastructure.md#network-policies)): a gRPC port only its callers (platform: admin, payment and the onboarding Job; auth, game and payment: admin), an HTTP port only Envoy, Prometheus and the services that call it, MySQL the services and their migrations, Redis the services, NATS game, platform, admin and NACK, Mailpit's SMTP auth and Alertmanager, and no pod the internet. `k8s:apply` first checks that the cluster enforces them. The namespace enforces Pod Security `restricted`, so the cluster refuses any pod that may run as root, gain privileges or keep capabilities ([08-infrastructure.md](08-infrastructure.md#pod-security)); every workload, the sites' nginx and the data stores included, runs as a user of its own. Secrets live in Secrets |
| Events | On Kubernetes, NATS lets in only its users: game, platform and admin by password, NACK by NKEY (the server holds only its public key), each allowed only its own subjects ([08-infrastructure.md](08-infrastructure.md#nats-users-and-permissions)), so a service broken into cannot forge another's events or change the streams (`resources/helm/nats.yaml`). Replies come back on a prefix per user (`_INBOX_game.>` and so on), which only that user may subscribe to, so one broken into cannot read the answers sent to the others either (admin's pulled `platform.round.closed` events, NACK's API replies). Compose's NATS publishes no port and stays open |
| Caches and sessions | Every service signs in to Redis as its own user, allowed only the keys under its own prefix (`game:*` and so on; game, payment and platform may also read auth's token versions, `auth:tv:*`), without the dangerous and admin commands or SCAN, in compose as on Kubernetes ([08-infrastructure.md](08-infrastructure.md#redis-users)): a service broken into cannot read or change another's sessions, codes and limits, nor list their keys. A client not signed in may only PING |

## Game and wallet

| Risk | Countermeasure |
|---|---|
| Tampered outcomes | Outcomes are generated only on the server with `crypto/rand`; the client only presents them |
| Double debit/credit | Unique indexes on `req_id` (namespaced per player) and `idempotency_key`; a retry returns the original result |
| Concurrent races | game locks the player's state row and platform the wallet row (`SELECT … FOR UPDATE`, then the round); one spin at a time per player (Redis lock, released only by its owner) |
| Floating point errors | Money is always int64 (cents) |
| Accounting audit | The ledger is append-only and can rebuild balances; every round is fully recorded, and every platform call is idempotent on its transaction ID, with a recovery worker finishing rounds left half done |
| Script abuse | One spin at a time and one connection per player (no minimum spin interval yet) |
| Unauthenticated sockets | The first WebSocket message must be a valid `Hello`; anything else closes the connection (handshake rejected) |
| Long-lived sockets after a ban | Before every spin the session's token version is checked against auth's; a banned player, or one who changed their password, is disconnected |
| Forged top-ups | Credit only on the server-side callback; HMAC signature, amount check, idempotent state machine; the mock checkout link carries an HMAC of the order ID, so other players' orders cannot be paid or failed by guessing IDs; the payment service credits only through game's internal deposit API, idempotent on `payment:{order_id}`, so retries never credit twice |

## Admin web

| Item | Approach |
|---|---|
| Permissions | RBAC, checked by the backend on every request; hiding buttons in the frontend is only for usability |
| Audit | Every write records the operator, before/after values, reason and IP |
| Large adjustments | Above the approval threshold, another admin who could make the adjustment approves it, never the one who asked ([two-person approval](04-admin-service.md#two-person-approval)) |
| Sensitive actions | A fresh TOTP code (step-up), even within a session ([step-up](04-admin-service.md#step-up)) |
| Network | On Kubernetes the admin site answers only the allowed networks: the Gateway refuses anyone else with `403` before admin-web ([network allowlist](04-admin-service.md#network-allowlist)) |
| Token storage | Access token in memory; refresh token in an HttpOnly + Secure + SameSite=Strict cookie |

## General web security

- All input is validated against a schema (gin binding + validator); database queries are always parameterized (GORM).
- CORS allows only configured origins.
- Response headers: each site's nginx sets a Content Security Policy (what the page may load, connect to and frame, and who may frame it), `X-Content-Type-Options`, `Referrer-Policy`, and `X-Frame-Options` on the sites nothing frames; on Kubernetes the Gateway adds HSTS to every response ([08-infrastructure.md](08-infrastructure.md#the-gateways-limits-and-headers)).
- Rate limits: on Kubernetes the Gateway caps each site at 600 requests a minute per client address before a request reaches a service, in front of the services' own limits per endpoint.
- Error responses do not leak internals (stack traces go only to logs).
- Secrets are never committed: `.env` and `.secrets/` are in `.gitignore`; only `.env.example` is provided.
