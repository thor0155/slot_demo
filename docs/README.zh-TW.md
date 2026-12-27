# Slot Demo 系統文件

[English](README.md) | 繁體中文

本目錄說明 Slot Demo 各子系統的職責、邊界與設計決策。每個系統一份文件，建議依序閱讀。

| 文件 | 內容 |
|---|---|
| [00-overview.zh-TW.md](00-overview.zh-TW.md) | 系統總覽：架構圖、服務切分、資料擁有權、通訊方式、Port 規劃 |
| [01-auth-service.zh-TW.md](01-auth-service.zh-TW.md) | 認證服務：註冊、Email 驗證、登入、TOTP 兩步驟驗證、JWT |
| [02-game-service.zh-TW.md](02-game-service.zh-TW.md) | 遊戲服務：Slot 引擎、透過 platform 錢包推進的局狀態、局紀錄、即時推播 |
| [03-payment.zh-TW.md](03-payment.zh-TW.md) | payment 服務：虛擬點數儲值、Mock 金流流程、回呼驗簽、透過 platform 入帳與重試 |
| [04-admin-service.zh-TW.md](04-admin-service.zh-TW.md) | 管理員服務：管理員帳號與權限、會員管理、錢包調整、即時監控 |
| [05-game-client.zh-TW.md](05-game-client.zh-TW.md) | 遊戲客戶端（Cocos Creator）：Slot 遊戲，由平台網站開啟 |
| [06-admin-web.zh-TW.md](06-admin-web.zh-TW.md) | 管理後台（React） |
| [07-protocol.zh-TW.md](07-protocol.zh-TW.md) | API 慣例與 WebSocket 即時協定 |
| [08-infrastructure.zh-TW.md](08-infrastructure.zh-TW.md) | 基礎設施：docker-compose、資料庫、Kubernetes 與 CI 規劃 |
| [09-security.zh-TW.md](09-security.zh-TW.md) | 安全設計總整理 |
| [10-platform.zh-TW.md](10-platform.zh-TW.md) | platform 服務（4.5 階段）：玩家錢包與帳變、局結算、單一錢包 API、遊戲目錄與公告 |
| [11-platform-web.zh-TW.md](11-platform-web.zh-TW.md) | 平台前端（React）與遊戲啟動（4.6 階段） |
| [12-accounting.zh-TW.md](12-accounting.zh-TW.md) | 帳務與報表（5 階段；platform 報表於 5.3、payment 報表與對帳於 5.4 完成）：由 platform 帳變算出 GGR 與 NGR、payment 的金流報表與對帳、admin 的財務頁面 |
| [13-provider-integration.zh-TW.md](13-provider-integration.zh-TW.md) | 遊戲商串接（4.6.4 階段）：遊戲商上架流程、簽名的遊戲商 API、遊戲商能存取的範圍 |

開發流程：

| 文件 | 內容 |
|---|---|
| [code-review-guidelines.md](code-review-guidelines.md) | Code review 規範（人與 Claude 共用，CI 從 base branch 讀取） |
| [github-actions-guide.zh-TW.md](github-actions-guide.zh-TW.md) | GitHub Actions 與 Claude Code workflow 說明（[English](github-actions-guide.md)） |
| [protobuf-go-guide.zh-TW.md](protobuf-go-guide.zh-TW.md) | Go 的 Protobuf 工具：protoc 與外掛、buf（指令、設定、依賴），以及本專案的配置（[English](protobuf-go-guide.md)） |
| [infisical-guide.zh-TW.md](infisical-guide.zh-TW.md) | 叢集的機密：Infisical 與 External Secrets Operator 是什麼、本專案的設計、第一次設定、k8s:apply、上傳與換密碼的流程、日常操作與疑難排解（[English](infisical-guide.md)） |
| [monitoring-guide.zh-TW.md](monitoring-guide.zh-TW.md) | 監控使用說明：部署後有什麼、告警規則的寫法與 promtool 測試、在叢集上確認告警、儀表板的查詢（PromQL）、新增或修改儀表板、搜尋日誌（LogQL）、用 trace 追請求（TraceQL）（[English](monitoring-guide.md)） |

> 本專案為**虛擬點數**的技術示範，不涉及真實金錢；金流僅實作 Mock 流程（見 [03-payment.zh-TW.md](03-payment.zh-TW.md)）。
