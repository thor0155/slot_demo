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
    pending --> paid: 付款成功回呼
    pending --> failed: 付款失敗回呼
    pending --> expired: 30 分鐘未付款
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
    Pay->>Pay: 建立 payment_orders（pending）
    Pay-->>C: {id, pay_url}
    C->>P: window.open(pay_url)
    P->>P: 顯示訂單、[付款成功] [付款失敗]
    P->>Pay: POST /mock/notify（模擬金流商回呼，HMAC 簽章）
    Pay->>Pay: 驗證簽章與金額
    rect rgba(128, 128, 128, 0.12)
        Note over Pay: 同一個交易
        Pay->>Pay: 訂單 FOR UPDATE，pending → paid，設定 next_credit_at 租約
    end
    Pay->>G: POST /internal/v1/wallets/:uid/deposit（以 payment:{order_id} 冪等）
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
| 逾時 | `payment-expiry-worker` 每分鐘把超過 `orderTTL`（30 分鐘）仍為 `pending` 的訂單標記為 `expired` |

## 重點設計

| 要點 | 做法 |
|---|---|
| 簽章 | 回呼參數依 key 排序後以 HMAC-SHA256（provider secret）簽章；驗簽失敗直接拒絕 |
| 金額核對 | 回呼金額必須與訂單金額一致 |
| 不信任前端 | 客戶端「付款完成」只觸發查詢，只有伺服器端回呼能把訂單標記為已付款 |
| 付款頁連結 | `pay_url` 帶有 `t`（訂單編號的 HMAC）：少了它付款頁回 403，無法靠猜訂單編號替別人付款或讓訂單失敗 |
| 回呼回應 | 接受時回 `1|OK`（包含重複回呼，以及入帳尚未完成的情況）；簽章錯誤回 403、欄位錯誤或金額不符回 400、訂單不存在回 404，內部錯誤回 500（金流商應稍後重試）；其他錯誤碼的 HTTP status 與玩家 API 相同。內容皆為 `0|<code>` |
| 服務邊界 | payment 有自己的資料庫和 DB 使用者，不會碰其他服務的資料庫；錢包只透過 platform 的 `/internal/v1` API（帶 `X-Internal-Token`）變動 |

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
}
```

## API（前綴 `/api/payment/v1`）

| Method | Path | 說明 |
|---|---|---|
| GET | `/packs` | 儲值方案（需玩家 Token） |
| POST | `/orders` | 建立訂單，回 201 並附 `pay_url`（需玩家 Token） |
| GET | `/orders/:id` | 查詢訂單狀態；其他玩家的訂單回 404 |
| GET | `/orders` | 我的儲值紀錄，新的在前，分頁 |
| GET | `/mock/checkout/:id?t=…` | Mock 付款頁（HTML），有［付款］／［失敗］按鈕 |
| POST | `/mock/checkout/:id` | 付款頁的按鈕：由 mock 金流商簽章回呼，走與 `/mock/notify` 相同的驗證流程，完成後導回付款頁 |
| POST | `/mock/notify` | Mock 回呼（模擬金流商伺服器呼叫）；表單欄位 order_id、amount、status（success/fail）、trade_no、sig |

訂單內容包含 `id`、`pack_code`、`amount`、`credits`、`status`、`provider`、`pay_url`（僅建立時）、`paid_at`、`credited_at`、`created_at`。方案與訂單的 credits 和其他金額一樣以「分」為單位；`price` / `amount` 為（模擬的）新台幣。建立訂單每位玩家每分鐘最多 10 次；mock 頁面每 IP 每分鐘 60 次。

## 設定

| 設定 | 環境變數 | 預設值 |
|---|---|---|
| `publicBaseURL` | `PAYMENT_PUBLIC_BASE_URL` | `http://localhost:8086`（瀏覽器開啟付款頁的位址） |
| `platformInternalURL` | `PLATFORM_INTERNAL_URL` | `http://platform:8080` |
| `orderTTL` | `PAYMENT_ORDER_TTL` | `30m` |
| `creditInterval` | `PAYMENT_CREDIT_INTERVAL` | `2s` |
| `creditTimeout` | `PAYMENT_CREDIT_TIMEOUT` | `5s` |
| `mockSecretFile` | `PAYMENT_MOCK_SECRET_FILE` | `/secrets/payment-mock.key` |
| `internalTokenFile` | `INTERNAL_TOKEN_FILE` | `/secrets/internal.token`（送給 platform） |

## 資料表 `payment_orders`（payment_db）

id、user_id、pack_code、amount（價格）、credits（點數，單位：分）、status（pending/paid/credited/failed/expired）、provider、provider_trade_no、paid_at、credited_at、credit_attempts、next_credit_at、credit_error、created_at、updated_at。

階段 3.5 之前由 game 自己販售儲值方案。那些訂單沒有搬移：game 的 migration `202612100000` 會刪除 game 的 `payment_orders`，這些入帳紀錄在 game 舊的帳變流水中，4.5.2 時封存為 `wallet_ledger_legacy_202612`（餘額沒有搬到 platform）。

## 報表與對帳（5 階段）

5 階段新增每日金流報表（依方案與金流商的訂單與入金），以及兩種對帳批次：

- **provider：** 金流商的每日對帳單對我方訂單。mock 金流商為此保存自己的扣款紀錄，它的付款頁也多了遺失回呼與付款金額錯誤的按鈕，讓對帳有東西可找。
- **platform：** 我方已入帳的訂單對 platform 的入帳。

兩者都由 admin 顯示。見 [12-accounting.zh-TW.md](12-accounting.zh-TW.md#payment金流報表與對帳)。

## 測試

- 單元測試：platform client（token、路徑、body、錯誤處理）、backoff，以及在 testcontainers MySQL 上測試入帳狀態機（`-short` 或沒有 Docker 時跳過）：重試排程、只入帳一次、已結束的訂單不會入帳、失敗紀錄不會蓋掉已入帳的訂單、租約與 `SKIP LOCKED`、逾時。
- 端對端：`task payment:e2e`，對執行中的 stack 測試：儲值方案、建立訂單與驗證、付款頁 token、透過付款頁付款（platform 餘額與 deposit 帳變）、偽造／金額不符／不存在／重複的回呼、付款失敗、訂單隱私。
