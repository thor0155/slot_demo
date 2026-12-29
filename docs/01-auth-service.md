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
| Tokens | Access token (15 minutes) + refresh token (rotated; a sign-in ends after 7 days idle or 30 days in all, whichever comes first) |
| Forgot password | Reset the password with an email code; all tokens are revoked afterwards |
| Profile | View/change nickname and the language of the mails, change password |
| Account status | `pending` / `active` / `banned` (set by admin through the internal gRPC API) |

## API

Public (prefix `/api/auth/v1`):

| Method | Path | Description |
|---|---|---|
| POST | `/register` | Register and send a verification code. `lang` (`en` or `zh-TW`), else the `Accept-Language` header, is the language of the account's mails. An email that already has an account is refused with `409 EmailTaken`, before any code is sent; a pending one is registered again |
| POST | `/register/verify` | Verify the email with the code **and the password**; returns tokens on success |
| POST | `/register/resend` | Resend the code (60-second cooldown) |
| POST | `/login` | Log in. Returns `{mfa_required: false, tokens}`, or for TOTP users `{mfa_required: true, mfa_token}` (short-lived), with `totp_reset_due_at` while a request to turn TOTP off is pending; once that is due, `{tokens, totp_reset: true}` |
| POST | `/login/mfa` | Complete login with `mfa_token` + a TOTP `code` or a `recovery_code` (exactly one); with a recovery code the tokens carry `reenroll` |
| POST | `/login/totp-reset` | With `mfa_token`, no app and no code: ask to turn TOTP off after 72 hours (202 `{due_at}`; see below) |
| POST | `/token/refresh` | Exchange a refresh token for a new token pair (rotation) |
| POST | `/logout` | Revoke the current refresh token family (204) |
| POST | `/password/forgot` | Send a password reset code |
| POST | `/password/reset` | Reset the password with the code (204) |
| GET | `/me` | Profile (login required); `totp_reset_due_at` while a request to turn TOTP off is pending |
| PATCH | `/me` | Change `nickname`, `lang` (the language of the mails), or both |
| POST | `/me/password` | Change password (requires the old password); signs out every session and returns a new token pair |
| POST | `/me/totp/setup` | Generate a TOTP secret and an `otpauth://` URI. While TOTP is on, only with the `reenroll_token` of a recovery-code sign-in |
| POST | `/me/totp/enable` | Enable TOTP after confirming one code (with a `reenroll_token`: replace the authenticator); returns the profile with `recovery_codes`, shown this once |
| POST | `/me/totp/disable` | Disable TOTP with a TOTP `code` or a `recovery_code`; the recovery codes are deleted |
| DELETE | `/me/totp/reset` | Cancel a pending request to turn TOTP off (any session) |
| POST | `/me/totp/recovery-codes` | Issue a new set of recovery codes (requires a TOTP code); the old set stops working |

Internal, for admin only: gRPC service `slotdemo.auth.v1.UserService` ([proto/slotdemo/auth/v1/user.proto](../app/backend/proto/slotdemo/auth/v1/user.proto)) on port 9090 (`go run`: 9081), with the internal token. The Gateway never routes it, and auth serves no `/internal` HTTP route. Conventions in [07-protocol.md](07-protocol.md#internal-grpc-apis).

| RPC | Description |
|---|---|
| `ListUsers` | Member list (keyword, status, paging; `ids`: up to 100 IDs, for admin's online players) |
| `GetUser` | Member details (including the latest 20 logins); `NotFound` |
| `SetUserStatus` | Ban (`BANNED`) or unban (`ACTIVE`). Banning increments `token_version` and revokes all refresh tokens. A member not verified yet: `FailedPrecondition` (`Conflict`) |
| `ResetUserTotp` | Turn a member's TOTP off for support: the secret, the recovery codes and the re-enroll window go, every token is revoked, and the member is mailed. The `idempotency_key` is stored in `totp_resets` in the reset's transaction, so it exists exactly when the reset committed: a retry with it answers `replayed`, mails nothing more and never resets again (not even after the member turned TOTP back on); a request that loses a race with the same key replays too, and the key of another member is `InvalidArgument`. After the commit the sign-out runs first and the mail last (a slow mail server cannot keep the member signed in), both even if the caller gave up. TOTP off: `FailedPrecondition` (`Conflict`); `NotFound` |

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
    A->>R: SET NX auth:verify_cd:register:{email} (60 s cooldown)
    A->>R: HSET auth:verify:register:{email} (hash, attempts, 10 min)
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
3. TOTP enabled → return `{mfa_required: true, mfa_token}` (5 minutes, single use, stored in Redis). If the player's own request to turn TOTP off has come due, this sign-in turns it off instead and returns tokens ([below](#no-authenticator-and-no-recovery-code-turning-totp-off-by-email)).
4. `POST /login/mfa`: verify the TOTP code (one time step of drift allowed either way; used steps are recorded to prevent replay), or spend a recovery code → return tokens.

A sign-in with TOTP on, from the password to the tokens (a recovery code instead of the app's code: [below](#recovery-codes)):

```mermaid
sequenceDiagram
    participant C as Client
    participant A as auth
    participant R as Redis
    participant D as MySQL
    C->>A: POST /login (email, password)
    A->>D: users by email
    alt locked, wrong password or unknown email
        A->>D: bad password: failed_login_count +1 (the 5th locks 15 min)<br/>login_logs = bad_password / locked
        A-->>C: 401 InvalidCredentials (the same for each)
    else not verified or banned
        A-->>C: 403 EmailNotVerified / AccountBanned
    else TOTP on
        A->>R: HSET auth:mfa:{mfa_token} uid, n=0 (5 min)
        A-->>C: 200 {mfa_required, mfa_token}
    end
    C->>A: POST /login/mfa (mfa_token, code)
    A->>R: auth:mfa:{mfa_token} n +1 (Lua)
    A->>D: users by uid
    alt token unknown, expired or past 5 attempts, or the player no longer active with TOTP on
        A-->>C: 401 InvalidToken (sign in again)
    end
    A->>A: open the sealed secret
    A->>R: INCR auth:totp_fail:{uid} (before checking, 15 min from the first)
    alt past 5 failures
        A->>D: login_logs = mfa_failed
        A-->>C: 429 TooManyRequests
    end
    A->>A: VerifyTOTP: the current step, or one before or after
    A->>R: SET NX auth:totp_used:{uid}:{step} (90 s)
    alt wrong code, or its step used already (a replay)
        A->>D: login_logs = mfa_failed
        A-->>C: 400 InvalidOTP (try again with the same mfa_token)
    else right and fresh
        A->>R: DEL auth:totp_fail:{uid}, DEL auth:mfa:{mfa_token}
        A->>D: one transaction: last_login_*, failed_login_count = 0,<br/>login_logs = success, refresh token
        A-->>C: 200 {tokens}
    end
```

### Recovery codes

- Enabling TOTP issues 10 codes, returned once in `recovery_codes` and never again. Each is 80 random bits in Crockford base32, shown as `xxxx-xxxx-xxxx-xxxx`; input ignores case, dashes and spaces, and reads O as 0 and I/L as 1.
- Only the SHA-256 of a code is stored (`totp_recovery_codes`). With 80 random bits a fast hash is enough: there is nothing to guess from.
- A code works once, in place of a TOTP code, at `/login/mfa` and `/me/totp/disable`. Wrong codes count toward the same failure limit as TOTP codes (and the 5 attempts of an `mfa_token`).
- A login with a code is logged as `recovery_code`, and the player gets a mail saying so, with the number of codes left. Turning TOTP off with a code mails the player too. A code is spent in the same transaction as what it was used for (the login log and tokens, or turning TOTP off), so an error does not lose it. A mail that fails is logged and does not fail the request.
- `/me/totp/recovery-codes` replaces the set; it takes a TOTP code only, so someone holding only the old codes cannot get new ones. Disabling TOTP deletes the codes.
- `/me` (and the TOTP responses) include `recovery_codes_left` while TOTP is on.
- A sign-in with a code opens the **re-enroll window** (`auth.totpReenrollWindow`, 30 minutes by default). Its token response carries `reenroll: {token, until}`; only the hash of the token is kept (`auth:totp_reenroll:{uid}`), and a later recovery-code sign-in replaces it. With `reenroll_token` in the body, `/me/totp/setup` and `/me/totp/enable` work although TOTP is on. The window belongs to that sign-in, not to the player: another session of the player (an access token left on a shared computer, say) has no token and gets `409`. Confirming the new app's code replaces the secret, voids the old codes, issues a new set, closes the window and mails the player. Turning TOTP off closes it too. Whoever has the password and one code can do the same; the mails after the sign-in and after the replacement are what tells the player.

#### From a lost authenticator to signing in again

The player's path, from getting the codes and losing the authenticator to having two-step verification working again on a new device:

```mermaid
flowchart TD
    subgraph S0["0 · Get the codes (when turning TOTP on, not at registration)"]
        on["Security page: turn on two-step verification<br/>POST /me/totp/setup, scan, POST /me/totp/enable"] --> ten["10 recovery codes, shown this once<br/>(auth keeps only their hashes)"]
        ten --> keep["Copy, download or print them, then type one back<br/>(platform-web asks before closing them);<br/>keep them off the phone (password manager, printout)<br/>A new set any time with an app code"]
    end

    keep --> start(["Authenticator lost<br/>(phone lost or reset, app deleted)"])
    start --> login

    subgraph S1["1 · Sign in"]
        login["Email + password<br/>POST /login"] --> pw{"Password right<br/>and account not locked?"}
        pw -- no --> pwfail["401 InvalidCredentials<br/>(5 failures lock 15 min)"]
        pwfail --> login
        pw -- yes --> token["mfa_required + mfa_token<br/>(5 min, 5 attempts)"]
    end

    token --> mfa["Second step: the page asks for<br/>the authenticator's code"]
    mfa --> has{"Has a saved<br/>recovery code?"}
    has -- no --> stuck(["Ask on the sign-in page to turn TOTP off<br/>(72-hour wait, mails), or contact support,<br/>who check who is asking (*)"])

    subgraph S2["2 · Recovery code step"]
        enter["Switch to 'Use a recovery code' at once<br/>(no failed app code needed)<br/>POST /login/mfa {recovery_code}"]
        enter --> tok{"mfa_token still valid?<br/>(each try uses one of its 5)"}
        tok -- no --> expired["401 InvalidToken"]
        expired --> login
        tok -- yes --> lim{"Under the failure limit?<br/>(guards against guessing: 5 wrong<br/>codes in 15 min, app or recovery)"}
        lim -- no --> wait["429 TooManyRequests:<br/>wait up to 15 min, then sign in again<br/>(the mfa_token lasts only 5 min)"]
        wait --> login
        lim -- yes --> ok{"Code well-formed,<br/>issued to this player<br/>and unused?"}
        ok -- no --> wrong["400 InvalidOTP<br/>(counts as a failure)"]
        wrong --> enter
        ok -- yes --> spend["One transaction: spend the code,<br/>login_logs = recovery_code, issue tokens"]
        spend --> mail1["Mail: a code was used,<br/>N left"]
    end

    has -- yes --> enter

    mail1 --> win["Re-enroll window opens for this client:<br/>tokens carry reenroll {token, until}<br/>(30 min, auth.totpReenrollWindow)"]

    subgraph S3["3 · Replace the authenticator"]
        win --> page["Security page, opened right after the sign-in:<br/>Set up a new authenticator"]
        page --> intime{"Window still open?"}
        intime -- no --> again{"Another recovery<br/>code left?"}
        intime -- yes --> setup["Scan with the new device<br/>POST /me/totp/setup {reenroll_token}"]
        setup --> code["Type the new app's code<br/>POST /me/totp/enable {code, reenroll_token}"]
        code --> open2{"Window still open?"}
        open2 -- no --> again
        open2 -- yes --> confirm{"Code from the<br/>new app right?"}
        confirm -- no --> retry["400 InvalidOTP: type it again<br/>(old authenticator and codes still valid)"]
        retry --> code
        confirm -- yes --> replaced["The new secret replaces the old one,<br/>old codes void, 10 new codes,<br/>window closes"]
        replaced --> mail2["Mail: authenticator replaced"]
        mail2 --> fresh["Copy or download<br/>the new codes, then save"]
    end

    again -- "yes: sign in again,<br/>a new window" --> login
    again -- no --> stuck
    fresh --> done(["Two-step verification on again with the new device,<br/>and a new set of codes"])
```

The second step of the sign-in offers "Use a recovery code" from the start: a player who knows the authenticator is gone switches at once, without failing an app code first. The failure limit only guards against guessing; app codes and recovery codes count together, so wrong app codes typed first eat into it.

One recovery code is enough to get back in: the sign-in with it opens the re-enroll window, in which the player sets up a new authenticator without a code from the lost one. Until the new app's code is confirmed nothing changes, so a setup left unfinished keeps the old authenticator and the codes left.

(*) A player with no recovery code left has two ways back: ask on the sign-in page to turn TOTP off, which takes effect after a 72-hour wait ([below](#no-authenticator-and-no-recovery-code-turning-totp-off-by-email)), or ask support, who turn it off at once after checking who is asking ([04-admin-service.md](04-admin-service.md#player-totp-reset)). Then the player signs in with the password and turns it on again. Players see the count and a warning at 3 or fewer (platform-web), and every mail after a recovery-code sign-in says how many are left.

What auth does on the recovery code step:

```mermaid
sequenceDiagram
    participant C as Client
    participant A as auth
    participant R as Redis
    participant D as MySQL
    participant M as SMTP
    C->>A: POST /login/mfa {mfa_token, recovery_code}
    A->>R: mfa token: attempts +1 (at most 5), read uid
    A->>D: user active, TOTP on?
    A->>D: BEGIN
    A->>R: auth:totp_fail:{uid} +1 (before checking)
    alt at the failure limit
        A->>D: ROLLBACK
        A->>D: login_logs = mfa_failed
        A-->>C: 429 TooManyRequests
    else under the limit
        A->>A: normalize the code, SHA-256
        A->>D: UPDATE totp_recovery_codes SET used_at<br/>WHERE user, hash, used_at IS NULL
        alt no row updated (wrong or used)
            A->>D: ROLLBACK
            A->>D: login_logs = mfa_failed
            A-->>C: 400 InvalidOTP
        else one row updated
            A->>R: delete totp_fail
            A->>D: users.last_login_*, login_logs = recovery_code,<br/>refresh token
            A->>D: COMMIT
            A->>R: delete the mfa token
            A->>R: SET auth:totp_reenroll:{uid} = hash of a new token (30 min)
            A->>M: mail: a code was used, N left
            A-->>C: 200 {tokens, reenroll: {token, until}}
        end
    end
```

### No authenticator and no recovery code: turning TOTP off by email

A player with neither the app nor a code can still get back in alone, slowly, so the owner can stop someone else doing it:

- At the second step of a sign-in (after the right password) platform-web offers "No recovery codes either?". `POST /login/totp-reset {mfa_token}` (it counts as an attempt of the `mfa_token`, which stays usable) records a request in `totp_reset_requests`, due after `auth.totpResetWait` (72 hours by default), and mails the player: when it takes effect, from which IP, and how to cancel. Asking again while one is pending answers the same request, without a new mail or a later time.
- While it is pending, `/login` answers `totp_reset_due_at` with the `mfa_token`, and `/me` carries `totp_reset_due_at`. platform-web shows it on every page of a signed-in session, with a way to cancel: `DELETE /me/totp/reset` (any session; the player is mailed; `409` with none pending).
- A password change or reset cancels it too (mailed), as does any other change of TOTP: turning it on, off, replacing the authenticator, or support's reset. So whoever asked needs the password at the moment it comes due, and the owner, warned by the mail, stops it by signing in with the app and cancelling it, or by changing the password.
- It takes effect at the first password sign-in after the wait; no job runs it, and nothing changes until then. That sign-in turns TOTP off as support does (secret, recovery codes, re-enroll window, every token), mails the player, and answers the tokens with `totp_reset: true` and no second step; it is logged as `totp_reset`. platform-web goes to the security page to turn it on again.

```mermaid
sequenceDiagram
    participant C as Client
    participant A as auth
    participant D as MySQL
    participant M as Mail
    C->>A: POST /login {email, password}
    A-->>C: mfa_required, mfa_token
    C->>A: POST /login/totp-reset {mfa_token}
    A->>D: totp_reset_requests: pending, due in 72 h
    A->>M: "Request to turn off two-step verification" (when, IP, how to cancel)
    A-->>C: 202 {due_at}
    alt the owner cancels (any signed-in session, or a password change)
        C->>A: DELETE /me/totp/reset
        A->>D: status = cancelled
        A->>M: "reset cancelled"
    else 72 hours later
        C->>A: POST /login {email, password}
        A->>D: one transaction: TOTP off, codes cleared,<br/>tokens revoked, status = done
        A->>M: "Two-step verification was turned off"
        A-->>C: tokens, totp_reset: true (no second step)
    end
```

### Refresh token rotation and reuse detection

- Every refresh invalidates the old token and issues a new one in the same `family_id`.
- **Two limits, whichever comes first.** Each new token expires 7 days after it is issued (`auth.refreshTTL`), so a player idle for 7 days signs in again; a player who keeps refreshing would otherwise stay signed in for ever. So a sign-in also ends 30 days after it began (`auth.sessionMaxAge`, `AUTH_SESSION_MAX_AGE`; `0` turns it off), however often it is refreshed: the first token sets the family's `session_expires_at`, every rotation copies it, and no token expires after it. After that the refresh answers `401 InvalidToken`, and the player signs in again with the password (and TOTP). This bounds how long a stolen refresh token, or a sign-in left on another computer, stays usable.
- If an **already invalidated** refresh token arrives (a sign it may have been stolen), the whole family is revoked immediately and the player must log in again.
- The database stores only the SHA-256 hash of refresh tokens.

How the platform site and auth refresh, from an expired access token to the retried request:

```mermaid
sequenceDiagram
    participant W as platform-web (a tab)
    participant L as localStorage and Web Lock
    participant S as a service
    participant A as auth
    participant D as MySQL
    participant R as Redis
    W->>S: a request with the access token
    S-->>W: 401 TokenExpired (after 15 min)
    W->>L: take the lock slotdemo.platform.refresh (one tab at a time)<br/>read the refresh token (another tab may have rotated it)
    W->>A: POST /token/refresh {refresh_token}
    A->>D: one transaction: the row of its SHA-256, FOR UPDATE
    alt no such token
        A-->>W: 401 InvalidToken
    else revoked already (a reuse: it may be stolen)
        A->>D: revoke the whole family (log: reuse detected)
        A-->>W: 401 InvalidToken
    else expired (7 days idle) or past the session end (30 days)
        A-->>W: 401 InvalidToken
    else the player is not active (banned)
        A-->>W: 401 InvalidToken
    else valid
        A->>D: a new token in the same family:<br/>expires_at = the earlier of now + 7 days and session_expires_at (copied)<br/>the old one: revoked_at, replaced_by
        A->>R: SET auth:tv:{uid} (the token version)
        A-->>W: 200 {access_token, refresh_token, expires_in}
        W->>L: save the new refresh token, release the lock
        W->>S: the same request again, with the new access token
    end
    Note over W,L: on a 4xx other than 429 the tab clears the session: the sign-in page
```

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
| `users` | id, email (unique), password_hash, nickname, lang, status, totp_secret_enc, totp_enabled, token_version, failed_login_count, locked_until, last_login_at, last_login_ip, created_at |
| `refresh_tokens` | id, user_id, family_id, token_hash (unique), expires_at, session_expires_at, revoked_at, replaced_by, user_agent, ip, created_at |
| `totp_recovery_codes` | id, user_id, code_hash (SHA-256; unique with user_id), used_at, created_at |
| `totp_resets` | idempotency_key (primary key), user_id, created_at: support TOTP resets, for a retry |
| `totp_reset_requests` | id, user_id, status (pending/cancelled/done), due_at, ip, created_at, updated_at: the players' own requests to turn TOTP off |
| `login_logs` | id, user_id, ip, user_agent, result (success/bad_password/locked/mfa_failed/recovery_code/totp_reset), created_at |

- `totp_secret_enc`: encrypted with AES-256-GCM; the key comes from an environment variable.

## Redis keys

| Key | Purpose | TTL |
|---|---|---|
| `auth:verify:{purpose}:{email}` | Code hash and attempt count (purpose: register / reset) | 10 minutes |
| `auth:verify_cd:{purpose}:{email}` | Resend cooldown | 60 seconds |
| `auth:mfa:{mfa_token}` | Pending second step | 5 minutes |
| `auth:totp_setup:{uid}` | The new TOTP secret (sealed) between `/me/totp/setup` and `/me/totp/enable` | 10 minutes |
| `auth:totp_used:{uid}:{step}` | TOTP replay protection | 90 seconds |
| `auth:totp_reenroll:{uid}` | The re-enroll window of a recovery-code sign-in: the SHA-256 of its token | 30 minutes (`auth.totpReenrollWindow`) |
| `auth:totp_fail:{uid}` | TOTP attempts since the last success (counted before checking, so concurrent requests cannot bypass the limit) | 15 minutes from the first attempt |
| `auth:tv:{uid}` | Token version | none |
| `auth:rl:{scope}:{key}` | Rate limits (per IP or per player) | per rule |

## Rate limits

| Endpoint | Limit |
|---|---|
| `/register`, `/password/forgot` | 10 per IP per hour |
| `/login` | 20 per IP per minute; 5 consecutive failures per account lock it for 15 minutes |
| `/register/verify`, `/login/mfa`, `/login/totp-reset`, `/password/reset` | 30 per IP per minute; at most 5 attempts per code / mfa_token |
| `/token/refresh`, `/logout` | 60 per IP per minute |
| `/me/password`, `/me/totp/*` | 10 per player per minute |
| Any TOTP or recovery code check (`/login/mfa`, `/me/totp/enable`, `/me/totp/disable`, `/me/totp/recovery-codes`) | 5 consecutive wrong codes per player block TOTP checks for 15 minutes (`429`) |

`auth.rateLimitMultiplier` scales every rate limit above, per IP and per player alike (not the account lockout or the TOTP failure limit). It is 1 by default (the values above); the development stacks (docker-compose, `go run`) use 20 so repeated test runs are not throttled.

`/register`, `/register/resend` and `/password/forgot` answer `202 {"status":"accepted"}` whether or not the email exists.

## Keys and secrets

Read from files: `jwtPrivateKeyFile` / `jwtPublicKeyFile` (Ed25519 PEM), `totpKeyFile` (base64 AES-256 key) and `internalTokenFile`. In development `task keys:generate` creates them in `<repo>/.secrets/` (git-ignored), mounted at `/secrets` in containers; in Kubernetes they come from a Secret.

## Tests

- Unit tests in go-framework: `security` (Argon2id, TOTP with the RFC 6238 vectors, AES-GCM), `authx` (expiry, token version, audience, foreign keys, `alg=none`), `httpx`.
- End-to-end: `task auth:e2e` against a running stack; reads verification mails through the Mailpit API. Covers registration (an email with an account refused, its password unchanged), enumeration-safe responses, lockout, refresh rotation and reuse detection, verification requiring the current password, TOTP (including replay and the failure limit), recovery codes (login, single use, new set, disabling TOTP, the shared failure limit, replacing the authenticator in the re-enroll window, refused to another session), the request to turn TOTP off by email (pending, cancelled by a session or a password change), password change/reset, mails in the account's language (registered in, then switched while signed in) and the internal ban flow over gRPC (`AUTH_GRPC_ADDR`, 127.0.0.1:9081). The gRPC server's unit tests (`internal/handler`, a MySQL container) cover the messages, the field rules, the error codes and the internal token; `internal/service/totpreset` (a MySQL container, a clock it sets) covers the wait, taking effect, cancelling, and two sign-ins at the moment it comes due; `internal/service/sessions` (MySQL and Redis containers) covers the sign-in that takes it: tokens that verify, the `totp_reset` log, and nothing with a wrong password or a banned account.

## Email

- In development, mail goes to **Mailpit** (view it at `http://127.0.0.1:8025`).
- Switching to a real mail service only needs SMTP settings (`SMTP_HOST`, `SMTP_PORT`, `SMTP_USERNAME`, `SMTP_PASSWORD`, `SMTP_FROM`); no code changes.
- **Sending** is [go-mail](https://github.com/wneessen/go-mail)'s: it signs in by the strongest mechanism the server offers, and adds the `Date` and `Message-ID` headers. The request's context bounds connecting to the server; once connected, each step of the exchange is bounded by `SMTP_TIMEOUT` (10 seconds), so a mail whose request is cancelled midway may still go out. `SMTP_TLS` says how the connection is encrypted: `mandatory` (STARTTLS, and no mail when the server does not offer it: the default, so that a missing setting never sends a code or a password in the clear), `implicit` (TLS from the start, port 465 as a rule), `opportunistic` (STARTTLS when offered, which whoever sits between can strip) or `none`. Mailpit speaks no TLS, so docker compose, the local Kubernetes overlay (`backend-env` in `deploy/apps/overlays/local/kustomization.yaml`; base keeps `mandatory`) and `go run` (`server.local.yaml`) set `none`; a real mail service needs `mandatory` or `implicit`. An unknown value stops auth at start.
- Mails are in the language of the player's account, `users.lang` (`en` or `zh-TW`): the one they registered in (`lang` in the request, else `Accept-Language`; any `zh*` is 繁體中文, anything else English), then the one they choose while signed in (platform-web's language switch sends `PATCH /me`). A mail to an account is never in the language of the request that caused it: a notice to an existing account, or a reset code asked for by anyone, is in the account's own language.
- The texts are in `internal/service/mails/locales/en.json` and `zh-TW.json`, read by go-i18n: Go templates for the values (`{{.Code}}`) and CLDR plural forms where a text counts (`{"one": …, "other": …}`). A unit test checks both files have the same messages and placeholders.
