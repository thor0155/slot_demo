# 08 Infrastructure

English | [繁體中文](08-infrastructure.zh-TW.md)

## Two ways to develop locally

### A. Everything in docker-compose

```bash
task docker:up         # build every image (docker:build), then start the backend, both sites and the game client
task docker:build      # build only; makes the game client's Cocos build first when there is none
task docker:logs
task docker:down       # stops every container, whichever profile started it
```

`app/docker-compose.yaml` only includes the stack's parts, one file each in `app/compose/`: `infra.yaml` (the data stores and Mailpit), `backend.yaml` (the migrations, the five services, onboarding) and `web.yaml` (the front ends). Included files form one project: a part depends on another's services and joins its networks (`admin-web` on `admin-front`, declared with admin in `backend.yaml`). Each is included with `app/` as its project directory, so relative paths start at `app/` as before. Commands keep using `app/docker-compose.yaml` (or `docker compose` in `app/`). YAML anchors stay within a file, so the backend's shared build arguments, environment and secrets mount are at the top of `backend.yaml`.

The services are grouped into profiles, which run across the files:

| Profile | Services | Tasks |
|---|---|---|
| `infra` | MySQL, Redis, NATS, Mailpit | `task docker:infra` |
| `backend` | the data stores, every migration, the five services, provider onboarding | `task backend:build`, `task backend:up` |
| `web` | `platform-web`, `admin-web` | `task web:up`, `task admin-web:up` |
| `client` | `game-client` | `task client:up` |

`task docker:up` builds every image first (`docker:build`), so a container never runs an image older than the code, then enables `backend`, `web` and `client`; only the containers whose image changed are recreated (the backend's images carry the build time, to the minute, so its containers are recreated on each run). The game client's image copies `app/game-client/build/web-mobile`: when there is none, `docker:build` makes it with `task client:build`, which needs Windows or macOS with Cocos Creator and stops with what is missing otherwise. `CLIENT=false` (`task docker:up CLIENT=false`) leaves the game client out. An existing build is used as it is: after a client change, run `task client:build` again, then `task client:up` (or `task docker:up`) to serve it.

Builds are cached at two levels. Docker's layer cache skips a step whose inputs did not change (`npm ci` while `package-lock.json` stays the same). BuildKit cache mounts keep Go's module and build caches and npm's download cache from one build to the next (`app/backend/Dockerfile`, the sites' Dockerfiles), so after a code change Go recompiles only the packages that changed: a one-line change in a service rebuilds the backend images in about 75 s instead of about 250 s. `docker builder prune` empties both. Layer caches do not carry cache mounts, so CI saves the Go mounts in the Actions cache with [buildkit-cache-dance](https://github.com/reproducible-containers/buildkit-cache-dance) (pushes to main save, pull requests restore main's), beside its layer cache. `docker:down`, `docker:ps` and `docker:logs` cover every profile (`--profile "*"`). CI starts only the backend (`task backend:up`).

### B. Infra in compose, services with `go run` (recommended for backend work)

```bash
task docker:infra      # start MySQL / Redis / NATS / Mailpit only (no published ports)
task docker:forward    # forward infra to 127.0.0.1 (like kubectl port-forward)
task auth:migrate && task auth:run
task game:migrate && task game:run
task admin:migrate && task admin:run
task payment:migrate && task payment:run
task platform:migrate && task platform:run
task admin-web:dev
```

Close the forwards with `task docker:forward:stop` when you are done.

### Game client

```bash
task client:build     # Cocos CLI build into app/game-client/build/web-mobile (needs Cocos Creator 3.8.4 and a desktop session)
task client:up        # nginx serving the build at http://localhost:5173 (compose profile client)
```

The Cocos build cannot run in a container, so the image only copies a build made on the host. The client calls only game, on its host ports; `CLIENT_GAME_URL` and `CLIENT_GAME_WS_URL` override them, and `CLIENT_LOADING_*` the loading screen's timing (see [05-game-client.md](05-game-client.md)).

### Platform site

```bash
task web:dev          # Vite dev server at http://localhost:5175
task web:up           # nginx image at http://localhost:5175 (compose profile web)
```

The image builds the site in a Node stage. `WEB_AUTH_URL`, `WEB_PLATFORM_URL` and `WEB_PAYMENT_URL` override the addresses the browser uses (see [11-platform-web.md](11-platform-web.md#the-site-461)).

With `go run`, each service reads `configs/*.local.yaml` (pointing at the forwarded `127.0.0.1` ports); in a container it reads `configs/*.yaml` (pointing at compose service names). Any setting can be overridden by an environment variable (`${VAR:default}`).

### Service ports

| Service | compose (host) | `go run` |
|---|---|---|
| auth HTTP | 8081 | 8081 |
| auth gRPC (internal; compose: 127.0.0.1 only) | 9081 | 9081 |
| game HTTP | 8082 | 8082 |
| game WebSocket `/ws` | 8083 | 8083 |
| game gRPC (internal; compose: 127.0.0.1 only) | 9082 | 9082 |
| admin HTTP / WebSocket | 8084 / 8085 | — |
| payment HTTP | 8086 | 8086 |
| payment gRPC (internal; compose: 127.0.0.1 only) | 9086 | 9086 |
| platform HTTP | 8087 | 8087 |
| platform gRPC (internal; compose: 127.0.0.1 only) | 9087 | 9087 |

The development stacks set `AUTH_RATE_LIMIT_MULTIPLIER`, `GAME_RATE_LIMIT_MULTIPLIER` and `PAYMENT_RATE_LIMIT_MULTIPLIER` to 20, so repeated test runs are not throttled. `PAYMENT_PUBLIC_BASE_URL` (default `http://localhost:8086`) is where browsers reach the payment service; the mock checkout links are built from it. `PLATFORM_GRPC_ADDR` (default `platform:9090`) is where payment credits paid orders and admin reaches platform; game calls platform's provider API at `PLATFORM_URL` (default `http://platform:8080`). The one-shot `platform-onboard` service (`platformctl apply -f app/infra/onboard/slotdemo.yaml`, from the `platform-migrate` image) onboards provider `slotdemo` and its game `cosmic-cascade` over platform's gRPC API once platform is ready, on every `up` ([13-provider-integration.md](13-provider-integration.md#onboarding)).

### Tests

```bash
task backend:test                 # unit tests of every module (TestRTP plays 10M spins, ~20 s)
task backend:proto                # format and lint proto/, generate pkg/pb (commit it)
task backend:proto:breaking       # breaking changes in proto/ against main
# call an internal gRPC API by hand (grpcurl; compose serves reflection on 127.0.0.1)
grpcurl -plaintext -H "authorization: Bearer $(cat .secrets/internal.token)" \
  -d '{"keyword":"@"}' 127.0.0.1:9081 slotdemo.auth.v1.UserService/ListUsers
task auth:e2e                     # end-to-end, against a running stack
task game:e2e
NATS_URL=nats://127.0.0.1:14222 task game:e2e   # also checks outbox events (needs task docker:forward)
E2E_LONG=1 task game:e2e          # also plays a free spin feature through
cd app/backend/game && go run ./cmd/rtpsim -rounds 100000000   # slot math simulation
task client:test                 # client type check and unit tests
task client:e2e                  # client net layer against a running stack
task client:test:browser         # client UI smoke test in headless Chrome (after task docker:up, or backend:up and client:up)
task web:test                    # platform site type check and unit tests
task web:test:browser            # platform site flows with Playwright in Chrome (after task docker:up, or backend:up and web:up)
task provider:check:slotdemo     # conformance checks of game as provider slotdemo (docs/13)
```

Go tests assert with testify (`require` and `assert`). The end-to-end tests share `slotdemo/pkg/e2ekit` for what is particular to this stack (envelope calls, Mailpit, signed-up players, providers), not for assertions.

## docker-compose services

| Service | Image | Description |
|---|---|---|
| `mysql` | mysql:8.4 | Creates `auth_db`, `game_db`, `admin_db`, `payment_db` and `platform_db` on first start; each service uses its own account. The init script is idempotent: `task docker:mysql:init` re-runs it on an existing volume to add databases and users created since |
| `redis` | redis:7 | Shared instance with a user per service, each allowed only the keys under its own prefix (`auth:`, `game:`, `admin:`, `payment:`, `platform:`), see [Redis users](#redis-users) |
| `nats` | nats:2 | Event bus (JetStream, data in the `nats-data` volume) and realtime broker |
| `nats-init` | natsio/nats-box | Creates the JetStream streams, then exits; `game` and `platform` start after it |
| `mailpit` | axllent/mailpit | Development SMTP; only the web UI is published, on `127.0.0.1:8025` |
| `auth-migrate` / `game-migrate` / `payment-migrate` / `platform-migrate` / `admin-migrate` | per-service migrate images | Run once and exit |
| `auth` / `game` / `payment` / `platform` / `admin` | per-service server images | Start after their migration completes |
| `game-client` | nginx + prebuilt Cocos web build | `http://localhost:5173`; profile `client` (`task client:up`) |
| `platform-web` | nginx + React build | `http://localhost:5175`; profile `web` (`task web:up`) |
| `admin-web` | nginx + React build, proxying `/api/admin/` to admin and the dashboard's `/ws` to admin's realtime port | `http://localhost:5174`; profile `web` (`task admin-web:up`). It sits on its own network `admin-front` at the fixed address `172.30.0.10`, the only proxy admin trusts (`HTTP_TRUSTED_PROXIES`): the audit log and the per-IP limits see the admin's address, and a direct caller cannot forge `X-Forwarded-For`. In production, trust the ingress or load balancer in front of admin the same way |

## JetStream streams

game and platform publish their outbox to JetStream streams, one per service:

| Stream | Subjects | Kept |
|---|---|---|
| `GAME` | `game.>` | 7 days |
| `PLATFORM` | `platform.>` | 7 days |

Streams are infrastructure, as NATS recommends: the services only publish and subscribe, and never create or change a stream. That keeps replicas of different versions from rewriting a stream during a rolling update, and lets the services' NATS account go without stream admin rights. The definitions are JSON files in `app/infra/nats/streams/`, in the format of `nats stream add --config`; `nats-init` creates each stream, or updates it to the file, on every `docker compose up`. To change one, edit its file and run `docker compose -f app/docker-compose.yaml run --rm nats-init`. `max_age` is in nanoseconds, and messages older than it are dropped whether consumed or not. On Kubernetes the same streams become NACK `Stream` resources (NATS's JetStream controller).

## Reaching the data stores

The data store containers **publish no ports** to the host (except the Mailpit web UI, bound to 127.0.0.1). Access works the same way as in Kubernetes:

| Method | Command | Used for |
|---|---|---|
| exec | `task docker:mysql -- game_db`, `task docker:redis AS=game` | A database shell (Redis as one service's user) |
| port-forward | `task docker:forward` / `task docker:forward:stop` | Local `go run`, GUI tools |

`docker:forward` starts a throwaway socat container (`slot-fwd-*`) on the compose network for each data store, bound to `127.0.0.1` only:

| Target | Host port | Environment variable |
|---|---|---|
| mysql:3306 | 13306 | `MYSQL_HOST_PORT` |
| redis:6379 | 16379 | `REDIS_HOST_PORT` |
| nats:4222 | 14222 | `NATS_HOST_PORT` |
| mailpit:1025 (SMTP) | 11025 | `SMTP_HOST_PORT` |

## Redis users

Every service shares one Redis, and each signs in as its own user, which may use the keys under its own prefix alone: a service broken into cannot read another's sessions, codes or rate limits, nor change them. Docker compose and Kubernetes start Redis with the same script, `app/infra/redis/redis.sh`, which writes the ACL file from the passwords and starts the server.

| User | Reads and writes | Reads only |
|---|---|---|
| `auth` | `auth:*` | |
| `game` | `game:*` | `auth:tv:*` |
| `admin` | `admin:*` | |
| `payment` | `payment:*` | `auth:tv:*` |
| `platform` | `platform:*` | `auth:tv:*` |
| `default` (not signed in) | PING alone, for the health checks | |

- **`auth:tv:*`** is the token version auth keeps for each player ([01-auth-service.md](01-auth-service.md#token-design)); game, payment and platform check a player's token against it with GET. A Lua script that declares a key asks for reading and writing it, so a script cannot read a read-only key: a script that needs `auth:tv:*` belongs in auth.
- **Commands**: reading and writing keys, Lua scripts and MULTI/EXEC. The dangerous and admin ones (FLUSHALL, KEYS, CONFIG, MONITOR, ACL …) are refused, and so are SCAN and RANDOMKEY, which would list every key, not only the user's own. No user has pub/sub channels: realtime's broker is NATS. A service that switches `realtime.broker.driver` to `redis` needs its channels added to its user (`&<prefix>*`).
- **Passwords**: `<SVC>_REDIS_PASSWORD`, which Redis and that service both read (the service as `DB_REDIS_PASSWORD`; its user name is the service's name, `DB_REDIS_USER` to change it). Compose and `go run` use the development defaults (`.env.example`, the services' `configs/server.local.yaml`); Kubernetes takes them from the Secret `redis-secret`.
- **A new key prefix** needs nothing as long as it starts with the service's name. A key outside it, or one more service, needs a line in `redis.sh`: until then every command on that key fails with `NOPERM`, in compose as on Kubernetes, so the end-to-end suites catch it.
- **A change reaches Redis when it starts**, since `redis.sh` writes the users then: compose recreates the container when its settings change (`docker compose up`, or `docker compose restart redis` for a script edit alone). On Kubernetes the script's ConfigMap is named after its contents, so a new script rolls Redis, and `k8s:apply` marks Redis and the services with a checksum of `redis-secret`, so a new password restarts both ([Secrets](#secrets)) (`k8s:upgrade` does not restart Redis otherwise).
- **Looking inside**: `task docker:redis AS=game -- get game:session:…` signs in as that service and sees what it sees. There is no admin user; the server's own commands (INFO, CLIENT LIST, MONITOR) are left to `docker exec` with a user added for the purpose.

## Go workspace

```
app/backend/
├── go.work.example    local workspace template (go.work itself is not committed)
├── pkg/go.mod         module slotdemo/pkg (requires go-framework)
├── auth/go.mod        module slotdemo/auth (requires go-framework and pkg, pkg with a replace)
├── game/go.mod
├── admin/go.mod
├── payment/go.mod
└── platform/go.mod
```

- The generic library is its own repository, [`github.com/thor0155/go-framework`](https://github.com/thor0155/go-framework): config, db, mq, lifecycle (`obj`), logger, migrator, realtime, errorx (generic codes), security (Argon2id, TOTP, AES-GCM, secret files), authx (Ed25519 JWT with token versions), httpserver (Gin server with health probes), httpx (response envelope, error mapping, bearer auth, rate limits per IP or per player, a client for other services' internal APIs), outbox (transactional outbox published to NATS) and ticker (a periodic background job as a lifecycle server). It knows nothing about this project. Each `go.mod` requires a tagged version.
- `pkg` holds this project's shared rules: `apierr` (slot platform error codes and their HTTP status), `platform` (token audiences), `e2ekit` (what the services' end-to-end tests share: stack URLs, secrets, envelope calls, Mailpit, signed-up players), `keygen` with `cmd/keygen` (the development secrets: the project's list, made by go-framework's `security/keygen`) and `cmd/k8ssecrets` (the cluster's, into Infisical: [Secrets](#secrets)). Services reach it through a `replace ../pkg`.
- `go.work` is local: `task backend:work` creates it from `go.work.example`. It joins the modules for gopls and replaces go-framework with a checkout next to slot_demo (`../go-framework`), so changes to the framework take effect without a release. Without a checkout, `task backend:work` drops the replace and the released version is used. A second replace pins a later `google.golang.org/genproto`: cockroachdb/errors still requires the old monolithic one, which makes grpc and protovalidate imports ambiguous in a workspace (single modules, as CI builds them, are not affected). A `go.work` created before this replace needs it copied in, or deleted and created again.
- Docker builds and `task backend:tidy` run with `GOWORK=off`, so they always use the go-framework version in `go.mod`.
- Upgrading the framework: tag a release in go-framework, then `go get github.com/thor0155/go-framework@vX.Y.Z` in `pkg` and every service (`task backend:tidy` afterwards).
- The Docker build context is `app/backend`. Every image's build compiles all the services in one shared stage, which BuildKit builds once for all the images, and then links its own command ([github-actions-guide.md](github-actions-guide.md), the image build cache).

## Configuration and secrets

| Kind | Local | Kubernetes |
|---|---|---|
| General settings | `configs/*.yaml` + environment variables | ConfigMap |
| Secrets (DB passwords, JWT private keys, TOTP encryption key, internal token, payment secret, provider secret key and provider secrets) | Root `.env` (not committed; `.env.example` is provided) and `.secrets/` | Secret, from Infisical ([Secrets](#secrets)) |

Development JWT key pairs (auth, admin, game sessions) are generated into `.secrets/` (git-ignored) by `task keys:generate`; it keeps existing files and adds missing ones, so run it again after pulling a change that needs a new key (`game-jwt.key` from phase 4.6.2; `admin-totp.key` and `admin-bootstrap.totp`, the first super admin's TOTP secret, from phase 5.1).

## Observability

- Structured logs: zap, JSON on stderr, with `request_id`, `user_id` and, in a recorded trace, `trace_id`. On Kubernetes, Alloy collects every pod's lines into Loki, searched from Grafana ([Logs](#logs)).
- Traces: each service sends OpenTelemetry spans over OTLP gRPC (go-framework's `tracing`) when `TRACING_ACTIVE` is set, as on Kubernetes, where the OpenTelemetry Collector passes them on to Tempo ([Traces](#traces)). Off by default, as in docker compose, which has no Tempo: off, go-framework installs no OpenTelemetry at all (the plain MySQL driver, no middleware at work), so tracing costs nothing where nothing collects it.
- Health checks: `/healthz` (alive), `/readyz` (dependencies ready), `/livez`.
- Metrics: each service serves Prometheus metrics at `/metrics` on its HTTP port (go-framework's `metrics`). They count and time every HTTP request by route and status, every gRPC call it serves, and admin's and payment's gRPC calls to the other services, by method and code, plus the Go runtime and the process. Probes and scrapes are not counted. The Gateway routes only `/api/...` paths, so `/metrics` is reachable inside the cluster only.

## Kubernetes

A local cluster (Docker Desktop's kind), with Kustomize: each part of `deploy/` has a base and a `local` overlay. Everything of the project lives in the **`slot-demo` namespace**; the few cluster-scoped objects (the ClusterIssuers, the GatewayClass) carry the `slot-demo` name or prefix, so another project on the same cluster is never touched. cert-manager, Envoy Gateway, External Secrets Operator and the monitoring stack are shared cluster add-ons, never removed with the project.

```
deploy/
├── bootstrap/   ClusterIssuers (Let's Encrypt, Cloudflare DNS-01), the wildcard Certificate
│                *.<K8S_DOMAIN>, the network policies (network-policies/); the local
│                overlay adds the secrets, from Infisical (secrets/)
├── data/        MySQL (StatefulSet), Redis, Mailpit, NACK Stream resources
├── migration/   a migration Job per service, on the release images
├── apps/        the services, the sites, the Gateway and its routes, the onboarding Job
└── monitoring/  what Prometheus scrapes of slot-demo, the alerts and where they go, the Grafana dashboards
resources/helm/  values of the NATS, NACK, kube-prometheus-stack, Loki, Alloy, Tempo and OpenTelemetry Collector charts; alloy/config.alloy,
                 what Alloy does with the logs; tempo/ and otel-collector/network-policy.yaml, who reaches them
```

| Layer | What runs | Notes |
|---|---|---|
| bootstrap | The Secrets, made from Infisical by External Secrets Operator ([Secrets](#secrets)): `app-secrets` (the keys and tokens, mounted at `/secrets` as in compose), `mysql-secret`, `redis-secret` (Redis's users), `nats-auth` and `nack-nkey` (NATS's users), `admin-bootstrap`; the certificate, the network policies | DNS-01 proves the domain without a public address. The Cloudflare token is the secret `cloudflare-api-token` in the cert-manager namespace (`task k8s:cert:apitoken` creates it from `DNS_API_TOKEN`). |
| data | `mysql`, `redis`, `mailpit`, and `nats` from the official chart, with JetStream on a volume | The Service names are the ones the configs default to, so the images run unchanged. The streams are NACK `Stream` resources, the same definitions as `app/infra/nats/streams/*.json`; NACK runs namespaced, watching `slot-demo` only. NATS lets in only its users: game, platform and admin by password, NACK by NKEY, each allowed only its own subjects (`resources/helm/nats.yaml`). Redis starts with the same script as compose (ConfigMap `redis-init`), a user per service ([Redis users](#redis-users)). |
| migration | `auth-migrate` … `platform-migrate` Jobs, image tags in the overlay's `images:` | A Job's pod template cannot change, so `k8s:apply:migration` deletes the finished Jobs and runs the release's. The admin Job creates the first super admin as in compose. |
| apps | Deployments and Services `auth`, `game`, `admin`, `payment`, `platform`, `platform-web`, `admin-web`, `game-client`; the Gateway; the `platform-onboard` Job | The images' defaults already name the data stores and each other by their Service names, so only what differs from compose is set: the secrets mounted at `/secrets`, `mysql-secret`'s passwords, `HTTP_TRUSTED_PROXIES` (the pod CIDR, where Envoy and admin-web run), the sites' public URLs and payment's `PAYMENT_PUBLIC_BASE_URL` (overlay). The services run as distroless's `nonroot` (UID 65532) on a read-only root file system, without capabilities; probes on `/readyz` and `/livez`. The sites run nginx's unprivileged image as its `nginx` user (UID 101) on port 8080, without capabilities either; their Services keep port 80. Every pod passes [Pod Security](#pod-security) restricted. `platform-onboard` registers the game provider and its game as in compose, with the launch URL `https://play.<K8S_DOMAIN>`. |

The overlays read files outside their directory (the init scripts), so the tasks build them with `kubectl kustomize --load-restrictor LoadRestrictionsNone`.

**Your domain.** The sites live under a domain of your own, in a Cloudflare zone you control: the certificate is proven by DNS-01 there, so the domain needs no public address. Set it in `.env` (see `.env.example`); the bootstrap and apps overlays hold the placeholders `K8S_DOMAIN` and `K8S_DNS_ZONE`, which the tasks fill in as they apply, so nothing in the repository names a domain.

```bash
K8S_DOMAIN=slot-demo.example.com    # the sites: platform., play. and admin. under it
K8S_DNS_ZONE=example.com            # the Cloudflare zone it is in
DNS_API_TOKEN=...                   # a Cloudflare token with Zone:DNS:Edit on that zone
```

The tasks stop with a message when either is missing or the domain is not in the zone. `task k8s:hosts` prints the hosts file line for the domain.

```bash
task k8s:apply                      # bootstrap, data, migration, apps, monitoring, waiting at each step
task k8s:apply ISSUER=production    # the same, with a certificate browsers trust
task k8s:upgrade                    # after a release: the same, restarting the services and sites on the new images
task k8s:hosts                      # the hosts file line for K8S_DOMAIN
task k8s:status                     # pods, volumes, certificate, streams, Gateway and routes, scrape targets
task k8s:grafana                    # Grafana's address, https://grafana.<K8S_DOMAIN>, and its admin password: dashboards, metrics, logs, traces
task k8s:mailpit                    # Mailpit on http://localhost:8026: the mails, the alerts' included
task k8s:alerts:test                # the alerts' promtool tests, in Docker
task k8s:alloy:check                # Alloy's config is valid and formatted, in Docker
task k8s:netpol:check               # the cluster enforces NetworkPolicies (k8s:apply runs it first)
task k8s:kindnet:watchdog           # Docker Desktop: restarts kindnet by itself when its policy controller hangs (k8s:apply installs it)
task k8s:delete                     # the project but its data: the namespace's objects but the PersistentVolumeClaims, the ClusterIssuers, the GatewayClass, NACK's CRDs
task k8s:delete:all                 # also the data (the namespace), cert-manager, Envoy Gateway, External Secrets Operator, the monitoring stack, Loki with the logs, Alloy, Tempo with the traces, the OpenTelemetry Collector, their CRDs and the Cloudflare token (asks first)
```

**The certificate's issuer.** Let's Encrypt **staging** by default: it has no tight rate limits, but browsers do not trust it. Each site shows a warning to click through, and the game, which the platform site opens in an iframe from the play host, stays blank until https://play.<K8S_DOMAIN> has been opened once and its warning accepted (an iframe cannot click through; the game's WebSocket needs the same). Importing Let's Encrypt's staging root certificates into the system's trust store removes the warnings. `ISSUER=production` takes a trusted certificate instead, needed where nothing else will do, such as HTTP/3: Chrome uses QUIC only with publicly trusted certificates, not with an imported root. Production issues 5 certificates for the same names a week, and a new one comes after every `k8s:delete`. Changing the issuer on a running cluster makes cert-manager issue the certificate again; the Gateway picks it up without a restart.

**Deleting.** `k8s:delete` removes the project and keeps what other projects on the cluster may share: cert-manager, Envoy Gateway, External Secrets Operator, the monitoring stack and the Cloudflare token. `k8s:delete:all` removes those as well, with their namespaces and CRDs (the Gateway API's included, which other gateways may use), and asks first; the next `k8s:apply` installs them again and needs `DNS_API_TOKEN`. `k8s:delete` keeps the data: it deletes everything in the namespace but its PersistentVolumeClaims (MySQL's, and NATS's with the streams), and leaves the namespace. The StatefulSets keep their claims when deleted (`whenDeleted: Retain`), so the next `k8s:apply` mounts the same volumes and the players, wallets and ledger are still there; MySQL then skips its init scripts, and the database passwords must still be the ones in Infisical's `mysql-secret` (see [Secrets](#secrets)). Infisical keeps the secrets after `k8s:delete:all` too, and the next cluster takes them. `k8s:delete:all` deletes the namespace, and with it the claims and the local-path volumes behind them (the storage class deletes a volume with its claim), so the data goes too.

**Updating and rolling back.** `k8s:apply` is safe to run again: `kubectl apply` changes only what differs, cert-manager installs only when missing, Envoy Gateway is installed or upgraded to `ENVOY_GATEWAY_VERSION` (its CRDs first, which Helm never upgrades), NATS, NACK and the monitoring stack are upgraded to the chart version and values in the repository (a change to `resources/helm/` takes effect on the next apply), and the migration and onboarding Jobs run again (both are idempotent). The local overlays use the images' `latest` tag, the newest release; Kubernetes pulls a `latest` image every time it starts a container. After a release, `task k8s:apply` runs the new migrations, since their Job is created again, but a Deployment whose manifest did not change keeps its pods, and onboarding would then run against the old platform. `task k8s:upgrade` is `k8s:apply` with the services and sites restarted (`kubectl rollout restart`, not the data stores) once the new manifests are applied, so the new pods start with the new images and the new configuration, each stopping the old pod once it is ready. In both tasks the onboarding Job is created only after the services are ready, so it never reaches an old or starting platform. To pin a release instead, for instance to roll back, set `newTag` under `images:` in the migration and apps overlays to its version (`v0.6.1`) and apply; changing the tag rolls the Deployments by itself. `kubectl rollout undo -n slot-demo deployment/<name>` is faster in an emergency, but the next apply brings the overlay's version back. Migrations do not roll back: they only add, so the previous release still runs on the newer schema.

The sites need the host names to point at `127.0.0.1` (Docker Desktop serves the Gateway's LoadBalancer on localhost); add to the hosts file (`C:\Windows\System32\drivers\etc\hosts` on Windows, `/etc/hosts` elsewhere):

```
127.0.0.1 platform.<K8S_DOMAIN> play.<K8S_DOMAIN> admin.<K8S_DOMAIN> grafana.<K8S_DOMAIN>
```

Then the platform site is https://platform.<K8S_DOMAIN> and the back office https://admin.<K8S_DOMAIN> (the development super admin, as in compose). Verification mails: `kubectl port-forward -n slot-demo svc/mailpit 8025` and http://localhost:8025.

Gateway: Envoy Gateway, the shared controller (`task k8s:envoy:install` installs it, or upgrades it to `ENVOY_GATEWAY_VERSION`), with a GatewayClass `slot-demo` of the project's own, so its Envoy is its own and goes with the namespace. HTTPS with the wildcard certificate; plain HTTP only redirects to HTTPS. Only one project's Gateway can serve localhost's ports 80 and 443 at a time. The admin route answers only an allowlist of networks, a `SecurityPolicy` an overlay can change ([network allowlist](04-admin-service.md#network-allowlist)).

| Host | Path | Backend |
|---|---|---|
| `platform.<K8S_DOMAIN>` | `/api/auth`, `/api/platform`, `/api/payment` | auth, platform, payment |
| `platform.<K8S_DOMAIN>` | `/` | platform-web |
| `play.<K8S_DOMAIN>` | `/api/game`, `/ws` | game (`/ws` on its realtime port, without a request timeout) |
| `play.<K8S_DOMAIN>` | `/` | game-client |
| `admin.<K8S_DOMAIN>` | `/` | admin-web, whose nginx proxies `/api/admin/` and `/ws` to admin (as in compose: the refresh cookie stays same-origin) |

The internal APIs are gRPC on port 9090, which gets no route at all. Services call each other through ClusterIP Services, which the network policies below limit to the callers ([09-security.md](09-security.md)). The sites call the APIs on their own host, so CORS stays off.

### The Gateway's limits and headers

**Rate limits.** Each site (platform, play, admin) takes at most 600 requests a minute from one client address, IPv4 or IPv6 (`deploy/apps/base/gateway/rate-limits.yaml`, a `BackendTrafficPolicy`); past it Envoy answers `429` itself, a plain response rather than the services' error envelope. A WebSocket counts once, when it opens. Grafana has no limit: it is behind the allowlist, and a dashboard sends dozens of queries at once. This is a ceiling in front of the services' own limits, which are per endpoint, per IP or per player, and counted in Redis ([09-security.md](09-security.md)): it stops a flood before it reaches a service, and no person browsing meets it.

- **Local, not global.** Envoy counts in memory, in each replica and for each route. A client whose requests reach two replicas gets twice the budget, which a ceiling can afford; the Gateway has one replica today. Where a budget must be exact across replicas, Envoy Gateway's global limit does it, with a rate limit service and a Redis of its own (not slot-demo's, whose users are the services).
- **Envoy Gateway v1.8.5 or later.** A local limit per address keeps the addresses in a cache per route: 10,000 of them from v1.8.5, 20 before, past which a new address evicts one and the evicted address starts again with a full budget.
- **The address is the one Envoy sees**, the TCP peer, as for the admin allowlist. Behind a load balancer or SNAT that hides the client, every client shares one budget: on Docker Desktop all of them do, so 600 a minute is the whole local cluster's (the e2e suites use port-forwards, not the Gateway). Behind a load balancer that forwards the address, trust its header (`clientIPDetection` in a ClientTrafficPolicy).

**Security headers.** The Gateway sets `Strict-Transport-Security` (a year) on every response, the APIs and Grafana included, and adds `X-Content-Type-Options: nosniff` and `Referrer-Policy: strict-origin-when-cross-origin` where a response has none (`security-headers.yaml`, a `ClientTrafficPolicy`). HSTS only here, where TLS is. The sites' nginx sets the rest itself, in compose as on Kubernetes, so the browser tests meet the same policy:

| Site | Content Security Policy | Framing |
|---|---|---|
| platform-web | its own files; styles inline too (Ant Design injects them); the game icons from platform's API; connects to its APIs (the origins of `AUTH_URL`, `PLATFORM_URL`, `PAYMENT_URL`); frames the games of `GAME_ORIGINS` | `frame-ancestors 'none'`, `X-Frame-Options: DENY` |
| game-client | its own files, no inline script or style; `'unsafe-eval'`, since Cocos compiles its component calls and deserializers with `Function()` (and WebAssembly), and the game does not start without it; connects to the origins of `GAME_URL` and `GAME_WS_URL` | `frame-ancestors` the platform sites of `PLATFORM_ORIGINS` |
| admin-web | its own origin only, styles inline too: the API and the WebSocket go through its nginx | `frame-ancestors 'none'`, `X-Frame-Options: DENY` |

The policy comes from the site's runtime config when nginx starts (`docker/18-csp.envsh`, sourced before nginx fills in its config template), so one image serves every environment. A new game host goes into platform-web's `GAME_ORIGINS`, a new platform site into game-client's `PLATFORM_ORIGINS` (space separated; compose: `WEB_GAME_ORIGINS`, `CLIENT_PLATFORM_ORIGINS`). The browser tests fail on anything the policy refuses, in the page or a frame it opens (Playwright's `tests/ui/csp.ts`, the client's `tests/ui/cdp.mjs`).

### Network policies

Nothing in `slot-demo` connects to anything unless a policy lets it, in either direction: `deploy/bootstrap/base/network-policies/default.yaml` denies all ingress and egress and lets every pod look names up, and one file per kind of workload (`data.yaml`, `services.yaml`, `sites.yaml`, `jobs.yaml`) lists what each serves and what it calls. So a site's pod reaches no database, a service only the stores, services and ports it uses (game: MySQL, Redis, NATS, platform's provider API, the collector), and nothing reaches the internet (NACK alone reaches the API server, at the address `k8s:apply:bootstrap` reads from the cluster). Envoy (envoy-gateway-system) reaches the HTTP ports it routes to, Prometheus (monitoring) `/metrics`. They are applied with the namespace in the bootstrap step, before NATS's and NACK's charts start. kubelet's probes and `kubectl port-forward` are not pod-to-pod traffic and pass. A new connection between two workloads needs a rule on both ends: the caller's egress and the callee's ingress, each with HBONE's port 15008 beside its own ([mutual TLS](#mutual-tls-between-the-pods)).

Policies hold only where the cluster's network plugin enforces them, and a cluster that does not ignores them silently. `k8s:apply` and `k8s:upgrade` start with `task k8s:netpol:check`: in a scratch namespace, a probe a policy allows must reach a web server, and one it does not must be stopped, or the task stops. On Docker Desktop, kindnet enforces them with nftables queues, which WSL 2's kernel has from 6.6 (`wsl --update`; 5.15 lacks `CONFIG_NFT_QUEUE`, and kindnet's log repeats `netlink receive: no such file or directory`). Its policy controller also hangs when the node's containerd restarts under it, which happens at each start of Docker Desktop: the check then restarts kindnet once (after loading the kernel modules) and checks again.

**After Docker Desktop restarts.** The hang also breaks a running cluster, not only the next `k8s:apply`. kindnet enforces a policy in user space: the kernel queues the first packet of each new connection to a pod that a policy selects, and kindnet's controller answers allow or deny. When the controller hangs, nothing answers, and those packets are dropped. Every pod of `slot-demo` is selected (default deny), so all connections between them time out. The sites then answer `503` with `upstream connect error or disconnect/reset before headers. reset reason: connection termination`, and ztunnel's log shows `deadline has elapsed`, not `policy rejection`. Grafana, outside `slot-demo`, keeps working.

- **Repaired by itself.** On Docker Desktop, `k8s:apply` installs a watchdog (`task k8s:kindnet:watchdog`, `resources/k8s/kindnet-watchdog.yaml`, namespace `netpol-watchdog`). Every 2 minutes, a CronJob reaches a web server that a policy guards. If the server is ready but unreachable three times in a row, the CronJob restarts kindnet's DaemonSet, so the sites come back a few minutes after Docker Desktop starts. Its log says what it did: `kubectl logs -n netpol-watchdog -l probe=allowed --tail=5`. A run that restarted kindnet ends as failed, so its job and log stay for an hour after later runs succeed (`kubectl get jobs -n netpol-watchdog`); `kubectl get ds -n kube-system kindnet -o jsonpath='{.spec.template.metadata.annotations.kubectl\.kubernetes\.io/restartedAt}'` shows the time of the last restart. The CronJob's own pod is selected by no policy, and its connections to the API server do not pass through kindnet, so while kindnet hangs it can still read whether the server is ready and restart kindnet; only its probe of the web server passes through kindnet, which is how it detects the hang. It cannot load kernel modules, as `k8s:netpol:check` does before its restart; a restart alone has been enough. Elsewhere the task does nothing, and `k8s:delete:all` removes it.
- **By hand.** `task k8s:netpol:check` finds and repairs the same hang at once.
- **In production** this does not happen. Production clusters run Cilium, Calico or the cloud's CNI, which enforce policies in the kernel (eBPF or iptables) and keep enforcing the rules they loaded while their agent restarts. Their nodes are machines of their own, not one Docker Desktop restarting its containerd. kindnet is made for test clusters such as kind.

To see a policy work, run a check from a service's own pod: an ephemeral container shares its network and labels, so the policies treat it as that pod, e.g. `kubectl debug -n slot-demo $(kubectl get pod -n slot-demo -l app.kubernetes.io/name=game -o name) --profile=restricted --image=busybox:1.37 -it -- wget -T 3 -O /dev/null http://auth:9090/` (times out: game does not call auth; `kubectl debug` takes a pod, not a Deployment). The debug container stays in the pod until it is replaced.

### Mutual TLS between the pods

Every connection between the pods of `slot-demo` is mutual TLS, and each end knows the other by its ServiceAccount: Istio's **ambient** mesh (Istio 1.32, a shared cluster add-on in `istio-system`, `task k8s:istio:install`). No sidecar is added to any pod. Each node's **ztunnel** carries the connections of the pods in the mesh. **istio-cni** sends their traffic through it, and **istiod** signs the certificates (each names `spiffe://cluster.local/ns/slot-demo/sa/<ServiceAccount>`) and gives the ztunnels the policies. Only `istio-system` runs privileged; `slot-demo` keeps Pod Security restricted. The charts come from `blob.istio.io` (Istio left Google Cloud's storage and registry in December 2026), the images from Docker Hub.

```mermaid
flowchart LR
    subgraph egs["envoy-gateway-system"]
        ENV["Envoy<br/>sa envoy-slot-demo-…"]
    end
    subgraph mon["monitoring"]
        PROM["Prometheus"]
        AM["Alertmanager"]
        OTEL["OpenTelemetry Collector<br/>(outside the mesh)"]
    end
    subgraph ns["slot-demo (ambient, STRICT)"]
        PLAT["platform<br/>sa platform"]
        GAME["game<br/>sa game"]
        MYSQL["mysql<br/>sa mysql"]
        MAIL["mailpit"]
    end
    ENV -- "mTLS · :8080" --> PLAT
    PROM -- "mTLS · /metrics" --> PLAT
    AM -- "mTLS · :1025" --> MAIL
    PLAT -- "mTLS · callbacks :8080" --> GAME
    PLAT -- "mTLS · :3306" --> MYSQL
    GAME -- "mTLS · :3306" --> MYSQL
    PLAT -. "plain OTLP :4317" .-> OTEL
    PLAT -. "refused: game's gRPC :9090" .-x GAME
```

- **Which pods.** The namespace is in the mesh by its label `istio.io/dataplane-mode=ambient` (`task k8s:namespace`). So are the three clients from outside it, by their pods' label: the Gateway's Envoy (`infrastructure.labels` of the Gateway), Prometheus and Alertmanager (`podMetadata` in `resources/helm/kube-prometheus-stack.yaml`). The OpenTelemetry Collector, DNS and the API server stay outside, and are reached as before.
- **STRICT.** `deploy/bootstrap/base/mesh/peer-authentication.yaml` refuses any connection to a pod of `slot-demo` that does not come through the mesh: a pod outside it is reset. kubelet's probes and `kubectl port-forward` do not reach a pod over the network and still work, so the end-to-end tests against the cluster run as before.
- **Identities.** Each workload runs as its own ServiceAccount (`mesh/service-accounts.yaml`; NATS's comes from its chart, NACK's is `jetstream-controller`), none with an API token. Before, every pod was `default`, which no policy could tell apart.
- **Who may call whom.** `mesh/authorization-policies.yaml` denies everything (`allow-nothing`), then allows each workload's callers by identity and port, the same as the network policies' ingress. ztunnel holds a refused connection to it, and resets it.
- **With the network policies.** A connection through the mesh reaches the server's pod on HBONE's port, 15008, with the real port inside the tunnel. So each network policy rule between pods of the mesh allows 15008 beside its port. The network policies still choose which pods may connect at all. The AuthorizationPolicies choose the ports: platform reaches game (its callbacks), and the mesh refuses it game's gRPC API.
- **Seeing it.** `kubectl logs -n istio-system ds/ztunnel` has a line for each connection, with both identities (`src.identity`, `dst.identity`) and the real port (`dst.hbone_addr`). A refused one says `policy rejection`, and the caller's connection is reset. The caller cannot tell it apart by connecting alone: its own node's ztunnel takes the connection first, so `nc -z` says it connected. For example, from platform's pod, `kubectl debug -n slot-demo $(kubectl get pod -n slot-demo -l app.kubernetes.io/name=platform -o name) --profile=restricted --image=busybox:1.37 -i -- wget -T 3 -O /dev/null http://game:9090/` logs `connection closed due to policy rejection` for `sa/platform` to game's 9090.
- **A new connection** needs, besides its two network policy rules (with 15008), a rule in the callee's AuthorizationPolicy naming the caller's ServiceAccount and the port. **A new workload** needs its ServiceAccount (`serviceAccountName`).
- **The first apply** of the mesh puts the policies in place in the bootstrap step, and the pods take their ServiceAccounts in the later steps. In between, pods still running as `default` are refused for a few minutes. Prometheus restarts with its new label, and its history (kept in the pod) starts again. Later applies restart nothing.

### Pod Security

The `slot-demo` namespace enforces the Pod Security Standards' `restricted` profile (`task k8s:namespace` labels it on every apply): the API server refuses a pod that may run as root, may gain privileges, keeps a capability other than `NET_BIND_SERVICE`, or has no seccomp profile. The workloads' own settings are no longer the only safeguard: a manifest that forgets one is refused, not run. `enforce` is pinned to the cluster's version (`PSA_VERSION` in `resources/taskfiles/k8s.yaml`, now `v1.34`); `warn` and `audit` follow `latest`, so a newer, stricter version warns before it refuses.

| Workload | Runs as | Notes |
|---|---|---|
| auth, game, admin, payment, platform, the migration Jobs, `platform-onboard` | 65532 (distroless `nonroot`) | read-only root file system |
| platform-web, admin-web, game-client | 101 (`nginx`) | nginx's unprivileged image, port 8080 |
| mysql | 999 (`mysql`) | the image's user, which owns the data; started as it, the entrypoint skips its switch from root |
| redis | 999 (`redis`) | `redis.sh` writes the users file as it |
| mailpit | 1000 | keeps the mails in memory |
| nats, its config reloader | 1000 | the same user, since the reloader signals the server (`resources/helm/nats.yaml`) |
| nack | 1000 | `resources/helm/nack.yaml` |

Every container drops all capabilities and may not escalate privileges.

- **NATS's data.** NATS ran as root before, so its JetStream directory belonged to root, and the server, now user 1000, cannot write it (`storage directory is not writable`). kind's volumes are host directories, where `fsGroup` changes no owner. So the first `k8s:apply:data` hands the data over (`k8s:nats:data:chown`), right before it installs NATS again. A running server keeps writing files as root (a new message block, a consumer's state, the index it saves when it stops), so the task first scales NATS to 0 (if its StatefulSet is there). Then it relaxes the namespace to baseline, a root pod chowns the volume, and `k8s:apply:data` sets restricted again and starts NATS as 1000. NATS is down in between, and the services reconnect. After the upgrade, `k8s:nats:data:check` fails if any file under `/data/jetstream` still belongs to someone else. Once that check passes it marks the volume (`slot-demo/nats-data-owner=1000` on the PVC `nats-js-nats-0`), and the handover goes by that mark, not by the StatefulSet. So it also hands over a root volume that `k8s:delete` kept, and does nothing after the first pass, or on a new cluster, whose volume the check marks at its first apply.
- **Debugging.** An ephemeral container is checked like any other: `kubectl debug` needs `--profile=restricted`. In a service's pod, it then runs as the pod's user.
- **One-off pods.** A pod made by hand, such as the admin CLI (docs/04-admin-service.md) in a Job or with `kubectl run`, is refused like any other unless it sets the fields that a new workload (below) needs. The simplest way is a copy of the admin-migrate Job rendered by `kubectl kustomize --load-restrictor LoadRestrictionsNone deploy/migration/overlays/local`: the migration patch has given it the restricted securityContext (user 65532, as the image runs), and it has the database password and the secrets. Change its name and its `args` (for example `["admin", "reset", "--email", "boss@example.com", "--totp", "--activate"]`), apply it, read its log, then delete it. With `kubectl run`, `--overrides` has to give the whole container, with that securityContext (`--overrides` replaces the container list).
- **A new workload** needs `runAsNonRoot`, a numeric `runAsUser` (Kubernetes cannot check a name), `seccompProfile: RuntimeDefault`, `allowPrivilegeEscalation: false` and `capabilities: { drop: [ALL] }`. To see what the namespace would refuse, without changing it: `kubectl label --dry-run=server --overwrite ns slot-demo pod-security.kubernetes.io/enforce=restricted`.

### Secrets

The [Infisical guide](infisical-guide.md) has the concepts, the flows and the steps. The cluster's Secrets come from **Infisical**, an open-source secrets manager (Infisical Cloud), through **External Secrets Operator** (ESO, a shared add-on in the `external-secrets` namespace). The bootstrap overlay holds a SecretStore, the project's Infisical environment, and an ExternalSecret per Secret (`deploy/bootstrap/overlays/local/secrets/`), each naming a Secret's keys and the Infisical secrets that hold them; ESO makes the Secrets from them. Nothing secret is in the repository or comes from files on a developer's machine: `k8s:apply` needs neither `.secrets/` nor development passwords. Docker compose and `go run` keep the development secrets (`.secrets/`, `.env`).

| Secret | Holds | Can change on a running cluster |
|---|---|---|
| `app-secrets` | The JWT key pairs, the TOTP keys, the internal token, payment's mock secret, the provider secrets' key and our provider's secret, the first super admin's TOTP secret; mounted at `/secrets` | No: the TOTP and provider keys encrypt data in MySQL |
| `nats-auth`, `nack-nkey` | NATS's users ([NATS users](#nats-users-and-permissions)) | No: NATS reads them when it is installed |
| `mysql-secret` | Root's password and one per service | Yes |
| `redis-secret` | Redis's users ([Redis users](#redis-users)) | Yes |
| `admin-bootstrap` | The first super admin's password | Yes (it counts only while there is no admin) |

- **Setting it up.** In Infisical Cloud: a project, and two machine identities with Universal Auth, added to it. External Secrets Operator reads as the first, with the role Viewer (read only); the tasks write as the second, with the role Member, from your machine only. Their client IDs and secrets, the project's slug and ID and the environment go in `.env` (`.env.example`). `k8s:apply` stores the Viewer's in the cluster as the Secret `infisical-auth` (`task k8s:infisical:auth`): the one secret not in Infisical, since it is what reads Infisical.
- **Putting the values in.** `task k8s:secrets:upload` puts the cluster's current Secrets in Infisical, those of a release before Infisical (a name Infisical has with another value stops it before it changes anything). `FRESH=true` makes new values for all, for a new cluster and an empty environment (it refuses a cluster that has its Secrets, or MySQL's data). `cmd/k8ssecrets` does it with Infisical's Go SDK, and reads from the ExternalSecrets what to put where; it prints names, never values.
- **When they reach the cluster.** The ExternalSecrets sync on a change only (`refreshPolicy: OnChange`): `k8s:apply` has ESO read them all again (annotation `force-sync`) and waits until it has. A value changed in Infisical reaches the cluster at the next `k8s:apply`, then, in the order the pods need.
- **New passwords.** `task k8s:secrets:renew NAMES="mysql-secret redis-secret admin-bootstrap"` (any of them) puts new random passwords in Infisical, then in place: ESO syncs them, MySQL's users get theirs (signed in as root with the password MySQL's pod started with, root's too), then MySQL, Redis and the services restart, since each carries a checksum of the Secrets it reads (annotation `slot-demo/secrets`). `k8s:apply` takes the same steps for a password changed by hand in Infisical. It checks first that the ExternalSecrets are there and MySQL runs, before Infisical changes. Renew while MySQL runs: a MySQL that has already restarted with a root password it does not have no longer knows the old one. MySQL's probes pass even when it refuses a password, so `k8s:apply` signs in as each user once MySQL runs, and stops if one is refused: a `mysql-secret` changed in Infisical while MySQL was not running (after `k8s:delete`, which keeps its data) never reached its users, and the old values are in Infisical's version history. A new `redis-secret` signs everyone out (Redis keeps the sessions in memory).
- **From before Infisical.** ESO takes over a Secret of the same name that nothing owns, such as those of earlier releases, and `k8s:apply` removes the copy of their values that `kubectl apply` had kept in an annotation. Upload first: until Infisical has the values, `k8s:apply` stops at bootstrap and says so.
- **Another cluster** with data of its own needs an environment of its own (`INFISICAL_ENVIRONMENT`), since the keys of `app-secrets` encrypt that data.
- **Reading them.** `task k8s:admin` prints the first super admin's email, `admin-bootstrap`'s password and the TOTP secret: the admin's own unless it changed its password since, or `admin-bootstrap` was renewed after the admin was created. `task k8s:secrets:export` writes `app-secrets`'s files to `.task/k8s-secrets` (or `DIR=`, an empty or new directory), for the end-to-end tests against the cluster (`SECRETS_DIR=$PWD/.task/k8s-secrets task game:e2e`: an absolute path, since the tests run in their own directory).
- **The Cloudflare token** stays outside: `cloudflare-api-token`, in cert-manager's namespace, is made from `DNS_API_TOKEN` in `.env` (`task k8s:cert:apitoken`).

### NATS users and permissions

On Kubernetes NATS lets in only four users (`resources/helm/nats.yaml`), and each may publish and subscribe to its own subjects alone. A permission is a subject pattern: `*` is one token, `>` the rest. JetStream's API is subjects too (`$JS.API.…`, which nats.go's `jetstream` package builds from the calls), so the same rules decide who may create a consumer or delete a stream.

| User | Signs in with | Publishes | Subscribes | For |
|---|---|---|---|---|
| `game` | password | `game.>`, `slot-game.>` | `slot-game.>`, `_INBOX_game.>` | its events (GAME stream), its realtime broker |
| `platform` | password | `platform.>` | `_INBOX_platform.>` | its events (PLATFORM stream) |
| `admin` | password | `slot-admin.>`, and its consumer only: `$JS.API.CONSUMER.CREATE.PLATFORM.admin-dashboard.platform.round.closed`, `$JS.API.CONSUMER.INFO.PLATFORM.admin-dashboard`, `$JS.API.CONSUMER.MSG.NEXT.PLATFORM.admin-dashboard`, `$JS.API.STREAM.INFO.PLATFORM`, `$JS.ACK.PLATFORM.admin-dashboard.>` | `slot-admin.>`, `_INBOX_admin.>` | its realtime broker, the live dashboard's consumer |
| NACK | NKEY (the server holds its public key) | `$JS.API.>` | `_INBOX.>` | applying the Stream resources |

Replies come back on an inbox: JetStream's publish acknowledgements, API answers and the messages a pull consumer fetches. Each service sets its own prefix (`inboxPrefix` in its `configs/server.yaml`, `_INBOX_<user>`, `MQ_NATS_INBOX_PREFIX` to change it) and may subscribe to that one alone, so none reads the others' replies; NACK keeps the default `_INBOX`. A new service user needs both: the prefix in its config and `_INBOX_<user>.>` in its subscribe list, or each request it makes times out. The passwords, NACK's NKEY seed and public key are in the Secrets `nats-auth` and `nack-nkey` ([Secrets](#secrets)); the services read theirs as `MQ_NATS_USERNAME` and `MQ_NATS_PASSWORD`. Docker compose's NATS has no users, so a change that misses a permission works there and fails only on Kubernetes.

What to change with the code:

| Change | In `nats.yaml` |
|---|---|
| A new event under a service's prefix (`platform.bonus.granted`) | Nothing: `platform.>` covers it, and the stream already takes it |
| A new prefix, or a service publishing another's (`game` sending `platform.…`) | That user's `publish`, and the stream's subjects (`deploy/data/base/nats/streams.yaml`, `app/infra/nats/streams/`) |
| A new consumer, or a changed consumer name or filter | Its user's `$JS.API.CONSUMER.CREATE.<stream>.<name>.<filter>`, `INFO` and `MSG.NEXT.<stream>.<name>`, `$JS.API.STREAM.INFO.<stream>` and `$JS.ACK.<stream>.<name>.>`. With `FilterSubjects` (several filters) nats.go creates on `$JS.API.CONSUMER.CREATE.<stream>.<name>`, without the filter |
| A new service that connects | A user and password: keygen, the bootstrap overlay's `nats-auth`, the chart's `container.env`, the Deployment's `MQ_NATS_*`, and NATS's ingress in `network-policies/data.yaml` |

A missing permission does not drop the connection: the call fails with `Permissions Violation for Publish to "<subject>"`, and NATS logs the user and the subject: `kubectl logs -n slot-demo nats-0 -c nats | grep Violation`. Check the result after a change with `kubectl port-forward -n slot-demo pod/nats-0 18222:8222` and `curl "http://127.0.0.1:18222/jsz?streams=true&consumers=true"` (a stream's `last_seq`, a consumer's `ack_floor` and `num_pending`), or try a user's rights from a nats-box pod labelled as its service, so the network policy lets it in.

### Monitoring

[kube-prometheus-stack](https://github.com/prometheus-community/helm-charts/tree/main/charts/kube-prometheus-stack) runs in the `monitoring` namespace: Prometheus, Alertmanager and Grafana, with the Prometheus Operator, kube-state-metrics (pods, restarts) and node-exporter (the node). `task k8s:apply:monitoring`, the last step of `k8s:apply`, installs or upgrades it with `resources/helm/kube-prometheus-stack.yaml`, then Loki and Alloy ([Logs](#logs)), Tempo and the OpenTelemetry Collector ([Traces](#traces)), then applies `deploy/monitoring`. It is a shared add-on: Prometheus reads every namespace's ServiceMonitors and rules, and Grafana every namespace's dashboards.

- **Scraping.** The ServiceMonitor `backend` makes Prometheus read `/metrics` on the HTTP port of auth, game, admin, payment and platform every 30 seconds, each pod behind the Service (the metrics are in [Observability](#observability)). The `job` label is the service. Each service's network policy lets Prometheus (monitoring) in on its HTTP port: a new scrape target needs such a rule in its policy too, or it stays down. The sites have no metrics.
- **Storage.** Prometheus keeps 3 days in its pod: a restart of the pod starts the history again. A cluster that must keep it gives `prometheus.prometheusSpec.storageSpec` a volume.
- **The control plane.** The local cluster's etcd, scheduler, controller manager and kube-proxy are not scraped: they publish no metrics to pods, and the failed scrapes would only raise alerts.
- **Grafana.** https://grafana.<K8S_DOMAIN>, through slot-demo's Gateway, behind the admin site's allowlist; the user is `admin`, and `task k8s:grafana` prints its password, a random one the chart keeps in the secret `monitoring-grafana`. A route may only send to another namespace's Service that a ReferenceGrant there names: `resources/helm/grafana/reference-grant.yaml`, applied in `monitoring` by `k8s:apply:monitoring`, lets slot-demo's routes reach `monitoring-grafana` and nothing else (`k8s:delete` removes it). The route has no request timeout for Grafana Live's WebSocket (`/api/live/`) and 120 s for the rest, as slow queries pass Envoy's default 15 s. It replaces `kubectl port-forward`, which dropped requests when a dashboard sent many at once ("error creating forwarding stream ... Timeout occurred"). Prometheus and Alertmanager have no address of their own: Grafana has both as data sources, Explore queries Prometheus (`up` shows the scrape targets) and Alerting shows Prometheus's rules and alerts and Alertmanager's alerts and silences. The chart's dashboards (Kubernetes, nodes, Prometheus) come with it.

The project's dashboards are JSON files in `deploy/monitoring/base/dashboards/`, loaded from ConfigMaps labelled `grafana_dashboard=1`:

| Dashboard | Shows |
|---|---|
| Slot demo / Services | Every service: HTTP requests, 5xx ratio, p95 latency, gRPC calls served and their error ratio. For the services picked: requests, status codes, 5xx and latency by route, requests in progress, response sizes; gRPC calls, codes, latency and errors by method; CPU, memory, goroutines, heap, GC pauses, container restarts |
| Slot demo / Internal RPCs | The internal gRPC APIs on both sides: calls by caller and API, unknown outcomes and refusals by method, p95 latency as the caller waited and as the server took, and a table of every method over the time range |
| Slot demo / Logs | Every slot-demo pod's lines, from Loki: lines by app, errors and warnings by app, and the lines themselves, filtered by app, level and a search. The Services dashboard links to it, for the same time and service |
| Slot demo / OpenTelemetry Collector | From the collector's span metrics: each service's requests, error ratio and p95 duration (with exemplars that open a trace), the calls between services, the slowest spans; and the collector's health: spans accepted, refused, sent and failed, the queue to Tempo, its memory and CPU |
| Slot demo / Traces | The services' traces, from Tempo: the latest, the failed ones and the spins, filtered by service and a least duration; a trace id opens the trace. The Services and Logs dashboards link to it, and it to them |

Both split gRPC failures as `grpcx` does ([07](07-protocol.md#internal-grpc-apis)). **Refusals** are the codes of `grpcx.Refused`: `InvalidArgument`, `OutOfRange`, `Unauthenticated`, `PermissionDenied`, `NotFound`, `AlreadyExists`, `FailedPrecondition`, `Aborted`, `ResourceExhausted` and `Unimplemented`. The call was not applied, and a few are normal. **Errors** are every other code but `OK`, such as `Unknown`, `Internal`, `Unavailable`, `DeadlineExceeded` and `Canceled`. The outcome is unknown: the call may have been applied, so the caller retries it idempotently or compensates. An HTTP error is a 5xx; a 4xx is the caller's mistake.

Grafana does not save a dashboard loaded from a ConfigMap: the JSON in `dashboards/` is its one source. To change one, edit it in Grafana, export its JSON into `dashboards/` and apply ([monitoring guide](monitoring-guide.md#adding-or-changing-a-dashboard), which also covers writing the queries).

### Alerts

`deploy/monitoring/base/alerts.yaml` is a PrometheusRule with slot-demo's alerts. The money paths come first: the requests and calls that move credits. Each of them is idempotent and retried, so an error loses no money; a sustained one means players who cannot play or top up, and deposits and adjustments that wait.

| Alert | Fires when | Severity |
|---|---|---|
| `SlotDemoMoneyPathErrors` / `…Critical` | a server error (5xx) on a money route in the last 10 minutes, the first one of a counter too / over 5% of them for 5 minutes | warning / critical |
| `SlotDemoMoneyPathSlow` / `…Critical` | their p99 over 1 s for 10 minutes / over 2.5 s for 5 minutes | warning / critical |
| `SlotDemoWalletCallErrors` / `…Critical` | payment's `Deposit` or admin's `AdjustWallet` to platform ended with an error (outcome unknown) in the last 10 minutes / over 5% of them for 5 minutes | warning / critical |
| `SlotDemoWalletCallSlow` | those calls' p99 over 1 s for 10 minutes | warning |
| `SlotDemoServiceDown` | Prometheus cannot scrape a service's pod for 2 minutes | critical |
| `SlotDemoServerErrors` | over 5% of a service's requests, on every route, fail for 10 minutes | warning |
| `SlotDemoJobFailed` | a migration Job or `platform-onboard` ran out of retries | critical |
| `SlotDemoJobStuck` | one of them has run for over 15 minutes | warning |

The money routes are the provider API's `/rounds/debit`, `credit`, `rollback` and `settle` (platform), `POST /orders` and the provider's callback `/mock/notify` (payment), and an adjustment and its approval (admin). The wallet calls are counted by the caller, which also sees the calls that never reached platform. gRPC refusals are answers, not errors, as on the dashboards; a 4xx is not an error either.

A warning's critical counterpart is named `<name>Critical`. The stack's own inhibition compares only the namespace and the alert's name, so a shared name would let a critical alert on one route hold back the warnings of every other route. `alertmanager-config.yaml` holds a warning back only while the critical alert for the same route (job, method, route) or call (job, service, method) fires. A counter appears with its first error already counted, which `increase()` cannot see, so the warnings also count a series that is new in their window, when it surely is: Prometheus scraped its pod 10 minutes earlier without it, or the pod's process started since. A series Prometheus merely has no history of, after its own restart (its data is in an emptyDir) or a gap in the scrapes, holds older errors and fires nothing. `alertmanager-config.yaml`, an AlertmanagerConfig, gives the alerts whose `namespace` label is `slot-demo` a route of their own (the stack's generic ones about the namespace's pods, Deployments and Jobs included) and holds back the generic `TargetDown`, `KubeJobFailed` and `KubeJobNotCompleted` while slot-demo's own alert about the same service or Job fires. They are mailed to Mailpit, as the services' mails are (`task k8s:mailpit`, http://localhost:8026), grouped by alert and service: a critical one again every hour while it fires, a warning every 4 hours, and a mail when it ends. A real cluster's overlay replaces the receiver with a team's mailbox, chat or pager. Mailpit's NetworkPolicy lets the `monitoring` namespace's Alertmanager reach its SMTP port.

`deploy/monitoring/tests/alerts.test.yaml` tests every alert with promtool: series a minute apart, and the alerts that must fire, or not, at given times, with their texts. `task k8s:alerts:test` runs it in Docker, and CI's `alerts` job when `deploy/monitoring` changes. A new alert comes with its test: the [monitoring guide](monitoring-guide.md#testing-the-alerts-with-promtool) has how to write one, and how to check an alert on the cluster.

### Logs

[Loki](https://grafana.com/oss/loki/) stores the logs and [Grafana Alloy](https://grafana.com/oss/alloy-opentelemetry-collector/) collects them, both in the `monitoring` namespace, installed by `task k8s:apply:monitoring` with `resources/helm/loki.yaml` and `resources/helm/alloy.yaml`. Like the stack, they are shared add-ons: Alloy collects every namespace's pods, not slot-demo's only.

- **Collecting.** Alloy runs on every node (a DaemonSet) and tails the log files of the node's containers under `/var/log/pods`, the ones `kubectl logs` reads, so the services log as they did: JSON on stderr. What it does with them is `resources/helm/alloy/config.alloy`: each line gets the labels `namespace`, `app` (the pod's `app.kubernetes.io/name`, else its `app` label; for slot-demo's services, the same as Prometheus's `job`), `pod`, `container` and `stream`, and goes to Loki. The lines of Kubernetes's probes (`kube-probe` user agent) never do: the web front ends' nginx logs one every few seconds per pod, most of their lines, and Alloy drops them, counted in `loki_process_dropped_lines_total{reason="kube_probe"}`; the Go services do not log their health checks. Alloy keeps how far it has read each file on the node (`/var/lib/alloy`), so a new Alloy pod carries on from there rather than sending every file again.
- **Labels and content.** Loki indexes only the labels, so they are few and have few values. What a line says (its level, `request_id`, `user_id`, a request's status and path) is read when a query asks, with `| json`. Loki finds each line's level itself (`detected_level`) from the JSON's `level` or the text.
- **Storage.** One Loki process (SingleBinary) keeps its index and chunks on a 5 GiB volume for 72 hours, as long as Prometheus keeps its metrics; its compactor deletes what is older. Unlike Prometheus's history, the logs outlive a restart of Loki. A real cluster moves to the SimpleScalable mode with object storage (S3, GCS); Alloy and the queries stay the same.
- **In Grafana.** The stack's values add the data source `Loki` (uid `loki`). Explore searches it with LogQL, and the dashboard Slot demo / Logs shows slot-demo's lines. A request's lines in a service share its `request_id`; a line logged in a recorded trace has its `trace_id`, which opens the trace ([Traces](#traces)).
- **Its own metrics.** ServiceMonitors make Prometheus scrape Loki (lines received, queries) and Alloy (lines read and sent, errors).
- **Who reaches it.** Loki asks no credentials and holds every namespace's logs, which `kubectl logs` shows only to whom RBAC allows. A NetworkPolicy (in `loki.yaml`) lets only Alloy, Grafana and Prometheus reach its port 3100: no other pod can read the logs or push made-up lines.

`task k8s:alloy:check` checks with Alloy's image that `config.alloy` is valid and formatted (`alloy fmt -w` formats it), as CI's `alloy` job does when it changes. Searching the logs with LogQL is in the [monitoring guide](monitoring-guide.md#logs-and-logql).

### Traces

[Tempo](https://grafana.com/oss/tempo/) stores the traces, in the `monitoring` namespace, installed by `task k8s:apply:monitoring` with `resources/helm/tempo.yaml` (the chart is [grafana-community's](https://github.com/grafana-community/helm-charts): the grafana repository's tempo chart is deprecated). A trace is one request's path: a span for each step, in each service it reaches, with its duration and result, all sharing the trace's id.

- **Sending.** Each service sends its spans over OTLP gRPC to the [OpenTelemetry Collector](https://opentelemetry.io/docs/collector/) at `otel-collector.monitoring.svc:4317`, in batches, in the background: `TRACING_ACTIVE` and `TRACING_ENDPOINT` in `deploy/apps/base/kustomization.yaml`, `OTEL_RESOURCE_ATTRIBUTES` (the pod's name) in each Deployment. A pod reads them when it starts, so `k8s:apply:apps` restarts the services when its apply changes `backend-env`. The services' configs keep it off (`components.tracing`), as in docker compose.
- **The collector.** `task k8s:otel:install` installs it (chart [opentelemetry-collector](https://github.com/open-telemetry/opentelemetry-helm-charts), the contrib image) with `resources/helm/otel-collector.yaml`: one replica as a gateway between the services and the store, so the services know OTLP and one address, and the store can change without them. Its traces pipeline limits its memory (`memory_limiter`), adds the sending pod's Kubernetes metadata (`k8s_attributes`: `k8s.deployment.name`, `k8s.node.name`, …), batches, and sends the spans to Tempo with a queue and retries (5 minutes), so a restart of Tempo loses nothing; a collector or Tempo down loses spans, never requests. Two connectors derive metrics from the spans on the way, which Prometheus scrapes (port 8889): `spanmetrics` (`traces_spanmetrics_calls_total` and `traces_spanmetrics_duration_seconds_bucket` by service, span name, kind, status, route and RPC method, with exemplars) and `servicegraph` (`traces_service_graph_request_total` and its duration, by client and server; MySQL, Redis and NATS as nodes). Both need every span of a trace in the same collector: more replicas would put a tier with the `loadbalancing` exporter (by trace id) in front. `task k8s:otel:check` validates the config as the chart renders it, with the same otelcol-contrib in Docker.
- **What makes spans.** go-framework's servers and clients ([its tracing README](https://github.com/thor0155/go-framework/blob/main/tracing/README.md)): every HTTP request, named after its route; every gRPC call, on both sides; game's calls to platform's provider API; each `SpinRequest` on game's WebSocket (`Router.Trace`; pings are not traced); every MySQL statement and transaction (the SQL with `?`, never the values) and Redis command (its name only). The trace goes from service to service in the `traceparent` header and the gRPC metadata.
- **Across NATS.** platform's and game's outbox keeps a message's trace context in the row (the column `headers`, outbox schema version 2, migration `202612230000`), publishes the message in a span of that trace and sends the context in the NATS header. admin's dashboard consumer handles `platform.round.closed` in a span of the same trace. One spin is therefore one trace: game's WebSocket message, its debit and credit calls to platform, platform's statements, the publish, and admin counting the round.
- **Sampling.** Every trace is recorded (`TRACING_SAMPLE_RATIO`, 1). Background work, such as the outbox workers polling their tables, starts no trace: it would bury the requests'.
- **Storage.** One Tempo process keeps its blocks on a 5 GiB volume for 72 hours, as long as Loki keeps the logs; the traces outlive a restart of Tempo. A trace shows in searches about a minute after it ends, when Tempo deems it complete; opened by its id, it shows at once. A real cluster moves to tempo-distributed with object storage; the services and Grafana stay the same.
- **In Grafana.** The stack's values add the data source `Tempo` (uid `tempo`). Explore searches it with TraceQL, and the dashboard Slot demo / Traces lists the latest, failed and spin traces. Each links to the other: in Loki, a line's `trace_id` opens its trace (a derived field); in a trace, a span opens its service's lines with the trace's id, a minute either side. From the collector's metrics: Explore's Service Graph tab draws who calls whom, a span opens its rate, errors and p95 duration (`tracesToMetrics`), and Prometheus keeps exemplars (`exemplar-storage`), so a point of a span metric's histogram opens a trace that made it.
- **Its own metrics.** ServiceMonitors make Prometheus scrape Tempo (spans received, queries) and the collector (port 8888: spans accepted, refused, sent, failed, the queue), shown on the dashboard Slot demo / OpenTelemetry Collector.
- **Who reaches it.** Tempo asks no credentials and holds every request's trace, with its routes, its SQL and the users' ids. `resources/helm/tempo/network-policy.yaml` lets only the collector reach its OTLP port 4317, and Grafana and Prometheus its port 3200; the chart's other receivers (Jaeger, OTLP over HTTP) are reached by no one. The collector asks none either: `resources/helm/otel-collector/network-policy.yaml` lets only slot-demo's pods reach OTLP (4317, 4318) and Prometheus its metrics (8888, 8889).

Searching the traces with TraceQL is in the [monitoring guide](monitoring-guide.md#traces-and-traceql).

## CI (GitHub Actions)

[`ci.yml`](../.github/workflows/ci.yml) checks the pull requests and pushes to main that change code under `app/`, the task files, the workflow, the alerts in `deploy/monitoring` or Alloy's config in `resources/helm/alloy` (a change to docs or the rest of `deploy/` alone runs nothing). Within that, the `changes` job picks what to check: only the Go modules, front ends and end-to-end suites whose code changed. A change to `pkg` or to the shared `app/backend/.golangci.yml` checks every module; a change to the task files runs only `e2e` (`go` and `web` call go and npm directly), and a change to `ci.yml`, like a release, checks everything. A daily scheduled run checks every Go module on main, since govulncheck's database changes even when the code does not.

| Job | Contents |
|---|---|
| `go` (one per module) | `go.mod` tidy, wire, build, golangci-lint (`app/backend/.golangci.yml`), govulncheck, unit tests with `-race`. The tests start MySQL, Redis and NATS with testcontainers on the runner's Docker; a skipped test fails the job, so they cannot pass by not running. Only the modules that changed, all of them when `pkg` or `.golangci.yml` changed. |
| `proto` | `buf format` and `buf lint` of `app/backend/proto`, `pkg/pb` up to date with it (`buf generate` changes nothing), and `buf breaking` against the base commit (the pull request's base, or the commit before a push). Only when `proto/`, the buf files or `pkg/pb` changed. See [07-protocol.md](07-protocol.md#internal-grpc-apis). |
| `web` (one per front end) | The platform site and the back office build (type check included), run their unit tests and build their image with only the app in the context, as the release does; the game client runs its unit tests (its type check needs the Cocos editor's `temp/`). Only the front ends that changed. |
| `e2e` | Builds the images from the commit, starts the compose stack and runs every service's end-to-end suite; on failure the services' logs are uploaded as the `e2e-compose-logs` artifact. The image layers are cached in the GitHub Actions cache: with unchanged code an image only links again, since the build metadata changes every build. Only when the backend, `app/infra`, compose or a task file changed. The Cocos build needs a GUI, so CI has no game client image: an nginx answers on its port for the conformance checks. |
| `alerts` | promtool tests the alerts of `deploy/monitoring` against `tests/alerts.test.yaml`, as `task k8s:alerts:test` does. Only when `deploy/monitoring` changed. |
| `alloy` | Alloy's config, `resources/helm/alloy/config.alloy`, is valid and formatted, as `task k8s:alloy:check` checks. Only when `resources/helm/alloy` changed. |

Locally, `task backend:lint` and `task backend:vuln` run the same golangci-lint and govulncheck versions (golangci-lint v2: a v1 binary cannot read the config).

[`release.yml`](../.github/workflows/release.yml) publishes a release when a `v*` tag is pushed: it runs `ci.yml` on the tagged commit, whose e2e job builds the backend images as that version and saves them once every suite passed, then pushes those tested images, with the platform site and back office images, to Docker Hub as `thorlin/slot-demo-<name>:<tag>`, and `:latest` when the tag is the newest release (not a pre-release, not a fix of an older line). The repository needs the secrets `DOCKERHUB_USERNAME` and `DOCKERHUB_TOKEN` (an access token with read and write access).

The Cocos build needs a GUI, so CI does not build the game client image. Once the Release workflow succeeded for the tag, `task client:release`, on the tag's checkout, builds it with the Cocos CLI and pushes `thorlin/slot-demo-game-client` with the same tag (`docker login` first); it refuses while the workflow has not succeeded, so a client never ships without its backend. A team would run that build on a dedicated build machine registered as a CI runner instead.

Tags follow SemVer, `vMAJOR.MINOR.PATCH`, at `0.x` while this is a demo: MINOR is the roadmap phase (`v0.6.x` is phase 6), PATCH counts fixes and steps within it. A pre-release, `v0.6.0-rc.1`, tries the pipeline without moving `:latest`; so does a fix of an older line.

Releasing, from an up-to-date, clean `main` with `gh` and `docker` signed in:

```bash
task release TAG=v0.6.0                            # the whole pipeline below
task release TAG=v0.6.0 NOTES=true UPGRADE=true    # also the GitHub release, then k8s:upgrade
```

`task release` tags the current commit, so it starts only on `main`. It checks first that `TAG` is given, SemVer and not tagged yet, that the current commit is `origin/main` with nothing uncommitted, that `gh` is signed in and that the repository has the secrets `DOCKERHUB_USERNAME` and `DOCKERHUB_TOKEN` for `release.yml`. Then, stopping at the first step that fails:

1. `client:check`: the machine runs Windows or macOS (Cocos Creator has no other editor) and has Cocos Creator at `COCOS_CREATOR`, of the version in the client's `package.json`. `client:build` runs the same check. Then `client:hub:check`: Docker Hub's token service grants this machine's sign-in push access to `thorlin/slot-demo-game-client` (`resources/scripts/hub-push-check.sh` asks for a push token as `docker push` would and reads its access, without pushing). The client image is the release's last push, so a sign-in that cannot push stops the release before anything is tagged; `client:release` checks it too, before its build.
2. `client:build` and `client:test`: CI cannot build the game client, so a broken client stops the release before anything is tagged.
3. Tags the current commit and pushes the tag, which starts `release.yml`; the task follows the run of that commit, so a tag deleted and pushed again never picks up an earlier run (every check and end-to-end suite, then the backend and web images).
4. Waits for that run (`gh run watch`). If it fails, the tag stays: fix and release the next PATCH, since images of a pushed tag may already be out.
5. `client:release` with the build of step 2 (`BUILD=false`: `client:build` records the commit it built in `temp/build-commit`, and the release refuses a build of another commit, of uncommitted changes or with build options): pushes the game client image with the same tag, and `:latest` by the same rule.
6. With `NOTES=true`, `gh release create --generate-notes` (marked a pre-release for `-rc.N`). With `UPGRADE=true`, `task k8s:upgrade` on the current kubectl context.

By hand, the same steps are:

```bash
git tag v0.6.0 && git push origin v0.6.0   # release.yml: checks, e2e, push 12 images
gh run watch $(gh run list --workflow release.yml --branch v0.6.0 --limit 1 --json databaseId --jq '.[0].databaseId')
git switch --detach v0.6.0 && task client:release && git switch -   # then the game client
```

Image signing (cosign/sigstore) is not included.

Already in place: `claude.yml` (mention `@claude` in an issue or PR) and `claude-code-review.yml` (automatic PR review). See [github-actions-guide.md](github-actions-guide.md).
