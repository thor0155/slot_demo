# Monitoring guide: testing the alert rules, the dashboards, the logs, the traces

English | [繁體中文](monitoring-guide.zh-TW.md)

This guide is about using slot-demo's monitoring: what a deployment sets up, how a PrometheusRule's alerts are written and tested with promtool, how to check on the cluster that an alert really reaches its receiver, how to write a dashboard's queries and add or change a dashboard, how to search the logs with LogQL, and how to follow a request through the services with its trace (TraceQL). The design, and what each alert means, are in [08's Monitoring, Alerts, Logs and Traces](08-infrastructure.md#monitoring); this guide is the steps.

The commands and outputs here were run on the local cluster (kube-prometheus-stack 96.9.2, Prometheus and promtool v3.17.0, Alertmanager 0.35.1, Grafana 13.4.0, Loki 3.6.20, Alloy v1.23.0, Tempo 3.1.2).

## Contents

- [The pieces](#the-pieces)
- [What a deployment sets up](#what-a-deployment-sets-up)
- [PrometheusRule: the alert rules](#prometheusrule-the-alert-rules)
- [Testing the alerts with promtool](#testing-the-alerts-with-promtool)
- [Checking the alerts on the cluster](#checking-the-alerts-on-the-cluster)
- [Dashboard queries (PromQL)](#dashboard-queries-promql)
- [Logs and LogQL](#logs-and-logql)
- [Traces and TraceQL](#traces-and-traceql)
- [Adding or changing a dashboard](#adding-or-changing-a-dashboard)
- [Troubleshooting](#troubleshooting)

## The pieces

```mermaid
flowchart LR
    subgraph ns["namespace slot-demo"]
        SVC["auth, game, admin,<br/>payment, platform<br/>GET /metrics"]
        SM["ServiceMonitor<br/>backend"]
        PR["PrometheusRule<br/>slot-demo-alerts"]
        AC["AlertmanagerConfig<br/>slot-demo"]
        CM["ConfigMaps<br/>dashboard-*<br/>grafana_dashboard=1"]
        MP["Mailpit"]
        LOG[("each pod's<br/>log files")]
    end
    subgraph mon["namespace monitoring (kube-prometheus-stack, Loki, Alloy, Tempo, OpenTelemetry Collector)"]
        OP["Prometheus Operator"]
        P["Prometheus"]
        AM["Alertmanager"]
        SC["Grafana sidecar"]
        G["Grafana"]
        AL["Alloy<br/>(one per node)"]
        LK["Loki"]
        OC["OpenTelemetry Collector"]
        TP["Tempo"]
    end
    OP -->|"reads, turns into config"| SM & PR & AC
    P -->|"scrapes every 30s"| SVC
    P -->|"evaluates rules, sends alerts"| AM
    AM -->|"SMTP"| MP
    SC -->|"watches"| CM
    SC -->|"writes files"| G
    G -->|"PromQL"| P
    AL -->|"reads"| LOG
    AL -->|"sends"| LK
    G -->|"LogQL"| LK
    SVC -->|"spans (OTLP gRPC)"| OC
    OC -->|"spans (OTLP gRPC)"| TP
    P -->|"scrapes the span metrics"| OC
    G -->|"TraceQL"| TP
```

Arrows point from the caller to the called. The log files are on the node (`/var/log/pods`), not in a namespace; the drawing puts them in slot-demo as the output of its pods. The project's own settings are all in `deploy/monitoring`, as plain Kubernetes objects. The Prometheus Operator turns the ServiceMonitor, PrometheusRule and AlertmanagerConfig into Prometheus's and Alertmanager's config files, so their config is never edited directly.

| File | What it holds |
|---|---|
| `deploy/monitoring/base/service-monitor.yaml` | Which services' `/metrics` are scraped |
| `deploy/monitoring/base/alerts.yaml` | The alert rules (PrometheusRule) |
| `deploy/monitoring/base/alertmanager-config.yaml` | Who gets the alerts, how they are grouped, which alerts hold others back (AlertmanagerConfig) |
| `deploy/monitoring/base/dashboards/*.json` | The Grafana dashboards |
| `deploy/monitoring/base/kustomization.yaml` | Puts the files above together; the dashboards become ConfigMaps here |
| `deploy/monitoring/tests/alerts.test.yaml` | The promtool tests of the alert rules |
| `resources/helm/kube-prometheus-stack.yaml` | The stack's own settings (retention, resources, which namespaces' rules are read, Grafana's Loki and Tempo data sources and their links) |
| `resources/helm/loki.yaml` | Loki's settings (one process, 72 hours, its volume) |
| `resources/helm/alloy.yaml`, `resources/helm/alloy/config.alloy` | How Alloy runs, and how it reads the logs and which labels it adds |
| `resources/helm/tempo.yaml`, `resources/helm/tempo/network-policy.yaml` | Tempo's settings (one process, 72 hours, its volume), and who reaches it |
| `resources/helm/otel-collector.yaml`, `resources/helm/otel-collector/network-policy.yaml` | The OpenTelemetry Collector's pipeline (OTLP in, Kubernetes metadata, batches, Tempo out; the span metrics and service graph for Prometheus), and who reaches it |

## What a deployment sets up

The last step of `task k8s:apply` (and of `task k8s:upgrade` after a release) is `task k8s:apply:monitoring`. It does two things:

1. Installs or upgrades kube-prometheus-stack, Loki, Alloy, Tempo and the OpenTelemetry Collector in the `monitoring` namespace with Helm (only an upgrade once they are there).
2. Builds `deploy/monitoring/overlays/local` with kustomize and applies it with `kubectl apply`.

Once applied, the following appear with nothing more to do:

| What | How |
|---|---|
| Prometheus scrapes the services | The Operator reads the ServiceMonitor `backend` and adds it to Prometheus's scrape config |
| The alert rules are evaluated | The Operator reads the PrometheusRule, writes it as a Prometheus rule file and has Prometheus reload. The stack's `ruleSelectorNilUsesHelmValues: false` makes it read every namespace's rules, not only those labelled with its Helm release |
| Alerts are mailed to Mailpit | The Operator merges the AlertmanagerConfig into Alertmanager's config and adds a `namespace="slot-demo"` matcher to it, so only this namespace's alerts take this route |
| Grafana has slot-demo's dashboards | See below |
| Every pod's logs reach Loki | Alloy reads the pods' log files on each node and sends them to Loki; Grafana has the data source `Loki` |
| The services' traces reach Tempo | The services send their spans to the OpenTelemetry Collector (`TRACING_ACTIVE` and `TRACING_ENDPOINT` in the apps' `backend-env`), which sends them on to Tempo; Grafana has the data source `Tempo`, linked with `Loki` both ways |
| Metrics from the spans | The collector's `spanmetrics` and `servicegraph` connectors count the spans it passes on; Prometheus scrapes them (a ServiceMonitor in the chart) with their exemplars. They feed Explore's Service Graph and the dashboard Slot demo / OpenTelemetry Collector |

**How the dashboards load.** The `configMapGenerator` of `kustomization.yaml` makes a ConfigMap of each JSON file (`dashboard-services`, for one) and labels it `grafana_dashboard: "1"`. The Grafana pod has a sidecar container, `grafana-sc-dashboard`, that watches the ConfigMaps with this label in **every namespace**, writes their contents as files under `/tmp/dashboards/` and tells Grafana to reload. Grafana loads them as provisioned dashboards, in the General folder. It takes a few seconds, with no restart of Grafana.

**Opening them.** Grafana is the way in to the monitoring: Prometheus and Alertmanager are its data sources, with no address of their own.

| Command | URL | For |
|---|---|---|
| `task k8s:grafana` | https://grafana.<K8S_DOMAIN> | The dashboards; Explore for metrics (Prometheus: `up` shows the scrape targets), logs and traces; Alerting for Prometheus's rules and alerts, and Alertmanager's alerts and silences. The command prints the address and `admin`'s password. Through the Gateway, behind the admin site's allowlist: the hosts file needs `grafana.<K8S_DOMAIN>` (`task k8s:hosts`) |
| `task k8s:mailpit` | http://localhost:8026 | The alert mails, and the services' mails. Forwarded to localhost until Ctrl+C |

**Checking the deployment.**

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

Searching Grafana's Dashboards page for the tag `slot-demo` shows "Slot demo / Services", "Slot demo / Internal RPCs", "Slot demo / Logs", "Slot demo / Traces" and "Slot demo / OpenTelemetry Collector". In Grafana's Explore, with the Prometheus data source, `up{namespace="slot-demo"}` is 1 for every pod of `serviceMonitor/slot-demo/backend`.

> The services have `/metrics` from the images of 10.1 on. An older image's target is DOWN (404), `SlotDemoServiceDown` keeps firing, and the dashboards have no data. `task k8s:upgrade` after a release brings the new images.

## PrometheusRule: the alert rules

### Its parts

A PrometheusRule is a custom resource of the Prometheus Operator whose `spec` is Prometheus's own rule-file format. The shortest rule of `alerts.yaml`:

```yaml
apiVersion: monitoring.coreos.com/v1
kind: PrometheusRule
metadata:
  name: slot-demo-alerts
spec:
  groups:
    - name: slot-demo.services          # a group's rules are evaluated in order, at the same time
      rules:
        - alert: SlotDemoServiceDown    # the alert's name
          expr: up{namespace="slot-demo", job=~"auth|game|admin|payment|platform"} == 0
          for: 2m                       # true for 2 minutes in a row before it fires
          labels:
            severity: critical          # added to the alert; Alertmanager routes by it
          annotations:                  # text for people, with templates
            summary: "{{ $labels.job }}: {{ $labels.pod }} does not answer /metrics"
            description: "Prometheus has not scraped {{ $labels.pod }} for 2 minutes: ..."
```

| Field | Meaning |
|---|---|
| `expr` | A PromQL query. **Each series of its result is one alert**, whose labels are the series' labels. No result, no alert |
| `for` | How long the condition must hold before the alert fires. Without it, the first evaluation that holds fires it |
| `labels` | Labels added to the alert. This project uses `severity: warning` or `critical` |
| `annotations` | `summary` (a one-line title) and `description` (what it means and what to do). `{{ $labels.xxx }}` is a label of the alert, `{{ $value }}` the query's value, formatted with `humanize`, `humanizePercentage` or `humanizeDuration` |

### An alert's states

Prometheus evaluates the rules every 30 seconds (the stack's default `evaluationInterval`, the same as the scrape interval; the tests use a minute, see the next section). Each series is in one of three states:

```
inactive ──condition holds──▶ pending ──held for `for`──▶ firing ──condition fails──▶ inactive
                                │                                 (Alertmanager mails "resolved")
                                └──fails before──▶ inactive (no mail)
```

Only `firing` alerts are sent to Alertmanager. Grafana's Alerting → Alert rules shows each rule's state (the Prometheus data source's rules); so does the built-in series `ALERTS`, whose `alertstate` label is `pending` or `firing`.

### This project's conventions

- **Keep the `namespace` label.** Aggregate with `sum by (namespace, …)`. Alertmanager sends an alert to slot-demo's route by this label; without it, no one gets the alert.
- **A critical alert is `<name>Critical`.** The stack's inhibition lets a critical alert hold back every warning of the **same name** in the namespace, so the two have different names, and `alertmanager-config.yaml` holds the warning back for the same route or call only (why: [08's Alerts](08-infrastructure.md#alerts)). Adding such a pair, add its inhibit rule to `alertmanager-config.yaml`.
- **gRPC refusals are not errors, nor is a 4xx.** The errors are 5xx, and any gRPC code but `OK` and the refusals. The refusals' list is the dashboards' too: `OK|InvalidArgument|OutOfRange|Unauthenticated|PermissionDenied|NotFound|AlreadyExists|FailedPrecondition|Aborted|ResourceExhausted|Unimplemented`.
- **Every alert has a test.** See the next section.

### Checks when it is applied

kube-prometheus-stack installs the Operator's admission webhook: `kubectl apply` refuses a PrometheusRule whose PromQL does not parse:

```console
$ kubectl apply --dry-run=server -f bad-rule.yaml
The  "prometheusrules" is invalid: : 5:11: group "x", rule 1, "Bad": could not parse expression: 1:18: parse error: unclosed left parenthesis
```

It checks the syntax only, not whether the query means what it should; that takes promtool's tests.

## Testing the alerts with promtool

### Why

A wrong alert is hard to spot on a cluster: an alert whose condition is wrong does not fire, which looks the same as everything being fine, until the day it should have. promtool, which comes with Prometheus, feeds the rules **made-up series** and checks, at the times you name, which alerts fire, with which labels and text. No cluster is needed, and it takes seconds.

### Running them

```console
$ task k8s:alerts:test
docker run --rm -i mikefarah/yq:4 '.spec' - < base/alerts.yaml > tests/alerts.rules.yaml
docker run --rm -v ".../deploy/monitoring/tests:/tests" -w /tests --entrypoint promtool prom/prometheus:v3.17.0 test rules alerts.test.yaml
Unit Testing:  alerts.test.yaml
  SUCCESS
```

Only Docker is needed. promtool reads plain rule files, not a PrometheusRule, so the task first takes its `.spec` out with yq into `tests/alerts.rules.yaml` (ignored by git; never commit it) and hands that to promtool. On a PR that changes `deploy/monitoring/**`, CI's `alerts` job does the same.

To check the syntax only, without the tests:

```console
$ docker run --rm -v "$PWD/deploy/monitoring/tests:/t" -w /t --entrypoint promtool prom/prometheus:v3.17.0 check rules alerts.rules.yaml
Checking alerts.rules.yaml
  SUCCESS: 11 rules found
```

### The test file

```yaml
rule_files: [alerts.rules.yaml]   # the rules under test (relative to the test file)
evaluation_interval: 1m           # how often the rules are evaluated

tests:
  - interval: 1m                  # the time between the values of input_series
    input_series:                 # the made-up series
      - series: 'up{namespace="slot-demo", job="auth", pod="auth-1"}'
        values: "1 1 0 0 0 0"     # the values at t=0m, 1m, 2m, ...
    alert_rule_test:              # what an alert looks like at a time
      - eval_time: 3m
        alertname: SlotDemoServiceDown
        exp_alerts: []            # not firing yet (for: 2m has not passed)
      - eval_time: 4m
        alertname: SlotDemoServiceDown
        exp_alerts:
          - exp_labels: { severity: critical, namespace: slot-demo, job: auth, pod: auth-1 }
            exp_annotations:
              summary: "auth: auth-1 does not answer /metrics"
              description: "Prometheus has not scraped auth-1 for 2 minutes: the pod is down, not ready to serve, or its image has no /metrics."
    promql_expr_test:             # what a query returns at a time (optional)
      - expr: up == 0
        eval_time: 2m
        exp_samples:
          - labels: 'up{namespace="slot-demo", job="auth", pod="auth-1"}'
            value: 0
```

Each item of `tests` stands alone: it has its own series, and its time starts at 0.

**Writing `values`** (with `interval: 1m`, the first value at t=0):

| Written | Becomes | For |
|---|---|---|
| `1 2 3` | 1, 2, 3 | One by one |
| `5x3` | 5, 5, 5, 5 | A value that stays (3+1 values) |
| `1+2x3` | 1, 3, 5, 7 | A counter growing evenly (start + step × steps) |
| `10-1x3` | 10, 9, 8, 7 | Going down evenly |
| `_` | no value | Not scraped at that moment (the target is down, the series does not exist yet) |
| `_x3` | 3 missing values | A gap |
| `stale` | a staleness marker | The series is gone (its pod was removed) |

They mix: `"_ _ 1 1 1+10x20"` is missing for 2 minutes, appears at minute 2 at 1, and grows by 10 a minute from then on.

**How `alert_rule_test` compares:**

- `exp_alerts` is the `firing` alerts only, not the `pending` ones; `[]` is no alert firing at that time.
- `exp_labels` lists **every** label of the alert (but `alertname`): one more or one fewer fails. An alert's labels are those of the `expr` result plus the rule's `labels`.
- `exp_annotations` must match too, with the templates filled in. Leave it out to skip the text.
- Several alerts at one time are all listed, in any order.

**`promql_expr_test`** checks what any query returns, which is how to check a step in between (a ratio, a quantile). Its `exp_samples` values must be **exactly equal**, so a floating-point error fails too (see the pitfalls below).

### Example: adding an alert

Say an alert is wanted when more than a fifth of the logins fail. The steps:

**1. Write the rule in `alerts.yaml`.**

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

**2. Write its test in `alerts.test.yaml`.** Think of the story first: 5 logins succeed every minute; from minute 5, 5 fail every minute too, half of them. Test both sides, not yet and now:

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

The failures' counter is written as a real one is: missing for t=0 to 4m (`_x5`), then appearing at t=5m with its first 5 failures already counted (`5+5x14`), as the [pitfalls](#pitfalls) say. `rate()` cannot see those first 5, so the ratio holds from t=6m: the alert is pending from 6m and firing 5 minutes later, at 11m.

**3. Run `task k8s:alerts:test`.**

**4. Break it once on purpose, to see that the test catches it.** Make the threshold `> 0.6`, say: the test must fail. A test that always passes protects nothing.

**5. If the rule has a critical counterpart, add its inhibit rule to `alertmanager-config.yaml`.** Then apply (`task k8s:apply:monitoring`) and check it on the cluster ([next section](#checking-the-alerts-on-the-cluster)).

### Reading a failure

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

`exp` is what the test expects, `got` what happened. `got:[]` is no alert firing then: the condition does not hold, or the alert is still pending. Not sure when an alert fires? Query `ALERTS` in a `promql_expr_test` that expects nothing, so that it fails and prints the state at that time:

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

Then delete it.

### Pitfalls

- **A real counter does not start at 0.** A series with `code="500"` appears with its first error, already at 1. `increase()` needs two points to see an increase, so it misses that first one. Write the test data as it really is, `"_ _ 1 1 …"`, not `"0 0 1 …"`: otherwise the test passes and production misses the error. This is why `SlotDemoMoneyPathErrors` has its part about new series.
- **`for` counts from the first evaluation at which the condition holds,** not from when the data starts to change; check with `ALERTS` as above.
- **Floating point.** `rate()` often gives 0.39999999999999997, not 0.4, and `exp_samples` fails. Pick inputs that give round numbers (as many failures as successes gives 0.5), or wrap the query in `round(…, 0.01)`. An annotation's `humanizePercentage` rounds, so it suffers less.
- **Labels must match exactly.** A rule aggregating with `sum by (namespace, job)` gives alerts with those two labels and `severity` only; `exp_labels` with a `pod` as well fails.
- **A rate window needs enough points.** `rate(x[5m])` has no two points between t=0 and 1m, so no value. Check a few minutes after the data starts.
- **Do not commit `tests/alerts.rules.yaml`.** The task writes it again every time.

## Checking the alerts on the cluster

promtool shows that the rules' logic is right; on the cluster, check that the rules are loaded and that the alerts reach their receiver.

**1. The rules are loaded, without errors.** Grafana's Alerting → Alert rules lists, under the Prometheus data source, the groups `slot-demo.money`, `slot-demo.services` and `slot-demo.jobs`. Each rule shows whether it is normal, pending or firing, and an evaluation error marks its health as error.

**2. The query's value makes sense.** Take a rule's `expr` without its threshold (`> 0.05` and the like), run it in Grafana's Explore (the Prometheus data source), and see how far the real numbers are from the threshold.

**3. The routing is right.** The Alertmanager container has `amtool`, which says where an alert with given labels goes:

```console
$ export MSYS_NO_PATHCONV=1   # Git Bash only: leave /etc/... alone, not a Windows path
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

**4. The mail goes out.** No need to wait for trouble: send Alertmanager a made-up alert. `--end` resolves it two minutes later:

```console
$ $AM amtool alert add --alertmanager.url=http://localhost:9093 \
    SlotDemoGuideTest namespace=slot-demo severity=warning job=guide \
    --annotation=summary='"routing test"' --end=$(date -u -d '+2 min' +%Y-%m-%dT%H:%M:%SZ)
$ $AM amtool alert query --alertmanager.url=http://localhost:9093 alertname=SlotDemoGuideTest
Alertname          Starts At                Summary       State
SlotDemoGuideTest  2026-12-23 03:23:31 UTC  routing test  active
```

About 30 seconds later (the route's group wait), Mailpit (`task k8s:mailpit`) has a mail with the subject `[FIRING:1] SlotDemoGuideTest guide (slot-demo warning)`, and a `[RESOLVED]` one once it ends.

**5. To stop an alert for a while** (it is being dealt with, or the local cluster runs old images): in Grafana's Alerting → Silences, choose the Alertmanager data source and add a silence, or:

```console
$ $AM amtool silence add --alertmanager.url=http://localhost:9093 alertname=SlotDemoServiceDown --duration=2h --comment="old images"
$ $AM amtool silence query --alertmanager.url=http://localhost:9093
```

Silences live in Alertmanager's pod and are gone when it is recreated.

## Dashboard queries (PromQL)

### The metrics

Each service serves these metrics through go-framework's `metrics` package; Prometheus adds labels such as `namespace`, `job` (the service's name) and `pod` when it scrapes. go-framework's `metrics/README.md` has them in full.

| Metric | Type | Labels | Meaning |
|---|---|---|---|
| `http_requests_total` | counter | `method`, `route`, `code` | HTTP requests handled |
| `http_requests_started_total` | counter | `method`, `route` | Requests started |
| `http_request_duration_seconds` | histogram | `method`, `route` | Time to handle one |
| `http_request_size_bytes`, `http_response_size_bytes` | histogram | `method`, `route` | Size of the request's and the response's body |
| `grpc_server_handled_total` | counter | `grpc_type`, `grpc_service`, `grpc_method`, `grpc_code` | gRPC calls the service handled |
| `grpc_server_handling_seconds` | histogram | `grpc_type`, `grpc_service`, `grpc_method` | Time to handle one |
| `grpc_client_handled_total`, `grpc_client_handling_seconds` | counter, histogram | the same | gRPC calls the service **made** (admin and payment calling platform, …) |
| `go_*`, `process_*` | various | | The Go runtime and the process: goroutines, memory, GC, CPU |
| `up` | gauge | | Made by Prometheus: 1 if the last scrape worked, 0 if not |
| `kube_*` | various | | kube-state-metrics: pod restarts, Jobs' states, … |

`route` is gin's route pattern (`/api/admin/v1/members/:id`), not the URL, so each ID does not add a series. Grafana's Explore, with the Prometheus data source, completes metric names as you type (`http_`, say); `count by (__name__) ({namespace="slot-demo"})` lists every metric.

### The basics

**Selecting series.** Label conditions go in `{}`: `=` equal, `!=` not equal, `=~` matches a regular expression, `!~` does not. A regular expression must match the whole value.

```promql
http_requests_total{namespace="slot-demo", job="platform", code=~"5.."}
```

**A counter needs `rate()` first.** A counter only goes up (back to 0 when its process restarts); drawn as it is, it is a line going up. `rate(x[5m])` is the average increase per second over 5 minutes, and copes with the resets; `increase(x[1h])` is the total increase over the hour.

```promql
rate(http_requests_total{namespace="slot-demo"}[5m])        # requests per second, per series
```

**Merging with `sum by`.** Each pod and each status code is its own series, so add them up by what matters: the labels in `by` stay, the rest are merged:

```promql
sum by (job) (rate(http_requests_total{namespace="slot-demo"}[5m]))          # each service's requests per second
sum by (job, route) (rate(http_requests_total{namespace="slot-demo"}[5m]))   # each service's routes
```

`rate` first, then `sum`, never the other way: summing first takes a pod's restart to 0 for a large drop.

**Ratios.** Divide one query by another with the same `by`: Prometheus pairs the series by their labels:

```promql
sum by (job) (rate(http_requests_total{namespace="slot-demo", code=~"5.."}[5m]))
  /
sum by (job) (rate(http_requests_total{namespace="slot-demo"}[5m]))
```

A service with no 5xx at all has no series on top, so it drops out of the result. To show it at 0, add `or <the bottom> * 0` to the top (as the Services dashboard's "HTTP 5xx ratio" does).

**Quantiles (latency).** A histogram is stored as `_bucket` series, each with its upper bound in the `le` label. Take the buckets' `rate`, sum them by `le` (always keep it) and what you want, and hand that to `histogram_quantile`:

```promql
histogram_quantile(0.95,
  sum by (job, le) (rate(http_request_duration_seconds_bucket{namespace="slot-demo"}[5m])))
```

The result is an estimate, interpolated linearly inside a bucket, as precise as the buckets. The mean is `_sum` over `_count`:

```promql
sum by (job) (rate(http_request_duration_seconds_sum{namespace="slot-demo"}[5m]))
  / sum by (job) (rate(http_request_duration_seconds_count{namespace="slot-demo"}[5m]))
```

**Requests in progress.** Started minus finished:

```promql
sum by (job) (http_requests_started_total{namespace="slot-demo"}) - sum by (job) (http_requests_total{namespace="slot-demo"})
```

### In Grafana

A dashboard's queries are the same, with a few Grafana variables:

| Variable | Meaning |
|---|---|
| `$__rate_interval` | The window of a rate, chosen by Grafana from the time range and the scrape interval, at least four scrape intervals. Always use it in a dashboard rather than a fixed `[5m]` |
| `$__range` | The length of the whole time range, for a table of totals over it: `increase(x[$__range])` |
| `$service`, `$caller`, `$grpc_service` | The dashboard's drop-downs (Dashboard settings → Variables). Several can be picked, so match them with `=~`: `job=~"$service"` |
| `${datasource}` | The data source variable. Every panel uses it, never a data source's uid |

A drop-down's choices are a query too: `label_values(http_requests_total{namespace="slot-demo"}, job)` lists every `job` that has the metric.

A panel's Legend takes templates such as `{{job}} {{route}}`, so the legend shows the labels' values. Set the unit in Standard options → Unit (`reqps`, `s`, `percentunit`, `bytes`) for latencies and ratios to read right.

### Queries you will want

| To see | Query |
|---|---|
| Each service's requests per second | `sum by (job) (rate(http_requests_total{namespace="slot-demo"}[$__rate_interval]))` |
| 5xx by route | `sum by (job, method, route) (rate(http_requests_total{namespace="slot-demo", code=~"5.."}[$__rate_interval])) > 0` |
| p99 latency by route | `histogram_quantile(0.99, sum by (job, route, le) (rate(http_request_duration_seconds_bucket{namespace="slot-demo"}[$__rate_interval])))` |
| Each status code's total over an hour | `sum by (code) (increase(http_requests_total{namespace="slot-demo"}[1h]))` |
| Errors calling platform's wallet (unknown outcomes) | `sum by (job, grpc_method, grpc_code) (rate(grpc_client_handled_total{namespace="slot-demo", grpc_service="slotdemo.platform.v1.WalletService", grpc_code!~"OK\|InvalidArgument\|OutOfRange\|Unauthenticated\|PermissionDenied\|NotFound\|AlreadyExists\|FailedPrecondition\|Aborted\|ResourceExhausted\|Unimplemented"}[$__rate_interval])) > 0` |
| Each pod's memory | `process_resident_memory_bytes{namespace="slot-demo"}` |
| Each pod's CPU (cores) | `rate(process_cpu_seconds_total{namespace="slot-demo"}[$__rate_interval])` |
| Container restarts over an hour | `sum by (pod) (increase(kube_pod_container_status_restarts_total{namespace="slot-demo"}[1h]))` |
| Pods that cannot be scraped | `up{namespace="slot-demo"} == 0` |

(The `\|` in the table is Markdown's escape: copy it as `|`.) A trailing `> 0` drops the series at 0, drawing only those with errors.

## Logs and LogQL

### Where to look

- **The Slot demo / Logs dashboard.** Pick the App and Level at the top, and type what to find in Search (a regular expression, any case). The top half is the lines by app and the errors and warnings; the bottom half is the lines themselves, newest first: open one for its labels and JSON fields. **Logs** at the top right of the Services dashboard brings you here with the same time range and service.
- **Explore.** Explore in Grafana's menu, with the data source `Loki`, takes any LogQL. Builder mode puts a query together from pickers; Code mode is for writing it.

### Labels and fields

Every line has these labels, which Alloy adds:

| Label | Example | Meaning |
|---|---|---|
| `namespace` | `slot-demo` | The pod's namespace. Alloy collects every namespace, so a query always starts with it |
| `app` | `platform`, `mysql`, `admin-web` | The pod's `app.kubernetes.io/name`, else its `app` label. For slot-demo's services, the same as Prometheus's `job` |
| `pod`, `container` | `platform-75bc476fdb-z6qgp`, `platform` | |
| `stream` | `stderr`, `stdout` | The services' zap logs go to stderr |
| `service_name` | `platform` | Loki's own, from `app` |

Loki also finds each line's level, kept as `detected_level` (`error`, `warn`, `info`, `debug`, `fatal`, or `unknown` when it cannot tell). It is not a label but metadata on each line, filtered with `| detected_level="error"`.

The services log zap's JSON. Each HTTP request is a line such as:

```json
{"level":"info","ts":1797998422.68,"caller":"zap@v1.1.7/zap.go:125","msg":"/api/platform/v1/announcements","status":404,"method":"GET","path":"/api/platform/v1/announcements","query":"","ip":"127.0.0.1","user-agent":"curl/8.6.0","latency":0.000000939,"time":"2026-12-23T04:00:22Z","request_id":"ad0613ed-fa67-439a-91c2-671c96ba14cb"}
```

Fields such as `status`, `method`, `path`, `latency` (seconds) and `request_id` are not labels: `| json` takes them out when a query runs.

### The basics

A LogQL query reads left to right: labels pick the streams, then each stage filters or parses.

**1. Pick the streams (always).** The same `{}` as PromQL; the more precise, the faster:

```logql
{namespace="slot-demo", app="platform"}
{namespace="slot-demo", app=~"auth|platform"}
```

**2. Filter by text.** `|=` contains, `!=` does not, `|~` matches a regular expression, `!~` does not. It is the fastest filter, so narrow with it first:

```logql
{namespace="slot-demo"} |= "ad0613ed-fa67-439a-91c2-671c96ba14cb"
{namespace="slot-demo", app="payment"} |~ "(?i)timeout|deadline"
{namespace="slot-demo", app="platform"} != "/readyz"
```

**3. Parse the JSON and filter by field.** `| json` makes each JSON field a label to filter on (a `-` in a name, as in `user-agent`, becomes `_`). Numbers compare:

```logql
{namespace="slot-demo", app="platform"} | json | status >= 400
{namespace="slot-demo"} | json | level="error"
{namespace="slot-demo"} | detected_level=~"error|fatal"
```

**4. Rewrite what is shown.** `line_format` builds a new line from the fields, easier to read than the whole JSON:

```logql
{namespace="slot-demo", app="platform"} | json | path=~"/api/platform/.*"
  | line_format "{{.status}} {{.method}} {{.path}} {{.latency}}s"
```

```
404 GET /api/platform/v1/announcements 0.000000939s
```

### Numbers from logs

Wrapped in a function, a log query gives time series as PromQL does, to draw or to alert on:

| Function | Meaning |
|---|---|
| `count_over_time({…}[5m])` | Lines per 5 minutes |
| `rate({…}[5m])` | Lines per second |
| `sum by (label) (…)` | Summed by labels, as in PromQL |
| `quantile_over_time(0.99, {…} \| json \| unwrap latency [5m]) by (app)` | A quantile of a numeric field |

```logql
sum by (app) (count_over_time({namespace="slot-demo"} | detected_level=~"error|fatal" [1h]))
sum by (status) (count_over_time({namespace="slot-demo", app="platform"} | json | __error__="" | status != "" [30m]))
topk(3, sum by (app) (rate({namespace="slot-demo"}[5m])))
```

`| json` labels a line that is not JSON (a Go stack trace after a crash, say) with `__error__`. Showing lines, that does no harm; counting, a line with an error fails the whole query, so filter them out with `| __error__=""`.

Prometheus already counts the requests, errors and latency, cheaper and more precisely than logs can. Counting from logs is for what Prometheus does not have, such as how often an error message appears.

### Queries you will want

| To see | Query |
|---|---|
| A service's lines | `{namespace="slot-demo", app="platform"}` |
| slot-demo's errors | `{namespace="slot-demo"} \| detected_level=~"error\|fatal"` |
| A request's lines in a service | `{namespace="slot-demo"} \|= "<request_id>"` |
| Requests answered with a 5xx | `{namespace="slot-demo"} \| json \| status >= 500` |
| Slow requests (over a second) | `{namespace="slot-demo"} \| json \| latency > 1` |
| What a player did | `{namespace="slot-demo"} \|= "<user_id>"` |
| A pod's lines before it restarted | `{namespace="slot-demo", pod="<pod name>"}`, with the time range before the restart |
| The database's lines | `{namespace="slot-demo", app="mysql"}` |

(The `\|` in the table is Markdown's escape: copy it as `|`.)

**Following a request.** Every API answer carries an `X-Request-Id` header. With it, `|= "<request_id>"` finds the request's lines in the service, the errors it logged included. The id stays within one service; the request's log line also has its `trace_id`, and **Open the trace** next to it follows the request through every service it called ([next section](#traces-and-traceql)).

**A pod that is gone.** `kubectl logs` reads pods that still exist (`--previous` for the container before the last restart); Loki keeps 72 hours of every pod, those deleted or replaced and the finished Jobs' included.

### Tips

- **Narrow with labels and text before `| json`.** Loki reads every line it picked to parse it, so `{namespace="slot-demo"} | json | status >= 500` is slow over a long range; with `app="platform"` or `|= "\"status\":5"` it is much faster.
- **Keep the time range short.** Logs are far more than metrics: a week costs much more than an hour.
- **Search in any case** with `|~ "(?i)…"`. The dashboard's Search does it already.
- **Loki in a dashboard.** Panels take the data source from a variable (`${loki}` on the Logs dashboard), and count over `[$__auto]`, which Grafana chooses from the time range. Adding a dashboard goes as for Prometheus ([next section](#adding-or-changing-a-dashboard)).

## Traces and TraceQL

A trace is one request's path through the services: a span for each step (the request, each call it made, each statement, each message it published and the handling of it), in every service it reached, all sharing the trace's id. Where the logs say what each service did, the trace shows the order, how long each step took and which one failed.

### Where to look

- **The Slot demo / Traces dashboard.** Pick the services and a least duration at the top. Latest traces, Failed traces and Spins list traces newest first: their root span (where the trace started), its service and the whole trace's duration. A trace id opens the trace. **Traces** at the top right of the Services and Logs dashboards brings you here with the same time range and service.
- **Explore.** Explore with the data source `Tempo`: **Search** puts a query together from pickers (service, span name, duration, status), **TraceQL** is for writing it, and a trace id typed in **TraceQL** opens that trace.
- **From a log line.** In Loki, a line with a `trace_id` has **Open the trace** under it.

A trace shows in searches about a minute after it ends: Tempo waits until no new span has come for a while, to know the trace is complete. Opened by its id, it shows at once.

### Through the collector

The services do not send to Tempo themselves: they send to the OpenTelemetry Collector, which adds the sending pod's Kubernetes metadata (`k8s.deployment.name`, `k8s.node.name`, … in a span's Resource), batches the spans and passes them on to Tempo, retrying while Tempo is away. On the way it counts them:

- **Service graph.** Explore → `Tempo` → **Service Graph**: who calls whom, with the calls per second and the error ratio on each edge, MySQL, Redis and NATS as nodes. A node's menu opens its traces, or its span metrics.
- **From a span to its metrics.** A span's menu has **Request rate**, **Error rate** and **p95 duration** of its service, one line per span name (`tracesToMetrics`), five minutes either side.
- **Exemplars.** In Explore with Prometheus, turn **Exemplars** on under Options: the dots on a `traces_spanmetrics_duration_seconds_bucket` graph are traces, and **Open the trace** opens one.
- **The dashboard Slot demo / OpenTelemetry Collector.** The requests, error ratio and p95 duration of each service from its spans, the calls between services, the slowest spans; and the collector's own health: spans accepted and refused, sent and failed, how full the queue to Tempo is, its memory and CPU.

```promql
# server spans per second, by service
sum by (service_name) (rate(traces_spanmetrics_calls_total{span_kind="SPAN_KIND_SERVER"}[5m]))
# p95 of a route's server spans
histogram_quantile(0.95, sum by (le) (rate(traces_spanmetrics_duration_seconds_bucket{span_kind="SPAN_KIND_SERVER", http_route="/api/game/v1/sessions"}[5m])))
# calls between services
sum by (client, server) (rate(traces_service_graph_request_total[5m]))
# the collector: spans in, and to Tempo
sum(rate(otelcol_receiver_accepted_spans[5m]))
sum by (exporter) (rate(otelcol_exporter_sent_spans[5m]))
```

Span metrics count the spans the services recorded, so with a sample ratio below 1 they count fewer than there were requests; the services' own `http_requests_total` count every one.

### Reading a trace

The trace view is a timeline: each row a span, indented under the span that started it, its bar as long as it took. A spin, for one:

```
game      realtime SpinRequest                                    48ms
game        sql.conn.begin_tx, sql.stmt.exec, sql.tx.commit         2ms
game        POST /api/platform/v1/provider/rounds/debit                     14ms
platform      POST /api/platform/v1/provider/rounds/debit                   12ms
platform        sql.conn.begin_tx, sql.stmt.exec ×3, sql.tx.commit  8ms
game        POST /api/platform/v1/provider/rounds/credit                    11ms
platform      POST /api/platform/v1/provider/rounds/credit                   9ms
platform  send platform.round.closed                                3ms   (a moment later, from the outbox)
admin       process platform.round.closed                           4ms
admin         its Redis commands                                    1ms
```

- **A span's details.** Click a row: its attributes (`http.route`, `http.response.status_code`, `db.query.text` with `?` for the values, `rpc.method`, `messaging.destination.name` …), its resource (`service.name`, `k8s.pod.name`, `service.version`) and its events, such as the error a failed span recorded.
- **A failed span** is marked red. A refusal (a 4xx, `NotFound`, an insufficient balance) is an answer, not a failure: the server's span is not red, though the caller's client span is, as OpenTelemetry marks any answer but OK on the client's side.
- **Its logs.** The span's menu has **Logs for this span**: the lines its service logged with the trace's id, a minute either side, in Loki.
- **The outbox's gap.** platform writes `round.closed` in the transaction of the credit, and its outbox worker publishes it within a second: `send platform.round.closed` starts a moment after the credit ended, still in the same trace.

### What has spans

| Span | Kind | Service | Name |
|---|---|---|---|
| An HTTP request | server | every one | its route: `GET /api/platform/v1/me` |
| A gRPC call | client, server | admin, payment (callers); auth, game, payment, platform (servers) | `slotdemo.platform.v1.WalletService/Deposit` |
| A call to platform's provider API | client | game | `POST /api/platform/v1/provider/rounds/debit` (platform's side is its HTTP request) |
| A spin on the WebSocket | server | game | `realtime SpinRequest` |
| A MySQL statement, a transaction's begin, commit, rollback | client | every one | `sql.stmt.exec`, `sql.stmt.query`, `sql.conn.begin_tx`, `sql.tx.commit` … |
| A Redis command | client | every one | `get`, `set`, `incrby` … |
| Publishing an outbox message | producer | game, platform | `send platform.round.closed` |
| Handling it | consumer | admin | `process platform.round.closed` |

Background work starts no trace: the outbox workers polling their tables, the reports and callbacks workers, presence heartbeats. Pings on the WebSocket are not traced either.

### The basics

A TraceQL query picks spans between `{}`; a trace with a span that matches is found.

**1. By service and name.** `resource.` is the service's, `span.` the span's own attributes; `name`, `status`, `kind` and `duration` are the span's intrinsics:

```traceql
{resource.service.name = "platform"}
{name = "realtime SpinRequest"}
{resource.service.name = "game" && kind = server}
```

**2. By result and time.** `status` is `error`, `ok` or `unset`; `duration` compares with units:

```traceql
{status = error}
{name = "realtime SpinRequest" && duration > 200ms}
{span.http.response.status_code >= 500}
```

**3. By attribute.** Any attribute a span carries, with `=`, `!=`, `>`, `=~` (a regular expression):

```traceql
{span.http.route = "/api/platform/v1/provider/rounds/debit"}
{span.db.system.name = "mysql" && duration > 50ms}
{span.rpc.method = "Deposit"}
{span.messaging.destination.name = "platform.round.closed"}
```

**4. Spans in relation.** `>>` is "has a descendant", `>` "has a child", `&&` between two `{}` "both in the trace":

```traceql
{resource.service.name = "game"} >> {resource.service.name = "platform" && status = error}
{name = "realtime SpinRequest"} >> {span.db.system.name = "mysql" && duration > 20ms}
{resource.service.name = "payment"} && {resource.service.name = "platform"}
```

**5. Over the spans of a trace.** After `|`, aggregates filter whole traces:

```traceql
{span.db.system.name = "mysql"} | count() > 20
{resource.service.name = "platform"} | avg(duration) > 30ms
```

### Queries you will want

| To see | Query |
|---|---|
| Failed traces | `{status = error}` |
| A service's slow requests | `{resource.service.name = "platform" && kind = server && duration > 500ms}` |
| Slow spins | `{name = "realtime SpinRequest" && duration > 200ms}` |
| Spins whose platform call failed | `{name = "realtime SpinRequest"} >> {resource.service.name = "platform" && status = error}` |
| Slow statements | `{span.db.system.name = "mysql" && duration > 50ms}` |
| A route's traces | `{span.http.route = "/api/platform/v1/provider/rounds/debit"}` |
| Top-ups (payment to platform) | `{span.rpc.method = "Deposit"}` |
| The rounds admin counted | `{name = "process platform.round.closed"}` |
| One trace | its id, in **TraceQL** |

**From a player's complaint to the trace.** The answer's `X-Request-Id`, or the time and the player, finds the request's line in Loki (`|= "<request_id>"`, [Following a request](#queries-you-will-want-1)); **Open the trace** on it shows the whole path.

### Tips

- **Name the service and the span.** `{resource.service.name = "platform" && name = "…"}` reads far fewer blocks than `{span.http.route = "…"}` alone.
- **Keep the time range short.** Tempo searches block by block: an hour is quick, three days slow.
- **A trace that stops short.** A service that does not trace (an old image, `TRACING_ACTIVE` off) records no span and passes no trace context on: the trace ends at the call to it, and what it calls in turn starts traces of its own.
- **Tempo in a dashboard.** A table panel with the data source `${tempo}` and a TraceQL query lists traces, as on the Traces dashboard; `${service:regex}` turns a multi-value variable into a regular expression for `=~`.

## Adding or changing a dashboard

### Adding one

1. **Build it in Grafana.** Dashboards → New → New dashboard; add panels, write the queries, until it looks right. Under Dashboard settings → Variables, add:
   - `datasource`: of type Data source, Type Prometheus. Set every panel's data source to `${datasource}`.
   - The drop-downs it needs, `service` say: of type Query, the query `label_values(http_requests_total{namespace="slot-demo"}, job)`, with Multi-value and Include All on.
2. **Export its JSON.** Export the JSON from the Export menu at the dashboard's top right, without the option to share it with other Grafana instances (export externally), which turns the data sources into `${DS_…}` inputs. Or take it from the API (`-k`: the staging certificate is not trusted):

   ```console
   $ curl -sk -u admin:<password> https://grafana.<K8S_DOMAIN>/api/dashboards/uid/<uid> | jq '.dashboard' > dashboard.json
   ```
3. **Tidy the JSON**, as the two existing files are:
   - `uid`: a fixed, readable name such as `slot-demo-wallet`. Grafana knows the dashboard by it, and links use it.
   - `title`: starting with `Slot demo / `.
   - `tags`: `["slot-demo"]`.
   - Remove `id` (the row number in Grafana's database), and set `version` to 1.
4. **Put it in the project.** Save it as `deploy/monitoring/base/dashboards/<name>.json` and add it to the `configMapGenerator` of `kustomization.yaml`:

   ```yaml
   configMapGenerator:
     - name: dashboard-services
       files: [dashboards/services.json]
     - name: dashboard-internal-rpcs
       files: [dashboards/internal-rpcs.json]
     - name: dashboard-wallet              # the new one
       files: [dashboards/wallet.json]
   ```

   `generatorOptions` labels every one of these ConfigMaps `grafana_dashboard: "1"`; no label to write.
5. **Apply.** `task k8s:apply:monitoring` (to apply `deploy/monitoring` only, without upgrading the stack: `kubectl kustomize deploy/monitoring/overlays/local | kubectl apply -f -`). Grafana has the new dashboard seconds later. Every `k8s:apply` and `k8s:upgrade` brings it from now on, on a new cluster too.
6. **Add a row to docs/08's dashboards table** saying what it shows.

### Changing one

A dashboard loaded from a ConfigMap **cannot be saved** in Grafana (the stack sets `allowUiUpdates: false`; Save answers `Cannot save provisioned dashboard`). That is on purpose: the project's JSON file is the one source, so no change made in Grafana is lost at the next deployment. To change one:

1. Change it in Grafana (you can; you cannot save it), or Save as a copy and change that.
2. Export its JSON as in steps 2–3 above. From a copy, set `uid` and `title` back to the original's.
3. Overwrite the JSON file, apply, check, and delete the copy.

### Removing one

Taking it out of `kustomization.yaml` and deleting its JSON file is not enough: `kubectl apply` does not delete objects already there, so the ConfigMap stays on the cluster, and the dashboard in Grafana. Delete the ConfigMap; the sidecar sees it go and removes the dashboard from Grafana:

```console
$ kubectl delete cm -n slot-demo dashboard-wallet
```

### Size

`kubectl apply` keeps the whole object in the `kubectl.kubernetes.io/last-applied-configuration` annotation, and annotations are capped at 256 KiB. The dashboards are 16 KB and 34 KB, far below it; a dashboard's JSON over about 250 KB fails to apply (`metadata.annotations: Too long`): use `kubectl apply --server-side`, or split it into several dashboards.

## Troubleshooting

| Symptom | Check |
|---|---|
| The dashboards have no data | In Grafana's Explore (Prometheus), is `up{namespace="slot-demo"}` 1 for each pod? 0 is a pod Prometheus cannot scrape; an old image without `/metrics` is one: `task k8s:upgrade` after a release. No series at all: is the ServiceMonitor there (`kubectl get servicemonitor -n slot-demo`)? |
| No target at all | Is there a `kubectl get servicemonitor -n slot-demo backend`? Does the Service have the `app.kubernetes.io/name` label and a port named `http`? |
| One panel has no data, the others do | Paste its query in Explore and take conditions out one at a time to find the label that does not match. With a variable set to anything but All, `job=~"$service"` keeps those services only |
| Grafana has no such dashboard | Is it in `kubectl get cm -n slot-demo -l grafana_dashboard=1`? Any error in `kubectl logs -n monitoring deploy/monitoring-grafana -c grafana-sc-dashboard`? Is the JSON valid (`jq . dashboard.json`)? |
| A changed dashboard cannot be saved | As it should: see [Changing one](#changing-one) |
| A rule is not in Grafana's Alerting → Alert rules | `kubectl get prometheusrule -n slot-demo`; look for slot-demo's errors in `kubectl logs -n monitoring deploy/monitoring-kube-prometheus-operator` |
| An alert fires, but no mail comes | Is it in Grafana's Alerting → Alert groups, with the Alertmanager data source? (If not, check that `sum by` kept the rule's `namespace` label.) Is it silenced or inhibited (the page says so)? `amtool config routes test` for the route; does Mailpit's NetworkPolicy let Alertmanager in? |
| The critical alert comes, not the warning | As it should: a critical alert for the same route or call holds the warning back |
| A pod's lines are not in Loki | Does every node run an Alloy (`kubectl get pods -n monitoring -l app.kubernetes.io/instance=alloy`)? Does `kubectl logs -n monitoring ds/alloy -c alloy` show `start tailing file` for the pod's files, or errors sending? Does Explore's time range cover the time? |
| Alloy logs `entry too far behind` | Loki refuses a line over an hour older than the newest of its stream. When the file where Alloy keeps how far it has read is gone (the node's `/var/lib/alloy` cleared), it reads every file again from the start, and the old lines are refused; new lines arrive as before |
| An Explore query fails over `__error__` | A counting query met a line that is not JSON: add `\| __error__=""` after `\| json` |
| No traces at all | Is `TRACING_ACTIVE=true` in the ConfigMap `backend-env`, and did the pods start after it was set (their age, `kubectl get pods -n slot-demo`; the images have no shell or `env` to ask)? Does a service log `tracing started` at startup, or `opentelemetry` warnings about exporting? Is `tempo-0` running? Images before 10.4 send no spans |
| No traces, the collector receives none | `sum(rate(otelcol_receiver_accepted_spans[5m]))` is 0: is `TRACING_ENDPOINT` the collector's (`otel-collector.monitoring.svc:4317`) in the ConfigMap `backend-env`, and did the pods start after it was? A pod takes it when it starts: `task k8s:apply` restarts the services when it changes `backend-env`, but a ConfigMap changed by hand needs `kubectl rollout restart -n slot-demo deployment -l app.kubernetes.io/part-of=slot-demo`. Is the collector's pod ready (`kubectl get pods -n monitoring -l app.kubernetes.io/instance=otel-collector`)? Its log names a config error at start |
| The collector receives spans, Tempo has none | `otelcol_exporter_send_failed_spans` grows and the queue fills: is `tempo-0` running, and does Tempo's NetworkPolicy let the collector in? `kubectl logs -n monitoring deploy/otel-collector` names the export error |
| No Service Graph, no span metrics | Does Prometheus scrape the collector (`up{job="otel-collector"}`, both ports)? The connectors flush every 15 seconds, and the service graph needs the client and the server span of a call |
| A new trace is not in the search | Tempo lists a trace about a minute after it ends; opened by its id it shows at once. Widen the time range |
| A trace stops at a service | The service sent no spans: an old image, or tracing off there. A consumer's trace ends at the publish when the message was written before the outbox had its `headers` column (migration `202612230000`) |
| `task k8s:alerts:test` fails | See [Reading a failure](#reading-a-failure). If Git Bash rewrites Docker's paths, check that the task sets `MSYS_NO_PATHCONV=1` |
