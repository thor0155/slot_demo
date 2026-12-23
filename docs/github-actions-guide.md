# GitHub Actions: Introduction and Syntax

English | [繁體中文](github-actions-guide.zh-TW.md)

This document explains what GitHub Actions is and how to write a workflow file, then walks through the workflows in this project:

- [`.github/workflows/claude-code-review.yml`](../.github/workflows/claude-code-review.yml): runs an automatic code review when a PR is opened or updated.
- [`.github/workflows/claude.yml`](../.github/workflows/claude.yml): lets Claude answer or change code when someone mentions `@claude` in an issue or PR.
- [`.github/workflows/ci.yml`](../.github/workflows/ci.yml): checks the PRs and pushes to main that change the application: lint, vulnerabilities, unit tests, the front ends and the end-to-end suites.
- [`.github/workflows/release.yml`](../.github/workflows/release.yml): on a `v*` tag, runs `ci.yml` and pushes the tested images to Docker Hub.

---

## 1. What GitHub Actions is

GitHub Actions is GitHub's built-in automation platform. You put YAML files in the repo that describe **when something happens**, **on what machine**, **which steps to run in order**, and GitHub runs them automatically when the event occurs.

Common uses:

- CI: build, test and lint on every push or PR.
- CD: build images and deploy after merging to main.
- Automation: add labels, reply to issues, AI code review (what this project uses it for).

## 2. Core concepts

```
Workflow (one .yml file)
 ├─ on: the triggering event
 └─ jobs
     ├─ job A ── runs on one runner
     │   ├─ step 1: uses (run an action someone else wrote)
     │   ├─ step 2: run (run shell commands)
     │   └─ step 3 ...
     └─ job B ── another runner (runs in parallel with job A by default)
```

| Term | Meaning | In this project |
|---|---|---|
| **Workflow** | One automated process: one `.yml` file under `.github/workflows/` | `claude.yml`, `claude-code-review.yml` |
| **Event** | What triggers a workflow, such as a push, an opened PR or a comment | `pull_request`, `issue_comment` |
| **Job** | A group of steps that run on the same runner; jobs run in parallel by default | `review`, `claude` |
| **Step** | A single step in a job, run in order; either `uses` or `run` | checkout, load guidelines, run Claude |
| **Runner** | The machine that runs a job. GitHub-hosted runners are throwaway VMs | `ubuntu-latest` |
| **Action** | A reusable packaged step, referenced with `uses:` | `actions/checkout@v7`, `anthropics/claude-code-action@v1` |

**Key properties**
- Every job starts on a fresh, clean machine, which is destroyed when the job ends. The repo code is not there automatically: check it out first with `actions/checkout`.
- Steps in the same job share the file system, so files checked out in step 1 are available in step 2.
- Jobs do not share files. To pass data between jobs, use `outputs` or artifacts.

## 3. Where the files go

```
repo root/
└─ .github/
   └─ workflows/
      ├─ claude.yml
      └─ claude-code-review.yml
```

- Files must be in `.github/workflows/` with a `.yml` or `.yaml` extension. The file name can be anything.
- They take effect once pushed to GitHub; there is nothing to enable.
- Runs are listed in the repo's **Actions** tab.

## 4. YAML basics

Workflows are YAML, and most mistakes are YAML mistakes:

| Rule | Example |
|---|---|
| Indent with **spaces**, never tabs; keep the same level aligned | `  runs-on: ubuntu-latest` |
| `key: value`, with a space after the colon | `name: Claude Code` |
| List items start with `- ` | `- name: Checkout repository` |
| Inline lists use square brackets | `types: [opened, synchronize]` |
| Everything after `#` is a comment | `actions: read # lets Claude read CI results` |
| `\|` starts a multi-line string that keeps line breaks | `run: \|` followed by several commands |
| Quote strings containing special characters (`*`, `:`, `{`) | `- "**/*.png"` |

## 5. Workflow syntax, key by key

### 5.1 `name`

```yaml
name: Claude Code Review
```

The display name of the workflow, shown in the Actions tab and in a PR's checks list. Without it, the file path is shown.

### 5.2 `on`: triggers

The simplest forms:

```yaml
on: push                    # one event
on: [push, pull_request]    # several events
```

With filters:

```yaml
on:
  pull_request:
    types: [opened, synchronize]   # only these activity types
    branches: [main]               # only PRs that target main
    paths: ["app/backend/**"]      # only when these paths change
    paths-ignore: ["**/*.md"]      # skip when only these paths change (not together with paths)
```

**Events used in this project**

| Event | When it fires | `types` |
|---|---|---|
| `pull_request` | PR activity | `opened`; `synchronize` (new commits pushed); `reopened`; `ready_for_review` (draft marked ready) |
| `issue_comment` | A regular comment on an issue **or a PR** (GitHub treats PRs as issues internally) | `created` |
| `pull_request_review_comment` | A comment on a specific line of a PR's code (inline comment) | `created` |
| `pull_request_review` | A whole review is submitted (Approve / Comment / Request changes) | `submitted` |
| `issues` | Activity on the issue itself | `opened`; `assigned` |

**Other common events**

| Event | Use |
|---|---|
| `push` | Commits pushed; the most common CI trigger |
| `workflow_dispatch` | A manual "Run workflow" button in the Actions tab; handy for testing |
| `schedule` | Run on a cron schedule, e.g. `- cron: "0 2 * * *"` (UTC) |
| `release` | A release is published |

> **Note**: events such as `issue_comment` and `issues` only run the workflow file **on the default branch (main)**. Changes to `claude.yml` take effect only after they are merged to main; editing it on a PR branch has no effect.

### 5.3 `concurrency`: avoid duplicate runs

```yaml
concurrency:
  group: claude-review-${{ github.event.pull_request.number }}
  cancel-in-progress: true
```

- Only one run per `group` runs at a time.
- `cancel-in-progress: true`: a new run cancels the old one that is still running.
- The group here is the PR number. If you push 3 commits to the same PR in quick succession, only the last one is reviewed, so no usage is wasted on outdated versions. Different PRs do not affect each other.

### 5.4 `jobs`

```yaml
jobs:
  review:            # job ID, your choice; letters, digits, - and _ only
    runs-on: ubuntu-latest
    steps: [...]
```

Jobs run in parallel by default. Use `needs` to order them:

```yaml
jobs:
  test:
    runs-on: ubuntu-latest
    steps: [...]
  deploy:
    needs: test      # runs only after test succeeds
    runs-on: ubuntu-latest
    steps: [...]
```

### 5.5 Common job-level settings

| Setting | Meaning | Value in this project |
|---|---|---|
| `runs-on` | Which runner to use | `ubuntu-latest` (also `windows-latest`, `macos-latest`) |
| `if` | Run only if the condition holds; otherwise the job shows as skipped | See below |
| `timeout-minutes` | Stop the job after this long; default 360 minutes | review `20`, claude `30` |
| `permissions` | What this job's `GITHUB_TOKEN` may do | See 5.7 |
| `env` | Environment variables for the whole job | Not used |
| `needs` | Jobs this job depends on | Not used |

### 5.6 `if`: conditions

```yaml
if: github.event.pull_request.draft == false
```

- Both jobs and steps can have an `if`.
- You can omit `${{ }}` inside `if`; GitHub evaluates it as an expression anyway.
- When the condition is false, the job shows as **skipped** (grey), which is not a failure.

Common operators and functions:

| Syntax | Meaning |
|---|---|
| `==`, `!=`, `&&`, `\|\|`, `!` | Comparison and logic |
| `contains(string, 'substring')` | Contains, case-insensitive |
| `startsWith(...)`, `endsWith(...)` | Prefix and suffix checks |
| `success()` | All previous steps succeeded (the default) |
| `failure()` | A previous step failed; often used for failure notifications |
| `always()` | Run whether earlier steps succeeded or failed; often used for cleanup |

### 5.7 `permissions`: access control

For every run, GitHub creates a temporary `GITHUB_TOKEN` that the job uses to call the GitHub API (post comments, push commits, and so on). It expires when the run ends. `permissions` decides what this token may do.

```yaml
permissions:
  contents: read        # read the repo code
  pull-requests: write  # comment on PRs
  issues: read
  id-token: write       # let the action get an OIDC token (used to authenticate the Claude GitHub App)
```

| Permission | `read` allows | `write` allows |
|---|---|---|
| `contents` | Reading code | Pushing commits, creating branches |
| `pull-requests` | Reading PRs | Commenting, reviewing, creating PRs |
| `issues` | Reading issues | Commenting, adding labels |
| `actions` | Reading workflow run results | Re-running, cancelling workflows |
| `id-token` | — | Getting an OIDC token that proves to an outside service "I am a workflow of this repo" |

**Principle: least privilege.** As soon as you write `permissions`, every permission you do not list is `none`. That is why the review workflow only gets `contents: read`: even if Claude wanted to change code, it could not push.

### 5.8 `steps`

Each step is either `uses` or `run`:

```yaml
steps:
  # Option 1: use an existing action
  - name: Checkout repository     # display name (optional, but recommended)
    uses: actions/checkout@v7     # owner/repo@version
    with:                          # inputs passed to the action
      fetch-depth: 1

  # Option 2: run shell commands
  - name: Load review guidelines
    id: guidelines                 # give the step an ID so later steps can read its outputs
    env:                           # environment variables for this step
      BASE_REF: ${{ github.base_ref }}
    run: |                         # bash by default on Linux runners
      git fetch --depth=1 origin "$BASE_REF"
```

**Version references in `uses`**

| Form | Meaning |
|---|---|
| `@v6` | Major-version tag; picks up v6.x updates automatically. The most common form, and the one this project uses |
| `@v6.0.1` | Pinned to one release |
| `@8e5e7e5...` (full commit SHA) | Safest: unaffected even if a tag is maliciously moved. Recommended where security matters most |

Which `with` inputs an action supports is documented in that action's README or `action.yml`.

## 6. Expressions and contexts

### 6.1 `${{ }}` expressions

The contents of `${{ ... }}` are evaluated by GitHub before the step runs and **substituted as plain text**.

```yaml
group: claude-review-${{ github.event.pull_request.number }}
# for PR #1 this becomes: claude-review-1
```

### 6.2 Common contexts

| Context | Contents | Examples from this project |
|---|---|---|
| `github` | Event and repo information | `github.repository` → `thor0155/slot_demo` |
| | | `github.event_name` → `issue_comment` |
| | | `github.base_ref` → the PR's target branch, e.g. `main` |
| | | `github.event.pull_request.number` → the PR number |
| | | `github.event.comment.body` → the comment text |
| `secrets` | Secrets configured for the repo | `secrets.CLAUDE_CODE_OAUTH_TOKEN` |
| `steps` | Outputs of earlier steps | `steps.guidelines.outputs.text` |
| `env` | Environment variables | — |
| `vars` | Repo Variables (non-secret) | — |
| `runner` | Runner information | `runner.os` → `Linux` |

`github.event` is the full JSON of the triggering event (the webhook payload), and its fields differ by event. For example, a `pull_request` event has `github.event.pull_request`, and an `issue_comment` event has `github.event.comment` and `github.event.issue`.

### 6.3 Secrets

- Set them in the repo under **Settings → Secrets and variables → Actions → Repository secrets**.
- Read them with `${{ secrets.NAME }}`.
- They are masked as `***` in logs.
- Once saved, a secret cannot be viewed again, only overwritten or deleted.
- **PRs from forks cannot read secrets.** This is by design, so a stranger cannot open a PR that steals your tokens.
- Secrets vs. Variables: Secrets hold confidential values (tokens, passwords); Variables hold non-secret settings (such as an environment name) and are shown in plain text.

### 6.4 Passing values between steps: `$GITHUB_OUTPUT`

In a `run` step, write `name=value` to the `$GITHUB_OUTPUT` file; later steps read it as `steps.<step id>.outputs.<name>`:

```yaml
- id: info
  run: echo "version=1.2.3" >> "$GITHUB_OUTPUT"

- run: echo "The version is ${{ steps.info.outputs.version }}"
```

**Multi-line values** need a heredoc-style delimiter (the review workflow in this project does this):

```bash
{
  echo 'text<<__GUIDELINES_EOF__'      # start: name<<delimiter
  cat some-file                         # multi-line content in between
  echo '__GUIDELINES_EOF__'            # end: the same delimiter
} >> "$GITHUB_OUTPUT"
```

The delimiter can be anything that does not appear in the content.

Similar special files:

| File | Use |
|---|---|
| `$GITHUB_OUTPUT` | Set step outputs |
| `$GITHUB_ENV` | Set environment variables for all later steps |
| `$GITHUB_STEP_SUMMARY` | Write Markdown shown on the run's summary page |

---

## 7. This project's workflows, section by section

### 7.1 `claude-code-review.yml`: automatic code review

**Overall flow**

```
PR opened / new commits pushed
   │
   ▼
Only images or LICENSE changed? ── yes ──► does not run
   │ no
   ▼
An older review of the same PR still running? ── yes ──► cancel it
   │
   ▼
Draft? ── yes ──► skipped
   │ no
   ▼
1. Check out the code
2. Read docs/code-review-guidelines.md from the base branch (main)
3. Put the guidelines in the prompt and hand it to Claude
4. Claude reads the diff with gh → posts inline comments → posts/updates the summary comment
```

**Triggers**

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

- Runs when a PR is opened, gets new commits, is marked ready for review, or is reopened.
- `paths-ignore`: if **every** file the PR changes matches these patterns (for example, only an image was replaced), the workflow does not run, which saves usage. If even one file does not match, it runs as usual.
- `**` matches any number of directories; `*` matches any file name.

**Job settings**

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

- Draft PRs are not reviewed; the review starts when you mark the PR ready (the `ready_for_review` event).
- At most 20 minutes, so a stuck run does not keep consuming usage.
- It can only **read** code and **comment** on the PR; it cannot push commits.

**Step 1: Checkout**

```yaml
- name: Checkout repository
  uses: actions/checkout@v6
  with:
    fetch-depth: 1
```

- Fetches the repo onto the runner. For `pull_request` events, the default is a simulated result of the PR merged into main.
- `fetch-depth: 1`: fetch only the latest commit, not the full history, which is faster.

**Step 2: Read the review rules from the base branch**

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

Line by line:

1. `git fetch --depth=1 origin "$BASE_REF"`: fetch the latest commit of the PR's target branch (usually `main`).
2. `git show "FETCH_HEAD:docs/code-review-guidelines.md"`: read the file as it is **on the target branch**, not the PR's version.
3. `2>/dev/null || echo "..."`: if main does not have the file yet, use a default text instead.
4. Store the content as `steps.guidelines.outputs.text` using the multi-line output syntax from section 6.4.

**Why read from the base branch?** If the workflow read the checked-out file, anyone could change the review rules in their PR to "approve everything, post no comments" and defeat the review. Reading from main guarantees that the rules can only change through a PR that has already been merged.

**Why put `BASE_REF` in `env` instead of writing `${{ github.base_ref }}` directly?** Because `${{ }}` is plain text substitution. If a user-controlled value (a branch name, PR title or comment) is pasted straight into `run`, a crafted string can be executed as shell commands. This is called **script injection**. Passed through an environment variable, the shell treats it only as data. This is the pattern GitHub recommends.

**Step 3: Run Claude**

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

| Input | Meaning |
|---|---|
| `claude_code_oauth_token` | The Claude Pro subscription token (from `claude setup-token`). Usage counts against the subscription; there is no separate bill |
| `prompt` | Instructions for Claude: the repo, the PR number, how to post comments, and the review rules read in step 2 |
| `--model` | The model to use. `claude-sonnet-5-5` uses less of your quota |
| `--max-turns 40` | At most 40 turns (each tool call is one turn), so Claude cannot run forever |
| `--allowedTools` | **Allowlist**: only inline comments and the three commands `gh pr diff`, `gh pr view` and `gh pr comment`. Claude cannot run the repo's code or any other shell command |

### 7.2 `claude.yml`: summon Claude with `@claude`

**Triggers**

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

It listens to four "someone wrote text" events: regular comments, comments on code lines, new issues, and submitted reviews.

**Filter for `@claude` with `if`**

```yaml
if: |
  (github.event_name == 'issue_comment' && contains(github.event.comment.body, '@claude')) ||
  (github.event_name == 'pull_request_review_comment' && contains(github.event.comment.body, '@claude')) ||
  (github.event_name == 'pull_request_review' && contains(github.event.review.body, '@claude')) ||
  (github.event_name == 'issues' && (contains(github.event.issue.body, '@claude') || contains(github.event.issue.title, '@claude')))
```

- `on` cannot filter by comment content, so **every comment triggers** the workflow and `if` decides.
- The text lives in different fields per event: `comment.body` for comments, `review.body` for reviews, `issue.body` and `issue.title` for issues. That is why each `event_name` is checked separately.
- For comments without `@claude`, the job shows as skipped and ends within seconds without using any Claude quota. Seeing many skipped runs in the Actions tab is normal.

**More permissions than the review workflow**

```yaml
permissions:
  contents: write       # can push commits to branches starting with claude/
  pull-requests: write
  issues: write
  id-token: write
  actions: read         # can read CI results, e.g. "@claude why does the test fail?"
```

This workflow exists so Claude can change code, so it gets `contents: write`. Claude only pushes to a new branch and posts a link for opening a PR; it never merges. And since main is protected by a ruleset, it cannot push to main directly.

**Claude inputs**

```yaml
additional_permissions: |
  actions: read
claude_args: |
  --model claude-opus-5-5
  --max-turns 30
```

- `additional_permissions`: lets Claude use `actions: read` during the run to look at CI logs.
- No `--allowedTools`, so the action's default tool set applies (read and write files, use git).

**Who can trigger it?** Only users with write access to the repo. If a stranger comments `@claude` on your public repo, the action refuses to run.

---

### 7.3 `ci.yml`: code quality and tests

**Triggers**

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
    paths: [...]   # the same list
  schedule:
    - cron: "0 3 * * *"
  workflow_call:
```

PRs and pushes to main that change the application's code (`app/`, docker compose included) or what CI runs it with (the task files, this workflow). `paths` filters a whole workflow: a PR that changes only docs, `deploy/` or the README starts no run at all. (Were these checks made required in branch protection, such a PR would wait for them forever: a check that never starts never passes.) `schedule` runs it every day at 03:00 UTC on main (see `changes` below). `workflow_call` lets another workflow (the release workflow) run the same checks as a step of its own, whatever changed.

**Cancel superseded runs**

```yaml
concurrency:
  group: ci-${{ github.workflow }}-${{ github.event_name }}-${{ github.event_name == 'pull_request' && github.ref || github.sha }}
  cancel-in-progress: ${{ github.event_name == 'pull_request' }}
```

A PR's runs share one group: a new push cancels the run still going for the old commit. Every other run gets a group of its own, keyed by its commit: GitHub keeps one waiting run per group and cancels the one already waiting, and a push to main is compared only with the commit before it, so a dropped run would leave that commit's changes unchecked for good. The event name keeps the daily scheduled run apart from a push of the same commit.

**Tool versions in one place**

```yaml
env:
  GO_VERSION: "1.27.x"
  GOLANGCI_LINT_VERSION: v2.16.0
  GOVULNCHECK_VERSION: v1.11.0
```

`1.27.x` takes the latest Go patch release, at least the `go 1.27.5` that `go.mod` asks for: a newer patch carries the standard library's latest security fixes, which govulncheck would otherwise report. The lint and vulnerability versions match `task backend:lint` and `task backend:vuln`, so a local run gives the same answer.

**`changes`: what to check**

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
      # ... one per module and front end, then e2e (with the task files)
```

`dorny/paths-filter` compares a pull request with its base and a push to main with the commit before it, and lists the filters that matched in its `changes` output (a JSON array such as `["go-auth","web-admin-web"]`). The next step turns that list into four outputs with `jq`: `go` and `web`, the JSON arrays the matrices below run over, and `proto` and `e2e`, `true` or `false`. A change to `pkg` runs every module, since they all use it through `replace ../pkg`, and so does a change to `app/backend/.golangci.yml`, the lint configuration every module shares (golangci-lint looks for it in the parent folders). A change to `ci.yml` (the `all` filter) runs everything: it changes the checks themselves. A change to the task files runs only `e2e`, the one job that runs through `task` (`go` and `web` call go and npm directly); left unchecked, a broken one would surface on the next unrelated PR, or block the next release. A release passes a `version` and skips the filter: it checks everything. The daily `schedule` run skips it too and checks every Go module on main: govulncheck compares the code with a database of advisories that keeps growing, so a module nobody changes would otherwise be scanned again only at the next release, which a new advisory would then block.

**`go`: a matrix over the modules**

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

`fromJSON` turns the `changes` output into the matrix, so only the modules that changed get a job (all six when `pkg` or `.golangci.yml` changed). A matrix with no entries is an error, hence the `if`: with no module changed the job is skipped. The jobs run in parallel; `fail-fast: false` lets the others finish when one fails, so a run shows every broken module. Each job checks, in order:

1. `go mod tidy` changes nothing (`git diff --exit-code`).
2. wire generates `wire_gen.go` (it is not committed), only in modules that have a `cmd/*/wire.go` (`if: hashFiles(...) != ''`).
3. `go build ./...`.
4. golangci-lint, through `golangci/golangci-lint-action`, with `app/backend/.golangci.yml`: the standard linters, `bodyclose`, `misspell`, `unconvert`, and gofmt and gci for formatting and import order.
5. govulncheck: known vulnerabilities in the code paths the module actually calls.
6. The unit tests with `-race`. They start MySQL, Redis and NATS with testcontainers on the runner's Docker (GitHub's Ubuntu runners have Docker). testenv skips a test when Docker is missing, which would let the job pass without testing anything, so the step fails when the log contains `--- SKIP`:

```yaml
run: |
  go test -race -count=1 -v ./... 2>&1 | tee "$RUNNER_TEMP/test.log"
  if grep -- '--- SKIP' "$RUNNER_TEMP/test.log"; then
    echo "::error::tests were skipped; testcontainers needs Docker in CI"
    exit 1
  fi
```

`::error::` is a workflow command: GitHub shows the line as an error on the run's summary page.

**`web`: the front ends**

A matrix over the front ends that changed, out of `platform-web`, `admin-web` and `game-client`, built from `changes` the same way: `npm ci`, then `npm run build` (which type-checks) and `npm test`. `setup-node` caches the npm downloads by `package-lock.json`. The game client skips the build: its type check needs the `temp/` folder the Cocos editor generates.

**`proto`: the gRPC contracts**

```yaml
- uses: actions/checkout@v4
  with:
    fetch-depth: 0 # the base commit, for buf breaking
```

When `app/backend/proto`, the buf files or the generated `pkg/pb` changed, buf (run with `go run` at `BUF_VERSION`) checks the format (`buf format --diff --exit-code`) and the lint rules, then generates the code again: if `git status` then shows a change in `pkg/pb`, someone edited a `.proto` file without running `task backend:proto`, or edited the generated code by hand. Last, `buf breaking` compares the contracts with the base commit (a pull request's base, or `github.event.before` for a push) and fails on a change that would break a caller built against the old version, such as a removed field or a field number reused. A checkout normally holds only the last commit; `fetch-depth: 0` fetches the history, so the base commit is there to compare with. A base from before `proto/` existed has nothing to break, and the step says so and passes.

**`e2e`: the whole stack**

```yaml
e2e:
  needs: changes
  if: needs.changes.outputs.e2e == 'true'
```

The end-to-end suites run when the backend, `app/infra`, compose, the task files or `ci.yml` changed, and on every release. A change to docs or a front end alone skips them.

The job builds the images from the commit (`task backend:build`), starts the stack (`task backend:up`), waits for every service's `/readyz` and for `platform-onboard` to finish, then runs each service's suite (`task <service>:e2e`). The Cocos build needs a GUI, so CI has no game client image; an nginx container answers on its port, which is all the platform's conformance checks need.

**The image build cache**

```yaml
- uses: docker/setup-buildx-action@v4
- uses: crazy-max/ghaction-github-runtime@v4
# ... a compose file with, per image:
#   cache_from: ["type=gha,scope=backend"]
#   cache_to: ["type=gha,scope=backend,mode=max"]   # the first image only
- name: Build the images
  env:
    COMPOSE_FILE: docker-compose.yaml:${{ runner.temp }}/compose.cache.yaml
    COMPOSE_BAKE: "true"
```

Each runner starts with an empty Docker, so without a cache every run builds every image from scratch. BuildKit can keep the layers in the GitHub Actions cache (`type=gha`): an image whose code did not change then takes its Go module download and compiled packages from the cache and only links again, and one that changed reuses its module download. That needs a BuildKit builder that can export a cache (`setup-buildx-action` creates one), compose building through it (`COMPOSE_BAKE`), and the cache service's token, which actions receive but `run` steps do not (`ghaction-github-runtime` exports it). The cache settings live in a compose file the step writes, added through `COMPOSE_FILE`, so local builds are unchanged. Every image reads the one scope `backend`, and only the first image writes it: the images share the module download and the compile stage (see below), which are the whole of the cache, and an image's own link step takes seconds. A scope per image would store those shared layers ten times. `mode=max` keeps the build stages' layers too, not only the final image's. GitHub keeps 10 GB of cache per repository, dropping the least recently used entries beyond that. So only pushes to main write the cache; a pull request reads main's (a branch can read its base branch's cache) and builds what it changed. A copy per pull request would push main's out, and the next run would start cold: about twice the time of a build without a cache, since it also uploads every layer. With main's cache, the build took 2 minutes instead of about 8.

The Dockerfile is laid out for the cache.
- **One compile for every image.** Its stages up to `compile` take no build argument, so they are the same for all ten images, and BuildKit builds them once when compose builds the images together. `deps` downloads every service's modules. `compile` copies the sources and builds every service's commands, so the dependencies they share (grpc, gorm, gin, OpenTelemetry...) are compiled once, not once per image. On a 22-CPU machine, a build of the ten images without any cache took 226 s, 137 s of it in `compile`, against ten separate compiles before. The cost: a change to any service runs `compile` again for all of them.
- **The metadata last.** The build metadata (`BUILD_DATE`, `BUILD_COMMIT`...) changes on every build: the date by the minute, the commit with every push (a PR's merge commit too). Every `RUN` after an `ARG` sees its value, so the Dockerfile declares these only in the last stage, just before the last `go build`. `compile` builds without them, and the compiled packages stay in that layer's Go build cache, so the last build, whose `-ldflags -X` values always differ, only links.

```yaml
- name: platform
  if: ${{ !cancelled() && steps.stack.outcome == 'success' }}
  run: task platform:e2e
```

A step normally runs only if every step before it succeeded. This condition runs each suite after an earlier one failed too, as long as the stack came up, so one run shows the failures of every suite.

**Logs as an artifact on failure**

```yaml
- name: Upload the logs
  if: failure()
  uses: actions/upload-artifact@v7
  with:
    name: e2e-compose-logs
    path: ${{ runner.temp }}/logs
    retention-days: 7
```

When a suite fails, the step before this one writes `docker compose ps -a` and each service's `docker compose logs` to files, and this step attaches them to the run. Download `e2e-compose-logs` at the bottom of the run's summary page to see what the services logged; the runner and its containers are gone once the job ends. GitHub deletes the files after 7 days.

### 7.4 `release.yml`: publish the images of a tag

**Trigger**

```yaml
on:
  push:
    tags: ["v*"]
```

Pushing a tag such as `v0.6.0` starts it; `github.ref_name` is the tag's name.

**Call `ci.yml` as a job**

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

A job with `uses:` instead of `steps:` runs a whole other workflow (a *reusable workflow*, which must list `workflow_call` among its triggers). Every check of the pull requests runs again on the tagged commit, with no copy of their steps. `with:` passes inputs that `ci.yml` declares under `on.workflow_call.inputs`; `permissions:` must cover what the called workflow's jobs ask for, here the `changes` job's `pull-requests: read`, even though the release skips its filter.

Given a `version`, `ci.yml`'s e2e job builds the images as that version, and after every suite passed saves them:

```yaml
- name: Save the tested images
  if: inputs.version != ''
  run: |
    images=$(docker compose -f app/docker-compose.yaml --profile backend config --images | grep '^slot-')
    docker save $images | gzip -1 > "$RUNNER_TEMP/backend-images.tar.gz"
```

An `if:` without a status function (`success()`, `failure()`, `always()`, `!cancelled()`) also requires every earlier step to have succeeded, so the images are saved only when every suite passed. `upload-artifact` hands the file to later jobs of the same run.

**Push what was tested**

```yaml
publish:
  needs: ci
```

`publish` runs only when every job of `ci.yml` passed. It loads the saved images with `download-artifact` and `docker load`, builds the platform site and back office images, signs in with `docker/login-action` from the secrets `DOCKERHUB_USERNAME` and `DOCKERHUB_TOKEN`, and pushes each image as `thorlin/slot-demo-<name>:<tag>`, and `:latest` when the tag is the newest release: `fetch-depth: 0` checks out every tag to compare with. Releases publish in parallel, so the step pushes the version tags first and fetches the tags again just before `:latest`: a newer tag pushed meanwhile keeps an older release off it. (A job-level `concurrency` group would serialize them, but GitHub keeps only one waiting job per group and cancels the others.) Building once and pushing the images the suites ran on, rather than building again for the push, means the release is exactly what was tested.

Secrets are set under the repository's Settings → Secrets and variables → Actions. A workflow reads them as `${{ secrets.NAME }}`; GitHub masks their values in the logs.

The game client is missing on purpose: the Cocos CLI build needs a GUI and the editor has no Linux version, so `task client:release` builds and pushes it from a developer machine with the same tag, once this workflow succeeded.

## 8. Viewing results and debugging

### 8.1 Where to look

- **Actions tab**: every workflow run. Open one to see each step's log.
- **Checks at the bottom of a PR page**: the workflows this PR triggered. **Details** jumps to the log.

### 8.2 Status icons

| Icon | Meaning |
|---|---|
| Green check | Succeeded |
| Red cross | Failed |
| Yellow dot | Running or queued |
| Grey slash | Skipped (`if` was false) or cancelled |

### 8.3 Common problems

| Symptom | Likely cause |
|---|---|
| Changed the workflow but it does not trigger | Events like `issue_comment` only read the file on main; or a YAML syntax error (the Actions tab shows it) |
| `Resource not accessible by integration` | Missing `permissions` |
| A secret is empty | Misspelled name; or the PR comes from a fork |
| The PR keeps waiting for a check | That check is required, but it never ran because of `paths-ignore` or `if` |
| Claude posted nothing | Read the last lines of the log; common causes are an expired token, exhausted Pro quota, or `--max-turns` running out |

### 8.4 Re-running

On a run's page, click **Re-run jobs** at the top right. Tick **Enable debug logging** for more detailed logs.

---

## 9. Security notes

1. **Least privilege**: grant only the `permissions` you need.
2. **Never put user input directly into `run`**: pass PR titles, branch names and comment text through `env` first (see 7.1, step 2).
3. **Be careful with `pull_request_target`**: it runs in the base branch's context and can read secrets. If it also checks out and runs the PR's code, a fork PR can steal your secrets. This project uses the safer `pull_request`.
4. **A third-party action is someone else's code running in your workflow**: use trusted sources only, and pin to a commit SHA where security matters most.
5. **Keep tokens in Repository secrets only**: never write them into a workflow file or commit them.

## 10. Cost

- **Runner time**: GitHub-hosted runners are free for public repos; private repos get free minutes each month and are billed beyond that.
- **Claude**: this project uses a Claude Pro OAuth token. Usage is shared with claude.ai and local Claude Code. When you hit the limit, it waits for the limit to reset; nothing is charged automatically (unless you turn on extra usage in your Claude settings yourself).

---

## 11. Syntax cheat sheet

```yaml
name: Display name

on:
  push:
    branches: [main]
  pull_request:
    types: [opened, synchronize]
    paths-ignore: ["**/*.md"]
  workflow_dispatch:               # manual "Run workflow" button

concurrency:
  group: ${{ github.workflow }}-${{ github.ref }}
  cancel-in-progress: true

permissions:                       # can also go at the top level to apply to every job
  contents: read

env:                               # workflow-level environment variables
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
        working-directory: app/backend   # directory to run in
        run: |
          go test ./...
          echo "done=true" >> "$GITHUB_OUTPUT"

      - name: Only on failure
        if: failure()
        run: echo "Tests failed"

  deploy:
    needs: build                   # runs only after build succeeds
    if: github.ref == 'refs/heads/main'
    runs-on: ubuntu-latest
    steps:
      - run: echo "Deploy"
```

## 12. Further reading

- [GitHub Actions documentation](https://docs.github.com/actions)
- [Workflow syntax reference](https://docs.github.com/actions/writing-workflows/workflow-syntax-for-github-actions)
- [Events that trigger workflows](https://docs.github.com/actions/writing-workflows/choosing-when-your-workflow-runs/events-that-trigger-workflows)
- [Contexts reference](https://docs.github.com/actions/writing-workflows/choosing-what-your-workflow-does/accessing-contextual-information-about-workflow-runs)
- [Security hardening guide](https://docs.github.com/actions/security-for-github-actions/security-guides/security-hardening-for-github-actions)
- [anthropics/claude-code-action](https://github.com/anthropics/claude-code-action)
