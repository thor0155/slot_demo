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

- `code` 為穩定的錯誤碼（定義在 `pkg/frameworks/errorx`），客戶端依 `code` 判斷，不依 `message`。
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
| `TooManyRequests` | 429 | 觸發速率限制，或 TOTP 錯誤次數過多（最多等待 15 分鐘） |
| `Maintenance` | 503 | 維護中 |

## WebSocket 即時協定

沿用 `k8s_training` 的 realtime 框架與二進位 frame 格式（header + opcode + msgpack payload），傳輸層設定為 WebSocket。

### 連線流程

```
Client                                  game
  │── WS connect /ws ──────────────────►│
  │── Hello {token, client_version} ───►│ 驗證 Token（簽章、aud、tv）
  │                                     │ 同一玩家已有連線 → 踢掉舊連線
  │◄── Welcome {user, balance, state} ──│ state：Free Spin 剩餘次數等
  │── Ping ─────────────────────────────►│（每 15 秒）
  │◄── Pong ────────────────────────────│
  │── SpinRequest {req_id, game, bet} ──►│
  │◄── SpinResult {...} ────────────────│
  │◄── BalanceUpdate {balance, reason} ─│（儲值、管理員調整時主動推送）
  │◄── Kicked {reason} ─────────────────│（重複登入、被封鎖、維護）
```

### 遊戲 Opcode（game `/ws`）

| 方向 | 類型 | Payload |
|---|---|---|
| C→S | `Hello` | token、client_version |
| S→C | `Welcome` | user_id、nickname、balance、games_state |
| C→S | `SpinRequest` | req_id、game_code、bet |
| S→C | `SpinResult` | req_id、round_id、grid（6×5 初始盤面）、cascades[]（每一步：wins[]（symbol、count、amount、positions）、removed[]、drops[]（各輪補入的符號）、grid_after）、multipliers[]（position、value）、multiplier_total、base_win、scatter_win、total_win、balance、free_spin（triggered、added、left、total_win、accumulated_multiplier） |
| S→C | `BalanceUpdate` | balance、reason（deposit / admin_adjust）、ref_id |
| S→C | `Kicked` | reason（duplicate_login / banned / maintenance） |
| S→C | `Error` | code、message、req_id |

### 管理後台 Opcode（admin `/ws`）

| 方向 | 類型 | Payload |
|---|---|---|
| C→S | `Hello` | admin token |
| S→C | `DashboardTick` | online、today（bet、win、ggr、rtp、rounds、players）、每秒推送 |
| S→C | `RoundFeed` | user_id、nickname、game_code、bet、win、created_at |
| S→C | `BigWin` | 同上，加上 multiplier |

實際的 opcode 數值與 payload 型別分別定義在後端 `protocol/` 與客戶端 `net/protocol/`，兩邊必須一致。
