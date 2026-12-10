# 05 遊戲客戶端（Cocos Creator）

[English](05-game-client.md) | 繁體中文

使用 **Cocos Creator 3.8 LTS**（3.8.4，TypeScript）開發的網頁遊戲，目標平台為 `web-mobile`。遊戲平台（大廳）、Slot 玩法與會員中心整合在同一個專案中。客戶端用來展示平台功能，圖形與特效保持簡單。

| 部分 | 狀態 |
|---|---|
| 登入相關畫面（登入、註冊與 Email 驗證、TOTP 第二步、忘記密碼）、大廳、遊戲連線、English / 繁體中文 | 已完成（階段 4.1） |
| Slot 畫面 | 階段 4.2 |
| 會員中心與儲值 | 階段 4.3 |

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
│       ├── api/                   authApi、gameApi（paymentApi 於 4.3）
│       ├── ui/                    theme、widgets（label、button、input、panel）
│       └── views/
│           ├── auth/              LoginView、RegisterView、VerifyEmailView、MfaView、ForgotPasswordView
│           ├── lobby/             LobbyView（餘額、連線狀態、公告、遊戲列表）
│           ├── slot/              （4.2）SlotView、盤面、消除播放、Free Spin、賠率表
│           └── member/            （4.3）個人資料、安全（密碼、TOTP）、帳變、下注紀錄、儲值
├── build-templates/web-mobile/    index.ejs（載入 config.js）與預設 config.js
├── docker/                        nginx.conf、40-generate-config.sh
├── tests/                         單元測試、e2e/（net 層對整套服務）、ui/（headless Chrome）
├── Dockerfile                     以 nginx 提供 build/web-mobile
└── settings/、package.json        Cocos 專案設定、npm 相依（@msgpack/msgpack）
```

不依賴引擎的模組（`net/`、`core/format.ts`、`core/Store.ts`）不 import `cc`，因此可直接以 Node 執行測試。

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
    lobby --> slot["Slot（4.2）"]
    lobby --> member["MemberCenter（4.3）"]
    lobby --> deposit["儲值（4.3）"]
```

- 有已儲存的登入時直接進入大廳；若 Token 已失效，第一個請求或連線握手會結束登入，回到登入畫面並顯示提示。
- 以尚未驗證的 Email 登入（密碼正確）時，會重寄驗證碼並進入驗證畫面。
- 收到 `Kicked` 時顯示對話框：`duplicate_login` 提供**在此繼續**（重新連線，會踢掉另一個分頁），`maintenance` 與 `admin` 提供**重新連線**，`banned` 直接結束登入。被踢後客戶端不會自行重連。

## Slot 畫面（階段 4.2）

| 元素 | 行為 |
|---|---|
| 6×5 盤面 | 收到 `SpinResult` 後，初始盤面由上方落下 |
| 消除掉落 | 依 `cascades` 逐步播放：中獎符號高亮並消失 → 上方符號落下 → 補入新符號 → 顯示本次贏分 |
| 倍數符號 | 能量球顯示倍數；消除結束後加總並套用 |
| 下注 | 總注 `−`/`+` |
| Spin / 自動 | 單次或自動 10/50/100 局；餘額不足、觸發 Free Spin、單局贏分超過門檻時自動停止 |
| Free Spin | 顯示剩餘次數、累積倍數與累計獎金，自動進行 |
| 快速模式 | 加快掉落與消除動畫 |
| 賠率說明 | 由 `GET /games/:code` 取得賠率表顯示 |

**伺服器權威**：客戶端不計算任何輸贏，只播放伺服器回傳的結果；餘額以伺服器回傳或推播為準。

## 網路

| 功能 | 方式 |
|---|---|
| 登入、查詢、儲值 | REST（`http.ts`）。遇到 `TokenExpired` 時換新一次並重送。同時發出的請求共用同一次 refresh：Refresh Token 會輪替，同一個送兩次會被視為重用而撤銷整個 family |
| Spin、餘額推播、踢線通知 | WebSocket（`ws.ts`）；Hello 握手帶 Access Token |
| 心跳 | 每 15 秒 Ping，45 秒沒有收到任何 frame 視為斷線 |
| 重連 | 指數退避（1s → 30s）。重連後的 `Welcome` 會重新同步餘額與 Free Spin 狀態 |
| 連線上的 Token 過期或被撤銷 | 換新一次並立即重連；auth 拒絕換新時結束登入 |
| 冪等 | 每次 Spin 產生 `req_id`（24 個十六進位字元）；斷線時尚未收到結果的 Spin 會在重連後以同一個 `req_id` 重送 |

Token 儲存在 `localStorage`（網頁遊戲的折衷；Access Token 短效，Refresh Token 有輪替與重用偵測）。

語言依瀏覽器設定（`zh*` → 繁體中文，其他 → English），各畫面都可切換，選擇保存在 `localStorage`。錯誤訊息依穩定的錯誤 `code` 顯示，不使用伺服器的 `message`。

## 建置與部署

- **開發**：用 Cocos Creator 3.8.4 開啟 `app/game-client`，以編輯器預覽（`http://localhost:7456`）。沒有 `config.js` 時，客戶端使用 docker-compose 的連接埠（auth 8081、game 8082 / WebSocket 8083、payment 8086）。
- **建置**：`task client:build` 執行 Cocos CLI（`COCOS_CREATOR` 可指定編輯器路徑；`task client:build -- debug=true` 為 debug 建置）。CLI 成功時的結束碼是 36。Cocos 建置需要桌面環境，因此在開發機上建置，不在 CI 容器中建置。
- **提供**：`task client:up` 以 `build/web-mobile` 建立 nginx 映像，於 `http://localhost:5173` 提供（compose profile `client`，後端整套服務不需要 Cocos）。容器啟動時，`40-generate-config.sh` 依 `AUTH_URL`、`GAME_URL`、`PAYMENT_URL`、`GAME_WS_URL` 產生 `config.js`（compose 由 `CLIENT_*_URL` 設定，預設為主機連接埠）。

## 測試

| 指令 | 內容 |
|---|---|
| `task client:test` | `tsc` 型別檢查（需要編輯器開啟或建置一次產生的 `temp/`）與單元測試（Node test runner，透過 `tsx`）：frame 編解碼、msgpack payload、HTTP 回應格式與換新、session、連線的握手／心跳／退避／重送／踢線／登入失效（假 WebSocket 與模擬計時器）、格式化與驗證 |
| `task client:e2e` | 以客戶端本身的 `net/` 程式對執行中的服務測試：登入與錯誤碼、refresh 輪替、`Welcome`、msgpack 解碼的 Spin 結果、透過第二條連線（會踢掉第一條）的冪等重送、握手被拒 |
| `task client:ui` | 以 headless Chrome 操作已部署的客戶端（`?uitest=1` 會開放 `window.slotDemo`）：註冊、以 Mailpit 的驗證碼驗證、大廳、登出、錯誤與正確密碼、被第二次登入踢線、在此繼續、切換語言。`CHROME_PATH`、`CLIENT_URL`；截圖存到 `UI_SHOTS`（預設為暫存目錄） |

## 引擎注意事項

- **非陣列的展開**：Cocos 建置以 loose 模式的 Babel 編譯 TypeScript，`[...x]` 會變成 `[].concat(x)`，只有陣列才正確：字串、`Set` 或 iterator 會變成只有一個元素的陣列。請改用 `Array.from(x)`。Node 測試看不到這個問題，UI 測試可以。
- **npm 套件**：Cocos 的打包器看不到 `@msgpack/msgpack` CommonJS 入口的具名匯出，因此 `messages.ts` 以路徑匯入其 ESM 版本（`@msgpack/msgpack/dist.esm/index.mjs`，型別由 `types/msgpack.d.ts` 提供）。
- **Label**：以獨立貼圖繪製的 Label 會在整個區域顯示淡淡的方框。一般字重的 Label 使用 `CacheMode.CHAR`（共用字形圖集，沒有方框，但不支援粗體）；粗體 Label 維持預設模式。
- **EditBox**：會沿用名為 `TEXT_LABEL` / `PLACEHOLDER_LABEL` 的子節點，並以左上角（anchor 0, 1）排版；`ui/widgets.ts` 先建立並設定好這兩個節點。
