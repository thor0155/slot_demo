# 07 API 慣例與即時協定

[English](07-protocol.md) | 繁體中文

## REST API 慣例

### 回應格式

成功：

```json
{ "data": { ... } }
```

列表：

```json
{ "data": [ ... ], "page": { "page": 1, "size": 20, "total": 135 } }
```

失敗（HTTP 狀態碼 4xx/5xx）：

```json
{ "error": { "code": "InvalidOTP", "message": "invalid otp", "request_id": "..." } }
```

- `code` 為穩定的錯誤碼（通用錯誤碼定義在 go-framework 的 `errorx`，平台業務錯誤碼在 `pkg/apierr`），客戶端依 `code` 判斷，不依 `message`。
- `message` 是英文，給開發者與日誌看。使用者看到的是客戶端依 `code` 顯示的文字，語言由使用者選擇（platform-web、admin-web 與遊戲客戶端都能切換英文與繁體中文，見[文字與翻譯](#文字與翻譯)），所以 API 的回應不會因讀者語言而不同（只有 auth 的信件會，見下文）。客戶端不認得的錯誤碼，會顯示一段帶有該錯誤碼的通用文字。
- 每個回應都有 `X-Request-Id` 標頭，方便對照伺服器日誌。

### 文字與翻譯

使用者看到的文字有英文與繁體中文：包括客戶端自己的文字，以及 auth 寄出的信件：

| 位置 | 文字 | 函式庫 |
|---|---|---|
| platform-web、admin-web | `src/locales/en.json`、`src/locales/zh-TW.json` | i18next 與 react-i18next。第一次的語言由瀏覽器語言偵測決定；選擇存在 `localStorage` |
| 遊戲客戶端 | `locales/en.json`、`locales/zh-TW.json`，由 `npm run messages` 編譯成 `assets/scripts/core/messages.ts`（Cocos 建置無法在腳本中 import JSON） | 自己的 `t()` |
| auth 的信件 | `internal/service/mails/locales/en.json`、`zh-TW.json`，使用玩家帳號的語言（`users.lang`，見 [01-auth-service.zh-TW.md](01-auth-service.zh-TW.md#email)） | go-i18n |

- 每段文字一個扁平的 key（`nav.members`），以英文為來源。佔位符寫成 `{{name}}`。Web 前端中隨數量變化的文字，依 i18next 的慣例，每種複數形式各有一個 key：英文有 `security.codesLeft_one` 與 `_other`，中文只有 `_other`。頁面以基底 key 加上 `count` 取用：`t('security.codesLeft', { count })`。遊戲客戶端沒有複數文字。
- 錯誤的文字放在 `err.<code>`；客戶端沒有文字的錯誤碼會顯示 `err.unknown`，並帶出該錯誤碼。
- 單元測試會檢查兩種語言的文字與佔位符相同、複數文字剛好具備該語言複數規則（`Intl.PluralRules`）所需的形式，以及遊戲客戶端的 `messages.ts` 與 locale 檔一致。

**每個客戶端必須翻譯的錯誤碼。** `pkg/apierr/catalog.go` 列出服務會回應的每個錯誤碼（包含 errorx 的通用錯誤碼）與會顯示它的客戶端。`go generate ./apierr` 會把它寫成 `pkg/apierr/codes.json`。每個客戶端的單元測試都會讀這個檔案，只要有該客戶端該顯示的錯誤碼在任一語言沒有文字，測試就會失敗；這個檔案變動時，CI 會執行對應客戶端的測試。若有 `Code*` 常數沒列在目錄中，或 `codes.json` 不是最新的，Go 測試會失敗。所以新增一個錯誤碼需要：

1. 在 `apierr.go` 加入常數與它的 HTTP 狀態；
2. 在 `catalog.go` 填上會顯示它的客戶端，再執行 `go generate ./apierr`；
3. 在那些客戶端的兩個 locale 檔加上文字（並在下方的表格加一列）。

### 慣例

| 項目 | 規則 |
|---|---|
| 認證 | `Authorization: Bearer <access token>` |
| 金額 | 整數，單位為「分」（1 點 = 100） |
| 時間 | RFC 3339（UTC） |
| ID | 字串（避免 JavaScript 數字精度問題） |
| 分頁 | `?page=1&size=20`，size 上限 100 |
| 冪等 | 會改變金額的請求帶 `Idempotency-Key` 標頭或欄位 |

### 常用錯誤碼

| code | HTTP | 說明 |
|---|---|---|
| `InvalidRequest` | 400 | 參數錯誤 |
| `Unauthorized` | 401 | 未登入或 Token 無效 |
| `TokenExpired` | 401 | Access Token 過期（客戶端應 refresh） |
| `InvalidToken` | 401 | Token 格式錯誤、已撤銷，或種類不對 |
| `InvalidCredentials` | 401 | Email 或密碼錯誤，或帳號鎖定中（見 `AccountLocked`） |
| `MfaRequired` | 401 | 需要第二步驟驗證 |
| `StepUpRequired` | 403 | 敏感的後台操作需要新的 TOTP 驗證碼（[step-up](04-admin-service.zh-TW.md#step-up再次驗證)） |
| `InvalidOTP` | 400 | 驗證碼錯誤 |
| `InvalidPassword` | 400 | 目前的密碼錯誤（變更密碼或需要輸入密碼的步驟） |
| `WeakPassword` | 400 | 新密碼不是 8–128 個字元，或沒有同時包含英文字母與數字 |
| `EmailNotVerified` | 403 | Email 尚未驗證 |
| `Forbidden` | 403 | 權限不足 |
| `NotFound` | 404 | 資源不存在 |
| `Conflict` | 409 | 目前狀態不允許，或相同請求正在處理中 |
| `AccountLocked` | 423 | 保留。登入**不會**回傳此錯誤：鎖定中的帳號與 Email 不存在時一樣回 `InvalidCredentials`（401），避免透過鎖定判斷 Email 是否已註冊 |
| `AccountBanned` | 403 | 帳號已封鎖 |
| `InsufficientBalance` | 409 | 餘額不足 |
| `RoundClosed` | 409 | 內部（platform）：對已結束的局扣款、派彩或撤銷 |
| `TransactionRolledBack` | 409 | 內部（platform）：該筆扣款已被撤銷 |
| `SpinCancelled` | 409 | 重送的 spin 已被取消並退回下注（錢包未及時回應） |
| `WalletUnavailable` | 503 | game 連不上 platform 的錢包；該 spin 會在背景取消（或完成），請再試一次 |
| `TooManyRequests` | 429 | 觸發速率限制，或 TOTP 錯誤次數過多（最多等待 15 分鐘） |
| `Maintenance` | 503 | 維護中 |
| `DepositLimitExceeded` | 409 | 儲值超過玩家的儲值上限（[03](03-payment.zh-TW.md)） |
| `ProviderUnavailable` | 503 | 金流服務沒有回應，請再試一次 |
| `Failure` | 500 | 其他所有錯誤：伺服器端的問題，會連同 request id 寫入日誌 |

### 後台拒絕的原因

後台 API 拒絕某些操作時，原因是管理員能自己處理的。這類原因各有專用的 code，HTTP status 與它細分的通用 code（`Conflict` 或 `Forbidden`）相同，讓 admin-web 能以管理員選的語言顯示原因。沒有列在這裡的後台拒絕，仍使用通用 code。

| code | HTTP | 意義 |
|---|---|---|
| `EmailTaken` | 409 | 這個 Email 已有玩家帳號（註冊時），或已有其他管理員使用 |
| `LastSuperAdmin` | 409 | 最後一位啟用中的超級管理員不能降級或停用 |
| `SelfChange` | 403 | 管理員變更自己的角色或狀態，或重設自己的 TOTP |
| `GameExists` | 409 | 新增的遊戲與既有遊戲代碼相同 |
| `MemberNotVerified` | 409 | 為尚未驗證 Email 的會員做調整 |
| `BonusOnly` | 403 | 只能發放贈點的角色做更正 |
| `AdjustLimitExceeded` | 403 | 調整金額超過管理員的上限（`ADMIN_ADJUST_LIMIT`） |
| `OwnRequest` | 403 | 管理員核准自己提出的調整申請 |
| `ApprovalInProgress` | 409 | 另一位管理員正在核准這筆申請；請一分鐘後再試 |
| `RequestClosed` | 409 | 申請已經核准、駁回或過期 |

## 內部 gRPC API

服務之間的內部 API 只走 gRPC。階段 7 把它們從 HTTP（`/internal/v1/*`、`X-Internal-Token`）一次一個服務地改過來（見 [roadmap](00-overview.zh-TW.md#開發階段)）；現在沒有任何服務提供內部 HTTP 路由。

**哪些改、哪些不改。** gRPC 用在我們自己的服務之間：admin 呼叫 auth、game、payment、platform，以及 payment 呼叫 platform。以下維持原樣：

- 網站與遊戲客戶端的對外 API 與 WebSocket（REST/JSON、WebSocket）；
- game ⇄ platform：遊戲商 API 與餘額回呼（[13-provider-integration.zh-TW.md](13-provider-integration.zh-TW.md)）。它模擬外部遊戲商以 HTTPS 加簽章的方式串接，外部遊戲商無法使用我們內部的 gRPC；
- 事件（NATS JetStream，經由 outbox）。

**目錄與工具。**

- `app/backend/proto/` 是一個 [buf](https://buf.build) 模組。每個服務的 API 放在 package `slotdemo.<service>.v1`（目錄 `proto/slotdemo/<service>/v1/`）；多個服務共用的訊息放在 `slotdemo.common.v1`（例如 `PageRequest`、`PageInfo`）。
- `task backend:proto` 會格式化並 lint 這些檔案，再把 Go 程式碼產生到 `app/backend/pkg/pb/`（Go package `<service>v1`）。產生的程式碼會 commit，建置時不需要 buf；`pkg/pb` 只放產生的程式碼，每次產生前會先清空。
- buf 與 plugin（`protoc-gen-go`、`protoc-gen-go-grpc`）以 `go run` 加固定版本執行，和 wire、golangci-lint 的做法一樣。
- CI 的 `proto` job 檢查格式、lint 規則（buf 的 `STANDARD`）、`pkg/pb` 是否與 `proto/` 產生的一致，以及相對於 base 分支的不相容修改（buf 的 `FILE` 規則）。最後一項可在本機用 `task backend:proto:breaking` 對 `main` 檢查。
- 欄位規則（範圍、長度、必填）用 [protovalidate](https://github.com/bufbuild/protovalidate) 寫在 `.proto` 檔裡。server 在 handler 執行前檢查，不符合時回 `InvalidArgument`。
- [protobuf-go-guide.zh-TW.md](protobuf-go-guide.zh-TW.md) 說明 Protobuf 工具（protoc、Go 外掛、buf）與本專案的 buf 設定。

**慣例。**

- **只用 unary 呼叫。** 每個內部呼叫都是一問一答的命令或查詢，和原本的 HTTP API 一樣。即時資料的推送仍交給 NATS 事件。列表用分頁（傳入 `PageRequest`、回傳 `PageInfo`），不用串流。一次呼叫做不完的長時間工作，改為回傳 id 再查詢狀態，而不是一直開著串流。串流保留給大量資料傳輸，例如匯出大量注單。
- **錯誤。** handler 回傳錯誤的方式和 HTTP handler 相同。go-framework 的 `grpcx` 把 errorx 錯誤碼放進 status（gRPC code 加上 `ErrorInfo` detail），呼叫方讀到的錯誤碼和現在一樣（`errorx.GetCode`）。通用錯誤碼對應的 gRPC code：`InvalidRequest` → `InvalidArgument`、`NotFound` → `NotFound`、`Conflict` → `FailedPrecondition`、`Forbidden` → `PermissionDenied`、`Unauthorized` → `Unauthenticated`、`TooManyRequests` → `ResourceExhausted`。服務自訂的錯誤碼用 `grpcx.RegisterCode` 註冊。沒有註冊錯誤碼的錯誤會記錄到 log，呼叫方收到 `Internal` 與 "internal error"。
- **拒絕或結果未知。** 在 client 端，錯誤分為拒絕（`*grpcx.Refused`：server 沒有執行這次呼叫）與結果未知（無法連線、逾時、內部錯誤）。結果未知時，只有冪等的呼叫（查詢、帶冪等鍵的呼叫）才重試，其他的回報錯誤或做補償，和 HTTP client 相同。
- **驗證。** 共用的內部 token 放在 metadata 的 `authorization: Bearer <token>`，以固定時間比對。proto 契約規定呼叫的格式，不規定誰能呼叫；這由 token 負責。health 服務不需要 token。
- **期限。** 每次呼叫都有期限：呼叫方 context 的期限，或 client 連線的預設逾時。

**Port 與網路。**

- 提供 gRPC 的服務在容器裡監聽 **9090**。本機（`go run`）的 port 對應它的 HTTP port：auth 9081、game 9082、payment 9086、platform 9087。admin 只呼叫別人，不提供 gRPC。
- gRPC port 只供內部使用。Envoy Gateway 沒有路由到它，所以在 Kubernetes 上從網路層就無法從外部呼叫內部 API。compose 只把它發布在 127.0.0.1（auth：127.0.0.1:9081、game：127.0.0.1:9082、payment：127.0.0.1:9086、platform：127.0.0.1:9087），供端對端測試與 grpcurl 使用（那裡開啟 reflection），不會開放到網路上。
- 每個 port 和該服務自己的 gRPC server 一起加入（7.2 到 7.5），不會在還沒有服務監聽時就先宣告。
- **負載平衡。** Kubernetes 的 ClusterIP Service 分流的是連線，不是呼叫，而 gRPC 的連線會一直保持。所以 server 在連線 30 分鐘後關閉它（go-framework `grpcserver` 的 `maxConnectionAge`），client 重新連線時可能連到另一個 pod。目前每個服務只有一個 replica，沒有影響。replica 變多時，改用 headless Service 加上 `dns:///` target，client 就能把呼叫分散到每個 pod（round robin）；service mesh 則能替所有服務做到這點。

## WebSocket 即時協定

沿用 `k8s_training` 的 realtime 框架與二進位 frame 格式（header + opcode + msgpack payload），傳輸層設定為 WebSocket。

### 連線流程

```mermaid
sequenceDiagram
    participant C as Client
    participant G as game
    C->>G: WS connect /ws
    C->>G: Hello {token, client_version}
    G->>G: 驗證 Token（簽章、aud、tv）
    alt Hello 不合法
        G-->>C: Error 後關閉（"handshake rejected"）
    else 合法
        G->>G: 同一玩家已有連線 → 踢掉舊連線
        G-->>C: Welcome {user, balance, state}
        Note right of G: state：Free Spin 剩餘次數等
        loop 每 15 秒
            C->>G: Ping
            G-->>C: Pong
        end
        C->>G: SpinRequest {req_id, game, bet}
        G-->>C: SpinResult {...}
        G--)C: BalanceUpdate {balance, reason}（儲值、管理員調整、退回下注、延後入帳的派彩時主動推送）
        G--)C: Kicked {reason}（重複登入、被封鎖、維護、管理員）
    end
```

### 遊戲訊息（game `/ws`）

每一則 WebSocket 二進位訊息就是一個 frame：9 bytes 的 header（magic `0x5754`、版本 1、type、flags、payload 長度 u32 big-endian），後面接 msgpack payload。type 編號固定不變，客戶端必須與 `internal/protocol/protocol.go` 一致。

| Type | 方向 | 名稱 | Payload |
|---|---|---|---|
| 1 | C→S | `Hello` | token、client_version |
| 2 | S→C | `Welcome` | user_id（試玩時為空）、demo（只在為 true 時出現：[試玩](02-game-service.zh-TW.md#試玩)，虛擬幣）、balance、games_state[]（game_code、free_spins_left、free_spin_bet、free_spin_total_win、free_spin_multiplier）、server_time（unix 毫秒） |
| 3 | C→S | `Ping` | （空） |
| 4 | S→C | `Pong` | （空） |
| 10 | C→S | `SpinRequest` | req_id（8–40 個 `[A-Za-z0-9_-]` 字元，重送時沿用）、game_code、bet（分；Free Spin 期間忽略） |
| 11 | S→C | `SpinResult` | req_id、round_id、bet、is_free_spin、grid（30 格，格子編碼見 02-game-service.md）、cascades[]（每一步：wins[]（symbol、count、amount、positions）、removed[]、drops[]（各輪掉入的新格子，由上而下）、grid_after）、multipliers[]（pos、value：最終盤面上的能量球）、multiplier_total（實際套用的倍數；0 表示沒有）、base_win、scatter_win、total_win、scatters、max_win、free_spin（triggered、added、left、total_win、accumulated_multiplier；免費局或觸發 Free Spin 時才有）、balance、balance_pending（只在為 true 時出現：Free Spin 的派彩尚未入帳，此時 balance 為 0，之後以 `BalanceUpdate{payout}` 推送） |
| 12 | C→S | `DemoRefill` | （空）：虛擬幣用完的試玩 session 補回虛擬餘額；回 `BalanceUpdate{demo_refill}`，或 `Error`（還有餘額為 `Conflict`，非試玩為 `Forbidden`） |
| 20 | S→C | `BalanceUpdate` | balance、reason（deposit / bonus / admin_adjust / bet_rollback / payout：延後入帳的派彩 / demo_refill：試玩補充）、ref_id |
| 30 | S→C | `Kicked` | reason（duplicate_login / banned / maintenance / admin） |
| 99 | S→C | `Error` | code、message、req_id |

- **握手**：第一則訊息必須是帶有效遊戲 session token（由平台啟動取得，見 [11-platform-web.zh-TW.md](11-platform-web.zh-TW.md#遊戲啟動)）的 `Hello`；auth 的玩家 Token 會被拒絕。否則伺服器會送出 `Error`（`InvalidRequest`、`InvalidToken`、`TokenExpired` 等），並以關閉通知「handshake rejected」關閉連線。握手逾時為 10 秒。
- **Spin 錯誤**（`InvalidRequest`、`InsufficientBalance`、`Maintenance`、`WalletUnavailable`、`SpinCancelled`、spin 進行中的 `Conflict`）以帶 `req_id` 的 `Error` 回覆，連線不會中斷。
- **Token 已撤銷**：玩家在握手後被封鎖或改了密碼，下一次 spin 會收到 `Error{InvalidToken}` 並被斷線。客戶端應更新 Token 後重新連線。
- **Kicked**：收到 `Kicked` 後伺服器會關閉連線（close code `CloseNormal`）。客戶端不可自動重連，應顯示原因，否則兩個分頁會互相踢來踢去。
- **送達保證**：`BalanceUpdate` 與 `Kicked` 最多送達一次。重新連線後請重新取得餘額（`Welcome` 或 platform 的 `GET /api/platform/v1/wallet`），並透過 HTTP 查詢訂單狀態。

### 管理後台 Opcode（admin `/ws`）

即時儀表板（[04-admin-service.zh-TW.md](04-admin-service.zh-TW.md#即時監控)）。frame 格式與遊戲相同。金額以分為單位，時間為 unix 毫秒。

| Type | 方向 | 名稱 | Payload |
|---|---|---|---|
| 1 | C→S | `Hello` | token（管理員的 access token） |
| 2 | S→C | `Welcome` | admin_id、server_time |
| 3 | C→S | `Ping` | （空） |
| 4 | S→C | `Pong` | （空） |
| 40 | S→C | `DashboardTick` | at、online（−1：未知）、today（date、bet、win、ggr、rtp、rounds、players）、minutes[]（at、bet、win、rounds；最近 60 分鐘，當前分鐘在最後）；每秒推送 |
| 41 | S→C | `RoundFeed` | game_code、round_id、user_id、nickname、bet、win、multiple（派彩 ÷ 下注，沒有下注時為 0）、big、closed_at |
| 42 | S→C | `BigWin` | 同 `RoundFeed` |
| 99 | S→C | `Error` | code、message |

- **握手**：第一則訊息必須是 `Hello`，帶有效的管理員 access token，且角色具有 `members.view`。否則伺服器送出 `Error`（`InvalidToken`、`TokenExpired`、`Forbidden` 等）並關閉連線。
- **之後的檢查**：伺服器每 15 秒重新檢查管理員。session 已結束或管理員已停用的儀表板會收到 `Error{InvalidToken}` 並被關閉。請先更新 token 再重新連線。
- **送達保證**：最多送達一次。儀表板開啟或重新連線時，讀取 `GET /api/admin/v1/dashboard/summary` 與 `/dashboard/feed`。

遊戲的型別定義在 game 的 `internal/protocol/` 與客戶端的 `net/protocol/`；儀表板的定義在 admin 的 `internal/protocol/` 與 admin-web 的 `src/live/protocol.ts`。兩邊必須一致。
