# 監控使用說明：告警規則的測試、儀表板、日誌與 trace

[English](monitoring-guide.md) | 繁體中文

這份文件說明怎麼使用 slot-demo 的監控：部署後會有什麼、PrometheusRule 告警規則怎麼寫、怎麼用 promtool 測試、怎麼在叢集上確認告警真的寄得出去，怎麼寫儀表板的查詢、怎麼新增或修改儀表板、怎麼用 LogQL 搜尋日誌，以及怎麼用 trace（TraceQL）追一個請求走過哪些服務。設計與每個告警的意義在 [08 的監控、告警、日誌與 Trace](08-infrastructure.zh-TW.md#監控)；這裡講的是操作步驟。

文中的指令與輸出都在本機叢集（kube-prometheus-stack 96.9.2、Prometheus／promtool v3.17.0、Alertmanager 0.35.1、Grafana 13.4.0、Loki 3.6.20、Alloy v1.23.0、Tempo 3.1.2）上實際執行過。

## 目錄

- [架構一覽](#架構一覽)
- [部署後就有的東西](#部署後就有的東西)
- [PrometheusRule：告警規則](#prometheusrule告警規則)
- [用 promtool 測試告警](#用-promtool-測試告警)
- [在叢集上確認告警](#在叢集上確認告警)
- [儀表板的查詢（PromQL）](#儀表板的查詢promql)
- [日誌與 LogQL](#日誌與-logql)
- [Trace 與 TraceQL](#trace-與-traceql)
- [新增或修改儀表板](#新增或修改儀表板)
- [疑難排解](#疑難排解)

## 架構一覽

```mermaid
flowchart LR
    subgraph ns["namespace slot-demo"]
        SVC["auth、game、admin、<br/>payment、platform<br/>GET /metrics"]
        SM["ServiceMonitor<br/>backend"]
        PR["PrometheusRule<br/>slot-demo-alerts"]
        AC["AlertmanagerConfig<br/>slot-demo"]
        CM["ConfigMap<br/>dashboard-*<br/>grafana_dashboard=1"]
        MP["Mailpit"]
        LOG[("每個 pod 的<br/>日誌檔")]
    end
    subgraph mon["namespace monitoring（kube-prometheus-stack、Loki、Alloy、Tempo、OpenTelemetry Collector）"]
        OP["Prometheus Operator"]
        P["Prometheus"]
        AM["Alertmanager"]
        SC["Grafana sidecar"]
        G["Grafana"]
        AL["Alloy<br/>（每個節點一個）"]
        LK["Loki"]
        OC["OpenTelemetry Collector"]
        TP["Tempo"]
    end
    OP -->|"讀取，轉成設定"| SM & PR & AC
    P -->|"每 30 秒抓取"| SVC
    P -->|"評估規則，送出告警"| AM
    AM -->|"SMTP"| MP
    SC -->|"監看"| CM
    SC -->|"寫入檔案"| G
    G -->|"PromQL"| P
    AL -->|"讀取"| LOG
    AL -->|"送出"| LK
    G -->|"LogQL"| LK
    SVC -->|"span（OTLP gRPC）"| OC
    OC -->|"span（OTLP gRPC）"| TP
    P -->|"抓取 span 指標"| OC
    G -->|"TraceQL"| TP
```

箭頭從呼叫方指向被呼叫方。日誌檔其實在節點上（`/var/log/pods`），不在 namespace 裡；圖上畫在 slot-demo 只是表示它們是 slot-demo 各 pod 的輸出。專案自己的設定都在 `deploy/monitoring`，是一般的 Kubernetes 物件；Prometheus Operator 把 ServiceMonitor、PrometheusRule、AlertmanagerConfig 轉成 Prometheus 與 Alertmanager 的設定檔，所以不需要直接改它們的設定。

| 檔案 | 內容 |
|---|---|
| `deploy/monitoring/base/service-monitor.yaml` | 抓取哪些服務的 `/metrics` |
| `deploy/monitoring/base/alerts.yaml` | 告警規則（PrometheusRule） |
| `deploy/monitoring/base/alertmanager-config.yaml` | 告警寄給誰、怎麼分組、哪些告警互相壓制（AlertmanagerConfig） |
| `deploy/monitoring/base/dashboards/*.json` | Grafana 儀表板 |
| `deploy/monitoring/base/kustomization.yaml` | 把上面的檔案組起來；儀表板在這裡變成 ConfigMap |
| `deploy/monitoring/tests/alerts.test.yaml` | 告警規則的 promtool 測試 |
| `resources/helm/kube-prometheus-stack.yaml` | stack 本身的設定（保留天數、資源、哪些 namespace 的規則會被讀取、Grafana 的 Loki 與 Tempo 資料來源及兩者間的連結） |
| `resources/helm/loki.yaml` | Loki 的設定（單一程序、保留 72 小時、volume） |
| `resources/helm/alloy.yaml`、`resources/helm/alloy/config.alloy` | Alloy 的部署方式，以及它怎麼讀日誌、加上哪些 label |
| `resources/helm/tempo.yaml`、`resources/helm/tempo/network-policy.yaml` | Tempo 的設定（單一程序、72 小時、它的 volume），以及誰能連到它 |
| `resources/helm/otel-collector.yaml`、`resources/helm/otel-collector/network-policy.yaml` | OpenTelemetry Collector 的 pipeline（收 OTLP、加上 Kubernetes 資訊、分批、送往 Tempo；給 Prometheus 的 span 指標與服務拓樸），以及誰能連到它 |

## 部署後就有的東西

`task k8s:apply`（或發版後的 `task k8s:upgrade`）最後一步是 `task k8s:apply:monitoring`，它做兩件事：

1. 用 Helm 安裝或升級 kube-prometheus-stack、Loki、Alloy、Tempo、OpenTelemetry Collector 到 `monitoring` namespace（已經裝好就只做升級）。
2. 用 kustomize 組出 `deploy/monitoring/overlays/local`，再 `kubectl apply`。

套用之後，不需要再做任何事，下面這些就會自動出現：

| 東西 | 怎麼出現的 |
|---|---|
| Prometheus 開始抓取各服務 | Operator 讀到 ServiceMonitor `backend`，把它加進 Prometheus 的抓取設定 |
| 告警規則生效 | Operator 讀到 PrometheusRule，寫成 Prometheus 的規則檔並讓 Prometheus 重新載入。stack 的 `ruleSelectorNilUsesHelmValues: false` 讓它讀取所有 namespace 的規則，不只帶有 Helm release label 的 |
| 告警寄到 Mailpit | Operator 把 AlertmanagerConfig 併入 Alertmanager 的設定，並自動加上 `namespace="slot-demo"` 的條件，所以只有這個 namespace 的告警走這條路由 |
| Grafana 有 slot-demo 的儀表板 | 見下方 |
| 每個 pod 的日誌進到 Loki | Alloy 在每個節點讀取 pod 的日誌檔送到 Loki；Grafana 有資料來源 `Loki` |
| 服務的 trace 進到 Tempo | 服務把 span 送到 OpenTelemetry Collector（apps 的 `backend-env` 裡的 `TRACING_ACTIVE` 與 `TRACING_ENDPOINT`），再由它轉給 Tempo；Grafana 有資料來源 `Tempo`，和 `Loki` 互相連結 |
| 從 span 算出的指標 | Collector 的 `spanmetrics` 與 `servicegraph` connector 統計經過它的 span；Prometheus 連同 exemplar 抓取（chart 內的 ServiceMonitor）。Explore 的 Service Graph 與 dashboard「Slot demo / OpenTelemetry Collector」都用它們 |

**儀表板怎麼自動載入。** `kustomization.yaml` 的 `configMapGenerator` 把每個 JSON 檔變成一個 ConfigMap（例如 `dashboard-services`），並加上 label `grafana_dashboard: "1"`。Grafana pod 裡有一個 sidecar 容器 `grafana-sc-dashboard`，它監看**所有 namespace** 帶有這個 label 的 ConfigMap，把內容寫成 `/tmp/dashboards/` 下的檔案，再通知 Grafana 重新載入。Grafana 以「provisioned dashboard」的形式載入它們，放在 General 資料夾。整個過程只要幾秒，不必重啟 Grafana。

**打開來看。** 監控都從 Grafana 進入：Prometheus 與 Alertmanager 是它的資料來源，沒有自己的網址。

| 指令 | 網址 | 用途 |
|---|---|---|
| `task k8s:grafana` | https://grafana.<K8S_DOMAIN> | 儀表板；Explore 查指標（Prometheus：`up` 顯示抓取目標）、日誌與 trace；Alerting 看 Prometheus 的規則與告警，以及 Alertmanager 的告警與靜音（silence）。指令會印出網址與 `admin` 的密碼。經過 Gateway，套用 admin 網站的白名單：hosts 檔要有 `grafana.<K8S_DOMAIN>`（`task k8s:hosts`） |
| `task k8s:mailpit` | http://localhost:8026 | 告警信與服務寄出的信。以 port-forward 開在本機，Ctrl+C 結束 |

**確認部署結果。**

```console
$ kubectl get servicemonitor,prometheusrule,alertmanagerconfig -n slot-demo
$ kubectl get cm -n slot-demo -l grafana_dashboard=1
NAME                      DATA   AGE
dashboard-internal-rpcs   1      18h
dashboard-logs            1      5m
dashboard-services        1      18h
dashboard-traces          1      5m
$ kubectl get pods -n monitoring -l 'app.kubernetes.io/instance in (loki,alloy,tempo,otel-collector)'
NAME          READY   STATUS    RESTARTS   AGE
alloy-hfs5k   2/2     Running   0          5m
loki-0        1/1     Running   0          6m
tempo-0       1/1     Running   0          5m
```

在 Grafana 的 Dashboards 頁面搜尋 tag `slot-demo`，應該看到「Slot demo / Services」、「Slot demo / Internal RPCs」、「Slot demo / Logs」、「Slot demo / Traces」與「Slot demo / OpenTelemetry Collector」。在 Grafana 的 Explore 選 Prometheus 資料來源，查詢 `up{namespace="slot-demo"}`，`serviceMonitor/slot-demo/backend` 的每個 pod 都應該是 1。

> 服務的映像要是 10.1 以後的版本才有 `/metrics`。舊映像的 target 會是 DOWN（404），`SlotDemoServiceDown` 會一直觸發，儀表板也沒有資料。發版後執行 `task k8s:upgrade` 就會換成新映像。

## PrometheusRule：告警規則

### 結構

PrometheusRule 是 Prometheus Operator 的自訂資源，`spec` 就是 Prometheus 原生的規則檔格式。以 `alerts.yaml` 裡最短的一條為例：

```yaml
apiVersion: monitoring.coreos.com/v1
kind: PrometheusRule
metadata:
  name: slot-demo-alerts
spec:
  groups:
    - name: slot-demo.services          # 一個 group 的規則依序、同一時間評估
      rules:
        - alert: SlotDemoServiceDown    # 告警名稱
          expr: up{namespace="slot-demo", job=~"auth|game|admin|payment|platform"} == 0
          for: 2m                       # 條件要連續成立 2 分鐘才觸發
          labels:
            severity: critical          # 加到告警上的 label，Alertmanager 用它路由
          annotations:                  # 給人看的文字，可以用樣板
            summary: "{{ $labels.job }}: {{ $labels.pod }} does not answer /metrics"
            description: "Prometheus has not scraped {{ $labels.pod }} for 2 minutes: ..."
```

| 欄位 | 說明 |
|---|---|
| `expr` | PromQL 查詢。**查詢結果的每一條 series 就是一個告警**，series 的 label 成為告警的 label。查詢沒有結果就沒有告警 |
| `for` | 條件要連續成立多久才觸發。省略就是第一次評估成立就觸發 |
| `labels` | 額外加上的 label。本專案用 `severity: warning` 或 `critical` |
| `annotations` | `summary`（一行標題）與 `description`（說明與處理方式）。`{{ $labels.xxx }}` 是告警的 label，`{{ $value }}` 是查詢的值，可以接 `humanize`、`humanizePercentage`、`humanizeDuration` 格式化 |

### 告警的狀態

Prometheus 每 30 秒評估一次規則（stack 預設的 `evaluationInterval`，和抓取間隔相同；測試檔用 1 分鐘，見下一節）。每條 series 有三種狀態：

```
inactive ──條件成立──▶ pending ──連續成立滿 for──▶ firing ──條件不成立──▶ inactive
                         │                                    （Alertmanager 寄出「已解除」）
                         └──中途不成立──▶ inactive（不寄信）
```

只有 `firing` 的告警會送到 Alertmanager。Grafana 的 Alerting → Alert rules 可以看到每條規則目前的狀態（Prometheus 資料來源底下的規則）；查詢 `ALERTS` 這個內建 series 也可以，它的 `alertstate` label 是 `pending` 或 `firing`。

### 本專案的慣例

- **保留 `namespace` label。** 聚合時要寫 `sum by (namespace, …)`。Alertmanager 靠這個 label 把告警送到 slot-demo 的路由，少了它告警就沒人收。
- **critical 告警叫 `<名稱>Critical`。** stack 內建的 inhibition 會讓 critical 壓住同 namespace、**同名**的所有 warning，所以兩者不同名，再由 `alertmanager-config.yaml` 只壓住同一路由或同一呼叫的 warning（原因見 [08 的告警](08-infrastructure.zh-TW.md#告警)）。新增成對的告警時，記得在 `alertmanager-config.yaml` 加上對應的 inhibit rule。
- **gRPC 拒絕不算錯誤，4xx 也不算。** 錯誤是 5xx，以及 `OK` 與拒絕碼以外的 gRPC 狀態碼。拒絕碼的清單和儀表板共用：`OK|InvalidArgument|OutOfRange|Unauthenticated|PermissionDenied|NotFound|AlreadyExists|FailedPrecondition|Aborted|ResourceExhausted|Unimplemented`。
- **每個告警都要有測試。** 見下一節。

### 套用時的檢查

kube-prometheus-stack 裝了 Operator 的 admission webhook，`kubectl apply` 一個 PromQL 寫錯的 PrometheusRule 會直接被拒絕：

```console
$ kubectl apply --dry-run=server -f bad-rule.yaml
The  "prometheusrules" is invalid: : 5:11: group "x", rule 1, "Bad": could not parse expression: 1:18: parse error: unclosed left parenthesis
```

它只檢查語法，不檢查查詢的意思對不對；意思要靠 promtool 的測試。

## 用 promtool 測試告警

### 為什麼要測

告警的錯誤很難在叢集上發現：條件寫錯的告警平常不會觸發，看起來跟「一切正常」一模一樣，等到真的出事才知道它不會響。promtool 是 Prometheus 附帶的工具，它可以餵給規則一段**假造的時間序列**，在指定時間點檢查哪些告警應該觸發、label 與文字是什麼。不需要叢集，幾秒就跑完。

### 執行

```console
$ task k8s:alerts:test
docker run --rm -i mikefarah/yq:4 '.spec' - < base/alerts.yaml > tests/alerts.rules.yaml
docker run --rm -v ".../deploy/monitoring/tests:/tests" -w /tests --entrypoint promtool prom/prometheus:v3.17.0 test rules alerts.test.yaml
Unit Testing:  alerts.test.yaml
  SUCCESS
```

只需要 Docker。promtool 讀的是原生規則檔，不認得 PrometheusRule，所以 task 先用 yq 取出 `.spec` 寫成 `tests/alerts.rules.yaml`（被 `.gitignore` 排除，不要提交），再交給 promtool。`deploy/monitoring/**` 有變動的 PR，CI 的 `alerts` job 會做同樣的事。

只想檢查語法，不跑測試：

```console
$ docker run --rm -v "$PWD/deploy/monitoring/tests:/t" -w /t --entrypoint promtool prom/prometheus:v3.17.0 check rules alerts.rules.yaml
Checking alerts.rules.yaml
  SUCCESS: 11 rules found
```

### 測試檔的格式

```yaml
rule_files: [alerts.rules.yaml]   # 要測的規則檔（相對於測試檔）
evaluation_interval: 1m           # 規則評估的間隔

tests:
  - interval: 1m                  # input_series 每個值之間隔多久
    input_series:                 # 假造的時間序列
      - series: 'up{namespace="slot-demo", job="auth", pod="auth-1"}'
        values: "1 1 0 0 0 0"     # t=0m,1m,2m,... 的值
    alert_rule_test:              # 在某個時間點，某個告警應該是什麼樣子
      - eval_time: 3m
        alertname: SlotDemoServiceDown
        exp_alerts: []            # 還沒觸發（for: 2m 還沒滿）
      - eval_time: 4m
        alertname: SlotDemoServiceDown
        exp_alerts:
          - exp_labels: { severity: critical, namespace: slot-demo, job: auth, pod: auth-1 }
            exp_annotations:
              summary: "auth: auth-1 does not answer /metrics"
              description: "Prometheus has not scraped auth-1 for 2 minutes: the pod is down, not ready to serve, or its image has no /metrics."
    promql_expr_test:             # 在某個時間點，某個查詢的結果（可選）
      - expr: up == 0
        eval_time: 2m
        exp_samples:
          - labels: 'up{namespace="slot-demo", job="auth", pod="auth-1"}'
            value: 0
```

每個 `tests` 項目各自獨立：有自己的時間序列，時間都從 0 開始。

**`values` 的寫法**（以 `interval: 1m` 為例，第一個值在 t=0）：

| 寫法 | 展開後 | 用途 |
|---|---|---|
| `1 2 3` | 1, 2, 3 | 逐一列出 |
| `5x3` | 5, 5, 5, 5 | 不變的值（共 3+1 個） |
| `1+2x3` | 1, 3, 5, 7 | 等量增加的 counter（起始值 + 每步增量 × 步數） |
| `10-1x3` | 10, 9, 8, 7 | 等量減少 |
| `_` | 沒有值 | 這一刻抓不到（target 掛了、series 還不存在） |
| `_x3` | 3 個沒有值 | 一段空白 |
| `stale` | stale marker | series 消失（pod 被刪掉） |

可以混用，例如 `"_ _ 1 1 1+10x20"`：前 2 分鐘不存在，第 2 分鐘出現，值為 1，之後每分鐘加 10。

**`alert_rule_test` 的比對規則：**

- `exp_alerts` 只比對 `firing` 的告警，`pending` 的不算；`[]` 表示該時間點沒有 firing 的告警。
- `exp_labels` 要列出告警的**全部** label（不含 `alertname`），少一個多一個都會失敗。告警的 label 是 `expr` 結果的 label 加上規則的 `labels`。
- `exp_annotations` 也要完全相同，樣板會先展開。可以省略，就不比對文字。
- 同一個時間點有多個告警時，全部都要列出，順序不拘。

**`promql_expr_test`** 檢查任意查詢的結果，適合確認中間的計算（比例、分位數）對不對。`exp_samples` 的值是**完全相等**比對，浮點數的誤差也會失敗（見下方的陷阱）。

### 實例：新增一個告警

假設要加一個「登入有兩成以上失敗」的告警。步驟：

**1. 在 `alerts.yaml` 寫規則。**

```yaml
        - alert: ExampleLoginErrors
          expr: |
            sum by (namespace, job) (rate(http_requests_total{namespace="slot-demo", job="auth", route="/api/auth/v1/login", code=~"5.."}[5m]))
              /
            sum by (namespace, job) (rate(http_requests_total{namespace="slot-demo", job="auth", route="/api/auth/v1/login"}[5m]))
              > 0.2
          for: 5m
          labels:
            severity: warning
          annotations:
            summary: "{{ $labels.job }}: {{ $value | humanizePercentage }} of the logins fail"
```

**2. 在 `alerts.test.yaml` 寫測試。** 先想好情境：每分鐘 5 個成功的登入；從第 5 分鐘起每分鐘也有 5 個失敗，失敗率 50%。測試要涵蓋「還不該響」與「該響了」兩邊：

```yaml
  # Half of the logins fail from minute 5: pending first, firing once the 5
  # minutes of for: have passed.
  - interval: 1m
    input_series:
      - series: 'http_requests_total{namespace="slot-demo", job="auth", method="POST", route="/api/auth/v1/login", code="200"}'
        values: "0+5x20"
      - series: 'http_requests_total{namespace="slot-demo", job="auth", method="POST", route="/api/auth/v1/login", code="500"}'
        values: "_x5 5+5x14"
    promql_expr_test:
      - expr: sum by (job) (rate(http_requests_total{code=~"5.."}[5m])) / sum by (job) (rate(http_requests_total[5m]))
        eval_time: 15m
        exp_samples:
          - labels: '{job="auth"}'
            value: 0.5
    alert_rule_test:
      - eval_time: 10m
        alertname: ExampleLoginErrors
        exp_alerts: []
      - eval_time: 11m
        alertname: ExampleLoginErrors
        exp_alerts:
          - exp_labels: { severity: warning, namespace: slot-demo, job: auth }
            exp_annotations:
              summary: "auth: 50% of the logins fail"
```

失敗的 counter 照真實情況寫：t=0 到 4m 不存在（`_x5`），t=5m 才出現，出現時已經算進前 5 筆失敗（`5+5x14`），見[常見的陷阱](#常見的陷阱)。`rate()` 看不到這最初的 5 筆，所以比例從 t=6m 起成立：告警在 6m 進入 pending，5 分鐘後的 11m 變成 firing。

**3. 執行 `task k8s:alerts:test`。**

**4. 故意弄壞一次，確認測試真的會抓到。** 例如把門檻改成 `> 0.6`，測試應該失敗。測試永遠成功的話，它什麼也沒保護。

**5. 規則有對應的 critical 版本時，在 `alertmanager-config.yaml` 加 inhibit rule。** 然後套用（`task k8s:apply:monitoring`），到叢集上確認（[下一節](#在叢集上確認告警)）。

### 讀懂失敗訊息

```
  FAILED:
    alertname: ExampleLoginErrors, time: 10m,
        exp:[
            0:
              Labels:{alertname="ExampleLoginErrors", job="auth", namespace="slot-demo", severity="warning"}
              Annotations:{summary="auth: 50% of the logins fail"}
            ],
        got:[]
```

`exp` 是測試期望的，`got` 是實際的。`got:[]` 表示那一刻沒有 firing 的告警：可能條件不成立，也可能還在 pending。不確定告警何時觸發時，用 `promql_expr_test` 查 `ALERTS`，故意寫 `exp_samples: []` 讓它失敗，失敗訊息會印出每個時間點的狀態：

```yaml
    promql_expr_test:
      - expr: ALERTS
        eval_time: 10m
        exp_samples: []
```

```
    expr: "ALERTS", time: 10m,
        got: {__name__="ALERTS", alertname="ExampleLoginErrors", alertstate="pending", job="auth", namespace="slot-demo", severity="warning"} 1E+00
```

看完就把這段刪掉。

### 常見的陷阱

- **真實的 counter 不是從 0 開始。** 一條帶有 `code="500"` 的 series 在第一筆錯誤發生時才出現，出現時的值已經是 1。`increase()` 需要兩個點才算得出增量，所以看不到這第一筆。測試資料要照真實情況寫成 `"_ _ 1 1 …"`，不要寫成 `"0 0 1 …"`，否則測試會通過，正式環境卻漏掉。`SlotDemoMoneyPathErrors` 就是因此多了「新出現的 series」那一段。
- **`for` 的時間從條件第一次成立的評估開始算。** 不是從資料開始變化那一刻；用上面 `ALERTS` 的方法確認。
- **浮點數。** `rate()` 的結果常是 0.39999999999999997 而不是 0.4，`exp_samples` 會失敗。挑會算出整齊數字的輸入（例如成功與失敗一樣多，得到 0.5），或在查詢外包一層 `round(…, 0.01)`。annotation 的 `humanizePercentage` 會四捨五入，比較不受影響。
- **label 要完全相同。** 規則用 `sum by (namespace, job)` 聚合，告警就只有這兩個 label 加上 `severity`；測試的 `exp_labels` 多寫一個 `pod` 就會失敗。
- **rate 視窗要有足夠的點。** `rate(x[5m])` 在 t=0 到 1m 之間沒有兩個點，查不到值。檢查點要放在資料開始後幾分鐘。
- **不要提交 `tests/alerts.rules.yaml`。** 它是 task 每次重新產生的。

## 在叢集上確認告警

promtool 證明規則的邏輯對；叢集上要確認的是規則有載入、告警送得到收件人。

**1. 規則有載入、沒有錯誤。** Grafana 的 Alerting → Alert rules 在 Prometheus 資料來源底下列出 `slot-demo.money`、`slot-demo.services`、`slot-demo.jobs` 三個 group。每條規則會顯示目前是 normal、pending 還是 firing；評估出錯時，規則的 health 會標成 error。

**2. 查詢的值合理。** 把規則的 `expr` 去掉最後的門檻（`> 0.05` 之類），貼到 Grafana 的 Explore（Prometheus 資料來源）執行，看看實際的數字離門檻多遠。

**3. 路由正確。** Alertmanager 容器裡有 `amtool`，可以問它「這樣的告警會送到哪裡」：

```console
$ export MSYS_NO_PATHCONV=1   # 只有 Git Bash 需要：不要把 /etc/... 改成 Windows 路徑
$ AM="kubectl exec -n monitoring alertmanager-monitoring-kube-prometheus-alertmanager-0 -c alertmanager --"
$ $AM amtool config routes --config.file=/etc/alertmanager/config_out/alertmanager.env.yaml
Routing tree:
.
└── default-route  receiver: null
    ├── {namespace="slot-demo"}  continue: true  receiver: slot-demo/slot-demo/mailpit
    │   └── {severity="critical"}  receiver: slot-demo/slot-demo/mailpit
    └── {alertname="Watchdog"}  receiver: null
$ $AM amtool config routes test --config.file=/etc/alertmanager/config_out/alertmanager.env.yaml namespace=slot-demo severity=critical
slot-demo/slot-demo/mailpit
$ $AM amtool config routes test --config.file=/etc/alertmanager/config_out/alertmanager.env.yaml namespace=other
null
```

**4. 信寄得出去。** 不必等真的出事，可以直接送一個假告警給 Alertmanager。`--end` 讓它兩分鐘後自動解除：

```console
$ $AM amtool alert add --alertmanager.url=http://localhost:9093 \
    SlotDemoGuideTest namespace=slot-demo severity=warning job=guide \
    --annotation=summary='"routing test"' --end=$(date -u -d '+2 min' +%Y-%m-%dT%H:%M:%SZ)
$ $AM amtool alert query --alertmanager.url=http://localhost:9093 alertname=SlotDemoGuideTest
Alertname          Starts At                Summary       State
SlotDemoGuideTest  2026-12-23 03:23:31 UTC  routing test  active
```

約 30 秒後（路由的 group wait），Mailpit（`task k8s:mailpit`）會收到主旨為 `[FIRING:1] SlotDemoGuideTest guide (slot-demo warning)` 的信，解除後再收到一封 `[RESOLVED]`。

**5. 暫時不想收到某個告警**（例如正在處理、或本機叢集跑著舊映像）：在 Grafana 的 Alerting → Silences 選 Alertmanager 資料來源，新增 silence，或：

```console
$ $AM amtool silence add --alertmanager.url=http://localhost:9093 alertname=SlotDemoServiceDown --duration=2h --comment="old images"
$ $AM amtool silence query --alertmanager.url=http://localhost:9093
```

silence 存在 Alertmanager 的 pod 裡，pod 重建就沒了。

## 儀表板的查詢（PromQL）

### 有哪些指標

每個服務透過 go-framework 的 `metrics` 套件提供下列指標，Prometheus 抓取時會加上 `namespace`、`job`（服務名稱）、`pod` 等 label。完整說明在 go-framework 的 `metrics/README.md`。

| 指標 | 類型 | label | 意義 |
|---|---|---|---|
| `http_requests_total` | counter | `method`, `route`, `code` | 處理完的 HTTP 請求數 |
| `http_requests_started_total` | counter | `method`, `route` | 開始處理的請求數 |
| `http_request_duration_seconds` | histogram | `method`, `route` | 處理時間 |
| `http_request_size_bytes`、`http_response_size_bytes` | histogram | `method`, `route` | 請求與回應 body 的大小 |
| `grpc_server_handled_total` | counter | `grpc_type`, `grpc_service`, `grpc_method`, `grpc_code` | 服務收到、處理完的 gRPC 呼叫 |
| `grpc_server_handling_seconds` | histogram | `grpc_type`, `grpc_service`, `grpc_method` | 處理時間 |
| `grpc_client_handled_total`、`grpc_client_handling_seconds` | counter、histogram | 同上 | 服務**發出**的 gRPC 呼叫（admin、payment 呼叫 platform 等） |
| `go_*`、`process_*` | 各種 | | Go runtime 與程序：goroutine、記憶體、GC、CPU |
| `up` | gauge | | Prometheus 自己產生：上次抓取成功是 1，失敗是 0 |
| `kube_*` | 各種 | | kube-state-metrics：pod 重啟次數、Job 狀態等 |

`route` 是 gin 的路由樣式（例如 `/api/admin/v1/members/:id`），不是實際的網址，所以不會因為每個 ID 都多一條 series。在 Grafana 的 Explore 選 Prometheus 資料來源，輸入指標名稱的開頭（例如 `http_`）會自動補完；`count by (__name__) ({namespace="slot-demo"})` 列出所有指標。

### 基本寫法

**選取 series。** `{}` 裡是 label 條件：`=` 相等、`!=` 不等、`=~` 符合正規表示式、`!~` 不符合。正規表示式要完全符合整個值。

```promql
http_requests_total{namespace="slot-demo", job="platform", code=~"5.."}
```

**counter 要先 `rate()`。** counter 只會增加（程序重啟時歸零），直接畫出來只是一條往上的線。`rate(x[5m])` 是過去 5 分鐘每秒的平均增加量，會自動處理歸零；`increase(x[1h])` 是那段時間的總增量。

```promql
rate(http_requests_total{namespace="slot-demo"}[5m])        # 每條 series 每秒幾個請求
```

**用 `sum by` 合併。** 每個 pod、每個狀態碼都是一條 series，通常要依關心的維度加總，`by` 裡的 label 會保留，其餘的合併掉：

```promql
sum by (job) (rate(http_requests_total{namespace="slot-demo"}[5m]))          # 每個服務的 QPS
sum by (job, route) (rate(http_requests_total{namespace="slot-demo"}[5m]))   # 每個服務每條路由
```

先 `rate` 再 `sum`，順序不能反：先加總的話，某個 pod 重啟歸零會被當成大量減少。

**比例。** 兩個查詢相除，兩邊的 `by` 要一樣，Prometheus 依相同的 label 配對：

```promql
sum by (job) (rate(http_requests_total{namespace="slot-demo", code=~"5.."}[5m]))
  /
sum by (job) (rate(http_requests_total{namespace="slot-demo"}[5m]))
```

沒有任何 5xx 的服務，分子沒有 series，相除後那個服務就不見了。要它顯示成 0，分子補上 `or 分母 * 0`（Services 儀表板的「HTTP 5xx ratio」就是這樣寫的）。

**分位數（延遲）。** histogram 存的是 `_bucket` series，每個 bucket 的 `le` label 是上限。先對 bucket `rate`，依 `le`（一定要保留）與想要的維度加總，再交給 `histogram_quantile`：

```promql
histogram_quantile(0.95,
  sum by (job, le) (rate(http_request_duration_seconds_bucket{namespace="slot-demo"}[5m])))
```

結果是估計值：落在某個 bucket 內的位置用線性內插，精度取決於 bucket 的切法。平均值用 `_sum` 除以 `_count`：

```promql
sum by (job) (rate(http_request_duration_seconds_sum{namespace="slot-demo"}[5m]))
  / sum by (job) (rate(http_request_duration_seconds_count{namespace="slot-demo"}[5m]))
```

**處理中的請求數。** 開始的減去完成的：

```promql
sum by (job) (http_requests_started_total{namespace="slot-demo"}) - sum by (job) (http_requests_total{namespace="slot-demo"})
```

### 在 Grafana 裡

儀表板的查詢和上面一樣，只是有幾個 Grafana 的變數：

| 變數 | 意義 |
|---|---|
| `$__rate_interval` | rate 的視窗。Grafana 依畫面的時間範圍與抓取間隔自動挑選，至少是抓取間隔的 4 倍。儀表板裡一律用它，不要寫死 `[5m]` |
| `$__range` | 整個時間範圍的長度。表格要「這段時間的總量」時用，例如 `increase(x[$__range])` |
| `$service`、`$caller`、`$grpc_service` | 儀表板頂端的下拉選單（Dashboard settings → Variables 定義），可以多選，所以用 `=~` 比對：`job=~"$service"` |
| `${datasource}` | 資料來源的變數。面板一律用它，不要寫死某個資料來源的 uid |

下拉選單的選項本身也是查詢：`label_values(http_requests_total{namespace="slot-demo"}, job)` 列出有這個指標的所有 `job`。

面板的 Legend 填 `{{job}} {{route}}` 這種樣板，圖例就會顯示 label 的值。單位在 Standard options → Unit 設定（`reqps`、`s`、`percentunit`、`bytes`），延遲與比例才會正確顯示。

### 常用查詢

| 想看 | 查詢 |
|---|---|
| 每個服務的 QPS | `sum by (job) (rate(http_requests_total{namespace="slot-demo"}[$__rate_interval]))` |
| 每條路由的 5xx | `sum by (job, method, route) (rate(http_requests_total{namespace="slot-demo", code=~"5.."}[$__rate_interval])) > 0` |
| 每條路由的 p99 延遲 | `histogram_quantile(0.99, sum by (job, route, le) (rate(http_request_duration_seconds_bucket{namespace="slot-demo"}[$__rate_interval])))` |
| 一小時內每個狀態碼的總數 | `sum by (code) (increase(http_requests_total{namespace="slot-demo"}[1h]))` |
| 呼叫 platform 錢包的錯誤（結果未知） | `sum by (job, grpc_method, grpc_code) (rate(grpc_client_handled_total{namespace="slot-demo", grpc_service="slotdemo.platform.v1.WalletService", grpc_code!~"OK\|InvalidArgument\|OutOfRange\|Unauthenticated\|PermissionDenied\|NotFound\|AlreadyExists\|FailedPrecondition\|Aborted\|ResourceExhausted\|Unimplemented"}[$__rate_interval])) > 0` |
| 每個 pod 的記憶體 | `process_resident_memory_bytes{namespace="slot-demo"}` |
| 每個 pod 的 CPU（核心數） | `rate(process_cpu_seconds_total{namespace="slot-demo"}[$__rate_interval])` |
| 一小時內的容器重啟 | `sum by (pod) (increase(kube_pod_container_status_restarts_total{namespace="slot-demo"}[1h]))` |
| 抓不到的 pod | `up{namespace="slot-demo"} == 0` |

（表格裡的 `\|` 是 Markdown 的跳脫，複製時寫成 `|`。）查詢結尾的 `> 0` 會濾掉值為 0 的 series，只畫出真的有錯誤的那些。

## 日誌與 LogQL

### 在哪裡看

- **Slot demo / Logs 儀表板。** 上方選 App、Level，在 Search 輸入要找的文字（正規表示式，不分大小寫）。上半部是依 app 的行數與錯誤、警告的數量，下半部是日誌本身，最新的在上面；點一行可以展開它的 label 與 JSON 欄位。在 Services 儀表板右上角按 **Logs**，會帶著相同的時間範圍與服務過來。
- **Explore。** Grafana 左側選單的 Explore，資料來源選 `Loki`，可以寫任意的 LogQL。Builder 模式可以用選的組出查詢，Code 模式直接寫。

### label 與欄位

每一行日誌有這些 label（Alloy 加上的）：

| label | 例子 | 說明 |
|---|---|---|
| `namespace` | `slot-demo` | pod 的 namespace。Alloy 收集所有 namespace，所以查詢一律從它開始 |
| `app` | `platform`、`mysql`、`admin-web` | pod 的 `app.kubernetes.io/name`，沒有就用 `app` label。slot-demo 的服務和 Prometheus 的 `job` 相同 |
| `pod`、`container` | `platform-75bc476fdb-z6qgp`、`platform` | |
| `stream` | `stderr`、`stdout` | 服務的 zap 日誌寫在 stderr |
| `service_name` | `platform` | Loki 自己從 `app` 推得 |

另外，Loki 為每一行判斷等級，存在 `detected_level`（`error`、`warn`、`info`、`debug`、`fatal`，判斷不出來的是 `unknown`）。它不是 label，而是附在每一行上的 metadata，可以用 `| detected_level="error"` 篩選。

服務的日誌是 zap 的 JSON。每個 HTTP 請求一行，例如：

```json
{"level":"info","ts":1797998422.68,"caller":"zap@v1.1.7/zap.go:125","msg":"/api/platform/v1/announcements","status":404,"method":"GET","path":"/api/platform/v1/announcements","query":"","ip":"127.0.0.1","user-agent":"curl/8.6.0","latency":0.000000939,"time":"2026-12-23T04:00:22Z","request_id":"ad0613ed-fa67-439a-91c2-671c96ba14cb"}
```

`status`、`method`、`path`、`latency`（秒）、`request_id` 這些欄位不是 label，要用 `| json` 在查詢時取出。

### 基本寫法

LogQL 的查詢由左到右：先用 label 選出 stream，再一段一段過濾、解析。

**1. 選 stream（一定要有）。** 和 PromQL 一樣的 `{}`，條件越精確越快：

```logql
{namespace="slot-demo", app="platform"}
{namespace="slot-demo", app=~"auth|platform"}
```

**2. 用文字過濾。** `|=` 包含、`!=` 不包含、`|~` 符合正規表示式、`!~` 不符合。這是最快的過濾方式，先用它縮小範圍：

```logql
{namespace="slot-demo"} |= "ad0613ed-fa67-439a-91c2-671c96ba14cb"
{namespace="slot-demo", app="payment"} |~ "(?i)timeout|deadline"
{namespace="slot-demo", app="platform"} != "/readyz"
```

**3. 解析 JSON，用欄位過濾。** `| json` 把 JSON 的每個欄位變成可以篩選的 label（`user-agent` 這類名稱裡的 `-` 會變成 `_`）。數字可以比大小：

```logql
{namespace="slot-demo", app="platform"} | json | status >= 400
{namespace="slot-demo"} | json | level="error"
{namespace="slot-demo"} | detected_level=~"error|fatal"
```

**4. 改寫顯示的內容。** `line_format` 用欄位組出新的一行，讀起來比整段 JSON 清楚：

```logql
{namespace="slot-demo", app="platform"} | json | path=~"/api/platform/.*"
  | line_format "{{.status}} {{.method}} {{.path}} {{.latency}}s"
```

```
404 GET /api/platform/v1/announcements 0.000000939s
```

### 從日誌算出數字

把日誌查詢包進函式，就得到和 PromQL 一樣的時間序列，可以畫圖或寫告警：

| 函式 | 意義 |
|---|---|
| `count_over_time({…}[5m])` | 每 5 分鐘有幾行 |
| `rate({…}[5m])` | 每秒幾行 |
| `sum by (label) (…)` | 依 label 加總，和 PromQL 相同 |
| `quantile_over_time(0.99, {…} \| json \| unwrap latency [5m]) by (app)` | 用某個數字欄位算分位數 |

```logql
sum by (app) (count_over_time({namespace="slot-demo"} | detected_level=~"error|fatal" [1h]))
sum by (status) (count_over_time({namespace="slot-demo", app="platform"} | json | __error__="" | status != "" [30m]))
topk(3, sum by (app) (rate({namespace="slot-demo"}[5m])))
```

`| json` 遇到不是 JSON 的行（例如程式崩潰時的 Go stack trace）會加上 `__error__` label。只看日誌時沒有影響；但算數字時，有錯誤的行會讓整個查詢失敗，所以要加 `| __error__=""` 濾掉。

指標（請求數、錯誤率、延遲）已經由 Prometheus 統計，比從日誌算更便宜也更準。從日誌算數字，適合 Prometheus 沒有的東西，例如某段錯誤訊息出現幾次。

### 常用查詢

| 想看 | 查詢 |
|---|---|
| 一個服務的所有日誌 | `{namespace="slot-demo", app="platform"}` |
| slot-demo 的錯誤 | `{namespace="slot-demo"} \| detected_level=~"error\|fatal"` |
| 一個請求在服務裡的所有日誌 | `{namespace="slot-demo"} \|= "<request_id>"` |
| 回應 5xx 的請求 | `{namespace="slot-demo"} \| json \| status >= 500` |
| 慢的請求（超過 1 秒） | `{namespace="slot-demo"} \| json \| latency > 1` |
| 某個玩家的動作 | `{namespace="slot-demo"} \|= "<user_id>"` |
| 某個 pod 重啟前的日誌 | `{namespace="slot-demo", pod="<pod 名稱>"}`，時間範圍選它重啟之前 |
| 資料庫的日誌 | `{namespace="slot-demo", app="mysql"}` |

（表格裡的 `\|` 是 Markdown 的跳脫，複製時寫成 `|`。）

**追一個請求。** 前端與 API 的回應都帶有 `X-Request-Id` header。拿到它，用 `|= "<request_id>"` 就能找到這個請求在服務裡的所有日誌，包括它記下的錯誤。這個 id 只在同一個服務裡；這個請求的日誌也帶有 `trace_id`，旁邊的 **Open the trace** 可以追到它呼叫的每個服務（[下一節](#trace-與-traceql)）。

**pod 已經不在了也查得到。** `kubectl logs` 只能看還存在的 pod（加 `--previous` 可以看上一次重啟前的）；Loki 保留 72 小時內所有 pod 的日誌，包括已經被刪掉、被取代的 pod，以及跑完的 Job。

### 小技巧

- **先用 label 和文字縮小範圍，再 `| json`。** Loki 要先把選到的每一行讀出來才能解析，`{namespace="slot-demo"} | json | status >= 500` 在長時間範圍會很慢；加上 `app="platform"` 或 `|= "\"status\":5"` 就快得多。
- **時間範圍不要開太大。** 日誌的量遠大於指標，查一週和查一小時的成本差很多。
- **不分大小寫的搜尋**用 `|~ "(?i)…"`。儀表板的 Search 已經這樣寫好。
- **在儀表板裡用 Loki。** 面板的資料來源用變數（Logs 儀表板是 `${loki}`），計數的視窗用 `[$__auto]`，Grafana 會依時間範圍挑選。新增儀表板的步驟和 Prometheus 的一樣（[下一節](#新增或修改儀表板)）。

## Trace 與 TraceQL

一條 trace 是一個請求走過各服務的路徑：每一步（請求本身、它發出的每次呼叫、每條 SQL、它發布的每則訊息以及訊息的處理）各有一個 span，分布在它到過的每個服務，全部共用這條 trace 的 id。日誌說明每個服務做了什麼；trace 則顯示先後順序、每一步花了多久、哪一步失敗。

### 去哪裡看

- **Slot demo / Traces 儀表板。** 在上方選服務與最短耗時。Latest traces、Failed traces 與 Spins 依時間由新到舊列出 trace：它的 root span（trace 起點）、所屬服務與整條 trace 的耗時。點 trace id 開啟該 trace。Services 與 Logs 儀表板右上角的 **Traces** 會帶著相同的時間範圍與服務來到這裡。
- **Explore。** 在 Explore 選資料來源 `Tempo`：**Search** 用選單組出查詢（服務、span 名稱、耗時、狀態），**TraceQL** 用來自己寫；在 **TraceQL** 輸入 trace id 就會開啟那條 trace。
- **從一行日誌。** 在 Loki 中，帶有 `trace_id` 的日誌下方有 **Open the trace**。

trace 結束約一分鐘後才搜尋得到：Tempo 要等一段時間沒有新的 span，才知道這條 trace 完整了。用 id 開啟則立刻看得到。

### 經過 Collector

服務不直接送到 Tempo，而是送到 OpenTelemetry Collector。Collector 會加上送出者 pod 的 Kubernetes 資訊（span 的 Resource 裡的 `k8s.deployment.name`、`k8s.node.name` 等）、把 span 分批，再轉給 Tempo；Tempo 暫時連不到時會重試。途中它會統計這些 span：

- **服務拓樸。** Explore → `Tempo` → **Service Graph**：誰呼叫誰，每條邊標示每秒呼叫數與錯誤率，MySQL、Redis 與 NATS 也是節點。節點的選單可以開啟它的 trace 或 span 指標。
- **從 span 到它的指標。** span 的選單有 **Request rate**、**Error rate** 與 **p95 duration**：它所屬服務的每個 span 名稱各一條線（`tracesToMetrics`），前後各五分鐘。
- **Exemplar。** 在 Explore 選 Prometheus，在 Options 打開 **Exemplars**：`traces_spanmetrics_duration_seconds_bucket` 圖上的點就是 trace，**Open the trace** 會開啟它。
- **dashboard「Slot demo / OpenTelemetry Collector」。** 依 span 算出的各服務請求數、錯誤率與 p95 耗時、服務之間的呼叫、最慢的 span；以及 Collector 自己的健康狀況：接收與拒收、送出與失敗的 span，送往 Tempo 的佇列滿了多少，它的記憶體與 CPU。

```promql
# 每秒的 server span，依服務
sum by (service_name) (rate(traces_spanmetrics_calls_total{span_kind="SPAN_KIND_SERVER"}[5m]))
# 某個路由的 server span p95
histogram_quantile(0.95, sum by (le) (rate(traces_spanmetrics_duration_seconds_bucket{span_kind="SPAN_KIND_SERVER", http_route="/api/game/v1/sessions"}[5m])))
# 服務之間的呼叫
sum by (client, server) (rate(traces_service_graph_request_total[5m]))
# Collector：收進來的，以及送往 Tempo 的
sum(rate(otelcol_receiver_accepted_spans[5m]))
sum by (exporter) (rate(otelcol_exporter_sent_spans[5m]))
```

span 指標只統計服務有記錄的 span，所以取樣比例小於 1 時，數量會比實際請求少；服務自己的 `http_requests_total` 則每個請求都算。

### 看懂一條 trace

trace 畫面是一條時間軸：每列一個 span，縮排在開始它的 span 底下，長條的長度就是耗時。以一次 spin 為例：

```
game      realtime SpinRequest                                    48ms
game        sql.conn.begin_tx, sql.stmt.exec, sql.tx.commit         2ms
game        POST /api/platform/v1/provider/rounds/debit            14ms
platform      POST /api/platform/v1/provider/rounds/debit          12ms
platform        sql.conn.begin_tx, sql.stmt.exec ×3, sql.tx.commit  8ms
game        POST /api/platform/v1/provider/rounds/credit           11ms
platform      POST /api/platform/v1/provider/rounds/credit          9ms
platform  send platform.round.closed                                3ms   （稍後，由 outbox 發出）
admin       process platform.round.closed                           4ms
admin         它的 Redis 指令                                       1ms
```

- **span 的細節。** 點一列：可以看到它的 attribute（`http.route`、`http.response.status_code`、`db.query.text`（值以 `?` 表示）、`rpc.method`、`messaging.destination.name` …）、resource（`service.name`、`k8s.pod.name`、`service.version`）與 event，例如失敗的 span 記下的錯誤。
- **失敗的 span** 會標成紅色。拒絕（4xx、`NotFound`、餘額不足）是正常的回應，不是失敗：服務端的 span 不會是紅色；但 OpenTelemetry 在呼叫端把所有非 OK 的回應都標成錯誤，所以呼叫端的 client span 會是紅色。
- **它的日誌。** span 的選單有 **Logs for this span**：它所屬服務帶有這條 trace id 的日誌，前後各一分鐘，在 Loki 中。
- **outbox 的空檔。** platform 在派彩的交易裡寫入 `round.closed`，outbox worker 在一秒內發布：`send platform.round.closed` 會在派彩結束後稍晚才開始，但仍在同一條 trace 裡。

### 哪些地方有 span

| Span | 種類 | 服務 | 名稱 |
|---|---|---|---|
| HTTP 請求 | server | 全部 | 它的路由：`GET /api/platform/v1/me` |
| gRPC 呼叫 | client、server | admin、payment（呼叫端）；auth、game、payment、platform（服務端） | `slotdemo.platform.v1.WalletService/Deposit` |
| 呼叫 platform 的 provider API | client | game | `POST /api/platform/v1/provider/rounds/debit`（platform 那端就是它的 HTTP 請求） |
| WebSocket 上的 spin | server | game | `realtime SpinRequest` |
| MySQL 語句，交易的 begin、commit、rollback | client | 全部 | `sql.stmt.exec`、`sql.stmt.query`、`sql.conn.begin_tx`、`sql.tx.commit` … |
| Redis 指令 | client | 全部 | `get`、`set`、`incrby` … |
| 發布 outbox 訊息 | producer | game、platform | `send platform.round.closed` |
| 處理該訊息 | consumer | admin | `process platform.round.closed` |

背景工作不會開始 trace：outbox worker 輪詢資料表、報表與 callback worker、上線狀態的 heartbeat。WebSocket 上的 ping 也不追蹤。

### 基本寫法

TraceQL 查詢在 `{}` 裡挑選 span；只要有一個 span 符合，那條 trace 就會被找到。

**1. 依服務與名稱。** `resource.` 是服務的 attribute，`span.` 是 span 自己的；`name`、`status`、`kind` 與 `duration` 是 span 的內建欄位：

```traceql
{resource.service.name = "platform"}
{name = "realtime SpinRequest"}
{resource.service.name = "game" && kind = server}
```

**2. 依結果與時間。** `status` 是 `error`、`ok` 或 `unset`；`duration` 帶單位比較：

```traceql
{status = error}
{name = "realtime SpinRequest" && duration > 200ms}
{span.http.response.status_code >= 500}
```

**3. 依 attribute。** span 帶的任何 attribute，可用 `=`、`!=`、`>`、`=~`（正規表示式）：

```traceql
{span.http.route = "/api/platform/v1/provider/rounds/debit"}
{span.db.system.name = "mysql" && duration > 50ms}
{span.rpc.method = "Deposit"}
{span.messaging.destination.name = "platform.round.closed"}
```

**4. span 之間的關係。** `>>` 是「底下有某個後代」，`>` 是「有某個子 span」，兩個 `{}` 之間的 `&&` 是「兩者都在這條 trace 裡」：

```traceql
{resource.service.name = "game"} >> {resource.service.name = "platform" && status = error}
{name = "realtime SpinRequest"} >> {span.db.system.name = "mysql" && duration > 20ms}
{resource.service.name = "payment"} && {resource.service.name = "platform"}
```

**5. 對一條 trace 的 span 做統計。** 在 `|` 之後，用聚合函式篩選整條 trace：

```traceql
{span.db.system.name = "mysql"} | count() > 20
{resource.service.name = "platform"} | avg(duration) > 30ms
```

### 常用 TraceQL

| 想看 | 查詢 |
|---|---|
| 失敗的 trace | `{status = error}` |
| 某個服務的慢請求 | `{resource.service.name = "platform" && kind = server && duration > 500ms}` |
| 慢的 spin | `{name = "realtime SpinRequest" && duration > 200ms}` |
| 呼叫 platform 失敗的 spin | `{name = "realtime SpinRequest"} >> {resource.service.name = "platform" && status = error}` |
| 慢 SQL | `{span.db.system.name = "mysql" && duration > 50ms}` |
| 某個路由的 trace | `{span.http.route = "/api/platform/v1/provider/rounds/debit"}` |
| 儲值（payment 到 platform） | `{span.rpc.method = "Deposit"}` |
| admin 計入的局 | `{name = "process platform.round.closed"}` |
| 一條 trace | 在 **TraceQL** 輸入它的 id |

**從玩家回報到 trace。** 用回應的 `X-Request-Id`，或時間與玩家，在 Loki 找到那個請求的日誌（`|= "<request_id>"`，見[追一個請求](#常用查詢-1)）；它上面的 **Open the trace** 就能看到完整路徑。

### 小技巧

- **指定服務與 span 名稱。** `{resource.service.name = "platform" && name = "…"}` 要讀的 block 比只寫 `{span.http.route = "…"}` 少得多。
- **時間範圍盡量短。** Tempo 一個 block 一個 block 地搜尋：一小時很快，三天就慢。
- **提早中斷的 trace。** 沒開 tracing 的服務（舊映像、`TRACING_ACTIVE` 未開）不記錄 span，也不傳遞 trace context：trace 停在呼叫它的那一步，它再往下呼叫的會各自開始新的 trace。
- **在儀表板用 Tempo。** 表格 panel 選資料來源 `${tempo}`、寫 TraceQL 就能列出 trace，和 Traces 儀表板一樣；`${service:regex}` 把多選變數轉成給 `=~` 用的正規表示式。

## 新增或修改儀表板

### 新增

1. **在 Grafana 上做。** Dashboards → New → New dashboard，加面板、寫查詢，調整到滿意。用 Dashboard settings → Variables 加上：
   - `datasource`：類型 Data source，Type 選 Prometheus。每個面板的資料來源選 `${datasource}`。
   - 需要的下拉選單，例如 `service`：類型 Query，查詢 `label_values(http_requests_total{namespace="slot-demo"}, job)`，打開 Multi-value 與 Include All。
2. **匯出 JSON。** 從 dashboard 右上角的 Export 選單匯出 JSON；不要選「給其他 Grafana 使用」（export externally）的選項，它會把資料來源換成 `${DS_…}` 輸入項。也可以用 API 取得（`-k`：staging 憑證不受信任）：

   ```console
   $ curl -sk -u admin:<密碼> https://grafana.<K8S_DOMAIN>/api/dashboards/uid/<uid> | jq '.dashboard' > dashboard.json
   ```
3. **整理 JSON。** 依照現有的兩個檔案：
   - `uid`：固定、看得懂的名稱，例如 `slot-demo-wallet`。Grafana 用它辨識 dashboard，連結也用它。
   - `title`：以 `Slot demo / ` 開頭。
   - `tags`：`["slot-demo"]`。
   - 刪掉 `id`（Grafana 資料庫的編號），`version` 設為 1。
4. **放進專案。** 存成 `deploy/monitoring/base/dashboards/<名稱>.json`，在 `kustomization.yaml` 的 `configMapGenerator` 加一項：

   ```yaml
   configMapGenerator:
     - name: dashboard-services
       files: [dashboards/services.json]
     - name: dashboard-internal-rpcs
       files: [dashboards/internal-rpcs.json]
     - name: dashboard-wallet              # 新的
       files: [dashboards/wallet.json]
   ```

   `generatorOptions` 會替每個 ConfigMap 加上 `grafana_dashboard: "1"`，不需要另外寫 label。
5. **套用。** `task k8s:apply:monitoring`（只想套用 `deploy/monitoring`，不升級 stack：`kubectl kustomize deploy/monitoring/overlays/local | kubectl apply -f -`）。幾秒後 Grafana 就有新的 dashboard。之後每次 `k8s:apply`、`k8s:upgrade` 都會帶上它，新的叢集也一樣。
6. **在 docs/08 的儀表板表格加一行**，說明它顯示什麼。

### 修改

從 ConfigMap 載入的 dashboard 在 Grafana 上**不能儲存**（stack 的設定是 `allowUiUpdates: false`，按 Save 會出現 `Cannot save provisioned dashboard`）。這是刻意的：專案的 JSON 檔才是唯一的來源，避免有人在 Grafana 上改了，下次部署又被覆蓋。修改的流程：

1. 在 Grafana 上直接改（可以改，只是不能存），或 Save as 存成一份副本再改。
2. 改好後照上面的步驟 2–3 匯出 JSON。從副本匯出的話，把 `uid` 與 `title` 改回原本的。
3. 覆蓋原本的 JSON 檔，套用，確認，再刪掉副本。

### 刪除

從 `kustomization.yaml` 拿掉、刪掉 JSON 檔還不夠：`kubectl apply` 不會刪除已經存在的物件，ConfigMap 會留在叢集上，dashboard 也還在。要手動刪除 ConfigMap，sidecar 看到它消失就會從 Grafana 移除：

```console
$ kubectl delete cm -n slot-demo dashboard-wallet
```

### 大小限制

`kubectl apply` 會把整個物件存進 `kubectl.kubernetes.io/last-applied-configuration` annotation，而 annotation 的上限是 256 KiB。現有的 dashboard 是 16 KB 與 34 KB，離上限很遠；若某個 dashboard 的 JSON 超過約 250 KB，套用會失敗（`metadata.annotations: Too long`），改用 `kubectl apply --server-side` 或拆成幾個 dashboard。

## 疑難排解

| 症狀 | 檢查 |
|---|---|
| 儀表板沒有資料 | 在 Grafana 的 Explore（Prometheus）查詢 `up{namespace="slot-demo"}`，每個 pod 是否為 1。0 表示 Prometheus 抓不到這個 pod，沒有 `/metrics` 的舊映像就是如此：發版後 `task k8s:upgrade`。完全沒有 series：確認 ServiceMonitor 存在（`kubectl get servicemonitor -n slot-demo`） |
| 整個 target 都沒出現 | `kubectl get servicemonitor -n slot-demo backend` 是否存在；Service 是否有 `app.kubernetes.io/name` label 與名為 `http` 的 port |
| 某個面板沒有資料，其他有 | 把面板的查詢貼到 Explore，一段一段拿掉條件，找出哪個 label 不符。變數選了 All 以外的值時，`job=~"$service"` 會只剩那些服務 |
| Grafana 找不到 dashboard | `kubectl get cm -n slot-demo -l grafana_dashboard=1` 有沒有它；`kubectl logs -n monitoring deploy/monitoring-grafana -c grafana-sc-dashboard` 看 sidecar 有沒有錯誤；JSON 是否有效（`jq . dashboard.json`） |
| 改了 dashboard 卻存不起來 | 正常，見[修改](#修改) |
| 告警規則沒有出現在 Grafana 的 Alerting → Alert rules | `kubectl get prometheusrule -n slot-demo`；`kubectl logs -n monitoring deploy/monitoring-kube-prometheus-operator` 找 slot-demo 的錯誤 |
| 告警是 firing，卻沒收到信 | Grafana 的 Alerting → Alert groups 選 Alertmanager 資料來源，有沒有它（沒有：檢查規則的 `namespace` label 是否被 `sum by` 合併掉了）；是否被 silence 或 inhibit（網頁上會標示）；`amtool config routes test` 確認路由；Mailpit 的 NetworkPolicy 是否允許 Alertmanager 連線 |
| 只收到 critical，沒收到 warning | 正常：同一路由或同一呼叫的 critical 觸發時，warning 被壓住 |
| Loki 裡沒有某個 pod 的日誌 | `kubectl get pods -n monitoring -l app.kubernetes.io/instance=alloy` 每個節點是否都有 Alloy 在跑；`kubectl logs -n monitoring ds/alloy -c alloy` 有沒有 `start tailing file` 這個 pod 的檔案、有沒有送出失敗的錯誤。Explore 的時間範圍是否涵蓋那段時間 |
| Alloy 的日誌有 `entry too far behind` | Loki 拒收比同一個 stream 最新的一行早一小時以上的行。Alloy 記錄讀取位置的檔案不見時（例如節點的 `/var/lib/alloy` 被清掉），它會從頭重讀所有檔案，舊的行就會被拒收；新的行照常收得到 |
| Explore 查詢失敗，說有 `__error__` | 算數字的查詢遇到不是 JSON 的行：在 `\| json` 後面加 `\| __error__=""` |
| 完全沒有 trace | ConfigMap `backend-env` 有 `TRACING_ACTIVE=true` 嗎？pod 是在設定之後才啟動的嗎（看 `kubectl get pods -n slot-demo` 的 AGE；映像裡沒有 shell 或 `env` 可以查）？服務啟動時有沒有記下 `tracing started`，或匯出時的 `opentelemetry` 警告？`tempo-0` 在跑嗎？10.4 以前的映像不會送 span |
| 沒有 trace，Collector 也沒收到 | `sum(rate(otelcol_receiver_accepted_spans[5m]))` 為 0：ConfigMap `backend-env` 的 `TRACING_ENDPOINT` 是 Collector 的位址（`otel-collector.monitoring.svc:4317`）嗎？pod 是在改了之後才啟動的嗎？pod 只在啟動時讀取：`task k8s:apply` 改到 `backend-env` 時會重啟服務，但手動改 ConfigMap 後要執行 `kubectl rollout restart -n slot-demo deployment -l app.kubernetes.io/part-of=slot-demo`。Collector 的 pod 就緒了嗎（`kubectl get pods -n monitoring -l app.kubernetes.io/instance=otel-collector`）？設定有錯時，它啟動時的日誌會寫出來 |
| Collector 收到 span，Tempo 卻沒有 | `otelcol_exporter_send_failed_spans` 持續增加、佇列越來越滿：`tempo-0` 在跑嗎？Tempo 的 NetworkPolicy 有讓 Collector 連進去嗎？`kubectl logs -n monitoring deploy/otel-collector` 會寫出匯出的錯誤 |
| 沒有 Service Graph，也沒有 span 指標 | Prometheus 有抓到 Collector 嗎（`up{job="otel-collector"}`，兩個 port 都要）？connector 每 15 秒輸出一次，而服務拓樸需要一次呼叫的 client 與 server 兩個 span |
| 新的 trace 搜尋不到 | trace 結束約一分鐘後 Tempo 才會列出；用 id 開啟則立刻看得到。把時間範圍放寬 |
| trace 停在某個服務 | 那個服務沒有送 span：舊映像，或那裡沒開 tracing。如果訊息是在 outbox 有 `headers` 欄位（migration `202612230000`）之前寫入的，consumer 的 trace 會在發布那一步斷掉 |
| `task k8s:alerts:test` 失敗 | 見[讀懂失敗訊息](#讀懂失敗訊息)。Git Bash 下 Docker 的路徑被改寫時，確認 task 有設 `MSYS_NO_PATHCONV=1` |
