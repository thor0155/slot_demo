# 12 帳務與報表（5 階段）

[English](12-accounting.md) | 繁體中文

> **5 階段。** platform 的遊戲報表（5.3）、payment 的金流報表與對帳（5.4）以及 admin 的財務頁面（5.5）都已實作。儲值維持模擬：唯一的金流商是 `mock`，因此任何人都能儲值遊玩而不必真的付錢（[03-payment.zh-TW.md](03-payment.zh-TW.md)）。

帳務要回答三個問題：

1. 玩家下注與贏得多少，平台留下多少（按日、月、年，按遊戲）？
2. 儲值收進多少錢？
3. 每筆儲值，金流商、payment 與 platform 的紀錄是否一致？

每個服務只對自己持有的錢出報表，admin 只負責顯示：

| 服務 | 持有 | 報表 |
|---|---|---|
| **platform** | 點數：錢包帳變、局、贈點 | 每日下注、派彩、GGR、贈點、NGR，按遊戲與按玩家 |
| **payment** | （模擬的）真實金錢：儲值訂單、金流商 | 每日入金，按方案與金流商；與金流商、與 platform 的對帳 |
| **admin** | 無 | 兩邊內部報表 API 的頁面與 CSV 匯出，依角色限制 |

遊戲上架平台通常這樣分工：錢包的持有者（PAM）記遊戲帳，收銀端記金流帳，後台從不自己去算別的服務的資料表。admin 本來也就碰不到那些資料庫（[00-overview.zh-TW.md](00-overview.zh-TW.md)）。

```mermaid
flowchart LR
    ledger[("platform_db<br/>wallet_ledger")] -- 彙整 --> pr[("platform_db<br/>報表資料表")]
    orders[("payment_db<br/>payment_orders")] -- 彙整 --> payr[("payment_db<br/>報表資料表")]
    provider["mock 金流商<br/>每日對帳單"] -- 對帳 --> recon[("payment_db<br/>對帳批次與差異")]
    orders -- 對帳 --> recon
    pr -- "依訂單的入帳" --> recon
    pr -- "gRPC ReportService" --> admin["admin"]
    payr -- "gRPC ReportService" --> admin
    recon -- "gRPC ReconciliationService" --> admin
    admin --> web["管理後台<br/>營收、金流、對帳"]
```

## 指標

金額一律是 int64 的分（cent），與其他 API 相同（[07-protocol.zh-TW.md](07-protocol.zh-TW.md)）。payment 的現金金額是模擬的新台幣。

| 指標 | 定義 | 來源 |
|---|---|---|
| 下注 | `bet` 帳變減去 `bet_rollback` 帳變（實際成立的注額） | platform 帳變 |
| 派彩 | `payout` 帳變，含免費遊戲的獎金（來自遊戲數學） | platform 帳變 |
| **GGR** | 下注 − 派彩 | |
| RTP | 派彩 ÷ 下注 | |
| 贈點 | `signup_bonus` 與新增的 `bonus` 帳變（營運方送出的點數） | platform 帳變 |
| **NGR** | GGR − 贈點 | |
| 調整 | `admin_adjust` 帳變：更正用，另外列出，不計入 NGR | platform 帳變 |
| 入帳（點數） | `deposit` 帳變 | platform 帳變 |
| 局數 | 當天開局的局（`rounds.created_at`），跨午夜的局只算一次 | platform `rounds` |
| 活躍玩家 | 當天（或期間內）有開局的不重複玩家（`report_player_daily` 中 `rounds > 0` 的列） | platform `rounds` |
| 入金 | 已付款訂單的金額，以付款當日計 | payment 訂單 |
| 訂單 | 建立、已付款、已入帳、失敗與逾期 | payment 訂單 |

- **贈點與更正。** 5.3 之前所有人工加點都是 `admin_adjust`，現在兩者分開：
  - admin 的調整表單會詢問這筆是贈點還是更正。
  - platform 的調整 API 必須帶 `kind: bonus | correction`。贈點只能為正數，寫入 `bonus` 帳變；更正寫入 `admin_adjust`，可加可扣。
  - 只有贈點會減少 NGR。
- **以帳變時間計。** 金額歸入帳變寫入的那一天，而不是局開始的那一天。跨午夜的局，下注與派彩會分在兩天，這是以錢包為準的帳務的一般做法。
- **報表日。** 一天是 `REPORT_TIMEZONE`（預設 `Asia/Taipei`）的午夜到午夜。時間戳記仍存 UTC。
- **月與年。** 金額與局數是各日的加總，因此一定與每日的列一致。活躍玩家不是：同一位玩家玩 30 天，在月報中仍是一位。日、月或年的活躍玩家，是 `report_player_daily` 在那些日子中 `rounds > 0` 的不重複 `user_id` 數。只有派彩或退回的列（局在前一天開始）不會讓玩家再算一次活躍。
- **不計入。** 提領（沒有：點數不能兌現）、稅、遊戲商費用，以及點數以外的幣別。

## platform：遊戲報表

### 彙整

帳變只會新增，每筆都帶著類型、金額與所屬的局。因此報表的列由帳變重算，而不是從事件累加：

- **重算一天。** worker 從帳變重新計算某一天，並在同一個 transaction 中取代那天的報表列。跑兩次結果相同，所以重試或多個副本同時運作都沒有問題。transaction 一開始先鎖住 `report_days` 中那天的列（`SELECT ... FOR UPDATE`，不存在時先以 `open` 新增），因此兩個副本不會同時重算同一天。和具名鎖不同，列鎖隨 transaction 釋放，也不需要獨占一條連線。
- **執行時機。** 啟動時一次，之後每 `PLATFORM_REPORT_INTERVAL`（預設 5 分鐘）重算今天與昨天，讓午夜前後寫入的帳變歸到正確的日子。因此報表中今天的數字最多延遲 5 分鐘。即時的畫面是儀表板（[04-admin-service.zh-TW.md](04-admin-service.zh-TW.md#即時監控)），但它是從事件計算，數字可能略有出入。
- **關帳日。** 一天結束一小時後（`PLATFORM_REPORT_CLOSE_AFTER`），下一次重算會在 `report_days` 把它標為 `closed`。worker 不再重算已關帳的日子，因此過去的帳不會再變。
- **補算。** 整套服務可能停好幾天，本機 demo 很常這樣。因此每次執行也會重算並關帳所有比昨天早、仍是 `open` 的日子，以及 `report_days` 最後一天到昨天之間缺少的日子。一天一定在它結束之後重算過，才會關帳。
- **第一次執行。** `report_days` 還沒有資料時，worker 從最早一筆帳變的那天開始（帳變為空則從今天），逐日建立。
- **重算一段期間。** `RebuildReport {from, to}` 連已關帳的日子也會重算，用於修正錯誤或還原資料之後，或不想等下一輪就要看今天的數字。晚於今天的日子會被拒絕。重算已關帳的日子會在日誌寫下新舊總額。
- **帳變帶遊戲代碼。** 帳變有 `game_code` 欄位（沒有所屬局的帳變為空），每筆局的帳變都會寫入。較早的帳變由 migration 從 `ref_id`（`{game}:{round_id}`）補上，因此計算金額不需要 join `rounds`。局數從 `rounds` 依 `created_at`（有索引）計算。

4.6.4 階段會在遊戲目錄加入遊戲商。報表列保留 `game_code`，報表 API 也能依遊戲商分組：平台與各遊戲商的營收分成，就是依各遊戲商的 GGR 計算。

### 資料表（platform_db）

| 資料表 | 粒度與欄位 |
|---|---|
| `report_days` | `day`（PK）、`status`（`open` / `closed`）、`rebuilt_at`、`new_wallets`、當日總額（`bets`、`wins`、`rounds`、`players`，供快速核對） |
| `report_player_daily` | `day`、`user_id`、`game_code`：`bets`、`wins`、`rollbacks`（以帳變時間計）、`rounds`（當天開局）。三個鍵唯一；玩家當天有帳變或有局時才有這一列。遊戲總額與活躍玩家都由此表算出 |
| `report_wallet_daily` | `day`、`type`（每種帳變類型）：`entries`、`amount`。贈點、調整與入帳由此表算出 |

### 內部報表 API

給 admin 與 payment 使用：platform 的 gRPC `slotdemo.platform.v1.ReportService`（[proto](../app/backend/proto/slotdemo/platform/v1/report.proto)），需要內部 token。`from` 與 `to` 是報表日（`YYYY-MM-DD`，兩端都包含）；格式錯誤、前後顛倒或超過上限的期間回 `InvalidArgument`。7.5b 之前，同樣的呼叫也以 HTTP 在所列路徑提供。

| RPC（HTTP 路徑） | 回應 |
|---|---|
| `GetSummary`（`/internal/v1/reports/summary?from&to&group=day\|month\|year`） | 每期一列：`bets`、`wins`、`ggr`、`rtp`、`bonuses`、`ngr`、`adjustments`、`deposits`、`rounds`、`players`、`new_wallets`、`closed` |
| `GetGameFigures`（`/internal/v1/reports/games?from&to&group`） | 每個遊戲一列（4.6.4 之後也可按遊戲商），同樣的遊戲指標，加總整個範圍。`group`（`day`、`month` 或 `year`）是搭配的總表的分組，只決定範圍的上限 |
| `GetTopPlayers`（`/internal/v1/reports/players?from&to&sort=ggr\|bets\|wins&limit`） | 期間內的前幾名玩家：`user_id`、`bets`、`wins`、`ggr`、`rounds`。`limit` ≤ 100 |
| `ListDeposits`（`/internal/v1/reports/deposits?from&to&after&limit`） | 那些日子的 `deposit` 帳變，依帳變順序分頁：`{deposits: [{order_id, user_id, amount, ledger_id, created_at}], next_after}`。`limit` ≤ 1000（預設 500）；把 `next_after` 當作下一頁的 `after`，直到它為空（gRPC 為 0）。以帳變 ID 而非 offset 分頁，不會重複。已關帳的日子（結束後超過 `PLATFORM_REPORT_CLOSE_AFTER`）也不會漏掉。尚未關帳的日子，即使剛過午夜，仍可能漏掉在較大 ID 已被讀到之後才提交的帳變：ID 在 INSERT 時配發，不是在提交時。供 payment 對帳使用，對帳在一天關帳後才檢查那一天（讀隔天的資料只是為了配對跨午夜的紀錄） |
| `RebuildReport`（`POST /internal/v1/reports/rebuild`） | `{from, to}`：立即重算那些日子，包含已關帳的。回應每天的 `day`、`status` 與總額 |

`group` 預設 `day`，`sort` 預設 `ggr`，`limit` 預設 20。期間上限：按日 400 天、按月 36 個月、按年 10 年。

## payment：金流報表與對帳

### 金流報表

以相同方式從 `payment_orders` 重算：啟動時一次，之後每 `PAYMENT_REPORT_INTERVAL`（5 分鐘），使用同一個報表時區。payment 有自己的 `report_days`，關帳、補算漏掉的日子、從第一筆訂單那天開始，都和 platform 相同（日期邏輯共用 `pkg/reportday`）。訂單會在 TTL（30 分鐘）內逾時，所以一天關帳時，當天建立的每筆訂單都已有結果。

| 資料表 | 粒度與欄位 |
|---|---|
| `report_days` | `day`（PK）、`status`（`open` / `closed`）、`rebuilt_at`、當日總額（`created`、`paid`、`paid_amount`、`credited`、`credited_credits`） |
| `report_payment_daily` | `day`、`provider`、`pack_code`：`created`、`paid`、`paid_amount`、`credited`、`credited_credits`、`failed`、`expired`。建立、失敗與逾時的訂單歸入建立當天；付款數字歸入付款當天；入帳數字歸入入帳當天 |

### 對帳

金錢跨越的兩道邊界都會核對：

| 批次 | 比對 | 鍵 | 找出的差異 |
|---|---|---|---|
| `provider` | 金流商已付款的交易對我方已付款的訂單 | 交易編號 | `not_paid_here`：金流商已扣款，我方沒有已付款的訂單（回呼遺失，或金額錯誤）；`not_on_statement`：我方已付款，對帳單上沒有；`amount_differs`：金額不同 |
| `platform` | 我方 `credited` 訂單對 platform 的入帳 | 訂單 ID | `no_deposit`：我方已入帳，platform 沒有入帳；`no_credited_order`：有入帳卻沒有已入帳的訂單；`credits_differ`：點數不同；`not_credited`：付款一小時後仍是 `paid` 的訂單 |

- **跨午夜配對。** 一筆付款很容易跨過午夜：platform 在 23:59:59.95 寫入入帳，payment 在 00:00:00.1 把訂單標為已入帳。因此兩邊的紀錄以鍵配對，而不是以日期：
  - 對 D 日的批次取兩邊在 D 日的紀錄，並在另一邊的 D−1 到 D+1 中尋找同一個鍵。
  - 在相鄰日子找到的紀錄算配對成功，不是差異。每一對只檢查一次，由兩者中較早那天的批次負責。
  - 金流商的扣款時間與我方的 `paid_at`、我方的 `credited_at` 與入帳時間，都以同樣方式配對。
- **金流商對帳單。** `Provider` 介面有 `Statement(ctx, from, to) ([]StatementLine, error)`：一段時間內的交易，每筆含交易編號、訂單 ID、金額、狀態與時間。批次取 D−1 到 D+1，比對其中已付款的交易。
  - 真實金流商每天提供結算檔。
  - mock 金流商依自己的紀錄 `mock_trades`（付款頁扣款時寫入）回答，而不是依我方訂單，讓兩邊互相獨立。它的對帳單 API 與訂單查詢一樣需要簽章。
- **platform 入帳。** 批次分頁讀取 platform 在 D−1 到 D+1 的入帳（`ListDeposits`）。批次開始時 platform 已關帳 D 日，所以 D 日的資料是完整的。
- **刻意製造差異。** 為了讓對帳有東西可找，mock 付款頁多了兩個按鈕（[03-payment.zh-TW.md](03-payment.zh-TW.md#向金流商查詢確認)）：
  - **付款但遺失回呼**：已扣款，但沒有回呼。訂單維持 pending，直到 TTL（30 分鐘）後逾時處理查詢金流商，才付款並入帳。在這之間的批次會回報 `not_paid_here`，下一次批次則把它標為已消除。
  - **付款金額錯誤**：比價格多扣 1。回呼被拒絕，訂單逾時。批次會持續回報 `not_paid_here`，直到管理員處理。
- **執行時機。** 每天在 `PAYMENT_RECON_AT`（預設報表時區 01:30）對前一天執行兩種批次。它不可早於兩個服務都關帳那天的時間（`PAYMENT_REPORT_CLOSE_AFTER`、`PLATFORM_REPORT_CLOSE_AFTER`，1 小時），payment 啟動時會檢查。payment 停機期間漏掉的日子，恢復後從最後一次完成的排程批次的隔天開始補上；新部署只從最近一個該執行的日子開始，不會對整個過去對帳。失敗的排程批次 10 分鐘後重試，之後的日子會等它完成，所以不會漏掉任何一天。管理員也可以對今天以前的任何一天啟動批次，次數不限。
- **一次只跑一個。** 某天某種批次在完成前持有唯一的 `running_key`，所以第二個會得到 `409`。程序停止而留在執行中的批次，超過 `PAYMENT_RECON_TIMEOUT`（5 分鐘）兩倍後，會由下一次啟動標為失敗。
- **差異跨批次保留。** 每個差異依日期、種類、差異類型與鍵（交易編號或訂單 ID）存成一列，四者唯一；批次更新找到的列，而不是新增：
  - 未處理時再次找到：維持未處理，更新為最新的值與批次。
  - 已處理後再次找到：維持已處理。修正通常不會消除差異本身（人工補點不會讓逾時的訂單變成已付款），因此財務不必處理兩次，也不會補點兩次。
  - 未處理時不再找到：批次把它標為 `cleared`，例如延遲的回呼終於讓訂單入帳。之後再次找到時會重新開啟。
  - 失敗的批次不會改動任何差異。
- **處理。** 差異維持未處理，直到管理員填寫備註處理；已處理或已消除的差異不能再處理。修正本身透過現有工具，例如扣款沒進到錢包時在 platform 人工補點。退款與爭議款不在範圍內。

| 資料表（payment_db） | 欄位 |
|---|---|
| `recon_runs` | `id`、`day`、`kind`（`provider` / `platform`）、`status`（`running` / `done` / `failed`）、`matched`、`issues`、`cleared`、`started_by`（`schedule` 或管理員）、`running_key`（唯一，僅執行中）、`error`、`started_at`、`finished_at` |
| `recon_items` | `id`、`day`、`kind`、`issue`、`item_key`、`order_id`、`trade_no`、`ours`（JSON）、`theirs`（JSON）、`status`（`open` / `resolved` / `cleared`）、`first_run_id`、`last_run_id`、`resolved_by`、`resolved_at`、`note`。`day`、`kind`、`issue`、`item_key` 唯一 |
| `mock_trades` | mock 金流商自己的紀錄：`order_id`、`trade_no`、`amount`、`status`、`created_at`（扣款時間） |

### 內部 API

只給 admin 使用：gRPC package `slotdemo.payment.v1`（[proto/slotdemo/payment/v1](../app/backend/proto/slotdemo/payment/v1)），需要內部 token。日期是報表日（`YYYY-MM-DD`）；格式錯誤、前後顛倒或超過上限的期間回 `InvalidArgument`。

| Service | RPC | 回應 |
|---|---|---|
| `ReportService` | `GetPaymentReport` | `{from, to, group, by_pack}`：每期一列（每期都列出），訂單 `created`、`paid`、`credited`、`failed`、`expired`、`paid_amount`（TWD）、`credited_credits`（分）、`closed`。帶 `by_pack` 時每期每個賣出的方案一列。期間上限與 platform 報表 API 相同 |
| | `RebuildReport` | `{from, to}`：立即重算那些日子，包含已關帳的；回應每天的 `day`、`status` 與總額 |
| `OrderService` | `ListOrders` | 所有訂單，可依 `id`、`user_id`、`status`、`from`、`to` 篩選（admin 的訂單列表） |
| `ReconciliationService` | `ListRuns` | `{from, to, kind, page}`：批次，由新到舊 |
| | `StartRun` | `{day, kind, operator}`：啟動批次。回應執行中（`RUNNING`）的批次，它在背景繼續執行。該天該種類有批次執行中時回 `FailedPrecondition`（`Conflict`） |
| | `GetRun` | 單一批次，用來追蹤到 `DONE` 或 `FAILED`；`NotFound` |
| | `ListItems` | `{run_id, status}`：該批次的日期與種類目前的差異，各帶 `ours_json` 與 `theirs_json`（兩邊各自的紀錄，沒有則為空字串） |
| | `ResolveItem` | `{id, note, operator}`：處理未處理的差異；不是未處理時回 `FailedPrecondition`（`Conflict`） |

## admin：財務頁面

admin 呼叫這兩組報表 API，除了稽核日誌之外什麼都不存。它顯示的數字永遠是各服務的數字。

| 頁面 | 內容 |
|---|---|
| 營收 | 期間選擇（日、月或年，以及範圍）；下注、派彩、GGR、RTP、贈點、NGR 與活躍玩家的數字卡；趨勢圖；按遊戲的表格（4.6.4 之後可按遊戲商）；未關帳的日子標示「仍可能變動」；CSV 匯出 |
| 玩家排行 | 期間，依 GGR、下注或派彩排序；每列可開啟會員詳情 |
| 金流 | 依期間與方案列出入金、發出的點數、已付款、失敗與逾期訂單；CSV 匯出 |
| 對帳 | 依日期與種類列出批次及相符與差異筆數；並排顯示批次的差異（我方與對方）；啟動對帳；填寫備註處理差異 |

- **數字卡。** 期間的數字是各期間數字的加總。活躍玩家無法相加（玩了兩天的玩家仍是一位），因此跨多個期間時，數字卡顯示單一期間的最大值。
- **仍可能變動。** 有日子尚未關帳的期間會加上標示；它的數字會在下一次報表計算時更新（每 5 分鐘）。
- **CSV。** UTF-8 並帶 BOM，試算表才會正確讀取。點數以小數表示（`1500.00`），金額為整數 TWD。以 `=`、`+`、`-` 或 `@` 開頭的文字欄位（例如暱稱）會在前面加上 `'`，試算表不會把它當公式執行。匯出會在檔案送出之前寫入稽核日誌（`report.export`，目標為報表名稱，並記錄期間與列數）。
- **從這裡啟動的對帳** 在 payment 中執行；頁面每秒追蹤，直到完成或失敗。它以 `recon.start` 寫入稽核日誌（目標 `recon_run`）。處理差異是 `recon.resolve`（目標 `recon_item`，備註即原因）。payment 在自己的紀錄中保存啟動者與處理者（`admin:<id>`），所以即使回應在途中遺失，紀錄仍在 payment；再處理一次會得到 `409`。

### 角色

在 [04-admin-service.zh-TW.md](04-admin-service.zh-TW.md#角色rbac) 的三種角色之外新增 **finance**（該表也列出了它）。它的贈點上限與 operator 的調整上限相同，更大的贈點需要 super admin：

| 權限 | super_admin | finance | operator | viewer |
|---|:-:|:-:|:-:|:-:|
| 營收、玩家排行與金流報表，CSV 匯出（`reports.view`） | ✓ | ✓ | | |
| 對帳：檢視、啟動、處理差異（`recon.manage`） | ✓ | ✓ | | |
| 發放贈點（單筆 ≤ 100,000 點，`wallet.bonus`；operator 的 `wallet.adjust` 也能發） | ✓ | ✓ | ✓ | |
| 發放贈點（不限額） | ✓ | | | |
| 即時儀表板（今天，來自事件） | ✓ | ✓ | ✓ | ✓ |
| 會員、下注、錢包與訂單，與現在相同 | ✓ | ✓（檢視） | ✓ | ✓（檢視） |

finance 不做更正：它的調整表單只有贈點，admin 也會拒絕它的更正（`403`）。啟動對帳、處理差異、發放贈點以及每次 CSV 匯出都寫入 `audit_logs`。

### Admin API（前綴 `/api/admin/v1`）

| 方法 | 路徑 |
|---|---|
| GET | `/reports/revenue`、`/reports/games`、`/reports/players`、`/reports/payments`（皆可加 `?format=csv`） |
| GET | `/reconciliations?from&to&kind&page&size`、`/reconciliations/:id`、`/reconciliations/:id/items?status` |
| POST | `/reconciliations` `{day, kind}`、`/reconciliations/items/:id/resolve` `{note}` |

## 實際玩玩看

1. 在平台網站註冊，透過 mock 付款頁儲值幾個方案，然後遊玩。
2. 以首位超級管理員或 finance 角色的管理員登入 admin，打開營收頁：今天的下注、派彩與 GGR 會在 5 分鐘內出現，入帳也與買的方案相符。
3. 用 **付款但遺失回呼** 與 **付款金額錯誤** 各付一筆訂單，再為今天啟動金流商對帳：它會列出兩筆沒進到錢包的扣款。半小時後逾時處理會讓第一筆入帳，下一次對帳就把它標為已消除。第二筆則退款或補點（更正），並填寫備註處理。

## 測試

- **platform：** 以手工建立的帳變對指標做單元測試：
  - 退回、免費遊戲、跨午夜的局、贈點與更正、報表時區。
  - 重算兩次得到相同的列。
  - worker 不動已關帳的日子，重算一段期間會改。
  - worker 停止超過一天後，下一次執行會重算並關帳中間的日子。
  - 某天唯一的帳變是前一天開局的派彩的玩家，那天不算活躍。
- **payment：** 在 MySQL 上的單元測試：
  - 金流報表按日、按月與按方案，含跨午夜付款與入帳的訂單；已關帳的日子不變；停機後補算。
  - 用自訂的對帳單與自訂的 platform 入帳測試對帳：每種差異一個案例、跨午夜的付款算配對且只算一次、已處理的差異維持已處理、差異消除後又重新開啟、失敗的批次不改動任何東西、同一天同種類一次只跑一個、停滯的批次、排程該跑的日子。
  - 共用的日期邏輯（`pkg/reportday`）：時區中的日期、關帳、該重算的日子、期間。
- **e2e：**
  - 在整套環境中遊玩並支付訂單，重算今天，核對總表與帳變及訂單一致。
  - mock 付款頁的兩個按鈕會產生預期的對帳差異；處理過的差異維持已處理；已入帳的訂單與入帳配對成功。
- **admin：**
  - 單元測試：角色與權限；CSV 的值（小數、看起來像公式的文字會加引號）。
  - e2e：viewer 與 operator 呼叫任何報表與對帳都得到 `403`；finance 可在上限內發放贈點，但不能更正；按日與按月的報表、帶會員 email 的玩家排行、按方案的金流報表；CSV 檔與其稽核紀錄；從 admin 啟動對帳並追蹤到完成，`pay_wrong` 的扣款只能處理一次（第二次是 `409`），每一步都在稽核日誌中。
- **admin web：**
  - 單元測試：依角色顯示的選單與頁面；營收數字卡；帶 token 下載 CSV；追蹤批次到完成；填備註處理差異；已在執行的批次；finance 只有贈點的表單。
  - UI（Playwright）：在整套環境中玩一局並產生一筆錯誤扣款；營收頁（今天仍可能變動、遊戲、CSV 檔、按月）、玩家排行、按方案的金流；從頁面啟動今天的金流商對帳，並處理那筆錯誤扣款。

## 不在這個階段

- 真實金流商、退款與拒付。
- 提領與玩家兌現，以及相關的對帳。
- 稅、發票，以及與遊戲商的營收分成請款（它會用到的各遊戲商 GGR 已有報表）。
- 資料倉儲或 BI 工具：每日資料表夠小，可以直接提供查詢。
