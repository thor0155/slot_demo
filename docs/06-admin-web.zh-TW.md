# 06 管理後台（React）

[English](06-admin-web.md) | 繁體中文

管理人員使用的網頁後台，呼叫 admin 服務的 API，並透過 WebSocket 接收即時監控資料。

5.1 階段完成了框架：含 TOTP 的登入（首次登入時綁定）、依角色顯示選單的版面、管理員、稽核紀錄與帳號頁。5.2a 階段加入會員、會員詳情（封鎖與解封、餘額調整），以及帳變、下注與儲值訂單查詢。5.2b 階段加入線上玩家、踢線、遊戲目錄與公告。5.2c 階段加入即時儀表板，取代總覽成為首頁。5.5 階段加入財務頁面（營收、玩家排行、金流、對帳）與 finance 角色。遊戲設定尚未實作。

## 技術

| 用途 | 技術 |
|---|---|
| 框架 | React 19 + TypeScript + Vite |
| UI | Ant Design 6（Table、Form、Layout、Modal）與其圖示；主題在 `src/theme.ts` |
| 伺服器狀態 | TanStack Query（快取、分頁、重新整理） |
| 用戶端狀態 | Zustand（session）；儀表板的即時數字保存在頁面自己的 state |
| 路由 | React Router |
| 圖表 | ECharts（echarts-for-react，從 ECharts core 只載入用到的圖表），隨儀表板載入 |
| TOTP 綁定 | qrcode.react（新金鑰的 QR Code） |
| 即時 | WebSocket + msgpack（@msgpack/msgpack），frame 格式與遊戲客戶端相同 |

## 頁面

| 頁面 | 內容 | 最低角色 |
|---|---|---|
| 登入 | Email + 密碼 → TOTP；首次登入引導綁定 TOTP（顯示 QR Code） | — |
| 儀表板（首頁） | 線上人數；今日下注、派彩、GGR、RTP、局數與活躍玩家；最近一小時每分鐘的下注、派彩與局數；每局結束時即時出現的最新局與大獎；Live / Reconnecting 標籤 | viewer |
| 會員列表 | 搜尋（Email 或暱稱）、狀態篩選、分頁 | viewer |
| 會員詳情 | 基本資料與登入狀態、最近的登入紀錄、錢包餘額，以及分頁籤顯示該會員的帳變、下注與儲值；操作：封鎖/解封、加減款、踢線 | viewer（操作需 operator；finance 可發贈點） |
| 核准 | 超過門檻的調整：待核准（含到期時間）、已核准、已駁回、已過期；核准（step-up）或填原因駁回；申請人只能撤回（[04-admin-service.zh-TW.md](04-admin-service.zh-TW.md#雙人核准)） | operator 或 finance |
| 線上玩家 | 目前連在遊戲上的會員與人數；每 15 秒自動更新；踢線 | viewer（踢線需 operator） |
| 下注查詢 | 依會員、遊戲、最低派彩、日期查詢；點開看單局結果 | viewer |
| 帳變查詢 | 依會員、類型、日期查詢 | viewer |
| 儲值訂單 | 依會員、訂單、狀態、日期查詢；點開看金流商交易編號與入帳狀況 | viewer |
| 營收 | 依日、月或年的下注、派彩、GGR、RTP、贈點、NGR 與活躍玩家；趨勢圖；按遊戲；CSV 匯出（[12-accounting.zh-TW.md](12-accounting.zh-TW.md#admin財務頁面)） | finance |
| 玩家排行 | 期間內依 GGR、下注或派彩排序 | finance |
| 金流 | 依期間與方案的入金與訂單；CSV 匯出 | finance |
| 對帳 | 對金流商與 platform 的對帳批次、並排顯示差異、啟動對帳、處理差異 | finance |
| 遊戲目錄 | 含圖示的遊戲目錄：新增或編輯遊戲（狀態、排序、啟動網址）、上傳圖示、移除 | operator |
| 公告 | 大廳顯示的文字，標示排程中、顯示中或已結束；新增、編輯（開始、結束、排序）、刪除 | operator |
| 遊戲設定 | 下注選項、維護模式開關 | super_admin |
| 管理員 | 新增/停用管理員、指派角色、重設 TOTP | super_admin |
| 稽核紀錄 | 所有寫入操作的紀錄 | super_admin |

## 目錄結構

```
app/admin-web/src/
├── api/          fetch 封裝（http.ts）、admin API（admin.ts）、錯誤
├── session.ts    session：記憶體中的 access token、以 Cookie refresh、跨分頁鎖與登出
├── context.tsx   提供元件 API、session 與 WebSocket 工廠；useCan(permission)
├── live/         儀表板的 WebSocket：frame 與訊息（protocol.ts）、連線（client.ts）
├── pages/        Login、Shell（版面與選單）、Dashboard、TrendChart、Members、MemberDetail、KickDialog、
│                 records（帳變、下注、儲值的表格與頁面）、Online、Games、
│                 Announcements、Admins、AuditLogs、Account
├── dialogs.ts    變更對話框共用的部分：送出期間鎖住、原因規則
├── theme.ts      Ant Design 主題
├── i18n.tsx      i18next 設定、依 code 的錯誤訊息、語言 hook
├── locales/      en.json 與 zh-TW.json：頁面的所有文字
├── format.ts     日期、點數、角色名稱
└── main.tsx、App.tsx（路由、依權限顯示頁面）
```

之後的階段視需要加入共用元件。

## 語言

頁面可顯示英文或繁體中文。語言預設依瀏覽器（`zh*` → 繁體中文，其他為英文），可用頁首或登入卡片上的按鈕切換；選擇會存在 `localStorage`（`slotdemo.admin.lang`）。日期、數字與 Ant Design 本身的文字（分頁、日期選擇器）也會跟著切換。伺服器錯誤依穩定的 `code` 以所選語言顯示，不會顯示伺服器的英文 `message`（[07-protocol.zh-TW.md](07-protocol.zh-TW.md)）；頁面不認得的 code 會顯示一段帶有該 code 的通用文字。文字放在 `src/locales/en.json` 與 `src/locales/zh-TW.json`，使用 i18next；新增文字時兩個檔都要加（[07-protocol.zh-TW.md](07-protocol.zh-TW.md#文字與翻譯)）。單元測試會檢查兩種語言都有每個 key、相同的佔位符，以及後端目錄中列給 admin-web 的每個錯誤 code 都有文字。

## 即時儀表板

儀表板開啟時讀取 `GET /dashboard/summary` 與 `GET /dashboard/feed`，並在頁面自己的 origin 開啟 `/ws`（`ws:` 或 `wss:` 跟著頁面）。它以 access token 送出 `Hello`，之後接收 `DashboardTick`、`RoundFeed` 與 `BigWin`（[07-protocol.zh-TW.md](07-protocol.zh-TW.md#管理後台-opcodeadmin-ws)）。讀到的與推送來的數字，保留較新的那份。動態中每一局只出現一次，最新的在前，最多 50 局與 20 筆大獎。連線中斷後依 1、2、4… 秒重新連線，最多間隔 15 秒。伺服器拒絕 token（`Error{InvalidToken}`）時，先更新 session；更新被拒就登出管理員，標籤顯示 Disconnected。離開頁面即關閉連線。

## 安全

- Access Token 存在記憶體；Refresh Token 由 admin 服務以 **HttpOnly、Secure、SameSite=Strict** Cookie 設定（後台與 API 同網域，可以安全地使用 Cookie）。重新載入頁面時以 refresh 還原 session。每次 refresh 都會輪替 Cookie，所以各分頁的 refresh 依序執行（Web Lock）；登出會通知所有分頁（BroadcastChannel）。
- 所有危險操作（加減款、封鎖）需在對話框中填寫原因，並顯示確認。調整分為贈點（只能加款，預設）與更正（可加可扣），送出前先檢視：類型、變動金額與調整前後的餘額。對話框保留同一個冪等鍵，結果不明（逾時）後重試只會執行一次。送出後到回應之前不能關閉對話框；成功訊息與重新讀取即使離開頁面也會執行。提早關閉會讓已完成的變更看不到，使用者可能以新的冪等鍵重試。表單已依管理員的單筆上限檢查（session 的 `adjust_limit`，即後端的 `ADMIN_ADJUST_LIMIT`），扣款不能超過餘額。超過核准門檻（session 的 `approval_threshold`）時，檢視步驟會說明這筆調整要等另一位管理員核准，按鈕改為 **Send for approval**，回應也顯示為已送出申請，而非已入帳。
- 敏感變更（調整餘額、封鎖或解封、新增管理員、變更管理員、重設 TOTP）收到 `StepUpRequired` 時，會跳出對話框要求新的 TOTP 驗證碼，之後原封不動重送變更（[step-up](04-admin-service.zh-TW.md#step-up再次驗證)）。同時送出的多個變更共用一個對話框。授權連同到期時間放在記憶體，到期前都以 `X-Step-Up` 送出，所以連續幾個變更只問一次；登出或換新 session 時丟棄。
- 前端隱藏無權限的按鈕僅為使用體驗，**權限一律由後端檢查**。
- **HTTP 與 HTTPS：** compose 環境以純 HTTP 提供（`ADMIN_COOKIE_SECURE=false`），網路上的其他機器也能連；Kubernetes 由 ingress 終止 TLS，cookie 為 Secure（預設）。因此管理後台不使用只在 secure context（HTTPS 或 localhost）才有的瀏覽器 API：冪等鍵用 `crypto.getRandomValues` 而非 `crypto.randomUUID`，跨分頁的換發鎖在沒有 Web Locks 時退回直接執行。

## 建置與部署

- 開發：`task admin-web:dev`（Vite，`http://localhost:5174`，搭配 `task backend:up`，因為 `task docker:up` 會以建置好的後台占用此埠；把 `/api/admin` 轉給 `http://localhost:8084` 或 `ADMIN_API`，儀表板的 `/ws` 轉給 `ws://localhost:8085` 或 `ADMIN_WS`）。
- 部署：靜態檔由 nginx 容器提供，nginx 同時把 `/api/admin/` 轉給 admin 服務，讓 API 同源，並把儀表板的 `/ws` 轉給 admin 的 realtime port（`ADMIN_WS_URL`，`http://admin:8081/ws`）；並設定只允許自己 origin 的 Content Security Policy，以及 `X-Frame-Options: DENY`（[08-infrastructure.zh-TW.md](08-infrastructure.zh-TW.md#gateway-的限流與標頭)）。nginx 在每次請求時透過 resolver 查詢 admin（`NGINX_RESOLVER`，預設為 Docker 的 `127.0.0.11`；`ADMIN_API_URL` 為 `http://admin:8080`）。因此 admin 還沒起來時 nginx 也能啟動（API 在 admin 恢復前回 502），admin 重建換了位址也能跟上。在 Kubernetes 上要設定叢集的 DNS 與完整的服務名稱，因為 nginx 不使用 search domain。`task admin-web:up` 在 `http://localhost:5174` 提供（compose profile `web`）。
- 測試：`task admin-web:test`（型別檢查與 Vitest：session、登入與綁定、依角色的選單、會員詳情的調整檢視、冪等鍵與上限、封鎖原因、財務頁面（finance 的選單與只有贈點的表單、營收數字卡、CSV 下載、追蹤批次與處理差異），以及儀表板：frame、重新連線與 token 被拒時的更新、讀到與推送來的數字和動態）與 `task admin-web:test:browser`（以已安裝的 Chrome 執行 Playwright：首位超級管理員以 TOTP 登入、建立 viewer、在稽核紀錄找到它；viewer 綁定 2FA、只看得到 viewer 能看的、登出。接著玩家經 auth 與 Mailpit 註冊，超級管理員找到該玩家、調整餘額、封鎖再解封，並在稽核紀錄找到這兩筆。接著由測試用 provider 替新玩家結算一筆大獎，儀表板在該局結束時於兩個動態中顯示它。最後是財務頁面：營收與其 CSV 檔、玩家排行、按方案的金流，以及從頁面啟動今天的金流商對帳，並填備註處理其中的錯誤扣款）。首位超級管理員的 TOTP 驗證碼由 `.secrets/admin-bootstrap.totp` 計算。
