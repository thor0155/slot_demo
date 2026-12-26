# 09 安全設計

[English](09-security.md) | 繁體中文

整理各系統的安全措施，細節見各服務文件。

## 身分驗證

| 項目 | 做法 |
|---|---|
| 密碼雜湊 | Argon2id，採 OWASP 基準參數（m=19 MiB, t=2, p=1），每筆獨立 salt；帳號不存在時也耗費相同時間 |
| 密碼規則 | 至少 8 字元，需包含字母與數字 |
| Email 驗證 | 6 位數驗證碼，10 分鐘有效，只存雜湊，最多嘗試 5 次；啟用時還須比對帳號目前的密碼，避免他人重新註冊植入自己的密碼 |
| 兩步驟驗證 | TOTP（RFC 6238）：玩家可選、管理員強制；secret 以 AES-256-GCM 加密儲存；防重放；每位使用者連續錯 5 次，15 分鐘內拒絕 TOTP 驗證 |
| 登入保護 | 連續失敗 5 次鎖 15 分鐘（鎖定中的帳號回應與 Email 不存在時相同）；IP 速率限制，修改密碼與 TOTP 端點另有每位玩家的限制（用戶端 IP 取自 TCP 連線，除非 proxy 列在 `trustedProxies`，因此無法偽造 `X-Forwarded-For`）；登入紀錄 |
| 帳號列舉防護 | 忘記密碼、重寄驗證碼對不存在的 Email 也回傳相同結果；鎖定中的帳號登入時與不存在的 Email 回應相同。註冊例外：已有帳號的 Email 會直接被拒（`EmailTaken`），讓忘記自己註冊過的玩家立刻知道並改為登入。這等於讓任何人都能查出某個 Email 是否已註冊，是多數網站接受的取捨；註冊的頻率限制讓這種探測無法快速進行 |

## Token

| 項目 | 做法 |
|---|---|
| 簽章 | Ed25519（EdDSA）；玩家與管理員使用不同金鑰與 `aud` |
| Access Token | 15 分鐘 |
| Refresh Token | 7 天，每次使用即輪替；重用偵測會撤銷整個家族；資料庫只存雜湊 |
| 立即失效 | `token_version` 存 Redis，封鎖、修改或重設密碼時遞增；版本只增不減，與封鎖同時進行的登入無法讓舊 Token 復活 |

## 服務間

| 項目 | 做法 |
|---|---|
| 內部 API | port 9090 上的 gRPC，Gateway 不會路由到它；需要內部 token（`authorization: Bearer`，以常數時間比對） |
| 遊戲商 API | 每家遊戲商以自己的密鑰為每個請求簽名（HMAC-SHA256，涵蓋遊戲商、時間、方法、路徑與 body；5 分鐘時間窗）。密鑰以 AES-256-GCM 加密保存。遊戲商只能存取自己的遊戲與開啟過這些遊戲的玩家（[13-provider-integration.zh-TW.md](13-provider-integration.zh-TW.md)） |
| K8s | network policy 預設拒絕 `slot-demo` 裡所有進出的連線，每個工作負載只允許它提供與呼叫的連線（[08-infrastructure.zh-TW.md](08-infrastructure.zh-TW.md#network-policy)）：gRPC port 只接受它的呼叫端（platform：admin、payment 與上架 Job；auth、game、payment：admin），HTTP port 只接受 Envoy、Prometheus 與呼叫它的服務，MySQL 接受各服務與其 migration，Redis 接受各服務，NATS 接受 game、platform、admin 與 NACK，Mailpit 的 SMTP 接受 auth 與 Alertmanager，任何 pod 都連不到網際網路。`k8s:apply` 會先確認叢集確實執行這些 policy。namespace 強制套用 Pod Security `restricted`，叢集會拒絕任何可能以 root 執行、提升權限或保留 capability 的 pod（[08-infrastructure.zh-TW.md](08-infrastructure.zh-TW.md#pod-security)）；每個 workload，包括網站的 nginx 與資料儲存，都以自己的使用者執行。機密放 Secret |
| 事件 | Kubernetes 上的 NATS 只讓自己的使用者連線：game、platform、admin 用密碼，NACK 用 NKEY（伺服器只保存公鑰），每個使用者只能使用自己的 subject（[08-infrastructure.zh-TW.md](08-infrastructure.zh-TW.md#nats-的使用者與權限)），所以被入侵的服務無法偽造其他服務的事件，也無法修改 stream（`resources/helm/nats.yaml`）。回覆送到每個使用者自己的前綴（`_INBOX_game.>` 等），只有該使用者能訂閱，所以被入侵的服務也讀不到送給其他使用者的回覆（admin 拉取的 `platform.round.closed` 事件、NACK 的 API 回應）。compose 的 NATS 不對外公開 port，維持不設認證 |
| 快取與 session | 每個服務以自己的使用者登入 Redis，只能存取自己前綴底下的 key（`game:*` 等；game、payment、platform 另可讀取 auth 的 token 版本 `auth:tv:*`），不能用危險與管理類指令，也不能用 SCAN；compose 與 Kubernetes 都一樣（[08-infrastructure.zh-TW.md](08-infrastructure.zh-TW.md#redis-使用者)）。一個服務被入侵，也讀不到、改不了其他服務的 session、驗證碼與限流資料，也列不出它們的 key。未登入的連線只能 PING |

## 遊戲與錢包

| 風險 | 對策 |
|---|---|
| 竄改結果 | 結果只在伺服器端以 `crypto/rand` 產生，客戶端只負責呈現 |
| 重複扣款/派彩 | `req_id`（依玩家區隔）、`idempotency_key` 唯一索引，重送時回傳原結果 |
| 並發競爭 | game 鎖玩家狀態列、platform 鎖錢包列（`SELECT … FOR UPDATE`，再鎖局）；每位玩家同時只能有一個 spin（Redis 鎖，只有持有者能釋放） |
| 浮點誤差 | 金額一律使用 int64（分） |
| 帳務稽核 | 帳變流水只新增不修改，可重建餘額；每局完整紀錄，每個 platform 呼叫都以交易 ID 冪等，補償 worker 會完成做到一半的局 |
| 腳本濫用 | 每位玩家同時只能有一個 spin、只允許一條連線（尚未限制 spin 最小間隔） |
| 未驗證的連線 | WebSocket 第一則訊息必須是合法的 `Hello`，否則關閉連線（握手拒絕） |
| 封鎖後仍在線的連線 | 每次 spin 前比對連線的 token version 與 auth 的版本；被封鎖或改過密碼的玩家會被斷線 |
| 偽造儲值 | 入帳只認伺服器端回呼；HMAC 驗簽、金額核對、狀態機冪等；mock 付款頁連結帶有訂單編號的 HMAC，無法靠猜編號替別人付款或讓訂單失敗；payment 服務只透過 game 的內部入帳 API 加點，並以 `payment:{order_id}` 冪等，重試不會重複入帳 |

## 管理後台

| 項目 | 做法 |
|---|---|
| 權限 | RBAC，後端逐一檢查；前端隱藏按鈕只為使用體驗 |
| 稽核 | 所有寫入操作記錄操作者、前後值、原因、IP |
| 大額調整 | 超過核准門檻時，須由另一位也能做這筆調整的管理員核准，申請人不能自己核准（[雙人核准](04-admin-service.zh-TW.md#雙人核准)） |
| 敏感操作 | 即使已登入，也要再輸入一次新的 TOTP 驗證碼（step-up）（[Step-up](04-admin-service.zh-TW.md#step-up再次驗證)） |
| 網路 | Kubernetes 上後台網站只接受允許的網段：其他來源在 Gateway 就回 `403`，到不了 admin-web（[網段白名單](04-admin-service.zh-TW.md#網段白名單)） |
| Token 儲存 | Access Token 存記憶體，Refresh Token 使用 HttpOnly + Secure + SameSite=Strict Cookie |

## 一般 Web 安全

- 所有輸入以結構驗證（gin binding + validator）；資料庫查詢一律參數化（GORM）。
- CORS 只允許設定的來源。
- 回應標頭：每個網站的 nginx 設定 Content Security Policy（頁面可以載入、連線、嵌入什麼，以及誰可以嵌入它）、`X-Content-Type-Options`、`Referrer-Policy`，不會被嵌入的網站另加 `X-Frame-Options`；Kubernetes 上 Gateway 為每個回應加上 HSTS（[08-infrastructure.zh-TW.md](08-infrastructure.zh-TW.md#gateway-的限流與標頭)）。
- 限流：Kubernetes 上 Gateway 在請求到達服務之前，限制每個網站對同一個 client 位址每分鐘 600 個請求，擋在服務針對各端點的限流之前。
- 錯誤回應不洩漏內部細節（stack trace 只寫日誌）。
- 機密不進版控：`.env`、`.secrets/` 列入 `.gitignore`，只提供 `.env.example`。
