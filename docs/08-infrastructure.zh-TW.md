# 08 基礎設施

[English](08-infrastructure.md) | 繁體中文

## 本機開發的兩種方式

### A. 全部用 docker-compose

```bash
task docker:up         # 先建置所有映像（docker:build），再啟動後端、兩個網站與遊戲客戶端
task docker:build      # 只建置；沒有遊戲客戶端的 Cocos 建置時會先建置
task docker:logs
task docker:down       # 停止 stack 的所有容器，不論由哪個 profile 啟動
```

`app/docker-compose.yaml` 只負責 include stack 的各部分，每部分一個檔案，放在 `app/compose/`：`infra.yaml`（資料儲存與 Mailpit）、`backend.yaml`（migration、五個服務、onboarding）、`web.yaml`（前端）。被 include 的檔案屬於同一個 project：一部分可以依賴另一部分的服務、加入它的 network（`admin-web` 加入 `admin-front`，這個 network 與 admin 一起宣告在 `backend.yaml`）。每個檔案都以 `app/` 為 project directory 被 include，所以相對路徑和以前一樣從 `app/` 起算。指令照舊使用 `app/docker-compose.yaml`（或在 `app/` 裡執行 `docker compose`）。YAML 錨點只在同一個檔案內有效，所以後端共用的建置參數、環境變數與 secrets 掛載放在 `backend.yaml` 開頭。

服務分成以下 profile，profile 可以橫跨多個檔案：

| Profile | 服務 | Task |
|---|---|---|
| `infra` | MySQL、Redis、NATS、Mailpit | `task docker:infra` |
| `backend` | 資料儲存、所有 migration、五個服務、遊戲商 onboarding | `task backend:build`、`task backend:up` |
| `web` | `platform-web`、`admin-web` | `task web:up`、`task admin-web:up` |
| `client` | `game-client` | `task client:up` |

`task docker:up` 會先建置所有映像（`docker:build`），所以容器不會跑到比程式碼舊的映像，接著啟用 `backend`、`web` 與 `client`；只有映像變了的容器會被重建（後端映像帶有精確到分鐘的建置時間，所以每次執行都會重建後端容器）。遊戲客戶端的映像會複製 `app/game-client/build/web-mobile`：還沒有的話，`docker:build` 會先以 `task client:build` 建置，這需要裝有 Cocos Creator 的 Windows 或 macOS，否則會停下並說明缺少什麼。`CLIENT=false`（`task docker:up CLIENT=false`）會略過遊戲客戶端。已有的建置會直接使用：修改客戶端後，請再執行 `task client:build`，然後以 `task client:up`（或 `task docker:up`）提供新的建置。

建置的快取有兩層。Docker 的 layer 快取會跳過輸入沒變的步驟（`package-lock.json` 沒變時的 `npm ci`）。BuildKit 的 cache mount 則在每次建置之間保留 Go 的模組快取、編譯快取與 npm 的下載快取（`app/backend/Dockerfile`、兩個網站的 Dockerfile），所以修改程式碼後，Go 只重新編譯有改動的套件：服務裡改一行，重建後端映像約 75 秒，原本約 250 秒。`docker builder prune` 會清空這兩層快取。layer 快取不會帶上 cache mount，所以 CI 另外以 [buildkit-cache-dance](https://github.com/reproducible-containers/buildkit-cache-dance) 把 Go 的 mount 存進 Actions cache（push 到 main 時儲存，PR 還原 main 的），與 layer 快取並存。`docker:down`、`docker:ps` 與 `docker:logs` 涵蓋所有 profile（`--profile "*"`）。CI 只啟動後端（`task backend:up`）。

### B. 基礎設施用 compose，服務用 `go run`（開發後端時建議）

```bash
task docker:infra      # 只啟動 MySQL / Redis / NATS / Mailpit（不開放 port）
task docker:forward    # 把基礎設施轉發到 127.0.0.1（類似 kubectl port-forward）
task auth:migrate && task auth:run
task game:migrate && task game:run
task admin:migrate && task admin:run
task payment:migrate && task payment:run
task platform:migrate && task platform:run
task admin-web:dev
```

用完以 `task docker:forward:stop` 關閉轉發。

### 遊戲客戶端

```bash
task client:build     # 以 Cocos CLI 建置到 app/game-client/build/web-mobile（需要 Cocos Creator 3.8.4 與桌面環境）
task client:up        # 以 nginx 於 http://localhost:5173 提供建置結果（compose profile client）
```

Cocos 建置無法在容器中執行，因此映像只複製在主機上建置好的結果。客戶端只以主機連接埠呼叫 game；可用 `CLIENT_GAME_URL`、`CLIENT_GAME_WS_URL` 覆寫，`CLIENT_LOADING_*` 則調整載入畫面的時間（見 [05-game-client.zh-TW.md](05-game-client.zh-TW.md)）。

### 平台網站

```bash
task web:dev          # Vite 開發伺服器 http://localhost:5175
task web:up           # nginx 映像 http://localhost:5175（compose profile web）
```

映像在 Node 階段建置網站。可用 `WEB_AUTH_URL`、`WEB_PLATFORM_URL`、`WEB_PAYMENT_URL` 覆寫瀏覽器使用的位址（見 [11-platform-web.zh-TW.md](11-platform-web.zh-TW.md#平台網站461)）。

`go run` 時讀取各服務的 `configs/*.local.yaml`（連到轉發後的 `127.0.0.1` port）；容器內讀取 `configs/*.yaml`（連到 compose 服務名稱）。任何設定都可以用環境變數覆寫（`${VAR:default}`）。

### 服務連接埠

| 服務 | compose（本機） | `go run` |
|---|---|---|
| auth HTTP | 8081 | 8081 |
| auth gRPC（內部；compose 只綁 127.0.0.1） | 9081 | 9081 |
| game HTTP | 8082 | 8082 |
| game WebSocket `/ws` | 8083 | 8083 |
| game gRPC（內部；compose 只綁 127.0.0.1） | 9082 | 9082 |
| admin HTTP / WebSocket | 8084 / 8085 | — |
| payment HTTP | 8086 | 8086 |
| payment gRPC（內部；compose 只綁 127.0.0.1） | 9086 | 9086 |
| platform HTTP | 8087 | 8087 |
| platform gRPC（內部；compose 只綁 127.0.0.1） | 9087 | 9087 |

開發環境把 `AUTH_RATE_LIMIT_MULTIPLIER`、`GAME_RATE_LIMIT_MULTIPLIER` 與 `PAYMENT_RATE_LIMIT_MULTIPLIER` 設為 20，避免重複跑測試時被擋。`PAYMENT_PUBLIC_BASE_URL`（預設 `http://localhost:8086`）是瀏覽器連到 payment 服務的位址，mock 付款頁的連結由它組成；`PLATFORM_GRPC_ADDR`（預設 `platform:9090`）是 payment 為已付款訂單入帳、以及 admin 呼叫 platform 的位址；game 則在 `PLATFORM_URL`（預設 `http://platform:8080`）呼叫 platform 的遊戲商 API。一次性的 `platform-onboard` 服務（`platform-migrate` 映像檔中的 `platformctl apply -f app/infra/onboard/slotdemo.yaml`）會在 platform 就緒後、每次 `up` 時透過 platform 的 gRPC API 上架遊戲商 `slotdemo` 與它的遊戲 `cosmic-cascade`（[13-provider-integration.zh-TW.md](13-provider-integration.zh-TW.md#上架流程)）。

### 測試

```bash
task backend:test                 # 所有模組的單元測試（TestRTP 跑 1,000 萬次 spin，約 20 秒）
task backend:proto                # 格式化並 lint proto/，產生 pkg/pb（要 commit）
task backend:proto:breaking       # 對 main 檢查 proto/ 的不相容修改
# 手動呼叫內部 gRPC API（grpcurl；compose 在 127.0.0.1 提供 reflection）
grpcurl -plaintext -H "authorization: Bearer $(cat .secrets/internal.token)" \
  -d '{"keyword":"@"}' 127.0.0.1:9081 slotdemo.auth.v1.UserService/ListUsers
task auth:e2e                     # 端對端，對執行中的 stack 測試
task game:e2e
NATS_URL=nats://127.0.0.1:14222 task game:e2e   # 一併檢查 outbox 事件（需先 task docker:forward）
E2E_LONG=1 task game:e2e          # 一併完整玩一輪 Free Spin
cd app/backend/game && go run ./cmd/rtpsim -rounds 100000000   # slot 數學模擬
task client:test                 # 客戶端型別檢查與單元測試
task client:e2e                  # 客戶端 net 層對執行中的 stack 測試
task client:test:browser         # 客戶端 UI 冒煙測試，headless Chrome（需先 task docker:up，或 backend:up 加 client:up）
task web:test                    # 平台網站型別檢查與單元測試
task web:test:browser            # 以 Chrome 執行平台網站的 Playwright 流程（需先 task docker:up，或 backend:up 加 web:up）
task provider:check:slotdemo     # 以遊戲商 slotdemo 的身分對 game 執行串接檢查（docs/13）
```

Go 測試以 testify（`require` 與 `assert`）斷言。e2e 測試共用的 `slotdemo/pkg/e2ekit` 只放這個 stack 特有的部分（envelope 呼叫、Mailpit、註冊好的玩家、遊戲商），不放斷言。

## docker-compose 組成

| 服務 | 映像 | 說明 |
|---|---|---|
| `mysql` | mysql:8.4 | 啟動時建立 `auth_db`、`game_db`、`admin_db`、`payment_db`、`platform_db`，各服務使用自己的帳號。初始化腳本是冪等的：`task docker:mysql:init` 會在既有 volume 上重跑，補上之後新增的資料庫與帳號 |
| `redis` | redis:7 | 共用實例，每個服務各有一個使用者，只能存取自己前綴（`auth:`、`game:`、`admin:`、`payment:`、`platform:`）底下的 key，見 [Redis 使用者](#redis-使用者) |
| `nats` | nats:2 | 事件匯流排（JetStream，資料存在 `nats-data` volume）與 realtime broker |
| `nats-init` | natsio/nats-box | 建立 JetStream stream 後結束；`game` 與 `platform` 在它完成後才啟動 |
| `mailpit` | axllent/mailpit | 開發用 SMTP；只開放 Web UI 在 `127.0.0.1:8025` 看信 |
| `auth-migrate` / `game-migrate` / `payment-migrate` / `platform-migrate` / `admin-migrate` | 各服務 migrate 映像 | 一次性執行後結束 |
| `auth` / `game` / `payment` / `platform` / `admin` | 各服務 server 映像 | 依賴 migrate 完成後啟動 |
| `game-client` | nginx + 預先建置的 Cocos web build | `http://localhost:5173`；profile `client`（`task client:up`） |
| `platform-web` | nginx + React build | `http://localhost:5175`；profile `web`（`task web:up`） |
| `admin-web` | nginx + React build，把 `/api/admin/` 轉給 admin，儀表板的 `/ws` 轉給 admin 的 realtime port | `http://localhost:5174`；profile `web`（`task admin-web:up`）。它位於獨立的網路 `admin-front`，固定位址 `172.30.0.10`，是 admin 唯一信任的 proxy（`HTTP_TRUSTED_PROXIES`）：稽核紀錄與依 IP 的限流看到的是管理員的位址，直接連線的呼叫者也無法偽造 `X-Forwarded-For`。正式環境也要以同樣方式信任 admin 前面的 ingress 或負載平衡器 |

## JetStream stream

game 與 platform 把 outbox 發布到 JetStream stream，每個服務一個：

| Stream | Subjects | 保留 |
|---|---|---|
| `GAME` | `game.>` | 7 天 |
| `PLATFORM` | `platform.>` | 7 天 |

依 NATS 的建議，stream 屬於基礎設施：服務只負責發布與訂閱，不建立也不修改 stream。這樣滾動更新時不同版本的副本不會互相改寫 stream，服務的 NATS 帳號也不需要 stream 管理權限。定義是 `app/infra/nats/streams/` 裡的 JSON 檔，格式與 `nats stream add --config` 相同；每次 `docker compose up` 時，`nats-init` 會建立各個 stream，或把它更新成檔案的內容。要修改時，改檔案後執行 `docker compose -f app/docker-compose.yaml run --rm nats-init`。`max_age` 以奈秒為單位，超過的訊息不論是否已被消費都會刪除。到 Kubernetes 階段，同樣的 stream 改用 NACK（NATS 的 JetStream controller）的 `Stream` 資源宣告。

## 存取基礎設施

基礎設施容器**不對本機開放任何 port**（Mailpit Web UI 除外，只綁 127.0.0.1），存取方式與 Kubernetes 一致：

| 方式 | 指令 | 用途 |
|---|---|---|
| exec | `task docker:mysql -- game_db`、`task docker:redis AS=game` | 進入資料庫 shell（Redis 以某個服務的使用者登入） |
| port-forward | `task docker:forward` / `task docker:forward:stop` | 本機 `go run`、GUI 工具連線 |

`docker:forward` 會在 compose 網路上為每個基礎設施啟動一個暫時的 socat 容器（`slot-fwd-*`），只綁定 `127.0.0.1`：

| 目標 | 本機 port | 環境變數 |
|---|---|---|
| mysql:3306 | 13306 | `MYSQL_HOST_PORT` |
| redis:6379 | 16379 | `REDIS_HOST_PORT` |
| nats:4222 | 14222 | `NATS_HOST_PORT` |
| mailpit:1025（SMTP） | 11025 | `SMTP_HOST_PORT` |

## Redis 使用者

所有服務共用一個 Redis，各自以自己的使用者登入，只能存取自己前綴底下的 key：一個服務被入侵，也讀不到、改不了其他服務的 session、驗證碼與限流資料。docker compose 與 Kubernetes 用同一支 script `app/infra/redis/redis.sh` 啟動 Redis：它依密碼寫出 ACL 檔，再啟動 server。

| 使用者 | 可讀寫 | 唯讀 |
|---|---|---|
| `auth` | `auth:*` | |
| `game` | `game:*` | `auth:tv:*` |
| `admin` | `admin:*` | |
| `payment` | `payment:*` | `auth:tv:*` |
| `platform` | `platform:*` | `auth:tv:*` |
| `default`（未登入） | 只能 PING，給健康檢查用 | |

- **`auth:tv:*`** 是 auth 為每位玩家保存的 token 版本（[01-auth-service.zh-TW.md](01-auth-service.zh-TW.md#token-設計)），game、payment、platform 用 GET 讀它來檢查玩家的 token。Lua script 宣告的 key 一律要求讀寫權限，所以 script 讀不到唯讀的 key：需要 `auth:tv:*` 的 script 應該放在 auth。
- **指令**：讀寫 key、Lua script、MULTI/EXEC。危險與管理類指令（FLUSHALL、KEYS、CONFIG、MONITOR、ACL 等）一律拒絕；SCAN 與 RANDOMKEY 也拒絕，因為它們會列出所有 key，而不只是自己的。所有使用者都沒有 pub/sub channel：realtime 的 broker 是 NATS。若服務把 `realtime.broker.driver` 改成 `redis`，要在它的使用者加上自己的 channel（`&<prefix>*`）。
- **密碼**：`<SVC>_REDIS_PASSWORD`，Redis 與該服務都會讀（服務讀的是 `DB_REDIS_PASSWORD`；使用者名稱就是服務名稱，可用 `DB_REDIS_USER` 改）。compose 與 `go run` 用開發預設值（`.env.example`、各服務的 `configs/server.local.yaml`）；Kubernetes 從 Secret `redis-secret` 取得。
- **新的 key 前綴**只要以服務名稱開頭就不必改任何設定。前綴以外的 key，或新增一個服務，要在 `redis.sh` 加一行；在那之前，對該 key 的每個指令都會回 `NOPERM`，compose 與 Kubernetes 都一樣，所以端對端測試會抓到。
- **變更要等 Redis 重新啟動才生效**，因為 `redis.sh` 是在啟動時寫出使用者：compose 在設定改變時會重建容器（`docker compose up`；只改 script 時用 `docker compose restart redis`）。Kubernetes 上 script 的 ConfigMap 名稱跟著內容變，所以新的 script 會讓 Redis rollout；`k8s:apply` 也會在 Redis 與各服務標上 `redis-secret` 的 checksum，所以改了密碼兩邊都會重啟（[機密](#機密)）（除此之外 `k8s:upgrade` 不會重啟 Redis）。
- **查看內容**：`task docker:redis AS=game -- get game:session:…` 以該服務的身分登入，看到的就是它能看到的。沒有管理員使用者；server 本身的指令（INFO、CLIENT LIST、MONITOR）要另外加一個使用者，再用 `docker exec` 執行。

## Go Workspace

```
app/backend/
├── go.work.example    本機 workspace 範本（go.work 本身不 commit）
├── pkg/go.mod         module slotdemo/pkg（require go-framework）
├── auth/go.mod        module slotdemo/auth（require go-framework 與 pkg，pkg 以 replace 指向本地）
├── game/go.mod
├── admin/go.mod
├── payment/go.mod
└── platform/go.mod
```

- 通用程式庫是獨立的 repo [`github.com/thor0155/go-framework`](https://github.com/thor0155/go-framework)：config、db、mq、生命週期（`obj`）、logger、migrator、realtime、errorx（通用錯誤碼）、security（Argon2id、TOTP、AES-GCM、讀取機密檔）、authx（含 token version 的 Ed25519 JWT）、httpserver（含健康檢查的 Gin 伺服器）、httpx（回應格式、錯誤對應、Bearer 驗證、每 IP 或每位玩家限流、呼叫其他服務內部 API 的 client）、outbox（發布到 NATS 的 transactional outbox）與 ticker（以生命週期物件執行的定時背景工作）。它不含任何本專案的規則，各 `go.mod` 都 require 已標記的版本。
- `pkg` 放本專案各服務共用的規則：`apierr`（平台業務錯誤碼及其 HTTP status）、`platform`（token audience）、`e2ekit`（各服務 e2e 測試共用的部分：stack 網址、機密檔、envelope 呼叫、Mailpit、註冊好的玩家）、`keygen` 與 `cmd/keygen`（開發用機密：本專案的清單，由 go-framework 的 `security/keygen` 產生），以及 `cmd/k8ssecrets`（叢集的機密，放進 Infisical：[機密](#機密)），服務以 `replace ../pkg` 引用。
- `go.work` 只在本機：`task backend:work` 從 `go.work.example` 建立。它把各模組串起來給 gopls 使用，並以 replace 把 go-framework 指向 slot_demo 旁邊的本地 checkout（`../go-framework`），修改框架不必發版就能立即生效。沒有本地 checkout 時，`task backend:work` 會自動移除該 replace，改用已發佈的版本。另一個 replace 固定使用較新的 `google.golang.org/genproto`：cockroachdb/errors 仍依賴舊的單一大模組，在 workspace 下會讓 grpc 與 protovalidate 的 import 出現 ambiguous import（各模組單獨建置時，例如 CI，不受影響）。在加入這個 replace 之前建立的 `go.work` 需要手動補上這行，或刪掉後重新建立。
- Docker 建置與 `task backend:tidy` 都以 `GOWORK=off` 執行，因此一律使用 `go.mod` 中的 go-framework 版本。
- 升級框架：先在 go-framework 打 tag 發版，再於 `pkg` 與各服務執行 `go get github.com/thor0155/go-framework@vX.Y.Z`（之後跑 `task backend:tidy`）。
- Docker 建置的 context 是 `app/backend`。每個映像的建置都在一個共用階段編譯所有服務，BuildKit 為所有映像只建一次，之後各自連結自己的指令（[github-actions-guide.zh-TW.md](github-actions-guide.zh-TW.md) 的映像建置快取）。

## 設定與機密

| 類型 | 本機 | Kubernetes |
|---|---|---|
| 一般設定 | `configs/*.yaml` + 環境變數 | ConfigMap |
| 機密（DB 密碼、JWT 私鑰、TOTP 加密金鑰、內部 Token、金流 secret、遊戲商密鑰的加密金鑰與遊戲商密鑰） | 根目錄 `.env`（不進版控，提供 `.env.example`）與 `.secrets/` | Secret，來自 Infisical（[機密](#機密)） |

開發用的 JWT 金鑰對（auth、admin、遊戲 session）以 `task keys:generate` 產生到 `.secrets/`（已加入 `.gitignore`）；它會保留既有檔案、只補上缺少的，因此拉下需要新金鑰的變更後要再執行一次（4.6.2 起需要 `game-jwt.key`；5.1 起需要 `admin-totp.key` 與首位超級管理員的 TOTP 金鑰 `admin-bootstrap.totp`）。

## 可觀測性

- 結構化日誌：zap，以 JSON 格式寫到 stderr，含 `request_id`、`user_id`，在已記錄的 trace 中另有 `trace_id`。在 Kubernetes 上，Alloy 把每個 pod 的日誌收進 Loki，在 Grafana 搜尋（[日誌](#日誌)）。
- Trace：設定 `TRACING_ACTIVE` 時（例如在 Kubernetes 上），每個服務透過 OTLP gRPC 送出 OpenTelemetry span（go-framework 的 `tracing`），經 OpenTelemetry Collector 轉給 Tempo 保存（[Trace](#trace)）。預設關閉，docker compose 也是（它沒有 Tempo）：關閉時 go-framework 完全不掛 OpenTelemetry（MySQL 用原本的 driver，middleware 直接跳過），沒有收集端就不必付出成本。
- 健康檢查：`/healthz`（存活）、`/readyz`（依賴就緒）、`/livez`。
- 指標：每個服務在自己的 HTTP port 以 `/metrics` 提供 Prometheus 指標（go-framework 的 `metrics`）。內容包括：依路由與狀態碼統計每個 HTTP 請求的次數與耗時；依 method 與狀態碼統計服務收到的每個 gRPC 呼叫，以及 admin 與 payment 呼叫其他服務的 gRPC 呼叫；另有 Go runtime 與 process 的指標。probe 與抓取指標的請求不計入。Gateway 只轉送 `/api/...` 路徑，所以 `/metrics` 只能在叢集內存取。

## Kubernetes

本機叢集（Docker Desktop 的 kind），以 Kustomize 管理：`deploy/` 的每個部分都有一個 base 和一個 `local` overlay。專案的所有資源都在 **`slot-demo` namespace**；少數 cluster 層級的物件（ClusterIssuer、GatewayClass）都以 `slot-demo` 命名或加上前綴，不會動到同一叢集上的其他專案。cert-manager、Envoy Gateway、External Secrets Operator 與監控 stack 是共用的叢集元件，移除專案時不會一併移除。

```
deploy/
├── bootstrap/   ClusterIssuer（Let's Encrypt，Cloudflare DNS-01）、萬用字元憑證
│                *.<K8S_DOMAIN>、network policy（network-policies/）；local overlay
│                加上來自 Infisical 的 secrets（secrets/）
├── data/        MySQL（StatefulSet）、Redis、Mailpit、NACK Stream 資源
├── migration/   各服務的 migration Job，使用發布的映像
├── apps/        服務、網站、Gateway 與路由、上架遊戲的 Job
└── monitoring/  Prometheus 要抓取的 slot-demo 目標、告警與寄送對象、Grafana dashboard
resources/helm/  NATS、NACK、kube-prometheus-stack、Loki、Alloy、Tempo 與 OpenTelemetry Collector chart 的 values；alloy/config.alloy 是
                 Alloy 處理日誌的設定；tempo/ 與 otel-collector/network-policy.yaml 是誰能連到它們
```

| 層 | 執行的內容 | 說明 |
|---|---|---|
| bootstrap | 由 External Secrets Operator 從 Infisical 產生的 Secret（[機密](#機密)）：`app-secrets`（金鑰與 token，與 compose 相同掛載於 `/secrets`）、`mysql-secret`、`redis-secret`（Redis 的使用者）、`nats-auth` 與 `nack-nkey`（NATS 的使用者）、`admin-bootstrap`；憑證、network policy | DNS-01 不需要公開位址就能證明網域。Cloudflare token 是 cert-manager namespace 的 secret `cloudflare-api-token`（`task k8s:cert:apitoken` 以 `DNS_API_TOKEN` 建立）。 |
| data | `mysql`、`redis`、`mailpit`，以及官方 chart 安裝、JetStream 存於 volume 的 `nats` | Service 名稱就是設定檔的預設主機名，映像不需修改即可執行。streams 是 NACK `Stream` 資源，定義與 `app/infra/nats/streams/*.json` 相同；NACK 以 namespaced 模式執行，只監看 `slot-demo`。NATS 只讓自己的使用者連線：game、platform、admin 用密碼，NACK 用 NKEY，每個使用者只能使用自己的 subject（`resources/helm/nats.yaml`）。Redis 與 compose 用同一支 script 啟動（ConfigMap `redis-init`），每個服務一個使用者（[Redis 使用者](#redis-使用者)）。 |
| migration | `auth-migrate` … `platform-migrate` Job，映像 tag 寫在 overlay 的 `images:` | Job 的 pod template 不能修改，所以 `k8s:apply:migration` 先刪除已完成的 Job，再執行該版本的 Job。admin 的 Job 與 compose 相同，會建立第一位超級管理員。 |
| apps | Deployment 與 Service `auth`、`game`、`admin`、`payment`、`platform`、`platform-web`、`admin-web`、`game-client`；Gateway；`platform-onboard` Job | 映像的預設值已經以 Service 名稱指向資料儲存與彼此，所以只設定與 compose 不同的部分：掛載於 `/secrets` 的機密檔、`mysql-secret` 的密碼、`HTTP_TRUSTED_PROXIES`（pod CIDR，Envoy 與 admin-web 在其中）、網站的公開網址與 payment 的 `PAYMENT_PUBLIC_BASE_URL`（overlay）。服務以 distroless 的 `nonroot`（UID 65532）在唯讀根檔案系統上執行，不帶任何 capability；probe 使用 `/readyz` 與 `/livez`。網站使用 nginx 的非特權映像，以它的 `nginx` 使用者（UID 101）在 port 8080 執行，同樣不帶任何 capability；它們的 Service 仍是 port 80。每個 pod 都符合 [Pod Security](#pod-security) 的 restricted。`platform-onboard` 與 compose 相同，登記遊戲商與它的遊戲，啟動網址為 `https://play.<K8S_DOMAIN>`。 |

overlay 會讀取目錄外的檔案（init script），所以 task 以 `kubectl kustomize --load-restrictor LoadRestrictionsNone` 建置。

**你的網域。** 網站放在你自己的網域下，該網域須位於你能管理的 Cloudflare zone：憑證在那裡以 DNS-01 驗證，所以網域不需要公開位址。在 `.env` 設定（見 `.env.example`）；bootstrap 與 apps overlay 中只有佔位字串 `K8S_DOMAIN` 與 `K8S_DNS_ZONE`，由 task 在套用時填入，因此 repository 裡不寫任何網域。

```bash
K8S_DOMAIN=slot-demo.example.com    # 網站：其下的 platform.、play.、admin.
K8S_DNS_ZONE=example.com            # 它所在的 Cloudflare zone
DNS_API_TOKEN=...                   # 對該 zone 有 Zone:DNS:Edit 權限的 Cloudflare token
```

任一個沒設定、或網域不在該 zone 底下時，task 會帶著說明停止。`task k8s:hosts` 會印出該網域要加到 hosts 檔的那一行。

```bash
task k8s:apply                      # 依序 bootstrap、data、migration、apps、monitoring，每一步都等待完成
task k8s:apply ISSUER=production    # 同上，使用瀏覽器信任的憑證
task k8s:upgrade                    # 發版後：同上，並讓服務與網站換用新映像
task k8s:hosts                      # K8S_DOMAIN 要加到 hosts 檔的那一行
task k8s:status                     # pod、volume、憑證、streams、Gateway、路由與抓取目標
task k8s:grafana                    # Grafana 的網址 https://grafana.<K8S_DOMAIN> 與 admin 密碼：dashboard、指標、日誌、trace
task k8s:mailpit                    # Mailpit 開在 http://localhost:8026：各服務的信，以及告警信
task k8s:alerts:test                # 以 Docker 執行告警的 promtool 測試
task k8s:alloy:check                # 以 Docker 檢查 Alloy 的設定有效且格式正確
task k8s:netpol:check               # 叢集確實執行 NetworkPolicy（k8s:apply 會先執行）
task k8s:kindnet:watchdog           # Docker Desktop：kindnet 的 policy controller 卡住時自動重啟它（k8s:apply 會安裝）
task k8s:delete                     # 移除專案但保留資料：namespace 中 PersistentVolumeClaim 以外的物件、ClusterIssuer、GatewayClass、NACK 的 CRD
task k8s:delete:all                 # 再加上資料（namespace）、cert-manager、Envoy Gateway、External Secrets Operator、監控 stack、Loki 與其中的日誌、Alloy、Tempo 與其中的 trace、OpenTelemetry Collector、它們的 CRD 與 Cloudflare token（會先確認）
```

**憑證的簽發者。** 預設使用 Let's Encrypt **staging**：沒有嚴格的簽發上限，但瀏覽器不信任。每個網站都會出現警告，要手動點「繼續」；平台網站以 iframe 開啟 play 主機上的遊戲，在 https://play.<K8S_DOMAIN> 直接開啟過一次並接受警告之前，遊戲會是空白的（iframe 裡無法點「繼續」；遊戲的 WebSocket 也一樣）。把 Let's Encrypt staging 的根憑證匯入系統的信任清單，警告就會消失。`ISSUER=production` 改用受信任的憑證，用在別無選擇的情況，例如 HTTP/3：Chrome 只對公開信任的憑證使用 QUIC，自行匯入的根憑證不算。production 對同一組名稱每週只簽 5 張，每次 `k8s:delete` 之後都會重簽。在執行中的叢集切換簽發者，cert-manager 會重新簽發，Gateway 不需重啟就會改用新憑證。

**刪除。** `k8s:delete` 移除專案，保留叢集上其他專案可能共用的部分：cert-manager、Envoy Gateway、External Secrets Operator、監控 stack 與 Cloudflare token。`k8s:delete:all` 連這些也移除，包含它們的 namespace 與 CRD（也包含 Gateway API 的 CRD，其他 gateway 可能也在用），執行前會先確認；之後的 `k8s:apply` 會重新安裝它們，並需要 `DNS_API_TOKEN`。`k8s:delete` 保留資料：它刪除 namespace 中 PersistentVolumeClaim 以外的所有物件（PVC 包括 MySQL 的，以及 NATS 的與其中的 stream），namespace 本身留著。StatefulSet 被刪除時會保留它的 PVC（`whenDeleted: Retain`），所以下一次 `k8s:apply` 會掛回同樣的 volume，玩家、錢包與帳本都還在；這時 MySQL 會略過初始化腳本，所以資料庫密碼必須仍是 Infisical 裡 `mysql-secret` 的那組（見[機密](#機密)）。`k8s:delete:all` 之後 Infisical 也保留這些機密，下一個叢集會沿用。`k8s:delete:all` 會刪除 namespace，連同其中的 PVC 與背後的 local-path volume（storage class 刪除 PVC 時一併刪除 volume），所以資料也一併刪除。

**更新與回滾。** `k8s:apply` 可以重複執行：`kubectl apply` 只修改有差異的部分，cert-manager 只在缺少時安裝，Envoy Gateway 會安裝或升級到 `ENVOY_GATEWAY_VERSION`（先更新它的 CRD，Helm 從不升級 CRD），NATS、NACK 與監控 stack 會升級到 repository 中指定的 chart 版本與 values（修改 `resources/helm/` 後，下次 apply 就會生效），migration 與上架遊戲的 Job 會重新執行（兩者都是冪等的）。本機 overlay 使用映像的 `latest` tag，也就是最新的 release；Kubernetes 每次啟動容器都會重新拉取 `latest` 映像。發版後，`task k8s:apply` 會跑新的 migration（它的 Job 會重新建立），但 manifest 沒有變動的 Deployment 會保留原本的 pod，上架 Job 也就會對著舊版 platform 執行。`task k8s:upgrade` 就是 `k8s:apply`，只是在套用新的 manifest 之後重啟服務與網站（`kubectl rollout restart`，不含資料儲存），讓新的 pod 同時用上新映像與新設定，每個新 pod 就緒後才停掉舊的。兩個 task 都在服務就緒後才建立上架 Job，所以它不會連到舊的或還在啟動的 platform。若要固定某個版本，例如回滾，把 migration 與 apps overlay 中 `images:` 的 `newTag` 設為該版本（`v0.6.1`）再 apply；tag 改變時 Deployment 會自動滾動更新。緊急時 `kubectl rollout undo -n slot-demo deployment/<name>` 比較快，但下一次 apply 會再套用 overlay 的版本。migration 不會回滾：它們只新增不刪改，所以前一版仍能在較新的 schema 上執行。

網站需要讓主機名稱指向 `127.0.0.1`（Docker Desktop 把 Gateway 的 LoadBalancer 開在 localhost）；在 hosts 檔（Windows 為 `C:\Windows\System32\drivers\etc\hosts`，其他系統為 `/etc/hosts`）加入：

```
127.0.0.1 platform.<K8S_DOMAIN> play.<K8S_DOMAIN> admin.<K8S_DOMAIN> grafana.<K8S_DOMAIN>
```

之後平台網站是 https://platform.<K8S_DOMAIN>，後台是 https://admin.<K8S_DOMAIN>（與 compose 相同的開發用超級管理員）。驗證信：`kubectl port-forward -n slot-demo svc/mailpit 8025`，再開 http://localhost:8025。

Gateway：使用共用的 Envoy Gateway controller（由 `task k8s:envoy:install` 安裝，或升級到 `ENVOY_GATEWAY_VERSION`），專案有自己的 GatewayClass `slot-demo`，所以 Envoy 也是專案自己的，隨 namespace 一起移除。HTTPS 使用萬用字元憑證；HTTP 只轉址到 HTTPS。localhost 的 80 與 443 port 同一時間只能給一個專案的 Gateway 使用。admin 路由只接受白名單內的網段，由 overlay 可調整的 `SecurityPolicy` 設定（[網段白名單](04-admin-service.zh-TW.md#網段白名單)）。

| Host | Path | Backend |
|---|---|---|
| `platform.<K8S_DOMAIN>` | `/api/auth`、`/api/platform`、`/api/payment` | auth、platform、payment |
| `platform.<K8S_DOMAIN>` | `/` | platform-web |
| `play.<K8S_DOMAIN>` | `/api/game`、`/ws` | game（`/ws` 走它的 realtime port，不設 request timeout） |
| `play.<K8S_DOMAIN>` | `/` | game-client |
| `admin.<K8S_DOMAIN>` | `/` | admin-web，它的 nginx 把 `/api/admin/` 與 `/ws` 轉給 admin（與 compose 相同：refresh cookie 維持同源） |

內部 API 是 port 9090 上的 gRPC，不建立任何路由；服務之間以 ClusterIP Service 直接呼叫，下面的 network policy 只讓呼叫端連得到（[09-security.zh-TW.md](09-security.zh-TW.md)）。網站呼叫的 API 都在自己的主機名稱下，所以 CORS 維持關閉。

### Gateway 的限流與標頭

**限流。** 每個網站（platform、play、admin）對同一個 client 位址（IPv4 或 IPv6）每分鐘最多接受 600 個請求（`deploy/apps/base/gateway/rate-limits.yaml`，一個 `BackendTrafficPolicy`）；超過時由 Envoy 直接回 `429`，是一般的回應，不是服務的錯誤格式。WebSocket 只在建立時算一次。Grafana 不設限：它在白名單之後，而且儀表板一次就會送出數十個查詢。這是擋在服務自己的限流之前的上限：服務的限流針對每個端點，依 IP 或玩家計數，存在 Redis（[09-security.zh-TW.md](09-security.zh-TW.md)）。這個上限讓洪水流量到不了服務，一般人瀏覽時則不會碰到。

- **Local，不是 global。** Envoy 在記憶體中計數，每個副本、每條 route 各算各的。同一個 client 的請求若分散到兩個副本，就有兩倍的額度；作為上限這可以接受，而 Gateway 目前只有一個副本。需要所有副本精確共用額度時，改用 Envoy Gateway 的 global 限流，搭配限流服務和它專用的 Redis（不用 slot-demo 的 Redis，那裡的使用者是各服務）。
- **Envoy Gateway 要 v1.8.5 以上。** 依位址計數的 local 限流，把位址存在每條 route 的 cache 裡：v1.8.5 起可存 10,000 個，之前只有 20 個。超過時新位址會擠掉舊位址，被擠掉的位址再進來時又拿到完整的額度。
- **位址是 Envoy 看到的那個**，也就是 TCP 對端，和後台白名單相同。在會隱藏 client 的負載平衡器或 SNAT 之後，所有 client 共用一份額度：Docker Desktop 上就是如此，所以每分鐘 600 是整個本機叢集共用的（e2e 測試走 port-forward，不經過 Gateway）。若負載平衡器會轉送原始位址，就信任它的標頭（ClientTrafficPolicy 的 `clientIPDetection`）。

**安全標頭。** Gateway 在每個回應（含 API 與 Grafana）設定 `Strict-Transport-Security`（一年），並在回應沒有時補上 `X-Content-Type-Options: nosniff` 與 `Referrer-Policy: strict-origin-when-cross-origin`（`security-headers.yaml`，一個 `ClientTrafficPolicy`）。HSTS 只放在這裡，因為只有這裡有 TLS。其餘標頭由網站的 nginx 自己設定，compose 與 Kubernetes 相同，所以瀏覽器測試面對的是同一份政策：

| 網站 | Content Security Policy | 被嵌入 |
|---|---|---|
| platform-web | 自己的檔案；也允許 inline style（Ant Design 會注入）；platform API 提供的遊戲圖示；連線到自己的 API（`AUTH_URL`、`PLATFORM_URL`、`PAYMENT_URL` 的 origin）；可嵌入 `GAME_ORIGINS` 的遊戲 | `frame-ancestors 'none'`、`X-Frame-Options: DENY` |
| game-client | 自己的檔案，沒有 inline script 或 style；`'unsafe-eval'`，因為 Cocos 以 `Function()`（以及 WebAssembly）編譯元件呼叫與反序列化，少了它遊戲無法啟動；連線到 `GAME_URL` 與 `GAME_WS_URL` 的 origin | `frame-ancestors` 為 `PLATFORM_ORIGINS` 的平台網站 |
| admin-web | 只有自己的 origin，也允許 inline style：API 與 WebSocket 都經過它的 nginx | `frame-ancestors 'none'`、`X-Frame-Options: DENY` |

政策在 nginx 啟動時依網站的執行期設定產生（`docker/18-csp.envsh`，在 nginx 填入設定模板之前載入），所以同一個映像可用於各個環境。新的遊戲主機要加進 platform-web 的 `GAME_ORIGINS`，新的平台網站要加進 game-client 的 `PLATFORM_ORIGINS`（以空白分隔；compose 為 `WEB_GAME_ORIGINS`、`CLIENT_PLATFORM_ORIGINS`）。只要政策擋下任何東西，不論在頁面本身或它開啟的 frame 裡，瀏覽器測試就會失敗（Playwright 的 `tests/ui/csp.ts`、client 的 `tests/ui/cdp.mjs`）。

### Network policy

`slot-demo` 裡的連線不論進出，沒有 policy 允許就連不上：`deploy/bootstrap/base/network-policies/default.yaml` 拒絕所有 ingress 與 egress，並讓每個 pod 都能查詢 DNS；每一類工作負載一個檔案（`data.yaml`、`services.yaml`、`sites.yaml`、`jobs.yaml`），列出它提供什麼、呼叫什麼。因此網站的 pod 連不到任何資料庫，服務只連得到它用到的資料儲存、服務與 port（例如 game：MySQL、Redis、NATS、platform 的遊戲商 API、collector），也沒有任何東西連得到網際網路（只有 NACK 連得到 API server，位址由 `k8s:apply:bootstrap` 從叢集讀出）。Envoy（envoy-gateway-system）連得到它路由的 HTTP port，Prometheus（monitoring）連得到 `/metrics`。這些 policy 在 bootstrap 階段隨 namespace 一起套用，早於 NATS 與 NACK 的 chart 啟動。kubelet 的 probe 與 `kubectl port-forward` 不是 pod 之間的流量，不受影響。兩個工作負載之間要新增連線時，兩端都需要規則：呼叫端的 egress 與被呼叫端的 ingress，兩者都要在自己的 port 之外加上 HBONE 的 15008（[雙向 TLS](#pod-之間的雙向-tls)）。

policy 只在叢集的網路外掛會執行它時才有效，不執行的叢集會默默忽略。`k8s:apply` 與 `k8s:upgrade` 一開始會執行 `task k8s:netpol:check`：在暫時的 namespace 裡，policy 允許的探測要連得到 web server，不允許的要被擋下，否則 task 停止。Docker Desktop 上由 kindnet 以 nftables queue 執行 policy，WSL 2 的 kernel 從 6.6 起才有這個功能（`wsl --update`；5.15 缺少 `CONFIG_NFT_QUEUE`，kindnet 的 log 會不斷出現 `netlink receive: no such file or directory`）。node 的 containerd 在 kindnet 底下重啟時，它的 policy controller 也會卡住，而每次啟動 Docker Desktop 都會發生：此時檢查會先載入 kernel 模組、重啟一次 kindnet，再檢查一次。

**Docker Desktop 重新啟動之後。** 這個卡住的問題不只影響下一次 `k8s:apply`，也會讓運作中的叢集壞掉。kindnet 在使用者空間執行 policy：凡是連到被 policy 選中的 pod，每條新連線的第一個封包都由核心放進 queue，等 kindnet 的 controller 回覆允許或拒絕。controller 卡住時沒人回覆，這些封包就被丟掉。`slot-demo` 的每個 pod 都被選中（預設拒絕），所以 pod 之間的連線全部逾時。網站會回 `503`，內容是 `upstream connect error or disconnect/reset before headers. reset reason: connection termination`。ztunnel 的日誌顯示的是 `deadline has elapsed`，不是 `policy rejection`。Grafana 不在 `slot-demo` 裡，照常運作。

- **自動修復。** 在 Docker Desktop 上，`k8s:apply` 會裝一個監看程式（`task k8s:kindnet:watchdog`、`resources/k8s/kindnet-watchdog.yaml`，namespace `netpol-watchdog`）。它是一個 CronJob，每 2 分鐘連一次受 policy 保護的 web server；若 server 已就緒、卻連續三次連不到，就重啟 kindnet 的 DaemonSet，所以 Docker Desktop 啟動後幾分鐘內網站就會恢復。它做了什麼都記在日誌裡：`kubectl logs -n netpol-watchdog -l probe=allowed --tail=5`。重啟了 kindnet 的那次執行會以失敗結束，所以之後的執行成功時，它的 job 與日誌仍會保留一小時（`kubectl get jobs -n netpol-watchdog`）；`kubectl get ds -n kube-system kindnet -o jsonpath='{.spec.template.metadata.annotations.kubectl\.kubernetes\.io/restartedAt}'` 會顯示最近一次重啟的時間。這個 CronJob 的 pod 本身沒有被 policy 選中，連 API server 也不經 kindnet，所以 kindnet 卡住時它仍能查詢 web server 是否就緒並重啟 kindnet；只有它連向 web server 的探測會經過 kindnet，這正是它用來偵測卡住的方式。它無法像 `k8s:netpol:check` 那樣先載入核心模組再重啟；目前只重啟就足以修復。在其他叢集上這個 task 什麼都不做，`k8s:delete:all` 會移除它。
- **手動修復。** `task k8s:netpol:check` 會立刻找出並修好同樣的問題。
- **正式環境**不會發生。正式叢集用 Cilium、Calico 或雲端供應商的 CNI，它們在核心裡執行 policy（eBPF 或 iptables），agent 重啟時已載入的規則仍繼續生效。正式環境的 node 也是各自獨立的機器，不會像 Docker Desktop 那樣整個 containerd 在網路外掛底下重啟。kindnet 是設計給 kind 這類測試叢集用的。

要親眼看 policy 的效果，可以從服務自己的 pod 測試：ephemeral container 與它共用網路和 label，policy 會把它當成那個 pod，例如 `kubectl debug -n slot-demo $(kubectl get pod -n slot-demo -l app.kubernetes.io/name=game -o name) --profile=restricted --image=busybox:1.37 -it -- wget -T 3 -O /dev/null http://auth:9090/`（會逾時：game 不呼叫 auth；`kubectl debug` 要指定 pod，不能是 Deployment）。debug 容器會留在 pod 裡，直到 pod 被替換。

### Pod 之間的雙向 TLS

`slot-demo` 裡 pod 之間的每條連線都是雙向 TLS（mTLS），兩端都以對方的 ServiceAccount 確認身分。這由 Istio 的 **ambient** mesh 負責：Istio 1.32，叢集共用元件，裝在 `istio-system`（`task k8s:istio:install`）。不會在任何 pod 加 sidecar。每個 node 上的 **ztunnel** 傳送 mesh 內 pod 的連線，**istio-cni** 把它們的流量導向 ztunnel，**istiod** 簽發憑證（每張都寫明 `spiffe://cluster.local/ns/slot-demo/sa/<ServiceAccount>`），並把 policy 交給各個 ztunnel。只有 `istio-system` 需要特權，`slot-demo` 仍是 Pod Security restricted。chart 來自 `blob.istio.io`（Istio 在 2026 年 12 月停用了 Google Cloud 上的儲存與映像倉庫），映像來自 Docker Hub。

```mermaid
flowchart LR
    subgraph egs["envoy-gateway-system"]
        ENV["Envoy<br/>sa envoy-slot-demo-…"]
    end
    subgraph mon["monitoring"]
        PROM["Prometheus"]
        AM["Alertmanager"]
        OTEL["OpenTelemetry Collector<br/>（不在 mesh 內）"]
    end
    subgraph ns["slot-demo（ambient、STRICT）"]
        PLAT["platform<br/>sa platform"]
        GAME["game<br/>sa game"]
        MYSQL["mysql<br/>sa mysql"]
        MAIL["mailpit"]
    end
    ENV -- "mTLS · :8080" --> PLAT
    PROM -- "mTLS · /metrics" --> PLAT
    AM -- "mTLS · :1025" --> MAIL
    PLAT -- "mTLS · callback :8080" --> GAME
    PLAT -- "mTLS · :3306" --> MYSQL
    GAME -- "mTLS · :3306" --> MYSQL
    PLAT -. "明文 OTLP :4317" .-> OTEL
    PLAT -. "拒絕：game 的 gRPC :9090" .-x GAME
```

- **哪些 pod 在 mesh 內。** namespace 以 label `istio.io/dataplane-mode=ambient` 加入 mesh（`task k8s:namespace`）。從外部連進來的三個 client 也以 pod 的 label 加入：Gateway 的 Envoy（Gateway 的 `infrastructure.labels`）、Prometheus 與 Alertmanager（`resources/helm/kube-prometheus-stack.yaml` 的 `podMetadata`）。OpenTelemetry Collector、DNS 與 API server 不在 mesh 內，連線方式不變。
- **STRICT。** `deploy/bootstrap/base/mesh/peer-authentication.yaml` 拒絕任何不經 mesh 連到 `slot-demo` pod 的連線：mesh 外的 pod 連進來會被重設（reset）。kubelet 的 probe 與 `kubectl port-forward` 不經網路連到 pod，照常運作，所以對叢集跑的 end-to-end 測試不受影響。
- **身分。** 每個 workload 以自己的 ServiceAccount 執行（`mesh/service-accounts.yaml`；NATS 的由它的 chart 建立，NACK 的是 `jetstream-controller`），都不掛載 API token。之前每個 pod 都是 `default`，任何 policy 都分不出誰是誰。
- **誰能呼叫誰。** `mesh/authorization-policies.yaml` 先拒絕一切（`allow-nothing`），再依身分與 port 放行每個 workload 的呼叫端，內容與 network policy 的 ingress 相同。被拒的連線由 ztunnel 擋下並重設。
- **與 network policy 的分工。** 經 mesh 的連線會連到目的 pod 的 HBONE port 15008，真正的 port 在 tunnel 裡。所以 mesh 內 pod 之間的每條 network policy 規則，都在它的 port 之外再允許 15008。network policy 仍決定哪些 pod 之間可以連線，AuthorizationPolicy 決定能用哪些 port：platform 連得到 game（它的 callback），但 mesh 拒絕它使用 game 的 gRPC API。
- **觀察。** `kubectl logs -n istio-system ds/ztunnel` 對每條連線都有一行紀錄，含兩端的身分（`src.identity`、`dst.identity`）與真正的 port（`dst.hbone_addr`）。被拒的連線會記為 `policy rejection`，呼叫端的連線被重設。只靠建立連線，呼叫端分辨不出是否被拒：它所在 node 的 ztunnel 會先接下連線，所以 `nc -z` 會顯示連上了。例如從 platform 的 pod 執行 `kubectl debug -n slot-demo $(kubectl get pod -n slot-demo -l app.kubernetes.io/name=platform -o name) --profile=restricted --image=busybox:1.37 -i -- wget -T 3 -O /dev/null http://game:9090/`，ztunnel 會記下 `sa/platform` 連 game 的 9090 時 `connection closed due to policy rejection`。
- **新增連線**時，除了兩條 network policy 規則（含 15008），被呼叫端的 AuthorizationPolicy 也要加一條規則，寫明呼叫端的 ServiceAccount 與 port。**新的 workload** 需要自己的 ServiceAccount（`serviceAccountName`）。
- **第一次套用** mesh 時，policy 在 bootstrap 階段就生效，pod 則在之後的階段才換上自己的 ServiceAccount。這段期間仍以 `default` 執行的 pod 會被拒絕幾分鐘。Prometheus 因為新的 label 重啟，它存在 pod 裡的歷史資料會重新開始。之後的 apply 不會重啟任何 pod。

### Pod Security

`slot-demo` namespace 強制套用 Pod Security Standards 的 `restricted` 設定（每次 apply 時由 `task k8s:namespace` 加上標籤）：API server 會拒絕可能以 root 執行、可能提升權限、保留 `NET_BIND_SERVICE` 以外的 capability，或沒有 seccomp profile 的 pod。安全不再只靠各 workload 自己的設定：漏了設定的 manifest 會被拒絕，而不是照樣執行。`enforce` 固定在叢集的版本（`resources/taskfiles/k8s.yaml` 的 `PSA_VERSION`，目前是 `v1.34`）；`warn` 與 `audit` 跟著 `latest`，所以較新、較嚴的版本會先警告，而不是直接拒絕。

| Workload | 執行身分 | 說明 |
|---|---|---|
| auth、game、admin、payment、platform、migration Job、`platform-onboard` | 65532（distroless 的 `nonroot`） | 唯讀根檔案系統 |
| platform-web、admin-web、game-client | 101（`nginx`） | nginx 的非特權映像，port 8080 |
| mysql | 999（`mysql`） | 映像本身的使用者，資料屬於它；以它啟動時，entrypoint 會跳過從 root 切換身分的步驟 |
| redis | 999（`redis`） | `redis.sh` 以它的身分寫出使用者檔 |
| mailpit | 1000 | 郵件存在記憶體中 |
| nats 與它的 config reloader | 1000 | 同一個使用者，因為 reloader 要送 signal 給 server（`resources/helm/nats.yaml`） |
| nack | 1000 | `resources/helm/nack.yaml` |

每個容器都移除所有 capability，並禁止提升權限。

- **NATS 的資料。** NATS 以前以 root 執行，所以 JetStream 目錄屬於 root，現在以 1000 執行的 server 無法寫入（`storage directory is not writable`）。kind 的 volume 是主機上的目錄，`fsGroup` 不會改變擁有者。所以第一次 `k8s:apply:data` 會在重新安裝 NATS 之前，先把資料交給 1000（`k8s:nats:data:chown`）。運作中的 server 會繼續以 root 寫入檔案（新的 message block、consumer 的狀態、停止時存下的 index），所以這個 task 會先把 NATS scale 到 0（若 StatefulSet 存在），暫時把 namespace 改成 baseline，由一個 root pod 對 volume 執行 chown，之後 `k8s:apply:data` 會把 namespace 設回 restricted，並以 1000 重新啟動 NATS。這段期間 NATS 會停擺，服務之後會自動重連。升級完成後，`k8s:nats:data:check` 只要發現 `/data/jetstream` 底下還有不屬於 1000 的檔案就會失敗。檢查通過後會在 volume 上做標記（PVC `nats-js-nats-0` 的 `slot-demo/nats-data-owner=1000`），交接是看這個標記、而不是看 StatefulSet，決定要不要執行。所以 `k8s:delete` 留下的 root volume 也會被交接；交接過一次之後，或是全新的叢集（它的 volume 在第一次 apply 時就會被檢查並標記），都什麼都不做。
- **除錯。** ephemeral container 一樣會被檢查：`kubectl debug` 要加 `--profile=restricted`。在服務的 pod 裡，它會以 pod 的使用者執行。
- **一次性的 pod。** 手動建立的 pod，例如以 Job 或 `kubectl run` 執行的 admin CLI（docs/04-admin-service.zh-TW.md），只要沒有設定下面「新增 workload」所列的欄位，一樣會被拒絕。最簡單的做法是複製 `kubectl kustomize --load-restrictor LoadRestrictionsNone deploy/migration/overlays/local` 渲染出的 admin-migrate Job：migration 的 patch 已經幫它加上 restricted 的 securityContext（user 65532，也就是映像本身的使用者），也帶有資料庫密碼和 secrets。改掉它的名稱和 `args`（例如 `["admin", "reset", "--email", "boss@example.com", "--totp", "--activate"]`），apply 之後看它的 log，再把它刪掉。若用 `kubectl run`，`--overrides` 必須寫出整個 container，並帶上那份 securityContext（`--overrides` 會整個取代 container 清單）。
- **新增 workload** 需要 `runAsNonRoot`、數字的 `runAsUser`（Kubernetes 無法檢查名稱）、`seccompProfile: RuntimeDefault`、`allowPrivilegeEscalation: false` 與 `capabilities: { drop: [ALL] }`。想知道 namespace 會拒絕哪些 pod 又不想改動它：`kubectl label --dry-run=server --overwrite ns slot-demo pod-security.kubernetes.io/enforce=restricted`。

### 機密

概念、流程圖與操作步驟見 [Infisical 使用說明](infisical-guide.zh-TW.md)。叢集的 Secret 來自開源的機密管理服務 **Infisical**（Infisical Cloud），由 **External Secrets Operator**（ESO，共用元件，在 `external-secrets` namespace）同步過來。bootstrap overlay 裡有一個 SecretStore（專案在 Infisical 的環境），以及每個 Secret 各一個 ExternalSecret（`deploy/bootstrap/overlays/local/secrets/`），寫明 Secret 的每個 key 對應 Infisical 的哪個 secret；ESO 依此產生 Secret。repository 裡沒有任何機密，也不再從開發者電腦的檔案取得：`k8s:apply` 不需要 `.secrets/`，也不需要開發用密碼。docker compose 與 `go run` 仍用開發用機密（`.secrets/`、`.env`）。

| Secret | 內容 | 叢集運作中能否更換 |
|---|---|---|
| `app-secrets` | JWT 金鑰對、TOTP 金鑰、內部 token、金流 mock 的 secret、遊戲商密鑰的加密金鑰與我們自己遊戲商的密鑰、首位超級管理員的 TOTP 金鑰；掛載於 `/secrets` | 不能：TOTP 與遊戲商金鑰加密了 MySQL 裡的資料 |
| `nats-auth`、`nack-nkey` | NATS 的使用者（[NATS 的使用者](#nats-的使用者與權限)） | 不能：NATS 只在安裝時讀取 |
| `mysql-secret` | root 密碼，以及每個服務一組 | 可以 |
| `redis-secret` | Redis 的使用者（[Redis 使用者](#redis-使用者)） | 可以 |
| `admin-bootstrap` | 首位超級管理員的密碼 | 可以（只在還沒有任何管理員時才有作用） |

- **設定。** 在 Infisical Cloud 建立一個專案，以及兩個使用 Universal Auth 的 machine identity 並加入專案。External Secrets Operator 用第一個讀取，角色為 Viewer（唯讀）；task 用第二個寫入，角色為 Member，只在你的電腦上使用。兩者的 client ID 與 secret、專案的 slug 與 ID，以及環境，都寫在 `.env`（見 `.env.example`）。`k8s:apply` 會把 Viewer 的憑證存進叢集，成為 Secret `infisical-auth`（`task k8s:infisical:auth`）：這是唯一不在 Infisical 裡的機密，因為它就是用來讀 Infisical 的。
- **放入值。** `task k8s:secrets:upload` 把叢集目前的 Secret（Infisical 之前的版本建立的）放進 Infisical；若 Infisical 已有同名但值不同的 secret，它會在改動任何東西之前停下。`FRESH=true` 為全部產生新值，用於新叢集與空的環境（叢集已有 Secret 或 MySQL 資料時會拒絕）。實際由 `cmd/k8ssecrets` 透過 Infisical 的 Go SDK 執行，並從 ExternalSecret 讀出什麼值該放哪裡；它只印出名稱，從不印出值。
- **何時進到叢集。** ExternalSecret 只在變更時同步（`refreshPolicy: OnChange`）：`k8s:apply` 會要 ESO 全部重新讀取（annotation `force-sync`）並等它完成。在 Infisical 改的值，會在下一次 `k8s:apply` 時進到叢集，並依 pod 需要的順序生效。
- **新密碼。** `task k8s:secrets:renew NAMES="mysql-secret redis-secret admin-bootstrap"`（任選）在 Infisical 產生新的隨機密碼並套用：ESO 同步後，MySQL 的使用者換上新密碼（用 MySQL pod 啟動時的 root 密碼登入設定，包括 root），接著 MySQL、Redis 與各服務重啟，因為它們都標上了所讀 Secret 的 checksum（annotation `slot-demo/secrets`）。在 Infisical 手動改的密碼，`k8s:apply` 也會走同樣的步驟。它會在改動 Infisical 之前，先確認 ExternalSecret 存在且 MySQL 正在運作。請在 MySQL 運作中更換：MySQL 若已經帶著它沒有的 root 密碼重啟，就再也不知道舊密碼了。MySQL 的 probe 在密碼被拒時仍會通過，所以 MySQL 起來後，`k8s:apply` 會以每個使用者登入一次，有一個被拒就停下：表示 `mysql-secret` 是在 MySQL 沒有運作時在 Infisical 改的（例如 `k8s:delete` 之後，它會保留資料），新密碼從未套到使用者上；舊值在 Infisical 的版本紀錄裡。新的 `redis-secret` 會讓所有人登出（Redis 把 session 存在記憶體）。
- **Infisical 之前的版本。** ESO 會接管沒有擁有者的同名 Secret，例如之前版本建立的那些；`k8s:apply` 也會移除 `kubectl apply` 留在 annotation 裡的那份明文。請先上傳：Infisical 還沒有這些值之前，`k8s:apply` 會在 bootstrap 停下並說明。
- **其他叢集**若有自己的資料，就需要自己的環境（`INFISICAL_ENVIRONMENT`），因為 `app-secrets` 的金鑰加密了那些資料。
- **讀取。** `task k8s:admin` 印出首位超級管理員的 email、`admin-bootstrap` 的密碼與 TOTP 金鑰：管理員之後若改過密碼，或在管理員建立後才 renew `admin-bootstrap`，印出的就不是它現在的密碼。`task k8s:secrets:export` 把 `app-secrets` 的檔案寫到 `.task/k8s-secrets`（或 `DIR=` 指定的空目錄或新目錄），供對叢集跑的 end-to-end 測試使用（`SECRETS_DIR=$PWD/.task/k8s-secrets task game:e2e`：要用絕對路徑，因為測試在自己的目錄執行）。
- **Cloudflare token** 不在其中：cert-manager namespace 的 `cloudflare-api-token` 由 `.env` 的 `DNS_API_TOKEN` 建立（`task k8s:cert:apitoken`）。

### NATS 的使用者與權限

Kubernetes 上的 NATS 只讓四個使用者連線（`resources/helm/nats.yaml`），每個使用者只能發布、訂閱自己的 subject。權限是 subject 的樣式：`*` 是一層，`>` 是之後的所有層。JetStream 的 API 也是 subject（`$JS.API.…`，由 nats.go 的 `jetstream` 套件依呼叫組出），所以誰能建立 consumer、誰能刪除 stream，也由同一套規則決定。

| 使用者 | 登入方式 | 發布 | 訂閱 | 用途 |
|---|---|---|---|---|
| `game` | 密碼 | `game.>`、`slot-game.>` | `slot-game.>`、`_INBOX_game.>` | 自己的事件（GAME stream）、即時訊息的 broker |
| `platform` | 密碼 | `platform.>` | `_INBOX_platform.>` | 自己的事件（PLATFORM stream） |
| `admin` | 密碼 | `slot-admin.>`，以及只限自己的 consumer：`$JS.API.CONSUMER.CREATE.PLATFORM.admin-dashboard.platform.round.closed`、`$JS.API.CONSUMER.INFO.PLATFORM.admin-dashboard`、`$JS.API.CONSUMER.MSG.NEXT.PLATFORM.admin-dashboard`、`$JS.API.STREAM.INFO.PLATFORM`、`$JS.ACK.PLATFORM.admin-dashboard.>` | `slot-admin.>`、`_INBOX_admin.>` | 即時訊息的 broker、即時儀表板的 consumer |
| NACK | NKEY（伺服器保存公鑰） | `$JS.API.>` | `_INBOX.>` | 套用 Stream 資源 |

回覆會送到 inbox：JetStream 的發布確認、API 回應，以及 pull consumer 拉取的訊息。每個服務設定自己的前綴（`configs/server.yaml` 的 `inboxPrefix`，即 `_INBOX_<user>`，可用 `MQ_NATS_INBOX_PREFIX` 修改），也只能訂閱這個前綴，所以讀不到其他服務的回覆；NACK 維持預設的 `_INBOX`。新增服務使用者時兩邊都要設定：config 裡的前綴，以及訂閱清單裡的 `_INBOX_<user>.>`，否則它發出的每個請求都會逾時。密碼、NACK 的 NKEY seed 與公鑰放在 Secret `nats-auth` 與 `nack-nkey`（[機密](#機密)）；服務以 `MQ_NATS_USERNAME` 與 `MQ_NATS_PASSWORD` 讀取自己的帳密。docker compose 的 NATS 沒有使用者，所以漏了權限的修改在 compose 上正常，只會在 Kubernetes 上失敗。

改程式時要跟著改的地方：

| 修改 | `nats.yaml` 要改什麼 |
|---|---|
| 服務在自己的前綴下新增事件（`platform.bonus.granted`） | 不用改：`platform.>` 已涵蓋，stream 也已收這個 subject |
| 新的前綴，或服務要發布別人的前綴（`game` 發 `platform.…`） | 該使用者的 `publish`，以及 stream 的 subjects（`deploy/data/base/nats/streams.yaml`、`app/infra/nats/streams/`） |
| 新增 consumer，或改了 consumer 的名稱或 filter | 該使用者的 `$JS.API.CONSUMER.CREATE.<stream>.<名稱>.<filter>`、`INFO` 與 `MSG.NEXT.<stream>.<名稱>`、`$JS.API.STREAM.INFO.<stream>`、`$JS.ACK.<stream>.<名稱>.>`。使用 `FilterSubjects`（多個 filter）時，nats.go 改用不含 filter 的 `$JS.API.CONSUMER.CREATE.<stream>.<名稱>` |
| 新的服務要連線 | 新增使用者與密碼：keygen、bootstrap overlay 的 `nats-auth`、chart 的 `container.env`、Deployment 的 `MQ_NATS_*`，以及 `network-policies/data.yaml` 裡 NATS 的 ingress |

缺少權限不會斷線：呼叫會失敗並回傳 `Permissions Violation for Publish to "<subject>"`，NATS 的 log 也會記下使用者與 subject：`kubectl logs -n slot-demo nats-0 -c nats | grep Violation`。修改後可以用 `kubectl port-forward -n slot-demo pod/nats-0 18222:8222` 與 `curl "http://127.0.0.1:18222/jsz?streams=true&consumers=true"` 確認結果（stream 的 `last_seq`、consumer 的 `ack_floor` 與 `num_pending`），或從帶有該服務 label 的 nats-box pod 測試使用者的權限，這樣 network policy 才會放行。

### 監控

[kube-prometheus-stack](https://github.com/prometheus-community/helm-charts/tree/main/charts/kube-prometheus-stack) 跑在 `monitoring` namespace：包含 Prometheus、Alertmanager 與 Grafana，以及 Prometheus Operator、kube-state-metrics（pod、重啟次數）與 node-exporter（節點）。`task k8s:apply:monitoring` 是 `k8s:apply` 的最後一步：它用 `resources/helm/kube-prometheus-stack.yaml` 安裝或升級這套 stack，接著是 Loki 與 Alloy（[日誌](#日誌)），以及 Tempo 與 OpenTelemetry Collector（[Trace](#trace)），再套用 `deploy/monitoring`。這是共用元件：Prometheus 讀取所有 namespace 的 ServiceMonitor 與規則，Grafana 讀取所有 namespace 的 dashboard。

- **抓取。** ServiceMonitor `backend` 讓 Prometheus 每 30 秒讀取 auth、game、admin、payment、platform 在 HTTP port 上的 `/metrics`，Service 背後的每個 pod 都會讀（指標內容見[可觀測性](#可觀測性)）。`job` label 就是服務名稱。每個服務的 network policy 都讓 Prometheus（monitoring）連入它的 HTTP port：新增抓取目標時，它的 policy 也要加上這條規則，否則目標會一直是 down。網站沒有指標。
- **儲存。** Prometheus 在自己的 pod 裡保留 3 天的資料：pod 重啟後歷史資料就重新開始。需要保留的叢集，請替 `prometheus.prometheusSpec.storageSpec` 加上 volume。
- **控制平面。** 本機叢集的 etcd、scheduler、controller manager 與 kube-proxy 不抓取：它們不對 pod 提供指標，抓取失敗只會觸發告警。
- **Grafana。** https://grafana.<K8S_DOMAIN>，經過 slot-demo 的 Gateway，套用 admin 網站的白名單；使用者是 `admin`，`task k8s:grafana` 會印出它的密碼，這是 chart 隨機產生的密碼，存在 secret `monitoring-grafana`。路由只能送往其他 namespace 中、有 ReferenceGrant 指名的 Service：`resources/helm/grafana/reference-grant.yaml` 由 `k8s:apply:monitoring` 套用在 `monitoring`，只允許 slot-demo 的路由連到 `monitoring-grafana`（`k8s:delete` 會移除它）。Grafana Live 的 WebSocket（`/api/live/`）不設請求逾時，其他請求 120 秒，因為慢的查詢會超過 Envoy 預設的 15 秒。它取代了 `kubectl port-forward`：dashboard 一次送出很多請求時，port-forward 會掉請求（「error creating forwarding stream ... Timeout occurred」）。Prometheus 與 Alertmanager 沒有自己的網址：Grafana 把兩者都設為資料來源，Explore 可以查 Prometheus（`up` 顯示抓取目標），Alerting 顯示 Prometheus 的規則與告警，以及 Alertmanager 的告警與靜音。chart 內建的 dashboard（Kubernetes、節點、Prometheus）也一併提供。

專案的 dashboard 是 `deploy/monitoring/base/dashboards/` 裡的 JSON 檔，從帶有 `grafana_dashboard=1` label 的 ConfigMap 載入：

| Dashboard | 內容 |
|---|---|
| Slot demo / Services | 所有服務：HTTP 請求數、5xx 比例、p95 延遲、收到的 gRPC 呼叫數與錯誤比例。選定的服務：依路由的請求數、狀態碼、5xx 與延遲，處理中的請求數、回應大小；依 method 的 gRPC 呼叫數、狀態碼、延遲與錯誤；CPU、記憶體、goroutine、heap、GC 暫停時間、容器重啟次數 |
| Slot demo / Internal RPCs | 從兩端看內部 gRPC API：依呼叫方與 API 的呼叫數；依 method 的結果未知與拒絕；呼叫方等待的 p95 延遲與 server 處理的 p95 延遲；以及時間範圍內每個 method 的總表 |
| Slot demo / Logs | 來自 Loki 的 slot-demo 各 pod 日誌：依 app 的行數、依 app 的錯誤與警告，以及依 app、等級與搜尋字串篩選的日誌本身。Services dashboard 有連結通往這裡，帶著相同的時間範圍與服務 |
| Slot demo / OpenTelemetry Collector | 由 Collector 的 span 指標算出：各服務的請求數、錯誤率與 p95 耗時（exemplar 可以開啟 trace）、服務之間的呼叫、最慢的 span；以及 Collector 的健康狀況：接收、拒收、送出與送出失敗的 span，送往 Tempo 的佇列，它的記憶體與 CPU |
| Slot demo / Traces | 來自 Tempo 的服務 trace：最新的、失敗的與 spin 的 trace，可依服務與最短耗時篩選；點 trace id 開啟該 trace。Services 與 Logs dashboard 有連結通往這裡，這裡也有連結回去 |

兩個 dashboard 都依 `grpcx` 的分類區分 gRPC 失敗（[07](07-protocol.zh-TW.md#內部-grpc-api)）。**拒絕**是 `grpcx.Refused` 的狀態碼：`InvalidArgument`、`OutOfRange`、`Unauthenticated`、`PermissionDenied`、`NotFound`、`AlreadyExists`、`FailedPrecondition`、`Aborted`、`ResourceExhausted` 與 `Unimplemented`。呼叫沒有被執行，少量出現是正常的。**錯誤**是 `OK` 以外的其他所有狀態碼，例如 `Unknown`、`Internal`、`Unavailable`、`DeadlineExceeded` 與 `Canceled`。結果未知：呼叫可能已經執行，所以呼叫方要以冪等的方式重試，或做補償。HTTP 的錯誤是 5xx；4xx 是呼叫方的錯。

Grafana 不能儲存從 ConfigMap 載入的 dashboard：`dashboards/` 裡的 JSON 是唯一的來源。要修改時，在 Grafana 上改好，匯出 JSON 存到 `dashboards/` 再套用（步驟與查詢的寫法見[監控使用說明](monitoring-guide.zh-TW.md#新增或修改儀表板)）。

### 告警

`deploy/monitoring/base/alerts.yaml` 是一個 PrometheusRule，內含 slot-demo 的告警。最優先的是金流路徑，也就是會移動點數的請求與呼叫。這些請求與呼叫都是冪等且會重試的，所以單一錯誤不會讓錢不見；但錯誤持續發生，代表玩家無法遊戲或儲值，儲值與人工調整也會延遲入帳。

| 告警 | 觸發條件 | 嚴重度 |
|---|---|---|
| `SlotDemoMoneyPathErrors` / `…Critical` | 最近 10 分鐘內，金流路由出現伺服器錯誤（5xx），counter 的第一筆錯誤也算／5 分鐘內超過 5% 失敗 | warning／critical |
| `SlotDemoMoneyPathSlow` / `…Critical` | 這些路由的 p99 在 10 分鐘內超過 1 秒／5 分鐘內超過 2.5 秒 | warning／critical |
| `SlotDemoWalletCallErrors` / `…Critical` | 最近 10 分鐘內，payment 的 `Deposit` 或 admin 的 `AdjustWallet` 呼叫 platform 以錯誤（結果未知）結束／5 分鐘內超過 5% | warning／critical |
| `SlotDemoWalletCallSlow` | 這些呼叫的 p99 在 10 分鐘內超過 1 秒 | warning |
| `SlotDemoServiceDown` | Prometheus 連續 2 分鐘抓不到某服務的 pod | critical |
| `SlotDemoServerErrors` | 某服務所有路由的請求，10 分鐘內超過 5% 失敗 | warning |
| `SlotDemoJobFailed` | migration Job 或 `platform-onboard` 用完重試次數 | critical |
| `SlotDemoJobStuck` | 上述 Job 執行超過 15 分鐘 | warning |

金流路由包括：provider API 的 `/rounds/debit`、`credit`、`rollback`、`settle`（platform），`POST /orders` 與金流商回呼 `/mock/notify`（payment），以及人工調整與其審核（admin）。錢包呼叫由呼叫方統計，因為呼叫方也看得到沒能送達 platform 的呼叫。gRPC 的拒絕是正常回應，不算錯誤，與 dashboard 的分類相同；4xx 也不算錯誤。

warning 對應的 critical 告警命名為 `<名稱>Critical`。stack 本身的 inhibition 只比對 namespace 與告警名稱，若共用名稱，某條路由的 critical 會壓住其他所有路由的 warning。`alertmanager-config.yaml` 只在同一路由（job、method、route）或同一呼叫（job、service、method）的 critical 觸發時壓住 warning。counter 第一次出現時就已經算進第一筆錯誤，`increase()` 看不到，所以 warning 也會把時間窗內新出現的 series 算進去，但只限確定是新的：10 分鐘前 Prometheus 抓過它的 pod 卻沒有這條 series，或 pod 的程序是之後才啟動的。至於 Prometheus 只是沒有歷史資料的 series（Prometheus 自己重啟後，資料存在 emptyDir；或抓取中斷過），裡面是更早的錯誤，不會觸發。`alertmanager-config.yaml` 是一個 AlertmanagerConfig：`namespace` label 為 `slot-demo` 的告警（包含 stack 內建、與這個 namespace 的 pod、Deployment、Job 有關的通用告警）走自己的路由；當 slot-demo 自己針對同一服務或 Job 的告警觸發時，會壓住通用的 `TargetDown`、`KubeJobFailed` 與 `KubeJobNotCompleted`。告警會寄到 Mailpit，與各服務的信件放在一起（`task k8s:mailpit`，http://localhost:8026），依告警與服務分組：critical 在觸發期間每小時重寄一次，warning 每 4 小時一次，結束時也會寄信通知。正式叢集的 overlay 會把收件對象換成團隊的信箱、聊天室或 pager。Mailpit 的 NetworkPolicy 允許 `monitoring` namespace 的 Alertmanager 連到它的 SMTP port。

`deploy/monitoring/tests/alerts.test.yaml` 以 promtool 測試每個告警：輸入每分鐘一筆的時間序列，檢查指定時間點應該觸發或不該觸發的告警，以及告警的文字。`task k8s:alerts:test` 用 Docker 執行；`deploy/monitoring` 有變動時，CI 的 `alerts` job 也會執行。新增告警時要一併加上測試：測試的寫法，以及怎麼在叢集上確認告警，見[監控使用說明](monitoring-guide.zh-TW.md#用-promtool-測試告警)。

### 日誌

[Loki](https://grafana.com/oss/loki/) 儲存日誌，[Grafana Alloy](https://grafana.com/oss/alloy-opentelemetry-collector/) 負責收集，兩者都在 `monitoring` namespace，由 `task k8s:apply:monitoring` 用 `resources/helm/loki.yaml` 與 `resources/helm/alloy.yaml` 安裝。和 stack 一樣是共用元件：Alloy 收集所有 namespace 的 pod，不只 slot-demo。

- **收集。** Alloy 在每個節點上跑一個（DaemonSet），讀取該節點上容器在 `/var/log/pods` 下的日誌檔，也就是 `kubectl logs` 讀的那些，所以服務照原本的方式寫日誌即可：JSON 寫到 stderr。處理方式在 `resources/helm/alloy/config.alloy`：每一行加上 `namespace`、`app`（pod 的 `app.kubernetes.io/name`，沒有就用 `app` label；slot-demo 的服務和 Prometheus 的 `job` 相同）、`pod`、`container` 與 `stream` 等 label，再送到 Loki。Kubernetes probe 的日誌（user agent 為 `kube-probe`）不會送出：前端的 nginx 每個 pod 每幾秒就記一行，佔它們日誌的大部分，Alloy 把它們丟掉，計入 `loki_process_dropped_lines_total{reason="kube_probe"}`；Go 服務本來就不記錄健康檢查。Alloy 把每個檔案讀到哪裡記在節點上（`/var/lib/alloy`），新的 Alloy pod 會從那裡接著讀，不會把所有檔案重送一次。
- **label 與內容。** Loki 只為 label 建索引，所以 label 要少、值的種類也要少。一行日誌的內容（等級、`request_id`、`user_id`、請求的狀態碼與路徑）在查詢時用 `| json` 讀出。每一行的等級由 Loki 自己從 JSON 的 `level` 或文字判斷（`detected_level`）。
- **儲存。** 一個 Loki 程序（SingleBinary）把索引與資料放在 5 GiB 的 volume，保留 72 小時，和 Prometheus 保留指標的時間相同；更舊的由 compactor 刪除。和 Prometheus 的歷史資料不同，Loki 重啟後日誌還在。正式叢集改用 SimpleScalable 模式搭配物件儲存（S3、GCS），Alloy 與查詢都不用改。
- **在 Grafana 裡。** stack 的 values 加上資料來源 `Loki`（uid `loki`）。在 Explore 用 LogQL 搜尋；dashboard「Slot demo / Logs」顯示 slot-demo 的日誌。同一個請求在一個服務裡的日誌有相同的 `request_id`；在已記錄的 trace 中寫下的日誌帶有 `trace_id`，可以開啟該 trace（[Trace](#trace)）。
- **它們自己的指標。** ServiceMonitor 讓 Prometheus 抓取 Loki（收到的行數、查詢）與 Alloy（讀取與送出的行數、錯誤）的指標。
- **誰能連到它。** Loki 不要求任何憑證，又存著所有 namespace 的日誌，而這些日誌用 `kubectl logs` 看時要有 RBAC 權限。NetworkPolicy（在 `loki.yaml`）只讓 Alloy、Grafana 與 Prometheus 連到它的 3100 port：其他 pod 都不能讀取日誌，也不能寫入偽造的日誌。

`task k8s:alloy:check` 用 Alloy 的映像檢查 `config.alloy` 有效且格式正確（用 `alloy fmt -w` 格式化）；它有變動時，CI 的 `alloy` job 也會檢查。用 LogQL 搜尋日誌的方法見[監控使用說明](monitoring-guide.zh-TW.md#日誌與-logql)。

### Trace

[Tempo](https://grafana.com/oss/tempo/) 儲存 trace，在 `monitoring` namespace，由 `task k8s:apply:monitoring` 用 `resources/helm/tempo.yaml` 安裝（chart 來自 [grafana-community](https://github.com/grafana-community/helm-charts)：grafana repo 的 tempo chart 已停止維護）。一條 trace 是一個請求走過的路徑：它到過的每個服務、每一步各有一個 span，記錄耗時與結果，全部共用這條 trace 的 id。

- **送出。** 每個服務在背景把 span 分批透過 OTLP gRPC 送到 [OpenTelemetry Collector](https://opentelemetry.io/docs/collector/) 的 `otel-collector.monitoring.svc:4317`：`TRACING_ACTIVE` 與 `TRACING_ENDPOINT` 在 `deploy/apps/base/kustomization.yaml`，`OTEL_RESOURCE_ATTRIBUTES`（pod 名稱）在各 Deployment。pod 只在啟動時讀取這些值，所以 `k8s:apply:apps` 的 apply 改到 `backend-env` 時會重啟服務。服務自己的設定（`components.tracing`）預設關閉，docker compose 也一樣。
- **Collector。** `task k8s:otel:install` 用 `resources/helm/otel-collector.yaml` 安裝（chart 為 [opentelemetry-collector](https://github.com/open-telemetry/opentelemetry-helm-charts)，使用 contrib 映像）：一個 replica，以 gateway 模式放在服務與儲存之間，讓服務只需要知道 OTLP 和一個位址，換儲存後端也不必動服務。它的 traces pipeline 會限制記憶體（`memory_limiter`）、加上送出者 pod 的 Kubernetes 資訊（`k8s_attributes`：`k8s.deployment.name`、`k8s.node.name` 等）、分批，再帶著佇列與重試（5 分鐘）把 span 送到 Tempo，所以 Tempo 重啟不會遺失 span；Collector 或 Tempo 掛掉只會遺失 span，不影響請求。途中兩個 connector 從 span 算出指標，由 Prometheus 抓取（port 8889）：`spanmetrics`（`traces_spanmetrics_calls_total` 與 `traces_spanmetrics_duration_seconds_bucket`，依服務、span 名稱、種類、狀態、路由與 RPC 方法，帶 exemplar）與 `servicegraph`（`traces_service_graph_request_total` 與耗時，依呼叫端與被呼叫端；MySQL、Redis、NATS 也是節點）。兩者都需要同一條 trace 的所有 span 進到同一個 Collector：要多個 replica 時，前面得再加一層以 trace id 分流的 `loadbalancing` exporter。`task k8s:otel:check` 用同版本的 otelcol-contrib（在 Docker 中）驗證 chart 產生的設定。
- **哪些地方產生 span。** go-framework 的 server 與 client（[它的 tracing README](https://github.com/thor0155/go-framework/blob/main/tracing/README.zh-TW.md)）：每個 HTTP 請求，以路由命名；每次 gRPC 呼叫，兩端都有；game 呼叫 platform provider API；game WebSocket 上的每個 `SpinRequest`（`Router.Trace`；ping 不追蹤）；每條 MySQL SQL 與交易（記錄帶 `?` 的 SQL，絕不記錄值）與 Redis 指令（只記名稱）。trace 透過 `traceparent` header 與 gRPC metadata 在服務之間傳遞。
- **跨 NATS。** platform 與 game 的 outbox 把訊息的 trace context 存在資料列裡（欄位 `headers`，outbox schema 第 2 版，migration `202612230000`），在同一條 trace 的 span 中發布訊息，並把 context 放進 NATS header。admin 的 dashboard consumer 在同一條 trace 的 span 中處理 `platform.round.closed`。所以一次 spin 就是一條 trace：game 的 WebSocket 訊息、它對 platform 的扣款與派彩呼叫、platform 的 SQL、發布，以及 admin 計入這一局。
- **取樣。** 每條 trace 都記錄（`TRACING_SAMPLE_RATIO`，1）。背景工作（例如 outbox worker 輪詢資料表）不會開始新的 trace：否則會淹沒請求的 trace。
- **儲存。** 一個 Tempo 程序把 block 放在 5 GiB 的 volume，保留 72 小時，和 Loki 保留日誌的時間相同；Tempo 重啟後 trace 還在。trace 結束約一分鐘、Tempo 判定它完整之後，才搜尋得到；用 id 開啟則立刻看得到。正式叢集改用 tempo-distributed 搭配物件儲存，服務與 Grafana 都不用改。
- **在 Grafana 裡。** stack 的 values 加上資料來源 `Tempo`（uid `tempo`）。在 Explore 用 TraceQL 搜尋；dashboard「Slot demo / Traces」列出最新的、失敗的與 spin 的 trace。兩邊互相連結：在 Loki 中，一行日誌的 `trace_id` 可以開啟它的 trace（derived field）；在 trace 中，span 可以開啟它所屬服務帶有該 trace id 的日誌，前後各一分鐘。來自 Collector 的指標：Explore 的 Service Graph 分頁畫出誰呼叫誰；span 可以開啟它的請求率、錯誤率與 p95 耗時（`tracesToMetrics`）；Prometheus 保存 exemplar（`exemplar-storage`），所以 span 指標直方圖上的點可以開啟造成它的 trace。
- **它自己的指標。** ServiceMonitor 讓 Prometheus 抓取 Tempo（收到的 span、查詢）與 Collector（port 8888：接收、拒收、送出、送出失敗的 span 與佇列）的指標，顯示在 dashboard「Slot demo / OpenTelemetry Collector」。
- **誰能連到它。** Tempo 不要求任何憑證，又存著每個請求的 trace，包含路由、SQL 與使用者 id。`resources/helm/tempo/network-policy.yaml` 只讓 Collector 連到它的 OTLP port 4317，只讓 Grafana 與 Prometheus 連到 3200；chart 的其他接收端（Jaeger、OTLP over HTTP）沒有任何 pod 能連到。Collector 同樣不要求憑證：`resources/helm/otel-collector/network-policy.yaml` 只讓 slot-demo 的 pod 連到 OTLP（4317、4318），只讓 Prometheus 抓取它的指標（8888、8889）。

用 TraceQL 搜尋 trace 的方法見[監控使用說明](monitoring-guide.zh-TW.md#trace-與-traceql)。

## CI（GitHub Actions）

[`ci.yml`](../.github/workflows/ci.yml) 檢查修改到 `app/` 程式碼、task 檔、workflow、`deploy/monitoring` 告警或 `resources/helm/alloy` 中 Alloy 設定的 pull request 與推送到 main（只改文件或 `deploy/` 的其他部分不會執行）。執行時再由 `changes` job 挑出要檢查的部分：只跑程式碼有變更的 Go 模組、前端與端對端測試。改到 `pkg` 或共用的 `app/backend/.golangci.yml` 會檢查所有模組；改到 task 檔只跑 `e2e`（`go` 與 `web` 直接呼叫 go 與 npm），改到 `ci.yml` 與發布版本一樣全部檢查。另有每天一次的排程，對 main 檢查所有 Go 模組：程式碼沒變，govulncheck 的弱點資料庫也會更新。

| Job | 內容 |
|---|---|
| `go`（每個模組一個） | `go.mod` 是否 tidy、wire、build、golangci-lint（`app/backend/.golangci.yml`）、govulncheck、帶 `-race` 的單元測試。測試以 testcontainers 在 runner 的 Docker 上啟動 MySQL、Redis、NATS；有測試被 skip 就讓 job 失敗，測試不會因為沒跑而通過。只跑有變更的模組，改到 `pkg` 或 `.golangci.yml` 時全部跑。 |
| `proto` | 對 `app/backend/proto` 執行 `buf format` 與 `buf lint`，確認 `pkg/pb` 與它一致（`buf generate` 不會產生任何變更），並對 base commit 執行 `buf breaking`（pull request 的 base，或 push 之前的 commit）。只在 `proto/`、buf 設定檔或 `pkg/pb` 有變更時執行。見 [07-protocol.zh-TW.md](07-protocol.zh-TW.md#內部-grpc-api)。 |
| `web`（每個前端一個） | 平台網站與後台執行 build（含型別檢查）、單元測試，並以只含該 app 的 context 建置映像（與發版時相同）；遊戲客戶端只跑單元測試（它的型別檢查需要 Cocos 編輯器產生的 `temp/`）。只跑有變更的前端。 |
| `e2e` | 以該 commit 建置映像、啟動 compose stack，執行每個服務的端對端測試；失敗時把各服務的 log 上傳為 `e2e-compose-logs` artifact。映像的 layer 存在 GitHub Actions 快取：程式碼沒變的映像只重新連結，因為建置資訊每次都會變。只在 backend、`app/infra`、compose 或 task 檔有變更時執行。Cocos build 需要 GUI，CI 沒有遊戲客戶端映像：由一個 nginx 在它的 port 上回應串接檢查。 |
| `alerts` | 以 promtool 依 `tests/alerts.test.yaml` 測試 `deploy/monitoring` 的告警，與 `task k8s:alerts:test` 相同。只在 `deploy/monitoring` 有變動時執行。 |
| `alloy` | 檢查 Alloy 的設定 `resources/helm/alloy/config.alloy` 有效且格式正確，與 `task k8s:alloy:check` 相同。只在 `resources/helm/alloy` 有變動時執行。 |

本機執行 `task backend:lint` 與 `task backend:vuln`，使用與 CI 相同版本的 golangci-lint 與 govulncheck（golangci-lint v2：v1 讀不了這份設定）。

推送 `v*` tag 時，[`release.yml`](../.github/workflows/release.yml) 發布該版本：先對該 commit 執行 `ci.yml`，其 e2e job 以該版本建置後端映像，所有測試通過後保存這些映像；接著把這些測試過的映像，連同平台網站與後台的映像，推送到 Docker Hub，名稱為 `thorlin/slot-demo-<name>:<tag>`；該 tag 是最新的正式版本（不是 pre-release，也不是舊版線的修正）時也推送 `:latest`。repository 需要設定 secrets `DOCKERHUB_USERNAME` 與 `DOCKERHUB_TOKEN`（具讀寫權限的 access token）。

Cocos build 需要 GUI，CI 不建置遊戲客戶端映像。Release workflow 對該 tag 成功後，在該 tag 的 checkout 上執行 `task client:release`，以 Cocos CLI 建置並以相同 tag 推送 `thorlin/slot-demo-game-client`（先 `docker login`）；workflow 尚未成功時它會拒絕執行，客戶端不會在沒有對應後端的情況下發布。團隊開發時會改在登記為 CI runner 的專用建置機上執行這一步。

Tag 採用 SemVer：`vMAJOR.MINOR.PATCH`，demo 階段維持 `0.x`。MINOR 對應 roadmap 的階段（`v0.6.x` 為階段六），PATCH 計算該階段內的修正與小步驟。Pre-release（`v0.6.0-rc.1`）用來試跑流程，不會更新 `:latest`；舊版線的修正也不會。

在已與遠端同步、乾淨的 `main` 上，`gh` 與 `docker` 都已登入後發布：

```bash
task release TAG=v0.6.0                            # 下面的整條流程
task release TAG=v0.6.0 NOTES=true UPGRADE=true    # 另外建 GitHub Release，再跑 k8s:upgrade
```

`task release` 把 tag 打在目前的 commit，所以只能在 `main` 上開始。它先檢查有給 `TAG`、符合 SemVer 且尚未有這個 tag、目前的 commit 就是 `origin/main` 且沒有未提交的變更、`gh` 已登入，以及 repository 有 `release.yml` 要用的 secrets `DOCKERHUB_USERNAME` 與 `DOCKERHUB_TOKEN`。接著依序執行，任何一步失敗就停下：

1. `client:check`：這台電腦是 Windows 或 macOS（Cocos Creator 沒有其他平台的編輯器），且 `COCOS_CREATOR` 有 Cocos Creator，版本與客戶端 `package.json` 相同。`client:build` 也會做同樣的檢查。接著是 `client:hub:check`：Docker Hub 的 token 服務確實給這台電腦的登入帳號推送 `thorlin/slot-demo-game-client` 的權限（`resources/scripts/hub-push-check.sh` 像 `docker push` 一樣要一個 push token，再讀它給的權限，不會真的推送）。客戶端映像是發布的最後一次推送，所以登入帳號不能推送時，發布會在打 tag 之前就停下；`client:release` 在建置前也會檢查。
2. `client:build` 與 `client:test`：CI 無法建置遊戲客戶端，所以客戶端有問題時，在打 tag 之前就停下。
3. 在目前的 commit 打 tag 並推送，觸發 `release.yml`；task 追蹤的是這個 commit 的那次執行，tag 刪掉重推時不會誤用先前的執行（所有檢查與端對端測試，再推送後端與網站映像）。
4. 等待該次執行（`gh run watch`）。失敗時 tag 保留：修正後發布下一個 PATCH，因為已推送的 tag 可能已有映像發出。
5. 以第 2 步的建置執行 `client:release`（`BUILD=false`：`client:build` 會把建置的 commit 記在 `temp/build-commit`，發布時若建置來自其他 commit、有未提交的變更或帶了建置選項就拒絕）：以相同 tag 推送遊戲客戶端映像，`:latest` 規則相同。
6. `NOTES=true` 時執行 `gh release create --generate-notes`（`-rc.N` 標為 pre-release）；`UPGRADE=true` 時在目前的 kubectl context 執行 `task k8s:upgrade`。

手動執行的相同步驟：

```bash
git tag v0.6.0 && git push origin v0.6.0   # release.yml：檢查、e2e、推送 12 個映像
gh run watch $(gh run list --workflow release.yml --branch v0.6.0 --limit 1 --json databaseId --jq '.[0].databaseId')
git switch --detach v0.6.0 && task client:release && git switch -   # 接著是遊戲客戶端
```

不包含映像簽章（cosign/sigstore）。

已建立：`claude.yml`（在 issue 或 PR 留言 `@claude`）與 `claude-code-review.yml`（PR 自動 review），說明見 [github-actions-guide.zh-TW.md](github-actions-guide.zh-TW.md)。
