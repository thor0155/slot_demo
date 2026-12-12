# 06 管理後台（React）

[English](06-admin-web.md) | 繁體中文

管理人員使用的網頁後台，呼叫 admin 服務的 API，並透過 WebSocket 接收即時監控資料。

## 技術

| 用途 | 技術 |
|---|---|
| 框架 | React 19 + TypeScript + Vite |
| UI | Ant Design 5（Table、Form、Layout） |
| 伺服器狀態 | TanStack Query（快取、分頁、重新整理） |
| 用戶端狀態 | Zustand（登入狀態、即時統計） |
| 路由 | React Router |
| 圖表 | ECharts（echarts-for-react） |
| 即時 | WebSocket + msgpack（協定與遊戲客戶端共用定義） |

## 頁面

| 頁面 | 內容 | 最低角色 |
|---|---|---|
| 登入 | Email + 密碼 → TOTP；首次登入引導綁定 TOTP（顯示 QR Code） | — |
| 儀表板 | 線上人數、今日下注/派彩/GGR/RTP、每分鐘趨勢圖、即時下注與大獎動態 | viewer |
| 會員列表 | 搜尋（Email/暱稱/ID）、狀態篩選、分頁 | viewer |
| 會員詳情 | 基本資料、登入紀錄、錢包餘額、帳變、下注紀錄、儲值訂單；操作：封鎖/解封、踢線、加減款 | viewer（操作需 operator） |
| 下注查詢 | 依玩家、時間、金額範圍查詢；點開看單局盤面 | viewer |
| 帳變查詢 | 依玩家、類型、時間查詢 | viewer |
| 儲值訂單 | 依狀態、時間查詢 | viewer |
| 營收 | 依日、月或年的下注、派彩、GGR、RTP、贈點、NGR 與活躍玩家；趨勢圖；按遊戲；CSV 匯出（[12-accounting.zh-TW.md](12-accounting.zh-TW.md#admin財務頁面)） | finance |
| 玩家排行 | 期間內依 GGR、下注或派彩排序 | finance |
| 金流 | 依期間與方案的入金與訂單；CSV 匯出 | finance |
| 對帳 | 對金流商與 platform 的對帳批次、並排顯示差異、啟動對帳、處理差異 | finance |
| 遊戲設定 | 下注選項、維護模式開關 | super_admin |
| 管理員 | 新增/停用管理員、指派角色、重設 TOTP | super_admin |
| 稽核紀錄 | 所有寫入操作的紀錄 | super_admin |

## 目錄結構

```
app/admin-web/src/
├── api/          axios/fetch 封裝與各資源 API（members、wallet、rounds…）
├── auth/         登入流程、Token 管理、權限判斷（RequireRole）
├── realtime/     WebSocket 連線與協定（frame、opcode、msgpack）
├── pages/        依上表分頁
├── components/   共用元件（MoneyText、StatusTag、RoundGrid…）
├── stores/       Zustand stores
└── main.tsx、App.tsx、router.tsx
```

## 安全

- Access Token 存在記憶體；Refresh Token 由 admin 服務以 **HttpOnly、Secure、SameSite=Strict** Cookie 設定（後台與 API 同網域，可以安全地使用 Cookie）。
- 所有危險操作（加減款、封鎖）需在對話框中填寫原因，並顯示確認。
- 前端隱藏無權限的按鈕僅為使用體驗，**權限一律由後端檢查**。

## 建置與部署

- 開發：`task admin-web:dev`（Vite，`http://localhost:5174`）。
- 部署：靜態檔由 nginx 容器提供，`config.js` 於啟動時依環境變數產生。
