# 04 Admin service (admin)

English | [繁體中文](04-admin-service.zh-TW.md)

Provides the API for the admin web: the admins' own account system, member management, wallet adjustments, bet queries and live monitoring. admin **never accesses** the auth, game or platform databases directly; it uses their internal APIs and NATS events.

## Admin accounts and permissions

- Fully separate from players: its own `admin_users` table and its own JWT key (`aud: admin`).
- **TOTP is mandatory**: the first login must enroll TOTP, and every login after that requires a code.
- The first super admin is created by migrate from the environment variables `ADMIN_BOOTSTRAP_EMAIL` and `ADMIN_BOOTSTRAP_PASSWORD`.

### Sign-in and sessions (phase 5.1)

```mermaid
sequenceDiagram
    participant W as admin-web
    participant A as admin
    W->>A: POST /auth/login {email, password}
    alt TOTP set up
        A-->>W: {mfa_required, mfa_token}
        W->>A: POST /auth/login/mfa {mfa_token, code}
    else first login, or after a reset
        A-->>W: {enroll_required, enroll_token, secret, otpauth_uri}
        Note over W: QR code and the key, scanned into an authenticator
        W->>A: POST /auth/totp/enable {enroll_token, code}
    end
    A-->>W: {access_token, admin} + Set-Cookie admin_refresh (HttpOnly, SameSite=Strict, Path=/api/admin/v1/auth)
```

| Point | Approach |
|---|---|
| No session without TOTP | A password alone never signs in: the answer is the next step, a code or an enrollment. The `mfa_token` / `enroll_token` lives 5 minutes in Redis and allows 5 codes. Enrollment keeps the secret only once a code from it is right |
| Codes | Replayed codes are refused (one use per admin and 30 s step); 5 wrong codes block TOTP checks for 15 minutes |
| Passwords | 5 wrong passwords lock the account for 15 minutes; a locked, disabled or unknown account answers like a wrong password (`InvalidCredentials`), with the same hashing cost |
| Access token | 15 minutes, `aud: admin`, its own Ed25519 key (`admin-jwt.key`), checked with the token version. Every request loads the admin, so a role is never read from a stale token |
| Refresh token | 12 hours, rotated on every refresh with reuse detection (a rotated token presented again revokes its family). It is an HttpOnly cookie sent to `/api/admin/v1/auth` only, never in a body; `/auth/refresh` and `/auth/logout` also need the `X-Requested-With` header, which a cross-site form cannot send. `ADMIN_COOKIE_SECURE=false` only for a plain HTTP stack |
| Same origin | admin-web's nginx proxies `/api/admin/` to admin (Vite does it in development), so the cookie is first-party |
| Password change | `PUT /me/password` checks the current password, ends every other session and returns a new one |
| TOTP secrets | Sealed with AES-256-GCM under `admin-totp.key`, a key apart from the players' |

### Step-up

Phase 9.1. A sensitive action needs a fresh TOTP code, even within a session: a stolen access token, or a computer left signed in, is not enough to move money or change admins.

| Point | Approach |
|---|---|
| Which actions | A wallet adjustment, a member's ban or unban, a member's TOTP reset, a new admin, an admin's new name, role or status, and an admin's TOTP reset. The permission is checked first: an admin who may not do it gets `403 Forbidden`, not a request for a code |
| Without a grant | `403 StepUpRequired`. admin-web then asks for a code in a dialog and sends the action again (the same body, so an adjustment keeps its idempotency key); Cancel leaves the action refused |
| The grant | `POST /me/step-up {code}` checks the code as at sign-in (no replay; wrong codes count toward the same 5-in-15-minutes block) and answers `{step_up_token, until}`, good for `stepUpWindow` (`ADMIN_STEP_UP_WINDOW`, 5 minutes). The token goes in the `X-Step-Up` header; one code covers every sensitive action until then |
| Whose it is | Redis keeps only the hash of the token, `admin:stepup:{admin_id}:{hash}`, with the admin's token version. The grant belongs to the client that typed the code: another session of the admin has no token. A password change, a new role or status and a TOTP reset bump the token version, which ends the grant with the sessions. admin-web keeps the token in memory only and drops it on sign-out |
| Audit | Each grant is logged as `admin.step_up`, besides the actions themselves |

### Managing admins (phase 5.1)

A super admin creates admins with an email, a name, a role and an initial password to hand over; the new admin enrolls TOTP on the first login. A super admin can rename an admin, change their role, disable or enable them, and reset their TOTP (a lost phone). A new role or status, and a TOTP reset, end the admin's sessions at once. Admins cannot change their own role or status, nor reset their own TOTP, and the last active super admin cannot be demoted or disabled (checked under a lock of the super admins, so two super admins demoting each other at once cannot both succeed).

**First super admin.** After its migrations, `admin-migrate` creates one when `admin_users` is empty and `ADMIN_BOOTSTRAP_EMAIL` is set (with `ADMIN_BOOTSTRAP_PASSWORD`). When `admin_users` is empty and no email is set, it **fails** (exit code 1) with what to do: a back office nobody can sign in to is caught at deployment, not at the first sign-in. Compose does not start admin then, and on Kubernetes the migrate Job fails the rollout. Production leaves `ADMIN_BOOTSTRAP_TOTP_FILE` unset, so that admin enrolls TOTP on the first login. The compose stack sets it to `.secrets/admin-bootstrap.totp` (from `task keys:generate`), so the first super admin (`admin@slotdemo.local` / `admin_dev_pw1`) starts enrolled with a secret the tests know; add that secret to an authenticator app to sign in by hand.

| Where `admin-migrate` runs | `ADMIN_BOOTSTRAP_EMAIL` / `ADMIN_BOOTSTRAP_PASSWORD` not given | Result |
|---|---|---|
| Docker Compose (`app/docker-compose.yaml`) | Compose fills in `admin@slotdemo.local` / `admin_dev_pw1` and the TOTP file `/secrets/admin-bootstrap.totp` | Created with those values, TOTP already enrolled |
| The local Kubernetes overlay (`deploy/migration/overlays/local`) | The overlay sets `admin@slotdemo.local`, a random password from the Secret `admin-bootstrap` (Infisical) and the TOTP secret of `app-secrets` ([docs/08, Secrets](08-infrastructure.md#secrets)) | Created with those values, TOTP already enrolled; `task k8s:admin` prints them |
| Elsewhere (`go run ./cmd/migrate`, another Kubernetes overlay) | `configs/migrate*.yaml` defaults the email to empty | With no admin yet: **migrate fails**. With admins: nothing to do |

- There is no built-in default account: only the compose file supplies one, for development. Override it in `.env` (`ADMIN_BOOTSTRAP_EMAIL`, `ADMIN_BOOTSTRAP_PASSWORD`); set `ADMIN_BOOTSTRAP_TOTP_FILE=` (empty) to enroll TOTP with a QR code on the first login instead.
- The password must meet the policy (8-128 characters with letters and digits); otherwise migrate fails.
- The variables only count while `admin_users` is empty. Once an admin exists, they are not even read (nor the TOTP files): they neither add an admin nor change a password, and stale or removed values never fail a deployment. Other admins are created in admin-web (**Admins**), or with the admin CLI below.
- When migrate failed for want of them, set them and run `admin-migrate` again (the migrations already applied are skipped), or create the admin with `admin create`.
- Any error of migrate or of the admin CLI ends the process with exit code 1.

**Admin CLI.** The migrate image also carries two commands that work on the database alone, for whoever can run that image: a first admin without the bootstrap variables, and the way back in when no super admin can sign in (a forgotten password, a lost phone, a disabled or demoted account). The password comes from stdin (`--password-stdin`) or `ADMIN_PASSWORD`, never from a flag, which would land in the shell history and the process list.

```bash
# a new admin (default --role super_admin, --name "Super Admin"); TOTP is enrolled on the first login
echo 'S3curePass' | docker compose -f app/docker-compose.yaml run --rm -T admin-migrate \
  admin create --email boss@example.com --password-stdin

# get an admin back in: any of a new password, TOTP cleared, enabled again (and the login lockout cleared), a new role
docker compose -f app/docker-compose.yaml run --rm -T -e ADMIN_PASSWORD='N3wPass99' admin-migrate \
  admin reset --email boss@example.com --password --totp --activate
```

| Command | Flags | Notes |
|---|---|---|
| `admin create` | `--email` (required), `--name`, `--role`, `--password-stdin`, `--reason` | Works whether or not admins exist; an email already used is refused (use `admin reset`) |
| `admin reset` | `--email` (required), `--password-stdin` or `--password` (from `ADMIN_PASSWORD`), `--totp`, `--activate`, `--role`, `--reason` | At least one change; a reset that changes nothing (already active, unlocked and in that role) is refused and the sessions stay. The last active super admin cannot be demoted. Ends the admin's sessions: refresh tokens at once; access tokens already issued keep working until they expire (`accessTTL`, 15 minutes), since the CLI does not reach Redis; an open dashboard closes within 15 seconds, as it checks the token version in the database too |

Each change is audited like one made in admin-web (`admin.create`, `admin.update` for a status, role or cleared lockout, `admin.totp_reset`, and `admin.password_reset` for a new password), with admin ID 0, shown as `cli`, and the reason (`admin CLI` by default). On Kubernetes, run the same commands in a one-off Job of the migrate image: the namespace enforces Pod Security restricted, so the pod needs the restricted securityContext. A copy of the rendered admin-migrate Job has it ([docs/08, Pod Security](08-infrastructure.md#pod-security)).

### Roles (RBAC)

| Permission | super_admin | finance | operator | viewer |
|---|:-:|:-:|:-:|:-:|
| View dashboard, members, bets, ledger, orders (`members.view`) | ✓ | ✓ | ✓ | ✓ |
| Ban/unban (`members.status`) | ✓ | | ✓ | |
| Kick from the game (`members.kick`) | ✓ | | ✓ | |
| Reset a member's 2FA (`members.totp_reset`) | ✓ | | ✓ | |
| Wallet bonus or correction (≤ 100,000 credits per entry, `wallet.adjust`) | ✓ | | ✓ | |
| Wallet bonus or correction (no limit, `wallet.adjust.unlimited`) | ✓ | | | |
| Bonus only (≤ 100,000 credits per entry, `wallet.bonus`) | ✓ | ✓ | | |
| Revenue and payment reports, CSV export (`reports.view`) | ✓ | ✓ | | |
| Reconciliation: view, start a run, resolve an issue (`recon.manage`) | ✓ | ✓ | | |
| Game settings (bet options, maintenance mode) | ✓ | | | |
| Game catalog and announcements (`catalog.manage`) | ✓ | | ✓ | |
| Manage admin accounts, view audit logs | ✓ | | | |

The **finance** role came with the finance pages in phase 5.5 ([12-accounting.md](12-accounting.md#roles)). Its bonus limit is the adjust limit; bigger bonuses need a super admin. Above the approval threshold, an adjustment of any role waits for a second admin who could make it ([two-person approval](#two-person-approval)).

## Features and data sources

| Feature | Data source |
|---|---|
| Member list/details, ban/unban | auth gRPC `slotdemo.auth.v1.UserService` |
| Wallet balance, credit/debit | platform gRPC `slotdemo.platform.v1.WalletService` |
| Ledger and bet queries | platform gRPC `WalletService.ListLedger`, game gRPC `slotdemo.game.v1.RoundService` |
| Game catalog, announcements | platform gRPC `GameService`, `AnnouncementService`, `ProviderService` (the provider choice); icons from platform's public `/api/platform/v1/games/:code/icon` |
| Top-up orders | payment gRPC `slotdemo.payment.v1.OrderService` |
| Online players, kick | game gRPC `slotdemo.game.v1.PlayerService` |
| Live monitoring | NATS `platform.round.closed`; players online from game `ListOnlinePlayers` |
| Revenue and payment reports, reconciliation | platform gRPC `ReportService`, payment gRPC `ReportService` and `ReconciliationService` ([12-accounting.md](12-accounting.md)) |
| Audit logs | admin's own `audit_logs` |

Every write (ban, wallet adjustment, settings change, admin account change) is written to `audit_logs`: who, what, target, before/after values, reason, IP and time. A change to admin's own data is written in the same transaction as its entry, so there is never one without the other. Phase 5.1 records sign-ins (`auth.login`), password changes (`self.password_change`) and admin account changes (`admin.create`, `admin.update`, `admin.totp_reset`, and `admin.password_reset` from the admin CLI); later phases add theirs. Phase 5.5 adds report exports (`report.export`), reconciliation runs started (`recon.start`) and issues resolved (`recon.resolve`).

A change another service makes (a ban in auth, an adjustment in platform) cannot share a transaction with admin's database. Its entry is written once that service has applied the change, and a retried adjustment is recorded once: platform answers a retry with its first ledger entry, and admin skips an entry whose ledger ID it already holds. A ban or unban that changes nothing is compared with the last status recorded for the member (a member without entries was active). A difference means an earlier attempt applied the change but failed to record it, so the entry is written then.

The same holds for the catalog. A retried announcement create sends the same idempotency key, platform answers with the first announcement, and admin writes its entry only if none exists. A delete that finds the game or announcement gone already looks at the target's newest entry: if that is not a delete, an earlier attempt removed it without recording it, so the entry is written then, with the last recorded fields as before and after `{recorded_late: true}`. A target with no entries is simply not found. Adding a game whose code exists is a conflict, except when the game holds exactly the fields asked for, was made within the last 15 minutes and has no entry since it last left the catalog (none, or a delete last): then an earlier attempt made it without recording it, and the `game.put` is written then (before null, after with `recorded_late: true`). The 15 minutes leave time to read the error and press Add again, and keep a game seeded or onboarded earlier, which admin never recorded, from being claimed by an add with the same fields. Replacing a game, an icon or an announcement, and kicking, may be retried as they are and are recorded again.

Such an entry outlives the request, so a client that gives up does not cancel it, and a failed insert is tried twice more (after 200 ms and 800 ms). If none succeeds, the whole entry goes to the error log (`audit entry not written`) as the record of last resort, and the admin gets a 500.

### Members and wallets (phase 5.2a)

admin calls the internal APIs with the internal token (`INTERNAL_TOKEN_FILE`): auth, game, payment and platform over gRPC at `AUTH_GRPC_ADDR`, `GAME_GRPC_ADDR`, `PAYMENT_GRPC_ADDR` and `PLATFORM_GRPC_ADDR` (`<service>:9090` by default; [07-protocol.md](07-protocol.md#internal-grpc-apis)). The game icons are read, without a token, from platform's public HTTP API at `PLATFORM_URL` (`http://platform:8080` by default), as the lobby reads them. `ADMIN_UPSTREAM_TIMEOUT` (5s) bounds each call. A refusal for something the admin asked (HTTP 400, 404 or 429 for an icon; gRPC `InvalidArgument`, `NotFound`, `FailedPrecondition`, `AlreadyExists`, `Aborted`, `OutOfRange` or `ResourceExhausted`) reaches the admin with its code and message (`InsufficientBalance`, say). Any other failure, such as a refused internal token, is a 500, so the admin web never mistakes it for its own session ending.

- **Members:** the list searches the email and nickname and filters by status (pending, active, banned). A member's details add the sign-in state, the latest 20 sign-ins and the wallet. A pending member has no wallet yet: platform opens a wallet, with the signup bonus, on its first read, so admin does not read one before the email is verified.
- **Ban and unban:** need a reason. A ban ends the member's sessions at once: auth revokes every token, and admin then asks game to close the member's game sessions (reason `banned`). game would otherwise notice only at the member's next message; a failed kick is logged and does not undo the ban, since the revoked tokens already keep the member out. A pending member cannot be banned (409). Setting the status a member already has changes nothing and is not recorded.
- **Adjustments:** a kind, an amount in cents (positive credits, negative debits), a reason and an idempotency key (8–64 characters; the admin web sends one per confirmed adjustment). A role without `wallet.adjust.unlimited` is held to `ADMIN_ADJUST_LIMIT` credits (100,000) per entry either way (403). The member must exist and be verified, which stops a wallet being opened for an unknown ID. A debit below zero is `InsufficientBalance` (409). The kind is `bonus`, a gift that the reports count against NGR (a credit only), or `correction`, which fixes a mistake either way; platform writes them as `bonus` and `admin_adjust` entries. platform records the admin as the entry's operator (`admin:<id>`). Each admin may make 30 adjustments a minute. Over `ADMIN_APPROVAL_THRESHOLD` credits an adjustment waits for a second admin ([two-person approval](#two-person-approval)).
- **Records:** `/ledger` (filters `user_id`, `type`, `from`, `to`), `/rounds` (`user_id`, `game_code`, `min_win` in cents, `from`, `to`), `/rounds/:id` (with the game's result) and `/payments` (`id`, `user_id`, `status`, `from`, `to`). The ledger query is handed on to platform with only the filters it knows, and platform validates them. admin reads the round and order filters itself (a bad one is `400 InvalidRequest`) and asks game and payment over gRPC. Times are RFC 3339, `[from, to)`.

Audit actions: `member.status` (before/after `{status}`) and `wallet.adjust` (before `{balance}`, after `{kind, balance, amount, ledger_id}`), target type `member`.

### Player TOTP reset

Phase 9.4. A player who lost the authenticator and every recovery code can ask on the sign-in page to turn TOTP off, but that waits 72 hours ([01-auth-service.md](01-auth-service.md#no-authenticator-and-no-recovery-code-turning-totp-off-by-email)). Support can do it at once, after checking who is asking; the player's own pending request then ends. In the member page's sign-ins, the sign-in at which the player's own request took effect shows as `totp_reset` (orange, like `recovery_code`). Support turns the player's TOTP off:

- `POST /members/:id/totp/reset {reason}` needs `members.totp_reset` (super admin, operator), a fresh code of the admin's own ([step-up](#step-up)) and a reason, which should say how the admin checked who is asking: the request comes from the account's email, and the player knows what only they would (recent top-ups, when they joined). The admin web says so in the dialog.
- auth (`ResetUserTotp`) removes the secret, the recovery codes and any re-enroll window, revokes every token (so whoever holds a session is signed out too), and mails the player. admin then closes the member's game sessions (reason `admin`); a failed kick is logged, as after a ban.
- The player signs in with the password alone and can turn TOTP on again.
- A member whose TOTP is off is `409 Conflict`; an unknown member `404`.
- The request carries an `idempotency_key` (8–64 characters, one per dialog of the admin web), passed on to auth, which stores it with the reset. The entry is written after auth made the reset, so a failed write (or a lost answer) must not leave the retry facing a TOTP that is already off: with the same key auth answers the reset it made as `replayed`, mails nothing more, never resets again and publishes the token version again, and admin writes the entry unless one with the key is there. The key of another member is `400`.

Audit action `member.totp_reset` (before `{totp_enabled: true}`, after `{totp_enabled: false, idempotency_key}`), target type `member`.

### Two-person approval

Phase 9.2. An adjustment of more than `ADMIN_APPROVAL_THRESHOLD` credits (10,000; `0` turns approvals off), either way, is not made at once: it becomes a request, and another admin approves or rejects it. Every role asks, super admin included.

```
pending   ──approve──────────────────▶ approving ──money moved──▶ approved
approving ──platform refused─────────▶ pending
approving ──outcome unknown, hold passed──▶ approved again (same key)
pending   ──reject or withdraw───────▶ rejected
pending   ──ADMIN_APPROVAL_TTL passed──▶ expired
```

- **Asking:** the same call, `POST /members/:id/wallet/adjust`, with the same checks (the permission, the adjust limit, a reason, a verified member) and step-up. Over the threshold the answer is `202` with the request (status `pending`) instead of the ledger entry, and no money moves. The request keeps the idempotency key: a retry answers the same request, and the key of another adjustment is `409`.
- **Approving:** `POST /approvals/:id/approve` **(step-up)**, by an admin who did not ask (`403 OwnRequest` otherwise) and who could make the adjustment themselves: the permission and the adjust limit are checked again, as the approver's (finance approves bonuses only). Only this moves the money, with the request's idempotency key, so the wallet changes once however often the approval is sent. The request is claimed first (`approving`): one approver at a time holds it, and the other gets `409 ApprovalInProgress`. If platform refuses (`InsufficientBalance`, say: the balance is checked when the money moves), the money did not move and the request is pending again. If the outcome is unknown (a timeout, a lost connection), the money may have moved, so the request stays `approving`: it cannot be rejected and does not expire, and once the hold has passed (a minute, or three times `ADMIN_UPSTREAM_TIMEOUT` if longer) any admin who could approve it approves it again; the key moves the money once. An approved request answers a retry with itself.
- **Rejecting:** `POST /approvals/:id/reject {reason}` (a reason is required), by an admin who could approve it. Whoever asked may withdraw their own request the same way. Only a pending request can be rejected (`409 ApprovalInProgress` while one is approving it, `409 RequestClosed` once it is closed). The other refusals with their own code are listed in [07-protocol.md](07-protocol.md#admin-refusals).
- **Expiry:** a request still pending after `ADMIN_APPROVAL_TTL` (24h) has expired: it can no longer be approved, and it is listed as `expired`. Nothing deletes it; the status is worked out when the request is read.
- **Listing:** `GET /approvals?status=pending|approved|rejected|expired|all` (pending by default, which includes `approving`), for the roles that adjust (`wallet.adjust` or `wallet.bonus`). `/me` carries `approval_threshold`, so the admin web says before sending that the adjustment will wait.

Audit (target type `member`): `wallet.adjust_request` when asked (after `{request_id, kind, amount, expires_at}`, with the request's reason); on approval, the usual `wallet.adjust` entry under the approver, its after adding `request_id` and `requested_by`; and `wallet.adjust_reject` (after `{request_id, status}`, with the rejecter's reason).

### Network allowlist

On Kubernetes the admin site answers only the networks of an allowlist, so a stolen password and TOTP code are not enough from anywhere else. It is an Envoy Gateway `SecurityPolicy` on the `admin` route (`deploy/apps/base/gateway/admin-allowlist.yaml`): a request from outside the list gets `403` at the Gateway, before admin-web, for the pages, the API and the WebSocket alike. The platform and play sites are not affected.

- **The list:** the base fails closed: it allows loopback only, which no request through the Gateway comes from, so an overlay that sets nothing serves the admin site to no one. Each overlay names its networks, a patch on `/spec/authorization/rules/0/principal/clientCIDRs`; one facing the internet lists its offices and VPN.
- **The client address** is the one Envoy sees, the TCP peer: no `ClientTrafficPolicy` trusts `X-Forwarded-For`, so a client cannot claim another address. Behind a load balancer or SNAT that hides the client, every request arrives from its private address, so **a list of private networks there lets everyone in**: trust the load balancer's header (`clientIPDetection`) and list public addresses.
- **Locally** Docker Desktop hands Envoy every request from its own address (`172.20.0.6`), wherever the browser is, so the local cluster can only allow everyone or no one: the local overlay allows the private networks, as its Gateway is on localhost only. A narrowed list was checked there: the admin site, its API and `/ws` answer `403`, the platform site `200`.
- **Compose** has no allowlist: its admin site is on localhost.

### Operations (phase 5.2b)

- **Online players:** game lists the players connected to any node (realtime presence); admin sorts them newest member first, takes the page and looks the members up in auth (`ListUsers` with `ids`). `page.total` counts every player online.
- **Kick:** needs a reason (`members.kick`). game sends the member's sessions the kick notice (reason `admin`) and closes them; the answer says how many there were (0 when the member was not playing, still recorded). Unlike a ban it only disconnects: the member may launch the game again.
- **Game catalog:** list, add or replace a game (adding sends `create: true`, so a code already in use is `409 GameExists` rather than replaced unseen; `provider`, `name`, `status` active, maintenance or hidden, `sort`, `launch_url`; a game never changes provider), remove one, and upload its icon (a square PNG, JPEG or WebP, 256 to 1024 pixels a side, at most 1 MiB; platform checks it). The provider choice comes from `/providers`. platform serves icons publicly; admin serves the same icon at `/api/admin/v1/games/:code/icon` (public too, since an `<img>` cannot send a token) and rewrites `icon_url` to it, so the admin web needs no route to platform. ETags pass through, so a browser revalidates instead of downloading again.
- **Announcements:** the lines the lobby shows, each with a `sort` and an optional start and end (RFC 3339; none means at once and for good). A create needs an `idempotency_key` (8–64 characters, one per new announcement; the admin web makes one per dialog): a retry with it returns the first announcement, and the key with other content is `Conflict`. platform records the admin as the operator (`admin:<id>`).

A reason is optional for catalog changes. Audit actions: `member.kick` (after `{sessions}`, target `member`); `game.put` (before/after the game's fields, before null for a new game), `game.icon` (after `{icon_url, bytes}`) and `game.delete` (before), target `game`; `announcement.create`, `announcement.update` (before/after) and `announcement.delete` (before; after `{recorded_late: true}` when written on a retry, as above), target `announcement`. A late `game.delete` carries the same after.

## Live monitoring

Phase 5.2c. The dashboard counts the rounds platform closes, so a round of any provider counts, ours or a third party's.

```mermaid
flowchart LR
    platform["platform"] -- "outbox, in the round's transaction" --> nats[["NATS PLATFORM stream<br/>platform.round.closed"]]
    nats -- "durable consumer admin-dashboard<br/>(one node per event)" --> mon["admin<br/>dashboard consumer"]
    mon -- "one script: count once" --> redis[("Redis admin:{dash}:*<br/>day and minute totals, players (HyperLogLog), feeds")]
    mon -- "RoundFeed, BigWin" --> hub["admin realtime hub<br/>(broker: every node)"]
    tick["dashboard pusher<br/>(each node, every second)"] -- reads --> redis
    tick -- "DashboardTick to its own dashboards" --> dash["admin-web dashboard"]
    hub -- WS --> dash
```

The dashboard shows:

- Players online (game's count, reused for 5 seconds; `—` when game does not answer)
- Today's bets, wins, GGR (bets − wins), RTP (wins ÷ bets), rounds and active players (estimated)
- Bets, wins and rounds per minute over the last 60 minutes
- The latest 50 rounds and the latest 20 big wins

**Counting.** platform writes `platform.round.closed` when a round closes: a settle call, or the final credit of a round played with debit, credit and rollback calls. It carries the net bet (rolled back debits taken out) and the total win. A round left open is not counted. Every admin node reads the events through one durable consumer, `admin-dashboard`, so each event goes to one node. The first time the consumer is made it starts at the beginning of today; after that it picks up where it stopped, so events published while admin was down are counted when it is back. One Redis script counts a round: it marks `{game_code}:{round_id}` seen (8 days, longer than the stream keeps events), then adds to the day's and the minute's totals, the day's players and the feeds. A redelivered event is a no-op. An event Redis did not take is redelivered after 2 seconds. The keys share the hash tag `{dash}`, so the script also runs on a Redis cluster. Days and minutes are in `REPORT_TIMEZONE` (default `Asia/Taipei`), as in the reports ([12-accounting.md](12-accounting.md)). These figures come from events, so the reports may differ slightly.

**Big wins.** A round with a bet whose win is at least `ADMIN_BIG_WIN_MULTIPLE` (50) times the bet. Free rounds (no bet) are never big wins.

**Pushing.** The node that counts a round sends it to every open dashboard as `RoundFeed`, and a big win also as `BigWin`, through the realtime broker. Every `ADMIN_DASHBOARD_INTERVAL` (1 second) each node sends `DashboardTick` to the dashboards open on that node. Pushes are best effort. A dashboard that opens, or that missed a push, reads `GET /dashboard/summary` and `GET /dashboard/feed`.

**Who may watch.** The WebSocket is admin's realtime port (8081, proxied as `/ws` by admin-web's nginx). Its `Hello` carries the admin's access token, checked as the HTTP API checks it, and the role needs `members.view`. An open dashboard outlives its access token. Every 15 seconds the token version and the admin's status are checked again. A dashboard whose sessions ended, or whose admin is disabled, gets `Error{InvalidToken}` and is closed. admin-web then refreshes its token and connects again, or signs out.

## API (prefix `/api/admin/v1`)

The routes marked **(step-up)** need the `X-Step-Up` header of a fresh code ([Step-up](#step-up)).

| Area | Method | Path |
|---|---|---|
| Auth | POST | `/auth/login`, `/auth/login/mfa`, `/auth/totp/enable`, `/auth/refresh`, `/auth/logout` |
| Self | GET | `/me` (with the role's permissions, and `adjust_limit`: the credits one adjustment may move, null when unlimited or not allowed, and `approval_threshold`: over it an adjustment waits for approval, null when nothing waits or not allowed; the sign-in and refresh answers carry the same view) |
| | PUT | `/me/password` |
| | POST | `/me/step-up` (`{code}`; answers `{step_up_token, until}`, see [Step-up](#step-up)) |
| Dashboard | GET | `/dashboard/summary` (players online, today's totals, the last 60 minutes), `/dashboard/feed` (the latest rounds and big wins) |
| Members | GET | `/members` (filters `keyword`, `status`), `/members/:id` |
| | PUT | `/members/:id/status` (`{status: active\|banned, reason}`) **(step-up)** |
| | POST | `/members/:id/kick` (`{reason}`; answers `{sessions}`) |
| | POST | `/members/:id/totp/reset` (`{reason, idempotency_key}`; [player TOTP reset](#player-totp-reset)) **(step-up)** |
| | GET | `/players/online` (`page`, `size`; members playing now) |
| Wallet | GET | `/members/:id/wallet` |
| | POST | `/members/:id/wallet/adjust` (`{kind, amount, reason, idempotency_key}`; over the threshold `202` with a request) **(step-up)** |
| Approvals | GET | `/approvals` (`status`, `page`, `size`; [two-person approval](#two-person-approval)) |
| | POST | `/approvals/:id/approve` **(step-up)**, `/approvals/:id/reject` (`{reason}`) |
| Queries | GET | `/ledger`, `/rounds`, `/rounds/:id`, `/payments` |
| Catalog | GET | `/games`, `/providers` |
| | PUT/DELETE | `/games/:code` (`{provider, name, status, sort, launch_url, reason, create}`; DELETE takes an optional `{reason}`) |
| | PUT | `/games/:code/icon` (the image as the body, its type as `Content-Type`) |
| | GET | `/games/:code/icon` (public: the icon, from platform) |
| | GET/POST | `/announcements` (`{text, sort, starts_at, ends_at, idempotency_key}`; the key on a create only) |
| | PUT/DELETE | `/announcements/:id` |
| Reports | GET | `/reports/revenue`, `/reports/games`, `/reports/players`, `/reports/payments` |
| Reconciliation | GET/POST | `/reconciliations`, `/reconciliations/:id/items`, `/reconciliations/items/:id/resolve` |
| Settings | GET/PUT | `/settings` |
| Admins | GET/POST/PUT | `/admins`, `/admins/:id` (name, role, status, reason); POST and PUT **(step-up)** |
| | POST | `/admins/:id/totp/reset` (reason) **(step-up)** |
| | GET | `/roles` |
| Audit | GET | `/audit-logs` (filters `admin_id`, `action`, `target_type`, `target_id`, `from`, `to`; newest first) |

WebSocket (`/ws`, the realtime port): `Hello` carries the admin's access token; the server answers `Welcome` and then pushes `DashboardTick` (the summary, every second), `RoundFeed` (each closed round) and `BigWin` ([07-protocol.md](07-protocol.md#admin-web-opcodes)).

## Tables (admin_db)

| Table | Main columns |
|---|---|
| `admin_users` | id, email, password_hash, name, role, totp_secret_enc, totp_enabled, status, token_version, last_login_at, created_at |
| `admin_refresh_tokens` | Same design as auth's refresh_tokens |
| `audit_logs` | id, admin_id, action, target_type, target_id, before (JSON), after (JSON), reason, ip, created_at |
| `adjust_requests` | id, member_id, member_email, kind, amount, reason, idempotency_key (unique), status, requested_by, requested_by_email, expires_at, decided_by, decided_by_email, decided_at, decision_reason, ledger_id, created_at |
