# 12 帳務與報表（5 階段）

[English](12-accounting.md) | 繁體中文

> **5 階段。** platform 的遊戲報表（5.3）已實作；payment 的金流報表與對帳（5.4）、admin 的財務頁面（5.5）仍在規劃。儲值維持模擬：唯一的金流商是 `mock`，因此任何人都能儲值遊玩而不必真的付錢（[03-payment.zh-TW.md](03-payment.zh-TW.md)）。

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
    pr -- "/internal/v1/reports/*" --> admin["admin"]
    payr -- "/internal/v1/reports/*" --> admin
    recon -- "/internal/v1/reconciliations*" --> admin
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
- **重算一段期間。** `POST /internal/v1/reports/rebuild {from, to}` 連已關帳的日子也會重算，用於修正錯誤或還原資料之後，或不想等下一輪就要看今天的數字。晚於今天的日子會被拒絕。重算已關帳的日子會在日誌寫下新舊總額。
- **帳變帶遊戲代碼。** 帳變有 `game_code` 欄位（沒有所屬局的帳變為空），每筆局的帳變都會寫入。較早的帳變由 migration 從 `ref_id`（`{game}:{round_id}`）補上，因此計算金額不需要 join `rounds`。局數從 `rounds` 依 `created_at`（有索引）計算。

4.6.4 階段會在遊戲目錄加入遊戲商。報表列保留 `game_code`，報表 API 也能依遊戲商分組：平台與各遊戲商的營收分成，就是依各遊戲商的 GGR 計算。

### 資料表（platform_db）

| 資料表 | 粒度與欄位 |
|---|---|
| `report_days` | `day`（PK）、`status`（`open` / `closed`）、`rebuilt_at`、`new_wallets`、當日總額（`bets`、`wins`、`rounds`、`players`，供快速核對） |
| `report_player_daily` | `day`、`user_id`、`game_code`：`bets`、`wins`、`rollbacks`（以帳變時間計）、`rounds`（當天開局）。三個鍵唯一；玩家當天有帳變或有局時才有這一列。遊戲總額與活躍玩家都由此表算出 |
| `report_wallet_daily` | `day`、`type`（每種帳變類型）：`entries`、`amount`。贈點、調整與入帳由此表算出 |

### 內部報表 API

只給 admin 使用（`X-Internal-Token`）。`from` 與 `to` 是報表日（`YYYY-MM-DD`，兩端都包含）。

| 方法 | 路徑 | 回應 |
|---|---|---|
| GET | `/internal/v1/reports/summary?from&to&group=day\|month\|year` | 每期一列：`bets`、`wins`、`ggr`、`rtp`、`bonuses`、`ngr`、`adjustments`、`deposits`、`rounds`、`players`、`new_wallets`、`closed` |
| GET | `/internal/v1/reports/games?from&to` | 每個遊戲一列（4.6.4 之後也可按遊戲商），同樣的遊戲指標 |
| GET | `/internal/v1/reports/players?from&to&sort=ggr\|bets\|wins&limit` | 期間內的前幾名玩家：`user_id`、`bets`、`wins`、`ggr`、`rounds`。`limit` ≤ 100 |
| GET | `/internal/v1/reports/deposits?from&to&after&limit` | 那些日子的 `deposit` 帳變，依帳變順序分頁：`{deposits: [{order_id, user_id, amount, ledger_id, created_at}], next_after}`。`limit` ≤ 1000（預設 500）；把 `next_after` 當作下一頁的 `after`，直到它為空。以帳變 ID 而非 offset 分頁，不會重複。已關帳的日子（結束後超過 `PLATFORM_REPORT_CLOSE_AFTER`）也不會漏掉。尚未關帳的日子，即使剛過午夜，仍可能漏掉在較大 ID 已被讀到之後才提交的帳變：ID 在 INSERT 時配發，不是在提交時。供對帳使用，對帳在一天關帳後才檢查那一天（讀隔天的資料只是為了配對跨午夜的紀錄） |
| POST | `/internal/v1/reports/rebuild` | `{from, to}`：立即重算那些日子，包含已關帳的。回應每天的 `day`、`status` 與總額 |

`group` 預設 `day`，`sort` 預設 `ggr`，`limit` 預設 20。期間上限：按日 400 天、按月 36 個月、按年 10 年。

## payment：金流報表與對帳

### 金流報表

以同樣方式從 `payment_orders` 重算，每 `PAYMENT_REPORT_INTERVAL`（5 分鐘）重算今天與昨天，使用相同的報表時區。payment 有自己的 `report_days`，關帳與補算的方式相同。

| 資料表 | 粒度與欄位 |
|---|---|
| `report_payment_daily` | `day`、`provider`、`pack_code`：`created`、`paid`、`paid_amount`、`credited`、`credited_credits`、`failed`、`expired`。建立數歸入建立當日；付款相關數字歸入付款當日 |

### 對帳

錢經過的兩道邊界都要核對：

| 批次 | 比對 | 鍵 | 找出的差異 |
|---|---|---|---|
| `provider` | 金流商的每日對帳單與我方訂單 | `provider_trade_no` | 金流商已扣款但我方不是 `paid`（回呼遺失或被拒）；我方 `paid` 但對帳單上沒有；金額不同 |
| `platform` | 我方 `credited` 的訂單與 platform 當日的入帳 | `order_id` | 我方已入帳但沒有入帳帳變；有入帳帳變卻沒有對應的已入帳訂單；點數不同；付款一小時後仍是 `paid`（未入帳）的訂單 |

- **跨午夜的比對。** 一筆付款很容易跨過午夜：platform 在 23:59:59.95 寫入入帳帳變，payment 在 00:00:00.1 才把訂單標為已入帳。因此兩邊的紀錄以鍵比對，而不是以日期：
  - D 日的批次取兩邊 D 日的紀錄，再到另一邊的 D−1 至 D+1 查每個鍵。
  - 在相鄰日找到的紀錄算相符，不算差異。每一對只在兩者中較早那天的批次檢查一次。
  - 01:30 時 D+1 只有最初幾分鐘的資料，對一筆只需幾秒的付款已經足夠。
  - 金流商的 `charged_at` 與我方的 `paid_at` 也以同樣方式比對。
- **金流商對帳單。** `Provider` 介面新增 `Statement(ctx, day) ([]StatementLine, error)`；一個批次取 D−1、D 與 D+1 的對帳單。每一行有交易編號、訂單 ID、金額、狀態與時間。
  - 真實的金流商每天會提供清算檔。
  - mock 金流商從自己的紀錄產生對帳單：它的付款頁扣款時寫入 `mock_charges` 資料表，而不是讀我方的訂單。這樣兩邊的資料才互相獨立。
- **刻意製造差異。** 為了讓對帳有東西可找，mock 付款頁多兩個按鈕：
  - **付款但遺失回呼**：已扣款，但不會收到回呼，訂單最後逾期。
  - **付款金額錯誤**：回呼帶著不同的金額，會被拒絕。
  - 兩者都會顯示為「金流商已扣款，我方未付款」。
- **執行時機。** 每天 `PAYMENT_RECON_AT`（預設報表時區 01:30）核對前一天。payment 停機時錯過的日子，在 payment 恢復後補跑排程批次。admin 也能為任一天啟動對帳，次數不限。
- **差異獨立於批次。** 每個日期、種類、差異類型與鍵（`trade_no` 或 `order_id`）只有一筆差異，四者唯一。批次更新它找到的那一筆，而不是新增：
  - 再次找到且尚未處理：維持未處理，更新為最新的值與批次。
  - 再次找到但已處理：維持已處理。修正通常不會讓差異消失（手動補點不會讓逾期的訂單變成已付款），因此 finance 不必重複處理，也不會重複補點。
  - 未處理但這次沒找到：批次將它關閉為 `cleared`，例如遲到的回呼終於讓訂單入帳。
- **處理。** 差異在 admin 填寫備註並標為已處理之前，都保持未處理。實際的修正透過既有工具完成，例如在 platform 為沒進到錢包的扣款手動加點。退款與拒付不在範圍內。

| 資料表（payment_db） | 欄位 |
|---|---|
| `recon_runs` | `id`、`day`、`kind`（`provider` / `platform`）、`status`（`running` / `done` / `failed`）、`matched`、`issues`、`started_by`（`schedule` 或 admin）、`started_at`、`finished_at` |
| `recon_items` | `id`、`day`、`kind`、`issue`、`key`、`order_id`、`trade_no`、`ours`（JSON）、`theirs`（JSON）、`status`（`open` / `resolved` / `cleared`）、`first_run_id`、`last_run_id`、`resolved_by`、`resolved_at`、`note`。`day`、`kind`、`issue`、`key` 唯一 |
| `mock_charges` | mock 金流商自己的紀錄：`trade_no`、`order_id`、`amount`、`status`、`charged_at` |

### 內部 API

| 方法 | 路徑 | 回應 |
|---|---|---|
| GET | `/internal/v1/reports/payments?from&to&group=day\|month\|year` | 每期：建立、已付款、已入帳、失敗、逾期訂單數，`paid_amount`、`credited_credits`。加 `by=pack` 可按方案 |
| GET | `/internal/v1/orders` | 所有訂單，可依 `user_id`、`status`、`from`、`to` 篩選（admin 的訂單列表，原本已規劃） |
| GET | `/internal/v1/reconciliations?from&to&kind` | 對帳批次，新的在前 |
| POST | `/internal/v1/reconciliations` | `{day, kind, operator}`：啟動一次對帳；同一天同種類正在執行時回 `409` |
| GET | `/internal/v1/reconciliations/:id/items?status` | 該批次找到或關閉的差異 |
| POST | `/internal/v1/reconciliations/items/:id/resolve` | `{note, operator}`：標記差異已處理 |

## admin：財務頁面

admin 呼叫這兩組報表 API，除了稽核日誌之外什麼都不存。它顯示的數字永遠是各服務的數字。

| 頁面 | 內容 |
|---|---|
| 營收 | 期間選擇（日、月或年，以及範圍）；下注、派彩、GGR、RTP、贈點、NGR 與活躍玩家的數字卡；趨勢圖；按遊戲的表格（4.6.4 之後可按遊戲商）；未關帳的日子標示「仍可能變動」；CSV 匯出 |
| 玩家排行 | 期間，依 GGR、下注或派彩排序；每列可開啟會員詳情 |
| 金流 | 依期間與方案列出入金、發出的點數、已付款、失敗與逾期訂單；CSV 匯出 |
| 對帳 | 依日期與種類列出批次及相符與差異筆數；並排顯示批次的差異（我方與對方）；啟動對帳；填寫備註處理差異 |

### 角色

在 [04-admin-service.zh-TW.md](04-admin-service.zh-TW.md#角色rbac) 的三種角色之外新增 **finance**（該表也列出了它）。它的贈點上限與 operator 的調整上限相同，更大的贈點需要 super admin：

| 權限 | super_admin | finance | operator | viewer |
|---|:-:|:-:|:-:|:-:|
| 營收、玩家排行與金流報表，CSV 匯出 | ✓ | ✓ | | |
| 對帳：檢視、啟動、處理差異 | ✓ | ✓ | | |
| 發放贈點（單筆 ≤ 100,000 點） | ✓ | ✓ | | |
| 發放贈點（不限額） | ✓ | | | |
| 即時儀表板（今天，來自事件） | ✓ | ✓ | ✓ | ✓ |
| 會員、下注、錢包與訂單，與現在相同 | ✓ | ✓（檢視） | ✓ | ✓（檢視） |

啟動對帳、處理差異、發放贈點以及每次 CSV 匯出都寫入 `audit_logs`。

### Admin API（前綴 `/api/admin/v1`）

| 方法 | 路徑 |
|---|---|
| GET | `/reports/revenue`、`/reports/games`、`/reports/players`、`/reports/payments`（皆可加 `?format=csv`） |
| GET | `/reconciliations`、`/reconciliations/:id/items` |
| POST | `/reconciliations`、`/reconciliations/items/:id/resolve` |

## 實際玩玩看

1. 在平台網站註冊，透過 mock 付款頁儲值幾個方案，然後遊玩。
2. 打開 admin 的營收頁：今天的下注、派彩與 GGR 會在 5 分鐘內出現，入帳也與買的方案相符。
3. 用 **付款但遺失回呼** 付一筆訂單，再為今天啟動金流商對帳：它會列出沒進到錢包的那筆扣款。以更正的方式補點，並填寫備註處理這筆差異。

## 測試

- **platform：** 以手工建立的帳變對指標做單元測試：
  - 退回、免費遊戲、跨午夜的局、贈點與更正、報表時區。
  - 重算兩次得到相同的列。
  - worker 不動已關帳的日子，重算一段期間會改。
  - worker 停止超過一天後，下一次執行會重算並關帳中間的日子。
  - 某天唯一的帳變是前一天開局的派彩的玩家，那天不算活躍。
- **payment：** 用自訂的對帳單與自訂的 platform 入帳測試對帳，每種差異一個案例，加上跨午夜但不算差異的付款，以及已處理的差異在下一次批次仍維持已處理；以及從 `mock_charges` 產生的 mock 對帳單。
- **e2e：**
  - 在整套環境中遊玩並支付訂單，重算今天，核對總表與帳變及訂單一致。
  - mock 付款頁的兩個按鈕會產生預期的對帳差異。
- **admin：** 財務頁面與角色檢查（viewer 呼叫任何報表都得到 `403`）。

## 不在這個階段

- 真實金流商、退款與拒付。
- 提領與玩家兌現，以及相關的對帳。
- 稅、發票，以及與遊戲商的營收分成請款（它會用到的各遊戲商 GGR 已有報表）。
- 資料倉儲或 BI 工具：每日資料表夠小，可以直接提供查詢。
