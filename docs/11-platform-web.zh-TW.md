# 11 平台前端（React）與遊戲啟動

[English](11-platform-web.md) | 繁體中文

> **4.5.3 至 4.6.4 階段已完成**：遊戲目錄（見 [10-platform.zh-TW.md](10-platform.zh-TW.md#大廳遊戲目錄與公告)）、平台網站、遊戲啟動，以及只剩遊戲、在 iframe 中開啟的客戶端（見下文）。**4.6.4** 讓遊戲透過遊戲商上架（[13-provider-integration.zh-TW.md](13-provider-integration.zh-TW.md)）；4.6.4a、4.6.4b 與 4.6.4c 已完成。

在 4.6 階段之前，Cocos 客戶端同時是平台（登入、大廳、會員中心、儲值）與遊戲。業界的平台會把兩者分開：**平台網站**是一般的網頁應用，負責玩家帳號、錢包與收銀台，並列出遊戲；每款**遊戲**則是遊戲商自己的前端，透過帶有一次性 token 的**啟動網址**開啟。本階段採用同樣的做法：

- **platform-web**（新增，React）：登入、大廳、會員中心、儲值，呼叫 auth、platform 與 payment。
- **game-client**（Cocos）：只剩 Slot 遊戲本身，由平台網站以啟動網址開啟，只呼叫 game。
- **game** 不再直接信任平台的玩家 token：它向 platform 兌換啟動 token，再發出自己的遊戲 session。

```mermaid
flowchart LR
    web["platform-web（React）<br/>登入、大廳、會員、儲值"]
    cocos["game-client（Cocos）<br/>只有 Slot"]
    auth["auth"]
    platform["platform"]
    payment["payment"]
    game["game"]
    web -- "/api/auth" --> auth
    web -- "/api/platform<br/>錢包、遊戲目錄、啟動" --> platform
    web -- "/api/payment" --> payment
    web -- "開啟啟動網址<br/>（iframe）" --> cocos
    cocos -- "兌換啟動 token、WS spin" --> game
    game -- "internal：兌換、扣款/派彩" --> platform
```

## 平台網站（4.6.1）

`app/platform-web` 是 Vite + React + TypeScript 應用程式，使用 React Router 與 TanStack Query。文字提供英文與繁體中文，預設跟隨瀏覽器，也可在頁首切換。介面使用 Ant Design 6，風格與 admin-web 一致：主題（紫色主色、深色頁首）集中在 `src/theme.ts`，antd 的語系跟著所選語言切換，另以少量 `styles.css` 處理版面、大廳遊戲卡片與手機版頁首。

| 路由 | 頁面 |
|---|---|
| `/login`、`/register`、`/forgot` | 含 TOTP 步驟的登入（也可改用救援碼）、以 Email 驗證碼註冊、重設密碼。以未驗證的 Email 登入時，驗證碼步驟直接顯示在登入頁；密碼只留在頁面的 state，不會進入 URL 或 history state。未登入時造訪大廳與試玩以外的路由都會被導到 `/login`；左上角的 **遊戲** 回到大廳 |
| `/` | 大廳，資料來自 `GET /api/platform/v1/lobby`（未登入時為 `GET /api/platform/v1/games`，內容相同但沒有餘額，上方列有登入與註冊）：公告與遊戲，每款遊戲是一張卡片，顯示遊戲商提供的圖示（沒有圖示時顯示名稱第一個字）。**開始遊戲** 開啟 `/play/:code`（未登入時先登入，再開啟遊戲）；**試玩** 開啟 `/demo/:code`；維護中的遊戲改顯示標籤。遊戲商有提供[遊戲資訊](13-provider-integration.zh-TW.md#遊戲資訊)的遊戲會有 ⓘ 按鈕：開啟對話框，顯示簡介（目前語言沒有時顯示英文）、RTP、波動度、最高贏分，以及開始遊戲 |
| `/play/:code` | 在平台網站上方列下方的 iframe 中玩遊戲（4.6.3 階段，見[在 iframe 中遊戲](#在-iframe-中遊戲463)） |
| `/demo/:code` | 同上，以[試玩](#試玩)進行，不論是否登入 |
| `/member/profile`、`/member/security` | 暱稱、密碼、TOTP 設定與移除。啟用 TOTP 後顯示 10 組救援碼一次，可複製、下載（文字檔）或列印（紙上只有救援碼和帳號 Email）。要關閉時，救援碼清單會先隱藏，玩家須從保存的那份輸入隨機指定的一組；輸入錯誤會繼續要求，也可以重新顯示清單。比對在瀏覽器進行，規則與 auth 相同（忽略大小寫、連字號與空白，O 視為 0，I/L 視為 1）；救援碼不會存在瀏覽器裡。TOTP 啟用期間顯示剩餘救援碼數量（剩 3 組以下會提醒），可用 App 驗證碼重新產生一組，並可用 App 驗證碼或救援碼停用 TOTP。以救援碼登入後會直接開啟此頁，在時間窗口結束前（頁面會顯示時間）可以設定新的驗證器取代遺失的那一個。時間窗口的 token 隨 session 保存，Token refresh 後仍保留，登出即失效 |
| `/member/wallet` | 帳變紀錄，可依類型篩選，每頁 10 筆 |
| `/member/bets` | 局紀錄，來自 `GET /api/platform/v1/rounds` |
| `/member/topup` | payment 的儲值方案；每 2 秒輪詢訂單，直到入帳、失敗或逾期。入帳後頁首餘額與錢包頁面會重新整理。頁面顯示儲值上限內還能儲值多少，超過的方案會標示而不提供購買 |
| `/member/limits` | 各區間（24 小時、7 天、30 天）的儲值上限：上限、已用、剩餘，以及待生效的調高與生效時間。玩家在此設定或取消自訂上限（見 [03-payment.zh-TW.md](03-payment.zh-TW.md#儲值上限)） |

**Token。** access token 只存在記憶體中。refresh token 與使用者資料存在 `localStorage`，因此重新整理頁面或開新分頁仍保持登入：頁面載入後的第一個請求會先 refresh。refresh token 會輪替，用同一個 token 再 refresh 一次會被視為重複使用，並撤銷整個 family。因此同時發出的請求共用同一次 refresh；跨分頁則以 Web Lock 讓 refresh 依序進行，每次都先從 storage 讀取最新的 token。各分頁透過 `storage` 事件同步：在一個分頁登出，所有分頁都會登出。收到 `TokenExpired` 的請求會 refresh 一次後重試。伺服器拒絕的 refresh（4xx）會結束登入狀態；網路錯誤則保留。

**語言。** 英文或繁體中文：一開始依瀏覽器語言（`zh*` → 繁體中文），之後依頁首的選擇，存在 `localStorage`（`slotdemo.platform.lang`）。文字放在 `src/locales/en.json` 與 `src/locales/zh-TW.json`，使用 i18next；錯誤依 `code` 顯示（[07-protocol.zh-TW.md](07-protocol.zh-TW.md#文字與翻譯)）。

**執行期設定。** nginx 映像在容器啟動時，依 `AUTH_URL`、`PLATFORM_URL`、`PAYMENT_URL` 產生 `config.js`（`window.__APP_CONFIG__`），同一個映像可用於各個環境。值為空時沿用 localhost 上的 docker-compose 預設。compose 中以 `WEB_AUTH_URL`、`WEB_PLATFORM_URL`、`WEB_PAYMENT_URL` 設定。遊戲的位址不在其中：那是 platform 遊戲目錄中該遊戲的 `launch_url`。網站只能嵌入 `GAME_ORIGINS` 的遊戲，也就是各 launch URL 的 origin（compose 為 `WEB_GAME_ORIGINS`，預設 `http://localhost:5173`），所以新的遊戲主機也要加進這裡；同一個啟動腳本會依這些 URL 產生網站的 Content Security Policy（[08-infrastructure.zh-TW.md](08-infrastructure.zh-TW.md#gateway-的限流與標頭)）。nginx 會把不存在的路徑都導向 `index.html`（前端路由），且不快取 `config.js`。

```bash
task web:dev           # Vite 開發伺服器 http://localhost:5175（需先以 task backend:up 啟動後端；task docker:up 會以建置好的網站占用此埠）
task web:test          # 型別檢查與單元測試（session、HTTP refresh、i18n、以 TOTP 或救援碼登入、安全設定頁的救援碼、大廳、遊戲頁）
task web:up            # nginx 映像 http://localhost:5175（compose profile web）
task web:test:browser  # 以已安裝的 Chrome 執行 Playwright：訪客的大廳與試玩啟動（不送 token、試玩的遊戲 session、連線有回應），接著開始遊戲要求先登入；註冊、大廳、帳變、儲值、重新整理、登出再登入、在 iframe 中開始遊戲與關閉；TOTP 與救援碼（下載、列印、輸入一組確認、以救援碼登入、更換驗證器、重新產生、以救援碼停用）
```

## 遊戲啟動

```mermaid
sequenceDiagram
    participant W as platform-web
    participant P as platform
    participant C as game-client
    participant G as game
    W->>P: POST /api/platform/v1/games/:code/launch（玩家 token）
    P->>P: 在 Redis 建立一次性啟動 token（60 秒；玩家、玩家 JWT 的 token version tv、遊戲、語言）
    P-->>W: {url: "{遊戲的 launch_url}?launch=…&lang=…"}
    W->>C: 以 iframe 開啟網址
    C->>G: POST /api/game/v1/sessions {launch_token}
    G->>P: POST /provider/launch/redeem {token}（簽名）
    P->>P: 刪除 token（只能用一次）；tv ≠ auth:tv:{uid} 時拒絕
    P-->>G: {user_id, tv, game_code, lang}
    G-->>C: 遊戲 session token（game 簽發的 JWT，2 小時，帶 tv）
    C->>G: WS Hello {遊戲 session token}，之後照常 spin
```

- 啟動 token 是隨機、一次性、短效的，網址外洩也沒什麼用處；網址中不會帶玩家的 auth token。
- 遊戲 session token 只由 game 簽發與驗證（game 自己的 Ed25519 金鑰）。它帶的是發起啟動的那顆玩家 JWT 的 token version（`tv`），而不是之後才讀到的值：platform 把這個 `tv` 和啟動 token 一起存起來，兌換時若 `auth:tv:{uid}` 已經改變就拒絕，否則回傳給 game。每次 spin 仍會比對 session 的 `tv` 與 `auth:tv:{uid}`，因此封鎖或改密碼都會讓遊戲中斷；即使啟動 token 是用偷來的 access token 取得、並在改密碼之後才兌換也一樣。
- platform 發出 token 前，會先確認遊戲在目錄中可用（`games.status`、維護模式）。
- 遊戲頁面以 `postMessage {type: "close"}` 通知外層頁面關閉，平台網站隨即移除 iframe 並重新讀取餘額。

### 實作方式（4.6.2）

- **遊戲目錄。** `games.launch_url` 是遊戲的前端位址。migration 把 `cosmic-cascade` 指向本機的遊戲客戶端 `http://localhost:5173`；其他環境以 `platformctl game put`（`--launch-url`）或在上架檔案中設定。沒有啟動網址的遊戲無法啟動。網址可以自帶 query，啟動時會在後面加上 `launch` 與 `lang`。
- **啟動。** `POST /api/platform/v1/games/:code/launch`，body 為 `{lang}`（`en` 或 `zh-TW`，預設 `en`），回傳 `{url, expires_in: 60}`。隱藏、不存在或沒有啟動網址的遊戲回 `404 NotFound`；維護中的遊戲回 `503 Maintenance`。token 為 32 個隨機位元組；Redis 以 `platform:launch:{token 的 SHA-256}` 保存 `{user_id, tv, game_code, lang}`，因此 Redis 的副本裡沒有可用的 token。
- **兌換。** `POST /api/platform/v1/provider/launch/redeem {token}`，由遊戲的遊戲商簽名（[13-provider-integration.zh-TW.md](13-provider-integration.zh-TW.md)），以一個步驟讀取並刪除該 key（`GETDEL`），再比對 `tv` 與 `auth:tv:{uid}`。所有拒絕都回 `401 InvalidToken`，其他遊戲商遊戲的 token 也一樣。兌換成功會讓玩家與該遊戲商建立關聯。這裡不再檢查遊戲狀態：啟動時已檢查過（最多一分鐘前），而 game 每次 spin 都會檢查自己的維護設定。
- **遊戲 session。** `POST /api/game/v1/sessions {launch_token}` 不需要另外的 token，每個 IP 每分鐘限 30 次。回傳 `{token, token_type, expires_in: 7200, user_id, game_code, lang}`；platform 拒絕的 token 回 `401 InvalidToken`。token 以 `game-jwt.key` 簽發（issuer `slotdemo-game`、audience `game-session`）。game 的 REST API 與 WebSocket `Hello` 都接受它；從 4.6.3 起只接受它（auth 的玩家 token 回 `401 InvalidToken`）。platform 不接受遊戲 session token。
- **遊戲客戶端。** 以 `?launch=` 開啟時，會先從網址列移除 token 與語言，再建立 session 並進入 Slot。session token 與它的遊戲存在 `sessionStorage`，只屬於該分頁，重新整理後仍可繼續遊戲。session 結束時，客戶端會請玩家回到平台網站重新按下開始遊戲。

### 在 iframe 中遊戲（4.6.3）

- **遊戲頁。** `/play/:code` 每次進入只向 platform 取得一次啟動網址，並在平台網站上方列下方以 iframe 顯示遊戲（16:9，遊戲的 1280×720 版面依頁寬縮放），餘額與選單都保持在畫面上。**回到大廳** 也能離開。
- **Sandbox。** iframe 設定 `sandbox="allow-scripts allow-same-origin"`：遊戲可以執行腳本並保有自己的 origin（它的 `sessionStorage` 與對 game 的 CORS 呼叫都需要），但不能開啟彈出視窗，也不能把平台網站的頁面導走。
- **關閉訊息。** 平台網站只接受來自自己遊戲 iframe（`event.source` 是 iframe 的 window）且來自啟動網址 origin 的 `{type: "close"}`。收到後回到大廳，iframe 隨之移除，遊戲的連線也結束。不論玩家以何種方式離開遊戲頁（關閉訊息、返回連結、瀏覽器上一頁或上方列連結），網站都會重新讀取錢包、大廳、帳變與下注紀錄。訊息不含機密，因此遊戲以 `*` 為目標送出。
- **只剩遊戲。** Cocos 客戶端不再有登入、大廳、會員中心與儲值畫面，只呼叫 game（見 [05-game-client.zh-TW.md](05-game-client.zh-TW.md)）。它保留下注紀錄面板：單局盤面屬於遊戲細節，平台網站的下注紀錄則以金額列出同樣的局。
- **game。** 只接受自己的 session token；`GET /api/game/v1/lobby` 已移除（大廳屬於 platform）。
- **手機。** 手機上使用同一個頁面；也可以改為整頁開啟啟動網址（客戶端會關閉自己的分頁），但平台網站目前還沒有這麼做。

### 試玩

階段 11.4：每款上架遊戲都可以不登入、用虛擬幣試玩。

- **啟動。** `POST /api/platform/v1/games/:code/demo {lang}` 不需要 token（每個 IP 每分鐘 30 次），回傳和一般啟動一樣的啟動網址。它的一次性票證是 `{demo: true, game_code, lang}`：沒有玩家、沒有 token 版本。兌換後不會把任何人與遊戲商建立關聯（[13-provider-integration.zh-TW.md](13-provider-integration.zh-TW.md#api)）。
- **遊戲。** game 開一個試玩 session，附自己的虛擬錢包，起始 10,000.00 credits，隨 session 到期（[02-game-service.zh-TW.md](02-game-service.zh-TW.md#試玩)）。沒有任何 spin 會進到 platform 的錢包、帳本、局紀錄或報表。客戶端顯示 DEMO 標章、隱藏下注紀錄，虛擬幣用完時提供補充（[05-game-client.zh-TW.md](05-game-client.zh-TW.md)）。
- **網站。** 遊戲頁相同，另外顯示「試玩・虛擬幣」標籤。登入後每張卡片與資訊對話框都有兩個按鈕；上方列的餘額仍是真實餘額。
- **限制。** 每款上架遊戲都會提供試玩：平台還沒有逐款遊戲的開關，不提供試玩的遊戲商會需要它。

## 階段

| 階段 | 範圍 |
|---|---|
| **4.5.3** 平台遊戲目錄（已完成） | platform 新增 `games`（code、name、status、sort）與 `announcements` 資料表；`GET /api/platform/v1/lobby`（遊戲、公告、餘額）；供 admin（階段 5）編輯的內部 API。game 的 `/lobby` 保留到 4.6.3 |
| **4.6.1** platform-web（已完成） | `app/platform-web`：Vite + React + TypeScript、React Router、TanStack Query、i18n（en / zh-TW）、純 CSS（維持精簡的畫面；之後改用 Ant Design）。含 TOTP 的登入、註冊與 Email 驗證、重設密碼、大廳、會員中心（個人資料、安全設定、帳變紀錄、來自 platform 局紀錄的下注紀錄）、透過 payment 儲值。nginx 映像在啟動時產生 `config.js`，compose 服務使用 port 5175。這個階段的 **開始遊戲** 仍照舊開啟 Cocos 客戶端 |
| **4.6.2** 遊戲啟動（已完成） | `games.launch_url`，以及 platform 的啟動 API 與 Redis token；game 的 `POST /sessions`、自己的 session 金鑰，以及以遊戲 token 進行的 WS 握手；game-client 改從 `?launch=` 啟動 |
| **4.6.3** 只剩遊戲（已完成） | game-client 移除登入、大廳、會員中心與儲值畫面（以及 `auth`、`platform`、`payment` API）；平台網站以 iframe 開啟遊戲；儲值等餘額推播照舊透過遊戲的 WebSocket 送達。game 只接受遊戲 session token，並移除 `/lobby`。含盤面的下注紀錄留在遊戲內（遊戲內的紀錄面板） |
| **4.6.4a** 遊戲商（已完成） | `providers` 與 `games.provider_code`；簽名的遊戲商 API（兌換、錢包、扣款、派彩、撤銷、結算、自己的遊戲），只限遊戲商自己的遊戲與它被送來的玩家；game 以遊戲商 `slotdemo` 呼叫；遊戲 session 綁定遊戲，客戶端依 session 開啟對應遊戲。見 [13-provider-integration.zh-TW.md](13-provider-integration.zh-TW.md) |
| **4.6.4b** 餘額回呼（已完成） | platform 把局以外的餘額變動（儲值、人工調整）以簽名回呼送給遊戲商，重試到對方收下為止；game 改收回呼，不再訂閱 NATS |
| **4.6.4c** 上架工具（已完成） | `providerctl`，現為 `platformctl`（透過內部 API 上架，並可為尚未上架的遊戲發出測試啟動）與 `providercheck`（遊戲商對平台執行的串接檢查工具） |

每個階段一個 PR。4.5.3 與 4.6.1 都不會改變玩家在 Cocos 客戶端看到的內容，兩者先後順序可以互換。

## 決策

| 問題 | 選擇 | 原因 |
|---|---|---|
| 框架 | React + Vite + TypeScript | 與階段 5 的管理後台使用同一套技術 |
| 伺服器資料 | TanStack Query | 內建快取、重試與回到頁面時重新讀取，不必自己寫 effect |
| 瀏覽器中的 token | access token 放記憶體，refresh token 放 `localStorage`，與目前 Cocos 客戶端相同 | 改用 `HttpOnly` cookie 需要 auth 設定 cookie 並處理 CSRF，列為之後的強化項目 |
| 嵌入遊戲 | 在平台網站中使用 iframe | 玩家留在平台的頁面與頁首；手機版可改為整頁開啟 |
| 下注紀錄 | 平台顯示自己的局紀錄（下注、派彩、時間），盤面回放留在遊戲內 | 平台管錢、遊戲管遊戲細節，與真實平台和遊戲商的分工相同 |
| 遊戲中的餘額 | 遊戲以 spin 結果與推播顯示；平台網站在回到頁面與離開遊戲時重新讀取 | Demo 不需要第二條推播通道 |
| 測試 | 元件用 Vitest + Testing Library；瀏覽器流程用 Playwright 搭配已安裝的 Chrome（不另外下載瀏覽器） | 取代移走那些畫面的 Cocos UI 流程測試 |

## 不在範圍內

- 伺服器端渲染與 SEO。
- 把 refresh token 改放 cookie（見上方）。
