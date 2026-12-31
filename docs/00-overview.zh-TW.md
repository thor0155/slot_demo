# 00 系統總覽

[English](00-overview.md) | 繁體中文

## 目標

以 Go + wire DI、[go-framework](https://github.com/thor0155/go-framework) 的 lifecycle 與 realtime 框架、docker-compose、Kustomize，建構 Spinstack，一套模擬的 iGaming 平台：

- **遊戲客戶端**：Cocos Creator 網頁遊戲，只負責 Slot 遊戲，由平台網站以 iframe 開啟。
- **管理後台**：React，管理會員、觀察遊玩情況、查詢下注與錢包。
- **後端**：Go 微服務，拆成 `auth`、`platform`、`game`、`payment`、`admin` 五個服務。`platform` 於 4.5 階段從 game 拆出，擁有錢包（見 [10-platform.zh-TW.md](10-platform.zh-TW.md)）。

## 架構

```mermaid
flowchart TB
    web["React 平台網站<br/>登入 / 大廳 / 會員 / 儲值"]
    client["Cocos 遊戲客戶端 (web)<br/>Slot 遊戲"]
    adminweb["React 管理後台<br/>會員 / 下注 / 錢包 / 監控"]
    gw["Gateway<br/>compose：直連 · K8s：Envoy Gateway"]
    auth["auth<br/>註冊 / 登入<br/>OTP / JWT"]
    game["game<br/>Slot 引擎 / 局紀錄<br/>WS 推播"]
    admin["admin<br/>管理員 / 會員管理<br/>錢包調整 / 監控"]
    payment["payment<br/>儲值訂單<br/>mock 金流商 / 入帳"]
    platform["platform<br/>錢包 / 帳變"]
    nats[["NATS"]]
    authdb[("MySQL<br/>auth_db")]
    gamedb[("MySQL<br/>game_db")]
    admindb[("MySQL<br/>admin_db")]
    paymentdb[("MySQL<br/>payment_db")]
    platformdb[("MySQL<br/>platform_db")]
    redis[("Redis<br/>共用實例，每個 key 前綴一個使用者")]

    web -- "HTTPS REST" --> gw
    web -- "iframe、啟動網址" --> client
    client -- "HTTPS REST / WS" --> gw
    adminweb -- "HTTPS REST / WS" --> gw
    gw -- "/api/auth/*" --> auth
    gw -- "/api/game/*, /ws" --> game
    gw -- "/api/admin/*, /ws" --> admin
    gw -- "/api/payment/*" --> payment
    gw -- "/api/platform/*" --> platform
    game -- internal --> auth
    admin -- internal --> game
    admin -- "internal 調整" --> platform
    game -- "debit / credit / rollback" --> platform
    payment -- "internal 入帳" --> platform
    game -- "outbox → publish" --> nats
    nats -- subscribe --> admin
    platform -- "餘額回呼" --> game
    auth --> authdb
    game --> gamedb
    admin --> admindb
    payment --> paymentdb
    platform --> platformdb
    platform -- "outbox → publish" --> nats
    auth & game & payment & admin & platform --> redis
```

## 服務切分與職責

| 服務 | 職責 | 擁有的資料 |
|---|---|---|
| **auth** | 玩家註冊、Email 驗證、登入、TOTP、Token 簽發與撤銷、個人資料 | `auth_db`：users、refresh_tokens、login_logs |
| **game** | Slot 數學引擎、局紀錄（下注與派彩透過 platform）、玩家 WebSocket | `game_db`：rounds、player_game_state、outbox、settings |
| **platform** | 玩家錢包與帳變：遊戲局的扣款、派彩與回滾，儲值與調整入帳；遊戲目錄、公告與大廳 | `platform_db`：wallets、wallet_ledger、rounds、round_transactions、games、announcements、outbox |
| **payment** | 儲值方案與訂單、金流商（mock）與回呼、透過 platform 為已付款訂單入帳並重試 | `payment_db`：payment_orders |
| **admin** | 管理員帳號/權限/TOTP、會員管理（代理 auth）、錢包調整（代理 platform）、即時監控、稽核 | `admin_db`：admin_users、admin_refresh_tokens、audit_logs |

### 核心原則

1. **資料擁有權**：每個服務只讀寫自己的資料庫；跨服務一律透過 API 或事件，不跨庫查詢。
2. **錢包只有一個寫入者**：所有餘額變動（下注、派彩、回滾、儲值、管理員調整）都在 platform 服務的單一 MySQL 交易中完成，並寫入帳變流水。其他服務以冪等鍵呼叫 platform。
3. **伺服器權威**：Slot 結果只在伺服器端以 `crypto/rand` 產生；客戶端只負責呈現。
4. **金額一律整數**：以「分」（1/100 點）為單位的 `int64`，不使用浮點數。

## 通訊方式

| 類型 | 用途 | 技術 |
|---|---|---|
| 客戶端 → 服務 | 一般請求（登入、查詢、儲值） | HTTPS REST/JSON |
| 客戶端 ⇄ game | Spin、餘額推播、踢線 | WebSocket（realtime 框架，二進位 frame + msgpack） |
| 後台 ⇄ admin | 即時監控推送 | WebSocket（realtime 框架） |
| 服務 → 服務（同步） | admin 查會員、調錢包；payment 為已付款訂單入帳 | 內部 gRPC（port 9090，內部 token；[07](07-protocol.zh-TW.md#內部-grpc-api)） |
| 遊戲商 → platform | game 以遊戲商 `slotdemo` 的身分兌換啟動 token、為遊戲局扣款與派彩（[13-provider-integration.zh-TW.md](13-provider-integration.zh-TW.md)） | 遊戲商 API（`/api/platform/v1/provider/*`，每家遊戲商各自簽名） |
| 服務 → 服務（非同步） | 局結算、錢包變動事件 | NATS（game 與 platform 以 transactional outbox 發布） |

> 為何客戶端不用 WebTransport：Cocos Creator 官方只提供 HTTP 與 WebSocket，原生平台不支援 WebTransport，Slot 也屬於請求/回應型、對延遲不敏感的玩法。realtime 框架仍保留 WebTransport 實作，只是設定為 `websocket`。

## Port 規劃

| 元件 | 本機 `go run` | 容器內 | compose 對外 |
|---|---|---|---|
| auth HTTP | 8081 | 8080 | 8081 |
| auth gRPC（內部） | 9081 | 9090 | 127.0.0.1:9081 |
| game HTTP | 8082 | 8080 | 8082 |
| game WebSocket | 8083 | 8081 | 8083 |
| game gRPC（內部） | 9082 | 9090 | 127.0.0.1:9082 |
| admin HTTP | 8084 | 8080 | 8084 |
| admin WebSocket | 8085 | 8081 | 8085 |
| payment HTTP | 8086 | 8080 | 8086 |
| payment gRPC（內部） | 9086 | 9090 | 127.0.0.1:9086 |
| platform HTTP | 8087 | 8080 | 8087 |
| platform gRPC（內部） | 9087 | 9090 | 127.0.0.1:9087 |
| game-client（Cocos web build，nginx） | 7456（Cocos 預覽） | 8080 | 5173 |
| platform-web（React，nginx） | 5175（Vite） | 8080 | 5175 |
| admin-web（React） | 5174（Vite） | 8080 | 5174 |
| MySQL / Redis / NATS / SMTP | 13306 / 16379 / 14222 / 11025（`task docker:forward` 轉發，僅 127.0.0.1） | 3306 / 6379 / 4222 / 1025 | **不對外開放** |
| Mailpit Web（開發用收信） | — | 8025 | 127.0.0.1:8025 |

> 基礎設施在 compose 中不開放 port，只能用 `docker exec`（`task docker:mysql`、`task docker:redis`）或 `task docker:forward`（類似 `kubectl port-forward`）存取。轉發的本機 port 刻意錯開預設值，避免與其他本機環境衝突，可在 `.env` 調整。

## 路由前綴規則

- 各服務的**公開 API 自帶前綴**：`/api/auth/v1/*`、`/api/game/v1/*`、`/api/payment/v1/*`、`/api/platform/v1/*`、`/api/admin/v1/*`。Gateway 只依前綴轉送，**不做路徑改寫**。
- **內部 API** 一律是 port 9090 上的 gRPC，沒有 HTTP 版本：Gateway 沒有路由到它，服務也會驗證內部 token（[07](07-protocol.zh-TW.md#內部-grpc-api)）。
- 健康檢查：`/healthz`、`/readyz`、`/livez`；Prometheus 指標在 `/metrics`，gateway 不轉送。

## 目錄結構

```
slot_demo/
├── app/
│   ├── backend/
│   │   ├── go.work.example    # 本機 workspace 範本（見 08-infrastructure）
│   │   ├── buf.yaml, buf.gen.yaml  # 內部 gRPC API：buf 模組與程式碼產生
│   │   ├── proto/             # .proto 檔（slotdemo.<service>.v1）
│   │   ├── pkg/               # 本專案共用規則：錯誤碼、token audience、e2e 測試工具、keygen；pb/ 由 proto/ 產生
│   │   ├── auth/              # cmd/{server,migrate}、configs、internal/{handler,service,dao,model}
│   │   ├── game/              # 同上 + internal/slot（數學引擎）
│   │   ├── payment/           # 儲值訂單、mock 金流商
│   │   ├── platform/          # 錢包與帳變（PAM）
│   │   └── admin/
│   ├── game-client/           # Cocos Creator 3.8 專案
│   ├── platform-web/          # React + Vite：登入、大廳、會員中心
│   ├── admin-web/             # React + Vite
│   ├── compose/               # infra、backend、web：本機 stack 的各部分
│   └── docker-compose.yaml    # 以 include: 組合它們
├── deploy/                    # Kubernetes（Kustomize），namespace slot-demo
├── docs/                      # 本文件
└── resources/taskfiles/       # Task 子任務
```

## 資料儲存

每個服務擁有自己的資料，碰不到別人的。MySQL 是一台 server，每個服務一個資料庫、一個帳號（`auth_db`、`game_db` 等）。Redis 也是共用一個實例，每個服務一個 ACL 使用者，只能存取自己前綴底下的 key（`auth:`、`game:` 等），也不能用列出或清除所有 key 的指令（[08-infrastructure.zh-TW.md](08-infrastructure.zh-TW.md#redis-使用者)）。因此一個服務被入侵，也讀不到、改不了其他服務的 session 與限流資料。

- **共用的是實例，不是資料**：Redis 故障時所有服務一起受影響，一個服務的負載或記憶體用量會拖慢其他服務，也無法各自設定淘汰策略或分開擴充。對單機的 demo 來說，這個取捨值得。
- **唯一的例外**：game、payment、platform 會讀 `auth:tv:*`，也就是 auth 的 token 版本，讓被封鎖的玩家的 Access Token 立即失效（[01-auth-service.zh-TW.md](01-auth-service.zh-TW.md)）。它是唯讀的，讓每次請求都要做的檢查不必呼叫 auth；嚴格來說，應由 auth 以事件發布或透過 API 提供。
- **正式環境**會讓每個服務，或至少 auth、game 等關鍵服務，各用一個 Redis（常是雲端託管的），`auth:tv` 的讀取也改為事件或 API 呼叫。

## 技術選型

| 層 | 技術 |
|---|---|
| 後端 | Go 1.27、Gin、google/wire、GORM（MySQL）、go-redis v9、nats.go、Viper；服務之間用 gRPC（grpc-go、buf、protovalidate） |
| 遊戲客戶端 | Cocos Creator 3.8（TypeScript）、@msgpack/msgpack |
| 管理後台 | React 19、TypeScript、Vite、Ant Design、TanStack Query、Zustand、ECharts |
| 平台前端 | React 19、TypeScript、Vite、Ant Design、React Router、TanStack Query |
| 資料 | MySQL 8.4、Redis 7、NATS 2 |
| 部署 | Docker Compose → Kubernetes（Kustomize、Envoy Gateway）、GitHub Actions |
| 任務 | Task（`taskfile.yaml`） |

## 開發階段

1. 後端骨架 + docker-compose（所有服務的健康檢查可跑）
2. auth 服務
3. game 服務（Slot 引擎 + RTP 模擬 → 錢包 → Spin → 推播 → Mock 金流）
   - **3.5** payment 服務：從 game 拆出（訂單、Mock 金流商、回呼、過期處理）；付款成功後透過 game 的內部入帳 API 加點，失敗會重試直到成功
4. Cocos 遊戲客戶端
   - **4.1** 專案、網路（REST、WebSocket 協定）、登入相關畫面、大廳、nginx 映像
   - **4.2** Slot 畫面
   - **4.3** 會員中心與儲值

   4.5. 拆出 platform（見 [10-platform.zh-TW.md](10-platform.zh-TW.md)）：錢包移出 game，game 只保留遊戲邏輯
   - **4.5.1** platform 服務：錢包、帳變、局結算、儲值與調整入帳、NATS 事件
   - **4.5.2** 分開的扣款與派彩呼叫、下注撤銷；game 透過 platform 結算、payment 透過 platform 入帳、移除 game 的錢包
   - **4.5.3** 大廳、遊戲目錄與公告移到 platform

   4.6. React 平台前端與遊戲啟動（見 [11-platform-web.zh-TW.md](11-platform-web.zh-TW.md)）：平台網站負責登入、大廳、會員中心與儲值；Cocos 客戶端只剩遊戲
   - **4.6.1** platform-web：登入、大廳、會員中心、儲值 ✅
   - **4.6.2** 遊戲啟動：platform 發出一次性啟動 token，game 發出自己的 session ✅
   - **4.6.3** game-client 只保留遊戲，由平台網站以 iframe 開啟 ✅
   - **4.6.4** 遊戲商串接：任何遊戲，第三方或我們自己的，都透過同一套流程上架（見 [13-provider-integration.zh-TW.md](13-provider-integration.zh-TW.md)）
     - **4.6.4a** 遊戲商與簽名的遊戲商 API、範圍檢查、game 成為遊戲商 `slotdemo`、session 綁定遊戲 ✅
     - **4.6.4b** 對遊戲商的餘額回呼，取代 game 的 NATS 訂閱 ✅
     - **4.6.4c** 上架指令、串接檢查工具 ✅
5. admin 服務 + React 管理後台，含帳務報表（見 [12-accounting.zh-TW.md](12-accounting.zh-TW.md)）
   - **5.1** admin 基礎：管理員帳號、TOTP、角色、稽核紀錄、管理後台框架 ✅
   - **5.2** 營運
     - **5.2a** 會員與金流：會員、封鎖/解封、錢包與調整、帳變、下注與儲值訂單查詢 ✅
     - **5.2b** 遊戲目錄與公告、線上玩家與踢線 ✅
     - **5.2c** 即時儀表板：platform 的 round.closed 事件計入 Redis，透過 admin 的 WebSocket 推送 ✅
   - **5.3** platform 遊戲報表：每日下注、派彩、GGR、贈點與 NGR，內部報表 API，贈點與更正分開 ✅
   - **5.4** payment 金流報表與對帳：對 mock 金流商的對帳單、對 platform 的入帳 ✅
   - **5.5** admin 財務頁面：營收、玩家排行、金流、對帳，以及 finance 角色 ✅
6. Kubernetes + GitHub Actions
   - **6.1** CI：lint、弱點、testcontainers 單元測試、前端、端對端測試 ✅
   - **6.2** 發布：在 Docker Hub 推送帶 tag 的映像 ✅
   - **6.3** Kubernetes bootstrap、資料儲存與 migration ✅
   - **6.4** Kubernetes 服務、網站與 Envoy Gateway ✅
7. 內部服務 API 改用 gRPC（見 [07-protocol.zh-TW.md](07-protocol.zh-TW.md#內部-grpc-api)）；需要 go-framework v0.3.0（`grpcserver`、`grpcx`）
   - **7.1** 工具鏈：buf 模組 `proto/`、產生的 `pkg/pb`、`task backend:proto`、CI 檢查（格式、lint、產生的程式碼、不相容修改） ✅
   - **7.2** auth：會員查詢與狀態，由 admin 呼叫 ✅
   - **7.3** game：注單、統計、線上玩家與踢人、設定，由 admin 呼叫 ✅
   - **7.4** payment：訂單、金流報表與對帳，由 admin 呼叫 ✅
   - **7.5a** platform：錢包、帳本、遊戲目錄、遊戲商、公告、報表、測試玩家改走 gRPC，由 admin 與 payment 呼叫 ✅
   - **7.5b** 遊戲商 CLI 移進 platform（`platformctl`，走 gRPC），上架改為 `platformctl apply`；端對端測試改走 gRPC，並移除 platform 的內部 HTTP 路由 ✅
   - **7.6** 收尾：移除 admin 殘留的內部 API HTTP client（現在只讀 platform 公開的遊戲圖示），更新文件 ✅
8. 玩家的 TOTP 備用救援碼：遺失驗證器的玩家不必找客服，也能登入並停用 TOTP
   - **8.1** auth：啟用 TOTP 時一併發出 10 組只能用一次的救援碼，只顯示一次，以雜湊儲存；`/login/mfa` 與 `/me/totp/disable` 可以用救援碼代替 TOTP 驗證碼（嘗試次數限制相同）；玩家可以重新產生一組（需輸入 TOTP 驗證碼），舊的隨即作廢；個人資料顯示剩餘數量；使用救援碼會寫入 `login_logs` 並寄信通知玩家 ✅
   - **8.2** platform-web：啟用 TOTP 後顯示救援碼（複製、下載），登入的 TOTP 步驟可改用救援碼，安全性頁面可重新產生並顯示剩餘數量；UI 測試 ✅
9. 管理後台強化，依一般後台系統的做法
   - **9.1** 敏感操作再驗證（step-up）：調整錢包、封鎖或解封會員、建立 admin、變更 admin 的角色或狀態、重設 TOTP 等操作，即使已登入也要輸入新的 TOTP 驗證碼，有效 5 分鐘；API 要求時，後台網頁會詢問驗證碼 ✅
   - **9.2** 雙人核准：超過門檻的調帳會變成申請，由另一位有權限的 admin 核准或駁回（申請人不能自己核准）；只有核准後才會動到錢；申請會過期；兩個步驟都寫入稽核紀錄 ✅
   - **9.3** 網路限制：後台網站只允許指定來源連線（Kubernetes 上在 Gateway 路由設定白名單，可依 overlay 調整），即使密碼與驗證碼外洩，也無法從其他地方登入 ✅
   - **9.4** admin 重設玩家 TOTP：救援碼用完的玩家，由有權限的 admin 核對身分後關閉其 TOTP（需 step-up、填寫原因、寫入稽核紀錄，並寄信通知玩家）✅
   - **9.5** 以信箱重設玩家 TOTP：沒有救援碼的玩家可在登入頁申請關閉 TOTP；等待 72 小時後才生效，期間會寄信通知玩家，任何已登入的 session 都能取消 ✅

   進行順序：9.1、9.4、9.5、9.2、9.3。
10. 以 Grafana 做可觀測性：服務或內部 API 出問題時能及時知道，先做 Kubernetes（之後 compose 也可以跑同一套）
   - **10.1** metrics：go-framework 的 `grpcserver`、`grpcx` 與 HTTP server 依 method 統計呼叫數、錯誤與延遲（Prometheus 格式，每個服務提供 `/metrics`）；叢集安裝 kube-prometheus-stack（Prometheus、Grafana、Alertmanager）；Grafana 上建立各服務與內部 RPC 的 dashboard ✅
   - **10.2** 告警：Alertmanager 依錯誤率與延遲設定規則，先從金流路徑（扣款、派彩、儲值入帳、人工調整）以及上架、migration Job 開始，寄到 Mailpit ✅
   - **10.3** 集中 log：Alloy 把所有 pod 的 log 收進 Loki，在 Grafana 上與 metrics 一起查詢；日誌 dashboard ✅
   - **10.4** tracing：OpenTelemetry 讓 trace id 跨 HTTP、gRPC 與 NATS 傳遞；Tempo 儲存 trace，從 Grafana 開啟 ✅
11. 給玩家的遊戲規則：依遊戲供應商常見的做法，讓玩家在開始玩之前與遊玩中都能了解玩法
   - **11.1** 遊戲端的遊戲規則：賠率表改成分頁的規則畫面（依目前押注的賠率表；怎麼算中獎；消除連鎖與倍數球；免費遊戲如何觸發與再觸發；各按鈕說明；RTP、最高獎金、「故障時所有派彩與遊戲無效」、遊戲版本），數字來自 `GET /games/:code`，與伺服器的數學模型一致 ✅
   - **11.2** 遊戲端的介紹與提示：第一次開啟遊戲時顯示兩三張特色介紹卡，可勾選「不再顯示」（記在 local storage）；功能第一次出現時（觸發免費遊戲、出現倍數球）顯示簡短提示 ✅
   - **11.3** 平台網站的遊戲資訊：從大廳開啟資訊對話框，顯示簡介、RTP、波動度與最高獎金 ✅
   - **11.4** 試玩模式：不必登入即可從大廳用虛擬幣試玩；試玩的 session 與錢包完全不碰真實餘額、帳本與報表 ✅
12. 安全強化：叢集裡每一部分只連得到、也只被它需要的對象連到；某一部分被入侵時，能做的事也很有限
   - **12.1** network policy 與 NATS 使用者：`k8s:apply` 先確認叢集確實執行 NetworkPolicy（Docker Desktop 上需要 WSL 2 kernel 6.6 以上，kindnet 的 controller 卡住時會重啟它）；`slot-demo` 裡每個工作負載預設拒絕所有進出的連線，只允許它提供與呼叫的連線，egress 也包含在內；NATS 只讓 game、platform、admin（密碼）與 NACK（NKEY）連線，每個使用者只能使用自己的 subject（[08-infrastructure.zh-TW.md](08-infrastructure.zh-TW.md#network-policy)） ✅
   - **12.2** 每個 NATS 使用者自己的回覆 inbox：go-framework 的 NATS client 可以設定 inbox 前綴，讓每個使用者只訂閱得到自己的回覆（`_INBOX_<user>.>`），看不到其他人的（go-framework v0.7.0） ✅
   - **12.3** Redis：每個服務一個 ACL 使用者，只能存取自己的 key 前綴（`game:`、`admin:` 等；game、payment、platform 另可唯讀 `auth:tv:`），compose 與 Kubernetes 都套用，讓一個服務無法讀取或修改其他服務的 session 與限流資料 ✅
   - **12.4** Pod Security Admission：`slot-demo` namespace 強制套用 `restricted` 設定（非 root、不得提升權限、移除 capability、使用 seccomp profile），由叢集拒絕不符合的 pod，而不只是靠各 manifest 自己的設定；網站改用 nginx 的非特權映像，資料儲存與 NATS 都以自己的使用者執行 ✅
   - **12.5** Gateway 與網站：每個網站依 client 位址限流（Envoy Gateway 的 `BackendTrafficPolicy`，由每個 Envoy 副本各自計數：擋在服務的精確限流之前的上限，不需要共用計數），每個回應加上 HSTS；每個網站的 nginx 設定 Content Security Policy（compose 也有），以 frame 規則讓遊戲 iframe 仍能運作，政策擋下任何東西時瀏覽器測試就會失敗（[08-infrastructure.zh-TW.md](08-infrastructure.zh-TW.md#gateway-的限流與標頭)） ✅
   - **12.6** 機密：Secret 改由機密管理服務 Infisical 經 External Secrets Operator 提供，不再從開發者電腦產生檔案後 apply；overlay 裡的開發用密碼已移除，改為隨機密碼（`task k8s:secrets:upload`，叢集運作中更換 MySQL 與 Redis 的密碼則用 `k8s:secrets:renew`）（[08-infrastructure.zh-TW.md](08-infrastructure.zh-TW.md#機密)） ✅
   - **12.7** pod 之間的雙向 TLS：Istio 的 ambient mesh（不用 sidecar，維持 Pod Security restricted）加密 `slot-demo` 裡的每條連線，並拒絕不經 mesh 的連線；每個 workload 有自己的 ServiceAccount，AuthorizationPolicy 依這個身分與 port 放行每個呼叫端（[08-infrastructure.zh-TW.md](08-infrastructure.zh-TW.md#pod-之間的雙向-tls)） ✅
