# 04 管理員服務（admin）

[English](04-admin-service.md) | 繁體中文

提供管理後台的 API：管理員自己的帳號體系、會員管理、錢包調整、下注查詢與即時監控。admin **不直接存取** auth、game 與 platform 的資料庫，而是透過它們的內部 API 與 NATS 事件。

## 管理員帳號與權限

- 與玩家完全分離：獨立的 `admin_users` 資料表、獨立的 JWT 金鑰（`aud: admin`）。
- **強制 TOTP**：首次登入必須綁定 TOTP，之後每次登入都需輸入。
- 首位超級管理員由 migrate 依環境變數 `ADMIN_BOOTSTRAP_EMAIL`、`ADMIN_BOOTSTRAP_PASSWORD` 建立。

### 角色（RBAC）

| 權限 | super_admin | finance | operator | viewer |
|---|:-:|:-:|:-:|:-:|
| 查看儀表板、會員、下注、帳變、訂單 | ✓ | ✓ | ✓ | ✓ |
| 封鎖/解封、踢線 | ✓ | | ✓ | |
| 錢包更正（單筆 ≤ 100,000 點） | ✓ | | ✓ | |
| 錢包更正（不限額） | ✓ | | | |
| 贈點（單筆 ≤ 100,000 點） | ✓ | ✓ | | |
| 贈點（不限額） | ✓ | | | |
| 營收與金流報表、對帳、CSV 匯出 | ✓ | ✓ | | |
| 遊戲設定（下注選項、維護模式） | ✓ | | | |
| 遊戲目錄與公告 | ✓ | | ✓ | |
| 管理員帳號管理、檢視稽核紀錄 | ✓ | | | |

**finance** 角色、贈點與報表於 5 階段加入（[12-accounting.zh-TW.md](12-accounting.zh-TW.md#角色)）。

## 功能與資料來源

| 功能 | 資料來源 |
|---|---|
| 會員列表/詳情、封鎖/解封 | auth `/internal/v1/users*` |
| 錢包餘額、加減款 | platform `/internal/v1/wallets*` |
| 帳變查詢、下注查詢 | platform `/internal/v1/ledger`、game `/internal/v1/rounds` |
| 遊戲目錄、公告 | platform `/internal/v1/games*`、`/internal/v1/announcements*` |
| 儲值訂單 | payment `/internal/v1/orders`（階段 5 新增） |
| 線上玩家、踢線 | game `/internal/v1/players*` |
| 即時監控 | NATS `game.round.settled`、`platform.wallet.changed` |
| 營收與金流報表、對帳 | platform 與 payment 的 `/internal/v1/reports/*`、payment 的 `/internal/v1/reconciliations*`（[12-accounting.zh-TW.md](12-accounting.zh-TW.md)） |
| 稽核紀錄 | admin 自己的 `audit_logs` |

所有寫入操作（封鎖、調整錢包、修改設定、管理員異動）都寫入 `audit_logs`：操作者、動作、目標、前後值、原因、IP、時間。

## 即時監控

```mermaid
flowchart LR
    game["game"] -- outbox --> nats[["NATS<br/>game.round.settled"]]
    nats --> mon["admin<br/>monitor 訂閱者"]
    mon -- "更新分鐘桶統計" --> redis[("Redis<br/>admin:stat:{yyyymmddHHMM} → bet/win/rounds<br/>admin:stat:players:{yyyymmdd} → HyperLogLog")]
    mon -- "大獎（win ≥ 總注 × 50）加入即時動態" --> hub["admin realtime Hub"]
    hub -- WS --> dash["React 儀表板"]
```

儀表板內容：

- 線上玩家數
- 今日下注總額、派彩總額、GGR（下注 − 派彩）、實際 RTP、局數、活躍玩家數
- 最近 60 分鐘的每分鐘下注/派彩折線圖
- 即時下注動態與大獎動態

admin 可以多副本部署：每個副本都訂閱 NATS 並寫入同一份 Redis 統計（以 round_id 去重），推播則透過 realtime 框架的 broker 跨節點送達。

## API（前綴 `/api/admin/v1`）

| 分類 | Method | Path |
|---|---|---|
| 認證 | POST | `/auth/login`、`/auth/login/mfa`、`/auth/totp/setup`、`/auth/totp/enable`、`/auth/refresh`、`/auth/logout` |
| 本人 | GET | `/me` |
| 儀表板 | GET | `/dashboard/summary`、`/dashboard/timeseries` |
| 會員 | GET | `/members`、`/members/:id` |
| | PUT | `/members/:id/status` |
| | POST | `/members/:id/kick` |
| 錢包 | GET | `/members/:id/wallet` |
| | POST | `/members/:id/wallet/adjust` |
| 查詢 | GET | `/ledger`、`/rounds`、`/rounds/:id`、`/payments` |
| 報表 | GET | `/reports/revenue`、`/reports/games`、`/reports/players`、`/reports/payments` |
| 對帳 | GET/POST | `/reconciliations`、`/reconciliations/:id/items`、`/reconciliations/items/:id/resolve` |
| 設定 | GET/PUT | `/settings` |
| 管理員 | GET/POST/PUT | `/admins`、`/admins/:id` |
| 稽核 | GET | `/audit-logs` |

WebSocket（`/ws`）：Hello 帶管理員 Token，之後由伺服器推送 `DashboardTick`（每秒統計）、`RoundFeed`（下注動態）、`BigWin`。

## 資料表（admin_db）

| 資料表 | 主要欄位 |
|---|---|
| `admin_users` | id、email、password_hash、name、role、totp_secret_enc、totp_enabled、status、token_version、last_login_at、created_at |
| `admin_refresh_tokens` | 同 auth 的 refresh_tokens 設計 |
| `audit_logs` | id、admin_id、action、target_type、target_id、before（JSON）、after（JSON）、reason、ip、created_at |
