# 02 遊戲服務（game）

[English](02-game-service.md) | 繁體中文

平台的核心：Slot 數學引擎、錢包（唯一寫入者）、局紀錄，以及玩家的 WebSocket 連線。儲值訂單屬於 [payment 服務](03-payment.zh-TW.md)，它透過 game 的內部入帳 API 為已付款訂單加點。

## 模組

```
game/internal/
├── slot/        純函式數學引擎（無 I/O）：盤面產生、連線判定、Free Spin、RTP 模擬
├── service/
│   ├── wallets/   錢包：取得/建立、帳變（所有餘額變動的唯一入口）
│   ├── spins/     Spin 流程：驗證 → 交易（扣注、派彩、局紀錄、outbox）→ 推播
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
| SCATTER（黑洞） | 以一次 spin 的最終盤面計算。一般遊戲出現 4/5/6 個以上：觸發 10 次 Free Spin，並給予總注 ×3 / ×5 / ×100 的分散獎金；Free Spin 中出現 3 個以上：再加 5 次（不派彩） |
| 倍數符號（能量球） | 隨機出現，數值 ×2 ~ ×100（權重遞減），消除時不會被移除。一次 spin 的所有消除結束後，若消除有中獎，將盤面上所有倍數**加總**後乘上消除贏分（不乘 Scatter 獎金） |
| 消除掉落 | 中獎符號消失，上方符號落下，空格由上方補入新符號；重複判定直到沒有新的中獎。整串消除屬於**同一局** |
| Free Spin | 不扣款、沿用觸發時的下注額；倍數**跨局累積**（每次 Free Spin 中獎時，把本次出現的倍數加入累積倍數，再乘上本次贏分） |
| 下注 | 直接選總注，選項由設定檔提供（預設 1、2、5、10、20、50、100 點） |
| 目標 RTP | 約 96%（以模擬驗證，見下方），屬於高波動 |
| 最高派彩 | 每次付費 spin，或每輪 Free Spin（含觸發的那一局）合計最高總注 × 5000（達上限時贏分封頂，並立即結束剩餘 Free Spin） |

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

- 每一格（包含消除後補入的格子）都從**權重表**抽出；一般遊戲與 Free Spin 使用不同的權重表。效果等同虛擬捲軸條，但更容易調參。Free Spin 的符號種類更集中（消除更多）、能量球更多，用來累積倍數。能量球的數值另有權重表。
- 所有隨機數以 `crypto/rand` 產生（拒絕取樣，確保每個值機率相同）。模擬則改用固定 seed 的 PCG 產生器。
- `slot` 套件為純函式：`Model.Spin(rng, bet, state) → Result`，不做任何 I/O。測試用同一段程式結算固定盤面，驗證消除、倍數、Scatter、再觸發與最高派彩上限。
- 結果包含完整的消除過程（每一步的中獎、移除位置、各輪掉入的新格子、該步之後的盤面），客戶端照著播放即可，不需要自行計算。
- **格子編碼**：盤面是 30 格的陣列，以輪為主序（`pos = reel*5 + row`，row 0 在最上方）。格子值 1–10 為符號 id（`CRYSTAL_BLUE` = 1 … `STAR` = 9，`SCATTER` = 10），能量球編碼為 `1000 + 倍數`。`GET /games/:code` 會回傳符號表。
- 賠率表與權重以 `slot/model.go` 為準。

### 實測數據（1 億次付費 spin，`go run ./cmd/rtpsim -rounds 100000000`）

| 項目 | 數值 |
|---|---|
| RTP | **96.28%**（標準誤約 0.11%） |
| 付費 spin / Free Spin 貢獻 | 61.4% / 34.9% |
| 中獎率（有任何贏分的付費 spin） | 36.5% |
| Free Spin 觸發 | 每 382 次付費 spin 一次 |
| 每次 spin 平均消除次數 | 0.60 |
| 該次模擬最高贏分 | 3,629 倍 |

- **`TestRTP`**（`go test ./internal/slot -run TestRTP`，加 `-short` 會略過）以固定 seed 跑 1,000 萬次付費 spin，斷言 RTP 落在目標區間 95.5%~96.5%，並再放寬 3 倍標準誤：高波動遊戲即使跑 1,000 萬局，標準誤仍約 ±0.34%，固定 ±0.5% 會讓正確的模型偶爾失敗。可用 `SLOT_RTP_ROUNDS` 調整局數。
- **`cmd/rtpsim`** 平行執行模型供調參，輸出 RTP 與標準誤、中獎率、觸發率、平均消除次數、最高贏分與最高倍數。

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

```mermaid
sequenceDiagram
    participant C as Client
    participant G as game
    participant R as Redis
    participant DB as MySQL
    participant N as NATS
    C->>G: WS SpinRequest {req_id, bet}
    G->>G: 驗證 req_id 與遊戲
    G->>DB: 這個 req_id 是否已有局紀錄？
    alt 已玩過的重送
        G-->>C: 回傳已存的那局 SpinResult
    else 維護中
        G-->>C: Error{Maintenance}
    else 新的 spin
        G->>R: spin 鎖（同一玩家同時只能一個 spin）
        rect rgba(128, 128, 128, 0.12)
            Note over G,DB: 同一個 MySQL 交易
            G->>DB: player_game_state FOR UPDATE（不存在則建立）
            G->>DB: 錢包 FOR UPDATE（第一次使用時建立並發放體驗金）
            G->>DB: 在鎖內再次確認 req_id
            G->>G: 付費 spin：bet 必須是允許的選項，且餘額足夠
            G->>G: slot.Spin() 產生結果
            G->>DB: 寫 rounds（局摘要 + 結果 JSON，bet 為實際扣款金額，Free Spin 為 0）
            G->>DB: 付費 spin：扣總注（bet 帳變，冪等鍵 bet:{uid}:{req_id}）
            G->>DB: 派彩 > 0：加派彩（payout 帳變，冪等鍵 win:{uid}:{req_id}）
            G->>DB: 更新 player_game_state（Free Spin 剩餘次數、注額、本輪累計贏分、累積倍數）
            G->>DB: 寫 outbox（round.settled，以及每筆帳變的 wallet.changed）
        end
        G->>R: 釋放鎖
        G-->>C: SpinResult（見 07-protocol.md）
        G-)N: outbox worker 在背景發布事件
    end
```

- 同一個 `req_id` 重送：直接回傳既有的局結果，不會再動到金額（冪等）。`req_id` 依玩家區隔（`rounds.req_id` 存的是 `{user_id}:{req_id}`）。
- Free Spin 期間忽略請求中的 bet：不扣款，沿用觸發時的注額。
- 加鎖順序固定為 state → 錢包（入帳與管理員加減款只鎖錢包），因此交易之間不會死鎖。
- WebSocket 連線會比 15 分鐘的 Access Token 活得久，因此每次 spin 前都會比對連線的 token version 與 auth 目前的版本（Redis `auth:tv:{uid}`）：被封鎖或改過密碼的玩家會收到 `InvalidToken` 並被斷線。
- 同一玩家同時只允許一條 WebSocket 連線；新連線會踢掉舊連線（`Kicked{duplicate_login}`）。
- 設定（下注選項、維護模式）存在 `settings` 資料表，可透過內部 API 修改，快取 2 秒；預設值來自設定檔。維護模式下 spin 會回 `Maintenance`。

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
| GET | `/lobby` | 大廳資訊：遊戲列表、公告、餘額、維護旗標、各遊戲的 Free Spin 狀態（`games_state`，欄位與 `Welcome` 相同） |
| GET | `/games/:code` | 遊戲設定：下注選項、符號與賠率（單位為總注的百分之一）、能量球數值、Scatter 獎金、格子編碼 |
| GET | `/wallet` | 餘額 |
| GET | `/wallet/ledger` | 帳變流水（分頁、類型、日期區間） |
| GET | `/rounds` | 下注紀錄（分頁、日期區間） |
| GET | `/rounds/:id` | 單局詳情（盤面、消除過程、中獎） |

WebSocket（`/ws`，連線後第一則訊息帶 Access Token 進行 Hello 握手）：見 [07-protocol.md](07-protocol.zh-TW.md)。

內部（前綴 `/internal/v1`，供 admin 與 payment 服務使用，需帶 `X-Internal-Token`）：

| Method | Path | 說明 |
|---|---|---|
| GET | `/wallets/:uid` | 錢包餘額 |
| POST | `/wallets/:uid/adjust` | 管理員加減款（amount、reason、idempotency_key、operator） |
| POST | `/wallets/:uid/deposit` | 為已付款的儲值訂單入帳（order_id、amount 以分為單位、remark）。以 `payment:{order_id}` 冪等：重送會回傳第一次的帳變，不會重複加點或推播；同一訂單但玩家或金額不同回 409。game 的帳變流水中仍有 game 舊訂單以 `deposit:{id}` 記錄的入帳，前綴刻意和它不同，因為 payment 服務的訂單編號是獨立的。供 payment 服務使用 |
| GET | `/ledger` | 帳變查詢（可跨玩家） |
| GET | `/rounds` | 下注查詢（可跨玩家；user_id、game_code、min_win、日期區間） |
| GET | `/rounds/:id` | 單局詳情 |
| GET | `/stats/summary` | 指定區間的局數、玩家數、下注總額、派彩總額、GGR、RTP、Free Spin 局數、最大單局贏分（預設最近 24 小時） |
| GET | `/players/online` | 線上玩家（realtime presence） |
| POST | `/players/:uid/kick` | 踢線（可選原因：banned / maintenance / admin） |
| GET/PUT | `/settings` | 下注選項（分，遞增的整數點數）、維護模式 |

## NATS 事件

| Subject | 時機 | Payload |
|---|---|---|
| `game.round.settled` | 每局結算 | round_id、user_id、game_code、bet、win、multiplier、is_free_spin、created_at |
| `game.wallet.changed` | 每次帳變 | ledger_id、user_id、type、amount、balance_after、ref_id、created_at |

事件透過 **transactional outbox** 發布：與業務資料同一交易寫入 `outbox`，由背景 worker 發送，確保「資料已寫入就一定會發事件」（至少一次）。worker 以 `FOR UPDATE SKIP LOCKED` 鎖定待發送的資料列，因此可以多個副本同時執行；NATS flush 成功後才標記為已發送。消費端須以 round_id / ledger_id 去重。

## 測試

- 單元測試：`internal/slot`（固定盤面測試與 `TestRTP`）。
- 端對端：`task game:e2e`，對執行中的 stack 測試：錢包與體驗金、透過 WebSocket spin（冪等重送、紀錄、帳變、無效請求）、握手拒絕、最新登入優先、已撤銷的 Token、內部入帳 API（並發重送只入帳和推播一次、衝突）、內部 admin API、維護模式。設定 `NATS_URL=nats://127.0.0.1:14222`（先執行 `task docker:forward`）會一併檢查 outbox 事件；`E2E_LONG=1` 會完整玩一輪 Free Spin。
