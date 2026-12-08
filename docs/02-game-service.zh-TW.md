# 02 遊戲服務（game）

[English](02-game-service.md) | 繁體中文

平台的核心：Slot 數學引擎、錢包（唯一寫入者）、局紀錄、金流訂單，以及玩家的 WebSocket 連線。

## 模組

```
game/internal/
├── slot/        純函式數學引擎（無 I/O）：盤面產生、連線判定、Free Spin、RTP 模擬
├── service/
│   ├── wallets/   錢包：取得/建立、帳變（所有餘額變動的唯一入口）
│   ├── spins/     Spin 流程：驗證 → 交易（扣注、派彩、局紀錄、outbox）→ 推播
│   ├── payments/  金流訂單（見 03-payment.md）
│   └── outbox/    背景 worker：outbox → NATS
├── handler/     HTTP（大廳、歷史查詢）、WebSocket（spin）、internal（給 admin）
└── dao/
```

## Slot 玩法規格：星際連消（遊戲代號 `cosmic-cascade`）

平台只提供**一款** Slot，採用目前市場上最主流的玩法組合：**6×5 任意位置連線（Pay Anywhere）+ 消除掉落（Tumble/Cascade）+ 倍數符號 + Free Spin 累積倍數**。主題、符號與賠率表皆為原創。

| 項目 | 規格 |
|---|---|
| 盤面 | 6 輪 × 5 列（30 格） |
| 中獎方式 | **任意位置**出現 8 個以上相同符號即中獎，不需要連線，也不分位置 |
| 一般符號 | 低分（4 種水晶）：`CRYSTAL_BLUE` `CRYSTAL_GREEN` `CRYSTAL_PURPLE` `CRYSTAL_RED`；高分（5 種）：`PLANET` `COMET` `ROCKET` `UFO` `STAR` |
| SCATTER（黑洞） | 一般遊戲出現 4/5/6 個以上：觸發 10 次 Free Spin，並給予總注 ×3 / ×5 / ×100 的分散獎金；Free Spin 中出現 3 個以上：再加 5 次 |
| 倍數符號（能量球） | 隨機出現，數值 ×2 ~ ×100（權重遞減）。一次 spin 的所有消除結束後，若有中獎，將盤面上所有倍數**加總**後乘上本次總贏分 |
| 消除掉落 | 中獎符號消失，上方符號落下，空格由上方補入新符號；重複判定直到沒有新的中獎。整串消除屬於**同一局** |
| Free Spin | 不扣款、沿用觸發時的下注額；倍數**跨局累積**（每次 Free Spin 中獎時，把本次出現的倍數加入累積倍數，再乘上本次贏分） |
| 下注 | 直接選總注，選項由設定檔提供（預設 1、2、5、10、20、50、100 點） |
| 目標 RTP | 約 96%（以模擬驗證，見下方），屬於高波動 |
| 單局最高派彩 | 總注 × 5000（達上限時立即結束該局與剩餘 Free Spin） |

### 賠率表（倍數 × 總注）

| 符號 | 8–9 個 | 10–11 個 | 12 個以上 |
|---|---|---|---|
| STAR | 10 | 25 | 50 |
| UFO | 2.5 | 10 | 25 |
| ROCKET | 2 | 5 | 15 |
| COMET | 1.5 | 2 | 12 |
| PLANET | 1 | 1.5 | 10 |
| CRYSTAL_RED | 0.8 | 1.2 | 8 |
| CRYSTAL_PURPLE | 0.5 | 1 | 5 |
| CRYSTAL_GREEN | 0.4 | 0.9 | 4 |
| CRYSTAL_BLUE | 0.25 | 0.75 | 2 |

（上表為初版，最終數值會依 RTP 模擬調整，實際以 `slot/model.go` 為準。）

### 數學模型

- 每輪各有一條**捲軸條（reel strip）**，一般遊戲與 Free Spin 使用不同的捲軸條；補入的新符號從同一條捲軸條接續取得。倍數符號的數值另有權重表。
- 所有隨機數以 `crypto/rand` 產生。
- `slot` 套件為純函式：`Spin(model, rng, bet, state) → Result`，可注入固定 RNG 做單元測試（例如固定盤面驗證消除與倍數計算）。
- 結果包含完整的消除過程（每一次消除的中獎、移除位置、補入符號），客戶端照著播放即可，不需要自行計算。
- **RTP 模擬測試**：`go test ./internal/slot -run TestRTP` 跑 1,000 萬局（含 Free Spin），斷言 RTP 落在 95.5%~96.5%，並輸出命中率、Free Spin 觸發率、平均消除次數、最大倍數等統計。

## 錢包

### 資料表（game_db）

| 資料表 | 主要欄位 |
|---|---|
| `wallets` | user_id（PK）、balance（int64，單位：分）、version、updated_at |
| `wallet_ledger` | id、user_id、type、amount（有正負號）、balance_after、ref_type、ref_id、idempotency_key（unique）、operator、remark、created_at |

帳變類型 `type`：`signup_bonus`（首次建立錢包的體驗金）、`bet`、`payout`、`deposit`、`admin_adjust`。

### 規則

- 錢包在玩家第一次使用時**延遲建立**，同時寫入一筆 `signup_bonus`（預設 10,000 點）。
- 每次餘額變動：`SELECT … FOR UPDATE` 鎖定錢包列 → 檢查餘額 → 更新 → 寫帳變，全部在同一個交易內。
- `idempotency_key` 唯一索引：重送的請求不會重複扣款，而是回傳第一次的結果。
- 帳變流水只新增、不修改；餘額可由流水加總重建（對帳用）。

## Spin 流程

```
Client ──WS SpinRequest{req_id, bet}──► game
  1. 驗證：已登入、bet 合法、該玩家無進行中的 spin（Redis 鎖）
  2. 讀取 player_game_state（是否在 Free Spin 中）
  3. slot.Spin() 產生結果
  4. MySQL 交易：
       - 錢包 FOR UPDATE
       - 一般局：扣總注（bet 帳變，idempotency = req_id）
       - 派彩 > 0：加派彩（payout 帳變）
       - 寫 rounds（局摘要 + 結果 JSON）
       - 更新 player_game_state（Free Spin 剩餘次數、累計獎金）
       - 寫 outbox（round.settled 事件）
  5. 回覆 SpinResult{round_id, grid, cascades, multiplier, total_win, balance, free_spin}
  6. outbox worker：發布 NATS `game.round.settled`
```

- 同一個 `req_id` 重送：直接回傳既有的局結果（冪等）。
- 同一玩家同時只允許一條 WebSocket 連線；新連線會踢掉舊連線。

### 其他資料表

| 資料表 | 主要欄位 |
|---|---|
| `rounds` | id、user_id、game_code、req_id（unique）、bet、win、is_free_spin、result（JSON）、balance_after、created_at |
| `player_game_state` | user_id + game_code（PK）、free_spins_left、free_spin_bet、free_spin_total_win、free_spin_multiplier（累積倍數）、updated_at |
| `outbox` | id、topic、payload（JSON）、created_at、published_at |

`rounds` 同時是會員中心「下注紀錄」與 admin 下注查詢的資料來源（以 user_id + created_at、created_at 建立索引）。

## API

公開（前綴 `/api/game/v1`，需玩家 Token）：

| Method | Path | 說明 |
|---|---|---|
| GET | `/lobby` | 大廳資訊：遊戲列表、公告、餘額 |
| GET | `/games/:code` | 遊戲設定：下注選項、賠率表（給客戶端顯示說明） |
| GET | `/wallet` | 餘額 |
| GET | `/wallet/ledger` | 帳變流水（分頁、類型、日期區間） |
| GET | `/rounds` | 下注紀錄（分頁、日期區間） |
| GET | `/rounds/:id` | 單局詳情（盤面、消除過程、中獎） |
| POST | `/payments` 等 | 見 [03-payment.md](03-payment.zh-TW.md) |

WebSocket（`/ws`，連線後第一則訊息帶 Access Token 進行 Hello 握手）：見 [07-protocol.md](07-protocol.zh-TW.md)。

內部（前綴 `/internal/v1`，僅供 admin）：

| Method | Path | 說明 |
|---|---|---|
| GET | `/wallets/:uid` | 錢包餘額 |
| POST | `/wallets/:uid/adjust` | 管理員加減款（amount、reason、idempotency_key、operator） |
| GET | `/ledger` | 帳變查詢（可跨玩家） |
| GET | `/rounds` | 下注查詢（可跨玩家） |
| GET | `/stats/summary` | 指定區間的下注總額、派彩總額、局數、玩家數 |
| GET | `/players/online` | 線上玩家（realtime presence） |
| POST | `/players/:uid/kick` | 踢線 |
| GET/PUT | `/settings` | 下注選項、維護模式 |

## NATS 事件

| Subject | 時機 | Payload |
|---|---|---|
| `game.round.settled` | 每局結算 | round_id、user_id、game_code、bet、win、is_free_spin、created_at |
| `game.wallet.changed` | 每次帳變 | user_id、type、amount、balance_after、ref_id |

事件透過 **transactional outbox** 發布：與業務資料同一交易寫入 `outbox`，由背景 worker 發送，確保「資料已寫入就一定會發事件」（至少一次）。消費端須以 round_id / ledger id 去重。
