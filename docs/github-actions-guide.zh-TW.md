# GitHub Actions 入門與語法說明

[English](github-actions-guide.md) | 繁體中文

這份文件說明 GitHub Actions 是什麼、workflow 檔案怎麼寫，並逐行解說本專案的 workflow：

- [`.github/workflows/claude-code-review.yml`](../.github/workflows/claude-code-review.yml)：PR 開啟或更新時自動做 code review。
- [`.github/workflows/claude.yml`](../.github/workflows/claude.yml)：在 issue 或 PR 留言 `@claude` 時，讓 Claude 回應或修改程式。
- [`.github/workflows/ci.yml`](../.github/workflows/ci.yml)：檢查修改到應用程式的 PR 與推送到 main：lint、弱點、單元測試、前端與端對端測試。
- [`.github/workflows/release.yml`](../.github/workflows/release.yml)：推送 `v*` tag 時執行 `ci.yml`，並把測試過的映像推送到 Docker Hub。

---

## 1. GitHub Actions 是什麼

GitHub Actions 是 GitHub 內建的自動化平台。你在 repo 裡放 YAML 檔，描述「**發生什麼事時**，在**什麼機器**上，**依序做哪些事**」，GitHub 就會在事件發生時自動執行。

常見用途：

- CI：push 或 PR 時自動 build、測試、lint。
- CD：合併到 main 後自動建 image、部署。
- 自動化：自動加 label、回覆 issue、AI code review（本專案的用途）。

## 2. 核心概念

```
Workflow（一個 .yml 檔）
 ├─ on：觸發事件（event）
 └─ jobs
     ├─ job A ── 跑在一台 runner 上
     │   ├─ step 1：uses（使用別人寫好的 action）
     │   ├─ step 2：run（執行 shell 指令）
     │   └─ step 3 ...
     └─ job B ── 另一台 runner（預設和 job A 平行執行）
```

| 名詞 | 說明 | 本專案對應 |
|---|---|---|
| **Workflow** | 一個自動化流程，就是 `.github/workflows/` 下的一個 `.yml` 檔 | `claude.yml`、`claude-code-review.yml` |
| **Event** | 觸發 workflow 的事件，例如 push、開 PR、留言 | `pull_request`、`issue_comment` |
| **Job** | 一組 step，跑在同一台 runner 上；不同 job 預設平行執行 | `review`、`claude` |
| **Step** | job 裡的單一步驟，依序執行；可以是 `uses` 或 `run` | checkout、載入 guidelines、執行 Claude |
| **Runner** | 執行 job 的機器。GitHub 提供的是用完即丟的虛擬機 | `ubuntu-latest` |
| **Action** | 可重複使用的步驟套件，用 `uses:` 引用 | `actions/checkout@v7`、`anthropics/claude-code-action@v1` |

**重要特性**
- 每個 job 都是全新的乾淨機器，job 結束後機器就銷毀。repo 的程式碼不會自動出現，要先用 `actions/checkout` 拉下來。
- 同一個 job 裡的 step 共用檔案系統，所以 step 1 checkout 的檔案 step 2 可以直接用。
- 不同 job 之間不共用檔案，要傳資料得用 `outputs` 或 artifact。

## 3. 檔案放哪裡

```
repo 根目錄/
└─ .github/
   └─ workflows/
      ├─ claude.yml
      └─ claude-code-review.yml
```

- 必須放在 `.github/workflows/`，副檔名 `.yml` 或 `.yaml`。檔名可以隨便取。
- 推到 GitHub 後就生效，不需要另外啟用。
- 執行結果在 repo 頁面的 **Actions** 分頁。

## 4. YAML 基本規則

workflow 是 YAML 格式，最常出錯的就是 YAML 本身：

| 規則 | 範例 |
|---|---|
| 用**空白**縮排，不能用 Tab；同一層縮排要對齊 | `  runs-on: ubuntu-latest` |
| `key: value`，冒號後面要有空白 | `name: Claude Code` |
| 清單用 `- ` 開頭 | `- name: Checkout repository` |
| 行內清單用中括號 | `types: [opened, synchronize]` |
| `#` 之後是註解 | `actions: read # 讓 Claude 讀 CI 結果` |
| `\|` 表示多行字串，保留換行 | `run: \|` 下面接多行指令 |
| 含特殊字元（`*`、`:`、`{`）的字串要加引號 | `- "**/*.png"` |

## 5. Workflow 語法逐項說明

### 5.1 `name`

```yaml
name: Claude Code Review
```

workflow 的顯示名稱，會出現在 Actions 分頁和 PR 的 checks 清單。省略時會顯示檔案路徑。

### 5.2 `on`：觸發條件

最簡單的寫法：

```yaml
on: push                    # 單一事件
on: [push, pull_request]    # 多個事件
```

加上過濾條件：

```yaml
on:
  pull_request:
    types: [opened, synchronize]   # 只有這些「動作」才觸發
    branches: [main]               # 只有目標分支是 main 的 PR
    paths: ["app/backend/**"]      # 只有改到這些路徑才觸發
    paths-ignore: ["**/*.md"]      # 只改到這些路徑時不觸發（不能和 paths 同時用）
```

**本專案用到的事件**

| 事件 | 何時觸發 | `types` 說明 |
|---|---|---|
| `pull_request` | PR 相關動作 | `opened` 開啟、`synchronize` 推了新 commit、`reopened` 重新開啟、`ready_for_review` 從 draft 轉正式 |
| `issue_comment` | issue **或 PR** 底下的一般留言（GitHub 內部把 PR 也當成 issue） | `created` 新增留言 |
| `pull_request_review_comment` | PR 程式碼某一行上的留言（inline comment） | `created` |
| `pull_request_review` | 送出整個 review（Approve / Comment / Request changes） | `submitted` |
| `issues` | issue 本身的動作 | `opened` 開啟、`assigned` 被指派 |

**其他常用事件**

| 事件 | 用途 |
|---|---|
| `push` | 推 commit 時，CI 最常用 |
| `workflow_dispatch` | 在 Actions 頁面手動按按鈕執行，測試時很方便 |
| `schedule` | 定時執行，用 cron 語法，例如 `- cron: "0 2 * * *"`（UTC 時間） |
| `release` | 發布 release 時 |

> **注意**：`issue_comment`、`issues` 這類事件只會執行**預設分支（main）上**的 workflow 檔。所以修改 `claude.yml` 後，要合併到 main 才會生效；在 PR 分支上改它不會有效果。

### 5.3 `concurrency`：避免重複執行

```yaml
concurrency:
  group: claude-review-${{ github.event.pull_request.number }}
  cancel-in-progress: true
```

- `group` 相同的執行同一時間只會有一個。
- `cancel-in-progress: true`：有新的執行進來時，取消還在跑的舊執行。
- 這裡用 PR 編號當 group，效果是「同一個 PR 連續推了 3 次 commit，只 review 最後一次」，不會浪費額度去 review 已經過時的版本。不同 PR 互不影響。

### 5.4 `jobs`

```yaml
jobs:
  review:            # job ID，自己取名，只能用英數、-、_
    runs-on: ubuntu-latest
    steps: [...]
```

多個 job 預設平行執行。要指定順序用 `needs`：

```yaml
jobs:
  test:
    runs-on: ubuntu-latest
    steps: [...]
  deploy:
    needs: test      # test 成功後才執行
    runs-on: ubuntu-latest
    steps: [...]
```

### 5.5 Job 層級常用設定

| 設定 | 說明 | 本專案的值 |
|---|---|---|
| `runs-on` | 用哪種 runner | `ubuntu-latest`（另有 `windows-latest`、`macos-latest`） |
| `if` | 條件成立才執行，否則顯示為 skipped | 見下方 |
| `timeout-minutes` | 超過時間強制停止，預設 360 分鐘 | review `20`、claude `30` |
| `permissions` | 這個 job 的 `GITHUB_TOKEN` 有哪些權限 | 見 5.7 |
| `env` | 整個 job 共用的環境變數 | 未使用 |
| `needs` | 依賴其他 job | 未使用 |

### 5.6 `if`：條件判斷

```yaml
if: github.event.pull_request.draft == false
```

- job 和 step 都可以加 `if`。
- `if` 裡面可以省略 `${{ }}`，GitHub 會自動當成表達式。
- 條件不成立時 job 會顯示 **skipped**（灰色），不算失敗。

常用運算子與函式：

| 寫法 | 意思 |
|---|---|
| `==`、`!=`、`&&`、`\|\|`、`!` | 比較與邏輯運算 |
| `contains(字串, '子字串')` | 是否包含，不分大小寫 |
| `startsWith(...)`、`endsWith(...)` | 開頭、結尾判斷 |
| `success()` | 前面的 step 都成功（預設行為） |
| `failure()` | 前面有 step 失敗，常用來發失敗通知 |
| `always()` | 不管成功失敗都執行，常用來清理 |

### 5.7 `permissions`：權限控制

每次執行 GitHub 都會自動產生一個臨時的 `GITHUB_TOKEN`，job 用它呼叫 GitHub API（留言、推 commit 等），執行結束就失效。`permissions` 決定這個 token 能做什麼。

```yaml
permissions:
  contents: read        # 讀 repo 程式碼
  pull-requests: write  # 在 PR 留言
  issues: read
  id-token: write       # 讓 action 取得 OIDC token（Claude GitHub App 驗證用）
```

| 權限 | `read` 可以 | `write` 可以 |
|---|---|---|
| `contents` | 讀程式碼 | 推 commit、建分支 |
| `pull-requests` | 讀 PR | 留言、review、建 PR |
| `issues` | 讀 issue | 留言、加 label |
| `actions` | 讀 workflow 執行結果 | 重跑、取消 workflow |
| `id-token` | — | 取得 OIDC token，用來向外部服務證明「我是這個 repo 的 workflow」 |

**原則：最小權限。** 只要寫了 `permissions`，沒列出的權限就全部是 `none`。所以 review workflow 只給 `contents: read`，Claude 就算想改程式碼也推不上去。

### 5.8 `steps`

每個 step 是 `uses` 或 `run` 二選一：

```yaml
steps:
  # 方式一：使用現成的 action
  - name: Checkout repository     # 顯示名稱（選填，但建議寫）
    uses: actions/checkout@v7     # 擁有者/repo名稱@版本
    with:                          # 傳給 action 的參數
      fetch-depth: 1

  # 方式二：執行 shell 指令
  - name: Load review guidelines
    id: guidelines                 # 給這個 step 取 ID，後面的 step 才能讀它的輸出
    env:                           # 這個 step 的環境變數
      BASE_REF: ${{ github.base_ref }}
    run: |                         # Linux runner 預設用 bash
      git fetch --depth=1 origin "$BASE_REF"
```

**`uses` 的版本寫法**

| 寫法 | 說明 |
|---|---|
| `@v6` | 主版本標籤，會自動拿到 v6.x 的更新。最常見，本專案使用這種 |
| `@v6.0.1` | 固定到某個版本 |
| `@8e5e7e5...`（完整 commit SHA） | 最安全，標籤被惡意改掉也不受影響。對安全要求高時建議使用 |

每個 action 支援哪些 `with` 參數，要看該 action repo 的 README 或 `action.yml`。

## 6. 表達式與 Context

### 6.1 `${{ }}` 表達式

`${{ ... }}` 裡的內容會在執行前由 GitHub 計算並**直接替換成文字**。

```yaml
group: claude-review-${{ github.event.pull_request.number }}
# PR #1 執行時會變成：claude-review-1
```

### 6.2 常用 Context

| Context | 內容 | 本專案用到的例子 |
|---|---|---|
| `github` | 事件與 repo 資訊 | `github.repository` → `thor0155/slot_demo` |
| | | `github.event_name` → `issue_comment` |
| | | `github.base_ref` → PR 的目標分支，例如 `main` |
| | | `github.event.pull_request.number` → PR 編號 |
| | | `github.event.comment.body` → 留言內容 |
| `secrets` | repo 設定的 secret | `secrets.CLAUDE_CODE_OAUTH_TOKEN` |
| `steps` | 前面 step 的輸出 | `steps.guidelines.outputs.text` |
| `env` | 環境變數 | — |
| `vars` | repo 設定的 Variables（非機密） | — |
| `runner` | runner 資訊 | `runner.os` → `Linux` |

`github.event` 的內容就是觸發事件的完整 JSON（webhook payload），不同事件有不同欄位。例如 `pull_request` 事件有 `github.event.pull_request`，`issue_comment` 事件有 `github.event.comment` 和 `github.event.issue`。

### 6.3 Secrets

- 設定位置：repo 的 **Settings → Secrets and variables → Actions → Repository secrets**。
- 用 `${{ secrets.名稱 }}` 讀取。
- log 中會自動遮蔽成 `***`。
- 設定後無法再查看內容，只能覆蓋或刪除。
- **從 fork 來的 PR 讀不到 secrets**，這是 GitHub 的安全設計，避免陌生人開 PR 偷走 token。
- Secrets 和 Variables 的差別：Secrets 放機密（token、密碼）；Variables 放非機密設定（例如環境名稱），會明文顯示。

### 6.4 Step 之間傳值：`$GITHUB_OUTPUT`

在 `run` 裡把 `名稱=值` 寫入 `$GITHUB_OUTPUT` 檔，後面的 step 就能用 `steps.<step id>.outputs.<名稱>` 讀取：

```yaml
- id: info
  run: echo "version=1.2.3" >> "$GITHUB_OUTPUT"

- run: echo "版本是 ${{ steps.info.outputs.version }}"
```

**多行內容**要用 heredoc 風格的分隔符號（本專案 review workflow 就是這樣寫）：

```bash
{
  echo 'text<<__GUIDELINES_EOF__'      # 開始：名稱<<分隔符號
  cat 某個檔案                          # 中間是多行內容
  echo '__GUIDELINES_EOF__'            # 結束：同樣的分隔符號
} >> "$GITHUB_OUTPUT"
```

分隔符號可以自己取，只要內容中不會出現同樣的字串即可。

類似的特殊檔案：

| 檔案 | 用途 |
|---|---|
| `$GITHUB_OUTPUT` | 設定 step 輸出 |
| `$GITHUB_ENV` | 設定環境變數，後續 step 都看得到 |
| `$GITHUB_STEP_SUMMARY` | 寫 Markdown，會顯示在執行結果的摘要頁 |

---

## 7. 本專案 workflow 逐段解說

### 7.1 `claude-code-review.yml`：自動 code review

**整體流程**

```
開 PR / 推新 commit
   │
   ▼
改的檔案全是圖片或 LICENSE？ ── 是 ──► 不執行
   │ 否
   ▼
同一個 PR 有舊的 review 在跑？ ── 是 ──► 取消舊的
   │
   ▼
是 draft？ ── 是 ──► skipped
   │ 否
   ▼
1. checkout 程式碼
2. 從 base 分支（main）讀 docs/code-review-guidelines.md
3. 把 guidelines 放進 prompt，交給 Claude
4. Claude 用 gh 讀 diff → 留 inline comment → 留/更新總結留言
```

**觸發條件**

```yaml
on:
  pull_request:
    types: [opened, synchronize, ready_for_review, reopened]
    paths-ignore:
      - "**/*.png"
      - "**/*.jpg"
      - "**/*.svg"
      - "LICENSE"
```

- 開 PR、推新 commit、draft 轉正式、重新開啟時觸發。
- `paths-ignore`：如果 PR 改的**所有**檔案都符合這些規則（例如只換了一張圖），就不執行，省額度。只要有一個檔案不符合，就照常執行。
- `**` 代表任意層目錄，`*` 代表任意檔名。

**Job 設定**

```yaml
jobs:
  review:
    if: github.event.pull_request.draft == false
    runs-on: ubuntu-latest
    timeout-minutes: 20
    permissions:
      contents: read
      pull-requests: write
      issues: read
      id-token: write
```

- draft PR 不 review，等你轉成 Ready for review 才觸發（`ready_for_review` 事件）。
- 最多跑 20 分鐘，避免卡住一直消耗額度。
- 只能**讀**程式碼，只能在 PR **留言**，不能推 commit。

**Step 1：Checkout**

```yaml
- name: Checkout repository
  uses: actions/checkout@v6
  with:
    fetch-depth: 1
```

- 把 repo 拉到 runner 上。`pull_request` 事件預設拉的是「PR 合併進 main 之後」的模擬結果。
- `fetch-depth: 1`：只拉最新一個 commit，不拉完整歷史，速度較快。

**Step 2：從 base 分支讀 review 規則**

```yaml
- name: Load review guidelines from base branch
  id: guidelines
  env:
    BASE_REF: ${{ github.base_ref }}
  run: |
    git fetch --depth=1 origin "$BASE_REF"
    {
      echo 'text<<__GUIDELINES_EOF__'
      git show "FETCH_HEAD:docs/code-review-guidelines.md" 2>/dev/null \
        || echo "No guidelines on the base branch yet: ..."
      echo '__GUIDELINES_EOF__'
    } >> "$GITHUB_OUTPUT"
```

逐行說明：

1. `git fetch --depth=1 origin "$BASE_REF"`：拉 PR 目標分支（通常是 `main`）的最新 commit。
2. `git show "FETCH_HEAD:docs/code-review-guidelines.md"`：讀**目標分支上**那份檔案的內容，而不是 PR 裡的版本。
3. `2>/dev/null || echo "..."`：如果 main 上還沒有這個檔案，就改用一段預設文字。
4. 用 6.4 節的多行輸出語法，把內容存成 `steps.guidelines.outputs.text`。

**為什麼要從 base 分支讀？** 如果直接讀 checkout 的檔案，有人就能在 PR 裡把 review 規則改成「全部通過、不要留言」，讓 review 失效。從 main 讀就能保證：規則只能透過已經合併的 PR 修改。

**為什麼 `BASE_REF` 要先放進 `env`，不直接寫 `${{ github.base_ref }}`？** 因為 `${{ }}` 是直接替換文字。如果把使用者可控的值（分支名稱、PR 標題、留言內容）直接塞進 `run`，惡意構造的字串可能被當成 shell 指令執行，這叫 **script injection**。透過環境變數傳入，shell 只會把它當資料。這是 GitHub 官方建議的寫法。

**Step 3：執行 Claude**

```yaml
- name: Claude review
  uses: anthropics/claude-code-action@v1
  with:
    claude_code_oauth_token: ${{ secrets.CLAUDE_CODE_OAUTH_TOKEN }}
    prompt: |
      REPO: ${{ github.repository }}
      PR NUMBER: ${{ github.event.pull_request.number }}
      ...
      <review_guidelines>
      ${{ steps.guidelines.outputs.text }}
      </review_guidelines>
    claude_args: |
      --model claude-opus-5-5
      --max-turns 40
      --allowedTools "mcp__github_inline_comment__create_inline_comment,Bash(gh pr diff:*),Bash(gh pr view:*),Bash(gh pr comment:*)"
```

| 參數 | 說明 |
|---|---|
| `claude_code_oauth_token` | Claude Pro 訂閱的 token（`claude setup-token` 產生），用量算在訂閱額度內，不另外計費 |
| `prompt` | 給 Claude 的指示：repo、PR 編號、怎麼留言，以及 step 2 讀到的 review 規則 |
| `--model` | 使用的模型。改成 `claude-sonnet-5-5` 較省額度 |
| `--max-turns 40` | Claude 最多來回 40 輪（每次呼叫工具算一輪），避免無限執行 |
| `--allowedTools` | **白名單**：只允許留 inline comment，以及 `gh pr diff`、`gh pr view`、`gh pr comment` 三種指令。Claude 不能執行 repo 裡的程式，也不能跑其他 shell 指令 |

### 7.2 `claude.yml`：留言 `@claude` 呼叫

**觸發條件**

```yaml
on:
  issue_comment:
    types: [created]
  pull_request_review_comment:
    types: [created]
  issues:
    types: [opened, assigned]
  pull_request_review:
    types: [submitted]
```

監聽四種「有人寫了文字」的事件：一般留言、程式碼行留言、新 issue、送出 review。

**用 `if` 過濾出有 `@claude` 的**

```yaml
if: |
  (github.event_name == 'issue_comment' && contains(github.event.comment.body, '@claude')) ||
  (github.event_name == 'pull_request_review_comment' && contains(github.event.comment.body, '@claude')) ||
  (github.event_name == 'pull_request_review' && contains(github.event.review.body, '@claude')) ||
  (github.event_name == 'issues' && (contains(github.event.issue.body, '@claude') || contains(github.event.issue.title, '@claude')))
```

- `on` 無法依留言內容過濾，所以**每一則留言都會觸發** workflow，再由 `if` 判斷。
- 不同事件的文字放在不同欄位：留言是 `comment.body`、review 是 `review.body`、issue 是 `issue.body` 和 `issue.title`。所以要依 `event_name` 分別判斷。
- 沒有 `@claude` 的留言，job 會顯示 skipped，幾秒就結束，不消耗 Claude 額度。在 Actions 分頁看到很多 skipped 是正常的。

**權限比 review 大**

```yaml
permissions:
  contents: write       # 可以推 commit 到 claude/ 開頭的分支
  pull-requests: write
  issues: write
  id-token: write
  actions: read         # 可以讀 CI 結果，例如「@claude 為什麼測試失敗」
```

因為這個 workflow 的目的是讓 Claude 動手改程式，所以給 `contents: write`。但 Claude 只會推到新分支並附上建立 PR 的連結，不會直接合併。加上 main 有 ruleset 保護，也無法直接推到 main。

**Claude 參數**

```yaml
additional_permissions: |
  actions: read
claude_args: |
  --model claude-opus-5-5
  --max-turns 30
```

- `additional_permissions`：讓 Claude 在執行中可以使用 `actions: read` 去查 CI log。
- 沒有設 `--allowedTools`，使用 action 的預設工具組（可以讀寫檔案、操作 git）。

**誰能觸發？** 只有對 repo 有 write 權限的人。陌生人在你的公開 repo 留言 `@claude`，action 會拒絕執行。

---

### 7.3 `ci.yml`：程式碼品質與測試

**觸發條件**

```yaml
on:
  pull_request:
    paths:
      - "app/**"
      - "resources/taskfiles/**"
      - "taskfile.yaml"
      - ".github/workflows/ci.yml"
  push:
    branches: [main]
    paths: [...]   # 同一份清單
  schedule:
    - cron: "0 3 * * *"
  workflow_call:
```

修改到應用程式程式碼（`app/`，包含 docker compose）或 CI 執行它所用的檔案（task 檔、這個 workflow）的 PR 與推送到 main。`paths` 過濾的是整個 workflow：只改文件、`deploy/` 或 README 的 PR 完全不會啟動。（若在 branch protection 把這些檢查設為必要，這種 PR 會一直等不到它們：沒有啟動的檢查永遠不會通過。）`schedule` 每天 03:00 UTC 對 main 執行一次（見下面的 `changes`）。`workflow_call` 讓另一個 workflow（release workflow）不論改了什麼，都能把同一套檢查當成自己的一個步驟來跑。

**取消過時的執行**

```yaml
concurrency:
  group: ci-${{ github.workflow }}-${{ github.event_name }}-${{ github.event_name == 'pull_request' && github.ref || github.sha }}
  cancel-in-progress: ${{ github.event_name == 'pull_request' }}
```

同一個 PR 的執行共用一個 group：有新的 push 時，取消舊 commit 還在跑的執行。其他執行各自依 commit 分到自己的 group：GitHub 每個 group 只保留一個等待中的執行，並取消原本在等的那個；推送到 main 時只和前一個 commit 比較，執行被丟掉的話，那個 commit 的變更就永遠不會被檢查。group 裡的事件名稱讓每天的排程與同一個 commit 的推送分開。

**工具版本集中一處**

```yaml
env:
  GO_VERSION: "1.27.x"
  GOLANGCI_LINT_VERSION: v2.16.0
  GOVULNCHECK_VERSION: v1.11.0
```

`1.27.x` 取 Go 最新的 patch 版，不低於 `go.mod` 要求的 `go 1.27.5`：新的 patch 帶有標準函式庫最新的安全修補，否則 govulncheck 會回報。lint 與弱點檢查的版本與 `task backend:lint`、`task backend:vuln` 相同，本機跑的結果與 CI 一致。

**`changes`：要檢查哪些部分**

```yaml
- uses: dorny/paths-filter@v4
  id: filter
  if: inputs.version == '' && github.event_name != 'schedule'
  with:
    filters: |
      all:
        - ".github/workflows/ci.yml"
      go-pkg:
        - "app/backend/pkg/**"
        - "app/backend/.golangci.yml"
      go-auth:
        - "app/backend/auth/**"
      # ... 每個模組與前端各一個，最後是 e2e（含 task 檔）
```

`dorny/paths-filter` 把 PR 與它的 base 比較、把推送到 main 的 commit 與前一個 commit 比較，並在 `changes` 輸出列出符合的 filter（JSON 陣列，例如 `["go-auth","web-admin-web"]`）。下一個步驟以 `jq` 把這份清單轉成四個輸出：`go` 與 `web` 是下面 matrix 展開用的 JSON 陣列，`proto` 與 `e2e` 是 `true` 或 `false`。改到 `pkg` 會跑所有模組，因為它們都以 `replace ../pkg` 引用它；改到 `app/backend/.golangci.yml` 也一樣，它是所有模組共用的 lint 設定（golangci-lint 會往上層資料夾找）。改到 `ci.yml`（`all` filter）全部都跑：它改的是檢查本身。改到 task 檔只跑 `e2e`，它是唯一透過 `task` 執行的 job（`go` 與 `web` 直接呼叫 go 與 npm）；不檢查的話，改壞了要到下一個不相關的 PR 才失敗，或卡住下一次發布。發布版本會傳入 `version` 並略過 filter，全部檢查。每天一次的 `schedule` 執行也略過 filter，對 main 檢查所有 Go 模組：govulncheck 拿程式碼比對的弱點資料庫一直在增加，沒人改的模組否則要等下一次發布才會再掃，屆時新公告的弱點就會擋住發布。

**`go`：對模組展開 matrix**

```yaml
needs: changes
if: needs.changes.outputs.go != '[]'
strategy:
  fail-fast: false
  matrix:
    module: ${{ fromJSON(needs.changes.outputs.go) }}
defaults:
  run:
    working-directory: app/backend/${{ matrix.module }}
```

`fromJSON` 把 `changes` 的輸出變成 matrix，只有變更的模組才有 job（改到 `pkg` 或 `.golangci.yml` 時六個都有）。沒有任何項目的 matrix 會報錯，所以加上 `if`：沒有模組變更時 job 直接跳過。這些 job 平行執行；`fail-fast: false` 讓某個失敗時其他的仍跑完，一次執行就看得到所有壞掉的模組。每個 job 依序檢查：

1. `go mod tidy` 沒有改動任何東西（`git diff --exit-code`）。
2. wire 產生 `wire_gen.go`（它不進版控），只在有 `cmd/*/wire.go` 的模組執行（`if: hashFiles(...) != ''`）。
3. `go build ./...`。
4. golangci-lint，透過 `golangci/golangci-lint-action`，使用 `app/backend/.golangci.yml`：standard linters、`bodyclose`、`misspell`、`unconvert`，以及負責格式與 import 順序的 gofmt、gci。
5. govulncheck：模組實際呼叫到的程式路徑上已知的弱點。
6. 帶 `-race` 的單元測試。測試以 testcontainers 在 runner 的 Docker 上啟動 MySQL、Redis、NATS（GitHub 的 Ubuntu runner 有 Docker）。沒有 Docker 時 testenv 會 skip 測試，job 就會在什麼都沒測的情況下通過，所以 log 裡出現 `--- SKIP` 時這個步驟失敗：

```yaml
run: |
  go test -race -count=1 -v ./... 2>&1 | tee "$RUNNER_TEMP/test.log"
  if grep -- '--- SKIP' "$RUNNER_TEMP/test.log"; then
    echo "::error::tests were skipped; testcontainers needs Docker in CI"
    exit 1
  fi
```

`::error::` 是 workflow command：GitHub 會在執行的摘要頁把這行顯示成錯誤。

**`web`：前端**

對 `platform-web`、`admin-web`、`game-client` 中有變更的前端展開 matrix，同樣由 `changes` 產生：`npm ci`，接著 `npm run build`（含型別檢查）與 `npm test`。`setup-node` 依 `package-lock.json` 快取 npm 下載。遊戲客戶端不跑 build：它的型別檢查需要 Cocos 編輯器產生的 `temp/` 資料夾。

**`proto`：gRPC 契約**

```yaml
- uses: actions/checkout@v4
  with:
    fetch-depth: 0 # the base commit, for buf breaking
```

`app/backend/proto`、buf 設定檔或產生的 `pkg/pb` 有變更時，buf（以 `go run` 執行 `BUF_VERSION` 版本）先檢查格式（`buf format --diff --exit-code`）與 lint 規則，再重新產生程式碼：如果之後 `git status` 顯示 `pkg/pb` 有變動，代表有人改了 `.proto` 卻沒跑 `task backend:proto`，或手動改了產生的程式碼。最後，`buf breaking` 把契約與 base commit 比較（pull request 的 base，或 push 時的 `github.event.before`），遇到會讓依舊版建置的呼叫方出錯的修改就失敗，例如刪除欄位或重複使用欄位編號。checkout 預設只取最後一個 commit；`fetch-depth: 0` 會取回歷史，才有 base commit 可以比較。base 在 `proto/` 出現之前時，沒有東西會被破壞，這個步驟會說明後直接通過。

**`e2e`：整個 stack**

```yaml
e2e:
  needs: changes
  if: needs.changes.outputs.e2e == 'true'
```

backend、`app/infra`、compose、task 檔或 `ci.yml` 有變更時，以及每次發布版本時，才跑端對端測試；只改文件或前端則跳過。

這個 job 以該 commit 建置映像（`task backend:build`）、啟動 stack（`task backend:up`），等每個服務的 `/readyz` 與 `platform-onboard` 完成，再執行各服務的測試（`task <service>:e2e`）。Cocos build 需要 GUI，CI 沒有遊戲客戶端映像；由一個 nginx 容器在它的 port 上回應，平台的串接檢查只需要這樣。

**映像建置快取**

```yaml
- uses: docker/setup-buildx-action@v4
- uses: crazy-max/ghaction-github-runtime@v4
# ... 一份 compose 檔，每個映像各有：
#   cache_from: ["type=gha,scope=backend"]
#   cache_to: ["type=gha,scope=backend,mode=max"]   # 只有第一個映像
- name: Build the images
  env:
    COMPOSE_FILE: docker-compose.yaml:${{ runner.temp }}/compose.cache.yaml
    COMPOSE_BAKE: "true"
```

每個 runner 的 Docker 都是空的，沒有快取的話每次執行都要從頭建置所有映像。BuildKit 可以把 layer 存在 GitHub Actions 的快取（`type=gha`）：程式碼沒變的映像從快取取得 Go 模組下載與編譯好的套件，只重新連結；有變的也能重用模組下載那一層。這需要一個能匯出快取的 BuildKit builder（由 `setup-buildx-action` 建立）、讓 compose 透過它建置（`COMPOSE_BAKE`），以及快取服務的 token：action 拿得到，`run` 步驟拿不到（由 `ghaction-github-runtime` 匯出）。快取設定放在這個步驟寫出的 compose 檔，經由 `COMPOSE_FILE` 加入，本機建置不受影響。每個映像都讀同一個 scope `backend`，只有第一個映像寫入：所有映像共用模組下載與 compile 階段（見下文），快取幾乎就是這兩者，各映像自己的連結步驟只要幾秒。每個映像各用一個 scope 的話，這些共用的 layer 會存十份。`mode=max` 連建置階段的 layer 也保存，不只最終映像的。GitHub 每個 repository 保留 10 GB 快取，超過時刪除最久沒用的項目。所以只有推送到 main 會寫入快取；PR 讀 main 的快取（分支讀得到 base 分支的快取），只建置它改到的部分。若每個 PR 都存一份，會把 main 的擠掉，下一次執行就得從空的快取開始：還要上傳所有 layer，時間約是沒有快取時的兩倍。有 main 的快取時，建置從約 8 分鐘縮短到 2 分鐘。

Dockerfile 也為快取安排。
- **所有映像只編譯一次。** 到 `compile` 為止的階段都不帶建置參數，所以十個映像的這些階段完全相同，compose 一起建置時 BuildKit 只建一次。`deps` 下載每個服務的模組；`compile` 複製原始碼並編譯每個服務的指令，所以它們共用的依賴（grpc、gorm、gin、OpenTelemetry⋯）只編譯一次，而不是每個映像各一次。在 22 顆 CPU 的機器上，完全沒有快取時建置十個映像花了 226 秒，其中 137 秒在 `compile`；以前是十個映像各自編譯。代價是：任何一個服務改了，`compile` 都要為所有服務重跑。
- **建置資訊放最後。** 建置資訊（`BUILD_DATE`、`BUILD_COMMIT`⋯）每次建置都會變，日期精確到分鐘，commit 每次 push 都不同（PR 的 merge commit 也是）。`ARG` 之後的每個 `RUN` 都看得到它的值，所以 Dockerfile 只在最後一個階段、最後一次 `go build` 前才宣告它們。`compile` 不帶它們編譯，編譯好的套件留在那一層的 Go build cache，所以最後那次 `-ldflags -X` 值一定不同的 build 只需要連結。

```yaml
- name: platform
  if: ${{ !cancelled() && steps.stack.outcome == 'success' }}
  run: task platform:e2e
```

步驟預設只在前面每一步都成功時才執行。這個條件讓前面的測試失敗後，只要 stack 有起來，後面的測試照樣執行，一次執行就看得到每個服務的失敗。

**失敗時把 log 存成 artifact**

```yaml
- name: Upload the logs
  if: failure()
  uses: actions/upload-artifact@v7
  with:
    name: e2e-compose-logs
    path: ${{ runner.temp }}/logs
    retention-days: 7
```

有測試失敗時，前一個步驟把 `docker compose ps -a` 與每個服務的 `docker compose logs` 寫成檔案，這個步驟把它們附在這次執行上。job 結束後 runner 與上面的容器都會消失；到執行摘要頁最下方下載 `e2e-compose-logs`，就能看到各服務當時的 log。GitHub 在 7 天後刪除這些檔案。

### 7.4 `release.yml`：發布 tag 的映像

**觸發條件**

```yaml
on:
  push:
    tags: ["v*"]
```

推送 `v0.6.0` 這類 tag 時啟動；`github.ref_name` 是 tag 的名稱。

**把 `ci.yml` 當成一個 job 呼叫**

```yaml
jobs:
  ci:
    uses: ./.github/workflows/ci.yml
    permissions:
      contents: read
      pull-requests: read
    with:
      version: ${{ github.ref_name }}
```

用 `uses:` 取代 `steps:` 的 job 會執行另一整個 workflow（*reusable workflow*，它的觸發條件必須包含 `workflow_call`）。PR 的每項檢查都在 tag 的 commit 上重跑一次，不必複製它們的步驟。`with:` 傳入 `ci.yml` 在 `on.workflow_call.inputs` 宣告的參數；`permissions:` 必須涵蓋被呼叫 workflow 中各 job 要求的權限，這裡是 `changes` job 的 `pull-requests: read`，即使發布時它略過 filter。

給了 `version` 時，`ci.yml` 的 e2e job 以該版本建置映像，所有測試通過後保存它們：

```yaml
- name: Save the tested images
  if: inputs.version != ''
  run: |
    images=$(docker compose -f app/docker-compose.yaml --profile backend config --images | grep '^slot-')
    docker save $images | gzip -1 > "$RUNNER_TEMP/backend-images.tar.gz"
```

`if:` 裡沒有狀態函式（`success()`、`failure()`、`always()`、`!cancelled()`）時，也要求前面每一步都成功，所以只有全部測試通過才會保存映像。`upload-artifact` 把檔案交給同一次執行中後面的 job。

**推送測試過的映像**

```yaml
publish:
  needs: ci
```

`publish` 只在 `ci.yml` 的每個 job 都通過時執行。它以 `download-artifact` 與 `docker load` 載入保存的映像，建置平台網站與後台的映像，用 `docker/login-action` 以 secrets `DOCKERHUB_USERNAME`、`DOCKERHUB_TOKEN` 登入，再把每個映像推送為 `thorlin/slot-demo-<name>:<tag>`；該 tag 是最新的正式版本時也推送 `:latest`：`fetch-depth: 0` 取回所有 tag 以便比較。多個 release 會平行發布，所以這一步先推送版本 tag，推送 `:latest` 前再取一次 tag：期間若有更新的 tag 推上來，較舊的 release 就不會更新 `:latest`。（job 層級的 `concurrency` group 可以讓它們依序執行，但 GitHub 每個 group 只保留一個等待中的 job，其餘會被取消。）只建置一次、推送測試時用的映像，而不是推送前再建置一次，發布出去的就正是測試過的東西。

Secrets 在 repository 的 Settings → Secrets and variables → Actions 設定。workflow 以 `${{ secrets.NAME }}` 讀取，GitHub 會在 log 中遮蔽它們的值。

遊戲客戶端是刻意不在這裡：Cocos CLI build 需要 GUI，編輯器也沒有 Linux 版，所以在這個 workflow 成功後，由 `task client:release` 在開發者電腦上以相同 tag 建置並推送。

## 8. 查看執行結果與除錯

### 8.1 在哪裡看

- **Actions 分頁**：所有 workflow 的執行紀錄。點進去可以看每個 step 的 log。
- **PR 頁面底部的 checks**：這個 PR 觸發的 workflow 狀態。點 **Details** 會跳到 log。

### 8.2 狀態圖示

| 圖示 | 意思 |
|---|---|
| 綠色勾 | 成功 |
| 紅色叉 | 失敗 |
| 黃色圓點 | 執行中或排隊中 |
| 灰色斜線 | skipped（`if` 不成立）或已取消 |

### 8.3 常見問題

| 狀況 | 可能原因 |
|---|---|
| 改了 workflow 卻沒觸發 | `issue_comment` 等事件只讀 main 上的檔案；或 YAML 語法錯誤（Actions 分頁會顯示錯誤） |
| `Resource not accessible by integration` | `permissions` 沒給夠 |
| secret 是空的 | 名稱拼錯；或 PR 來自 fork |
| PR 一直顯示「等待某個 check」 | 那個 check 被設成 required，但因 `paths-ignore` 或 `if` 沒有執行 |
| Claude 沒留言 | 打開 log 看最後幾行；常見原因是 token 失效、Pro 額度用完、`--max-turns` 用完 |

### 8.4 重新執行

在某次執行的頁面右上角按 **Re-run jobs**。可以勾 **Enable debug logging** 看更詳細的 log。

---

## 9. 安全注意事項

1. **最小權限**：`permissions` 只給需要的。
2. **不要把使用者輸入直接放進 `run`**：PR 標題、分支名稱、留言內容都要先放進 `env` 再用（見 7.1 Step 2）。
3. **小心 `pull_request_target` 事件**：它在 base 分支的環境執行、可以讀 secrets，如果又 checkout PR 的程式碼並執行，fork 來的 PR 就能偷 secrets。本專案用的是較安全的 `pull_request`。
4. **第三方 action 等於執行別人的程式**：只用可信任的來源，安全要求高時固定到 commit SHA。
5. **token 只放 Repository secrets**：不要寫進 workflow 檔或 commit 進 repo。

## 10. 費用

- **Runner 時間**：公開 repo 使用 GitHub 提供的 runner 免費；私有 repo 每月有免費分鐘數，超過才計費。
- **Claude**：本專案用 Claude Pro 的 OAuth token，用量和 claude.ai、本機 Claude Code 共用同一份額度，用完會等額度重置，不會自動扣款（除非你自己在 Claude 設定裡開啟額外用量）。

---

## 11. 語法速查表

```yaml
name: 顯示名稱

on:
  push:
    branches: [main]
  pull_request:
    types: [opened, synchronize]
    paths-ignore: ["**/*.md"]
  workflow_dispatch:               # 手動執行按鈕

concurrency:
  group: ${{ github.workflow }}-${{ github.ref }}
  cancel-in-progress: true

permissions:                       # 也可以寫在 workflow 最外層，套用到所有 job
  contents: read

env:                               # workflow 層級環境變數
  GO_VERSION: "1.27"

jobs:
  build:
    runs-on: ubuntu-latest
    timeout-minutes: 15
    if: github.actor != 'dependabot[bot]'
    steps:
      - uses: actions/checkout@v7

      - uses: actions/setup-go@v7
        with:
          go-version: ${{ env.GO_VERSION }}

      - name: Test
        id: test
        working-directory: app/backend   # 在哪個目錄執行
        run: |
          go test ./...
          echo "done=true" >> "$GITHUB_OUTPUT"

      - name: 失敗時才執行
        if: failure()
        run: echo "測試失敗"

  deploy:
    needs: build                   # build 成功後才執行
    if: github.ref == 'refs/heads/main'
    runs-on: ubuntu-latest
    steps:
      - run: echo "部署"
```

## 12. 延伸閱讀

- [GitHub Actions 官方文件](https://docs.github.com/actions)
- [Workflow 語法完整參考](https://docs.github.com/actions/writing-workflows/workflow-syntax-for-github-actions)
- [觸發事件清單](https://docs.github.com/actions/writing-workflows/choosing-when-your-workflow-runs/events-that-trigger-workflows)
- [Context 參考](https://docs.github.com/actions/writing-workflows/choosing-what-your-workflow-does/accessing-contextual-information-about-workflow-runs)
- [安全強化指南](https://docs.github.com/actions/security-for-github-actions/security-guides/security-hardening-for-github-actions)
- [anthropics/claude-code-action](https://github.com/anthropics/claude-code-action)
