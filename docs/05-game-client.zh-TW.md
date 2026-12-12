# 05 遊戲客戶端（Cocos Creator）

[English](05-game-client.md) | 繁體中文

使用 **Cocos Creator 3.8 LTS**（3.8.4，TypeScript）開發的網頁遊戲，目標平台為 `web-mobile`。遊戲平台（大廳）、Slot 玩法與會員中心整合在同一個專案中。客戶端用來展示平台功能，圖形與特效保持簡單。

| 部分 | 狀態 |
|---|---|
| 登入相關畫面（登入、註冊與 Email 驗證、TOTP 第二步、忘記密碼）、大廳、遊戲連線、English / 繁體中文 | 已完成（階段 4.1） |
| Slot 畫面：盤面與消除播放、下注、自動、快速模式、Free Spin、賠率表 | 已完成（階段 4.2） |
| 會員中心（個人資料、安全設定含密碼與 TOTP、帳變紀錄、下注紀錄與單局明細）與儲值 | 已完成（階段 4.3） |

## 開發方式：程式碼建構 UI

Cocos 的 `.scene`、`.prefab` 是編輯器產生、以 UUID 互相參照的檔案，不適合手寫與 code review。因此本專案：

- 只保留**一個極簡的主場景**（`Main.scene`：Canvas 與其 Camera），入口元件 `App` 掛在 Canvas 上。
- 所有畫面（View）都在執行時以 TypeScript 建立節點（`Node`、`Label`、`Button`、`EditBox`、`Graphics`）。
- 不依賴美術素材：圖形以 `Graphics` 繪製，文字使用系統字型。

所有 UI 邏輯都在 `.ts` 檔中，可以 diff、review 與重構。設計解析度為 1280×720（橫向），其他比例以黑邊補齊。

## 目錄結構

```
app/game-client/
├── assets/
│   ├── scenes/Main.scene          Canvas + Camera，App 掛在 Canvas 上
│   └── scripts/
│       ├── App.ts                 入口：建立服務、連線事件寫入 Store、導覽、第一個畫面
│       ├── config.ts              執行期設定（window.__APP_CONFIG__），預設為本機位址
│       ├── core/                  ViewManager（畫面、Toast、對話框）、Store、i18n、format、context
│       ├── net/
│       │   ├── http.ts            fetch 封裝：回應格式、Bearer Token、換新後重送一次
│       │   ├── session.ts         Token 存於 localStorage，同時只送一個 refresh
│       │   ├── ws.ts              遊戲 WebSocket：握手、心跳、重連、以 req_id 對應 Spin
│       │   └── protocol/          frame 編解碼與訊息型別（與後端對應）
│       ├── api/                   authApi、gameApi、paymentApi
│       ├── member/                orderWatch（追蹤儲值訂單直到結束）
│       ├── slot/                  盤面座標與消除播放步驟、SlotController（Spin／自動／Free Spin 流程）
│       ├── ui/                    theme、widgets（label、button、input、panel）
│       └── views/
│           ├── auth/              LoginView、RegisterView、VerifyEmailView、MfaView、ForgotPasswordView
│           ├── lobby/             LobbyView（餘額、連線狀態、公告、遊戲列表）
│           ├── slot/              SlotView（操作區、Free Spin 面板、提示橫幅、賠率表）、GridView、符號
│           └── member/            MemberView（分頁）與個人資料、安全設定、帳變／下注紀錄（HistoryTabs）、儲值分頁
├── build-templates/web-mobile/    index.ejs（載入 config.js）與預設 config.js
├── docker/                        nginx.conf、40-generate-config.sh
├── tests/                         單元測試、e2e/（net 層對整套服務）、ui/（headless Chrome）
├── Dockerfile                     以 nginx 提供 build/web-mobile
└── settings/、package.json        Cocos 專案設定、npm 相依（@msgpack/msgpack）
```

不依賴引擎的模組（`net/`、`slot/`、`member/`、`core/format.ts`、`core/Store.ts`）不 import `cc`，因此可直接以 Node 執行測試。

## 畫面流程

```mermaid
flowchart LR
    start(["啟動"]) --> valid{"有已儲存的登入？"}
    valid -- 是 --> lobby["Lobby"]
    valid -- 否 --> login["Login"]
    login -- "已啟用 TOTP" --> mfa["MFA"] --> lobby
    login --> lobby
    login -- "Email 尚未驗證" --> verify
    login -.->|沒有帳號| register["Register"] --> verify["VerifyEmail"] --> lobby
    login -.->|忘記密碼| forgot["ForgotPassword"] --> login
    lobby --> slot["Slot"]
    lobby --> member["MemberCenter"]
    lobby -->|儲值| member
```

- 有已儲存的登入時直接進入大廳；若 Token 已失效，第一個請求或連線握手會結束登入，回到登入畫面並顯示提示。
- 以尚未驗證的 Email 登入（密碼正確）時，會重寄驗證碼並進入驗證畫面。
- 收到 `Kicked` 時顯示對話框：`duplicate_login` 提供**在此繼續**（重新連線，會踢掉另一個分頁），`maintenance` 與 `admin` 提供**重新連線**，`banned` 直接結束登入。被踢後客戶端不會自行重連。

### 由平台網站啟動（4.6.2 階段）

以 `?launch=<token>&lang=<en|zh-TW>` 開啟時（見 [11-platform-web.zh-TW.md](11-platform-web.zh-TW.md#遊戲啟動)），客戶端會略過上述畫面：先從網址列移除 token，再用它換取遊戲 session（`POST /api/game/v1/sessions`），並以指定的語言進入 Slot。遊戲 session token 存在 `sessionStorage` 的 `slotdemo.game`，與登入玩家的 token 分開，只屬於該分頁，重新整理後仍可繼續遊戲。**大廳** 會關閉分頁。客戶端也會對父頁面送出 `{type: "close"}`，但要到 4.6.3 改用 iframe 後才送得到平台網站：在新分頁中，平台網站已切斷 `opener`，訊息不會送達，平台網站改在玩家回到它的分頁時重新讀取餘額。session 結束或啟動 token 被拒時，會顯示訊息請玩家回到平台網站重新按下開始遊戲。4.6.3 會移除登入流程。

## Slot 畫面（階段 4.2）

| 元素 | 行為 |
|---|---|
| 6×5 盤面 | 舊符號落出，結果盤面逐軸落下 |
| 消除掉落 | 依 `cascades` 逐步播放：中獎格跳動後消失 → 上方符號落下 → 新符號由上方補入；贏分表累加每一步 |
| 倍數球 | 金色能量球顯示倍數。本局套用倍數時能量球跳動，贏分表顯示乘上倍數後的金額；Free Spin 中倍數會累積 |
| 黑洞 | 有 Scatter 獎金時，消除結束後黑洞跳動 |
| 下注 | 總注 `−`/`+`，選項來自 `GET /games/:code`（由後台設定）；Spin 與 Free Spin 期間鎖定 |
| Spin / 自動 | 單次，或自動 10/50/100 局（Spin 按鈕變成 **停止（n）**）。餘額不足、Spin 錯誤、觸發 Free Spin、單局贏分達總注 20 倍以上時自動停止 |
| Free Spin | 觸發時顯示橫幅，接著以觸發時的總注自動進行。面板顯示剩餘次數、累積倍數與免費遊戲贏分；再觸發會增加次數；結束時以橫幅顯示總贏分。先前未完成的次數（大廳標示、`Welcome`）會在進入 Slot 時繼續 |
| 快速模式 | 縮短動畫與每局之間的停頓 |
| 賠率表 | 由 `GET /games/:code` 取得：目前總注的賠付、規則、Scatter 賠付、最高贏分、RTP |

**伺服器權威**：客戶端不計算任何輸贏，只播放伺服器回傳的結果（`slot/grid.ts` 把 `SpinResult` 轉成動畫步驟，且一律以伺服器的 `grid_after` 為準）。`SpinResult.balance` 已包含贏分，因此畫面會先顯示扣掉贏分的餘額，直到播放完才加上；播放期間推播的儲值仍會立即顯示。等待結果期間顯示的餘額保持不變，因此重連時的 `Welcome`（可能已包含這局）不會提前顯示贏分。

- Spin 進行中會鎖定「回大廳」與切換語言（兩者都會重建畫面）。
- 斷線時尚未收到結果的 Spin 會在重連後以同一個 `req_id` 重送，畫面會等待結果而不是直接失敗。

## 會員中心（階段 4.3）

大廳的 **會員中心** 開啟個人資料分頁，**儲值** 直接開啟儲值分頁。

| 分頁 | 內容 |
|---|---|
| 個人資料 | Email、狀態、兩步驟驗證狀態、註冊時間、上次登入（`GET /me`）；修改暱稱（`PATCH /me`，2–32 個字元） |
| 安全設定 | 變更密碼（`POST /me/password`）：其他所有登入都會被登出，目前這個以回傳的新 token 繼續。兩步驟驗證：**開始設定** 會以每四個字元一組顯示金鑰，供手動輸入驗證器 App（客戶端不繪製圖片，因此沒有 QR code），輸入驗證碼即可啟用；已啟用時輸入驗證碼即可停用 |
| 帳變紀錄 | platform `GET /api/platform/v1/wallet/ledger`，每頁 10 筆，可依類型篩選（下注、派彩、退款、儲值、註冊禮金、人工調整） |
| 下注紀錄 | `GET /rounds`，每頁 10 筆；點局號開啟 `GET /rounds/:id`，顯示押注、贏分、消除次數、倍數、黑洞數與初始盤面 |
| 儲值 | 方案來自 `GET /packs`。**購買** 建立訂單（`POST /orders`）；**開啟付款頁面** 在新視窗開啟 `pay_url`（模擬付款頁）。瀏覽器只允許在點擊時開新視窗，因此用按鈕，而不是在請求完成後跳出視窗。之後每 2 秒查詢 `GET /orders/:id`（最多 10 分鐘），直到訂單入帳、失敗或逾期，並列出最近的儲值 |

餘額本身由 payment 在 platform 入帳後 game 推播的 `BalanceUpdate` 更新；不論玩家在哪個畫面，App 都會為儲值、人工調整或退回的下注顯示提示。客戶端從不將訂單標為已付款，只有金流商回呼 payment 服務才會。

## 網路

| 功能 | 方式 |
|---|---|
| 登入、查詢、儲值 | REST（`http.ts`）。遇到 `TokenExpired` 時換新一次並重送。同時發出的請求共用同一次 refresh：Refresh Token 會輪替，同一個送兩次會被視為重用而撤銷整個 family |
| Spin、餘額推播、踢線通知 | WebSocket（`ws.ts`）；Hello 握手帶 Access Token，由平台啟動時則帶遊戲 session token |
| 心跳 | 每 15 秒 Ping，45 秒沒有收到任何 frame 視為斷線 |
| 重連 | 指數退避（1s → 30s）。重連後的 `Welcome` 會重新同步餘額與 Free Spin 狀態 |
| 連線上的 Token 過期或被撤銷 | 換新一次並立即重連；auth 拒絕換新時結束登入 |
| 冪等 | 每次 Spin 產生 `req_id`（24 個十六進位字元）；斷線時尚未收到結果的 Spin 會在重連後以同一個 `req_id` 重送 |

Token 儲存在 `localStorage`（網頁遊戲的折衷；Access Token 短效，Refresh Token 有輪替與重用偵測）。

語言依瀏覽器設定（`zh*` → 繁體中文，其他 → English），各畫面都可切換，選擇保存在 `localStorage`。錯誤訊息依穩定的錯誤 `code` 顯示，不使用伺服器的 `message`。

## 建置與部署

- **開發**：用 Cocos Creator 3.8.4 開啟 `app/game-client`，以編輯器預覽（`http://localhost:7456`）。沒有 `config.js` 時，客戶端使用 docker-compose 的連接埠（auth 8081、game 8082 / WebSocket 8083、payment 8086、platform 8087）。
- **建置**：`task client:build` 執行 Cocos CLI（`COCOS_CREATOR` 可指定編輯器路徑；`task client:build -- debug=true` 為 debug 建置）。CLI 成功時的結束碼是 36。Cocos 建置需要桌面環境，因此在開發機上建置，不在 CI 容器中建置。
- **提供**：`task client:up` 以 `build/web-mobile` 建立 nginx 映像，於 `http://localhost:5173` 提供（compose profile `client`，後端整套服務不需要 Cocos）。容器啟動時，`40-generate-config.sh` 依 `AUTH_URL`、`GAME_URL`、`PAYMENT_URL`、`PLATFORM_URL`、`GAME_WS_URL` 產生 `config.js`（compose 由 `CLIENT_*_URL` 設定，預設為主機連接埠）。

## 測試

| 指令 | 內容 |
|---|---|
| `task client:test` | `tsc` 型別檢查（需要編輯器開啟或建置一次產生的 `temp/`）與單元測試（Node test runner，透過 `tsx`）：frame 編解碼、msgpack payload、HTTP 回應格式與換新、session、連線的握手／心跳／退避／重送／踢線／登入失效（假 WebSocket 與模擬計時器）、格式化與驗證、消除的格子位移與播放步驟、Slot 流程（下注、自動停止、Free Spin、繼續未完成次數、錯誤），以假的 presenter 測試、訂單輪詢 |
| `task client:e2e` | 以客戶端本身的 `net/` 程式對執行中的服務測試：登入與錯誤碼、refresh 輪替、`Welcome`、msgpack 解碼的 Spin 結果、透過第二條連線（會踢掉第一條）的冪等重送、握手被拒、大廳的 `games_state`、遊戲設定、帳變與下注紀錄分頁、單局明細、暱稱、TOTP 設定、儲值方案與訂單 |
| `task client:ui` | 以 headless Chrome 操作已部署的客戶端（`?uitest=1` 會開放 `window.slotDemo`）：註冊、以 Mailpit 的驗證碼驗證、大廳、登出、錯誤與正確密碼、被第二次登入踢線、在此繼續、切換語言。`slot.flow.mjs`：大廳 → Slot、賠率表、下注、Spin（餘額須與 platform 錢包一致）、快速模式、自動中途停止、回大廳。`member.flow.mjs`：暱稱、啟用兩步驟驗證（由畫面上的金鑰計算驗證碼）、變更密碼、下注紀錄與單局明細、帳變紀錄、透過模擬付款頁完成儲值（提示與已入帳的訂單），最後以新密碼與 TOTP 驗證碼重新登入。`CHROME_PATH`、`CLIENT_URL`；截圖存到 `UI_SHOTS`（預設為暫存目錄） |

## 引擎注意事項

- **非陣列的展開**：Cocos 建置以 loose 模式的 Babel 編譯 TypeScript，`[...x]` 會變成 `[].concat(x)`，只有陣列才正確：字串、`Set` 或 iterator 會變成只有一個元素的陣列。請改用 `Array.from(x)`。Node 測試看不到這個問題，UI 測試可以。
- **npm 套件**：Cocos 的打包器看不到 `@msgpack/msgpack` CommonJS 入口的具名匯出，因此 `messages.ts` 以路徑匯入其 ESM 版本（`@msgpack/msgpack/dist.esm/index.mjs`，型別由 `types/msgpack.d.ts` 提供）。
- **Label**：以獨立貼圖繪製的 Label 會在整個區域顯示淡淡的方框。一般字重的 Label 使用 `CacheMode.CHAR`（共用字形圖集，沒有方框，但不支援粗體）；粗體 Label 維持預設模式。`label()` 最後才設定 cache mode：改變它會立即排版，而預設的 overflow 會把節點寬度改成文字寬度，換行時就會以這個寬度為準。
- **EditBox**：會沿用名為 `TEXT_LABEL` / `PLACEHOLDER_LABEL` 的子節點，並以左上角（anchor 0, 1）排版；`ui/widgets.ts` 先建立並設定好這兩個節點。
