# 03 payment 服務（虛擬點數儲值）

[English](03-payment.md) | 繁體中文

> 本專案**不處理真實金錢**。金流商以介面抽象，目前只實作 `mock` provider，流程比照業界金流（建立訂單 → 跳轉付款頁 → 非同步回呼 → 驗簽 → 冪等入帳），日後可新增其他 provider 的沙箱實作。

**payment 服務**（port 8086，資料庫 `payment_db`）負責儲值訂單，並與金流商溝通。它不擁有錢包：platform 是錢包唯一的寫入者，所以已付款的訂單要透過 platform 的內部入帳 API 加點（4.5.2 之前是 game）。這個呼叫跨服務，無法和訂單共用同一個交易，因此訂單會先記錄付款結果，再重試入帳直到 platform 確認為止。platform 的入帳以訂單 ID 冪等，重試不會重複加點。

## 儲值方案

由設定檔提供，例如：

| 方案 | 價格（模擬 TWD） | 獲得點數 |
|---|---|---|
| `pack_100` | 100 | 1,000 |
| `pack_500` | 500 | 5,500 |
| `pack_1000` | 1,000 | 12,000 |

## 訂單狀態

```mermaid
stateDiagram-v2
    [*] --> pending: POST /orders
    pending --> paid: 回呼經查詢確認
    pending --> failed: 回呼經查詢確認
    pending --> paid: 逾時前查詢發現已付款
    pending --> expired: 30 分鐘未付款，金流商也沒有扣款
    expired --> paid: 查詢確認逾時後才付款
    paid --> credited: platform 入帳成功
    paid --> paid: 連不上 platform，依 backoff 重試
    credited --> [*]
    failed --> [*]
    expired --> [*]
```

只有 `pending` 訂單會處理回呼；其他狀態的回呼一律確認收到，但不改變任何資料。

## 流程

```mermaid
sequenceDiagram
    participant C as Cocos Client
    participant Pay as payment
    participant P as Mock 付款頁（payment 提供）
    participant G as platform
    C->>Pay: POST /api/payment/v1/orders {pack}
    Pay->>Pay: 鎖定 deposit_limits、檢查上限、建立 payment_orders（pending）
    Pay-->>C: {id, pay_url}
    C->>P: window.open(pay_url)
    P->>P: 顯示訂單、[付款成功] [付款失敗]
    P->>Pay: POST /mock/notify（模擬金流商回呼，HMAC 簽章）
    Pay->>Pay: 驗證簽章與金額
    Pay->>P: POST /mock/query {order_id, nonce, sig}（主動向金流商查詢）
    P-->>Pay: {order_id, nonce, status, amount, trade_no, sig}
    Pay->>Pay: 查詢結果必須與回呼一致
    rect rgba(128, 128, 128, 0.12)
        Note over Pay: 同一個交易
        Pay->>Pay: 訂單 FOR UPDATE，pending → paid，設定 next_credit_at 租約
    end
    Pay->>G: gRPC WalletService.Deposit（以 payment:{order_id} 冪等）
    alt platform 入帳成功
        G-->>Pay: 200 帳變紀錄
        Pay->>Pay: paid → credited
        G-->>C: WS BalanceUpdate（reason deposit）
    else 連不上 platform 或逾時
        Pay->>Pay: 維持 paid，credit_attempts + 1，next_credit_at = now + backoff
        Note over Pay,G: payment-credit-worker 重試直到 platform 回應
    end
    Pay-->>P: 1|OK（兩種情況都一樣）
    opt 輪詢備援
        C->>Pay: GET /api/payment/v1/orders/:id
    end
```

訂單一記錄為 `paid` 就確認收到回呼。入帳是 payment 服務自己的責任，金流商不需要因為 platform 停機而重送。

## 向金流商查詢確認

簽章正確只能證明回呼是用我方的金鑰簽的。pending 訂單要改變狀態前，payment 還會**主動向金流商查詢**這筆訂單（如同業界金流的訂單查詢 API），只依金流商的回答行動：

| 要點 | 做法 |
|---|---|
| 查詢 | `Provider.Query(order)` 送出帶新 nonce 的簽章請求；回應必須有簽章，並回帶訂單編號與 nonce，無法重放，也無法拿別筆訂單的回應冒充 |
| 回呼確認 | 金流商回報的狀態、金額、交易編號都必須與回呼相同，訂單才會結算為 paid 或 failed |
| 回呼未被確認 | 記錄警告（"callback not confirmed by the provider"），回 400 `0|InvalidRequest`；訂單維持 pending |
| 無法查詢金流商 | 回 503 `0|ProviderUnavailable`（上限 `queryTimeout`）。金流商會重送回呼，逾時處理時也會再查一次 |
| 逾時 | `payment-expiry-worker` 在讓訂單逾時前先查詢金流商：已付款或已失敗的扣款照回呼到達的方式結算（回呼遺失玩家仍會入帳）；金流商沒有扣款的訂單會逾時；金流商扣了另一個金額的訂單也會逾時，因為這種扣款永遠無法結算訂單，留給金流商對帳處理。查不到時留待下一輪 |
| 逾時後付款 | `expired` 訂單的回呼也會查詢。若金流商確認已付款（玩家剛好在訂單逾時時付款），訂單照樣標記為已付款並入帳，同時記錄警告：錢已經扣了。失敗或未確認的回呼則維持 expired |
| 已結束的訂單 | 已付款、已入帳、已失敗的訂單收到回呼時直接確認收到，不查詢 |
| 付款期限 | 金流商不得在 `orderTTL` 之後收款，否則逾時處理查到「沒有扣款」之後仍可能出現扣款。mock 金流商的付款期限就是 `orderTTL`：訂單不再是 pending 或超過期限時，付款頁不顯示按鈕，舊頁面送出的［付款］也會被拒絕。若逾時後的扣款連回呼也遺失，由金流商對帳找出 |

mock 金流商在 payment 內扮演金流商那一端：付款頁的［付款］／［失敗］先把扣款記在 `mock_trades`（以第一次決定為準），再送出簽章回呼；它的查詢與對帳單 API 依這張表回答。另有兩個按鈕會刻意製造不一致，讓對帳有東西可找：

- **付款但遺失回呼**：扣款但不送回呼。訂單維持 `pending`，直到逾時處理查詢金流商後才付款並入帳。在這之間執行的金流商對帳會回報這筆扣款，下一次對帳則把問題標為已消除（cleared）。
- **付款金額錯誤**：比價格多扣 1；回呼因金額不符被拒絕，訂單最後逾時。對帳會持續回報這筆扣款，直到管理員處理。

決定之後，付款頁不再顯示按鈕，改為顯示金流商那端的狀態與金額。

## 入帳與重試

| 要點 | 做法 |
|---|---|
| 同步嘗試 | 回呼的交易提交後，payment 立即呼叫 platform 一次；這個呼叫不受金流商請求的取消影響，時間上限為 `creditTimeout`（5 秒） |
| Credit worker | `payment-credit-worker` 每 `creditInterval`（2 秒）執行一次，以 `FOR UPDATE SKIP LOCKED` 取得最多 20 筆到期的 `paid` 訂單，並把 `next_credit_at` 設為租約時間，讓其他副本跳過 |
| 租約 | `2 × creditTimeout + 1 秒`，比一次呼叫長。回呼也會設定相同的租約，所以 worker 不會去處理回呼正在入帳的訂單 |
| Backoff | 第 n 次失敗後，下次嘗試等待 1 秒 · 2^(n-1)，最長 5 分鐘。`credit_attempts` 和 `credit_error`（最後一次錯誤，255 bytes）記錄在訂單上 |
| 結果保護 | 標記 `credited` 和記錄失敗都只在訂單仍為 `paid` 時生效，較晚的失敗不會蓋掉已入帳的訂單 |
| platform 端冪等 | key 為 `payment:{order_id}`。重送會回傳第一次的帳變，不會重複加點或推播；同一訂單但玩家或金額不同回 409 |
| platform 已入帳但這裡沒標記到 | worker 會重試，platform 回傳第一次的帳變，訂單隨即變成 `credited` |
| 逾時 | `payment-expiry-worker` 每分鐘取最多 50 筆超過 `orderTTL`（30 分鐘）仍為 `pending` 的訂單，逐筆查詢金流商後結算或標記為 `expired`（見上節） |

## 儲值上限

每筆儲值都計入滾動區間：最近 24 小時、7 天、30 天。`pending`、`paid`、`credited` 的訂單都算，玩家無法先開一堆訂單再付款；失敗與逾時的訂單不算。

| 要點 | 做法 |
|---|---|
| 平台上限 | `depositLimits`（預設 24 小時／7 天／30 天各 10,000／30,000／60,000 TWD），適用所有玩家 |
| 玩家自訂上限 | 玩家可替任一區間設定較低的上限（`PATCH /limits`，只變更送出的區間）。實際上限取兩者較低者；未設定即使用平台上限 |
| 調降 | 立即生效，並取消該區間待生效的變更 |
| 調高或取消 | 需等待 `limitIncreaseDelay`（24 小時）冷靜期。期間顯示為待生效並附生效時間，時間到後於下次讀取或下單時套用。每個區間各自計時：變更一個區間不會取消或延後其他區間的調高，再次送出相同的調高也會保留原本的生效時間。再送一次目前的值即可取消 |
| 驗證 | 必須介於 1 與該區間的平台上限之間，否則 400 |
| 拒絕 | 會超過任一區間的訂單回 409 `DepositLimitExceeded`，訊息指出區間、已用額度與上限 |
| 並行 | 建立訂單時鎖定玩家的 `deposit_limits` 列（`INSERT … ON DUPLICATE` 後 `SELECT … FOR UPDATE`），檢查與新增在同一個交易，並行的訂單無法同時鑽過上限 |

## 重點設計

| 要點 | 做法 |
|---|---|
| 簽章 | 回呼參數依 key 排序後以 HMAC-SHA256（provider secret）簽章；驗簽失敗直接拒絕 |
| 金流商確認 | 只有簽章的回呼不會讓訂單結算：金流商對查詢的回答必須與回呼一致（[見上](#向金流商查詢確認)） |
| 金額核對 | 回呼金額必須與訂單金額一致 |
| 不信任前端 | 客戶端「付款完成」只觸發查詢，只有伺服器端回呼能把訂單標記為已付款 |
| 付款頁連結 | `pay_url` 帶有 `t`（訂單編號的 HMAC）：少了它付款頁回 403，無法靠猜訂單編號替別人付款或讓訂單失敗 |
| 回呼回應 | 接受時回 `1|OK`（包含重複回呼，以及入帳尚未完成的情況）；簽章錯誤回 403、欄位錯誤、金額不符或金流商未確認的回呼回 400、訂單不存在回 404，無法查詢金流商回 503、內部錯誤回 500（這兩種金流商應稍後重試）；其他錯誤碼的 HTTP status 與玩家 API 相同。內容皆為 `0|<code>` |
| 服務邊界 | payment 有自己的資料庫和 DB 使用者，不會碰其他服務的資料庫；錢包只透過 platform 的內部 gRPC API（`slotdemo.platform.v1.WalletService`，帶內部 token）變動 |

## Provider 介面

```go
type Provider interface {
    Name() string
    // CreatePayment 回傳讓玩家跳轉的 URL
    CreatePayment(ctx context.Context, order *entity.PaymentOrder) (payURL string, err error)
    // ParseNotify 解析並驗證金流商回呼
    ParseNotify(r *http.Request) (*Notify, error)
    // AckBody 為接受回呼時回傳給金流商的內容
    AckBody() string
    // Query 向金流商查詢訂單：paid、failed 或 none
    Query(ctx context.Context, order *entity.PaymentOrder) (*Trade, error)
    // Statement 是金流商在 [from, to) 的交易紀錄，供對帳使用；
    // 真實金流商每天提供結算檔
    Statement(ctx context.Context, from, to time.Time) ([]StatementLine, error)
}
```

## API（前綴 `/api/payment/v1`）

| Method | Path | 說明 |
|---|---|---|
| GET | `/packs` | 儲值方案（需玩家 Token） |
| POST | `/orders` | 建立訂單，回 201 並附 `pay_url`（需玩家 Token） |
| GET | `/orders/:id` | 查詢訂單狀態；其他玩家的訂單回 404 |
| GET | `/orders` | 我的儲值紀錄，新的在前，分頁 |
| GET | `/limits` | 我的各區間儲值上限：平台上限、自訂上限、實際上限、已用、剩餘、待生效變更，以及冷靜期秒數 |
| PATCH | `/limits` | 變更自訂上限：`{daily, weekly, monthly}`，值為上限或 null（不設定）；省略的區間不變。空內容或其他欄位回 400 |
| GET | `/mock/checkout/:id?t=…` | Mock 付款頁（HTML），有［付款］／［失敗］按鈕，以及［付款但遺失回呼］／［付款金額錯誤］ |
| POST | `/mock/checkout/:id` | 付款頁的按鈕：由 mock 金流商簽章回呼，走與 `/mock/notify` 相同的驗證流程，完成後導回付款頁 |
| POST | `/mock/notify` | Mock 回呼（模擬金流商伺服器呼叫）；表單欄位 order_id、amount、status（success/fail）、trade_no、sig |
| POST | `/mock/query` | mock 金流商的訂單查詢（payment 會呼叫它）；簽章表單 order_id、nonce、sig，未簽章回 403。回應為簽章表單 order_id、nonce、status（paid/failed/none）、amount、trade_no。不限流 |
| POST | `/mock/statement` | mock 金流商的對帳單；簽章表單 from、to（RFC 3339，最多相隔 4 天）、nonce、sig，未簽章回 403。以 JSON 回應 `[from, to)` 的交易（`trade_no`、`order_id`、`amount`、`status`、`charged_at`），並在 `X-Mock-Signature` 對 nonce 與 body 簽章。不限流 |

### 內部 API

只給 admin 使用：gRPC package `slotdemo.payment.v1`（[proto/slotdemo/payment/v1](../app/backend/proto/slotdemo/payment/v1)），port 9090（`go run`：9086），需要內部 token。Gateway 不會路由到它，payment 也沒有 `/internal` HTTP 路由。慣例見 [07-protocol.zh-TW.md](07-protocol.zh-TW.md#內部-grpc-api)。

| Service | RPC | 說明 |
|---|---|---|
| `OrderService` | `ListOrders` | 所有玩家的訂單，由新到舊、分頁。篩選 `id`、`user_id`、`status`，以及 `from` / `to`（依建立時間 `[from, to)`）。每筆訂單另含 `user_id`、`provider_trade_no`、`credit_attempts`、`next_credit_at`、`credit_error` 與 `updated_at` |
| `ReportService`、`ReconciliationService` | | 金流報表與對帳（[12-accounting.zh-TW.md](12-accounting.zh-TW.md#內部-api)） |

訂單內容包含 `id`、`pack_code`、`amount`、`credits`、`status`、`provider`、`pay_url`（僅建立時）、`paid_at`、`credited_at`、`created_at`。方案與訂單的 credits 和其他金額一樣以「分」為單位；`price` / `amount` 為（模擬的）新台幣。建立訂單每位玩家每分鐘最多 10 次；mock 頁面每 IP 每分鐘 60 次。

## 設定

| 設定 | 環境變數 | 預設值 |
|---|---|---|
| `publicBaseURL` | `PAYMENT_PUBLIC_BASE_URL` | `http://localhost:8086`（瀏覽器開啟付款頁的位址） |
| `platformGrpcAddr` | `PLATFORM_GRPC_ADDR` | `platform:9090`（`go run`：`127.0.0.1:9087`） |
| `orderTTL` | `PAYMENT_ORDER_TTL` | `30m` |
| `creditInterval` | `PAYMENT_CREDIT_INTERVAL` | `2s` |
| `creditTimeout` | `PAYMENT_CREDIT_TIMEOUT` | `5s` |
| `mockSecretFile` | `PAYMENT_MOCK_SECRET_FILE` | `/secrets/payment-mock.key` |
| `mockAPIURL` | `PAYMENT_MOCK_API_URL` | `http://localhost:8080`（payment 呼叫 mock 金流商查詢 API 的位址，也就是自己） |
| `queryTimeout` | `PAYMENT_QUERY_TIMEOUT` | `5s` |
| `depositLimits.daily` / `.weekly` / `.monthly` | `PAYMENT_LIMIT_DAILY` / `_WEEKLY` / `_MONTHLY` | `10000` / `30000` / `60000`（TWD） |
| `limitIncreaseDelay` | `PAYMENT_LIMIT_INCREASE_DELAY` | `24h` |
| `reportTimezone` | `REPORT_TIMEZONE` | `Asia/Taipei`（報表日以此時區的午夜為界，與 platform 相同） |
| `reportInterval` | `PAYMENT_REPORT_INTERVAL` | `5m`（多久重算一次未關帳的報表日；compose 設為 `5s`，讓頁面與 UI 測試很快看到新訂單） |
| `reportCloseAfter` | `PAYMENT_REPORT_CLOSE_AFTER` | `1h`（報表日結束多久後關帳） |
| `reconAt` | `PAYMENT_RECON_AT` | `01:30`（每天對前一天對帳；不可早於兩邊都關帳的時間） |
| `reconTimeout` | `PAYMENT_RECON_TIMEOUT` | `5m`（單次對帳） |
| `internalTokenFile` | `INTERNAL_TOKEN_FILE` | `/secrets/internal.token`（送給 platform，並驗證 admin 的呼叫） |

## 資料表（payment_db）

- `payment_orders`：id、user_id、pack_code、amount（價格）、credits（點數，單位：分）、status（pending/paid/credited/failed/expired）、provider、provider_trade_no、paid_at、credited_at、credit_attempts、next_credit_at、credit_error、created_at、updated_at。
- `deposit_limits`（migration `202612200000`）：user_id、daily、weekly、monthly（自訂上限，0 表示未設定）、pending_daily、pending_weekly、pending_monthly（待生效的調高，NULL 表示沒有，0 表示取消）、pending_daily_at、pending_weekly_at、pending_monthly_at（各自的生效時間）、updated_at。
- `mock_trades`（同一個 migration）：mock 金流商自己的扣款紀錄，order_id、trade_no、amount、status（paid/failed）、created_at。真實金流商會在它那端保存這些資料。
- `report_days`、`report_payment_daily`、`recon_runs`、`recon_items`（migration `202612220000`，同時為 `paid_at`、`credited_at`、`provider_trade_no` 與 `mock_trades.created_at` 建索引）：金流報表與對帳（[12-accounting.zh-TW.md](12-accounting.zh-TW.md#payment金流報表與對帳)）。

階段 3.5 之前由 game 自己販售儲值方案。那些訂單沒有搬移：game 的 migration `202612100000` 會刪除 game 的 `payment_orders`，這些入帳紀錄在 game 舊的帳變流水中，4.5.2 時封存為 `wallet_ledger_legacy_202612`（餘額沒有搬到 platform）。

## 報表與對帳（5.4 階段）

每日金流報表（依方案與金流商的訂單與入金）每 `PAYMENT_REPORT_INTERVAL`（5 分鐘）重算一次；兩種對帳批次每天在 `PAYMENT_RECON_AT`（01:30）檢查前一天：

- **provider：** 金流商的對帳單對我方已付款的訂單，以交易編號配對。mock 金流商的 `mock_trades` 就是它的對帳單，付款頁上兩個製造不一致的按鈕讓對帳有東西可找。
- **platform：** 我方已入帳的訂單對 platform 的入帳，以訂單 ID 配對；另找出付款一小時後仍未入帳的訂單。

兩者都由 admin 顯示（5.5 階段）。見 [12-accounting.zh-TW.md](12-accounting.zh-TW.md#payment金流報表與對帳)。

## 測試

- 單元測試：platform client（token、路徑、body、錯誤處理、入帳紀錄分頁讀取）、backoff，以及在 testcontainers MySQL 上測試入帳狀態機（`-short` 或沒有 Docker 時跳過）：重試排程、只入帳一次、已結束的訂單不會入帳、失敗紀錄不會蓋掉已入帳的訂單、租約與 `SKIP LOCKED`、金流商未確認或無法查詢的回呼、逾時前先查詢（以及扣款金額不符的訂單會逾時）、逾時後付款、儲值上限（拒絕、自訂上限與冷靜期、各區間的調高互不影響、驗證、五筆並行訂單只有允許的筆數通過）。`internal/handler`：以 MySQL 容器測試 gRPC server：訂單篩選與分頁、金流報表與重算、一次對帳批次與處理差異、欄位規則、錯誤碼與內部 token。
- 端對端：`task payment:e2e`，對執行中的 stack 測試：儲值方案、建立訂單與驗證、付款頁 token、透過付款頁付款（platform 餘額與 deposit 帳變）、偽造／未經確認／金額不符／不存在／重複的回呼、簽章查詢 API、付款失敗（舊頁面的［付款］不會留下扣款）、儲值上限、訂單隱私、金流報表、簽章的對帳單，以及用兩個製造不一致的按鈕對今天對帳（找到、處理、下一次仍維持已處理）。內部 API 透過 gRPC 呼叫（`PAYMENT_GRPC_ADDR`，127.0.0.1:9086）：訂單查詢、金流報表與對帳、外部呼叫被拒、舊的 HTTP 路由已移除。
