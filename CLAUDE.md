# CLAUDE.md

Guidance for working in this repo.

## What this is

Observability for Temporal — metrics, logs, traces, profiles, duration SLOs and
infrastructure-as-code — organised as independent bundles rather than one system.

| Directory | Scope | Prefix |
|---|---|---|
| `demo/` | Runnable laptop stack: Temporal, Postgres, Prometheus, Grafana, Loki, Tempo, Pyroscope, a Go app, 8 chaos scenarios | `slo:` |
| `production/` | Self-hosted cluster rules + dashboards, no demo app | `slo:` |
| `cloud/` | Temporal Cloud, built on the Cloud SLA | `cloudslo:` |
| `app-team/` | Minimum standard for teams building on someone else's platform | `appslo:` |
| `monitor/` | Go service polling Visibility for workflow-**duration** SLIs | `temporal_slo_*` |
| `terraform/` | Temporal Cloud IaC — modules, examples, design patterns | — |
| `tools/` | Generators. **Dashboards and some rules are generated** | — |
| `demo/lab/` | Worker tuning lab: live UI over real Go + Python Workers (`make lab`) | — |
| `aws/eks-selfhosted/` | Self-hosted Temporal 1.28 on EKS + RDS: Terraform layer, then Helm layer | — |

**Never load `demo/` and `production/` into one Prometheus.** Both record `slo:*`
with overlapping `sli` labels; loading both silently produces wrong SLO numbers.
`cloud/` and `app-team/` use distinct prefixes and can coexist.

## Working rules

**Edit the generator, not the JSON.** Dashboards come from `tools/generate_*.py`
and `terraform/`-adjacent rule files from `tools/generate_visibility_rules.py`.
Hand-editing generated output is silently reverted on the next run. After
changing a generator, regenerate and check for gridPos overlaps.

**`tools/add_poll_outcome_panels.py` runs AFTER `generate_golden_signals.py`,
and the order is load-bearing.** The generator rewrites the golden-signals JSON
from scratch, so re-running it silently drops row P. Always:

```bash
python3 tools/generate_golden_signals.py demo/grafana/dashboards/slo/temporal-golden-signals.json
python3 tools/add_poll_outcome_panels.py
```

The post-processor is idempotent (marker-based, `_pollOutcomeOwned`) and exits
rather than overwrite on a panel-ID collision. It is demo-only on purpose —
`generate_golden_signals.py` writes both `demo/` and `production/`, and these
panels have no business on a production board.

**Verify against the running stack, not the docs.** This repo exists partly
because published guidance has been wrong in ways that produce *silent* failures.
Everything below was found by running it.

**`terraform validate` and `promtool check rules` prove syntax, not behaviour.**
A rule that parses can still return empty. Query live data before believing it.

## Validation

```bash
cd demo && make validate            # 37 checks: containers, targets, rules, panels, SLOs, logs, trace links
cd demo && make verify-sdk-labels   # confirms alerts match YOUR SDK's labels and units
cd monitor && go test ./...
cd terraform && terraform fmt -check -recursive
for d in terraform/examples/*/ terraform/patterns/*/; do (cd $d && terraform validate); done
python3 tools/generate_visibility_rules.py --check   # drift check
tests/promql/run.sh                 # promtool unit tests: alerts fire in the no-series cases
cd demo/lab && go test ./...        # lab diagnosis pinned to measured cases
docker build demo/lab/javaworker     # Java tuning flag: TuningFlagTest runs in the build (CI: mvn package)
docker run --rm -v "$PWD/demo/k6/worker-tuning:/s" -w /s grafana/k6:0.55.0 inspect worker-tuning.js
                                     # k6 script parses and the protoset loads (CI runs this)
python3 tools/generate_worker_tuning_dashboard.py   # Workers — Tuning board (generated)
cd aws/eks-selfhosted/terraform && terraform test    # mocked-provider plan checks
git ls-files | while read -r f; do file --mime "$f" | grep -q charset=binary && echo "$f"; done
                                     # CI rejects committed binaries; only the k6 protoset is allowed
                                     # (rebuilt and byte-compared). Shipped once without running this.
```

## Traps this repo has already hit

Each of these shipped as a silent failure — an alert that looks correct in review
and never fires, or a number that looks like data and is not.

**Alerts and metrics**

- **NDE label is `failure_reason`, not `error_type`.** The published rule matches
  nothing on the Go SDK via tally. Verified by forcing a real NDE. Other SDKs may
  differ — `make verify-sdk-labels`.
- **SDK latency units differ by language.** Go/Java emit **seconds** with a
  `_seconds` suffix; TS/Python/.NET emit **milliseconds** without it. 200ms is
  `0.2` or `200`. A silent 1000× error.
- **Never `rate()`/`increase()`/`histogram_quantile()` on `temporal_cloud_v1_*`.**
  They are pre-computed per-second gauges. `sum()` only.
- **`absent(temporal_worker_task_slots_available)` never fires** on self-hosted —
  the server's own internal workers keep emitting it under
  `namespace="temporal_system"`. Scope absence alerts to your namespace and queue.
- **Ratio alerts need an `or ... * 0` guard — against the UNION of outcomes,
  never against one of them.** The first version of every guard here borrowed
  the success series (`or rate(workflow_success) * 0`), and so did the
  denominator. In a total outage there IS no success series, both sides came
  back empty, and the failure-ratio alerts in production, cloud and app-team
  went silent exactly then — while their comments claimed to cover it. Build
  these with `tools/promql_guards.py`, and add the no-series case to
  `tests/promql/`. One regex selector (`rate({__name__=~"a|b"})`) is not the
  fix: rate() drops the name and Prometheus rejects the duplicate label sets.
- **Divide only like label sets.** Cloud's request counts carry `operation`,
  activity timeouts carry `timeout_type`, and the limit gauges carry neither,
  so a bare `/` or `+` between them returned EMPTY — four Cloud signals never
  produced a value. Aggregate to the join key first.
- **Idle queues make ratio alerts fire.** Sync-match and poll-success rules need a
  traffic floor.

- **Two queries in one panel sharing a `refId` is not an error.** Grafana renders
  one and silently drops the rest, so the panel looks half-populated with no
  message anywhere. Shipped once; `validate.sh` now checks every dashboard.
- **`poll_timeouts` is NOT an async-match counter.** Temporal exposes no
  async-match metric — async match is `poll_success - poll_success_sync`.
  Reading `poll_timeouts` as async match inverts the conclusion: an
  over-provisioned fleet reads as a starved one.
- **Poll success rate cannot page anyone alone.** A starved fleet and a flooded
  fleet both push it down and need *opposite* responses. It needs a second,
  independent condition (schedule-to-start). Reproduce with
  `make chaos-poller-flood`.
- **Scope poll ratios to your own Task Queue.** Temporal's `temporal_sys_*`
  queues long-poll constantly and match nothing — measured, `poll_timeouts`
  spans 68 series across 6 namespaces while `poll_success` spans 26 across 2.
  Unscoped, the ratio sits low permanently and barely moves during a real event.

**Grafana and tooling**

- **Anonymous Viewers cannot reach Explore.** `datasources:explore` is granted to
  Editor and above; a Viewer opening `/explore` is *silently redirected to the
  home page*. That kills every trace link at once. `GF_USERS_VIEWERS_CAN_EDIT`.
- **`docker compose restart` does NOT apply compose-file changes**, and
  `--scale N` down leaves the surplus containers in place for a later command to
  restart. Use `up -d --force-recreate`, and `rm -sf` before re-creating.
- **`curl | grep -q` under `set -o pipefail` reports a false failure.** grep
  exits on first match, curl takes SIGPIPE, and the pipeline fails despite the
  match succeeding. Capture to a variable and match against that.

**PromQL**

- **`count()` of an empty vector returns no data, not `0`.** A "things in breach"
  panel then shows *No data* on a healthy system, making the all-clear and a
  broken query identical. End with `or vector(0)`.

- **Binary operators need identical label sets.** `over_budget_executions` carries
  a `bucket` label the closed gauges do not, so the SLI returned **empty** — not a
  wrong number — until `sum without(bucket)`. An empty SLI is reported by nothing.
- **A matching modifier needs vectors on both sides.** `1 - on(...) group_left()
  vec` is a parse error; wrap the subtraction instead.

**Infrastructure**

- **`docker compose run` containers are not scrape targets.** Prometheus finds
  workers by `dns_sd` on the service name. `chaos-nde` was unobservable for this
  reason — run injection through the service, not a `run` container.
- **`grafana_notification_policy` manages the ENTIRE tree and overwrites it.** A
  per-team copy makes each team's apply erase every other team's routing. Route
  per-rule via `notification_settings.contact_point` instead.
- **`temporalcloud_metrics_endpoint` provisions the DEPRECATED PromQL endpoint**
  (mTLS, disabled 2026-10-05). The current path is a `metricsread` service account
  + API key for OpenMetrics.
- **Provider docs lag the schema by two major versions.** Read
  `terraform providers schema -json`. `certificate_filters`/`codec_server` are
  attributes in v1.7.0, not blocks — documented `dynamic` syntax fails.
- **`resource.Merge` with an explicit `semconv.SchemaURL` fails** when app and SDK
  semconv versions differ. Use `resource.NewSchemaless`.

**Workers, the SDKs and the tuning lab** (all measured in `demo/lab/`)

- **Server CPU is not evidence of a server bottleneck.** Temporal at 240% and
  Postgres at 135%, with Workers waiting 4 s and every slot free, looked
  server-bound. Raising pollers from 4 to 16 cut the wait to 84 ms. Read SDK
  poll latency instead: 2–16 ms with a backlog means poller-bound, 0.6–1.0 s
  means server-bound (confirm with persistence and completion-RPC latency).
- **A CPU-starved Worker looks poller-bound.** Its slots are free because its
  pollers are starved too. Check Worker CPU before blaming pollers.
- **Python's CPU limit is the GIL's one core**, not the container's. CPU-bound
  Activities in threads also starve Workflow Tasks through the GIL.
- **`DescribeTaskQueue` with `ReportStats` read 0 on 1.27** while the server's
  `approximate_backlog_count` showed hundreds of tasks across partitions. Sum
  the server metric across partitions instead. Its `taskqueue` label is
  sanitised: `lab-go` becomes `lab_go`. After a mass termination the gauge can
  freeze for minutes, so cross-check it against the SDK's schedule-to-start.
- **The Go SDK binds gRPC request/long-poll metrics to the client that dials.**
  Clients made with `NewClientFromExisting` don't get them. Give the dialing
  client a `MetricsHandler`.
- **The Python SDK refuses two Workers on one queue sharing a client** ("overlapping
  worker task types"). Use a separate client per Worker to swap without a gap.
- **The Go sticky cache is process-wide and holds `size-1`.** Resizing it needs a
  process restart.
- **`docker update --cpus 0` does not clear a CPU limit.** Set it to
  `docker info --format '{{.NCPU}}'` (that's what `make lab-fast-db` does).
- **`histogram_quantile` returns NaN with no traffic, and `encoding/json` refuses
  NaN.** One NaN breaks a whole JSON response. Drop NaN/Inf at the source.

**Java SDK 1.2x and the tuning flag** (`demo/lab/javaworker`, measured on 1.28.4)

- **No poller autoscaler and no `num_pollers` before 1.30.0**, and
  `DescribeTaskQueue` counts poller *identities*: 2 configured pollers read `1`.
  Export the configured value (`worker_tuning_setting`); nothing else counts it.
- **The Workflow thread pool caps the sticky cache at `maxWorkflowThreads − 1`.**
  Cache 1000, 20 threads: it held 19, and 58% of tasks replayed. Diagnose on
  `temporal_sticky_cache_size`, not the forced-eviction counter (0.4/s against
  10 misses/s). `sticky_cache_total_forced_eviction` counts ordinary completions.
- **Micrometer timer histograms stop at 30 s.** Beyond that, `histogram_quantile`
  reads 30 s. Raise `maximumExpectedValue` with a `MeterFilter`.
- **A swapped-in tuner leaves slot gauges frozen.** With `ResourceBasedTuner`, 1.28.4
  stops reporting ActivityWorker `slots_available`, and a Micrometer gauge
  keeps its last value: 10 free shown, 1 granted, 300 queued. Use
  `GenerationalGaugeReporter` with any in-process Worker swap.
- **`ResourceBasedTuner` caps CPU, not latency** (1–2 of 50 slots, schedule-to-start
  23 s and climbing), measures *system* CPU, and has no `temporal_` metric
  prefix before 1.32. On 1.29.0–1.32.x it can hang for good (#2779); the
  flag refuses it there.
- **Pin `micrometer-registry-prometheus` to the SDK's Micrometer BOM** (1.9.9 for
  1.24–1.29). A newer registry fails at startup with `NoSuchMethodError`.
- **API keys before Java 1.28.1 need `temporal-namespace` set by hand.** So do
  raw gRPC clients like k6. Without it a valid key gets `PERMISSION_DENIED`.
- **The lab's load generator never stops on its own.** A forgotten 60/s lane
  filled Docker's disk in two days and Postgres died in WAL replay. Lanes now
  auto-pause after `LAB_IDLE_PAUSE_MIN` (30) minutes untouched. Free space
  with `docker builder prune`; it reclaimed 23 GB here without touching data.
- **k6 init code runs once per VU.** A run id made there gave 4 VUs 4 ids, and
  the teardown counted 0 of 88 still running. Make per-run values in `setup()`.

## Security rules

`SECURITY.md` is the risk register; read the entry for anything you touch, and
update it **in the same change** (cite keys and names, not line numbers — line
numbers went stale within a month). Check work against OWASP ASVS 5.0, CWE
(Top 25 first), NIST SSDF 1.1 and OWASP's Secure Coding with AI guidance; in
commits, cite the finding id, CWE and ASVS chapter. Never claim compliance with
a framework — claim the checks you ran, and say what you could not verify.

**Network, auth, input**
- Publish ports on `127.0.0.1` (`"127.0.0.1:p:p"`). LAN sharing is the opt-in
  `docker-compose.lan.yml`, which exposes only Grafana (login) and the
  read-only Temporal UI. Listeners in code default to loopback too (pprof,
  monitor, lab controller); containers opt in with an explicit flag.
- No literal credentials anywhere. Compose uses `${VAR:?…}`;
  `scripts/ensure-env.sh` generates values into `demo/.env`. Read `.env` as
  data, never `source` it.
- Every HTTP handler: body size limit, allow-list and bounds validation,
  server timeouts, and a stable error string to the caller with the detail
  in the log. Nothing here authenticates callers yet; the limits ARE the
  access control (D6, D12), so do not loosen one without replacing it.
- Clients: TLS and API key/mTLS from env or files. Plaintext is the default
  only because the Compose Frontend is plaintext. An API key over plaintext
  is refused, never warned about.
- Make variables reach recipes through `export` and `"$$VAR"`, never by
  pasting `$(VAR)` into a command; build JSON with `json.dumps`.

**LLM and agents**
- Iterations, prompt size, model and provider are capped and allow-listed at
  the API **and** again where money is spent (Workflow, Activity), because a
  Workflow started straight against 7233 skips the API. Same values in Go
  (`limits.go`) and Python (`limits.py`).
- Chaos levers are honoured only with `CHAOS_ENABLED=1`.
- No prompts, completions or secrets in metric labels or logs. The collector
  and Alloy redact (D15); that is a net, not permission.

**Supply chain and CI**
- Actions by commit SHA with the version in a comment (CI enforces it).
  CI tools run from images pinned by digest. Compose image tags stay tags
  (D10); CI's Trivy gate is what tells you when one has moved.
- Commit `.terraform.lock.hcl` for roots; CI inits with `-lockfile=readonly`.
- Python images install `requirements.lock` with `--require-hashes`; re-lock
  after editing `requirements.txt` (CI checks they agree).
- Before adding a package, image, action or module, confirm it exists and is
  the intended publisher. Never guess a name or a version.
- Gates block: no `continue-on-error`, no `|| true`. A real exception goes in
  `.trivyignore.yaml` or `.hadolint.yaml` with a reason (and an expiry for
  Trivy).
- Never run code from a mutable ref with privileged credentials
  (`cloudshell.sh`, community dashboards: SHA or `ALLOW_MUTABLE_REF=1`).

**Infrastructure**
- Containers built here: numeric non-root `USER`, and the Compose
  `x-hardened` anchor (no-new-privileges, drop ALL). Kubernetes: non-root,
  no escalation, drop ALL, RuntimeDefault seccomp, no SA token unless needed.
- Cross-account trust carries an ExternalId unless explicitly acknowledged;
  buckets deny non-TLS. Never output a token; state holding one is a secret.

**Process**
- Ports, auth, IAM, CI, Dockerfiles and limits files are in `CODEOWNERS`:
  an assistant's change there needs human review, and the PR says it was
  AI-assisted.
- Do not run `terraform apply`, `docker prune`, or anything against AWS or a
  live cluster without explicit approval in the conversation.

## Design commitments

**No `workflow_id` or `run_id` as a label.** Anywhere — metrics, Loki, Pyroscope.
Unbounded cardinality. Logs carry it in the **line**, extracted at query time;
that is what makes log→trace correlation work without trace IDs in logs.

**A failed poll never publishes a zero.** `monitor/` leaves the previous gauge
value in place, because `0` reads as "nothing is over budget" during exactly the
outage where that is least likely to be true. The cost is that a frozen gauge
looks healthy, so `MonitorPollsStale` alerts on freshness. **Neither half is safe
without the other.**

**Absent, not zero, for unavailable signals.** `stuck_executions` is not published
when `TemporalReportedProblems` is missing, because a `0` is indistinguishable
from a clean bill of health.

**An open execution past budget is already a violation.** It sits in the SLI
denominator immediately, so terminating a stuck workflow cannot improve the
number. Verified: 5 executions moved between denominator terms, compliance held
at `0.793336` exactly.

**Observability fails open.** Tracing and profiling never block a Worker from
polling.

## Style

Comments explain **why**, especially where the obvious form is wrong — most
comments here exist because something failed in a way that looked fine. Keep the
measurement in the comment (`verified: 644 phantom errors → 0`), because that is
what stops someone "simplifying" it back.
