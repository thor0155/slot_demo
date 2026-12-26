# 05 遊戲客戶端（Cocos Creator）

[English](05-game-client.md) | 繁體中文

使用 **Cocos Creator 3.8 LTS**（3.8.4，TypeScript）開發的網頁遊戲，目標平台為 `web-mobile`。從 4.6.3 起它**只負責遊戲**：登入、大廳、會員中心與儲值都屬於平台網站（[11-platform-web.zh-TW.md](11-platform-web.zh-TW.md)），平台網站以啟動網址在 iframe 中開啟遊戲。客戶端只和 game 溝通。這是展示用的客戶端，圖形與特效保持簡單。

| 部分 | 狀態 |
|---|---|
| 遊戲連線、English / 繁體中文 | 已完成（階段 4.1） |
| Slot 畫面：盤面與消除播放、下注、自動、快速模式、Free Spin、賠率表 | 已完成（階段 4.2） |
| 遊戲規則：賠率表改成分頁的規則畫面 | 已完成（階段 11.1） |
| 開啟遊戲時的介紹卡、功能第一次出現時的提示 | 已完成（階段 11.2） |
| 載入畫面：遊戲以 logo 開場，不會先露出還沒準備好的畫面 | 已完成 |
| 由平台啟動、遊戲 session | 已完成（階段 4.6.2） |
| 只保留遊戲：移除登入、大廳、會員中心與儲值畫面；遊戲內下注紀錄 | 已完成（階段 4.6.3） |

## 開發方式：程式碼建構 UI

Cocos 的 `.scene`、`.prefab` 是編輯器產生、以 UUID 互相參照的檔案，不適合手寫與 code review。因此本專案：

- 只保留**一個極簡的主場景**（`Main.scene`：Canvas 與其 Camera），入口元件 `App` 掛在 Canvas 上。
- 所有畫面（View）都在執行時以 TypeScript 建立節點（`Node`、`Label`、`Button`、`Graphics`）。
- 不依賴美術素材：圖形以 `Graphics` 繪製，文字使用系統字型。`Graphics` 在繪製時就固定顏色，父節點的 `UIOpacity` 無法讓它淡出；需要整體淡出的畫面（載入畫面）改用 `Label` 與 `fadingFill`（著色的白色 `Sprite`，`ui/widgets.ts`）。

所有 UI 邏輯都在 `.ts` 檔中，可以 diff、review 與重構。設計解析度為 1280×720（橫向），其他比例以黑邊補齊。

## 目錄結構

```
app/game-client/
├── assets/
│   ├── scenes/Main.scene          Canvas + Camera，App 掛在 Canvas 上
│   └── scripts/
│       ├── App.ts                 入口：啟動 token → 遊戲 session、連線事件寫入 Store、關閉訊息
│       ├── config.ts              執行期設定（window.__APP_CONFIG__），預設為本機位址
│       ├── core/                  ViewManager（畫面、Toast、對話框）、Store、i18n、format、context
│       ├── net/
│       │   ├── launch.ts          讀取並移除 ?launch=…&lang=…
│       │   ├── session.ts         遊戲 session token，存於 sessionStorage
│       │   ├── http.ts            fetch 封裝：回應格式、Bearer Token；token 被拒時結束 session
│       │   ├── ws.ts              遊戲 WebSocket：握手、心跳、重連、以 req_id 對應 Spin
│       │   └── protocol/          frame 編解碼與訊息型別（與後端對應）
│       ├── api/gameApi.ts         game 的 REST API：session、遊戲設定、下注紀錄
│       ├── slot/                  盤面座標與消除播放步驟、SlotController（Spin／自動／Free Spin 流程）
│       ├── ui/                    theme、widgets（label、button、panel、table）
│       └── views/slot/            SlotView（操作區、Free Spin 面板、提示橫幅、功能提示）、LoadingScreen、IntroPanel、RulesPanel、HistoryPanel、GridView、符號
├── build-templates/web-mobile/    index.ejs（載入 config.js，再以 boot.js 載入 Cocos）、theme.css 與預設 config.js
├── docker/                        default.conf.template、18-csp.envsh、40-generate-config.sh
├── tests/                         單元測試、e2e/（net 層對整套服務）、ui/（headless Chrome）
├── Dockerfile                     以 nginx 提供 build/web-mobile
└── settings/、package.json        Cocos 專案設定、npm 相依（@msgpack/msgpack）
```

不依賴引擎的模組（`net/`、`slot/`、`core/format.ts`、`core/Store.ts`）不 import `cc`，因此可直接以 Node 執行測試。

## 啟動與關閉

```mermaid
flowchart LR
    start(["啟動"]) --> launch{"網址有 ?launch=？"}
    launch -- 是 --> session["POST /sessions"]
    session -- 成功 --> slot["Slot"]
    session -- 被拒 --> ended["「請重新按下開始遊戲」對話框"]
    launch -- 否 --> saved{"sessionStorage 有遊戲 session？"}
    saved -- "是（重新整理）" --> slot
    saved -- 否 --> ended
    slot -- "關閉" --> exit(["postMessage {type: close}"])
    ended -- "關閉" --> exit
```

- **啟動**：平台網站以 `?launch=<token>&lang=<en|zh-TW>` 開啟客戶端（見 [11-platform-web.zh-TW.md](11-platform-web.zh-TW.md#遊戲啟動)）。客戶端先從網址列移除這兩個參數，再用 token 換取遊戲 session（`POST /api/game/v1/sessions`），並以指定的語言進入 Slot。
- **Session**：遊戲 session token（2 小時，沒有 refresh token）連同它被啟動的遊戲一起存在 `sessionStorage` 的 `slotdemo.game`（`{access, game}`；Slot 開啟該遊戲，沒有遊戲的舊 session 視為沒有 session），只屬於該分頁或 iframe，重新整理後仍可繼續遊戲。game 拒絕它時（過期，或因停權、改密碼而被撤銷：REST 或連線握手收到 `TokenExpired` / `InvalidToken`），session 結束，並以對話框請玩家回到平台網站重新按下開始遊戲。啟動 token 被拒時也會顯示類似的對話框。
- **關閉**：上方列的 **關閉**，以及上述對話框的按鈕，會停止連線並對父頁面送出 `{type: "close"}`；平台網站收到後移除 iframe 並重新讀取餘額。若不是在 iframe 中、而是單獨開啟（例如手機以整頁開啟啟動網址），客戶端會嘗試 `window.close()`，並提示可以關閉分頁。
- **被踢線**：`duplicate_login` 提供**在此繼續**（重新連線，會踢掉另一個），`maintenance` 與 `admin` 提供**重新連線**，兩者也都提供**關閉**。`banned` 直接結束 session。被踢後客戶端不會自行重連。

## Slot 畫面（階段 4.2）

| 元素 | 行為 |
|---|---|
| 6×5 盤面 | 舊符號落出，結果盤面逐軸落下 |
| 消除掉落 | 依 `cascades` 逐步播放：中獎格跳動後消失 → 上方符號落下 → 新符號由上方補入；贏分表累加每一步 |
| 倍數球 | 金色能量球顯示倍數。本局套用倍數時能量球跳動，贏分表顯示乘上倍數後的金額；Free Spin 中倍數會累積 |
| 黑洞 | 有 Scatter 獎金時，消除結束後黑洞跳動 |
| 下注 | 總注 `−`/`+`，選項來自 `GET /games/:code`（由後台設定）；Spin 與 Free Spin 期間鎖定 |
| Spin / 自動 | 單次，或自動 10/50/100 局（Spin 按鈕變成 **停止（n）**）。餘額不足、Spin 錯誤、觸發 Free Spin、單局贏分達總注 20 倍以上時自動停止 |
| Free Spin | 觸發時顯示橫幅，接著以觸發時的總注自動進行。面板顯示剩餘次數、累積倍數與免費遊戲贏分；再觸發會增加次數；結束時以橫幅顯示總贏分。先前未完成的次數（`Welcome` 會帶）會在進入 Slot 時繼續 |
| 快速模式 | 縮短動畫與每局之間的停頓 |
| 載入畫面 | 從第一格畫面開始，遊戲 logo 在背景上淡入並蓋住 Slot，直到客戶端換完 launch token、連上線並讀完規則。這些都完成、logo 也停滿停留時間後，再淡出到介紹或可以開始玩的 Slot，不會露出建到一半的畫面。時間可以調整（見下表）。對話框與提示訊息顯示在它上面；規則讀取失敗時會淡出並顯示錯誤。在它之前：網頁背景與遊戲同色（`build-templates/web-mobile/index.ejs`），引擎啟動畫面縮短到最短的 0.5 秒並使用相同底色（`settings/v2/packages/builder.json`）。`ViewManager.cover()` / `uncover()`、`views/slot/LoadingScreen.ts` |
| 介紹 | 開啟遊戲時顯示三張卡片（任意位置中獎、倍數球、免費旋轉），數字來自遊戲設定，附「不再顯示」勾選框與「開始遊戲」；關閉後遊戲才開始（或繼續未完成的 Free Spin）。每次載入頁面顯示一次（切換語言不會再出現）；勾選後在這個瀏覽器不再顯示（`localStorage`，依遊戲分開） |
| 提示 | 倍數球第一次派彩、Free Spin 第一次開始時，在盤面上方顯示一段簡短說明；會自動淡出，不會擋住遊戲進行。第二則提示會等第一則淡出後才顯示；開著規則或紀錄時不顯示，留到下次功能出現時。每項在每個瀏覽器只顯示一次（`localStorage`，依遊戲分開）。介紹卡與提示：`slot/hints.ts`，不需引擎即可測試 |
| 規則 | 共六頁，以「‹ 上一頁」「下一頁 ›」切換：依目前押注的賠率表（Free Spin 中沿用觸發時的押注）與黑洞賠付；怎麼算中獎與消除；主遊戲與 Free Spin 的倍數球；Free Spin 的觸發與再觸發；各按鈕；RTP、最高贏分、「故障時所有派彩與遊戲無效」、遊戲與客戶端版本。所有數字都來自 `GET /games/:code`（`slot/rules.ts`，不需引擎即可測試），與伺服器的數學模型一致 |
| 紀錄 | 玩家在這款遊戲的局（`GET /rounds`，每頁 10 筆）；點局號開啟 `GET /rounds/:id`，顯示押注、贏分、消除次數、倍數、黑洞數與初始盤面。平台網站以金額呈現同樣的局；盤面屬於遊戲細節，留在這裡 |

**試玩**（[02-game-service.zh-TW.md](02-game-service.zh-TW.md#試玩)）：`Welcome.demo` 為 true 時，上方列顯示 DEMO 標章並隱藏下注紀錄（試玩不寫局紀錄）。Spin 因 `InsufficientBalance` 被拒且剩餘少於最小下注時（伺服器只在這時補滿；只是不夠目前較高的下注時，顯示錯誤，降低下注仍可遊玩），開啟「試玩幣用完了」對話框，有關閉與 **補滿試玩幣**，後者送出 `DemoRefill`；新的餘額以 `BalanceUpdate{demo_refill}` 回來，並顯示提示；被拒時（沒有 `req_id` 的 `Error`）同樣以提示顯示。

**伺服器權威**：客戶端不計算任何輸贏，只播放伺服器回傳的結果（`slot/grid.ts` 把 `SpinResult` 轉成動畫步驟，且一律以伺服器的 `grid_after` 為準）。`SpinResult.balance` 已包含贏分，因此畫面會先顯示扣掉贏分的餘額，直到播放完才加上；播放期間推播的儲值仍會立即顯示。等待結果期間顯示的餘額保持不變，因此重連時的 `Welcome`（可能已包含這局）不會提前顯示贏分。

- Spin 進行中會鎖定關閉、紀錄與切換語言。
- 斷線時尚未收到結果的 Spin 會在重連後以同一個 `req_id` 重送，畫面會等待結果而不是直接失敗。

## 餘額

Slot 依 `Welcome`、每次的 `SpinResult` 與 game 推播的 `BalanceUpdate` 顯示餘額。在平台網站（另一個分頁）儲值、後台贈點或調整，或退回的下注會顯示提示。平台網站本身的上方列會在分頁取得焦點與玩家離開遊戲時重新讀取餘額。

## 網路

| 功能 | 方式 |
|---|---|
| Session、遊戲設定、下注紀錄 | 以遊戲 session token 呼叫 game 的 REST（`http.ts`）。沒有可換新的 token：收到 `TokenExpired` 或 `InvalidToken` 就結束 session |
| Spin、餘額推播、踢線通知 | WebSocket（`ws.ts`）；Hello 握手帶遊戲 session token |
| 心跳 | 每 15 秒 Ping，45 秒沒有收到任何 frame 視為斷線 |
| 重連 | 指數退避（1s → 30s）。重連後的 `Welcome` 會重新同步餘額與 Free Spin 狀態 |
| 連線上的 Token 過期或被撤銷 | 停止連線，尚未完成的 Spin 失敗，session 結束 |
| 冪等 | 每次 Spin 產生 `req_id`（24 個十六進位字元）；斷線時尚未收到結果的 Spin 會在重連後以同一個 `req_id` 重送 |

語言以啟動時的 `lang` 為準，沒有時依瀏覽器設定（`zh*` → 繁體中文，其他 → English），可在上方列切換，選擇保存在 `localStorage`。錯誤訊息依穩定的錯誤 `code` 顯示，不使用伺服器的 `message`。文字放在 `locales/en.json` 與 `locales/zh-TW.json`；修改後執行 `npm run messages` 編譯成 `assets/scripts/core/messages.ts`，兩者不一致時測試會失敗（[07-protocol.zh-TW.md](07-protocol.zh-TW.md#文字與翻譯)）。

## 建置與部署

- **開發**：用 Cocos Creator 3.8.4 開啟 `app/game-client`，以編輯器預覽（`http://localhost:7456`）。沒有 `config.js` 時，客戶端使用 docker-compose 的連接埠（game 8082 / WebSocket 8083）。客戶端需要啟動 token：在平台網站按開始遊戲，或向 platform 取得啟動網址，把網址的位址換成編輯器的位址。
- **建置**：`task client:build` 執行 Cocos CLI（`COCOS_CREATOR` 可指定編輯器路徑；`task client:build -- debug=true` 為 debug 建置）。它會先執行 `task client:check`：必須是 Windows 或 macOS，且 `COCOS_CREATOR` 有與專案版本相同的編輯器（預設為 Cocos Dashboard 在各平台的安裝位置）。`--` 之後的選項會原樣交給 CLI（`key=value`，可一次給多個）。CLI 成功時的結束碼是 36；之後 task 會檢查頁面載入的每個檔案都在建置結果裡，所以開了 `md5Cache` 的建置會失敗：它會把 nginx 啟動時才寫入的 `config.js` 改名，卻不會改 `boot.js` 要載入的入口。Cocos 建置需要桌面環境，因此在開發機上建置，不在 CI 容器中建置。
- **提供**：`task client:up` 以 `build/web-mobile` 建立 nginx 映像，於 `http://localhost:5173` 提供（compose profile `client`，後端整套服務不需要 Cocos）。容器啟動時，`40-generate-config.sh` 依 `GAME_URL` 與 `GAME_WS_URL` 產生 `config.js`（compose 由 `CLIENT_GAME_URL` 與 `CLIENT_GAME_WS_URL` 設定，預設為主機連接埠），載入畫面的時間則依下列變數（compose 使用加上 `CLIENT_` 前綴的同名變數，例如 `CLIENT_LOADING_HOLD_MS`）。修改後只需重啟容器，不必重新建置 Cocos。空值或不合法的值（不是 0 到 60000 的整數毫秒）會使用預設值。

  | 變數 | `config.loading` | 預設 | 作用 |
  |---|---|---|---|
  | `LOADING_FADE_IN_MS` | `fadeInMs` | 500 | logo 淡入 |
  | `LOADING_HOLD_MS` | `holdMs` | 2000 | logo 完全出現後至少停留的時間，即使遊戲更早準備好 |
  | `LOADING_FADE_OUT_MS` | `fadeOutMs` | 600 | 淡出到遊戲 |
  | `LOADING_CONNECT_WAIT_MS` | `connectWaitMs` | 6000 | 等待第一次連線的上限，超過就照樣移除（Slot 會顯示「重新連線中…」） |

  平台網站以 iframe 嵌入遊戲，因此 nginx 不送 `X-Frame-Options`：它的 Content Security Policy 只讓 `PLATFORM_ORIGINS` 的平台網站嵌入（compose 為 `CLIENT_PLATFORM_ORIGINS`，預設 `http://localhost:5175`），而且不允許 inline script 或 style，所以頁面模板（`build-templates/web-mobile/index.ejs`）以 `boot.js` 載入 Cocos、以 `theme.css` 設定背景（[08-infrastructure.zh-TW.md](08-infrastructure.zh-TW.md#gateway-的限流與標頭)）。

## 測試

| 指令 | 內容 |
|---|---|
| `task client:test` | `tsc` 型別檢查（需要編輯器開啟或建置一次產生的 `temp/`）與單元測試（Node test runner，透過 `tsx`）：frame 編解碼、msgpack payload、HTTP 回應格式、遊戲 session（重新整理、token 被拒時結束）、啟動參數、連線的握手／心跳／退避／重送／踢線／登入失效（假 WebSocket 與模擬計時器）、格式化、等待 store 狀態、執行期設定與載入畫面的停留時間、消除的格子位移與播放步驟、Slot 流程（下注、自動停止、Free Spin、繼續未完成次數、錯誤），以假的 presenter 測試 |
| `task client:e2e` | 以客戶端本身的 `net/` 程式對執行中的服務測試：以 platform 的啟動 token 換取遊戲 session（只能一次）、遊戲設定、`Welcome`、msgpack 解碼的 Spin 結果、透過第二條連線（會踢掉第一條）的冪等重送、下注紀錄與單局明細、auth 的玩家 token 被拒、握手被拒 |
| `task client:test:browser` | 以 headless Chrome 從真正的啟動網址開啟已部署的客戶端（`?uitest=1` 會開放 `window.slotDemo`）：token 從網址列移除、載入畫面停滿 `holdMs` 並在操作介紹前移除、介紹與「不再顯示」（重新載入後不再出現）、只顯示一次的提示、Slot、規則各頁、下注、Spin（餘額須與 platform 錢包一致）、快速模式、自動中途停止、下注紀錄、關閉；接著是試玩啟動（`demo.flow.mjs`）：DEMO 標章、沒有下注紀錄、10,000.00 credits、一次 spin、還有餘額時的餘額不足（不提供補滿）、虛擬幣用完的對話框，以及被伺服器拒絕並顯示出來的補滿。`CHROME_PATH`、`CLIENT_URL`；截圖存到 `UI_SHOTS`（預設為暫存目錄）。平台網站的 iframe 由 `task web:test:browser` 測試 |

## 引擎注意事項

- **非陣列的展開**：Cocos 建置以 loose 模式的 Babel 編譯 TypeScript，`[...x]` 會變成 `[].concat(x)`，只有陣列才正確：字串、`Set` 或 iterator 會變成只有一個元素的陣列。請改用 `Array.from(x)`。Node 測試看不到這個問題，UI 測試可以。
- **npm 套件**：Cocos 的打包器看不到 `@msgpack/msgpack` CommonJS 入口的具名匯出，因此 `messages.ts` 以路徑匯入其 ESM 版本（`@msgpack/msgpack/dist.esm/index.mjs`，型別由 `types/msgpack.d.ts` 提供）。
- **Label**：以獨立貼圖繪製的 Label 會在整個區域顯示淡淡的方框。一般字重的 Label 使用 `CacheMode.CHAR`（共用字形圖集，沒有方框，但不支援粗體）；粗體 Label 維持預設模式。`label()` 最後才設定 cache mode：改變它會立即排版，而預設的 overflow 會把節點寬度改成文字寬度，換行時就會以這個寬度為準。
