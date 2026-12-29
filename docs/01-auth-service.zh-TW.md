# 01 認證服務（auth）

[English](01-auth-service.md) | 繁體中文

負責玩家身分的完整生命週期：註冊 → Email 驗證 → 登入（可選 TOTP）→ Token 簽發、輪替與撤銷。其他服務只**驗證** Token，不回頭呼叫 auth。

## 功能

| 功能 | 說明 |
|---|---|
| 註冊 | Email + 密碼 + 暱稱，建立 `pending` 帳號並寄送 6 位數驗證碼 |
| Email 驗證 | 驗證成功後帳號轉為 `active`，並直接登入（回傳 Token） |
| 登入 | Email + 密碼；若啟用 TOTP，需再完成第二步驟 |
| TOTP 兩步驟驗證 | RFC 6238（Google Authenticator 等），玩家可選擇啟用 |
| 救援碼 | 啟用 TOTP 時發出 10 組只能用一次的救援碼，供遺失驗證器時使用（[見下文](#救援碼)） |
| Token | Access Token（15 分鐘）+ Refresh Token（輪替；閒置 7 天或登入滿 30 天，先到者為準，就要重新登入） |
| 忘記密碼 | Email 驗證碼重設密碼，重設後撤銷所有 Token |
| 個人資料 | 查詢/修改暱稱與信件語言、修改密碼 |
| 帳號狀態 | `pending` / `active` / `banned`（由 admin 透過內部 gRPC API 設定） |

## API

公開（前綴 `/api/auth/v1`）：

| Method | Path | 說明 |
|---|---|---|
| POST | `/register` | 註冊並寄送驗證碼。`lang`（`en` 或 `zh-TW`）決定帳號的信件語言，沒帶時依 `Accept-Language` 標頭。Email 已有帳號時直接回 `409 EmailTaken`，不寄驗證碼；尚未驗證的帳號則重新註冊 |
| POST | `/register/verify` | 以驗證碼**與密碼**驗證 Email，成功即回傳 Token |
| POST | `/register/resend` | 重寄驗證碼（60 秒冷卻） |
| POST | `/login` | 登入。回傳 `{mfa_required: false, tokens}`；啟用 TOTP 者回傳 `{mfa_required: true, mfa_token}`（短效），有關閉 TOTP 的申請時另帶 `totp_reset_due_at`；申請到期後回傳 `{tokens, totp_reset: true}` |
| POST | `/login/mfa` | 以 `mfa_token` + TOTP 碼 `code` 或救援碼 `recovery_code`（擇一）完成登入；使用救援碼時回傳的 Token 會帶 `reenroll` |
| POST | `/login/totp-reset` | 帶 `mfa_token`，沒有 App 也沒有救援碼時：申請在 72 小時後關閉 TOTP（202 `{due_at}`；見下文） |
| POST | `/token/refresh` | 以 Refresh Token 換新一組 Token（輪替） |
| POST | `/logout` | 撤銷目前的 Refresh Token 家族（204） |
| POST | `/password/forgot` | 寄送重設密碼驗證碼 |
| POST | `/password/reset` | 以驗證碼重設密碼（204） |
| GET | `/me` | 個人資料（需登入）；有關閉 TOTP 的申請時帶 `totp_reset_due_at` |
| PATCH | `/me` | 修改 `nickname`、`lang`（信件語言），或兩者 |
| POST | `/me/password` | 修改密碼（需舊密碼）；登出所有裝置並回傳新的 Token |
| POST | `/me/totp/setup` | 產生 TOTP secret 與 `otpauth://` URI。TOTP 已啟用時，需帶救援碼登入時取得的 `reenroll_token` |
| POST | `/me/totp/enable` | 輸入一次 TOTP 碼確認後啟用（帶 `reenroll_token` 時則是更換驗證器）；回傳個人資料與 `recovery_codes`，只顯示這一次 |
| POST | `/me/totp/disable` | 輸入 TOTP 碼 `code` 或救援碼 `recovery_code` 後停用；救援碼一併刪除 |
| DELETE | `/me/totp/reset` | 取消關閉 TOTP 的申請（任何 session 皆可） |
| POST | `/me/totp/recovery-codes` | 重新產生一組救援碼（需輸入 TOTP 碼）；舊的隨即作廢 |

內部，僅供 admin 使用：gRPC 服務 `slotdemo.auth.v1.UserService`（[proto/slotdemo/auth/v1/user.proto](../app/backend/proto/slotdemo/auth/v1/user.proto)），port 9090（`go run`：9081），需要內部 token。Gateway 不會路由到它，auth 也沒有 `/internal` HTTP 路由。慣例見 [07-protocol.zh-TW.md](07-protocol.zh-TW.md#內部-grpc-api)。

| RPC | 說明 |
|---|---|
| `ListUsers` | 會員列表（關鍵字、狀態、分頁；`ids`：最多 100 個 ID，供 admin 的線上玩家使用） |
| `GetUser` | 會員詳情（含最近 20 筆登入紀錄）；`NotFound` |
| `SetUserStatus` | 封鎖（`BANNED`）或解封（`ACTIVE`）；封鎖時遞增 `token_version` 並撤銷所有 Refresh Token。尚未驗證的會員：`FailedPrecondition`（`Conflict`） |
| `ResetUserTotp` | 客服關閉會員的 TOTP：刪除金鑰、救援碼與更換驗證器的時間窗口，撤銷所有 token，並寄信通知會員。`idempotency_key` 在重設的 transaction 內寫入 `totp_resets`，所以只有重設 commit 了才會有這筆紀錄：帶同一個 key 重試時回覆 `replayed`，不再寄信，也不會再重設一次（即使會員已重新啟用 TOTP）；同一個 key 同時送來、搶輸的請求也回覆 replay；用在其他會員的 key 回 `InvalidArgument`。commit 之後先登出、最後才寄信（郵件伺服器慢也不會讓會員保持登入），即使呼叫端已放棄也會完成。TOTP 未開啟：`FailedPrecondition`（`Conflict`）；`NotFound` |

## 流程

### 註冊與驗證

```mermaid
sequenceDiagram
    participant C as Client
    participant A as auth
    participant R as Redis
    participant M as Mailpit/SMTP
    C->>A: POST /register
    A->>A: 建立 users（status=pending）<br/>產生 6 位數驗證碼
    A->>R: SET NX auth:verify_cd:register:{email}（冷卻 60 秒）
    A->>R: HSET auth:verify:register:{email}（hash、嘗試次數，10 分鐘）
    A->>M: 寄信
    A-->>C: 202
    C->>A: POST /register/verify（email、password、code）
    A->>R: 比對 hash，嘗試次數 ≤ 5
    A->>A: 比對密碼
    A->>R: 刪除驗證碼
    A->>A: status=active，簽發 Token
    A-->>C: 200 {tokens}
```

對尚未驗證的 Email 再次註冊，會覆蓋密碼與暱稱，讓打錯資料的玩家可以重來。因此驗證時也必須比對**目前的**密碼：否則最後一個註冊的人，可以讓信箱擁有者啟用一個不是自己設定密碼的帳號（帳號接管／pre-hijacking）。密碼錯誤算一次驗證碼嘗試，但不會讓驗證碼失效。

### 登入（含 TOTP）

1. `POST /login`：驗證密碼（Argon2id）。失敗累計 5 次鎖定 15 分鐘。鎖定期間不論密碼對錯，都回傳與 Email 不存在時相同的 `401 InvalidCredentials`，避免透過鎖定判斷 Email 是否已註冊；登入紀錄會記為 `locked`。
2. 未啟用 TOTP → 直接回傳 Token。
3. 已啟用 → 回傳 `{mfa_required: true, mfa_token}`（5 分鐘、單次使用，存 Redis）。玩家自己申請關閉 TOTP 且已到期時，這次登入改為關閉 TOTP 並直接回傳 Token（[見下文](#沒有驗證器也沒有救援碼以-email-申請關閉-totp)）。
4. `POST /login/mfa`：驗證 TOTP（允許前後 1 個時間窗，並記錄已用過的時間窗以防重放），或使用一組救援碼 → 回傳 Token。

已啟用 TOTP 的登入，從密碼到取得 Token（以救援碼代替 App 驗證碼：見[救援碼](#救援碼)）：

```mermaid
sequenceDiagram
    participant C as Client
    participant A as auth
    participant R as Redis
    participant D as MySQL
    C->>A: POST /login（email、password）
    A->>D: 依 email 查 users
    alt 帳號鎖定中、密碼錯誤或 Email 不存在
        A->>D: 密碼錯誤：failed_login_count +1（第 5 次鎖定 15 分鐘）<br/>login_logs = bad_password / locked
        A-->>C: 401 InvalidCredentials（三種情況回應相同）
    else 尚未驗證或已封鎖
        A-->>C: 403 EmailNotVerified / AccountBanned
    else 已啟用 TOTP
        A->>R: HSET auth:mfa:{mfa_token} uid、n=0（5 分鐘）
        A-->>C: 200 {mfa_required, mfa_token}
    end
    C->>A: POST /login/mfa（mfa_token、code）
    A->>R: auth:mfa:{mfa_token} 的 n +1（Lua）
    A->>D: 依 uid 查 users
    alt token 不存在、已過期或已試超過 5 次，或玩家已不是 active、已關閉 TOTP
        A-->>C: 401 InvalidToken（重新登入）
    end
    A->>A: 解密保存的 secret
    A->>R: INCR auth:totp_fail:{uid}（比對前先計數，從第一次起 15 分鐘）
    alt 錯誤已超過 5 次
        A->>D: login_logs = mfa_failed
        A-->>C: 429 TooManyRequests
    end
    A->>A: VerifyTOTP：目前這一步，或前後各一步
    A->>R: SET NX auth:totp_used:{uid}:{step}（90 秒）
    alt 驗證碼錯誤，或該時間步已用過（重放）
        A->>D: login_logs = mfa_failed
        A-->>C: 400 InvalidOTP（可用同一個 mfa_token 再試）
    else 正確且未用過
        A->>R: DEL auth:totp_fail:{uid}、DEL auth:mfa:{mfa_token}
        A->>D: 同一個 transaction：last_login_*、failed_login_count = 0、<br/>login_logs = success、refresh token
        A-->>C: 200 {tokens}
    end
```

### 救援碼

- 啟用 TOTP 時發出 10 組救援碼，只在 `recovery_codes` 回傳這一次。每組是 80 bit 亂數的 Crockford base32，顯示為 `xxxx-xxxx-xxxx-xxxx`；輸入時不分大小寫、可省略連字號與空白，O 視為 0，I/L 視為 1。
- 只儲存救援碼的 SHA-256（`totp_recovery_codes`）。80 bit 亂數無從猜測，快速雜湊即已足夠。
- 每組只能用一次，可在 `/login/mfa` 與 `/me/totp/disable` 代替 TOTP 碼。輸錯的救援碼與 TOTP 碼共用同一個錯誤次數上限（以及 `mfa_token` 的 5 次嘗試）。
- 以救援碼登入會在登入紀錄記為 `recovery_code`，並寄信通知玩家及剩餘數量。以救援碼停用 TOTP 也會寄信通知。救援碼與它的用途（寫入登入紀錄並簽發 Token，或停用 TOTP）在同一個 transaction 內核銷，出錯時不會白白用掉。寄信失敗只寫 log，不影響請求結果。
- `/me/totp/recovery-codes` 會換掉整組救援碼；只接受 TOTP 碼，只持有舊救援碼的人無法換到新的。停用 TOTP 時救援碼一併刪除。
- TOTP 啟用期間，`/me`（以及 TOTP 相關回應）會帶 `recovery_codes_left`。
- 以救援碼登入會開啟**更換驗證器的時間窗口**（`auth.totpReenrollWindow`，預設 30 分鐘）。登入回傳的 Token 會帶 `reenroll: {token, until}`；伺服器只保存 token 的雜湊（`auth:totp_reenroll:{uid}`），之後再以救援碼登入會換成新的。請求內容帶 `reenroll_token` 時，即使 TOTP 已啟用也能使用 `/me/totp/setup` 與 `/me/totp/enable`。窗口屬於那次登入，而不是玩家：玩家的其他 session（例如留在共用電腦上的 access token）沒有這個 token，只會得到 `409`。確認新 App 的驗證碼後，會取代舊 secret、作廢舊救援碼、發出新的一組、關閉窗口並寄信通知玩家。停用 TOTP 也會關閉窗口。持有密碼與一組救援碼的人同樣能這麼做，登入後與更換後的通知信就是提醒玩家的機制。

#### 從遺失驗證器到恢復登入

玩家從取得救援碼、遺失驗證器，到在新裝置上重新啟用兩步驟驗證的完整流程：

```mermaid
flowchart TD
    subgraph S0["0 · 取得救援碼（開啟 TOTP 時，不是註冊時）"]
        on["安全設定頁：開啟兩步驟驗證<br/>POST /me/totp/setup、掃描、POST /me/totp/enable"] --> ten["10 組救援碼，只顯示這一次<br/>（auth 只保存雜湊）"]
        ten --> keep["複製、下載或列印，再輸入其中一組確認<br/>（platform-web 關閉前會要求）；<br/>不要和驗證器放在同一支手機（密碼管理器、印出來）<br/>隨時可用 App 驗證碼換一組新的"]
    end

    keep --> start(["遺失驗證器<br/>（手機遺失或重置、App 被刪除）"])
    start --> login

    subgraph S1["1 · 登入"]
        login["Email + 密碼<br/>POST /login"] --> pw{"密碼正確<br/>且帳號未鎖定？"}
        pw -- 否 --> pwfail["401 InvalidCredentials<br/>（連錯 5 次鎖定 15 分鐘）"]
        pwfail --> login
        pw -- 是 --> token["mfa_required + mfa_token<br/>（5 分鐘、最多 5 次）"]
    end

    token --> mfa["第二步：頁面要求輸入<br/>驗證器的驗證碼"]
    mfa --> has{"手上有保存的<br/>救援碼？"}
    has -- 否 --> stuck(["在登入頁申請關閉 TOTP<br/>（等待 72 小時，寄信通知），或聯絡客服，<br/>核對身分後關閉 (*)"])

    subgraph S2["2 · 輸入救援碼"]
        enter["直接點「改用救援碼」<br/>（不需要先輸錯 App 驗證碼）<br/>POST /login/mfa {recovery_code}"]
        enter --> tok{"mfa_token 仍有效？<br/>（每次嘗試用掉 5 次中的 1 次）"}
        tok -- 否 --> expired["401 InvalidToken"]
        expired --> login
        tok -- 是 --> lim{"未達錯誤次數上限？<br/>（防猜測：15 分鐘內 App 驗證碼<br/>與救援碼合計錯 5 次）"}
        lim -- 否 --> wait["429 TooManyRequests：<br/>最多等 15 分鐘後重新登入<br/>（mfa_token 只有 5 分鐘）"]
        wait --> login
        lim -- 是 --> ok{"格式正確、屬於此玩家<br/>且尚未使用？"}
        ok -- 否 --> wrong["400 InvalidOTP<br/>（計入錯誤次數）"]
        wrong --> enter
        ok -- 是 --> spend["同一個 transaction：核銷救援碼、<br/>login_logs = recovery_code、簽發 Token"]
        spend --> mail1["寄信：已使用救援碼，<br/>剩 N 組"]
    end

    has -- 是 --> enter

    mail1 --> win["為這個用戶端開啟更換驗證器的時間窗口：<br/>Token 帶 reenroll {token, until}<br/>（30 分鐘，auth.totpReenrollWindow）"]

    subgraph S3["3 · 更換驗證器"]
        win --> page["登入後直接進入安全設定頁：<br/>設定新的驗證器"]
        page --> intime{"時間窗口仍有效？"}
        intime -- 否 --> again{"還有其他<br/>救援碼？"}
        intime -- 是 --> setup["用新裝置掃描<br/>POST /me/totp/setup {reenroll_token}"]
        setup --> code["輸入新 App 的驗證碼<br/>POST /me/totp/enable {code, reenroll_token}"]
        code --> open2{"時間窗口仍有效？"}
        open2 -- 否 --> again
        open2 -- 是 --> confirm{"新 App 的<br/>驗證碼正確？"}
        confirm -- 否 --> retry["400 InvalidOTP：重新輸入<br/>（舊驗證器與救援碼仍有效）"]
        retry --> code
        confirm -- 是 --> replaced["新 secret 取代舊的，<br/>舊救援碼作廢、發出 10 組新救援碼，<br/>時間窗口關閉"]
        replaced --> mail2["寄信：已更換驗證器"]
        mail2 --> fresh["複製或下載<br/>新救援碼後保存"]
    end

    again -- "是：重新登入，<br/>開啟新的窗口" --> login
    again -- 否 --> stuck
    fresh --> done(["在新裝置上恢復兩步驟驗證，<br/>並有一組新的救援碼"])
```

登入的第二步一開始就有「改用救援碼」：知道驗證器已經不見的玩家可以直接切換，不需要先輸錯 App 驗證碼。錯誤次數上限只是用來防猜測，App 驗證碼和救援碼合併計算，所以先亂試 App 驗證碼反而會用掉額度。

一組救援碼就足以恢復：以救援碼登入會開啟更換驗證器的時間窗口，玩家可以直接設定新的驗證器，不需要遺失的那一個的驗證碼。新 App 的驗證碼確認之前什麼都不會改變，中途放棄的話，舊驗證器和剩下的救援碼都還有效。

(*) 一組救援碼都沒有的玩家有兩條路：在登入頁申請關閉 TOTP，等待 72 小時後生效（[見下文](#沒有驗證器也沒有救援碼以-email-申請關閉-totp)）；或聯絡客服，由客服核對身分後立即關閉（[04-admin-service.zh-TW.md](04-admin-service.zh-TW.md#重設玩家-totp)）。之後玩家以密碼登入並重新開啟。玩家可以看到剩餘數量，剩 3 組以下 platform-web 會提醒，每次以救援碼登入後的通知信也會寫剩幾組。

auth 在輸入救援碼這一步的處理：

```mermaid
sequenceDiagram
    participant C as Client
    participant A as auth
    participant R as Redis
    participant D as MySQL
    participant M as SMTP
    C->>A: POST /login/mfa {mfa_token, recovery_code}
    A->>R: mfa token：嘗試次數 +1（最多 5 次），取得 uid
    A->>D: 玩家為 active 且已啟用 TOTP？
    A->>D: BEGIN
    A->>R: auth:totp_fail:{uid} +1（比對前先計數）
    alt 已達錯誤次數上限
        A->>D: ROLLBACK
        A->>D: login_logs = mfa_failed
        A-->>C: 429 TooManyRequests
    else 未達上限
        A->>A: 正規化救援碼，計算 SHA-256
        A->>D: UPDATE totp_recovery_codes SET used_at<br/>WHERE 玩家、雜湊、used_at IS NULL
        alt 沒有更新任何一列（錯誤或已使用）
            A->>D: ROLLBACK
            A->>D: login_logs = mfa_failed
            A-->>C: 400 InvalidOTP
        else 更新一列
            A->>R: 刪除 totp_fail
            A->>D: users.last_login_*、login_logs = recovery_code、<br/>refresh token
            A->>D: COMMIT
            A->>R: 刪除 mfa token
            A->>R: SET auth:totp_reenroll:{uid} = 新 token 的雜湊（30 分鐘）
            A->>M: 寄信：已使用救援碼，剩 N 組
            A-->>C: 200 {tokens, reenroll: {token, until}}
        end
    end
```

### 沒有驗證器也沒有救援碼：以 Email 申請關閉 TOTP

既沒有 App 也沒有救援碼的玩家仍然可以自行恢復，只是要等，讓帳號本人有機會阻止別人這麼做：

- 登入的第二步（密碼正確之後），platform-web 提供「也沒有救援碼？」。`POST /login/totp-reset {mfa_token}`（算一次 `mfa_token` 的嘗試，token 仍可繼續使用）會在 `totp_reset_requests` 建立一筆申請，`auth.totpResetWait`（預設 72 小時）後到期，並寄信通知玩家：何時生效、來自哪個 IP、如何取消。申請中再申請一次，回覆的是同一筆，不會再寄信，也不會延後時間。
- 申請中，`/login` 會連同 `mfa_token` 回傳 `totp_reset_due_at`，`/me` 也會帶 `totp_reset_due_at`。platform-web 在已登入 session 的每一頁都會顯示，並提供取消：`DELETE /me/totp/reset`（任何 session 皆可；會寄信通知；沒有申請時回 `409`）。
- 變更或重設密碼也會取消申請（並寄信），TOTP 有任何其他變動時也一樣：開啟、關閉、更換驗證器，或客服重設。所以申請的人在到期那一刻必須知道密碼；帳號本人收到通知信後，用 App 登入取消，或變更密碼，就能阻止。
- 等待期滿後的第一次密碼登入時生效；不靠排程，在那之前什麼都不會改變。那次登入會像客服重設一樣關閉 TOTP（金鑰、救援碼、更換驗證器的時間窗口、所有 Token），寄信通知玩家，直接回傳 Token 並帶 `totp_reset: true`，不需要第二步；登入紀錄記為 `totp_reset`。platform-web 會帶玩家到安全設定頁重新開啟。

```mermaid
sequenceDiagram
    participant C as 用戶端
    participant A as auth
    participant D as MySQL
    participant M as 郵件
    C->>A: POST /login {email, password}
    A-->>C: mfa_required、mfa_token
    C->>A: POST /login/totp-reset {mfa_token}
    A->>D: totp_reset_requests：pending，72 小時後到期
    A->>M: 「申請關閉兩步驟驗證」（時間、IP、如何取消）
    A-->>C: 202 {due_at}
    alt 帳號本人取消（任何已登入的 session，或變更密碼）
        C->>A: DELETE /me/totp/reset
        A->>D: status = cancelled
        A->>M: 「已取消關閉兩步驟驗證」
    else 72 小時後
        C->>A: POST /login {email, password}
        A->>D: 同一個 transaction：關閉 TOTP、清除救援碼、<br/>撤銷 Token、status = done
        A->>M: 「已關閉兩步驟驗證」
        A-->>C: Token、totp_reset: true（不需第二步）
    end
```

### Refresh Token 輪替與重用偵測

- 每次 refresh 都會作廢舊 Token、簽發新 Token，同屬一個 `family_id`。
- **兩個期限，先到者為準。** 每個新 Token 從簽發起 7 天到期（`auth.refreshTTL`），所以閒置 7 天的玩家要重新登入；但一直在換發的玩家，原本可以永遠不用重新登入。因此登入也會在開始後 30 天結束（`auth.sessionMaxAge`、`AUTH_SESSION_MAX_AGE`；設為 `0` 則不限制），不論換發多少次：第一個 Token 決定 family 的 `session_expires_at`，每次輪替都沿用，任何 Token 的到期時間都不會超過它。之後 refresh 回 `401 InvalidToken`，玩家要以密碼（與 TOTP）重新登入。這限制了被偷的 Refresh Token，或忘在別台電腦上的登入，最多能用多久。
- 若收到**已作廢**的 Refresh Token（代表可能被竊），立即撤銷整個 family，強制重新登入。
- 資料庫只儲存 Refresh Token 的 SHA-256 雜湊。

平台網站與 auth 如何換發，從 Access Token 過期到重送請求：

```mermaid
sequenceDiagram
    participant W as platform-web（一個分頁）
    participant L as localStorage 與 Web Lock
    participant S as 某個服務
    participant A as auth
    participant D as MySQL
    participant R as Redis
    W->>S: 帶 Access Token 的請求
    S-->>W: 401 TokenExpired（15 分鐘後）
    W->>L: 取得 lock slotdemo.platform.refresh（分頁輪流換發）<br/>讀取 Refresh Token（其他分頁可能已經換過）
    W->>A: POST /token/refresh {refresh_token}
    A->>D: 同一個 transaction：以 SHA-256 查出該列，FOR UPDATE
    alt 沒有這個 Token
        A-->>W: 401 InvalidToken
    else 已經作廢（被重複使用：可能遭竊）
        A->>D: 撤銷整個 family（日誌：reuse detected）
        A-->>W: 401 InvalidToken
    else 已過期（閒置 7 天）或超過 session 結束時間（30 天）
        A-->>W: 401 InvalidToken
    else 玩家不是 active（已封鎖）
        A-->>W: 401 InvalidToken
    else 有效
        A->>D: 同一個 family 的新 Token：<br/>expires_at = 現在 + 7 天與 session_expires_at（沿用）較早者<br/>舊 Token：revoked_at、replaced_by
        A->>R: SET auth:tv:{uid}（token version）
        A-->>W: 200 {access_token, refresh_token, expires_in}
        W->>L: 存入新的 Refresh Token，釋放 lock
        W->>S: 以新的 Access Token 重送同一個請求
    end
    Note over W,L: 收到 429 以外的 4xx 時，分頁清除 session，回到登入頁
```

## Token 設計

Access Token 為 JWT，使用 **Ed25519（EdDSA）** 簽章：

```json
{
  "iss": "slotdemo-auth",
  "aud": "player",
  "sub": "1234567890",
  "tv": 3,
  "jti": "01J…",
  "iat": 1765180800,
  "exp": 1765181700
}
```

- auth 持有私鑰；game 只持有公鑰，可獨立驗證，不需每次呼叫 auth。
- `tv`（token version）：封鎖帳號、重設密碼時遞增，並寫入 Redis `auth:tv:{uid}`。驗證端比對 claim 與 Redis 值，不一致即拒絕，讓 Access Token 也能立即失效。
- 管理員 Token 由 admin 服務以**另一把金鑰**簽發，`aud` 為 `admin`，與玩家完全隔離。

## 資料表（auth_db）

| 資料表 | 主要欄位 |
|---|---|
| `users` | id、email（unique）、password_hash、nickname、lang、status、totp_secret_enc、totp_enabled、token_version、failed_login_count、locked_until、last_login_at、last_login_ip、created_at |
| `refresh_tokens` | id、user_id、family_id、token_hash（unique）、expires_at、session_expires_at、revoked_at、replaced_by、user_agent、ip、created_at |
| `totp_recovery_codes` | id、user_id、code_hash（SHA-256；與 user_id 組成 unique）、used_at、created_at |
| `totp_resets` | idempotency_key（主鍵）、user_id、created_at：客服重設 TOTP 的紀錄，供重試使用 |
| `totp_reset_requests` | id、user_id、status（pending/cancelled/done）、due_at、ip、created_at、updated_at：玩家自己申請關閉 TOTP 的紀錄 |
| `login_logs` | id、user_id、ip、user_agent、result（success/bad_password/locked/mfa_failed/recovery_code/totp_reset）、created_at |

- `totp_secret_enc`：以 AES-256-GCM 加密後儲存，金鑰來自環境變數。

## Redis Key

| Key | 用途 | TTL |
|---|---|---|
| `auth:verify:{purpose}:{email}` | 驗證碼雜湊與嘗試次數（purpose：register / reset） | 10 分鐘 |
| `auth:verify_cd:{purpose}:{email}` | 重寄冷卻 | 60 秒 |
| `auth:mfa:{mfa_token}` | 第二步驟暫存 | 5 分鐘 |
| `auth:totp_setup:{uid}` | `/me/totp/setup` 到 `/me/totp/enable` 之間的新 TOTP secret（加密） | 10 分鐘 |
| `auth:totp_used:{uid}:{step}` | TOTP 防重放 | 90 秒 |
| `auth:totp_reenroll:{uid}` | 以救援碼登入後的更換驗證器時間窗口：token 的 SHA-256 | 30 分鐘（`auth.totpReenrollWindow`） |
| `auth:totp_fail:{uid}` | 上次成功以來的 TOTP 嘗試次數（比對前先計數，並發請求也無法繞過上限） | 從第一次嘗試起 15 分鐘 |
| `auth:tv:{uid}` | token version | 不過期 |
| `auth:rl:{scope}:{key}` | 速率限制（每 IP 或每位玩家） | 依規則 |

## 速率限制

| 端點 | 限制 |
|---|---|
| `/register`、`/password/forgot` | 每 IP 每小時 10 次 |
| `/login` | 每 IP 每分鐘 20 次；每帳號連續失敗 5 次鎖 15 分鐘 |
| `/register/verify`、`/login/mfa`、`/login/totp-reset`、`/password/reset` | 每 IP 每分鐘 30 次；每個驗證碼/mfa_token 最多 5 次 |
| `/token/refresh`、`/logout` | 每 IP 每分鐘 60 次 |
| `/me/password`、`/me/totp/*` | 每位玩家每分鐘 10 次 |
| 所有 TOTP 與救援碼驗證（`/login/mfa`、`/me/totp/enable`、`/me/totp/disable`、`/me/totp/recovery-codes`） | 每位玩家連續錯 5 次，15 分鐘內拒絕所有 TOTP 驗證（`429`） |

`auth.rateLimitMultiplier` 會把上表所有速率限制乘上倍數，包含每 IP 與每位玩家的限制（不影響帳號鎖定與 TOTP 錯誤次數上限）。預設為 1（即上表數值）；開發環境（docker-compose、`go run`）設為 20，避免重複跑測試時被擋。

`/register`、`/register/resend`、`/password/forgot` 不論 Email 是否存在，都回傳 `202 {"status":"accepted"}`。

## 金鑰與機密

都從檔案讀取：`jwtPrivateKeyFile` / `jwtPublicKeyFile`（Ed25519 PEM）、`totpKeyFile`（base64 的 AES-256 金鑰）、`internalTokenFile`。開發環境由 `task keys:generate` 產生在 `<repo>/.secrets/`（不進版控），容器內掛載在 `/secrets`；Kubernetes 則來自 Secret。

## 測試

- go-framework 的單元測試：`security`（Argon2id、TOTP 含 RFC 6238 測試向量、AES-GCM）、`authx`（過期、token version、audience、外部金鑰、`alg=none`）、`httpx`。
- 端對端：`task auth:e2e`，對執行中的 stack 測試，透過 Mailpit API 讀取驗證信。涵蓋註冊（已有帳號的 Email 被拒，原密碼不變）、防帳號列舉、登入鎖定、Refresh Token 輪替與重用偵測、驗證時須比對目前密碼、TOTP（含重放與錯誤次數上限）、救援碼（登入、只能用一次、重新產生、停用 TOTP、共用錯誤次數上限、在時間窗口內更換驗證器、其他 session 無法使用）、以 Email 申請關閉 TOTP（申請中、由 session 或變更密碼取消）、修改/重設密碼、依帳號語言寄信（註冊時的語言，以及登入後切換的語言），以及透過 gRPC 的內部封鎖流程（`AUTH_GRPC_ADDR`，127.0.0.1:9081）。gRPC server 的單元測試（`internal/handler`，使用 MySQL 容器）涵蓋訊息轉換、欄位規則、錯誤碼與內部 token；`internal/service/totpreset`（使用 MySQL 容器與可調整的時鐘）涵蓋等待、生效、取消，以及到期那一刻同時兩次登入；`internal/service/sessions`（使用 MySQL 與 Redis 容器）涵蓋讓申請生效的那次登入：Token 能通過驗證、登入紀錄為 `totp_reset`，以及密碼錯誤或帳號被封鎖時不會生效。

## Email

- 開發環境以 **Mailpit** 收信（`http://127.0.0.1:8025` 檢視）。
- 透過 SMTP 設定（`SMTP_HOST`、`SMTP_PORT`、`SMTP_USERNAME`、`SMTP_PASSWORD`、`SMTP_FROM`）切換至真實寄信服務，程式碼不需修改。
- **寄送**由 [go-mail](https://github.com/wneessen/go-mail) 負責：以 server 提供的最強機制登入、加上 `Date` 與 `Message-ID` 標頭。請求的 context 限制的是連上 server 的過程；連上之後，每個步驟受 `SMTP_TIMEOUT`（10 秒）限制，所以請求在寄送途中被取消，信件仍可能寄出。`SMTP_TLS` 決定連線如何加密：`mandatory`（STARTTLS，server 不支援就不寄：這是預設值，所以漏了設定也不會以明文寄出驗證碼或密碼）、`implicit`（一開始就用 TLS，通常是 465 埠）、`opportunistic`（server 支援才用 STARTTLS，中間人可以把它拿掉）或 `none`。Mailpit 不支援 TLS，所以 docker compose、本機的 Kubernetes overlay（`deploy/apps/overlays/local/kustomization.yaml` 的 `backend-env`；base 維持 `mandatory`）與 `go run`（`server.local.yaml`）都設為 `none`；真實寄信服務要用 `mandatory` 或 `implicit`。設定值不認得時，auth 啟動就會失敗。
- 信件使用玩家帳號的語言 `users.lang`（`en` 或 `zh-TW`）：一開始是註冊時的語言（請求中的 `lang`，沒有時依 `Accept-Language`；任何 `zh*` 都視為繁體中文，其他為英文），之後是玩家登入時選擇的語言（platform-web 的語言切換會送出 `PATCH /me`）。寄給帳號的信不會依觸發它的請求語言：寄給已存在帳號的通知，或任何人申請的重設密碼驗證碼，都使用該帳號自己的語言。
- 文字放在 `internal/service/mails/locales/en.json` 與 `zh-TW.json`，由 go-i18n 讀取：數值使用 Go template（`{{.Code}}`），需要計數的文字使用 CLDR 複數形式（`{"one": …, "other": …}`）。單元測試會檢查兩個檔案的訊息與佔位符相同。
