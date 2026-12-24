# 10 platform 服務（玩家帳戶與錢包）

[English](10-platform.md) | 繁體中文

**platform 服務**（port 8087，資料庫 `platform_db`）是系統中的玩家帳戶管理端，業界稱為 PAM。它擁有玩家的點數錢包與帳變紀錄。遊戲伺服器（RGS）只保留遊戲邏輯與局紀錄：每一局都請 platform 結算，自己從不動餘額。這是賭場平台與遊戲供應商之間常用的「單一錢包（seamless wallet）」模式。

> **4.5 階段已完成。** 4.5.1 新增 platform 與它自己的錢包。4.5.2 中 game 的每次 spin 都透過扣款、派彩與撤銷（[見下方](#扣款派彩與撤銷)）進行，payment 在這裡入帳，game 的錢包已停用（餘額沒有搬過來，資料表封存保留）。4.5.3 把遊戲目錄與公告移到這裡（[大廳](#大廳遊戲目錄與公告)），4.6 階段則新增平台自己的 React 網站與遊戲啟動（[11-platform-web.zh-TW.md](11-platform-web.zh-TW.md)）。自 4.6.4 起每款遊戲都來自一家遊戲商（game 也是），透過簽名的遊戲商 API 呼叫 platform（[13-provider-integration.zh-TW.md](13-provider-integration.zh-TW.md)）。

```mermaid
flowchart LR
    client["Cocos 客戶端"]
    game["game (RGS)，遊戲商 slotdemo<br/>老虎機引擎、局紀錄"]
    payment["payment<br/>儲值訂單"]
    admin["admin"]
    platform["platform (PAM)<br/>錢包、帳變"]
    db[("MySQL<br/>platform_db")]
    nats(["NATS"])
    client -- "/api/platform/v1/wallet" --> platform
    game -- "遊戲商 API（簽名）<br/>啟動、局" --> platform
    payment -- "入帳" --> platform
    admin -- "調整" --> platform
    platform --> db
    platform -- "platform.wallet.changed<br/>platform.round.closed" --> nats
    platform -- "餘額回呼（簽名）" --> game
```

## 錢包

- 每位玩家一個錢包，第一次使用時建立並發放**註冊禮金**（`PLATFORM_SIGNUP_BONUS`，預設 10,000 點）。禮金帳變以 `signup:{user_id}` 冪等，即使第一批請求同時抵達也只發一次。
- 金額一律是 int64 的**分**（1 點 = 100），與整個 API 一致（[07-protocol.zh-TW.md](07-protocol.zh-TW.md)）。
- 每次異動都鎖定錢包列（`SELECT … FOR UPDATE`），並寫入一筆 `wallet_ledger`，記錄帶正負號的金額與異動後餘額。餘額不會低於零：會讓餘額變負的扣款回 `409 InsufficientBalance`，且不寫入任何資料。
- 每筆帳變都帶唯一的**冪等鍵**，在錢包鎖內檢查。重試會回傳第一次的帳變；同一個鍵帶不同內容則回 `409 Conflict`。

| 帳變類型 | 寫入者 | 冪等鍵 | 關聯 |
|---|---|---|---|
| `signup_bonus` | 錢包第一次使用 | `signup:{user_id}` | `wallet` |
| `bet` | 結算 | `round:{game}:{round_id}:bet` | `round`、`{game}:{round_id}` |
| `payout` | 結算 | `round:{game}:{round_id}:win` | `round`、`{game}:{round_id}` |
| `bet`、`payout`、`bet_rollback` | 扣款、派彩、撤銷 | `roundtx:{game}:{tx_id}` | `round`、`{game}:{round_id}` |
| `deposit` | payment，已付款訂單 | `payment:{order_id}` | `payment`、`{order_id}` |
| `bonus` | admin，贈點（只能加） | `admin:{idempotency_key}` | `admin` |
| `admin_adjust` | admin，更正（可加可扣） | `admin:{idempotency_key}` | `admin` |

> 冪等鍵必須在整個系統中唯一，而不只是在呼叫端自己的資料庫中唯一。用單一資料庫序號（例如訂單的自增 ID）組成的鍵，只要該資料庫被重置而帳變沒有，就會撞鍵。呼叫端應傳入始終唯一的 ID，例如局的 UUID。

## 結算一局

`POST /api/platform/v1/provider/rounds/settle`（遊戲商 API，見 [13-provider-integration.zh-TW.md](13-provider-integration.zh-TW.md)），內容 `{user_id, game_code, round_id, bet, win}`，**在同一個交易中**扣除押注並加上贏分：

- 一局要嘛完整結算，要嘛完全不結算。押注付不起時贏分也不會入帳，該局也不會被記錄，之後仍可再結算。
- 免費遊戲的 `bet` 為 0，只寫入派彩。押注 0 且贏分 0 的局不寫入帳變。
- 每一局（包含空局）都會記錄在 `rounds`，以 `(game_code, round_id)` 唯一，結算因此以它冪等。game 以相同局 ID 重試，直到取得回應。重試回傳**第一次**的結果：相同的帳變 ID，以及該次結算後的餘額，即使餘額之後已變動。以不同玩家、押注或贏分重試則回 `409 Conflict`；兩位玩家同時以相同局 ID 結算時，只有一位成功，另一位回 `409`。
- `game_code` 為 `[a-z0-9-]{1,32}`，`round_id` 為 `[A-Za-z0-9_-]{1,64}`。不同遊戲的相同局 ID 視為不同局。

```mermaid
sequenceDiagram
    participant G as game
    participant P as platform
    G->>P: POST /provider/rounds/settle {user_id, game_code, round_id, bet, win}
    rect rgba(128, 128, 128, 0.12)
        Note over P: 同一個交易
        P->>P: 鎖定錢包
        P->>P: 新增這一局，或鎖定既有的那一列
        alt 已結算
            P->>P: 與請求比對（不同則 409）
        else 新的一局
            P->>P: 押注帳變（餘額 - bet）、派彩帳變（餘額 + win）、更新這一局
            P->>P: outbox 資料列
        end
    end
    P-->>G: {balance, bet_entry_id, win_entry_id}
```

## 扣款、派彩與撤銷

一局只有一次轉動時，單次結算就夠用。platform 另外提供遊戲商在 seamless wallet 模式下常用的三個呼叫：可以在結果產生前先扣下注，也可以分多次派彩（bonus 遊戲、免費旋轉）。若中間出錯，還能撤銷已扣的下注。game 自 4.5.2 起使用這三個呼叫。自 4.6.4 起它們屬於簽名的遊戲商 API，只能用在呼叫者自己的遊戲，以及開啟過這些遊戲的玩家（[13-provider-integration.zh-TW.md](13-provider-integration.zh-TW.md#範圍)）。結算呼叫保留，作為「扣款加最終派彩在同一個交易內」的簡便寫法。一局只能用結算或這三個呼叫其中一種方式進行，混用會回 `409 Conflict`。

每個呼叫除了局 ID，還帶有**交易 ID**（`tx_id`，`[A-Za-z0-9_-]{1,64}`，在同一款遊戲內唯一）。用同一個 `tx_id` 重送會得到第一次的回應 `{tx_id, balance, entry_id}`，其中餘額是該次呼叫後的餘額；同一個 `tx_id` 但內容不同則回 `409 Conflict`，與結算相同。一局屬於開啟它的玩家，以其他玩家呼叫回 `409 Conflict`。

| 呼叫 | Body | 帳變 | 說明 |
|---|---|---|---|
| `POST /provider/rounds/debit` | `{user_id, game_code, round_id, tx_id, amount}` | `bet`（−amount） | 新的局會自動開啟。餘額不足回 `409 InsufficientBalance`，不寫入任何資料。已結束的局、以及已被撤銷的 `tx_id` 都會被拒絕 |
| `POST /provider/rounds/credit` | `{user_id, game_code, round_id, tx_id, amount, final}` | `payout`（+amount，為 0 時不寫） | 不會因餘額被拒。新的局會自動開啟（免費局沒有扣款）。`final: true` 結束這一局 |
| `POST /provider/rounds/rollback` | `{user_id, game_code, round_id, tx_id, ref_tx_id}` | `bet_rollback`（+該筆扣款金額） | 撤銷進行中局裡的一筆扣款。派彩永遠不能撤銷 |

撤銷的規則：

- **撤銷比扣款先到。** game 那邊的扣款可能逾時，但請求其實還在路上。game 接著送出撤銷，而撤銷可能比扣款先到達 platform。platform 仍會記錄這筆撤銷並回成功。之後帶同一個 `tx_id` 的扣款才到時，platform 會以 `409` 拒絕，玩家不會被扣錢。
- **重複撤銷。** 對同一筆扣款再次撤銷，會得到第一次的回應。
- **已結束的局。** 對已結束的局撤銷，回 `409 RoundClosed`：結果一旦派彩，下注就成立。

```mermaid
sequenceDiagram
    participant G as game
    participant P as platform
    G->>P: debit {round_id, tx_id: d1, amount: bet}
    P-->>G: 餘額
    G->>G: 轉動、儲存局紀錄
    alt 儲存成功
        G->>P: credit {round_id, tx_id: c1, amount: win, final: true}
        P-->>G: 餘額
    else 轉動或儲存失敗，或扣款逾時
        G->>P: rollback {round_id, tx_id: r1, ref_tx_id: d1}
        P-->>G: 餘額（退回下注）
    end
```

game 在自己的資料庫記錄每一局的狀態（`pending`、`debited`、`settled`、`rolled_back`，見 [02-game-service.zh-TW.md](02-game-service.zh-TW.md#spin-流程)）。它的補償 worker 會用同一個 `tx_id` 重送沒有得到回應的派彩與撤銷，直到 platform 回應為止，所以不會有付了一半的局。

每個呼叫連同它的回應都記錄在 `round_transactions`。結算的局也把兩筆帳變記在這裡，ID 為 `settle:{round_id}:bet` 與 `settle:{round_id}:win`；`tx_id` 不允許 `:`，所以呼叫端不可能送出相同的 ID。

所有會動到金額的交易（結算、上述三個呼叫、儲值、調整、錢包第一次使用）都透過 go-framework 的 `db.Transaction` 執行。InnoDB 因 deadlock（1213）或 lock wait timeout（1205）回滾交易時，該交易會重新執行，連同第一次最多三次，而不是讓呼叫回應 `500`。並發的呼叫之間不論鎖的順序怎麼安排都可能發生 deadlock（例如同一位玩家第一次使用錢包時同時來了好幾個呼叫）。lock wait timeout 每次要等 `innodb_lock_wait_timeout`，所以最壞情況下一個呼叫會等上三倍的時間。這些交易只寫入資料庫（outbox 與 callbacks 也是），所以重新執行是安全的。

## 事件

每筆帳變與每一局結束，都在同一個交易中寫入一筆 outbox。背景工作每 `PLATFORM_OUTBOX_INTERVAL`（預設 500 ms）把它們發佈到 JetStream stream `PLATFORM`（`platform.>`，保留 7 天；見 [08](08-infrastructure.zh-TW.md#jetstream-stream)），stream 確認存下後才標記為已發佈，因此事件不會遺失，且至少發佈一次。訊息 ID `platform-<outbox id>` 讓 stream 丟棄 2 分鐘內重發的同一筆資料列。payload 是以位元組（MEDIUMBLOB）儲存的 JSON，已發佈的資料列保留 7 天後刪除。

| Subject | 內容 |
|---|---|
| `platform.wallet.changed` | `{ledger_id, user_id, type, amount, balance_after, ref_type, ref_id, created_at}` |
| `platform.round.closed` | `{game_code, round_id, user_id, bet, win, closed_at}`：一次 settle，或以呼叫進行的局的最後一筆 credit；bet 是扣掉已 rollback 的 debit 後的淨額。消費者以 `(game_code, round_id)` 去重 |

admin 的即時儀表板計算 `platform.round.closed`（[04-admin-service.zh-TW.md](04-admin-service.zh-TW.md#即時監控)）。目前沒有服務訂閱 `platform.wallet.changed`，它保留給 platform 自己的消費者（帳務）。遊戲商（包括 game）改由**餘額回呼**得知餘額變動（4.6.4b 階段）：每筆局以外的帳變，會在同一個交易中，為每家與玩家有關聯、狀態為 active 且有 `callback_url` 的遊戲商寫入一筆 `provider_callbacks`。背景工作每 `PLATFORM_CALLBACK_INTERVAL`（預設 1 秒）以簽名 POST 送出，失敗則以遞增的間隔重試，持續 `PLATFORM_CALLBACK_MAX_AGE`（預設 24 小時）。回呼不走 outbox：outbox 的 worker 依序處理資料列，一家遊戲商掛掉就會擋住其他家。詳見 [13-provider-integration.zh-TW.md](13-provider-integration.zh-TW.md#餘額回呼)。

## 大廳（遊戲目錄與公告）

platform 列出它提供的遊戲與玩家看到的公告（4.5.3 階段）；admin 透過內部 API 編輯，平台網站的大廳讀取這些資料（[11-platform-web.zh-TW.md](11-platform-web.zh-TW.md)）。

- 遊戲狀態為 `active`（可玩）、`maintenance`（列出但不能玩）或 `hidden`（不列出）。大廳依 `sort`、再依 code 排序。
- 公告在 `starts_at` 到 `ends_at`（不含）之間顯示，兩者都可以留空。大廳列出目前顯示中的公告，依 `sort` 排序，同一 `sort` 內新的在前。
- 每款遊戲都有一張由遊戲商上傳的圖示，由 platform 保存並自己提供（[13-provider-integration.zh-TW.md](13-provider-integration.zh-TW.md#遊戲圖示)）；沒有圖示的遊戲顯示名稱的第一個字。
- 每款遊戲都屬於一家遊戲商（4.6.4 階段）。遊戲目錄一開始是空的：遊戲透過遊戲商上架流程加入（[13-provider-integration.zh-TW.md](13-provider-integration.zh-TW.md#上架流程)）；本機環境會上架遊戲商 `slotdemo` 的 `cosmic-cascade`。歡迎公告由 migration 加入，就是 game 大廳原本顯示的那則。game 自己的 `/lobby` 已在 4.6.3 階段移除。

## 報表（5.3 階段）

worker 在啟動時及每 `PLATFORM_REPORT_INTERVAL`（5 分鐘）由帳變重算每日報表（下注、派彩、GGR、贈點、NGR，按遊戲與按玩家），在一天結束 `PLATFORM_REPORT_CLOSE_AFTER`（1 小時）後關帳，並補上服務停機期間漏掉的日子。日期以 `REPORT_TIMEZONE`（`Asia/Taipei`）為準。內部報表 API 提供報表給 admin，也可指定期間立即重算。人工變動分成 `bonus`（贈點，會減少 NGR）與 `admin_adjust`（更正），每筆局的帳變都帶 `game_code`。見 [12-accounting.zh-TW.md](12-accounting.zh-TW.md#platform遊戲報表)。

## API

玩家 API，使用 auth 發的 access token（`Authorization: Bearer`）：

| 方法 | 路徑 | 說明 |
|---|---|---|
| GET | `/api/platform/v1/lobby` | `{games: [{code, name, status, icon_url, info}], announcements: [{id, text}], balance}`：列出的遊戲、目前顯示中的公告、餘額。`icon_url` 是相對於 platform 網域的路徑，沒有圖示時為 null；`info` 是遊戲商提供的 `{rtp_bp, volatility, max_win_x, description}`（[13-provider-integration.zh-TW.md](13-provider-integration.zh-TW.md#遊戲資訊)），沒有時為 null |
| GET | `/api/platform/v1/wallet` | 餘額（第一次使用時建立錢包並發放註冊禮金） |
| GET | `/api/platform/v1/wallet/ledger` | 自己的帳變，新到舊。`page`、`size`、`type`、`from`、`to` |
| GET | `/api/platform/v1/rounds` | 自己的局紀錄，新到舊：`{id, game_code, round_id, status, bet, win, balance_after, created_at}`。`page`、`size`、`from`、`to` |
| POST | `/api/platform/v1/games/:code/launch` | `{lang}` → `{url, expires_in}`：遊戲的啟動網址，帶一次性 token（見 [11-platform-web.zh-TW.md](11-platform-web.zh-TW.md#遊戲啟動)） |

公開，不需要 token：

| 方法 | 路徑 | 說明 |
|---|---|---|
| GET | `/api/platform/v1/games` | `{games, announcements}`：不含餘額的大廳，給尚未登入的訪客 |
| POST | `/api/platform/v1/games/:code/demo` | `{lang}` → `{url, expires_in}`：[試玩](11-platform-web.zh-TW.md#試玩)用的啟動網址，使用虛擬幣。拒絕的情況與啟動相同（`404 NotFound`、`503 Maintenance`）；每個 IP 每分鐘最多 30 次（`429 TooManyRequests`） |

`platform.rateLimitMultiplier`（`PLATFORM_RATE_LIMIT_MULTIPLIER`）會放大這個限制；預設為 1，docker-compose 與 auth 一樣設為 20。

`GET /api/platform/v1/games/:code/icon?v=` 同樣不需要 token：已上架遊戲的圖示（隱藏或沒有圖示的遊戲回 `404`），`v` 是目前版本時可永久快取。

內部 API，僅供 payment、admin 與 `platformctl` 使用：gRPC package `slotdemo.platform.v1`（[proto/slotdemo/platform/v1](../app/backend/proto/slotdemo/platform/v1)），port 9090（`go run`：9087），需要內部 token（錯誤或缺少時回 `PermissionDenied`）。Gateway 不會路由到它，platform 也不再提供 `/internal` HTTP 路由。遊戲商（包含我們自己的）改用遊戲商 API（[13-provider-integration.zh-TW.md](13-provider-integration.zh-TW.md#api)）。慣例見 [07-protocol.zh-TW.md](07-protocol.zh-TW.md#內部-grpc-api)。

| Service | RPC | 說明 |
|---|---|---|
| `WalletService` | `GetWallet` | 玩家餘額（第一次查詢時建立錢包並發放註冊禮金） |
| | `Deposit` | `{user_id, order_id, amount, remark}`：為已付款的儲值訂單入帳（payment）。重試會拿到第一筆帳變；同一個訂單 ID 搭配其他玩家或金額回 `FailedPrecondition`（`Conflict`） |
| | `AdjustWallet` | `{user_id, kind, amount, reason, idempotency_key, operator}`：人工變動。`kind` 為 `BONUS`（正數，寫入 `bonus`）或 `CORRECTION`（帶正負號，寫入 `admin_adjust`）。重試會拿到第一筆帳變；餘額不足回 `FailedPrecondition`（`InsufficientBalance`） |
| | `ListLedger` | 所有帳變，新的在前，分頁。篩選 `user_id`、`type`、`from`、`to` |
| `GameService` | `ListGames` | 所有遊戲，包含隱藏的 |
| | `PutGame` | `{code, provider, name, status, sort, launch_url}`：新增遊戲或取代這些欄位。遊戲商必須存在，遊戲也不能換到另一家（`FailedPrecondition`，`Conflict`）。code 為 1–32 個 `[a-z0-9-]` 字元；`launch_url` 為 http(s) 網址，遊戲無法啟動時留空 |
| | `SetGameIcon` | `{code, image}`：代遊戲商設定遊戲圖示（規則見 [13-provider-integration.zh-TW.md](13-provider-integration.zh-TW.md#遊戲圖示)） |
| | `SetGameInfo` | `{code, info}`：代遊戲商設定遊戲資訊（規則見 [13-provider-integration.zh-TW.md](13-provider-integration.zh-TW.md#遊戲資訊)）；`PutGame` 會保留它 |
| | `DeleteGame` | 從目錄移除遊戲及其圖示（不存在時回 `NotFound`） |
| | `TestLaunch` | `{code, user_id, operator, lang}` → `{url, expires_in}`：為測試玩家發出啟動（其他玩家回 `PermissionDenied`，`Forbidden`），隱藏或維護中的遊戲也可以（遊戲商停權時回 `FailedPrecondition`，`Maintenance`），讓遊戲商在上架前測試。token 只能用一次，一小時內有效（`expires_in` 3600） |
| `AnnouncementService` | `ListAnnouncements` | 所有公告，包含已過期與尚未開始的 |
| | `CreateAnnouncement` | `{text, sort, starts_at, ends_at, operator, idempotency_key}`：新增一則；`ends_at` 必須晚於 `starts_at`。帶 key（選填，8–64 字元）時，重試會拿到第一次建立的公告，同一把 key 搭配不同內容則為 `Conflict` |
| | `UpdateAnnouncement` | `{id, ...}`，相同欄位：全部取代 |
| | `DeleteAnnouncement` | 刪除一則 |
| `ProviderService` | `ListProviders` | 所有遊戲商：`code`、`name`、`status`、`has_secret`（不會顯示密鑰）、`callback_url` |
| | `PutProvider` | `{code, name, status, callback_url}`：新增遊戲商或取代這些欄位；`status` 為 `ACTIVE` 或 `SUSPENDED`；`callback_url`（可省略）接收它的餘額回呼 |
| | `SetProviderSecret` | `{code, secret}` 為匯入；沒有 secret 則產生隨機密鑰。回應密鑰，這是唯一一次顯示；舊密鑰立即失效 |
| | `DeleteProvider` | 刪除沒有遊戲的遊戲商（仍有遊戲時回 `FailedPrecondition`，`Conflict`） |
| | `UnlinkPlayer` | `{code, user_id}`：解除玩家與遊戲商的關聯：該玩家再開啟它的遊戲前，它對該玩家的呼叫都回 `404`。玩家在該遊戲商的遊戲還有未結束的局時回 `Conflict` |
| | `ListTestPlayers`、`PutTestPlayer`、`DeleteTestPlayer` | 保留作遊戲商測試用的玩家帳號（`{user_id, operator, note}`）；測試啟動只發給這些帳號 |
| | `ListCallbacks` | `{code, status, limit}`（預設 50，最多 200）：遊戲商最近的餘額回呼 |
| | `ResendCallback` | `{code, id}`：重送一筆 `FAILED` 的回呼（其他狀態回 `NotFound`） |
| `ReportService` | | 遊戲報表與重算，以及給 payment 對帳的入帳資料（[12-accounting.zh-TW.md](12-accounting.zh-TW.md#內部報表-api)） |

拒絕的錯誤碼與 HTTP 時相同：`InvalidArgument`（`InvalidRequest`）、`NotFound`、`PermissionDenied`（`Forbidden`），以及帶 `Conflict`、`InsufficientBalance` 或 `Maintenance` 的 `FailedPrecondition`。

**`platformctl`**（`app/backend/platform/cmd/platformctl`，包在 `platform-migrate` 映像檔中）是營運人員使用這套 API 的客戶端：從檔案上架（`platformctl apply -f`），或一次做一項變更（[13-provider-integration.zh-TW.md](13-provider-integration.zh-TW.md#上架流程)）。本機：`task provider:ctl -- <指令>`，連到 `127.0.0.1:9087`，使用 `.secrets/internal.token`。

## 資料庫

`platform_db`，使用者 `platform`：

| 資料表 | 內容 |
|---|---|
| `wallets` | `user_id`（PK）、`balance`、時間戳記 |
| `wallet_ledger` | `user_id`、`type`、`amount`、`balance_after`、`ref_type`、`ref_id`、`game_code`（僅局的帳變）、`operator`、`remark`、`idempotency_key`（唯一）、`created_at` |
| `rounds` | 每局一列：`game_code` + `round_id`（唯一）、`user_id`、`status`（`open` / `closed`）、`mode`（`settle` / `tx`）、扣除撤銷後的 `bet`、`win`、`balance_after` |
| `round_transactions` | 每個呼叫一列：`game_code` + `tx_id`（唯一）、`round_id`、`user_id`、`type`（`debit` / `credit` / `rollback`）、`amount`、`ref_tx_id`（同一款遊戲內唯一）、`final`、帳變 ID、`balance_after` |
| `games` | `code`（PK）、`provider_code`、`name`、`status`（`active` / `maintenance` / `hidden`）、`sort`、`launch_url`、`icon_hash`（圖示的 SHA-256；沒有圖示時為空）、時間戳記 |
| `game_icons` | `game_code`（PK）、`content_type`、`data`（圖片，MEDIUMBLOB）、`hash`、`updated_at`。和 `games` 分開，列遊戲時不會讀到圖片。到 Kubernetes 階段可以改放物件儲存加 CDN，API 不變 |
| `providers` | `code`（PK）、`name`、`status`（`active` / `suspended`）、`callback_url`、`secret_enc`（以 AES-256-GCM 加密的 API 密鑰，金鑰為 `.secrets/provider-secrets.key`：驗簽需要密鑰本身，所以加密保存而非雜湊）、時間戳記 |
| `provider_players` | `provider_code` + `user_id`（PK）：開啟過該遊戲商遊戲的玩家，也是它唯一能存取的玩家 |
| `test_players` | `user_id`（PK）、`operator`、`note`、`created_at`：測試啟動唯一會發給的玩家 |
| `provider_callbacks` | 送給一家遊戲商的一筆餘額回呼：`provider_code` + `ledger_id`（唯一）、`payload`、`status`（`pending` / `delivered` / `failed`）、`attempts`、`next_attempt_at`、`expires_at`、`last_error`、`delivered_at`。已送達的保留 7 天後刪除 |
| `announcements` | `text`、`sort`、`starts_at`、`ends_at`（皆可為空）、`operator`、`idempotency_key`（唯一，可為空）、時間戳記 |
| `report_days`、`report_player_daily`、`report_wallet_daily` | 每日報表列，由帳變重算（[12-accounting.zh-TW.md](12-accounting.zh-TW.md#資料表platform_db)） |
| `outbox` | 等待發佈的事件 |

## 執行與測試

```bash
task backend:up         # 包含 platform-migrate 與 platform（8087）
task platform:e2e       # 對整個 stack 跑端對端測試

# 事件測試需要在本機連到 NATS
task docker:forward
NATS_URL=nats://127.0.0.1:14222 task platform:e2e
task docker:forward:stop
```

在既有的 MySQL volume 上，`task docker:mysql:init` 會建立 `platform_db` 與其使用者。請先重建 mysql 容器（`docker compose --profile backend up -d mysql`），讓它取得 `PLATFORM_DB_PASSWORD`。
