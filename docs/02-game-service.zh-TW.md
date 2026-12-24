# 02 遊戲服務（game）

[English](02-game-service.md) | 繁體中文

遊戲伺服器：Slot 數學引擎、局紀錄，以及玩家的 WebSocket 連線。game 不持有金額：自 4.5.2 起，每筆下注與派彩都透過 [platform 服務](10-platform.zh-TW.md) 的 seamless wallet（debit、credit、rollback）。儲值訂單屬於 [payment 服務](03-payment.zh-TW.md)，它透過 platform 為已付款訂單加點。

## 模組

```
game/internal/
├── slot/        純函式數學引擎（無 I/O）：盤面產生、連線判定、Free Spin、RTP 模擬
├── service/
│   ├── platformclient/ platform 錢包的 HTTP client（debit、credit、rollback、餘額）
│   ├── spins/     Spin 流程：寫入局紀錄 → 扣款 → 派彩 → 推播；未完成局的補償 worker
│   ├── balancecb/ platform 的餘額回呼 → 推送 BalanceUpdate
│   └── events/    NATS 事件：在業務交易中寫入 outbox，由 go-framework 的 outbox worker 發布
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

## 錢包（在 platform）

game 不保存任何餘額。錢包、帳變流水與加鎖都在 platform 的 `platform_db`（[10-platform.md](10-platform.zh-TW.md)）；game 是平台上的一家遊戲商（`slotdemo`，見 [13-provider-integration.zh-TW.md](13-provider-integration.zh-TW.md)），每次 spin 都以 `game.providerSecretFile`（`GAME_PROVIDER_SECRET_FILE`，`.secrets/provider-slotdemo.key`）的密鑰簽名，呼叫 `game.platformURL`（`PLATFORM_URL`）上的遊戲商 API：

| 呼叫 | 時機 | platform 交易 ID |
|---|---|---|
| `POST /provider/rounds/debit` | 付費 spin 扣總注（Free Spin 不呼叫） | `{round_ref}-bet` |
| `POST /provider/rounds/credit`（`final: true`） | 每次 spin 都派彩（含 0），同時在 platform 關閉這一局 | `{round_ref}-win` |
| `POST /provider/rounds/rollback` | 取消結果不明的扣款 | `{round_ref}-rb` |

`round_ref` 是存在局紀錄上的 24 字元隨機 token，也是 platform 的局 ID。每個呼叫都以交易 ID 冪等，因此 game 可以任意重試。被拒絕（4xx：餘額不足、局已關閉、已回滾）是確定結果；逾時或 5xx 則是結果不明。game 原本的錢包已由 4.5.2 的 migration 停用，餘額沒有搬過去：資料表改名封存為 `wallets_legacy_202612` 與 `wallet_ledger_legacy_202612`（保留供對帳；down migration 會還原）。platform 會在第一次使用時建立錢包並發放體驗金。

## 試玩

試玩 session（階段 11.4）用虛擬幣玩同一款遊戲，完全不碰真實的錢。平台網站對所有人開放試玩，不論是否登入（[11-platform-web.zh-TW.md](11-platform-web.zh-TW.md#試玩)）；platform 的啟動票證帶 `demo: true`，且不指名玩家。

- **Session。** 以試玩啟動呼叫 `POST /sessions` 會開一個試玩錢包，並用同一把金鑰簽發 token，audience 為 `game-demo`（玩家 session 是 `game-session`），subject 是錢包的隨機 ID。需要玩家 token 的地方（`GET /rounds`）拒絕試玩 token；WebSocket 與 `GET /games/:code` 兩種都接受。
- **錢包。** 存在 Redis 的 `game:demo:<id>`，只有一個 key：餘額、功能狀態（免費旋轉）、spin 計數與最後一次 spin 的回應，全部隨 session 到期（`game.sessionTTL`）。起始為 `game.demoBalance` credits（`GAME_DEMO_BALANCE`，預設 10000）。錢包已過期時 session 結束（`InvalidToken`），就像玩家 token 被撤銷一樣。
- **Spin。** 與付費 spin 相同的數學、下注選項與維護模式，使用同一把鎖，最後一次 spin 以 `req_id` 冪等（一個 session 一次只進行一次 spin，重送只會是最後一次；回應與錢包一起寫入，匿名玩家靠補滿連續 spin 也不會在 Redis 留下一堆回應）。不呼叫 platform、不寫 MySQL 的局、不送 outbox 事件，因此 platform 的帳本、局紀錄與報表都不會出現。局 ID 為 `demo-<n>`。
- **補充。** 虛擬幣用完時（少於最小下注，且不在免費旋轉中），客戶端可以送 `DemoRefill`，把錢包補回 `game.demoBalance`；還有餘額時回 `Conflict`。玩家 session 送出會得到 `Forbidden`。
- **即時連線。** 試玩連線綁定身分 `demo:<id>`（同一個 session 的第二條連線會踢掉第一條），且不在玩家群組中，所以不會列在線上名單，也不會被 admin 的 `KickPlayer` 踢掉；維護模式仍會拒絕它的 spin。

## Spin 流程

一次 spin 橫跨兩個資料庫，因此局紀錄以狀態推進，而不是用單一交易完成：

```mermaid
stateDiagram-v2
    [*] --> pending: 寫入局紀錄與結果
    pending --> [*]: 扣款被拒（刪除該局）
    pending --> debited: 扣款成功，推進 Free Spin 狀態
    pending --> rolled_back: 扣款結果不明 → 回滾
    debited --> settled: 派彩（final）成功，發 round.settled 事件
```

```mermaid
sequenceDiagram
    participant C as Client
    participant G as game
    participant R as Redis
    participant DB as game_db
    participant P as platform
    participant N as NATS
    C->>G: WS SpinRequest {req_id, bet}
    G->>G: 驗證 req_id 與遊戲
    G->>DB: 這個 req_id 是否已有局紀錄？
    alt 已玩過的重送
        G-->>C: 回傳已存的那局 SpinResult（或 SpinCancelled / 進行中）
    else 維護中
        G-->>C: Error{Maintenance}
    else 新的 spin
        G->>R: spin 鎖（同一玩家同時只能一個 spin）
        G->>DB: 交易：鎖 player_game_state、slot.Spin()、寫入局紀錄（pending）
        G->>P: 扣款 {round_ref}-bet（付費 spin）
        alt 被拒（例如餘額不足）
            G->>DB: 刪除 pending 的局
            G-->>C: Error（InsufficientBalance 等）
        else 結果不明
            G->>P: 回滾 {round_ref}-rb
            G->>DB: 局 → rolled_back
            G-->>C: Error{WalletUnavailable}
        else 成功
            G->>DB: 交易：推進 player_game_state，局 → debited
            G->>P: 派彩 {round_ref}-win，final
            G->>DB: 交易：局 → settled，寫 outbox（round.settled）
            G->>R: 釋放鎖
            G-->>C: SpinResult（見 07-protocol.md）
            G-)N: outbox worker 在背景發布事件
        end
    end
```

- **補償 worker**：每 `recoveryInterval`（5 秒）找出超過 `recoveryAge`（30 秒）仍為 `pending` 或 `debited` 的局（當機、逾時或回滾失敗留下的），`pending` 的回滾、`debited` 的完成派彩；兩者都冪等，可多個副本同時執行。
- 已回滾的局再重送會收到 `SpinCancelled`；局仍在 pending 時重送會收到「spin 進行中」的 Conflict，可稍後再試。
- 扣款成功後這次 spin 就已經生效，因此派彩失敗時仍會回傳結果：付費局帶著派彩後應有的餘額，Free Spin 則標記 `balance_pending`（此時還不知道餘額）。補償 worker 派彩後會向 platform 讀取玩家目前的餘額，再以 `BalanceUpdate{payout}` 推送（不用 credit 的回應：重送的 credit 回的是第一次入帳當下的餘額）。
- 餘額推播：platform 把局以外的每筆餘額變動，以簽名的餘額回呼送給 game（遊戲商 `slotdemo`，`POST /callbacks/v1/balance`，見 [13-provider-integration.zh-TW.md](13-provider-integration.zh-TW.md#餘額回呼)）。game 檢查簽名後重新讀取餘額（重送的回呼可能遲到），在 Redis 以 `ledger_id` 去重，再對入帳、管理員贈點與更正推送 `BalanceUpdate`。下注與派彩由 `SpinResult` 帶回；退回的下注（rollback）與 recovery 補發的派彩由 game 自己推送。
- 同一個 `req_id` 重送：直接回傳既有的局結果，不會再動到金額（冪等）。`req_id` 依玩家區隔（`rounds.req_id` 存的是 `{user_id}:{req_id}`）。
- Free Spin 期間忽略請求中的 bet：不扣款，沿用觸發時的注額。
- WebSocket 連線會比 15 分鐘的 Access Token 活得久，因此每次 spin 前都會比對連線的 token version 與 auth 目前的版本（Redis `auth:tv:{uid}`）：被封鎖或改過密碼的玩家會收到 `InvalidToken` 並被斷線。
- 遊戲 session 只能玩它被啟動的那款遊戲（4.6.4 階段）。token 本身不帶遊戲，所以 game 在 Redis 以 `game:session:{sha256(token)}` → 遊戲代碼保存到 token 到期。其他遊戲的 REST 呼叫回 `404`，下注紀錄只列這款遊戲，`Welcome` 只帶這款遊戲的狀態，其他遊戲的 spin 回 `Forbidden`。綁定已遺失的 session 回 `InvalidToken`。
- 同一玩家同時只允許一條 WebSocket 連線；新連線會踢掉舊連線（`Kicked{duplicate_login}`）。
- 設定（下注選項、維護模式）存在 `settings` 資料表，可透過內部 API 修改，快取 2 秒；預設值來自設定檔。維護模式下 spin 會回 `Maintenance`。

### 其他資料表

| 資料表 | 主要欄位 |
|---|---|
| `rounds` | id、round_ref（unique，platform 的局 ID）、user_id、game_code、req_id（unique）、status（pending / debited / settled / rolled_back）、bet、win、is_free_spin、result（JSON）、balance_after、created_at、updated_at |
| `player_game_state` | user_id + game_code（PK）、free_spins_left、free_spin_bet、free_spin_total_win、free_spin_multiplier（累積倍數）、updated_at |
| `outbox` | id、topic、payload（JSON 位元組，存成 MEDIUMBLOB；以 `CONVERT(payload USING utf8mb4)` 讀取）、created_at、published_at |

只列出 `settled` 的局。`rounds` 同時是遊戲內「下注紀錄」與 admin 下注查詢的資料來源（以 user_id + created_at、created_at 建立索引）。

## API

公開（前綴 `/api/game/v1`；餘額與帳變流水在 platform 的 `/api/platform/v1/wallet*`）。`POST /sessions {launch_token}` 以 platform 的啟動 token 建立遊戲 session，不需要 Token（見 [11-platform-web.zh-TW.md](11-platform-web.zh-TW.md#遊戲啟動)）。其餘端點只接受遊戲 session token（從 4.6.3 起 auth 的玩家 Token 回 `401 InvalidToken`；大廳屬於 platform，`GET /api/platform/v1/lobby`）：

| Method | Path | 說明 |
|---|---|---|
| GET | `/games/:code` | 遊戲設定：數學模型的版本、下注選項、符號與賠率（單位為總注的百分之一）、能量球數值、Scatter 獎金、觸發與再觸發 Free Spin 所需的 Scatter 數、格子編碼 |
| GET | `/rounds` | 下注紀錄（分頁、日期區間）；試玩 session 回 `401 InvalidToken` |
| GET | `/rounds/:id` | 單局詳情（盤面、消除過程、中獎） |

WebSocket（`/ws`，連線後第一則訊息帶遊戲 session token 進行 Hello 握手）：見 [07-protocol.md](07-protocol.zh-TW.md)。遊戲 session token 以 `game.sessionKeyFile`（`GAME_SESSION_KEY_FILE`，`.secrets/game-jwt.key`）簽發，有效期為 `game.sessionTTL`（2 小時）。

內部，供 admin 使用：gRPC package `slotdemo.game.v1`（[proto/slotdemo/game/v1](../app/backend/proto/slotdemo/game/v1)），port 9090（`go run`：9082），需要內部 token。Gateway 不會路由到它，game 也沒有 `/internal` HTTP 路由。錢包加減款與入帳在 platform。慣例見 [07-protocol.zh-TW.md](07-protocol.zh-TW.md#內部-grpc-api)。

| Service | RPC | 說明 |
|---|---|---|
| `RoundService` | `ListRounds` | 下注查詢，可跨玩家（user_id、game_code、min_win、時間區間、分頁）；只列已結算的局，不含結果 |
| | `GetRound` | 單局詳情，結果為 JSON；`NotFound` |
| | `GetSummary` | 指定區間的局數、玩家數、下注總額、派彩總額、GGR、RTP、Free Spin 局數、最大單局贏分（預設為 `to` 之前 24 小時，`to` 預設為現在）；from 不早於 to 時回 `InvalidArgument` |
| `PlayerService` | `ListOnlinePlayers` | 線上玩家的 ID（realtime presence） |
| | `KickPlayer` | 關閉玩家的所有連線，並告知用戶端原因（`BANNED`、`MAINTENANCE`、`ADMIN`；未指定即 `ADMIN`）；回傳關閉的連線數 |
| `SettingsService` | `GetSettings` / `UpdateSettings` | 下注選項（分，1 到 20 個遞增的整數點數）與維護模式；更新時兩者一起取代 |

## NATS 事件

| Subject | 時機 | Payload |
|---|---|---|
| `game.round.settled` | 每局結算 | round_id、user_id、game_code、bet、win、multiplier、is_free_spin、created_at |

事件透過 **transactional outbox** 發布：與業務資料同一交易寫入 `outbox`，由背景 worker 發送，確保「資料已寫入就一定會發事件」（至少一次）。worker 以 `FOR UPDATE SKIP LOCKED` 鎖定待發送的資料列，因此可以多個副本同時執行，並發布到 JetStream stream `GAME`（`game.>`，保留 7 天；定義在 `app/infra/nats/streams/`，見 [08](08-infrastructure.zh-TW.md#jetstream-stream)），stream 確認存下後才標記為已發送。每則訊息帶 ID `game-<outbox id>`，崩潰後重發的資料列會在 stream 的 2 分鐘去重窗口內被丟棄。已發送的資料列保留 7 天後刪除。消費端仍須以 round_id 去重。錢包事件（`platform.wallet.changed`）由 platform 發布；所有遊戲商的局的 `platform.round.closed` 也由 platform 發布，admin 的即時儀表板計算的是它。

## 測試

- 單元測試：`internal/slot`（固定盤面測試與 `TestRTP`）；`internal/service/spins`：以 testcontainers 的 MySQL、Redis 與假的 platform 測試局的狀態機（`-short` 或沒有 Docker 時跳過）：正常結算與重送、扣款被拒時刪除局、結果不明的扣款被回滾、回滾或派彩失敗由補償 worker 完成（只派彩一次、只發一個事件）、Free Spin 不扣款。`internal/handler`：以 MySQL 容器與假的 realtime 叢集測試 gRPC server：篩選、分頁、欄位規則、錯誤碼、踢線、設定與內部 token。
- 單元測試，試玩：`internal/service/spins`（`demo_test.go`）：試玩 spin 不寫局紀錄、不呼叫 platform，重送得到同樣的回應，各種拒絕（下注、餘額、錢包已過期）與補充；`internal/service/sessions`：試玩啟動會開錢包並為它簽發 `game-demo` token。
- 端對端：`task game:e2e`，對執行中的 stack 測試：試玩 session（platform 沒有帳變、沒有局紀錄，連線與補充，只限玩家的路由被拒）、大廳餘額來自 platform（含並發的首次使用）、透過 WebSocket spin（冪等重送、紀錄、platform 帳變、無效請求、被拒的 spin 不留下局紀錄）、握手拒絕、最新登入優先、已撤銷的 Token、platform 入帳後推送 `BalanceUpdate`、透過 gRPC 的內部 admin API（`GAME_GRPC_ADDR`，127.0.0.1:9082；需要 token，舊的 HTTP 路由已移除）、維護模式。設定 `NATS_URL=nats://127.0.0.1:14222`（先執行 `task docker:forward`）會一併檢查 outbox 事件；`E2E_LONG=1` 會完整玩一輪 Free Spin。
