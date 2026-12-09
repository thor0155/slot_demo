# 03 金流（虛擬點數儲值）

[English](03-payment.md) | 繁體中文

> 本專案**不處理真實金錢**。金流模組以介面抽象，目前只實作 `mock` provider，流程比照業界金流（建立訂單 → 跳轉付款頁 → 非同步回呼 → 驗簽 → 冪等入帳），日後可新增其他 provider 的沙箱實作。

金流模組位於 **game 服務**，因為入帳必須和錢包在同一個交易內完成。

> **遷移中（roadmap 3.5）。** 金流正在移到獨立的 **payment 服務**（port 8086，資料庫 `payment_db`）。在下一步移除 game 的金流端點之前，兩者會同時運作；屆時本頁會改寫。主要變更：
>
> - 端點移到 `/api/payment/v1`：`GET /packs`、`POST /orders`、`GET /orders`、`GET /orders/:id`。mock provider 移到 `/api/payment/v1/mock/checkout/:id` 和 `/api/payment/v1/mock/notify`。
> - 入帳無法再和錢包共用同一個交易。回呼把訂單標記為 `paid` 後就確認收到，接著 payment 服務呼叫 game 的 `POST /internal/v1/wallets/:uid/deposit`（以訂單 ID 冪等），再把訂單標記為 `credited`。
> - 狀態：`pending → paid → credited`，或 `failed` / `expired`。
> - 連不上 game 時，訂單維持 `paid`，由 `payment-credit-worker` 重試；等待時間從 1 秒開始倍增，最長 5 分鐘。嘗試次數和最後一次錯誤會記錄在訂單上。

## 儲值方案

由設定檔提供，例如：

| 方案 | 價格（模擬 TWD） | 獲得點數 |
|---|---|---|
| `pack_100` | 100 | 1,000 |
| `pack_500` | 500 | 5,500 |
| `pack_1000` | 1,000 | 12,000 |

## 流程

```mermaid
sequenceDiagram
    participant C as Cocos Client
    participant G as game（payments）
    participant P as Mock 付款頁（game 提供）
    C->>G: POST /payments {pack}
    G->>G: 建立 payment_orders（pending）
    G-->>C: {order_id, pay_url}
    C->>P: window.open(pay_url)
    P->>P: 顯示訂單、[付款成功] [付款失敗]
    P->>G: POST /payments/mock/notify（伺服器端模擬金流商回呼，HMAC 簽章）
    G->>G: 1. 驗證簽章與金額
    rect rgba(128, 128, 128, 0.12)
        Note over G: 2. 同一個交易
        G->>G: 訂單 FOR UPDATE，pending → paid
        G->>G: 錢包 deposit 帳變（idempotency = order_id）
    end
    G-->>P: 3. 回應 1|OK
    G-->>C: WS BalanceUpdate
    opt 輪詢備援
        C->>G: GET /payments/:id
    end
```

## 重點設計

| 要點 | 做法 |
|---|---|
| 簽章 | 回呼參數依 key 排序後以 HMAC-SHA256（provider secret）簽章；驗簽失敗直接拒絕 |
| 金額核對 | 回呼金額必須與訂單金額一致 |
| 冪等 | 訂單狀態轉換只允許 `pending → paid/failed`；重複回呼直接回 `1|OK` 不重複入帳 |
| 一致性 | 訂單狀態與錢包入帳在同一個 MySQL 交易 |
| 逾時 | 30 分鐘未付款的訂單由背景工作標記為 `expired` |
| 不信任前端 | 客戶端「付款完成」只觸發查詢，入帳只認伺服器端回呼 |
| 付款頁連結 | `pay_url` 帶有 `t`（訂單編號的 HMAC）：少了它付款頁回 403，無法靠猜訂單編號替別人付款或讓訂單失敗 |
| 回呼回應 | 接受時（含重複回呼）回 `1|OK`；簽章錯誤回 403、欄位錯誤或金額不符回 400、訂單不存在回 404，內部錯誤回 500（金流商應稍後重試）；其他錯誤碼的 HTTP status 與玩家 API 相同。內容皆為 `0|<code>` |

## Provider 介面

```go
type Provider interface {
    Name() string
    // 建立付款，回傳讓使用者跳轉的 URL
    CreatePayment(ctx context.Context, order *Order) (payURL string, err error)
    // 解析並驗證回呼，回傳訂單號、金額、是否成功
    ParseNotify(r *http.Request) (*Notify, error)
    // 回呼成功時應回傳給金流商的內容
    AckBody() string
}
```

## API（前綴 `/api/game/v1`）

| Method | Path | 說明 |
|---|---|---|
| GET | `/payments/packs` | 儲值方案 |
| POST | `/payments` | 建立訂單（需玩家 Token） |
| GET | `/payments/:id` | 查詢訂單狀態 |
| GET | `/payments` | 我的儲值紀錄 |
| GET | `/payments/mock/checkout/:id?t=…` | Mock 付款頁（HTML），有［付款］／［失敗］按鈕 |
| POST | `/payments/mock/checkout/:id` | 付款頁的按鈕：由 mock 金流商簽章回呼，走與 `/notify` 相同的驗證流程，完成後導回付款頁 |
| POST | `/payments/mock/notify` | Mock 回呼（模擬金流商伺服器呼叫）；表單欄位 order_id、amount、status（success/fail）、trade_no、sig |

API 中方案與訂單的 credits 和其他金額一樣以「分」為單位；`price` / `amount` 為（模擬的）新台幣。建立訂單每位玩家每分鐘最多 10 次；mock 頁面每 IP 每分鐘 60 次。

## 資料表 `payment_orders`（game_db）

id、user_id、pack_code、amount（價格）、credits（點數，單位：分）、status（pending/paid/failed/expired）、provider、provider_trade_no、paid_at、created_at、updated_at。
