# Worker tuning lab

A live UI for changing Temporal Worker options and watching what the SDK and
server do in response: pollers, slots, sticky cache, CPU, the Activity's
resource profile, and the shape of the workload.

```bash
cd demo
make up      # the demo stack, if it is not running
make lab     # build and start the lab → http://localhost:8095
make lab-down
```

The lab starts idle. Pick a preset, or press **Start load**, on either lane.

**Load pauses itself after 30 minutes with no changes to the lane.** Any change
(a control, a preset, a burst) restarts the clock, and the lane header counts
down. Only the load stops: the lane keeps every setting, shows
`auto-paused (idle)`, and resumes with **Start load**. Set
`LAB_IDLE_PAUSE_MIN` (`0` disables it). The lab is an open-loop generator
with no end time, and the first version had no limit. A Java lane left at 60
starts/s × 300 Activities ran for two days: 2.4M Workflows, 14.6 GB in
Postgres, then a full Docker disk. Postgres died in WAL replay, and the lane
spent 43 h counting 1.9M start errors against a dead server.

**One burst at a time per lane.** A second **Burst** while one is still
starting returns 429. The live view allows 16 open tabs (503 beyond that).
Both bound what one caller can do to an unauthenticated controller
(SECURITY.md D18).

**It runs in its own Temporal Namespace, `lab`,** which the controller registers
on startup. That is what keeps it out of the demo app's SLOs: the demo's
application-tier SLIs (`worker_task_delivery`, `workflow_completion`) are
scoped to `namespace="default"`. Measured with demo traffic and a
slot-constrained lab preset running together:
- the demo's own `worker_task_delivery` read **5.3% bad**, its normal baseline;
- the same SLI unscoped would have read **16.2%**, inflated 3× by the lab's 10 s waits.

The platform SLIs (frontend, history, matching, persistence) are not scoped,
and that's deliberate. Lab traffic is real load on the server, and
`make lab-slow-db` *should* burn those budgets. The demo's operational alerts
also evaluate the `lab` namespace: they fire with `namespace="lab"` when a
preset creates the condition they watch for.

**The UI is bound to `127.0.0.1:8095` only.** The controller has no
authentication. Its state-changing endpoints accept only `POST` with
`Content-Type: application/json`, so a cross-site page can't trigger them
without a CORS preflight, which the controller refuses.

**On a Docker host with fewer than 4 CPUs,** set `LAB_GO_CPUS=2 make lab`. Docker
refuses a CPU limit above the host's count.

## What it is, and what it is not

It was inspired by
[temporal-worker-tuning-simulator](https://github.com/cvilenio/temporal-worker-tuning-simulator),
a browser simulator that teaches the same ideas. The presets use the same
bottleneck names, so you can predict a result there and then check it here.
None of that project's code is used here; it has no license.

The difference is that **nothing here is modelled**. There are no simulated
tasks or modelled queues, and no CPU model:
- Workflows run on the demo's real Temporal OSS server.
- Each lane is a real Worker: Go SDK 1.47.0, Python SDK 1.38.0 and Java SDK
  1.28.4, on Task Queues `lab-go`, `lab-python` and `lab-java`. The Java lane is
  tuned through a feature flag; see [Java lane](#java-lane-tuning-behind-a-feature-flag).
  The Python lane moved from 1.34.0 to 1.38.0 on 2026-12-13 to clear a CRITICAL
  advisory in the Rust `zip` crate bundled in the 1.34 wheel; the Python
  figures below were measured on 1.34.0 and have not been re-measured since.
- Every slot, poller, latency and cache figure is the SDK's own metric,
  captured as it's emitted.
- CPU is the Worker process's measured CPU time.
- The "io" dependency is a real HTTP service with a real concurrency limit.

The trade-off: a simulation can show any situation instantly, while this lab
can only show what actually happens, at the speed it happens. In return it
shows things a model leaves out. Several of the findings below are exactly
those.

## Lanes and controls

The same Workflow runs on both lanes: *phases × parallel Activities*.

Each control applies in one of four ways, and the UI labels each control with
its mode:

| Mode | Controls | How it applies |
|---|---|---|
| **live** | load rate, Activity duration/jitter/profile, dependency concurrency, CPUs (Go) | Immediately, including to Activities already running |
| **next** | phases, Activities per phase | Only Workflows started after the change. A running Workflow's code path must stay deterministic. |
| **swap** | pollers, slots; sticky cache size on Python | The Worker is replaced in place. The new one starts polling before the old one drains, so the queue never loses its pollers. |
| **restart** | sticky cache size on Go | The Go SDK sizes its sticky cache once per process. The Worker exits and Compose restarts it (about 2 s, visible in the UI). |

Activity profiles:
- **sleep:** pure latency.
- **cpu:** a fixed amount of SHA-256 work, calibrated to the duration on one idle core. It takes longer when the CPU is contended.
- **io:** a real HTTP call to a dependency that admits only *N* calls at a time.

## Where the numbers come from

| Shown | Source |
|---|---|
| Slots, pollers, schedule-to-start, execution time, replay latency, cache hits, completions | Each Worker's SDK metrics, captured in-process. Go: a metrics-handler wrapper (Prometheus still gets everything). Python: the SDK's `MetricBuffer`. |
| CPU | Process CPU time (`getrusage`) against `GOMAXPROCS` for Go, and against the GIL's **one core** for Python |
| Queue depth | Little's law: dispatch rate × mean schedule-to-start, both from the SDK and with no lag |
| Server gauge, dispatch rate, sync match | The server's own `approximate_backlog_count`, `poll_success` and `poll_success_sync` in Prometheus, summed across partitions (10 s scrape) |
| Pollers seen by the server | `DescribeTaskQueue` |
| Poll latency | The SDK's own long-poll RPC latency (`long_request_latency`, by operation) |
| Server persistence p95, task-completion RPC p95 | The server's `persistence_latency` and frontend `service_latency` for `Respond*TaskCompleted`, via Prometheus |

The Go lab Worker is also scraped by Prometheus, so the existing Grafana
boards show it, in namespace `lab`. Note that the label is `task_queue="lab_go"`: the Prometheus
naming rewrites the dash. The Python Worker isn't scraped, because the Python
SDK exports metrics to one destination only, and here that is the lab.

The diagnosis line is a heuristic, and is labelled as one. Its inputs are
measurements. `lab_test.go` pins it to the measured cases below.

## What the presets actually showed

All on Docker Desktop on one laptop, demo stack running, one Worker per lane,
after 60 s of each preset from an empty queue.

| Preset | Measured | Diagnosis |
|---|---|---|
| Baseline (Go) | 4 Workflows/s → 24 Activities/s; Activity schedule-to-start p95 8 ms; sync match 99% | Keeping up |
| Slot constrained (Go) | Activity slots 1/1; about 162 queued; schedule-to-start p95 37.7 s; sync match 0%; CPU 0.02 of 2 | Slot-bound |
| Poller constrained (Go) | 1 poller kept up to about 200 Activities/s; past that, about 35 queued with 33 of 50 slots free | Poller-bound |
| CPU constrained (Go) | CPU 1.00 of 1; Activity slots only 7/20 busy; Workflow Task schedule-to-start 28 s | CPU-bound (**not** poller-bound) |
| I/O constrained (Go) | Activity slots 20/20; 17 calls queued at the dependency; CPU 0.03 | Downstream-bound |
| Cache constrained (Go) | Sticky cache hit 0%; replay p95 0.4 ms | Cache thrash |
| Not enough Workers (Go) | CPU 1.98 of 2; slots 3/4; about 304 queued | CPU-bound: add Workers |
| CPU constrained (Python) | CPU 1.02 of 1 (GIL); **Workflow Task** slots 10/10 with 10 s wait, while Activity slots sat at 6/20 | GIL-bound |
| Server-bound (Go, `make lab-slow-db`) | Postgres capped at 0.3 CPU, 16 pollers: polls 0.6–1.0 s; persistence p95 92–96 ms (healthy: 4 ms); completion RPC p95 2–4 s; throughput 135 → 18 Activities/s | Server-bound |

## Findings worth more than the presets

0. **Poll latency tells poller-bound from server-bound.** Both look the same
   from the Worker: tasks waiting, slots free, CPU idle. When it's poller-bound,
   the tasks are ready on the server, so each poll returns in **2–16 ms**. When
   it's server-bound, polls take **0.6–1.0 s** and the server's own persistence
   and completion-RPC latency rise 20× or more. The diagnosis checks the server
   *before* slots, because a slow server keeps slots occupied until its
   completion RPCs return.

   A server at 240% CPU is **not** evidence by itself. Under the heaviest mixed
   load here, with Temporal at 240% and Postgres at 135%, Workers waited 4 s with
   every slot free, which looked like the server. Raising pollers from 4 to 16
   cut schedule-to-start from **4.4 s to 84 ms**. It was poller-bound, the polls
   had been returning in 8–16 ms all along, and the server metrics were healthy.

1. **One poller handles more than you'd guess.** On a low-latency network,
   one Activity poller kept up with about 200 tasks/s before a queue formed.
   "Add pollers" is rarely the first fix. Poller limits show up when the
   network round trip to the server is long, which a laptop can't reproduce.
2. **A CPU-starved Worker looks poller-bound.** With CPU pinned, Activity slots
   were mostly *free*. The pollers were starved for CPU too, so tasks weren't
   being fetched. Read slot utilisation without CPU and you raise pollers, which
   fixes nothing. This is why the diagnosis checks CPU first.
3. **CPU-bound Activities starve Workflow Tasks.** On Go with one core, Workflow
   Task schedule-to-start hit 28 s while the Activity queue was short. On Python
   it's worse, and structural: Activity threads hold the GIL that the event loop
   running Workflow code also needs. Fix it with a `ProcessPoolExecutor` or a
   separate Worker process, not with more slots.
4. **The GIL changes what "CPU idle" means.** A Python Worker using 1.02 cores of
   a 2-core container is saturated. Measured against the container, it reads 51%
   and gets misdiagnosed. It did here, until the Python Worker started reporting
   the GIL's one core.
5. **Cache thrash costs little on short histories.** With a 0% hit ratio, replay
   p95 was 0.4 ms for 12-phase Workflows. The cost grows with history length,
   which is why thrash goes unnoticed until histories get long.
6. **The Go SDK's sticky cache holds one less than configured.** Internally it is
   `cache.New(cacheSize-1)`, so `SetStickyWorkflowCacheSize(2)` caches one
   Workflow, as the cache-size gauge showed.
7. **Don't trust one backlog number.** In steady runs, the server's
   `approximate_backlog_count` and the SDK-side estimate agreed (147 vs 162,
   57 vs 55). After a mass termination, though, the server gauge froze at 12
   for minutes while the SDK measured 39 s waits, a real queue of about 180.
   `DescribeTaskQueue` with `ReportStats` read 0 throughout on this 1.27
   server. The lab shows both numbers.

## Java lane: tuning behind a feature flag

The `java` lane runs Java SDK **1.28.4**, the kind of 1.2x version a regulated
customer is likely to be on, tuned by a **feature flag** rather than by Worker
options in code. In the lab, the controller is the flag service. The same
Worker also reads the flag from a JSON file (a ConfigMap) when run standalone.
The full guide, including the copyable classes and the customer landmine list,
is in [`javaworker/README.md`](javaworker/README.md).

- **Tuning flag mode** picks `MANUAL`, `RESOURCE_BASED` or `SDK_DEFAULTS`. Every
  tuning control on this lane is a *swap*: Java cannot change a running
  Worker's options, so a new `WorkerFactory` starts before the old one drains.
- On 1.2x **there is no poller autoscaler** (it arrived in 1.30.0) **and no
  `num_pollers` metric**. The poller dots are drawn dashed and labelled
  "configured · not measured".
- A flag the Worker rejects keeps the old config running. The lane shows
  `flag vN REJECTED · still running vM`, with the reason in the Worker line.

Measured, one Java Worker, from an empty queue:

| Preset | Measured | Diagnosis |
|---|---|---|
| Baseline (Java) | 4.3 Workflows/s; schedule-to-start p95 6–7 ms; sync match 93–100% | Keeping up |
| Java: Workflow threads starved | Cache 1000, 20 Workflow threads, ~40 Workflows open: cache **held 19**, 58% of Workflow Tasks missed and replayed, forced thread evictions only 0.4/s; Activity slots 40/50, CPU 0.02 | Thread-capped cache |
| …then flag `workflowThreads` → 1000 | Cache 40 (every open Workflow), hit 100% within ~6 s; worst WFT schedule-to-start across the swap 101 ms | Keeping up |
| Java: resource-based tuner | Target 60%: system CPU 0.586, **1–2 of 50** Activity slots granted, schedule-to-start 8.7 → 15.6 → 23.6 s and climbing | Tuner caps resources, not latency |
| Flag `workflowThreads` → 0 | Rejected: 0 means "SDK default" to `WorkerOptions`. The Worker kept v9 running | `FLAG REJECTED` |

Three things only the Java lane showed:

1. **The thread pool caps the cache, quietly.** The tell is `temporal_sticky_cache_size`
   stuck at `maxWorkflowThreads − 1`, not the forced-eviction counter, which
   understated the miss rate 25×. The diagnosis keys on the gauge, and then
   suppresses "raise the cache size", which is the wrong advice here.
2. **Slot gauges froze across a swap.** Switching to the tuner, the SDK stopped
   reporting ActivityWorker `slots_available`, and Micrometer held the old **10**
   while 1 slot was granted and 300 tasks queued. The lane now exports gauges
   through `GenerationalGaugeReporter`, and the series goes absent instead.
3. **Micrometer clamps latency at 30 s** unless the histogram ceiling is raised
   (verified with a 120 s sample). The lane raises it to 10 min.

Drive the Java lane from outside with the customer k6 test:
`make k6-tuning` (see [`../k6/worker-tuning`](../k6/worker-tuning/README.md)).
The **Workers — Tuning** Grafana board (`tools/generate_worker_tuning_dashboard.py`)
puts the flag, the Worker metrics and k6's steps on one time axis.

## Limits

- **One Worker per lane in the UI.** Scale with
  `docker compose --profile lab up -d --scale lab-worker-go=3`; the controller
  sums the Workers.
- **CPU ceilings:** the Go Worker container is capped at 4 CPUs
  (`LAB_GO_CPUS`), the Python one at 2 (`LAB_PY_CPUS`) and the Java one at 2
  CPUs and 1 GB (`LAB_JAVA_CPUS`; the JVM sizes itself at start, so the CPU
  control is n/a on Java), so the CPU presets
  can't starve the rest of the stack. The Go Worker reports the smaller of
  `GOMAXPROCS` and that quota as its CPU limit. With `GOMAXPROCS=8` in a 4-CPU
  container, the limit used to read 8, so a saturated Worker read as half-idle
  and was diagnosed poller-bound. It now reads 4 of 4 and is diagnosed CPU-bound.
- **This is one laptop,** where network latency to the server is close to zero.
  Pollers and sync match behave differently across a real network.
- **Cleanup:** `make lab-down` terminates any lab Workflows still running.
  Otherwise they stay open and count against the stack's own stuck-Workflow
  monitoring.
