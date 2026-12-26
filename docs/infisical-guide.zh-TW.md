# Infisical 使用說明：叢集的機密從哪裡來

[English](infisical-guide.md) | 繁體中文

這份文件說明 Infisical 與 External Secrets Operator（ESO）是什麼、slot-demo 怎麼用它們把機密放進 Kubernetes 叢集，以及每個 task 背後的流程。設計的摘要在 [08 的機密](08-infrastructure.zh-TW.md#機密)；這裡講的是概念、流程與操作步驟。

只有 **Kubernetes 叢集**的機密來自 Infisical。docker compose 與 `go run` 不變，仍用開發者電腦上的 `.secrets/` 與 `.env`。

## 目錄

- [Infisical 是什麼](#infisical-是什麼)
- [External Secrets Operator 是什麼](#external-secrets-operator-是什麼)
- [為什麼選這個組合](#為什麼選這個組合)
- [本專案的設計](#本專案的設計)
- [流程：第一次設定](#流程第一次設定)
- [流程：k8s:apply](#流程k8sapply)
- [流程：放入值（secrets:upload）](#流程放入值secretsupload)
- [流程：換密碼（secrets:renew）](#流程換密碼secretsrenew)
- [流程：在 Infisical 手動改值](#流程在-infisical-手動改值)
- [日常操作](#日常操作)
- [疑難排解](#疑難排解)

## Infisical 是什麼

[Infisical](https://infisical.com) 是開源的機密管理服務：把密碼、金鑰、token 集中存放，加密保存，並記錄每個值的版本與誰改過。核心程式碼是 MIT 授權，可以自己架設；也有官方代管的 **Infisical Cloud**（美國 `app.infisical.com`、歐洲 `eu.infisical.com`），免費方案就夠這個專案使用。本專案用的是 Infisical Cloud，所以不用自己架設與維護一套機密服務。

用到的概念：

| 概念 | 說明 | 本專案 |
|---|---|---|
| Organization | 帳號底下的組織，成員與 machine identity 屬於它 | 你的組織 |
| Project | 一組機密。建立時要選類型：**Secret Management**（存機密）或 KMS（管加密金鑰） | 一個 Secret Management 專案；`.env` 的 `INFISICAL_PROJECT_SLUG`（給 ESO）與 `INFISICAL_PROJECT_ID`（給 Go SDK） |
| Environment | 專案裡的環境，預設有 `dev`、`staging`、`prod`，同名的 secret 在各環境有各自的值 | `INFISICAL_ENVIRONMENT`，預設 `dev` |
| Path（資料夾） | 環境裡的資料夾 | 全部放在根目錄 `/` |
| Secret | 一個名稱對一個值，每次修改都留下版本 | 30 個，名稱如 `AUTH_JWT_KEY`、`MYSQL_ROOT_PASSWORD` |
| Machine identity | 給程式（而不是人）用的身分 | 兩個，見下方 |
| Universal Auth | machine identity 的登入方式：用 client ID 與 client secret 換一個短效的 access token | 兩個 identity 都用它 |
| 角色 | 分兩層：組織角色與專案角色。machine identity 的組織角色設 **No Access** 即可，權限由專案角色決定：**Viewer** 只能讀，**Member** 可以讀寫 | ESO 用 Viewer，task 用 Member |

## External Secrets Operator 是什麼

[External Secrets Operator](https://external-secrets.io)（ESO，「外部機密操作器」）是 Kubernetes 的 operator：它讀取外部的機密服務（Infisical、Vault、AWS Secrets Manager 等），產生一般的 Kubernetes Secret。pod 照常掛載或用 `secretKeyRef` 讀 Secret，不需要知道 Infisical 的存在。

ESO 加了兩種資源（CRD）：

- **SecretStore**：去哪裡讀、怎麼登入。本專案的 `infisical` 寫明 Infisical 的網址、專案 slug、環境與路徑，以及登入用的 client ID 與 secret 放在哪個 Secret（`infisical-auth`）。
- **ExternalSecret**：要產生哪個 Secret，以及 Secret 的每個 key 對應外部的哪個值。例如 `mysql-secret` 的 key `MYSQL_ROOT_PASSWORD` 對應 Infisical 的 `MYSQL_ROOT_PASSWORD`。

ESO 以 Helm chart `external-secrets` 3.0.0 安裝在 namespace `external-secrets`，API 版本 `external-secrets.io/v1`。

## 為什麼選這個組合

| 做法 | 機密放哪 | 為什麼沒選或選了 |
|---|---|---|
| kustomize `secretGenerator`（之前的做法） | 開發者電腦的 `.secrets/` | 叢集的機密只存在一台電腦上，換電腦或多人就得手動搬檔案；`kubectl apply` 還會把明文留在 annotation |
| Sealed Secrets | 加密後放進 git | 機密仍由自己保管與輪替，也沒有網頁介面與版本紀錄 |
| HashiCorp Vault | 自己架的 Vault | 功能最完整，但要自己架設、解封（unseal）與維護；Vault 的授權也已不是開源授權 |
| **Infisical Cloud + ESO** | Infisical 代管 | 開源、免費方案夠用、不用自己維護；有網頁介面、版本紀錄與權限控管；ESO 是 Kubernetes 讀外部機密的標準做法，日後換成別的機密服務只要改 SecretStore |

## 本專案的設計

```mermaid
flowchart LR
    subgraph dev["你的電腦"]
        ENV[".env<br/>專案、環境、<br/>兩組 client ID 與 secret"]
        TASK["task k8s:secrets:upload<br/>task k8s:secrets:renew<br/>（cmd/k8ssecrets）"]
    end
    subgraph cloud["Infisical Cloud"]
        PRJ["專案 · 環境 dev · 路徑 /<br/>30 個 secret"]
    end
    subgraph k8s["Kubernetes 叢集"]
        subgraph eso["namespace external-secrets"]
            CTRL["External Secrets Operator"]
        end
        subgraph ns["namespace slot-demo"]
            AUTH["Secret infisical-auth<br/>（Viewer 的憑證）"]
            SS["SecretStore infisical"]
            ES["6 個 ExternalSecret"]
            SEC["Secret<br/>app-secrets、nats-auth、nack-nkey、<br/>mysql-secret、redis-secret、admin-bootstrap"]
            POD["MySQL、Redis、NATS、<br/>各服務、migration"]
        end
    end
    ENV --> TASK
    TASK -- "Member：讀寫" --> PRJ
    ENV -- "k8s:infisical:auth" --> AUTH
    SS -. "登入用" .-> AUTH
    CTRL -- "Viewer：只讀" --> PRJ
    CTRL -- "依 SecretStore 與 ExternalSecret" --> SEC
    SS --- CTRL
    ES --- CTRL
    SEC --> POD
```

### 兩個 machine identity

| identity | 專案角色 | 誰用 | 憑證放哪 |
|---|---|---|---|
| ESO 的 | Viewer（只讀，寫入會被拒絕 403） | 叢集裡的 ESO | `.env` 的 `INFISICAL_CLIENT_ID`、`INFISICAL_CLIENT_SECRET`；`k8s:apply` 存進叢集成為 Secret `infisical-auth` |
| task 的 | Member（可寫） | `k8s:secrets:upload`、`k8s:secrets:renew`，只在你的電腦上 | `.env` 的 `INFISICAL_ADMIN_CLIENT_ID`、`INFISICAL_ADMIN_CLIENT_SECRET`，不進叢集 |

分成兩個，是因為叢集只需要讀：就算叢集裡的 `infisical-auth` 外洩，也改不了 Infisical 裡的值。`infisical-auth` 是唯一不在 Infisical 裡的機密，因為它就是用來讀 Infisical 的。

### 哪些 Secret 來自 Infisical

ExternalSecret 定義在 `deploy/bootstrap/overlays/local/secrets/external-secrets.yaml`，也是 `cmd/k8ssecrets` 判斷什麼值放哪裡的依據。Infisical 裡的名稱全部在根目錄、全大寫：

| Secret | 內容 | Infisical 的名稱（例） | 能否在叢集運作中更換 |
|---|---|---|---|
| `app-secrets` | JWT 金鑰對、TOTP 金鑰、內部 token 等 13 個檔案，掛載於 `/secrets` | `AUTH_JWT_KEY`、`TOTP_KEY` | 不能：部分金鑰加密了 MySQL 裡的資料 |
| `nats-auth` | NATS 各使用者的密碼與 NACK 的公鑰 | `NATS_GAME_PASSWORD`、`NATS_NACK_PUBLIC_KEY` | 不能：NATS 只在安裝時讀取 |
| `nack-nkey` | NACK 的 NKEY 種子 | `NATS_NACK_NKEY` | 不能 |
| `mysql-secret` | root 密碼與每個服務的密碼 | `MYSQL_ROOT_PASSWORD`、`AUTH_DB_PASSWORD` | 可以（`secrets:renew`） |
| `redis-secret` | 每個服務的 Redis 密碼 | `AUTH_REDIS_PASSWORD` | 可以 |
| `admin-bootstrap` | 首位超級管理員的密碼 | `ADMIN_BOOTSTRAP_PASSWORD` | 可以 |

每個 ExternalSecret 都設定：

- `refreshPolicy: OnChange`：只在 ExternalSecret 改變時同步，不定時輪詢。在 Infisical 改的值，要等下一次 `k8s:apply`（或 `secrets:renew`）才進叢集，所以何時生效、pod 依什麼順序重啟，都由 task 控制。
- `creationPolicy: Owner`：Secret 歸 ExternalSecret 所有；ESO 也會接管沒有擁有者的同名 Secret（Infisical 之前的版本建立的）。
- `deletionPolicy: Retain`：Infisical 裡的值不見了，叢集的 Secret 也保留，不會讓服務突然讀不到密碼。

### 讓 pod 跟著新值重啟

Kubernetes 不會因為 Secret 改了就重啟 pod。每個 workload 都標上 annotation `slot-demo/secrets`，值是它所讀 Secret 內容的 checksum（`resources/scripts/k8s-secrets.sh stamp`）；Secret 一變，checksum 就變，pod template 改變，Kubernetes 就滾動重啟。值沒變時 checksum 也不變，重複 `k8s:apply` 不會重啟任何 pod。

## 流程：第一次設定

```mermaid
flowchart TD
    A["Infisical Cloud 註冊、建立組織"] --> B["建立專案<br/>類型選 Secret Management"]
    B --> C["Project Settings 取得<br/>專案 slug 與 project ID"]
    C --> D["Organization → Access Control → Identities<br/>建立兩個 machine identity<br/>組織角色：No Access"]
    D --> E["兩個都在 Universal Auth 底下<br/>建立 client secret"]
    E --> F["加入專案（Access Control → Machine Identities）<br/>ESO 的：Viewer<br/>task 的：Member"]
    F --> G["填 .env：INFISICAL_* 共 8 個值<br/>（見 .env.example）"]
    G --> H{"叢集已經有 Secret？<br/>（Infisical 之前的版本）"}
    H -- "有" --> I["task k8s:secrets:upload<br/>把叢集現有的值放進 Infisical"]
    H -- "沒有，新叢集" --> J["task k8s:secrets:upload FRESH=true<br/>全部產生新值"]
    I --> K["task k8s:apply"]
    J --> K
```

`INFISICAL_API_URL` 預設 `https://app.infisical.com`，`INFISICAL_ENVIRONMENT` 預設 `dev`；用歐洲區或別的環境才需要填。

## 流程：k8s:apply

`k8s:apply` 的 bootstrap 階段負責機密，之後的 data 與 apps 階段讓 MySQL、Redis 與各服務用上它們：

```mermaid
sequenceDiagram
    autonumber
    participant T as task k8s:apply
    participant H as Helm
    participant K as Kubernetes API
    participant E as ESO
    participant I as Infisical Cloud
    T->>T: 檢查 .env：INFISICAL_PROJECT_SLUG、ESO 的 client ID 與 secret
    T->>H: 安裝或更新 external-secrets chart
    T->>K: k8s-secrets.sh auth：Secret infisical-auth（從 stdin，不經命令列）
    T->>K: k8s-secrets.sh tidy：移除舊 Secret annotation 裡的明文
    T->>K: 套用 bootstrap overlay（SecretStore、6 個 ExternalSecret）
    T->>K: k8s-secrets.sh sync：annotation force-sync
    E->>I: Universal Auth 登入（Viewer）
    E->>I: 讀取 30 個 secret
    E->>K: 建立或更新 6 個 Secret
    T->>K: 等每個 ExternalSecret Ready=True 且 refreshTime 改變（最多 60 秒）
    Note over T,K: data 階段
    T->>K: k8s-secrets.sh mysql：MySQL 運作中就 ALTER USER 成 Secret 的密碼
    T->>K: 標上 checksum，MySQL、Redis 有變就重啟
    T->>K: k8s-secrets.sh mysql-check：以每個使用者登入一次
    Note over T,K: apps 階段
    T->>K: 各服務標上 checksum，有變就重啟
```

`sync` 先讀所有 ExternalSecret 的 `refreshTime`、等一秒才觸發：`refreshTime` 只精確到秒，這樣新的同步一定落在較晚的一秒，才分得出「已經同步」與「還沒同步」。

`mysql-check` 存在的原因：MySQL 的 probe 在密碼錯誤時仍會通過（`mysqladmin ping` 被拒也回傳 0），所以用每個使用者實際登入，確認 Secret 的密碼真的能用。

## 流程：放入值（secrets:upload）

`cmd/k8ssecrets upload` 以 task 的 identity（Member）登入，從 `external-secrets.yaml` 讀出每個 Secret key 對應的 Infisical 名稱：

```mermaid
flowchart TD
    S["task k8s:secrets:upload"] --> M["讀 external-secrets.yaml：<br/>Secret 的 key ↔ Infisical 的名稱"]
    M --> L["以 Member 登入 Infisical，<br/>列出已有的 secret"]
    L --> F{"FRESH=true？"}
    F -- "否" --> C["kubectl 讀叢集現有的 Secret"]
    C --> D{"Infisical 已有同名<br/>但值不同？"}
    D -- "是" --> X["停下，什麼都不改"]
    D -- "否" --> U["建立 Infisical 還沒有的；<br/>admin-bootstrap 叢集沒有就產生新的"]
    F -- "是" --> G{"Infisical 已有值、<br/>叢集已有 app-secrets，<br/>或 PVC data-mysql-0 存在？"}
    G -- "是" --> X
    G -- "否" --> N["全部產生新值<br/>（pkg/keygen 與隨機密碼）"]
    N --> U
    U --> P["只印出名稱與數量，從不印值"]
```

重複執行是安全的：已經在 Infisical 的值不動，第二次會顯示「0 new」。

## 流程：換密碼（secrets:renew）

`task k8s:secrets:renew NAMES="mysql-secret redis-secret admin-bootstrap"`（任選其中幾個）：

```mermaid
flowchart TD
    R["task k8s:secrets:renew NAMES=..."] --> C1["renew-check：ExternalSecret 都存在；<br/>有 mysql-secret 時 mysql-0 必須在運作"]
    C1 --> G["k8ssecrets renew：<br/>在 Infisical 寫入新的隨機密碼"]
    G --> S["sync NAMES：ESO 同步，Secret 換成新值"]
    S --> M["mysql：用 MySQL pod 啟動時的 root 密碼登入，<br/>ALTER USER 每個使用者（含 root）"]
    M --> T1["MySQL、Redis 標上新 checksum → 重啟"]
    T1 --> MC["mysql-check：每個使用者用新密碼登入"]
    MC --> T2["各服務標上新 checksum → 重啟"]
```

先確認 MySQL 在運作，是因為 MySQL 只在資料目錄是空的時候建立使用者：之後換密碼只能 `ALTER USER`，而這需要能登入的 root。若 MySQL 帶著它沒有的 root 密碼重啟，就再也不知道舊密碼了。

新的 `redis-secret` 會讓所有人登出，因為 session 存在 Redis。新的 `admin-bootstrap` 只在還沒有任何管理員時有作用。

## 流程：在 Infisical 手動改值

也可以直接在 Infisical 的網頁上改 `mysql-secret`、`redis-secret`、`admin-bootstrap` 的值，然後 `task k8s:apply`：它走的步驟和 `secrets:renew` 一樣（同步、ALTER USER、依序重啟）。

- **請在 MySQL 運作中套用。** 若在 `k8s:delete` 之後（MySQL 的資料保留）改了 `mysql-secret`，新密碼從未套到使用者上，`mysql-check` 會停下並說明；舊值在 Infisical 的版本紀錄（secret 的 Version History）裡，改回去即可。
- **不要改 `app-secrets`、`nats-auth`、`nack-nkey`。** 這些值加密了資料或只在安裝時讀取，改了會讓既有資料無法解密。
- **另一個叢集**若有自己的資料，請用另一個環境（`INFISICAL_ENVIRONMENT=staging` 等），不要共用 `app-secrets`。

## 日常操作

| 要做的事 | 指令 |
|---|---|
| 部署（含同步機密） | `task k8s:apply` |
| 只更新叢集裡 ESO 的憑證（換了 client secret 後） | `task k8s:infisical:auth` |
| 把值放進 Infisical | `task k8s:secrets:upload`（新叢集加 `FRESH=true`） |
| 換密碼 | `task k8s:secrets:renew NAMES="mysql-secret redis-secret admin-bootstrap"` |
| 看首位超級管理員的登入資料 | `task k8s:admin` |
| 對叢集跑 end-to-end 測試 | `task k8s:secrets:export`，然後 `SECRETS_DIR=$PWD/.task/k8s-secrets task game:e2e`（要用絕對路徑：測試在自己的目錄執行）；用完刪除 `.task/k8s-secrets` |
| 查看同步狀態 | `kubectl get externalsecret -n slot-demo`（STATUS 應為 `SecretSynced`） |
| 移除整個叢集的安裝 | `task k8s:delete:all`（也會移除 ESO 與它的 CRD）。Infisical 裡的值保留，下次 `k8s:apply` 建立的新叢集直接沿用它們；要全部換成新值，先清空該環境（或換一個環境），再 `task k8s:secrets:upload FRESH=true` |

## 疑難排解

| 症狀 | 原因與處理 |
|---|---|
| `k8s:apply` 在 bootstrap 說 `INFISICAL_PROJECT_SLUG is not set` 或缺 client ID | `.env` 沒填，見 `.env.example` |
| `sync` 等了一分鐘後停下：`External Secrets Operator has not made <名稱> from Infisical in a minute`，前一行是 ESO 的訊息 | Infisical 還沒有這些值：先 `task k8s:secrets:upload`；或 SecretStore 沒有就緒（`kubectl get secretstore -n slot-demo infisical`）：檢查 `.env` 的 `INFISICAL_*`，ESO 的 client secret 錯誤或過期就在 Infisical 建立新的、更新 `.env`，再 `task k8s:infisical:auth` |
| `secrets:upload` 回應 403 | `.env` 的 `INFISICAL_ADMIN_*` 填成了 Viewer 的 identity，或它的專案角色不是 Member |
| `secrets:upload` 說某個值和叢集不同 | Infisical 已有同名但不同的值；確認哪一個才對，在 Infisical 改好或刪掉後再執行 |
| `mysql-check` 說某個使用者被拒 | `mysql-secret` 在 MySQL 沒運作時改過；依它印出的步驟，從 Infisical 的版本紀錄改回舊值 |
| ExternalSecret 顯示 `SecretSyncedError` | `kubectl describe externalsecret -n slot-demo <名稱>` 看 ESO 的訊息，通常是名稱在 Infisical 不存在或憑證有誤 |
