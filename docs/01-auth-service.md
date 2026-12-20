# 01 Auth service (auth)

English | [繁體中文](01-auth-service.zh-TW.md)

Owns the whole lifecycle of a player's identity: registration → email verification → login (with optional TOTP) → issuing, rotating and revoking tokens. Other services only **verify** tokens; they never call back to auth.

## Features

| Feature | Description |
|---|---|
| Registration | Email + password + nickname. Creates a `pending` account and sends a 6-digit verification code |
| Email verification | On success the account becomes `active` and the player is logged in (tokens are returned) |
| Login | Email + password; if TOTP is enabled, a second step is required |
| TOTP two-factor authentication | RFC 6238 (Google Authenticator and similar), optional for players |
| Recovery codes | 10 single-use codes issued with TOTP, for a lost authenticator ([below](#recovery-codes)) |
| Tokens | Access token (15 minutes) + refresh token (7 days, rotated) |
| Forgot password | Reset the password with an email code; all tokens are revoked afterwards |
| Profile | View/change nickname, change password |
| Account status | `pending` / `active` / `banned` (set by admin through the internal gRPC API) |

## API

Public (prefix `/api/auth/v1`):

| Method | Path | Description |
|---|---|---|
| POST | `/register` | Register and send a verification code |
| POST | `/register/verify` | Verify the email with the code **and the password**; returns tokens on success |
| POST | `/register/resend` | Resend the code (60-second cooldown) |
| POST | `/login` | Log in. Returns `{mfa_required: false, tokens}`, or for TOTP users `{mfa_required: true, mfa_token}` (short-lived) |
| POST | `/login/mfa` | Complete login with `mfa_token` + a TOTP `code` or a `recovery_code` (exactly one) |
| POST | `/token/refresh` | Exchange a refresh token for a new token pair (rotation) |
| POST | `/logout` | Revoke the current refresh token family (204) |
| POST | `/password/forgot` | Send a password reset code |
| POST | `/password/reset` | Reset the password with the code (204) |
| GET | `/me` | Profile (login required) |
| PATCH | `/me` | Change nickname |
| POST | `/me/password` | Change password (requires the old password); signs out every session and returns a new token pair |
| POST | `/me/totp/setup` | Generate a TOTP secret and an `otpauth://` URI |
| POST | `/me/totp/enable` | Enable TOTP after confirming one code; returns the profile with `recovery_codes`, shown this once |
| POST | `/me/totp/disable` | Disable TOTP with a TOTP `code` or a `recovery_code`; the recovery codes are deleted |
| POST | `/me/totp/recovery-codes` | Issue a new set of recovery codes (requires a TOTP code); the old set stops working |

Internal, for admin only: gRPC service `slotdemo.auth.v1.UserService` ([proto/slotdemo/auth/v1/user.proto](../app/backend/proto/slotdemo/auth/v1/user.proto)) on port 9090 (`go run`: 9081), with the internal token. The Gateway never routes it, and auth serves no `/internal` HTTP route. Conventions in [07-protocol.md](07-protocol.md#internal-grpc-apis).

| RPC | Description |
|---|---|
| `ListUsers` | Member list (keyword, status, paging; `ids`: up to 100 IDs, for admin's online players) |
| `GetUser` | Member details (including the latest 20 logins); `NotFound` |
| `SetUserStatus` | Ban (`BANNED`) or unban (`ACTIVE`). Banning increments `token_version` and revokes all refresh tokens. A member not verified yet: `FailedPrecondition` (`Conflict`) |

## Flows

### Registration and verification

```mermaid
sequenceDiagram
    participant C as Client
    participant A as auth
    participant R as Redis
    participant M as Mailpit/SMTP
    C->>A: POST /register
    A->>A: create users (status=pending)<br/>generate a 6-digit code
    A->>R: SET auth:verify:{email} (hash, 10 min)
    A->>M: send mail
    A-->>C: 202
    C->>A: POST /register/verify (email, password, code)
    A->>R: compare the hash, attempts ≤ 5
    A->>A: check the password
    A->>R: delete the code
    A->>A: status=active, issue tokens
    A-->>C: 200 {tokens}
```

Registering a pending email again replaces its password and nickname, so a player who mistyped can start over. Verification therefore also checks the **current** password: otherwise whoever registered last could have the mailbox owner activate an account with a password the owner never chose (account takeover / pre-hijacking). A wrong password counts as an attempt on the code but does not use it up.

### Login (with TOTP)

1. `POST /login`: verify the password (Argon2id). Five consecutive failures lock the account for 15 minutes. While locked, every attempt (even with the right password) gets the same `401 InvalidCredentials` as an unknown email, so a lockout does not reveal that the email is registered; the login log records `locked`.
2. TOTP not enabled → return tokens directly.
3. TOTP enabled → return `{mfa_required: true, mfa_token}` (5 minutes, single use, stored in Redis).
4. `POST /login/mfa`: verify the TOTP code (one time step of drift allowed either way; used steps are recorded to prevent replay), or spend a recovery code → return tokens.

### Recovery codes

- Enabling TOTP issues 10 codes, returned once in `recovery_codes` and never again. Each is 80 random bits in Crockford base32, shown as `xxxx-xxxx-xxxx-xxxx`; input ignores case, dashes and spaces, and reads O as 0 and I/L as 1.
- Only the SHA-256 of a code is stored (`totp_recovery_codes`). With 80 random bits a fast hash is enough: there is nothing to guess from.
- A code works once, in place of a TOTP code, at `/login/mfa` and `/me/totp/disable`. Wrong codes count toward the same failure limit as TOTP codes (and the 5 attempts of an `mfa_token`).
- A login with a code is logged as `recovery_code`, and the player gets a mail saying so, with the number of codes left. Turning TOTP off with a code mails the player too. A code is spent in the same transaction as what it was used for (the login log and tokens, or turning TOTP off), so an error does not lose it. A mail that fails is logged and does not fail the request.
- `/me/totp/recovery-codes` replaces the set; it takes a TOTP code only, so someone holding only the old codes cannot get new ones. Disabling TOTP deletes the codes.
- `/me` (and the TOTP responses) include `recovery_codes_left` while TOTP is on.

### Refresh token rotation and reuse detection

- Every refresh invalidates the old token and issues a new one in the same `family_id`.
- If an **already invalidated** refresh token arrives (a sign it may have been stolen), the whole family is revoked immediately and the player must log in again.
- The database stores only the SHA-256 hash of refresh tokens.

## Token design

The access token is a JWT signed with **Ed25519 (EdDSA)**:

```json
{
  "iss": "slotdemo-auth",
  "aud": "player",
  "sub": "1234567890",
  "tv": 3,
  "jti": "01J…",
  "iat": 1765180800,
  "exp": 1765181700
}
```

- auth holds the private key; game holds only the public key and verifies on its own, without calling auth.
- `tv` (token version): incremented on ban or password reset and written to Redis `auth:tv:{uid}`. Verifiers compare the claim with the Redis value and reject on mismatch, so even access tokens stop working immediately.
- Admin tokens are issued by the admin service with a **different key** and `aud: admin`, fully isolated from players.

## Tables (auth_db)

| Table | Main columns |
|---|---|
| `users` | id, email (unique), password_hash, nickname, status, totp_secret_enc, totp_enabled, token_version, failed_login_count, locked_until, last_login_at, last_login_ip, created_at |
| `refresh_tokens` | id, user_id, family_id, token_hash (unique), expires_at, revoked_at, replaced_by, user_agent, ip, created_at |
| `totp_recovery_codes` | id, user_id, code_hash (SHA-256; unique with user_id), used_at, created_at |
| `login_logs` | id, user_id, ip, user_agent, result (success/bad_password/locked/mfa_failed/recovery_code), created_at |

- `totp_secret_enc`: encrypted with AES-256-GCM; the key comes from an environment variable.

## Redis keys

| Key | Purpose | TTL |
|---|---|---|
| `auth:verify:{purpose}:{email}` | Code hash and attempt count (purpose: register / reset) | 10 minutes |
| `auth:verify_cd:{purpose}:{email}` | Resend cooldown | 60 seconds |
| `auth:mfa:{mfa_token}` | Pending second step | 5 minutes |
| `auth:totp_used:{uid}:{step}` | TOTP replay protection | 90 seconds |
| `auth:totp_fail:{uid}` | TOTP attempts since the last success (counted before checking, so concurrent requests cannot bypass the limit) | 15 minutes from the first attempt |
| `auth:tv:{uid}` | Token version | none |
| `auth:rl:{scope}:{key}` | Rate limits (per IP or per player) | per rule |

## Rate limits

| Endpoint | Limit |
|---|---|
| `/register`, `/password/forgot` | 10 per IP per hour |
| `/login` | 20 per IP per minute; 5 consecutive failures per account lock it for 15 minutes |
| `/register/verify`, `/login/mfa`, `/password/reset` | 30 per IP per minute; at most 5 attempts per code / mfa_token |
| `/token/refresh`, `/logout` | 60 per IP per minute |
| `/me/password`, `/me/totp/*` | 10 per player per minute |
| Any TOTP or recovery code check (`/login/mfa`, `/me/totp/enable`, `/me/totp/disable`, `/me/totp/recovery-codes`) | 5 consecutive wrong codes per player block TOTP checks for 15 minutes (`429`) |

`auth.rateLimitMultiplier` scales every rate limit above, per IP and per player alike (not the account lockout or the TOTP failure limit). It is 1 by default (the values above); the development stacks (docker-compose, `go run`) use 20 so repeated test runs are not throttled.

`/register`, `/register/resend` and `/password/forgot` answer `202 {"status":"accepted"}` whether or not the email exists.

## Keys and secrets

Read from files: `jwtPrivateKeyFile` / `jwtPublicKeyFile` (Ed25519 PEM), `totpKeyFile` (base64 AES-256 key) and `internalTokenFile`. In development `task keys:generate` creates them in `<repo>/.secrets/` (git-ignored), mounted at `/secrets` in containers; in Kubernetes they come from a Secret.

## Tests

- Unit tests in go-framework: `security` (Argon2id, TOTP with the RFC 6238 vectors, AES-GCM), `authx` (expiry, token version, audience, foreign keys, `alg=none`), `httpx`.
- End-to-end: `task auth:e2e` against a running stack; reads verification mails through the Mailpit API. Covers registration, enumeration-safe responses, lockout, refresh rotation and reuse detection, verification requiring the current password, TOTP (including replay and the failure limit), recovery codes (login, single use, new set, disabling TOTP, the shared failure limit), password change/reset and the internal ban flow over gRPC (`AUTH_GRPC_ADDR`, 127.0.0.1:9081). The gRPC server's unit tests (`internal/handler`, a MySQL container) cover the messages, the field rules, the error codes and the internal token.

## Email

- In development, mail goes to **Mailpit** (view it at `http://127.0.0.1:8025`).
- Switching to a real mail service only needs SMTP settings; no code changes.
