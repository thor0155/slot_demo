# 11 平台前端（React）與遊戲啟動

[English](11-platform-web.md) | 繁體中文

> **4.5.3 階段已完成**（遊戲目錄，見 [10-platform.zh-TW.md](10-platform.zh-TW.md#大廳遊戲目錄與公告)）。**4.6 階段規劃中**：本頁其餘內容是計畫，完成後即作為正式說明。

目前 Cocos 客戶端同時是平台（登入、大廳、會員中心、儲值）與遊戲。業界的平台會把兩者分開：**平台網站**是一般的網頁應用，負責玩家帳號、錢包與收銀台，並列出遊戲；每款**遊戲**則是遊戲商自己的前端，透過帶有一次性 token 的**啟動網址**開啟。本階段採用同樣的做法：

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
    G->>P: POST /internal/v1/launch/redeem {token}
    P->>P: 刪除 token（只能用一次）；tv ≠ auth:tv:{uid} 時拒絕
    P-->>G: {user_id, tv, game_code, lang}
    G-->>C: 遊戲 session token（game 簽發的 JWT，2 小時，帶 tv）
    C->>G: WS Hello {遊戲 session token}，之後照常 spin
```

- 啟動 token 是隨機、一次性、短效的，網址外洩也沒什麼用處；網址中不會帶玩家的 auth token。
- 遊戲 session token 只由 game 簽發與驗證（game 自己的 Ed25519 金鑰）。它帶的是發起啟動的那顆玩家 JWT 的 token version（`tv`），而不是之後才讀到的值：platform 把這個 `tv` 和啟動 token 一起存起來，兌換時若 `auth:tv:{uid}` 已經改變就拒絕，否則回傳給 game。每次 spin 仍會比對 session 的 `tv` 與 `auth:tv:{uid}`，因此封鎖或改密碼都會讓遊戲中斷；即使啟動 token 是用偷來的 access token 取得、並在改密碼之後才兌換也一樣。
- platform 發出 token 前，會先確認遊戲在目錄中可用（`games.status`、維護模式）。
- 遊戲頁面以 `postMessage {type: "close"}` 通知外層頁面關閉，平台網站隨即重新讀取餘額。

## 階段

| 階段 | 範圍 |
|---|---|
| **4.5.3** 平台遊戲目錄（已完成） | platform 新增 `games`（code、name、status、sort）與 `announcements` 資料表；`GET /api/platform/v1/lobby`（遊戲、公告、餘額）；供 admin（階段 5）編輯的內部 API。game 的 `/lobby` 保留到 4.6.3 |
| **4.6.1** platform-web | `app/platform-web`：Vite + React + TypeScript、React Router、TanStack Query、i18n（en / zh-TW）、純 CSS（維持精簡的畫面）。含 TOTP 的登入、註冊與 Email 驗證、重設密碼、大廳、會員中心（個人資料、安全設定、帳變紀錄、來自 platform 局紀錄的下注紀錄）、透過 payment 儲值。nginx 映像在啟動時產生 `config.js`，compose 服務使用 port 5175。這個階段的 **開始遊戲** 仍照舊開啟 Cocos 客戶端 |
| **4.6.2** 遊戲啟動 | `games.launch_url`，以及 platform 的啟動 API 與 Redis token；game 的 `POST /sessions`、自己的 session 金鑰，以及以遊戲 token 進行的 WS 握手；game-client 改從 `?launch=` 啟動 |
| **4.6.3** 只剩遊戲 | game-client 移除登入、大廳、會員中心與儲值畫面（以及 `auth`、`platform`、`payment` API）；平台網站以 iframe 開啟遊戲；儲值等餘額推播照舊透過遊戲的 WebSocket 送達。移除 game 的 `/lobby`。含盤面的下注紀錄留在遊戲內（遊戲內的紀錄面板） |

每個階段一個 PR。4.5.3 與 4.6.1 都不會改變玩家在 Cocos 客戶端看到的內容，兩者先後順序可以互換。

## 決策

| 問題 | 選擇 | 原因 |
|---|---|---|
| 框架 | React + Vite + TypeScript | 與階段 5 的管理後台使用同一套技術 |
| 伺服器資料 | TanStack Query | 內建快取、重試與回到頁面時重新讀取，不必自己寫 effect |
| 瀏覽器中的 token | access token 放記憶體，refresh token 放 `localStorage`，與目前 Cocos 客戶端相同 | 改用 `HttpOnly` cookie 需要 auth 設定 cookie 並處理 CSRF，列為之後的強化項目 |
| 嵌入遊戲 | 在平台網站中使用 iframe | 玩家留在平台的頁面與頁首；手機版可改為整頁開啟 |
| 下注紀錄 | 平台顯示自己的局紀錄（下注、派彩、時間），盤面回放留在遊戲內 | 平台管錢、遊戲管遊戲細節，與真實平台和遊戲商的分工相同 |
| 遊戲中的餘額 | 遊戲以 spin 結果與推播顯示；平台網站在回到頁面與關閉遊戲時重新讀取 | Demo 不需要第二條推播通道 |
| 測試 | 元件用 Vitest + Testing Library；瀏覽器流程用 Playwright 搭配已安裝的 Chrome（不另外下載瀏覽器） | 取代移走那些畫面的 Cocos UI 流程測試 |

## 不在範圍內

- 第二款遊戲或第二家遊戲商（目錄已支援，一款遊戲足以展示流程）。
- 伺服器端渲染與 SEO。
- 把 refresh token 改放 cookie（見上方）。
