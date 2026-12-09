# 05 遊戲客戶端（Cocos Creator）

[English](05-game-client.md) | 繁體中文

使用 **Cocos Creator 3.8 LTS**（TypeScript）開發的網頁遊戲，目標平台為 `web-mobile`。遊戲平台（大廳）、Slot 玩法與會員中心整合在同一個專案中。

## 開發方式：程式碼建構 UI

Cocos 的 `.scene`、`.prefab` 是編輯器產生、以 UUID 互相參照的檔案，不適合手寫與 code review。因此本專案：

- 只保留**一個極簡的主場景**（`Main.scene`），掛載入口腳本 `App.ts`。
- 所有畫面（View）都在執行時以 TypeScript 建立節點（`Node`、`Label`、`Button`、`Graphics`、`Mask`）。
- 不依賴美術素材：符號以 `Graphics` 繪製色塊加文字，之後可替換為圖片。

好處是所有 UI 邏輯都在 `.ts` 檔中，可以 diff、review 與重構。

## 目錄結構

```
app/game-client/
├── assets/
│   ├── scenes/Main.scene
│   └── scripts/
│       ├── App.ts                 入口：初始化設定、網路、路由到第一個畫面
│       ├── core/                  ViewManager（畫面切換）、EventBus、Store（全域狀態）
│       ├── net/
│       │   ├── http.ts            fetch 封裝：Base URL、Token、自動 refresh、錯誤碼
│       │   ├── ws.ts              WebSocket 連線、心跳、重連
│       │   └── protocol/          frame 編解碼、opcode、payload 型別（與後端對應）
│       ├── api/                   authApi、gameApi、paymentApi
│       ├── ui/                    共用元件：Button、Input（EditBox）、Dialog、Toast、Table、Pager
│       └── views/
│           ├── auth/              LoginView、RegisterView、VerifyEmailView、MfaView、ForgotPasswordView
│           ├── lobby/             LobbyView（遊戲列表、餘額、公告、儲值入口）
│           ├── slot/              SlotView、GridBoard（6×5 盤面與掉落動畫）、CascadePlayer（依序播放消除）、
│                                  MultiplierOrb、FreeSpinBanner、PaytableDialog
│           └── member/            MemberCenterView、ProfileTab、SecurityTab（改密碼、TOTP）、
│                                  WalletTab（帳變）、HistoryTab（下注紀錄、單局詳情）、DepositTab
├── settings/、package.json        Cocos 專案設定、npm 相依（@msgpack/msgpack）
└── web-config/config.js           執行期設定（API 位址），部署時由容器產生
```

## 畫面流程

```mermaid
flowchart LR
    start(["啟動"]) --> valid{"有有效 Token？"}
    valid -- 是 --> lobby["Lobby"]
    valid -- 否 --> login["Login"]
    login -- "已啟用 TOTP" --> mfa["MFA"] --> lobby
    login --> lobby
    login -.->|沒有帳號| register["Register"] --> verify["VerifyEmail"] --> lobby
    lobby --> slot["Slot（cosmic-cascade）"]
    lobby --> member["MemberCenter"]
    lobby --> deposit["Deposit（Mock 付款）"]
```

## Slot 畫面

| 元素 | 行為 |
|---|---|
| 6×5 盤面 | 收到 `SpinResult` 後，初始盤面由上方落下 |
| 消除掉落 | 依 `cascades` 逐步播放：中獎符號高亮並爆開 → 上方符號落下 → 補入新符號 → 顯示本次贏分 |
| 倍數符號 | 能量球顯示倍數；消除結束後飛向贏分欄並加總相乘 |
| 下注 | 總注 `−`/`+` |
| Spin / 自動 | 單次或自動 10/50/100 局；餘額不足、觸發 Free Spin、單局贏分超過門檻時自動停止 |
| Free Spin | 顯示剩餘次數、累積倍數與累計獎金，自動進行 |
| 快速模式 | 加快掉落與消除動畫 |
| 賠率說明 | 由 `GET /games/:code` 取得賠率表顯示 |

**伺服器權威**：客戶端不計算任何輸贏，只播放伺服器回傳的結果；餘額以伺服器回傳或推播為準。

## 網路

| 功能 | 方式 |
|---|---|
| 登入、查詢、儲值 | HTTPS REST（`http.ts`）；Access Token 過期時自動以 Refresh Token 換新並重送一次 |
| Spin、餘額推播、踢線通知 | WebSocket（`ws.ts`）；Hello 握手帶 Access Token |
| 心跳 | 每 15 秒 Ping，45 秒無回應視為斷線 |
| 重連 | 指數退避（1s → 30s）；重連後重新取得餘額與 Free Spin 狀態 |
| 冪等 | 每次 Spin 產生 `req_id`（UUID）；斷線重送時沿用同一個 `req_id` |

Token 儲存在 `localStorage`（網頁遊戲的折衷；Access Token 短效，Refresh Token 有輪替與重用偵測）。

## 建置與部署

- 開發：用 Cocos Creator 開啟 `app/game-client`，以編輯器預覽（瀏覽器 `http://localhost:7456`）。
- 建置：`task client:build`，以 CLI 執行
  `CocosCreator.exe --project app/game-client --build "platform=web-mobile;debug=false"`
  （Cocos CLI 建置仍需要 GUI 環境，因此在開發機上建置，不在 CI 容器中建置）。
- 部署：`build/web-mobile` 由 nginx 容器提供，`config.js` 在容器啟動時依環境變數產生（沿用 `k8s_training` 前端的做法）。
