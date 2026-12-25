# 13 遊戲商串接

[English](13-provider-integration.md) | 繁體中文

平台本身不經營任何遊戲。每款遊戲都來自一家**遊戲商**，可能是第三方工作室，也可能是我們自己，並透過同一套串接方式到達玩家：平台負責上架遊戲、為玩家開啟遊戲、保管玩家的錢；遊戲商負責執行遊戲，並請平台扣注與派彩。Slot Demo 自己的 game 服務是第一家遊戲商（`slotdemo`，遊戲 `cosmic-cascade`），它沒有任何下一家遊戲商拿不到的權限。

> **4.6.4 階段。** 4.6.4a 新增遊戲商、簽名的遊戲商 API 與範圍檢查；4.6.4b 新增對遊戲商的餘額回呼；4.6.4c 新增上架指令（現為 `platformctl`，7.5b 起走 platform 的 gRPC API）與串接檢查工具 `providercheck`（見[工具](#工具)）。

```mermaid
sequenceDiagram
    participant W as 平台網站
    participant P as platform
    participant C as 遊戲前端（遊戲商）
    participant G as 遊戲伺服器（遊戲商）
    W->>P: POST /api/platform/v1/games/:code/launch
    P-->>W: launch_url?launch=<token>&lang=
    W->>C: 在 iframe 中開啟
    C->>G: 啟動 token
    G->>P: POST /provider/launch/redeem {token}（簽名）
    P-->>G: {user_id, tv, game_code, lang}
    Note over P: 玩家從此與遊戲商建立關聯
    loop 每一局
        G->>P: debit / credit / rollback（簽名）
        P-->>G: 餘額
    end
```

## 上架流程

| 步驟 | 誰 | 方式 |
|---|---|---|
| 1. 建立遊戲商 | 平台 | `platformctl provider put acme --name "Acme Games" --callback-url https://acme.example/callbacks`（`PutProvider`）：`--callback-url`（可省略）接收它的[餘額回呼](#餘額回呼) |
| 2. 發出密鑰 | 平台 | `platformctl provider secret acme`（`SetProviderSecret`）：平台產生隨機密鑰，只顯示這一次，請透過安全管道交付。`--secret-file` 則改為匯入（32 到 128 個可列印字元）；新密鑰會立即取代舊的 |
| 3. 登記遊戲 | 遊戲商 | `PUT /provider/games/:code {name, launch_url}`：新遊戲為**隱藏**。接著以 `PUT /provider/games/:code/icon` 上傳遊戲的[圖示](#遊戲圖示)，並以 `PUT /provider/games/:code/info` 提供[遊戲資訊](#遊戲資訊) |
| 4. 測試串接 | 雙方 | 遊戲仍隱藏時：平台為**測試玩家**發出測試啟動（`platformctl game test-launch acme-slots --user 42 --operator ops-amy`），遊戲商用它執行 `providercheck`，再實際玩過自己的遊戲。測試啟動**只能用一次、一小時內有效**：檢查與每次試玩各需要一組 |
| 5. 上架遊戲 | 平台 | `platformctl game put acme-slots --provider acme --name "Acme Slots" --launch-url https://acme.example/play`（`PutGame`，狀態預設 `active`） |

遊戲商可以被**停權**（`platformctl provider put acme --status suspended`）：它的呼叫會以 `401` 拒絕，它的遊戲仍列在大廳但無法開啟（`503 Maintenance`）。遊戲商只有在沒有任何遊戲時才能刪除（`platformctl provider delete acme`）。

步驟 1、2、5 也可以寫成檔案，用 `platformctl apply -f FILE` 套用：它會把每個遊戲商（連同 `secret_file` 裡的密鑰）、遊戲（連同 `icon` 與 `info`）與測試玩家設定到位，重跑會把相同的值再寫回去。本機環境中，一次性的 `platform-onboard` 服務（Kubernetes 上則是 `platform-onboard` Job）每次啟動都會以 [`app/infra/onboard/slotdemo.yaml`](../app/infra/onboard/slotdemo.yaml) 執行它：遊戲商 `slotdemo`，密鑰取自 `.secrets/provider-slotdemo.key`，也就是 game 簽名用的那一把，回呼網址是 game 的 `http://game:8080/callbacks/v1/balance`；以及它的遊戲 `cosmic-cascade` 與圖示、遊戲資訊。除此之外，遊戲目錄一開始是空的。

**既有環境升版。** 4.6.4a 的 migration 會刪掉所有遊戲，並把每個有局紀錄的玩家連結到 `slotdemo`。升版時還沒結束的局，要等 `slotdemo` 和它的遊戲重新上架後才能完成；在那之前，game 的 recovery 會一直重送 credit 或 rollback，平台都回 404。migration 跑完請馬上執行上架（compose 中是 `platform-onboard`）。

## 工具

**`platformctl`**（`app/backend/platform/cmd/platformctl`）是上架流程中平台這一側，透過 platform 的內部 gRPC API 操作（[10-platform.zh-TW.md](10-platform.zh-TW.md#api)）。它以 `--addr`（`PLATFORM_GRPC_ADDR`，預設 `127.0.0.1:9087`）連到 platform，內部 token 取自 `--token-file`（`INTERNAL_TOKEN_FILE`，預設 `.secrets/internal.token`）。本機以 `task provider:ctl` 執行（檔案路徑相對於 `app/backend/platform`）；stack 中則包在 `platform-migrate` 映像檔裡（`docker compose run --rm platform-onboard <指令>`）。

```bash
SECRETS_DIR=$PWD/.secrets task provider:ctl -- apply -f ../../infra/onboard/slotdemo.yaml     # 從檔案設定遊戲商、遊戲與測試玩家，和 platform-onboard 相同（在 repository 根目錄執行）
task provider:ctl -- provider put acme --name "Acme Games" --callback-url https://acme.example/callbacks   # 步驟 1
task provider:ctl -- provider secret acme                                                      # 步驟 2：密鑰只顯示這一次
task provider:ctl -- test-player add 42 --operator ops-amy --note "acme sandbox"               # 一次性：把帳號 42 保留作測試
task provider:ctl -- game test-launch acme-slots --user 42 --operator ops-amy                  # 步驟 4：測試玩家 42 的啟動網址，只能用一次、一小時內有效
task provider:ctl -- game put acme-slots --provider acme --name "Acme Slots" --launch-url https://acme.example/play   # 步驟 5
task provider:ctl -- game icon acme-slots acme-slots.png                                       # 遊戲商以其他方式提供的圖示
task provider:ctl -- provider list | provider callbacks acme --status failed | provider resend acme 17 | provider unlink acme 42 | provider delete acme | game list | game delete acme-slots
```

apply 檔案列出要設定到位的項目；沒列出的不會被修改。`${VAR}` 與 `${VAR:-default}` 會換成環境變數的值：

```yaml
providers:
  - code: acme
    name: Acme Games
    status: active                       # 或 suspended
    callback_url: https://acme.example/callbacks
    secret_file: /secrets/acme.key       # 可省略：每次 apply 都會匯入
games:
  - code: acme-slots
    provider: acme
    name: Acme Slots
    status: active                       # active、maintenance 或 hidden
    sort: 10
    launch_url: ${ACME_LAUNCH_URL:-https://acme.example/play}
    icon: acme-slots.png                 # 可省略，相對於這個檔案
    info:                                # 可省略：大廳的遊戲資訊
      rtp_bp: 9620                       # 96.20%
      volatility: high                   # low, medium, high or very_high
      max_win_x: 5000
      description: { en: "Acme's classic fruit slot." }
test_players:
  - { user_id: 42, operator: ops-amy, note: acme sandbox }
```

`providercheck` 在 `app/backend/pkg/cmd`，以 `go run` 執行（或在 repository 根目錄用下列 task）。

**`providercheck`** 是遊戲商這一側：執行遊戲上架前必須通過的檢查，每項檢查印一行（`PASS`、`FAIL` 或 `SKIP`），有任何一項失敗就以 1 結束。

```bash
task provider:check -- -provider acme -secret-file acme.key -game acme-slots \
    -callback-url https://acme.example/callbacks -launch-token <測試啟動網址中的 launch 參數>
task provider:check:slotdemo    # 對本機 stack 檢查我們自己的遊戲
```

| 檢查 | 需要 | 通過條件 |
|---|---|---|
| credential、clock | 遊戲商代碼與密鑰 | 簽名的 `GET /games` 被接受；時鐘差在 5 分鐘容許範圍的一半以內 |
| game、launch URL | `-game` | 遊戲屬於該遊戲商；啟動網址回應碼低於 400 |
| callback：signed、retried | `-callback-url` | 簽名的回呼得到 2xx，同一筆再送一次也是；重新導向算失敗，因為平台不會跟隨。範例的 `type` 是 `conformance_test`：遊戲商用不到的回呼也要確認收下 |
| callback：bad signature、stale time、other provider | `-callback-url` | 都被拒絕（任何非 2xx；通常是 401） |
| money | `-game` 與 `-launch-token` | 兌換（第二次兌換被拒）、錢包、扣注與其重試（同樣的回應）、結束該局的派彩、先於扣注的撤銷（沒有金額移動）、之後被拒的扣注、以 0 元的最終派彩結束該局、結算與其重試。測試玩家押 1 credit（100 分）也贏 1 credit，餘額最後回到原點 |

**測試玩家。** 測試啟動只發給保留作測試用的玩家帳號（`platformctl test-player add`、`PutTestPlayer`），其他玩家一律拒絕（`Forbidden`）。兌換啟動 token 會讓玩家永久與遊戲商建立關聯，因此不能因為打錯 ID，就把真實玩家的錢包交給還在上架中的遊戲商。每次測試啟動都會連同 `operator` 記錄在 log。`platformctl provider unlink`（`UnlinkPlayer`）可以再解除玩家與遊戲商的關聯；玩家在該遊戲商的遊戲還有未結束的局時會被拒絕（`Conflict`），因為派彩與撤銷都需要這個關聯。

money 檢查由工具自己發出呼叫，因此驗證的是遊戲商的憑證、範圍與平台的回應；遊戲商自己的遊戲伺服器，則透過測試啟動實際玩過來測試。

## 請求簽名

遊戲商 API 位於 `/api/platform/v1/provider`（遊戲商的伺服器可連到；下文的路徑都接在這個前綴之後）。每個請求帶三個標頭：

| 標頭 | 值 |
|---|---|
| `X-Provider` | 遊戲商代碼，例如 `slotdemo` |
| `X-Timestamp` | Unix 時間（秒） |
| `X-Signature` | `hex(HMAC-SHA256(secret, provider + "\n" + timestamp + "\n" + method + "\n" + path + "\n" + hex(SHA-256(body))))` |

- `path` 是實際送出的完整路徑，包含查詢字串（`/api/platform/v1/provider/wallets/42`）。
- body 依實際送出的內容雜湊；沒有 body 時雜湊空字串。
- 密鑰以交付時的文字直接使用（不解碼）。
- 時間戳與平台時鐘相差超過 5 分鐘即拒絕。在這段時間內被擷取的請求可能被重送，但不會造成任何改變，因為每個金額呼叫都是冪等的。
- 所有拒絕（未知或停權的遊戲商、沒有密鑰、簽名錯誤、時間過舊）都是同樣的 `401 Unauthorized`。

測試向量：密鑰 `secret`、遊戲商 `acme`、時間戳 `1765584000`、`POST /api/platform/v1/provider/rounds/debit`、body `{"a":1}` → `e6368a8bcf31ced29268d093790f758386034c606969eb446812d71e86bb1ec4`。

Go 實作的遊戲商可以使用 `slotdemo/pkg/providerapi`：`providerapi.Transport` 會為 `http.Client` 的每個請求簽名。

## API

| 方法 | 路徑 | Body → 回應 |
|---|---|---|
| POST | `/launch/redeem` | `{token}` → `{user_id, tv, game_code, lang, demo}`：使用掉一個啟動 token，並把玩家與遊戲商建立關聯。試玩啟動回 `demo: true`，沒有 `user_id`（見下方） |
| GET | `/wallets/:uid` | `{user_id, balance}` |
| POST | `/rounds/debit` | `{user_id, game_code, round_id, tx_id, amount}` → `{tx_id, balance, entry_id}`：扣注 |
| POST | `/rounds/credit` | `{user_id, game_code, round_id, tx_id, amount, final}` → 同上：派彩，`final` 結束這一局 |
| POST | `/rounds/rollback` | `{user_id, game_code, round_id, tx_id, ref_tx_id}` → 同上：撤銷一筆扣注 |
| POST | `/rounds/settle` | `{user_id, game_code, round_id, bet, win}` → `{balance, bet_entry_id, win_entry_id}`：一次結算整局 |
| GET | `/games` | 遊戲商自己的遊戲，含隱藏的 |
| PUT | `/games/:code` | `{name, launch_url}`：新增遊戲（隱藏）或更新名稱與啟動網址，不會改變狀態 |
| PUT | `/games/:code/icon` | 請求內容就是圖片本身（`Content-Type` 不拘）→ 遊戲（含 `icon_url`）：設定遊戲的[圖示](#遊戲圖示) |
| PUT | `/games/:code/info` | `{rtp_bp, volatility, max_win_x, description: {en, zh-TW}}` → 遊戲（含 `info`）：設定[遊戲資訊](#遊戲資訊) |

金額呼叫與其規則（以 `tx_id`、`round_id` 冪等、撤銷先於扣注、已結束的局）見 [10-platform.zh-TW.md](10-platform.zh-TW.md#扣款派彩與撤銷)。金額為 int64 的分；`user_id` 是字串。回應使用一般的封裝格式（`{data}` 或 `{error: {code, message}}`，見 [07-protocol.zh-TW.md](07-protocol.zh-TW.md)）。

**試玩啟動。** 平台網站對每款上架遊戲都提供試玩，訪客也可以玩（[11-platform-web.zh-TW.md](11-platform-web.zh-TW.md#試玩)）。它的 token 兌換結果是 `{demo: true, game_code, lang}`，沒有玩家、沒有 token 版本，也不建立任何關聯。遊戲商用自己的虛擬幣進行遊戲，且不得為它呼叫任何錢包或局的 API：沒有玩家可以呼叫。平台目前還沒有逐款遊戲的試玩開關，因此不提供試玩的遊戲商，應對試玩 session 回一個客戶端會顯示的錯誤。

**重試。** 4xx 表示呼叫被拒絕、沒有寫入任何東西：用同樣的呼叫重試會得到同樣的回應。逾時、網路錯誤或 5xx 表示結果未知：以同一個 `tx_id` 重試直到有回應，或撤銷該筆扣注。

## 遊戲圖示

每款遊戲都有一張大廳顯示的圖示：由遊戲商上傳（`PUT /provider/games/:code/icon`，和其他呼叫一樣要簽名），平台保存一份副本並自己提供。玩家的瀏覽器不會為了圖示連到遊戲商：遊戲商的伺服器掛了圖示照樣顯示，遊戲商也看不到誰在瀏覽大廳，而且玩家看到的就是上傳的那張，不會是遊戲商網址之後換上的內容。聚合平台對遊戲商送來的素材包也是這樣處理，從自己的 CDN 提供。

| 規則 | 原因 |
|---|---|
| PNG、JPEG 或 WebP，依圖片內容判斷，不看 `Content-Type` | 拒收 SVG：它可以夾帶腳本，而平台是從自己的網域提供圖示 |
| 正方形，邊長 256 到 1024 像素（建議 512 × 512） | 大廳以正方形卡片顯示 |
| 最大 256 KB | 讓大廳頁面保持輕量 |

不符合規則的圖片回 `400` 並說明原因；別家遊戲商的遊戲或不存在的遊戲回 `404`。新圖示立即取代舊的，和改名稱一樣。

玩家以 `GET /api/platform/v1/games/:code/icon?v=<版本>` 取得圖示，不需要登入（`<img>` 不會帶 token）。大廳的 `icon_url` 就是這個路徑，相對於 platform 的網域；`v` 來自圖示的 hash，所以換了圖示網址也會跟著變，瀏覽器可以永久快取每個版本（`Cache-Control: immutable`）。隱藏遊戲的圖示不提供：遊戲上架前，美術素材不公開。如果遊戲商是用其他方式寄來圖片，平台可以用 `platformctl game icon`（`SetGameIcon`）代為設定。

## 遊戲資訊

大廳的遊戲資訊對話框顯示遊戲商對自家遊戲的說明：RTP、波動度、最高贏分與一段簡介。和圖示一樣，由遊戲商提供（`PUT /provider/games/:code/info`），平台存在自己的目錄裡，大廳不會去問遊戲商。這是遊戲商對自家數學模型的說法，也就是送測認證的數字；遊戲內的規則畫面則由遊戲本身給出同樣的數字。

| 欄位 | 規則 |
|---|---|
| `rtp_bp` | 理論返還率，以基點表示，1 到 10000：`9600` 是 96.00%。用整數，兩邊之間不會有四捨五入的差異 |
| `volatility` | `low`、`medium`、`high` 或 `very_high` |
| `max_win_x` | 最高贏分，以總押注倍數表示，1 到 1,000,000 |
| `description` | 依語言的簡短說明：`en`（必填）與 `zh-TW`，各 1 到 400 字。玩家的語言沒有說明時，大廳顯示英文 |

不符合規則的資訊回 `400` 並說明原因；別家遊戲商的遊戲或不存在的遊戲回 `404`。新資訊立即取代舊的；遊戲改名（`PUT /provider/games/:code`）或管理員修改遊戲都會保留它。沒有資訊的遊戲在大廳不會有資訊按鈕。平台也可以代為設定：apply 檔的 `info`，或 `SetGameInfo`。本機環境的 onboarding 會提供 `cosmic-cascade` 的資訊，game 的測試（`TestOnboardInfo`）會檢查它的 RTP 與最高贏分和數學模型一致。

## 餘額回呼

玩家的餘額也會在遊戲商的局以外變動：儲值、後台贈點或更正，以及錢包建立時的註冊禮金。平台會通知每一家與該玩家有關聯（曾為玩家兌換啟動 token）的遊戲商，對遊戲商的 `callback_url` 送出 POST 回呼：

```json
{"event": "balance.changed", "ledger_id": "5797", "user_id": "2133", "type": "admin_adjust",
 "amount": 50000, "balance_after": 1050000, "ref_type": "admin", "ref_id": "…", "created_at": "2026-12-12T17:38:19.837Z"}
```

- **簽名方式與遊戲商自己的請求相同**：`X-Provider` 是遊戲商代碼，用它的密鑰簽名；`path` 是回呼網址的路徑與查詢字串。請用 `providerapi.Verify` 檢查，不符的一律拒絕。
- **處理完回 2xx**。其他回應、重新導向或 10 秒內沒有回應，都會在 5 秒、10 秒、20 秒……（間隔最多 10 分鐘）後重送，持續 24 小時；之後該回呼標記為 `failed`。
- **至少一次、不保證順序**：以 `ledger_id` 去重，也不要拿遲到回呼的 `balance_after` 蓋掉較新的餘額。Slot Demo 的 game 在推送給玩家前會重新讀取餘額（`GET /wallets/:uid`）。
- **在 Kubernetes 上，回呼網址要先放行。** platform 的 network policy 只讓它呼叫有列出的位址（deploy/bootstrap/base/network-policies/services.yaml，白名單）：目前是 game，給遊戲商 `slotdemo` 用。叢集外的遊戲商上架時，要在那裡的 platform egress 加上它回呼主機的位址與 port（`ipBlock`，port 443），否則回呼會逾時、重試 24 小時後變成 `failed`，`provider callbacks` 只看得到逾時。docker compose 沒有 policy。
- **只通知局以外的變動**：局的扣注、派彩與撤銷由呼叫的遊戲商自己拿到回應，其他遊戲商的局也不會通知。停權或沒有 `callback_url` 的遊戲商收不到回呼。

每筆回呼都和帳本紀錄在同一個交易中寫入，每家遊戲商一筆，因此「變動成立」與「回呼存在」必定一致。每家遊戲商的回呼由各自的送件流程處理，一次最多 10 筆同時送出，因此送給一家遊戲商的回呼不會等待另一家。

| 內部 API（`ProviderService`） | `platformctl` | |
|---|---|---|
| `ListCallbacks {code, status, limit}` | `provider callbacks CODE [--status] [--limit]` | 遊戲商最近的回呼：狀態（`pending`、`delivered`、`failed`）、嘗試次數、最後的錯誤、內容 |
| `ResendCallback {code, id}` | `provider resend CODE ID` | 重送一筆 `failed` 的回呼，再給 24 小時 |

## 範圍

| 規則 | 拒絕 |
|---|---|
| 啟動 token 只能由其遊戲的遊戲商兌換 | `401 InvalidToken`（token 仍會被用掉） |
| 局的呼叫必須是呼叫者自己的遊戲。不看遊戲狀態，所以進入維護前開始的局仍可完成 | `404 NotFound`「game not found」 |
| 遊戲商只有在為玩家兌換過啟動 token 之後才能存取該玩家 | `404 NotFound`「player not found」 |
| 遊戲代碼永遠屬於同一家遊戲商 | `409 Conflict` |

拒絕不會透露遊戲或玩家是否存在於別處，因此一家遊戲商無從得知另一家的任何資訊。

## 遊戲商自己保管的

錢由平台保管；遊戲的一切都屬於遊戲商：數學、局與盤面、功能狀態（免費遊戲）、自己的玩家 session 與自己的維護。遊戲商的 session 應該綁定它被啟動的那款遊戲，就像 game 的做法（見 [02-game-service.zh-TW.md](02-game-service.zh-TW.md)）。

平台的玩家 JWT 永遠不會到達遊戲商：遊戲商只拿到啟動 token，以及 token 代表的玩家 ID 與 token 版本。token 版本讓遊戲商能在玩家的 token 被撤銷時（封鎖、改密碼）停止遊戲；Slot Demo 的 game 從共用的 Redis 讀取，第三方遊戲商不會有這個管道。
