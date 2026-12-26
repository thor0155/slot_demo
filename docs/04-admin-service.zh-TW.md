# 04 管理員服務（admin）

[English](04-admin-service.md) | 繁體中文

提供管理後台的 API：管理員自己的帳號體系、會員管理、錢包調整、下注查詢與即時監控。admin **不直接存取** auth、game 與 platform 的資料庫，而是透過它們的內部 API 與 NATS 事件。

## 管理員帳號與權限

- 與玩家完全分離：獨立的 `admin_users` 資料表、獨立的 JWT 金鑰（`aud: admin`）。
- **強制 TOTP**：首次登入必須綁定 TOTP，之後每次登入都需輸入。
- 首位超級管理員由 migrate 依環境變數 `ADMIN_BOOTSTRAP_EMAIL`、`ADMIN_BOOTSTRAP_PASSWORD` 建立。

### 登入與 session（5.1 階段）

```mermaid
sequenceDiagram
    participant W as admin-web
    participant A as admin
    W->>A: POST /auth/login {email, password}
    alt 已設定 TOTP
        A-->>W: {mfa_required, mfa_token}
        W->>A: POST /auth/login/mfa {mfa_token, code}
    else 首次登入或重設後
        A-->>W: {enroll_required, enroll_token, secret, otpauth_uri}
        Note over W: 顯示 QR Code 與金鑰，以驗證器 App 掃描
        W->>A: POST /auth/totp/enable {enroll_token, code}
    end
    A-->>W: {access_token, admin} + Set-Cookie admin_refresh（HttpOnly、SameSite=Strict、Path=/api/admin/v1/auth）
```

| 要點 | 做法 |
|---|---|
| 沒有 TOTP 就沒有 session | 只有密碼永遠無法登入：回應一定是下一步（輸入驗證碼或綁定）。`mfa_token` / `enroll_token` 在 Redis 保存 5 分鐘、最多試 5 次驗證碼。綁定時要用該金鑰算出的驗證碼正確，金鑰才會保存 |
| 驗證碼 | 拒絕重放（每位管理員每個 30 秒區間只能用一次）；連續錯 5 次，15 分鐘內不再驗證 TOTP |
| 密碼 | 連續錯 5 次鎖定 15 分鐘；被鎖定、停用或不存在的帳號都回答成密碼錯誤（`InvalidCredentials`），雜湊成本也相同 |
| Access Token | 15 分鐘，`aud: admin`，使用獨立的 Ed25519 金鑰（`admin-jwt.key`），並檢查 token version。每個請求都重新載入管理員，角色不會從過期的 token 讀取 |
| Refresh Token | 12 小時，每次 refresh 都輪替並偵測重複使用（已輪替的 token 再次出現就撤銷整個 family）。以 HttpOnly Cookie 傳遞，只送往 `/api/admin/v1/auth`，不會出現在任何 body；`/auth/refresh` 與 `/auth/logout` 還必須帶 `X-Requested-With` header，跨站表單送不出這個 header。`ADMIN_COOKIE_SECURE=false` 只用於純 HTTP 的環境 |
| 同源 | admin-web 的 nginx 把 `/api/admin/` 轉給 admin（開發時由 Vite 轉），Cookie 屬於第一方 |
| 變更密碼 | `PUT /me/password` 檢查目前密碼，結束其他所有 session，並回傳新的 session |
| TOTP 金鑰 | 以 `admin-totp.key` 用 AES-256-GCM 加密，與玩家使用的金鑰分開 |

### Step-up（再次驗證）

9.1 階段。敏感操作即使在 session 內也要再輸入一次新的 TOTP 驗證碼：被偷的 Access Token，或忘了登出的電腦，都不足以動用金錢或變更管理員。

| 要點 | 做法 |
|---|---|
| 哪些操作 | 錢包調整、封鎖或解封會員、重設會員 TOTP、新增管理員、變更管理員的名稱、角色或狀態，以及重設管理員的 TOTP。先檢查權限：沒有權限的管理員收到 `403 Forbidden`，不會被要求輸入驗證碼 |
| 沒有授權時 | `403 StepUpRequired`。admin-web 會跳出對話框要求驗證碼，然後重送原本的操作（body 相同，所以調整保留同一個冪等鍵）；按取消則操作維持被拒絕 |
| 授權 | `POST /me/step-up {code}` 以與登入相同的方式檢查驗證碼（拒絕重放；錯誤次數與登入共用 15 分鐘內 5 次的封鎖），回應 `{step_up_token, until}`，有效期為 `stepUpWindow`（`ADMIN_STEP_UP_WINDOW`，5 分鐘）。token 放在 `X-Step-Up` header；有效期內一組驗證碼涵蓋所有敏感操作 |
| 屬於誰 | Redis 只保存 token 的雜湊 `admin:stepup:{admin_id}:{hash}`，連同管理員的 token version。授權屬於輸入驗證碼的那個用戶端：同一位管理員的其他 session 沒有 token。變更密碼、角色或狀態、重設 TOTP 都會增加 token version，授權隨 session 一起失效。admin-web 只把 token 放在記憶體，登出即丟棄 |
| 稽核 | 每次授權都記錄為 `admin.step_up`，操作本身另有紀錄 |

### 管理員管理（5.1 階段）

超級管理員以 Email、名稱、角色與初始密碼建立管理員（初始密碼需安全地交給對方），新管理員首次登入時綁定 TOTP。超級管理員可以修改名稱、變更角色、停用或啟用，以及重設 TOTP（手機遺失時）。變更角色或狀態、重設 TOTP 都會立即結束該管理員的 session。管理員不能變更自己的角色或狀態，也不能重設自己的 TOTP；最後一位啟用中的超級管理員不能被降級或停用（在鎖定超級管理員資料列的情況下檢查，兩位超級管理員同時互相降級時不會兩者都成功）。

**首位超級管理員。** `admin-migrate` 執行完 migration 後，若 `admin_users` 是空的且設定了 `ADMIN_BOOTSTRAP_EMAIL`（與 `ADMIN_BOOTSTRAP_PASSWORD`），就建立一位。若 `admin_users` 是空的又沒有設定 Email，migrate 會**失敗**（結束代碼 1）並說明該怎麼做：沒人能登入的後台在部署時就會被發現，而不是等到第一次登入。此時 compose 不會啟動 admin，Kubernetes 上 migrate Job 失敗會擋住發佈。正式環境不設定 `ADMIN_BOOTSTRAP_TOTP_FILE`，該管理員首次登入時綁定 TOTP。compose 環境把它設為 `.secrets/admin-bootstrap.totp`（由 `task keys:generate` 產生），首位超級管理員（`admin@slotdemo.local` / `admin_dev_pw1`）一開始就以測試知道的金鑰完成綁定；要手動登入時，把這個金鑰加入驗證器 App 即可。

| `admin-migrate` 執行的地方 | 未提供 `ADMIN_BOOTSTRAP_EMAIL` / `ADMIN_BOOTSTRAP_PASSWORD` | 結果 |
|---|---|---|
| Docker Compose（`app/docker-compose.yaml`） | compose 自動帶入 `admin@slotdemo.local` / `admin_dev_pw1` 與 TOTP 檔 `/secrets/admin-bootstrap.totp` | 以這組值建立，TOTP 已綁定 |
| 本機 Kubernetes overlay（`deploy/migration/overlays/local`） | overlay 帶入 `admin@slotdemo.local`、Secret `admin-bootstrap` 裡的隨機密碼（Infisical），以及 `app-secrets` 的 TOTP 金鑰（[docs/08，機密](08-infrastructure.zh-TW.md#機密)） | 以這組值建立，TOTP 已綁定；`task k8s:admin` 會印出它們 |
| 其他（`go run ./cmd/migrate`、其他 Kubernetes overlay） | `configs/migrate*.yaml` 的 Email 預設為空 | 尚無管理員：**migrate 失敗**；已有管理員：不做任何事 |

- 程式本身沒有預設帳號，只有 compose 檔為開發環境提供一組。可在 `.env` 覆寫（`ADMIN_BOOTSTRAP_EMAIL`、`ADMIN_BOOTSTRAP_PASSWORD`）；設定 `ADMIN_BOOTSTRAP_TOTP_FILE=`（留空）則改為首次登入時掃 QR code 綁定 TOTP。
- 密碼必須符合規則（8–128 字元，含英文字母與數字），否則 migrate 會失敗。
- 這些變數只在 `admin_users` 為空時有作用。已有管理員後就不會再讀取它們（TOTP 檔也一樣）：不會新增管理員，也不會改密碼，過時或已移除的值也不會讓部署失敗。其他管理員請在 admin-web 的 **Admins** 頁建立，或用下面的管理指令。
- 因為缺少這些變數而失敗時，設定後重跑 `admin-migrate` 即可（已套用的 migration 會略過），或用 `admin create` 建立管理員。
- migrate 或管理指令有任何錯誤時，程式都以結束代碼 1 結束。

**管理指令。** migrate 映像也提供兩個只操作資料庫的指令，給能執行這個映像的人使用：沒有設定 bootstrap 變數時建立首位管理員，以及沒有超級管理員能登入時的救援管道（忘記密碼、手機遺失、帳號被停用或降級）。密碼從 stdin（`--password-stdin`）或 `ADMIN_PASSWORD` 讀取，不接受放在參數上，以免留在 shell 歷史與行程列表中。

```bash
# 新增管理員（預設 --role super_admin、--name "Super Admin"）；首次登入時綁定 TOTP
echo 'S3curePass' | docker compose -f app/docker-compose.yaml run --rm -T admin-migrate \
  admin create --email boss@example.com --password-stdin

# 讓管理員重新登入：新密碼、清除 TOTP、重新啟用（並解除登入鎖定）、變更角色，可任意組合
docker compose -f app/docker-compose.yaml run --rm -T -e ADMIN_PASSWORD='N3wPass99' admin-migrate \
  admin reset --email boss@example.com --password --totp --activate
```

| 指令 | 參數 | 說明 |
|---|---|---|
| `admin create` | `--email`（必填）、`--name`、`--role`、`--password-stdin`、`--reason` | 不論是否已有管理員都可使用；Email 已存在時拒絕（請用 `admin reset`） |
| `admin reset` | `--email`（必填）、`--password-stdin` 或 `--password`（讀 `ADMIN_PASSWORD`）、`--totp`、`--activate`、`--role`、`--reason` | 至少要有一項變更；沒有實際變更（已是啟用、未鎖定且角色相同）時拒絕執行，session 保留。最後一位啟用中的超級管理員不能被降級。會結束該管理員的 session：refresh token 立即失效；已發出的 access token 在到期前（`accessTTL`，15 分鐘）仍可使用，因為指令不連 Redis；已開啟的儀表板會在 15 秒內關閉，因為它也比對資料庫中的 token 版本 |

每項變更都與在 admin-web 操作一樣寫入稽核紀錄（`admin.create`；狀態、角色或解除鎖定為 `admin.update`；`admin.totp_reset`；新密碼則為 `admin.password_reset`），操作者 ID 為 0、顯示為 `cli`，並記下原因（預設 `admin CLI`）。在 Kubernetes 上，以 migrate 映像的一次性 Job 執行相同指令：namespace 強制 Pod Security restricted，所以 pod 必須帶有 restricted 的 securityContext。複製渲染出的 admin-migrate Job 就會有（[docs/08，Pod Security](08-infrastructure.zh-TW.md#pod-security)）。

### 角色（RBAC）

| 權限 | super_admin | finance | operator | viewer |
|---|:-:|:-:|:-:|:-:|
| 查看儀表板、會員、下注、帳變、訂單（`members.view`） | ✓ | ✓ | ✓ | ✓ |
| 封鎖/解封（`members.status`） | ✓ | | ✓ | |
| 踢出遊戲（`members.kick`） | ✓ | | ✓ | |
| 重設會員的 2FA（`members.totp_reset`） | ✓ | | ✓ | |
| 錢包贈點或更正（單筆 ≤ 100,000 點，`wallet.adjust`） | ✓ | | ✓ | |
| 錢包贈點或更正（不限額，`wallet.adjust.unlimited`） | ✓ | | | |
| 只能贈點（單筆 ≤ 100,000 點，`wallet.bonus`） | ✓ | ✓ | | |
| 營收與金流報表、CSV 匯出（`reports.view`） | ✓ | ✓ | | |
| 對帳：檢視、啟動、處理差異（`recon.manage`） | ✓ | ✓ | | |
| 遊戲設定（下注選項、維護模式） | ✓ | | | |
| 遊戲目錄與公告（`catalog.manage`） | ✓ | | ✓ | |
| 管理員帳號管理、檢視稽核紀錄 | ✓ | | | |

**finance** 角色隨 5.5 階段的財務頁面加入（[12-accounting.zh-TW.md](12-accounting.zh-TW.md#角色)）。它的贈點上限即調整上限，更大的贈點需要超級管理員。超過核准門檻時，任何角色的調整都要等另一位也能做這筆調整的管理員核准（[雙人核准](#雙人核准)）。

## 功能與資料來源

| 功能 | 資料來源 |
|---|---|
| 會員列表/詳情、封鎖/解封 | auth gRPC `slotdemo.auth.v1.UserService` |
| 錢包餘額、加減款 | platform gRPC `slotdemo.platform.v1.WalletService` |
| 帳變查詢、下注查詢 | platform gRPC `WalletService.ListLedger`、game gRPC `slotdemo.game.v1.RoundService` |
| 遊戲目錄、公告 | platform gRPC `GameService`、`AnnouncementService`、`ProviderService`（遊戲商選單）；圖示讀 platform 公開的 `/api/platform/v1/games/:code/icon` |
| 儲值訂單 | payment gRPC `slotdemo.payment.v1.OrderService` |
| 線上玩家、踢線 | game gRPC `slotdemo.game.v1.PlayerService` |
| 即時監控 | NATS `platform.round.closed`；線上玩家數來自 game 的 `ListOnlinePlayers` |
| 營收與金流報表、對帳 | platform gRPC `ReportService`、payment gRPC `ReportService` 與 `ReconciliationService`（[12-accounting.zh-TW.md](12-accounting.zh-TW.md)） |
| 稽核紀錄 | admin 自己的 `audit_logs` |

所有寫入操作（封鎖、調整錢包、修改設定、管理員異動）都寫入 `audit_logs`：操作者、動作、目標、前後值、原因、IP、時間。admin 自己資料的異動與紀錄寫在同一個交易，不會只有其中之一。5.1 階段記錄登入（`auth.login`）、變更密碼（`self.password_change`）與管理員帳號異動（`admin.create`、`admin.update`、`admin.totp_reset`，以及管理指令的 `admin.password_reset`），之後的階段再加入各自的動作。5.5 階段加入報表匯出（`report.export`）、啟動對帳（`recon.start`）與處理差異（`recon.resolve`）。

由其他服務執行的異動（auth 的封鎖、platform 的調整）無法與 admin 的資料庫共用交易。這類紀錄在該服務完成異動後才寫入；重試的調整只記錄一次：platform 對重試回應第一次的帳變，admin 若已有該帳變 ID 的紀錄就不再寫入。封鎖或解封若沒有造成變更，會與該會員最後記錄的狀態比對（沒有紀錄的會員視為 active）。兩者不同代表先前的嘗試已完成變更但沒記錄成功，此時補寫該筆紀錄。

目錄也一樣。重試新增公告時會送同一把冪等鍵，platform 回應第一次建立的公告，admin 只在還沒有紀錄時才寫入。刪除時若遊戲或公告已不存在，會看該目標最新的一筆紀錄：如果不是刪除，代表先前的嘗試已刪掉卻沒記錄成功，此時補寫，前值為最後記錄的欄位，後值為 `{recorded_late: true}`。完全沒有紀錄的目標就視為不存在。新增遊戲時 code 已存在會回 conflict；但如果該遊戲的欄位與這次要求的完全相同、是 15 分鐘內建立的，而且自上次離開目錄後沒有任何紀錄（沒有紀錄，或最後一筆是刪除），代表先前的嘗試已建立卻沒記錄成功，此時補寫 `game.put`（前值為 null，後值含 `recorded_late: true`）。15 分鐘讓操作者有時間看到錯誤再按一次新增；也避免較早由 seed 或 onboarding 建立、admin 從未記錄的遊戲，被欄位相同的新增誤記成這位管理員建立的。取代遊戲、圖示或公告，以及踢線，可以直接重試，會再記一次。

這類紀錄的寫入不受請求影響，用戶端放棄也不會取消；寫入失敗會再試兩次（間隔 200 ms 與 800 ms）。仍然失敗時，整筆紀錄會寫進 error log（`audit entry not written`）作為最後的紀錄，管理員收到 500。

### 會員與錢包（5.2a 階段）

admin 以內部 token（`INTERNAL_TOKEN_FILE`）呼叫內部 API：auth、game、payment 與 platform 透過 gRPC，位址為 `AUTH_GRPC_ADDR`、`GAME_GRPC_ADDR`、`PAYMENT_GRPC_ADDR` 與 `PLATFORM_GRPC_ADDR`（預設 `<服務>:9090`；見 [07-protocol.zh-TW.md](07-protocol.zh-TW.md#內部-grpc-api)）。遊戲圖示則和大廳一樣，不帶 token 從 platform 的公開 HTTP API 讀取，位址為 `PLATFORM_URL`（預設 `http://platform:8080`）。每次呼叫上限為 `ADMIN_UPSTREAM_TIMEOUT`（5s）。針對 admin 請求內容的拒絕（圖示的 HTTP 400、404 或 429；gRPC `InvalidArgument`、`NotFound`、`FailedPrecondition`、`AlreadyExists`、`Aborted`、`OutOfRange` 或 `ResourceExhausted`）會連同錯誤碼與訊息轉給管理員（例如 `InsufficientBalance`）。其他失敗，例如內部 token 被拒，一律回 500，管理後台不會誤以為是自己的登入失效。

- **會員：** 列表可搜尋 Email 與暱稱，並依狀態（pending、active、banned）篩選。會員詳情另含登入狀態、最近 20 筆登入紀錄與錢包。未驗證的會員還沒有錢包：platform 在第一次讀取時開立錢包並發放註冊贈點，所以 Email 驗證前 admin 不讀取錢包。
- **封鎖與解封：** 需填原因。封鎖會立即結束會員的所有登入：auth 撤銷全部 token，接著 admin 請 game 關閉該會員的遊戲連線（原因 `banned`）。否則 game 要等會員送出下一則訊息才會發現；踢線失敗只記 log、不會撤回封鎖，因為 token 已撤銷，會員本來就進不來。未驗證的會員不能封鎖（409）。設定成會員目前的狀態不會有任何變更，也不記錄。
- **調整：** 類型、金額以分為單位（正數加款、負數扣款），加上原因與冪等鍵（8–64 字元；管理後台每次確認的調整送一個）。沒有 `wallet.adjust.unlimited` 的角色每筆上限為 `ADMIN_ADJUST_LIMIT` 點（100,000），加減皆同（403）。會員必須存在且已驗證，避免替不存在的 ID 開立錢包。扣到負數會回 `InsufficientBalance`（409）。類型為 `bonus`（贈點，報表會從 NGR 扣除，只能加款）或 `correction`（更正錯誤，可加可扣）；platform 分別寫入 `bonus` 與 `admin_adjust` 帳變。platform 將管理員記為帳變的操作者（`admin:<id>`）。每位管理員每分鐘最多 30 筆調整。超過 `ADMIN_APPROVAL_THRESHOLD` 點的調整需等另一位管理員核准（[雙人核准](#雙人核准)）。
- **查詢：** `/ledger`（篩選 `user_id`、`type`、`from`、`to`）、`/rounds`（`user_id`、`game_code`、以分為單位的 `min_win`、`from`、`to`）、`/rounds/:id`（含遊戲結果）與 `/payments`（`id`、`user_id`、`status`、`from`、`to`）。帳變查詢轉給 platform，只帶它認得的篩選，由 platform 驗證。下注與儲值查詢的篩選由 admin 自己解析（不合法時回 `400 InvalidRequest`），再透過 gRPC 向 game 與 payment 查詢。時間為 RFC 3339，`[from, to)`。

稽核動作：`member.status`（前後值 `{status}`）與 `wallet.adjust`（前值 `{balance}`，後值 `{kind, balance, amount, ledger_id}`），目標類型為 `member`。

### 重設玩家 TOTP

9.4 階段。遺失驗證器又用完所有救援碼的玩家可以在登入頁申請關閉 TOTP，但要等待 72 小時（[01-auth-service.zh-TW.md](01-auth-service.zh-TW.md#沒有驗證器也沒有救援碼以-email-申請關閉-totp)）。客服核對身分後可以立即關閉，玩家自己的申請隨之結束。玩家自己的申請生效的那次登入，在會員頁的登入紀錄顯示為 `totp_reset`（橘色，與 `recovery_code` 相同）。客服關閉玩家 TOTP 的方式：

- `POST /members/:id/totp/reset {reason}` 需要 `members.totp_reset` 權限（超級管理員、operator）、管理員自己的新驗證碼（[step-up](#step-up再次驗證)）與原因。原因應寫明如何核對身分：申請要從帳號的 Email 寄出，且玩家答得出只有本人知道的事（最近的儲值、註冊時間）。管理後台的對話框也會提示。
- auth（`ResetUserTotp`）刪除金鑰、救援碼與更換驗證器的時間窗口，撤銷所有 token（持有 session 的人也會被登出），並寄信通知玩家。接著 admin 請 game 關閉該會員的遊戲連線（原因 `admin`）；踢線失敗只記 log，與封鎖相同。
- 玩家只用密碼即可登入，之後可以重新開啟 TOTP。
- TOTP 未開啟的會員回 `409 Conflict`；不存在的會員回 `404`。
- 請求帶 `idempotency_key`（8–64 字元，管理後台每個對話框一個），轉給 auth，與重設一起保存。稽核紀錄在 auth 完成重設後才寫入，寫入失敗（或回應遺失）時，重試不能卡在 TOTP 已關閉：帶同一個鍵時，auth 回覆先前那次重設並標示 `replayed`，不再寄信、不會再重設一次，並重新發布 token version；admin 若找不到帶這個鍵的紀錄就補寫。用在其他會員的鍵回 `400`。

稽核動作 `member.totp_reset`（前值 `{totp_enabled: true}`，後值 `{totp_enabled: false, idempotency_key}`），目標類型為 `member`。

### 雙人核准

9.2 階段。單筆調整超過 `ADMIN_APPROVAL_THRESHOLD` 點（10,000；設為 `0` 即關閉核准），不論加或扣，都不會立即執行：它會變成一筆申請，由另一位管理員核准或駁回。所有角色都要申請，超級管理員也一樣。

```
pending   ──核准──────────────────▶ approving ──已入帳──▶ approved
approving ──platform 拒絕──────────▶ pending
approving ──結果不明，保留期已過──▶ 再次核准（同一個冪等鍵）
pending   ──駁回或撤回────────────▶ rejected
pending   ──超過 ADMIN_APPROVAL_TTL──▶ expired
```

- **申請：** 同一個呼叫 `POST /members/:id/wallet/adjust`，檢查也相同（權限、調整上限、原因、已驗證的會員）並需 step-up。超過門檻時回 `202` 與申請內容（狀態 `pending`），而不是帳變，錢不會動。申請保留冪等鍵：重試會回同一筆申請，拿這個鍵送另一筆調整則回 `409`。
- **核准：** `POST /approvals/:id/approve` **（step-up）**，必須是申請人以外的管理員（否則 `403 OwnRequest`），而且自己也能做這筆調整：權限與調整上限會以核准者的身分再檢查一次（finance 只能核准贈點）。只有核准會動錢，並使用申請的冪等鍵，所以不論核准送出幾次，錢包只變動一次。申請會先被認領（`approving`）：同一時間只有一位核准者持有它，另一位會收到 `409 ApprovalInProgress`。platform 拒絕時（例如 `InsufficientBalance`：餘額在動錢時才檢查），錢沒有動，申請回到 pending。結果不明時（逾時、連線中斷），錢可能已經動了，所以申請維持 `approving`：不能駁回、不會過期；保留期過後（一分鐘，若 `ADMIN_UPSTREAM_TIMEOUT` 的三倍更長則取之），任何能核准它的管理員都可以再次核准，冪等鍵保證錢只動一次。已核准的申請被重試時，回傳申請本身。
- **駁回：** `POST /approvals/:id/reject {reason}`（必填原因），由能核准它的管理員執行。申請人也可用同樣方式撤回自己的申請。只有 pending 的申請能駁回（有人正在核准時回 `409 ApprovalInProgress`，已結案則回 `409 RequestClosed`）。其他有專用 code 的拒絕原因列在 [07-protocol.zh-TW.md](07-protocol.zh-TW.md#後台拒絕的原因)。
- **過期：** 超過 `ADMIN_APPROVAL_TTL`（24 小時）仍為 pending 的申請即過期：不能再核准，並列為 `expired`。不會刪除任何資料；狀態在讀取時計算。
- **列表：** `GET /approvals?status=pending|approved|rejected|expired|all`（預設 pending，包含 `approving`），給能調整錢包的角色（`wallet.adjust` 或 `wallet.bonus`）。`/me` 帶有 `approval_threshold`，管理後台在送出前就會說明這筆調整需要等候核准。

稽核（目標類型 `member`）：申請時記 `wallet.adjust_request`（後值 `{request_id, kind, amount, expires_at}`，原因為申請的原因）；核准時以核准者記一般的 `wallet.adjust`，後值多了 `request_id` 與 `requested_by`；駁回記 `wallet.adjust_reject`（後值 `{request_id, status}`，原因為駁回者的原因）。

### 網段白名單

Kubernetes 上的後台網站只接受白名單裡的網段，即使密碼與 TOTP 驗證碼外洩，也無法從其他地方使用。做法是 `admin` 路由上的 Envoy Gateway `SecurityPolicy`（`deploy/apps/base/gateway/admin-allowlist.yaml`）：名單外的請求在 Gateway 就回 `403`，到不了 admin-web；頁面、API 與 WebSocket 都一樣。platform 與 play 網站不受影響。

- **名單：** base 預設拒絕：只允許 loopback，而經過 Gateway 的請求不會來自 loopback，所以 overlay 沒設定時，後台網站誰都連不到。每個 overlay 都要以 patch `/spec/authorization/rules/0/principal/clientCIDRs` 指定自己的網段；對外的 overlay 列出辦公室與 VPN。
- **來源位址**是 Envoy 看到的 TCP 連線端：沒有 `ClientTrafficPolicy` 信任 `X-Forwarded-For`，所以用戶端無法冒充其他位址。若前面有會隱藏來源的負載平衡器或 SNAT，所有請求都會以它的內網位址到達，**這時名單若列私有網段就等於全部放行**：應設定信任負載平衡器的標頭（`clientIPDetection`），並列出公開位址。
- **本機**的 Docker Desktop 讓所有請求都以它自己的位址（`172.20.0.6`）到達 Envoy，不論瀏覽器在哪裡，所以本機叢集只能全部允許或全部拒絕：local overlay 允許私有網段，因為它的 Gateway 只在 localhost。已在本機以縮小的名單驗證：後台網站、API 與 `/ws` 回 `403`，platform 網站回 `200`。
- **Compose** 沒有白名單：它的後台網站在 localhost。

### 營運（5.2b 階段）

- **線上玩家：** game 列出連在任一節點上的玩家（realtime presence）；admin 依會員由新到舊排序、取出該頁，再到 auth 查會員資料（`ListUsers` 帶 `ids`）。`page.total` 是全部線上玩家數。
- **踢線：** 需填原因（`members.kick`）。game 對會員的連線送出踢線通知（原因 `admin`）並關閉；回應會說關了幾條連線（會員不在線上時為 0，仍會記錄）。和封鎖不同，踢線只斷線：會員可以馬上再開遊戲。
- **遊戲目錄：** 列出、新增或整筆取代遊戲（新增時送 `create: true`，code 已被使用就回 `409 GameExists`，不會在不知情下被取代；`provider`、`name`、`status` 為 active、maintenance 或 hidden、`sort`、`launch_url`；遊戲不能換供應商）、移除遊戲，以及上傳圖示（正方形 PNG、JPEG 或 WebP，邊長 256 到 1024 像素，最多 1 MiB；由 platform 檢查）。供應商選項來自 `/providers`。platform 公開提供圖示；admin 在 `/api/admin/v1/games/:code/icon` 提供同一張圖示（同樣公開，因為 `<img>` 無法帶 token），並把 `icon_url` 改寫成這個路徑，所以管理後台不需要連到 platform 的路由。ETag 會原樣轉送，瀏覽器只需重新驗證，不必再下載。
- **公告：** 大廳顯示的文字，各有 `sort` 與選填的開始、結束時間（RFC 3339；不填代表立即開始、永不結束）。新增時需帶 `idempotency_key`（8–64 字元，每則新公告一把；管理後台每個對話框產生一把）：用同一把重試會拿到第一次建立的公告，同一把搭配不同內容則為 `Conflict`。platform 會把管理員記為操作者（`admin:<id>`）。

目錄變更的原因為選填。稽核動作：`member.kick`（後值 `{sessions}`，目標 `member`）；`game.put`（遊戲欄位的前後值，新遊戲的前值為 null）、`game.icon`（後值 `{icon_url, bytes}`）與 `game.delete`（前值），目標 `game`；`announcement.create`、`announcement.update`（前後值）與 `announcement.delete`（前值；如上所述在重試時補寫者，後值為 `{recorded_late: true}`），目標 `announcement`。補寫的 `game.delete` 後值相同。

## 即時監控

5.2c 階段。儀表板計算 platform 結束的局，所以任何 provider 的局都會算進去，不論是我們自己的遊戲還是第三方的。

```mermaid
flowchart LR
    platform["platform"] -- "outbox，與該局同一個交易" --> nats[["NATS PLATFORM stream<br/>platform.round.closed"]]
    nats -- "durable consumer admin-dashboard<br/>（每個事件只給一個節點）" --> mon["admin<br/>儀表板 consumer"]
    mon -- "一支 script：只計一次" --> redis[("Redis admin:{dash}:*<br/>每日與每分鐘合計、玩家（HyperLogLog）、動態")]
    mon -- "RoundFeed、BigWin" --> hub["admin realtime Hub<br/>（broker：所有節點）"]
    tick["儀表板推送器<br/>（每個節點，每秒）"] -- 讀取 --> redis
    tick -- "DashboardTick 給自己節點上的儀表板" --> dash["admin-web 儀表板"]
    hub -- WS --> dash
```

儀表板內容：

- 線上玩家數（game 的數字，5 秒內重複使用；game 沒回應時顯示 `—`）
- 今日下注、派彩、GGR（下注 − 派彩）、RTP（派彩 ÷ 下注）、局數與活躍玩家數（估計值）
- 最近 60 分鐘每分鐘的下注、派彩與局數
- 最新 50 局與最新 20 筆大獎

**計算方式。** 每局結束時 platform 寫出 `platform.round.closed`：可能是一次 settle 呼叫，也可能是以 debit、credit、rollback 進行的局的最後一筆 credit。事件帶淨下注額（扣掉已 rollback 的 debit）與總派彩。沒有結束的局不會計入。所有 admin 節點共用一個 durable consumer `admin-dashboard` 讀取事件，所以每個事件只會交給一個節點。consumer 第一次建立時從今天零點開始讀；之後從上次停下的地方接續，所以 admin 停機期間發出的事件，回來後會補算。計入一局由一支 Redis script 完成：先把 `{game_code}:{round_id}` 標記為已計入（保留 8 天，比 stream 保留事件的時間長），再累加當日與當分鐘的合計、當日玩家與動態。重送的事件不會重複計入。Redis 沒有接受的事件會在 2 秒後重送。這些 key 共用 hash tag `{dash}`，所以在 Redis cluster 上也能執行。日與分鐘依 `REPORT_TIMEZONE`（預設 `Asia/Taipei`）切分，與報表相同（[12-accounting.zh-TW.md](12-accounting.zh-TW.md)）。這些數字來自事件，可能和報表略有差異。

**大獎。** 有下注、且派彩至少是下注 `ADMIN_BIG_WIN_MULTIPLE`（50）倍的局。免費局（沒有下注）不算大獎。

**推送。** 計入某局的節點透過 realtime broker 把它以 `RoundFeed` 送給所有開著的儀表板；大獎另外再送一次 `BigWin`。每隔 `ADMIN_DASHBOARD_INTERVAL`（1 秒），每個節點把 `DashboardTick` 送給開在自己節點上的儀表板。推送都是盡力而為。儀表板剛開啟、或錯過推送時，會讀取 `GET /dashboard/summary` 與 `GET /dashboard/feed`。

**誰可以看。** WebSocket 使用 admin 的 realtime port（8081，由 admin-web 的 nginx 代理為 `/ws`）。`Hello` 帶管理員的 access token，檢查方式與 HTTP API 相同，角色需要 `members.view`。開著的儀表板會比 access token 活得久，所以每 15 秒會重新檢查 token 版本與管理員狀態。session 已結束或管理員已停用的儀表板會收到 `Error{InvalidToken}` 並被關閉。admin-web 接著會更新 token 後重新連線，或登出。

## API（前綴 `/api/admin/v1`）

標示 **（step-up）** 的路由需要帶新驗證碼取得的 `X-Step-Up` header（[Step-up](#step-up再次驗證)）。

| 分類 | Method | Path |
|---|---|---|
| 認證 | POST | `/auth/login`、`/auth/login/mfa`、`/auth/totp/enable`、`/auth/refresh`、`/auth/logout` |
| 本人 | GET | `/me`（含角色的權限，以及 `adjust_limit`：單筆調整可動用的點數，不限額或無權限時為 null；以及 `approval_threshold`：超過即需核准，無需核准或無權限時為 null；登入與換發的回應也帶相同內容） |
| | PUT | `/me/password` |
| | POST | `/me/step-up`（`{code}`；回應 `{step_up_token, until}`，見 [Step-up](#step-up再次驗證)） |
| 儀表板 | GET | `/dashboard/summary`（線上玩家數、今日合計、最近 60 分鐘）、`/dashboard/feed`（最新的局與大獎） |
| 會員 | GET | `/members`（篩選 `keyword`、`status`）、`/members/:id` |
| | PUT | `/members/:id/status`（`{status: active\|banned, reason}`）**（step-up）** |
| | POST | `/members/:id/kick`（`{reason}`；回應 `{sessions}`） |
| | POST | `/members/:id/totp/reset`（`{reason, idempotency_key}`；[重設玩家 TOTP](#重設玩家-totp)）**（step-up）** |
| | GET | `/players/online`（`page`、`size`；目前在玩的會員） |
| 錢包 | GET | `/members/:id/wallet` |
| | POST | `/members/:id/wallet/adjust`（`{kind, amount, reason, idempotency_key}`；超過門檻回 `202` 與申請）**（step-up）** |
| 核准 | GET | `/approvals`（`status`、`page`、`size`；[雙人核准](#雙人核准)） |
| | POST | `/approvals/:id/approve` **（step-up）**、`/approvals/:id/reject`（`{reason}`） |
| 查詢 | GET | `/ledger`、`/rounds`、`/rounds/:id`、`/payments` |
| 目錄 | GET | `/games`、`/providers` |
| | PUT/DELETE | `/games/:code`（`{provider, name, status, sort, launch_url, reason, create}`；DELETE 可帶選填的 `{reason}`） |
| | PUT | `/games/:code/icon`（圖片本身作為 body，類型放在 `Content-Type`） |
| | GET | `/games/:code/icon`（公開：來自 platform 的圖示） |
| | GET/POST | `/announcements`（`{text, sort, starts_at, ends_at, idempotency_key}`；key 只用於新增） |
| | PUT/DELETE | `/announcements/:id` |
| 報表 | GET | `/reports/revenue`、`/reports/games`、`/reports/players`、`/reports/payments` |
| 對帳 | GET/POST | `/reconciliations`、`/reconciliations/:id/items`、`/reconciliations/items/:id/resolve` |
| 設定 | GET/PUT | `/settings` |
| 管理員 | GET/POST/PUT | `/admins`、`/admins/:id`（名稱、角色、狀態、原因）；POST 與 PUT **（step-up）** |
| | POST | `/admins/:id/totp/reset`（原因）**（step-up）** |
| | GET | `/roles` |
| 稽核 | GET | `/audit-logs`（篩選 `admin_id`、`action`、`target_type`、`target_id`、`from`、`to`；新的在前） |

WebSocket（`/ws`，realtime port）：`Hello` 帶管理員的 access token；伺服器回 `Welcome`，之後推送 `DashboardTick`（摘要，每秒）、`RoundFeed`（每一局結束）與 `BigWin`（[07-protocol.zh-TW.md](07-protocol.zh-TW.md#管理後台-opcodeadmin-ws)）。

## 資料表（admin_db）

| 資料表 | 主要欄位 |
|---|---|
| `admin_users` | id、email、password_hash、name、role、totp_secret_enc、totp_enabled、status、token_version、last_login_at、created_at |
| `admin_refresh_tokens` | 同 auth 的 refresh_tokens 設計 |
| `audit_logs` | id、admin_id、action、target_type、target_id、before（JSON）、after（JSON）、reason、ip、created_at |
| `adjust_requests` | id、member_id、member_email、kind、amount、reason、idempotency_key（唯一）、status、requested_by、requested_by_email、expires_at、decided_by、decided_by_email、decided_at、decision_reason、ledger_id、created_at |
