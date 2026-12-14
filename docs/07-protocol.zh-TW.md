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
- 每個回應都有 `X-Request-Id` 標頭，方便對照伺服器日誌。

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
| `MfaRequired` | 401 | 需要第二步驟驗證 |
| `InvalidOTP` | 400 | 驗證碼錯誤 |
| `Forbidden` | 403 | 權限不足 |
| `AccountLocked` | 423 | 保留。登入**不會**回傳此錯誤：鎖定中的帳號與 Email 不存在時一樣回 `InvalidCredentials`（401），避免透過鎖定判斷 Email 是否已註冊 |
| `AccountBanned` | 403 | 帳號已封鎖 |
| `InsufficientBalance` | 409 | 餘額不足 |
| `RoundClosed` | 409 | 內部（platform）：對已結束的局扣款、派彩或撤銷 |
| `TransactionRolledBack` | 409 | 內部（platform）：該筆扣款已被撤銷 |
| `SpinCancelled` | 409 | 重送的 spin 已被取消並退回下注（錢包未及時回應） |
| `WalletUnavailable` | 503 | game 連不上 platform 的錢包；該 spin 會在背景取消（或完成），請再試一次 |
| `TooManyRequests` | 429 | 觸發速率限制，或 TOTP 錯誤次數過多（最多等待 15 分鐘） |
| `Maintenance` | 503 | 維護中 |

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
| 2 | S→C | `Welcome` | user_id、balance、games_state[]（game_code、free_spins_left、free_spin_bet、free_spin_total_win、free_spin_multiplier）、server_time（unix 毫秒） |
| 3 | C→S | `Ping` | （空） |
| 4 | S→C | `Pong` | （空） |
| 10 | C→S | `SpinRequest` | req_id（8–40 個 `[A-Za-z0-9_-]` 字元，重送時沿用）、game_code、bet（分；Free Spin 期間忽略） |
| 11 | S→C | `SpinResult` | req_id、round_id、bet、is_free_spin、grid（30 格，格子編碼見 02-game-service.md）、cascades[]（每一步：wins[]（symbol、count、amount、positions）、removed[]、drops[]（各輪掉入的新格子，由上而下）、grid_after）、multipliers[]（pos、value：最終盤面上的能量球）、multiplier_total（實際套用的倍數；0 表示沒有）、base_win、scatter_win、total_win、scatters、max_win、free_spin（triggered、added、left、total_win、accumulated_multiplier；免費局或觸發 Free Spin 時才有）、balance、balance_pending（只在為 true 時出現：Free Spin 的派彩尚未入帳，此時 balance 為 0，之後以 `BalanceUpdate{payout}` 推送） |
| 20 | S→C | `BalanceUpdate` | balance、reason（deposit / bonus / admin_adjust / bet_rollback / payout：延後入帳的派彩）、ref_id |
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
