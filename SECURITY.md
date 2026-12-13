# Security

Risk assessment for this repository, written from a DevSecOps standpoint, plus
the process for reporting a vulnerability.

Assessed 2026-08-18 against commit `d5beedf` and the working tree on top of it.
Re-assessed 2026-12-13 by an external audit against `3936137` (73 findings);
the fixes and the findings deliberately left open are recorded per entry below
and summarised in [What the 2026-12-13 audit left open](#audit-open). Entries
cite files and keys, not line numbers: line numbers in this file had gone stale
within a month. Scans are reproducible — see
[Re-running the scans](#5-re-running-the-scans).

---

## 1. What this repository is, and the one assumption that makes it dangerous

This repo contains two things with **opposite** risk postures, and almost every
finding below comes from confusing them:

| | What it is | Intended exposure |
|---|---|---|
| `demo/` | A self-contained lab. Docker Compose, seeded data, chaos scenarios. | **One laptop, one operator, one demo.** Not a deployment template. |
| `production/`, `cloud/`, `app-team/`, `monitor/`, `terraform/`, `aws/` | Rules, dashboards, modules and a service intended to run against real clusters. | Real environments, real data. |

**The load-bearing assumption is that nobody copies `demo/` into an
environment.** It authenticates nobody and encrypts nothing. Its fifteen
published ports are bound to `127.0.0.1` (D2), which is what makes the rest
tolerable on a laptop. That is a reasonable set of choices for a lab that lives for
the length of a demo, and an unreasonable one for anything else.

Where a finding below says *demo-only*, it means the risk is acceptable **for a
lab on a trusted network** and unacceptable anywhere else. It does not mean
"ignore it" — laptops sit on conference wifi, corporate VPNs and hotel
networks, and `docker compose up` outlives the meeting.

### Threat model

In scope:

- An attacker on the same network as a running `demo/` stack.
- A contributor who commits a secret by accident.
- A customer who adapts these manifests and modules for production.
- Supply-chain risk in the images and Go modules this repo pulls.

Out of scope: the security of Temporal Server itself, of AWS, or of Grafana —
upstream products with their own advisories. Multi-tenant hardening of the demo
is out of scope by design; it is single-tenant by construction.

### Severity

| | Meaning |
|---|---|
| **Critical** | Remote compromise of the host or of customer data, no credentials needed. |
| **High** | Full control of the workload, host escape from a container, or credential disclosure. |
| **Medium** | Unauthenticated access to telemetry and business identifiers, or a control that is missing/opt-out where it should be default. |
| **Low** | Defence-in-depth gap. Needs another failure to matter. |

---

## 2. Risk register

| # | Severity | Area | Finding | Fixed? |
|---|---|---|---|---|
| [D1](#d1) | **High** | `demo/` | Docker socket mounted into the Alloy container — `:ro` does not make the Docker API read-only | **Fixed** — read-only socket proxy on an internal network |
| [D2](#d2) | **High** | `demo/` | 15 ports published on all interfaces; Temporal Frontend gRPC and the order API are unauthenticated | **Fixed** — loopback by default; `make up-lan` shares only Grafana (login) and the read-only Temporal UI |
| [D3](#d3) | **Medium** | repo | `.env` is not in `.gitignore`, while `.env.example` invites creating one | **Fixed** |
| [D4](#d4) | **Medium** | `demo/` | Anonymous Grafana can run arbitrary queries against every datasource | **Switch** — `GRAFANA_ANONYMOUS`, on for loopback, forced off by `make up-lan`; boards read-only |
| [D5](#d5) | **Medium** | `demo/` | Default credentials (`admin`/`admin`, Postgres `temporal`) were literals, so the documented override did nothing | **Fixed** — required variables, generated per checkout |
| [D12](#d12) | **High** | `demo/app`, `demo/agent-python` | `/agent` let any caller choose provider, model, effort and an unbounded iteration count (denial of wallet) | **Fixed** — limits at the API, in `AgentWorkflow`, in `InvokeModel` and in the Python Activity |
| [D6](#d6) | **Medium** | `demo/app` | `/orders` has no auth, no body limit, attacker-controlled Workflow ID, and can disable the execution timeout | **Partly fixed** — body limit, validation, chaos levers behind `CHAOS_ENABLED`; still unauthenticated |
| [D11](#d11) | **Medium** | `demo/` | Nexus callbacks accept any host over cleartext (`Pattern: "*"`, `AllowInsecure: true`) | Open, by design |
| [P1](#p1) | **Medium** | `monitor/` | Temporal client supports neither TLS nor credentials; image has no CA bundle | **Fixed** — CA bundle; TLS, mTLS and API key from config; `kind: cloud` refused without them |
| [P2](#p2) | **Medium** | repo | `.terraform.lock.hcl` is gitignored, discarding provider checksum pinning | **Fixed** — committed for every root; CI inits with `-lockfile=readonly` |
| [P3](#p3) | **Medium** | repo | `*.tfvars` is not gitignored at the root; and the ignore rule that did exist silently dropped two files a pattern depends on | **Fixed** |
| [P4](#p4) | **Medium** | `terraform/` | Terraform state stores Temporal API key tokens in plaintext | Open, documented |
| [P5](#p5) | **Medium** | `aws/` | `external_id` (confused-deputy protection) is optional | **Fixed** — required input; opting out needs `acknowledge_no_external_id`; principals validated |
| [P9](#p9) | **Medium** | CI, `aws/` | Actions pinned by mutable tag (one on `@master`); `cloudshell.sh` deployed `main` with admin credentials | **Fixed** — commit SHAs, enforced in CI |
| [P10](#p10) | **Medium** | CI | shellcheck and govulncheck could not fail the build; `tools/k6protoset` never scanned | **Fixed** |
| [P11](#p11) | **Medium** | images, CI | No Dockerfile was linted, built or scanned in CI; all six images carried fixable HIGH/CRITICAL CVEs | **Fixed** — hadolint + Trivy gate per image; numeric non-root `USER` |
| [P8](#p8) | **Medium** | Go | Reachable standard-library and third-party vulnerabilities | **Fixed** 2026-10-16; regressed; **re-fixed** 2026-12-13 (OTel v1.47.0, x/net v0.64.0, grpc v1.83.1) |
| [D7](#d7) | Low | `demo/app`, `demo/lab`, `monitor/` | Missing HTTP server timeouts; lab controller had none at all | **Fixed** |
| [D8](#d8) | Low | `demo/app` | pprof binds `0.0.0.0` inside the container | **Fixed** — `127.0.0.1` |
| [D13](#d13) | **Medium** | `demo/lab` | Lab controller: `/downstream` could pin every slot; no Host check against DNS rebinding | **Fixed** |
| [D9](#d9) | Low | `demo/` | OTLP export is plaintext (`insecure: true`) | Open, by design |
| [D10](#d10) | Low | `demo/` | Images pinned by tag, not by digest | Open, deliberate |
| [P6](#p6) | Low | `aws/` | No bucket policy denying non-TLS access; no access logging | **Partly fixed** — TLS-only, multipart cleanup; logging, Object Lock, required KMS open |
| [P7](#p7) | Low | `aws/k8s` | No `seccompProfile`, no NetworkPolicy, no writable `/tmp` | **Fixed** — NetworkPolicy enforced only with the VPC CNI policy agent |
| [D14](#d14) | **Medium** | `demo/` | Unauthenticated write and control paths into Prometheus, Loki and the collector | **Partly fixed** — lifecycle API off; remote-write and Loki push kept, loopback-only |
| [D15](#d15) | **Medium** | `demo/` | Logs reached Loki unredacted; span redaction was a three-key denylist; Tempo took OTLP directly | **Fixed** — log redaction in Alloy, pattern redaction in the collector, Tempo gRPC only |
| [P12](#p12) | **Medium** | all clients | Temporal and OTLP clients had no TLS or API-key option; the monitor's `cloud` kind could not authenticate | **Fixed** for the agent, lab and monitor clients; `nsctl.sh` and the Go demo app remain plaintext-only |
| [D16](#d16) | Low | `demo/app`, `demo/lab` | Raw Temporal, provider and decoder error text returned to anonymous callers | **Fixed** |
| [D17](#d17) | Low | `demo/agent-python` | Tool-failure rate was a process-wide global set by each request | **Fixed** — per-run `ContextVar` |
| [D18](#d18) | **Medium** | `demo/lab` | Lab controller: unbounded stream subscribers, report bodies, worker IDs and bursts; internal URL echoed to viewers; innerHTML sinks and no CSP | **Fixed** |
| [P13](#p13) | Low | `monitor/` | Listened on all interfaces; Visibility quoting missed `\`; budget-derive spliced server names into YAML; config had no upper bounds | **Fixed** |
| [P14](#p14) | **Medium** | `demo/agent-python`, `demo/lab/pyworker` | Python images resolved ~50 transitive packages fresh at every build, without hashes | **Fixed** — hash-pinned lock files, `--require-hashes --no-deps`, drift check in CI; Maven enforcer not added |
| [P15](#p15) | **Medium** | `terraform/modules/self-serve-observability` | Tenant strings spliced into PromQL, LogQL and dashboard JSON; a team could target another team's namespace | **Fixed** — strict validation, `jsonencode()`, platform-owned `allowed_namespaces` |
| [P16](#p16) | Low | `terraform/` | Rotation expiries unvalidated; team tfvars could grant account Admin; `http://` codec server accepted | **Fixed** |
| [P17](#p17) | **Medium** | `aws/eks-selfhosted` | Frontend open to every pod, no NetworkPolicy, no PSA; /16 API allowlist; DB password in argv; root smoke-test Job; state bucket trusted if it existed | **Partly fixed** — opt-in NetworkPolicies, PSA baseline, /24 floor, hardened Jobs, bucket owner checks; no mTLS or authorizer |
| [P18](#p18) | **Medium** | CI | Narrow secret regex only; checkout tokens persisted; no job timeouts; no IaC scanning; no SBOM | **Fixed** |
| [D21](#d21) | Low | `demo/k6`, `demo/scripts` | k6 load test could send an API key in plaintext and drive any address; community dashboards cloned from upstream HEAD | **Fixed** |
| [D22](#d22) | Low | `demo/`, `app-team/` | Make and env values spliced into shell, JSON and PromQL; `.env` sourced as a script | **Fixed** |
| [D23](#d23) | Low | `demo/`, `monitor/` | Container hardening stopped at non-root; no `.dockerignore` where the build copies its whole context | **Fixed** for the nine services built here |
| [D24](#d24) | Low | `demo/app`, `demo/agent-python` | Agent tools have no argument validation, per-tool authorization or approval (inert stubs today) | Documented — checklist before wiring real tools |
| [D25](#d25) | Low | `demo/` | Prompts, tool arguments and results sit in plaintext Workflow history | Documented — use a payload codec for real data |

No Critical findings. No secrets are committed to this repository — every
credential-shaped string is either a documented demo default or a variable.

---

## 3. Findings

### <a id="d1"></a>D1 — Docker socket in the Alloy container · **High** · **fixed**

`demo/docker-compose.yml`, service `alloy` (before the fix):

```yaml
- /var/run/docker.sock:/var/run/docker.sock:ro
```

Alloy uses the Docker API twice — `discovery.docker` to find containers and
`loki.source.docker` to read their logs (`demo/alloy/config.alloy`).

**`:ro` is misleading here.** It makes the socket *file* read-only; it does not
make the Docker *API* read-only. Anything that can talk to that socket can still
`POST /containers/create` with `Privileged: true` and a host bind mount. So this
was a **container-escape-to-root-on-host** primitive granted to a third-party
image, whose own UI was published on port 12345 on every interface (D2).

**Fixed.** Alloy no longer mounts the socket. It talks to
`tecnativa/docker-socket-proxy` (pinned by digest) over
`tcp://docker-socket-proxy:2375`. The proxy:

- allows `GET` on the containers endpoints (list, inspect, logs) and on
  `/networks`, which `discovery.docker` needs for its labels — without it
  discovery silently exported zero targets while reporting healthy;
- refuses every other method and endpoint with 403 (`POST=0`);
- sits on an `internal: true` network that only Alloy joins, so no other
  container in the stack can reach it.

Verified against the running proxy: `GET /containers/json` 200,
`POST /containers/create` 403, `POST /networks/create` 403, `GET /images/json`
403; Alloy exported 18 discovered targets through it.

**What remains.** The proxy itself mounts the socket, so the proxy image is now
the trusted component — it is small, single-purpose and digest-pinned, which is
the point. Alloy can still read every container's logs and inspect output,
which includes environment variables; that is inherent to log collection
from the Docker API. **It must not survive into a cluster.** On Kubernetes the
equivalent is an Alloy DaemonSet reading pod logs from `/var/log/pods` with a
read-only host path and a dedicated ServiceAccount — no container runtime
socket. `aws/README.md` says this; it is repeated here because this is the
finding most likely to be copied by accident.

---

### <a id="d2"></a>D2 — Everything was published, most of it unauthenticated · **High** · **fixed**

Fifteen ports were bound to all interfaces (Docker's default for `"host:container"`).
The audit of 2026-12-13 counted fifteen; this document said fourteen and its
table left out 8889:

| Port | Service | Auth |
|---|---|---|
| **7233** | **Temporal Frontend gRPC** | **none** |
| **7243** | **Temporal Frontend HTTP** (Nexus callbacks) | **none** |
| **8081** | **Order and agent API** | **none** |
| 8080 | Temporal Web UI | none |
| 3000 | Grafana | anonymous viewer |
| 9090 / 3100 / 3200 / 4040 | Prometheus / Loki / Tempo / Pyroscope | none |
| 4317 / 4318 / 8889 | OTLP ingest / collector metrics | none |
| 12345 | Alloy UI | none |
| 8000 / 9111 | Temporal + monitor metrics | none |

Port 7233 is the serious one: the Frontend gRPC API is the full Temporal control
plane. Anyone who can route to it can start, signal, terminate and read the
history of every Workflow — that is, read your business payloads. Port 8081 lets
them create Workflows without even that much.

**Fixed.** `demo/docker-compose.yml` publishes every port as
`"127.0.0.1:<port>:<port>"`. Every consumer is either on the Compose network or
on the host, so this costs the demo nothing. The lab controller (8095) was
already loopback-only.

Sharing is an explicit opt-in: `make up-lan` adds `demo/docker-compose.lan.yml`,
which re-publishes **only** Grafana (3000, with anonymous access turned off) and
the Temporal UI (8080) on all interfaces. Everything that can write — 7233,
7243, 8081, Prometheus, Loki, OTLP — stays on loopback in both modes.

The Temporal UI also runs with `TEMPORAL_DISABLE_WRITE_ACTIONS=true`, so a
visitor who reaches it can read Workflows but cannot terminate, signal, reset or
start them. It can still read payloads: do not share a stack holding real data.

**Not fixed by this:** the services are still unauthenticated *inside* the
Compose network, so any container on `tobs` can reach 7233 and 8081. Treat a
compromised container as a compromised stack.

---|---|---|
| **7233** | **Temporal Frontend gRPC** | **none** |
| **7243** | **Temporal Frontend HTTP** (Nexus callbacks) | **none** |
| **8081** | **Order API** | **none** |
| 8080 | Temporal Web UI | none |
| 3000 | Grafana | anonymous viewer |
| 9090 / 3100 / 3200 / 4040 | Prometheus / Loki / Tempo / Pyroscope | none |
| 4317 / 4318 | OTLP ingest | none |
| 12345 | Alloy UI | none |
| 8000 / 9111 | Temporal + monitor metrics | none |

Port 7233 is the serious one: the Frontend gRPC API is the full Temporal control
plane. Anyone who can route to it can start, signal, terminate and read the
history of every Workflow — that is, read your business payloads. Port 8081 lets
them create Workflows without even that much.

**Mitigation for the lab**, if it will ever be on an untrusted network — bind to
loopback only, which costs nothing because every consumer is either in the
Compose network or on the host:

```yaml
ports:
  - "127.0.0.1:7233:7233"
```

Do this for all fourteen. Keep 3000 on `0.0.0.0` only when you are screen-sharing
to a room that needs to reach it, and stop the stack afterwards
(`make down`) rather than leaving it up.

---

### <a id="d3"></a>D3 — `.env` was not gitignored · **Medium** · **fixed**

`demo/.env.example` exists and the Compose header refers to "or edit `.env`", so
the intended workflow creates `demo/.env`. That path matched no `.gitignore`
rule, so a user who adds `TEMPORAL_API_KEY` or a Grafana password to it — the
natural next step when pointing the stack at a real cluster — could commit it.

The shipped `.env.example` contains only image version pins, so nothing is
leaked today. The exposure is created the moment a customer adapts it, which is
exactly what this repo asks them to do.

**Fixed** — `.env` and `.env.*` (except `.env.example`) are now ignored at any
depth.

---

### <a id="d4"></a>D4 — Anonymous Grafana can query every datasource · **Medium** · demo-only, now a switch

`demo/docker-compose.yml` runs Grafana with `GF_AUTH_ANONYMOUS_ENABLED=true`,
and this assessment's own session added `GF_USERS_VIEWERS_CAN_EDIT=true`.

**That second flag is disclosed here because it widens access on purpose.**
Grafana grants `datasources:explore` to Editor and above; without it, an
anonymous viewer opening `/explore` is silently redirected to the home page,
which broke every trace button and every trace→logs link on the boards. Adding
it restores Explore — and Explore is a general-purpose query console.

So an unauthenticated visitor can run arbitrary PromQL, LogQL and TraceQL. The
consequence is not "they can see charts", it is:

- **Loki holds application log lines.** `demo/alloy/config.alloy` now redacts
  known secret shapes and emails (D15), but ships the rest verbatim. The
  golden-signals board deliberately surfaces WorkflowIDs and RunIDs, because
  those are the only route from "something is stuck" to an execution. Anything
  the application logs is readable.
- **Tempo holds spans.** Payload attributes *are* redacted at the collector
  (`demo/otel/collector.yaml`, `attributes/redact` drops `temporalPayloads`,
  `temporalWorkflowInput`, `temporalWorkflowResult` and, since D15, any
  secret-shaped key).

Combined with D2 this means: reach the laptop, read the business identifiers.

**What changed (2026-12-13 audit, M7).** Both flags are now one switch,
`GRAFANA_ANONYMOUS` (default `true`). The audit asked for default-off; the
default stays on because D2 now binds 3000 to loopback, so "anonymous" means
"whoever is at this laptop", and turning it off by default would break every
trace link for the person the demo is for. To turn both off:

```bash
GRAFANA_ANONYMOUS=false make up       # or set it in demo/.env
```

`make up-lan` forces both off whatever the variable says. The dashboard
provider is now `allowUiUpdates: false` and `disableDeletion: true`: every
board is generated, and nobody, admin included, can save over or delete one
from the UI.

`scripts/validate.sh` §9 checks the permission is present, so if you disable
anonymous access that check will report the trace links as unreachable **for
anonymous users** — which is then correct, not a regression.

---

### <a id="d5"></a>D5 — Default credentials · **Medium** · **fixed**

`demo/docker-compose.yml` set `GF_SECURITY_ADMIN_USER=admin` /
`GF_SECURITY_ADMIN_PASSWORD=admin` and Postgres `temporal` / `temporal` as
**literals**.

**This document was wrong about them.** It said both were "overridable via
environment". They were not: a literal value in a Compose file ignores the
shell and `.env` alike, unlike the `${VAR:-default}` image tags beside them. So
the mitigation recommended here — override them from `.env` — silently changed
nothing. (Found by the 2026-12-13 audit.)

**Fixed.** The Compose file now requires them:

```yaml
POSTGRES_PASSWORD: ${POSTGRES_PASSWORD:?run `make up` or scripts/ensure-env.sh ...}
GF_SECURITY_ADMIN_PASSWORD: ${GRAFANA_ADMIN_PASSWORD:?...}
```

`demo/scripts/ensure-env.sh` — run by every `make` invocation and by
`./deploy.sh` — writes random 128-bit values into `demo/.env` (mode 600,
gitignored per D3) when they are missing, and never replaces an existing one. A
bare `docker compose up` without them stops with that message rather than
starting on a guessable password. The Grafana user name stays `admin` unless
`GRAFANA_ADMIN_USER` is set.

Postgres applies its password only when it initialises an empty data directory,
so a stack created before this change keeps `temporal` inside the database and
Temporal fails to authenticate with the new value. The script detects an
existing `tobs-postgres` container and says to run `make reset` once.

Postgres is not published, so it was reachable only from the Compose network
even before this change.

---

### <a id="d6"></a>D6 — The order API accepted anything from anyone · **Medium** · partly fixed

`demo/app/api.go`, `/orders`. As found:

1. **No request body limit.** The decoder read without an `http.MaxBytesReader`.
2. **`OrderID` was attacker-controlled and unvalidated**, concatenated straight
   into the Workflow ID. No length cap, no charset restriction.
3. **`StuckMode` disabled the execution timeout** remotely, with no
   authentication — and *any* non-empty value did so, while only `parked` and
   `retry-storm` actually stall. A typo started an ordinary order with no
   timeout.
4. **`TaskQueue` was attacker-controlled**, so a caller could enqueue to any
   queue, including one nobody polls.

**Fixed** (`demo/app/limits.go`, tested in `limits_test.go`):

- Body capped at 64 KiB (`/agent`: 16 KiB); over the cap is a 413.
- `orderId`, `runId` and `taskQueue` must match `^[A-Za-z0-9_.-]{1,64}$`.
- `activityDelayMs` 0–60000, `failureRate` 0–1, `maxAttempts` 0–100, and
  `stuckMode` must be `""`, `parked` or `retry-storm`.
- **Every chaos lever is refused with 403 unless `CHAOS_ENABLED=1`**:
  `stuckMode`, `failureRate > 0`, a non-default `taskQueue`, and on `/agent`
  `loopForever`, `failToolRate > 0` and an unknown provider. The code defaults
  to off, so a copied handler does not ship a remote "make Workflows that never
  end" switch; `demo/docker-compose.yml` turns it on, because breaking things is
  what the lab is for. Refused rather than silently zeroed: a load test whose
  chaos had been quietly stripped would report a healthy system for the wrong
  reason.

**Still open, by design:** the API authenticates nobody. With chaos on, anyone
who can reach 8081 can still start never-ending Workflows. Since D2 that means
anyone on this host. Errors are still returned verbatim on the Temporal path
(`err.Error()`), disclosing internal addresses.

Do not copy this handler into a service without authentication in front of it.

---

### <a id="d12"></a>D12 — `/agent` was a denial-of-wallet endpoint · **High** · **fixed**

`demo/app/api.go` (`/agent`), `agent_workflow.go`, `agent-python/agent.py`.
Found by the 2026-12-13 audit (H1).

With a provider key set on the agent Worker, anyone who could reach 8081 could
send any provider, model, effort, prompt and `maxIterations`. There was a
default but **no ceiling** on iterations, and every iteration re-sends the
whole conversation, so input tokens grow roughly quadratically. The Python
Activity had the same gap (`recursion_limit = max_iterations * 2`, model string
trusted), and nothing at all sits in front of it.

The offline mock is the default provider, which is why this was High and not
Critical.

**Fixed**, at every place the money can be spent, not only at the edge — a
Workflow started directly against the Frontend never passes through the API:

| Limit | API (`limits.go`) | `AgentWorkflow` | `InvokeModel` | Python Activity (`limits.py`) |
|---|---|---|---|---|
| `maxIterations` ≤ 12 | 400 | non-retryable `bad_request` | — | `bad_request` |
| prompt ≤ 8000 bytes | 400 | non-retryable `bad_request` | — | `bad_request` |
| model in allow-list | 400 | — (env-dependent; see below) | non-retryable `bad_request`, before any provider call | `bad_request` |
| provider known | 400 (chaos: allowed, no call made) | — | `bad_request` | `bad_request` |
| `effort` known value | 400 | — | — | — |
| `failToolRate`, `loopForever` | 403 unless `CHAOS_ENABLED=1` | — | — | 403-equivalent unless `CHAOS_ENABLED=1` |

The **model allow-list** is the priced models in `agentPricing` (an unpriced
model is costed at $0, so it is also invisible on the cost panel), plus
`AGENT_ALLOWED_MODELS`, plus — in the Workers — their own `ANTHROPIC_MODEL` /
`OPENAI_MODEL` defaults. It is checked in the Activity rather than the Workflow
because it depends on the Worker's environment, and a Workflow check would make
replay depend on which Worker replays. The iteration and prompt checks are
constants and sit behind `GetVersion("agent-input-limits")`, so an in-flight run
started before the change replays on the old path instead of failing with a
non-determinism error.

Two related fixes in the same change:

- `classifyLLMError` / `classify_error` did not recognise the `bad_request: …`
  errors this code raises itself (unknown provider, now disallowed model), so
  they classified as `unknown` — **retryable** — and each was retried three
  times. Both languages now match `bad_request`, with parity cases.
- `InvokeModel` records a refused model under the fixed label `not_allowed`,
  not the caller's string, so a caller cannot mint one metric series per
  request.

**Still open:** no authentication and no per-caller token budget. The limits cap
the cost of one run; they do not cap how many runs an anonymous caller starts.
That is what loopback binding (D2) is for in the lab, and what authentication
must be for anything else. Provider keys are still passed as container
environment variables.

---

### <a id="d11"></a>D11 — Nexus callbacks accept any host, in cleartext · **Medium** · demo-only

`demo/temporal/dynamicconfig/development.yaml`

```yaml
component.callbacks.allowedAddresses:
  - value:
      - Pattern: "*"
        AllowInsecure: true
```

This is the allow-list the server checks before accepting a Nexus Operation
callback URL. As set, it is the most permissive configuration available:

- **`Pattern: "*"`** accepts a callback to *any* host. Combined with the ability
  to register an Endpoint — which on this stack is unauthenticated, per D2 —
  it is a server-side request forgery primitive: the cluster will issue requests
  to a destination of the caller's choosing.
- **`AllowInsecure: true`** accepts plaintext HTTP, so Operation results —
  business payloads — travel unencrypted and are open to interception and
  tampering.

Temporal's own documentation restricts both to development, and this repo's
cluster terminates no TLS, so `AllowInsecure: false` would break the demo rather
than secure it. It is set this way knowingly.

**Mitigation** — for anything beyond a laptop, narrow the pattern to hosts you
control and turn insecure callbacks off once TLS terminates in front of the
frontend:

```yaml
component.callbacks.allowedAddresses:
  - value:
      - Pattern: "*.example.com"
        AllowInsecure: false
```

On Server 1.30.X and later this key is superseded by
`component.nexusoperations.useSystemCallbackURL: true`, which removes the
hand-written URL and its allow-list from the picture entirely — the better
answer where the version allows it. See `demo/docs/NEXUS.md`.

---

### <a id="p1"></a>P1 — The monitor cannot talk to a secured cluster · **Medium** · **fixed**

The `client.Dial` call in `monitor/cmd/monitor/main.go` (as assessed):

```go
c, err := client.Dial(client.Options{
    HostPort:  cfg.Deployment.Address,
    Namespace: cfg.Deployment.Namespace,
    Logger:    log,
})
```

No `ConnectionOptions.TLS`, no `Credentials`. And `monitor/Dockerfile` builds on
bare `alpine:3.21` **without `ca-certificates`** — so even outbound TLS would
fail certificate verification (`demo/app/Dockerfile` installs the CA bundle;
this one does not).

This service is documented as production-facing, and `terraform/` exists to
provision Temporal Cloud namespaces. As shipped the monitor can only reach a
plaintext, unauthenticated Frontend. The security concern is not the missing
feature, it is the workaround it invites: an operator who needs this working
against a real cluster will reach for a plaintext tunnel or an
`InsecureSkipVerify` patch.

**Fix** — add `ca-certificates` to the runtime image, and plumb API-key and
mTLS options through `Deployment` config. Until then, treat the monitor as
same-network-only and say so in its runbook.

**CA bundle: fixed** (audit M10). `monitor/Dockerfile` now installs
`ca-certificates` and builds with the same `-mod=readonly -trimpath` flags as
`demo/app`. Verified: `/etc/ssl/certs/ca-certificates.crt` present in the
image, process runs as uid 10001.

**TLS and credentials: fixed** (audit M5, 2026-12-13). `deployment.tls` (CA
file, client cert and key, server name) and `deployment.api_key_env`
configure the Temporal client. The config holds the environment variable's
**name**, never the key. Validation refuses `kind: cloud` without TLS and a
credential, an API key over plaintext, and TLS file settings that would be
ignored because `tls.enabled` is off. `InsecureSkipVerify` is never set; a
private CA goes in `ca_file`. Plaintext stays the default for a local
self-hosted cluster, and the first log line names the transport in use.
budget-derive takes the same settings as flags. The TLS paths are covered by
unit tests only: nothing here runs a TLS Frontend to dial.

---

### <a id="p2"></a>P2 — Provider lock files are gitignored · **Medium**

`.gitignore:` `**/.terraform.lock.hcl`

`.terraform.lock.hcl` is the *opposite* of a build artefact: it records the
**checksums** of every provider, so `terraform init` fails if a published
provider version is ever republished with different bytes. Ignoring it discards
that supply-chain guarantee, and every `init` re-resolves whatever the registry
currently serves.

This was almost certainly collateral from the fix for the 776 MB provider binary
that got committed (the comment in `.gitignore` records that incident). The
directory `**/.terraform/` is the artefact and must stay ignored; the lock file
should be committed.

**Fix** — remove the `**/.terraform.lock.hcl` line and commit the lock files.

**Fixed** (audit M13). Both ignore rules are gone and every root — the twelve
under `terraform/` and `aws/` — has a committed lock file with `h1:` hashes for
`linux_amd64`, `linux_arm64`, `darwin_arm64` and `darwin_amd64`. CI runs
`terraform init -lockfile=readonly`, so a missing lock or a provider change
without `terraform providers lock` fails the build. The CI Terraform version is
pinned to 1.15.8, the version `cloudshell.sh` installs.

Still open: module sources (`terraform-aws-modules/*`) are range-pinned
(`~>`), and lock files do not cover modules. To change a provider:

```bash
terraform init -upgrade
terraform providers lock -platform=linux_amd64 -platform=linux_arm64 \
  -platform=darwin_arm64 -platform=darwin_amd64
```

---

### <a id="p3"></a>P3 — `*.tfvars` was not gitignored · **Medium** · **fixed**

`.tfvars` is where Terraform users conventionally put values that vary per
environment, which in practice is where secrets land.

Investigating this turned up a **pre-existing bug** rather than a leak. The two
files at `terraform/patterns/01-environment-promotion/envs/{dev,prod}.tfvars`
exist on disk but were **never committed** — `terraform/.gitignore` had been
swallowing them. Meanwhile the header comment of that pattern's `main.tf` tells you to run:

```
terraform apply -var-file=envs/prod.tfvars
```

So a fresh clone got a pattern whose own documented command fails on a missing
file, and whose entire point — dev and prod differing in *data* rather than in a
forked configuration — was invisible. Both files are benign: environment names,
regions, search attributes and tags, no credentials.

**Fixed** — `*.tfvars`, `*.auto.tfvars` and `*.tfvars.json` are now ignored,
with those two files re-included by explicit negation. The negation had to go in
`terraform/.gitignore` rather than the root one: a nested `.gitignore` takes
precedence over a parent, and `terraform/.gitignore` already carried its own
`*.tfvars` rule, so a root-level negation was silently overridden.

Note the consequence: adding a *third* environment to that pattern
(`envs/staging.tfvars`) will be ignored by default. That is the safe direction
to fail, but `git add -f` is then required deliberately.

---

### <a id="p4"></a>P4 — API key tokens live in Terraform state · **Medium** · documented

`temporalcloud_apikey.token` is a real credential, and Terraform writes resource
attributes to state in plaintext. `terraform/patterns/04-split-ownership/platform/main.tf`
already says so and recommends `encrypt = true` on the S3 backend, and
`terraform/patterns/03-credential-rotation` is built around the problem. Good.

Restated here because it is the highest-value target in the whole repo: **state
access is credential access.** Encrypt the backend, restrict `s3:GetObject` on
the state bucket to the CI role, enable state locking, and never run these
configurations with a personal account that also has read access to the bucket.

---

### <a id="p5"></a>P5 — Confused-deputy protection is opt-out · **Medium** · **fixed** (opt-out is explicit)

`aws/terraform/export-sink/main.tf` adds the `sts:ExternalId` condition only
when `var.external_id != null`, and the variable has no default. The
documentation calls it "strongly recommended".

Temporal Cloud assumes your role from **its** account, using intermediary roles
shared across customers. Without an ExternalId, the trust policy says "any
principal in that set may assume this role" — the textbook confused-deputy
setup, where knowing your role ARN is most of the attack.

The rest of this module is well built: public access blocked, SSE enabled,
versioning on, `prevent_destroy`, least-privilege write policy scoped to the one
bucket, KMS grants conditional. This is the one gap.

**Fix** — make `external_id` required (drop the null default), or add a
`precondition` that fails the plan when it is unset.

**Done (2026-12-13 audit, M19), with one deviation.** `external_id` is now a
required input with no default and must match AWS's ExternalId format. Opting
out means `external_id = null` **and** `acknowledge_no_external_id = true`,
which shows up in review. Principals must be IAM role ARNs: `*` and account
roots are refused at plan. The audit asked for a mandatory value of at least
16 characters. That was not done because Temporal's export-sink API has no
ExternalId field (checked with `terraform providers schema -json`: the `s3`
block is `aws_account_id`, `bucket_name`, `kms_arn`, `region`, `role_name`).
The value has to come from Temporal's CloudFormation trust policy, so a
guessed one would make every AssumeRole fail and stop export silently.
`tests/sink.tftest.hcl` pins all of this, and CI runs it.

---

### <a id="p8"></a>P8 — Go standard-library vulnerabilities · **Medium** · upstream

`govulncheck` against the toolchain the images actually build with
(`golang:1.25-alpine` → go1.25.12):

| Module | Reachable | IDs |
|---|---|---|
| `demo/app` | **6** | GO-2026-6218, GO-2026-6091, GO-2026-6090, GO-2026-6089, GO-2026-5972, GO-2026-5026 |
| `monitor` | **4** | GO-2026-6091, GO-2026-6090, GO-2026-6089, GO-2026-5972 |

Every reachable finding is in the Go standard library, and **every one is fixed
in go1.25.13**. Nothing is reachable in this repository's own code or in any
third-party module (a further 1-2 per module exist in required modules but are
not called).

Most relevant to what this repo does: GO-2026-6089 (`ReadHeaderTimeout` not
applied during the unencrypted HTTP/2 check) touches the metrics and pprof
listeners directly, and GO-2026-6218 (quadratic `net/url` path resolution) is
reachable from any HTTP handler.

**Fix** — rebuild. `golang:1.25-alpine` is a floating tag, so
`docker compose build --no-cache` picks up 1.25.13 as soon as it is published,
with no file change. Verify with the scan command in §5. This is also the
counter-argument to pinning that base image by digest (D10) — see the trade-off
recorded there.

**Fixed 2026-10-16 — measured, not assumed.** By then the picture had grown: a
re-scan (host go1.26.5) found `demo/app` 17 stdlib + 5 `golang.org/x/net`, and
`monitor` 13 stdlib + 4 `x/net` + 1 `google.golang.org/grpc` (GO-2026-6348,
still at v1.82.1 on main). The `x/net` findings are third-party, so the claim
above that nothing was reachable outside the standard library was no longer
true.

Rebuilding alone could not fix it. **Every fixed `x/net` release (v0.60.0+)
declares `go 1.26.0`**, and the images built on `golang:1.25-alpine` with
`GOTOOLCHAIN=local` — so bumping `x/net` without moving the builder breaks
every image build. Both together:

- `x/net` → v0.61.0 in `demo/app` and `monitor`; `grpc` → v1.83.1 in `monitor`
- `go` directive → 1.26.0; builders → `golang:1.26-alpine` (go1.26.9)

`govulncheck` inside `golang:1.26-alpine` (the images' own toolchain):
**`demo/app` 0, `monitor` 0.** Images rebuilt and the stack re-verified.

**Regressed, then re-fixed 2026-12-13.** The non-blocking stdlib gate and a
missing module let it drift again: govulncheck v1.11.0 found reachable
third-party advisories in **every** Go module — `go.opentelemetry.io/otel`,
`otel/sdk`, `otel/trace` (GO-2026-6974, GO-2026-6975) in `demo/app`;
`golang.org/x/net` (GO-2026-7052) in all four; and in `tools/k6protoset`, which
CI never scanned, `x/net` v0.48.0 and `grpc` v1.79.3 (GO-2026-6611, -6612,
-6603, -6617, -6348, -6061). `main`'s own CI was already red on it. Bumped to
OTel v1.47.0, `x/net` v0.64.0, `grpc` v1.83.1. Inside `golang:1.26-alpine`
(go1.26.12): **0 reachable in all four modules**, stdlib included. The k6
protoset rebuilds byte-identical. CI now scans `tools/k6protoset` and fails on
stdlib findings too (see the CI gates change).

---

### <a id="p9"></a>P9 — Mutable refs where code runs with privilege · **Medium** · **fixed**

Found by the 2026-12-13 audit (M12, M17).

- **GitHub Actions** were pinned by tag (`actions/checkout@v4`), and
  `ludeeus/action-shellcheck` by `@master`. A moved tag or branch runs
  arbitrary code in CI. Every `uses:` is now a full commit SHA with the
  release in a comment (`@11d5960… # v4.4.0`), resolved from each action's
  latest release in the same major. The shellcheck action moved from `master`
  to release 2.0.0; `master` was two commits ahead, touching only its own
  tests and README.
- **`aws/eks-selfhosted/scripts/cloudshell.sh`** cloned `main` and ran
  Terraform, Helm and kubectl with the console user's credentials — admin on
  the account, cluster-admin afterwards. A force-push to `main` was account
  compromise for the next person to run `up`. It now defaults to a pinned
  commit (`PINNED_REF`), fetches it by SHA, and refuses to run if `HEAD` is not
  exactly that commit. A branch or tag in `REPO_REF` is refused unless
  `ALLOW_MUTABLE_REF=1`.

The CI `hygiene` job fails if any `uses:` is not a 40-hex SHA with a version
comment, or if `PINNED_REF` is not a full SHA.

**Still open.** The README's `curl` fetches the script itself from `main`;
pin the URL to a reviewed SHA to close that too (the README says so). The
Terraform, Helm and kubectl checksums come from the same origin as the
binaries, so they detect corruption, not a compromised release host; HashiCorp's
signed `SHA256SUMS.sig` is not yet verified. Bump `PINNED_REF` deliberately,
in its own reviewed change.

---

### <a id="p10"></a>P10 — CI gates that could not fail · **Medium** · **fixed**

Found by the 2026-12-13 audit (L15). Three gates looked blocking and were not:

- **shellcheck** ran with `continue-on-error: true`, so it could never fail
  the build. Removed, after confirming the tree is clean at `severity: error`
  with shellcheck 0.11.0 (the version the action installs).
- **govulncheck** ran `govulncheck ./... || true` and failed only on
  third-party findings; standard-library findings were reported and ignored,
  and `go install …@latest` floated. It is now fully blocking, pinned to
  v1.11.0, and runs on the latest Go 1.26.x — the toolchain
  `golang:1.26-alpine` gives the images — so a stdlib finding that fails CI is
  one the images also have. This is what turned up the regression recorded
  under P8.
- **`tools/k6protoset`** was in neither the Go matrix nor the govulncheck
  matrix, so it was never built, vetted or scanned. It had seven reachable
  advisories. Added to both.

No `continue-on-error` or `|| true` remains in a gate.

---

### <a id="p11"></a>P11 — Images nobody scanned · **Medium** · **fixed**

Found by the 2026-12-13 audit (M16, L14). CI built none of the six
Dockerfiles, so nothing linted or scanned what actually runs. The first Trivy
0.77.0 pass (`--severity HIGH,CRITICAL --ignore-unfixed`) found fixable
findings in **every** image:

| Image | What was in it | Fix |
|---|---|---|
| `demo/app`, `demo/lab`, `monitor` | Alpine busybox (CVE-2026-140044); `klauspost/compress` v1.19.1; `grpc` v1.83.1 (CVE-2026-84445) | `apk upgrade` in the build; compress v1.20.2, grpc v1.83.2 |
| `demo/agent-python` | `temporalio` 1.32.0, whose wheel bundles the Rust `zip` crate 8.6.0 (CRITICAL, CVE-2026-115905); Debian glibc, OpenSSL, zstd | `temporalio==1.38.0` (zip 9.9.0); `apt-get upgrade` |
| `demo/lab/pyworker` | `temporalio` 1.34.0 (same `zip` crate); Debian base | same |
| `demo/lab/javaworker` | Jackson 2.14.2 (8 findings) and Guava 32.0.1, both transitive through the SDK; Ubuntu glibc | `jackson-bom` 2.18.11 and Guava 33.7.2 in `dependencyManagement`; `apt-get upgrade` |

After the fixes all six rebuild, Trivy exits 0 on each, the Java build's
`TuningFlagTest` passes against the overridden Jackson/Guava, and both Python
images import their Worker modules on 1.38.0.

Every image now runs as `USER 10001` rather than a named user. A name cannot
be checked by Kubernetes `runAsNonRoot` without the image's `/etc/passwd`
(hadolint DL3066), so a named non-root user is rejected there as unverifiable.

CI's `images` job runs per Dockerfile: hadolint v2.16.1 at
`--failure-threshold warning` (accepted rule exceptions and their reasons in
`.hadolint.yaml`), `docker build --pull`, then Trivy on a `docker save`
tarball, which fails on any fixable HIGH or CRITICAL. Both tools run from
images pinned by digest, not third-party actions (P9), and Trivy never gets
the Docker socket.

**The Python lab figures in `demo/lab/README.md` were measured on 1.34.0** and
have not been re-measured on 1.38.0.

---

### <a id="d14"></a>D14 — Unauthenticated writes into the telemetry stores · **Medium** · partly fixed

Found by the 2026-12-13 audit (M8). The repo's subject is SLOs, and every
store an SLO is computed from accepted unauthenticated writes: Prometheus ran
with `--web.enable-lifecycle` (`POST /-/quit`, `/-/reload`) and
`--web.enable-remote-write-receiver` (anyone can write a series, including a
fake SLI); Loki runs with `auth_enabled: false`; the collector accepts any
OTLP.

- `--web.enable-lifecycle` is **removed**. Nothing in the demo called it;
  config changes now need `docker compose restart prometheus`.
- The remote-write receiver is **kept**: Tempo's metrics generator and
  `make k6-tuning` write through it. Loki push and OTLP are the ingestion
  paths themselves.
- What makes the remaining three acceptable here is D2: 9090, 3100, 4317,
  4318 and 8889 are published on loopback only, so the writer has to be on
  this machine or on the Compose network already.

**Do not copy these flags to a shared Prometheus or Loki.** Put
authentication in front of push and remote-write, or turn them off.

---

### <a id="d15"></a>D15 — Logs reached Loki unredacted · **Medium** · **fixed**

Found by the 2026-12-13 audit (M9). The collector deleted three exact
span-attribute keys (`temporalPayloads`, `temporalWorkflowInput`,
`temporalWorkflowResult`); logs had no equivalent; and Tempo accepted OTLP on
4317 and 4318, so a sender could bypass the collector's redaction.

- **Logs.** `loki.process` now redacts before it parses anything: bearer
  tokens, `sk-…` API keys (Anthropic and OpenAI), `key=value` /
  `"key": "value"` for `api_key`, `password`, `secret` and `token`, and email
  addresses. Verified by running the real `loki.process` block in Alloy
  v1.5.1 over sample lines: all four secret shapes and the email come out as
  `<redacted>`; `input_tokens=812 max_tokens: 1000` and level extraction are
  untouched.
- **Spans.** The three exact keys stay and a case-insensitive pattern is
  added (`payload|prompt|completion|messages|secret|passw|authorization|
  bearer|cookie|api_key|access_token|…`). It deliberately does not match a
  bare `token`, which would delete `gen_ai.usage.input_tokens`. Checked with
  Go's `regexp` (the engine the processor uses) against 19 real keys: every
  secret-shaped key is deleted; workflow/run/activity IDs, `service.name`,
  `error.type` and the token counts survive. `otelcol validate` passes.
- **Tempo** listens for OTLP gRPC only (the collector's exporter); the unused
  HTTP receiver is gone.

Pattern redaction is a net, not a guarantee. The control is not logging
secrets in the first place.

---

### <a id="p12"></a>P12 — Clients that could only speak plaintext · **Medium** · mostly fixed

Found by the 2026-12-13 audit (M5). Every client here dialled Temporal with an
address and nothing else. That is right for the Compose network (D9) and wrong
for what people copy: pointing the Python agent at Temporal Cloud or an mTLS
cluster meant editing code, and an `https://` OTLP endpoint was silently
downgraded by a hard-coded `insecure=True`.

**Python agent Worker** (`demo/agent-python/worker.py`): `TEMPORAL_API_KEY`,
`TEMPORAL_TLS`, `TEMPORAL_TLS_CA`, `TEMPORAL_TLS_CERT`/`_KEY`,
`TEMPORAL_TLS_SERVER_NAME`. An API key turns TLS on; an API key with
`TEMPORAL_TLS=false` is **refused at start-up**, not warned about. OTLP is
plaintext only for an `http://` endpoint. `test_runtime.py` covers the six
cases in the image.

**Lab Python Worker** (`demo/lab/pyworker`): the same variables and the same
refusal, in `labsettings.py`, with dependency-free tests run in CI.
**Lab Java Worker**: warns at start-up when it dials a non-local address in
plaintext. The Go lab controller and Worker stay plaintext-only; they exist to
talk to the Compose Frontend.

Plaintext is still the default everywhere, because the Compose Frontend is
plaintext.

---

### Low-severity findings

<a id="d7"></a>**D7 — Missing HTTP server timeouts · fixed.** `demo/app/api.go` and
`monitor/cmd/monitor/main.go` set only `ReadHeaderTimeout`; the lab controller
used bare `http.ListenAndServe`, with no timeouts at all. All three now set
read-header, read, write and idle timeouts. Where a handler legitimately runs
long it lifts its own write deadline with `http.ResponseController` — the
lab's `/api/stream` (SSE) and `/downstream` — rather than the server running
without one. The monitor's `/metrics` also caps in-flight scrapes at 10 with a
20 s handler timeout. The pprof listener deliberately has no `WriteTimeout`
(`/debug/pprof/profile?seconds=N` refuses any N above it); it is bounded by
being loopback-only (D8).

<a id="d8"></a>**D8 — pprof bound `0.0.0.0` in-container · fixed.**
`demo/app/api.go` and `worker.go` called
`startPprofServer("0.0.0.0:" + env("PPROF_PORT", "6060"))`. 6060 was never
published, but any container on `tobs` — and on Kubernetes, any pod without a
NetworkPolicy — could pull heap profiles (payloads, prompts, the API key on the
K8s Worker) or pin a CPU with `/debug/pprof/profile`. It now binds
`127.0.0.1` (override with `PPROF_ADDR`); `docker compose exec` and
`kubectl port-forward` both still reach it.

<a id="d13"></a>**D13 — Lab controller input and origin · Medium · fixed.**
`demo/lab/controller.go`. Found by the 2026-12-13 audit (M2, M3).
`GET /downstream?lane=go&ms=2147483647` held a downstream slot for 24 days,
and the limiter's `sync.Cond` wait could not be abandoned, so callers who had
gone away stayed queued. `ms` is now validated to 0–60000 (the same bound the
lane config uses) and the limiter is channel-based, so a cancelled request
leaves the queue immediately. Separately, the JSON-only rule on mutating routes
blocks cross-site form posts but not **DNS rebinding**, where the attacker's
page becomes same-origin with `127.0.0.1:8095`; the controller now answers only
to `localhost`, `127.0.0.1`, `::1`, `lab-controller` and `LAB_ALLOWED_HOSTS`,
and returns 421 otherwise. It also defaults to listening on `127.0.0.1`
(`LISTEN_ADDR`); Compose sets `:8095` because the Workers reach it over the
Compose network. Still unauthenticated: anyone on this host can drive it.

<a id="d9"></a>**D9 — Plaintext OTLP.** `demo/otel/collector.yaml` sets
`exporters.otlp/tempo.tls.insecure: true`. Compose-network-internal, so
demo-appropriate. Enable TLS when the collector and backend are on different
hosts.

<a id="d10"></a>**D10 — Images pinned by tag, not digest.** All eleven images use
`${VAR:-version}` tags. Tags are mutable, so a rebuild can silently pull
different bytes. Deliberate: it is also what lets a rebuild pick up the Go
patch release that fixes P8 without a code change. Digest-pin for production, keep tags
for the lab. CI now scans every built image on each push (P11), which is the
scanner that tells you when a tag has moved under you. Dependabot (`docker`)
proposes base-image bumps.

<a id="p6"></a>**P6 — S3 controls not fully closed · partly fixed.** `aws/terraform/export-sink`
had no bucket policy denying `aws:SecureTransport: false`, and no server access
logging. Both are standard CIS controls for a bucket holding audit data. The
bucket now has a `Deny` on non-TLS requests, merged into the existing policy,
and aborts multipart uploads left unfinished for seven days (audit L33). Those
uploads are otherwise invisible and billed forever. **Still open by
decision:** a required KMS key, Object Lock (immutability of the audit
record) and server-access logging. Each needs a cost or retention decision.

<a id="p7"></a>**P7 — Kubernetes hardening gaps · fixed.** `aws/k8s/worker/worker-deployment.yaml`
sets `runAsNonRoot`, `allowPrivilegeEscalation: false`, `readOnlyRootFilesystem`
and `drop: ["ALL"]` — good. Missing: `seccompProfile: {type: RuntimeDefault}`,
any NetworkPolicy restricting egress to Temporal and the collector, and a
writable `emptyDir` at `/tmp` (with `readOnlyRootFilesystem: true`, a Go process
that needs scratch space will fail at runtime, and the tempting "fix" is to
remove the read-only flag).

**Fixed (2026-12-13 audit, L25).** The Worker manifest now sets the
`RuntimeDefault` seccomp profile, mounts no Kubernetes API token, and gives the
read-only root filesystem a writable `/tmp` emptyDir. `networkpolicy.yaml`
admits only Prometheus on the metrics port. Egress is limited to DNS,
Temporal, the AWS APIs and the telemetry backends. Like every NetworkPolicy
on EKS, it is enforced only when VPC CNI's policy agent is on. The API key is
still an environment variable (see P12).

<a id="d16"></a>**D16 — Raw error text to anonymous callers · fixed.** With
`wait:true`, `/orders` and `/agent` returned `err.Error()` from `run.Get`: the
whole failure chain, including provider error bodies (request ids, org and
model names) and Temporal addresses (audit L3). They now return a class
(`workflow failed: <ApplicationError type>`, `workflow timed out`, …) and the
Workflow ID; the detail is logged server-side under that ID.
`public_errors_test.go` asserts that a secret-shaped failure never reaches the
body, through the real handler. Reverting the change fails it.

<a id="d17"></a>**D17 — Per-process chaos knob · fixed.** The LangChain
Activity assigned a module global `_fail_tool_rate` on entry, so with 50
concurrent Activities the last starter set the failure rate for every run in
flight (audit L10). It is a `ContextVar` now; LangChain copies the context
into the thread that runs a sync tool. Measured in the image: a chaos run at
rate 1.0 and a concurrent clean run failed 50/50 and 0/50. The knob was
already gated on `CHAOS_ENABLED=1` (D12).

**Request-controlled model label · already closed by D12.** The audit's L11
(a caller-chosen model string minting a metric series per request) cannot
happen since D12: both entry points refuse a provider outside
`anthropic`/`openai` and a model outside the allow-list before anything is
recorded, and the Go side labels a refused model `not_allowed`.

<a id="d18"></a>**D18 — Lab controller resource bounds and browser headers · fixed.**
Audit L4, L5, L13 and the lab part of L3. The controller is unauthenticated
and loopback-only (D13); these bound what one local caller or a bad Worker can
make it do.

- `/api/stream` allows 16 subscribers, then 503 with `Retry-After`. Each one
  costs a full history marshal per tick.
- `/api/report` takes at most 64 KiB, a validated `workerId`, and 32 Workers
  per lane. Expired seats are reclaimed, so a restarted Worker is never
  locked out.
- `/api/burst` allows one burst in flight per lane, then 429. Concurrent
  calls used to multiply the 2000-start clamp, and the idle auto-pause
  (added after a lane filled the disk) stops only the rate loop.
- The public snapshot says "server metrics unavailable" instead of the raw
  Prometheus error, which carried its internal URL. The detail is logged once
  when the failure starts and once when it clears. Malformed bodies get a
  fixed message.
- The UI inserts preset titles and diagnosis lines as text, not HTML. Every
  response carries a CSP whose `script-src` is the SHA-256 of the page's
  inline script, computed from the embedded file at start-up so it cannot
  drift. It also sends `nosniff`, `no-referrer` and `X-Frame-Options: DENY`.
  `style-src` keeps `'unsafe-inline'` for `style=""` attributes; CSS cannot
  run code.

Verified on an isolated network with 300 Python and 20 Java Workflows, all
completed. A second burst got 429, a bad `workerId` 400, a 100 KiB report
413, and the stream carried no `prometheus:9090`. **Not verified in a real
browser:** a unit test proves the served hash matches the page's script, but
nobody has loaded the page under the policy.

<a id="d19"></a>**D19 — Java tuning flag ceilings · fixed.** The flag
accepted any positive value (audit L12). Each busy slot and Workflow thread
is a platform thread with about 1 MB of stack outside the heap, so one typo in
a ConfigMap OOM-killed the pod into a crash loop. Now more than 64 pollers,
2000 slots or 5000 Workflow threads is a validation error. `TuningFlagTest`
has 12 tests, run in the image build.

<a id="d20"></a>**D20 — Python lab Worker settings · fixed.** `CONTROLLER_URL`
must be http or https, with host and port only, and `LANE` must match
`^[a-z0-9-]{1,32}$` (audit I4). Before, `urlopen` would follow `file:`, and a
newline in `LANE` went straight into a raw HTTP request line. Both are
operator-set, so this guards against a bad deploy, not a remote attacker.

<a id="p13"></a>**P13 — Monitor exposure and input handling · fixed.** Audit
L6–L9.

- **Listen address.** `/metrics` is unauthenticated and names every
  workflow type, task queue, budget and compliance figure. The `-listen`
  default is now `127.0.0.1:9111`, so a container must opt in to all
  interfaces. Compose already passes `-listen=:9111` and publishes on
  loopback.
- **Visibility quoting.** `quote()` escaped `'` but not `\`, so a value
  ending in `\` escaped its own closing quote. It now escapes both, with
  tests for `a\` and `a\'b`. Config also restricts workflow type and task
  queue names to `^[A-Za-z0-9_.:/-]{1,255}$`. The queries are count-only, so
  the effect was a miscount or a query error, not data access.
- **budget-derive.** Workflow type names come from the server, so whoever
  can start a Workflow chooses one. They were written with `Fprintf("%s")`,
  so a newline, `#` or `: ` could add keys to the generated config. Every
  value is now a marshalled YAML scalar, and names the config would reject
  are dropped with a warning. A round-trip test pins it.
- **Bounds.** At most 8 buckets, with values 1–100; budget and `slo_window`
  at most 366 days. A duration that overflows int64 nanoseconds (e.g.
  `99999999999w`) is rejected at parse time instead of wrapping.

Reverting the quoting or the YAML marshalling fails the new tests. The demo
config still loads.

<a id="p14"></a>**P14 — Python dependencies without hashes · fixed (Python).** Audit
M14. `requirements.txt` pinned 8 direct packages. LangChain pulled about 50
more, resolved fresh at every build, so two builds a month apart could differ
and a compromised release of any of them would install silently. Both
Python images now install a `requirements.lock` generated by
`uv pip compile --universal --generate-hashes`, with `pip install
--require-hashes --no-deps`. The agent lock has 60 pins and 1460 hashes; the
lab Worker's has 5 pins and 22. Verified on the host: each lock installs with
hashes required for both `x86_64` and `aarch64` manylinux targets on Python
3.12. CI's parity job installs the same locks, and the hygiene job fails if a
pin in `requirements.txt` and its lock disagree (tested both ways).
**Not done:** `maven-enforcer-plugin` and checksum policy for the Java lab
Worker. Its build could not be re-run to prove them (the Docker VM disk was
full), and a Maven change that is not built is not a fix. Not verified: the
two Python images were not rebuilt with the lock, for the same reason.

<a id="p15"></a>**P15 — Self-serve module injection · fixed.** Audit M21.
`team_name`, `namespace` and `task_queues` are spliced into PromQL, LogQL and
the dashboard JSON. A quote or backslash broke out of the matcher, and a task
queue of `.*` widened the alerts to every queue on the platform. All three
are now validated against strict character sets. A platform-owned
`allowed_namespaces` list bounds which namespace a team's dashboard and
alerts may read, and a precondition refuses any other. **Breaking:** callers
must now pass `allowed_namespaces`; `examples/04-self-serve` does. The
dashboard's backslash escaping was also wrong and now uses `jsonencode()`. A
`terraform test` pins the rendered matcher and every refusal; restoring the
old escaping fails it.

<a id="p16"></a>**P16 — Terraform input validation · fixed.** Audit L28, L30, I8.
- **Credential rotation** (`patterns/03`): an expiry must be RFC3339, in the
  future, at most `max_key_lifetime_days` (default 90) away, and different
  from the other slot. Identical expiries would retire both keys at once.
  The clock checks are preconditions against `plantimestamp()`, so an
  expired slot fails the next plan, which is the prompt to rotate.
- **team-onboarding**: account Admin now needs `allow_admin = true` from the
  platform. The new test also exposed a pre-existing bug: an Admin member
  never planned, because the module always sent namespace permissions and
  the provider refuses them for an Admin. Fixed.
- **namespace**: an `http://` codec server is refused, because the UI sends
  decoded payloads (and optionally session credentials) to it. A namespace
  with no authentication method is refused. API keys plus mTLS together need
  `allow_dual_auth = true`.

<a id="p17"></a>**P17 — Self-hosted EKS hardening · partly fixed.** Audit M18 (partly),
L21, L22, L24, L32, L34. None of this has run on a real cluster; every check
below is offline.

- **NetworkPolicies, opt-in** (M18): set `NETWORK_POLICIES=1` and
  `enable_network_policy = true` in Terraform. Then only pods in namespaces
  labelled `temporal-selfhosted/client=true` reach the frontend, and
  Prometheus reaches only the metrics ports. Both default off: VPC CNI
  enforces nothing without its policy agent, and a policy applied without it
  looks like protection and is not. **Still open:** frontend mTLS and an
  authorizer. Any pod in a labelled namespace has full access.
- **Pod Security** (L24): `temporal` enforces `baseline` and warns and audits
  at `restricted`. `monitoring` is warn and audit only, because
  node-exporter needs host access.
- **DB bootstrap Job** (L22): the app password is read with `\getenv`, not
  passed on psql's command line where `/proc/<pid>/cmdline` showed it. The
  Job refuses to run if the password is unset. It runs with no SA token, no
  escalation, no capabilities, RuntimeDefault seccomp and a read-only root.
  Tested against a throwaway Postgres: idempotent, refuses an unset or short
  password, and never stores the variable name as the password.
- **Smoke-test Job** (L21): the same pod hardening, installing into an
  emptyDir as a non-root user. It still installs the SDK from PyPI at run
  time; baking a hash-pinned image is the full fix. The pin moved to
  temporalio 1.38.0 (P11).
- **EKS API allowlist** (L34): nothing wider than a /24. Control-plane log
  types and KMS envelope encryption of Secrets are now explicit, not
  inherited from module defaults. **Breaking:** a wider `EXTRA_ADMIN_CIDRS`
  is refused.
- **CloudShell state bucket** (L32): every call passes
  `--expected-bucket-owner`. Public-access block and versioning are
  re-applied on every run. A TLS-only policy is added unless the bucket
  already has a policy, in which case the script warns rather than
  overwrite it.

Checks: kubeconform v0.8.0 `-strict` (11/11 manifests, including the rendered
Jobs), `terraform test` (EKS 7/7, with a /16 negative case), and shellcheck
0.11.0. The cloudshell.sh bucket logic was exercised with a stubbed `aws`.

<a id="p18"></a>**P18 — CI gaps · fixed.** Audit L16, L17, L35, M16 (SBOM).
- **Secrets in history** (L16). A `secrets` job runs gitleaks v8.30.1
  (pinned by digest) over every commit with `fetch-depth: 0`. The hygiene
  regex knew five patterns. Run locally first: 80 commits, no leaks. The
  only working-tree hits were the ignored, generated `demo/.env` and a
  downloaded module cache. `.gitignore` now covers key and credential
  files (`*.pem`, `*.key`, `*.p12`, `kubeconfig*`, `id_rsa*`, `.netrc`, …);
  `git ls-files -ci` confirms no tracked file is newly ignored. **Also
  do:** enable GitHub secret scanning and push protection on the repository
  (a setting, not a file).
- **Tokens and timeouts** (L17). Every `actions/checkout` sets
  `persist-credentials: false`, so the job token is not left in
  `.git/config` for later steps. No job pushes or fetches. Every job has a
  `timeout-minutes`.
- **IaC scanning** (L35). An `iac` job runs `trivy config` (HIGH/CRITICAL,
  blocking) over Terraform, Kubernetes, Dockerfiles and Compose, plus
  kubeconform `-strict`. It found two, both deliberate in the upstream EKS
  module (public endpoint restricted to `admin_cidrs`; node NAT egress).
  They are accepted in `.trivyignore.yaml` with reasons and an expiry of
  2027-06-13, after which the build goes red until someone re-justifies
  them. Verified: exit 0 with the file, exit 1 without.
- **SBOM** (M16). The `images` job writes a CycloneDX SBOM per image from
  the same tarball Trivy scanned and uploads it as an artifact for 30 days.
  Checked on the `demo/app` image: CycloneDX 1.7, 85 components. Images are
  not published, so there is nothing to sign yet; cosign belongs with a
  publish step if one is ever added.

<a id="d21"></a>**D21 — Load-test target guard; pinned community dashboards · fixed.**
Audit L19, L20.
- `demo/k6/worker-tuning/worker-tuning.js` refuses `TEMPORAL_API_KEY` with
  `TEMPORAL_TLS=false`. Anything but localhost, `temporal` or
  `host.docker.internal` also needs `CONFIRM_TARGET` set to the same
  address, so a stale `TEMPORAL_ADDRESS` in a shell cannot load-test
  production. Checked with `k6 inspect --include-system-env-vars`: both
  refusals fire, and `temporal:7233` (what `make k6-tuning` uses) and a
  confirmed remote both pass.
- `scripts/fetch-community-dashboards.sh` fetches temporalio/dashboards at
  a pinned commit (`4994df2`, master 2026-08-14), not HEAD, and prints it.
  A branch or tag is refused without `ALLOW_MUTABLE_REF=1`.
  `normalize_dashboard.py` refuses a dashboard with a non-core panel type or
  `<script`/`javascript:`/`<iframe`/inline handlers. Upstream at the pin uses
  only row, graph, text and timeseries, and none of the markers. Tested: a
  plugin panel and a script payload are refused (exit 4); the real fetch
  writes the same two dashboards as before.

<a id="d22"></a>**D22 — Values spliced into shell, JSON and PromQL · fixed.** Audit
L18. These are operator inputs, so this is a footgun rather than a remote
hole, but they are the documented interface.
- **Makefile.** `ns-create`, `ns-delete`, `chaos-poller-flood`, `agent`,
  `agent-demo` and `agent-runaway` take values through target-specific
  `export`, as `"$$VAR"`, never as `"$(VAR)"`, which the shell re-parses.
  JSON bodies are built with `json.dumps`. Tested: a `NAME` containing
  `"; touch …; "` arrives as data and runs nothing.
- **`deploy.sh`** reads `.env` as `KEY=VALUE` data instead of sourcing it.
  Tested: `$(…)`, backticks and a bare command line in `.env` stay literal
  or are skipped. The real generated `.env` loads both 32-character secrets.
- **`scale-benchmark.sh`**: `DURATION`, `WARMUP`, `RATE` and `WORKERS` must
  be numbers. `$(( ))` evaluates array subscripts, so `DURATION='a[$(id)]m'`
  would have run `id`.
- **`app-team/scripts/configure.sh` and `conformance-check.sh`**: namespace
  and task queue must match `^[A-Za-z0-9._/-]{1,255}$` before they become
  PromQL label literals. Tested: `ns"} or vector(1) #` and `q\` are refused.
`tctl.sh` already quoted with `printf %q`, and `configure.sh` already passed
values via the environment; both are unchanged.

<a id="d23"></a>**D23 — Container hardening beyond non-root · fixed.** Audit L14.
The nine Compose services built from this repo share an `x-hardened` anchor:
`no-new-privileges`, `cap_drop: [ALL]` and `pids_limit: 4096`. The Java lab
Worker gets 8192, because Docker counts threads and that Worker's thread
ceiling is 5000 + 2000 (D19). The six Go services also get
`read_only: true` with a 64 MiB `/tmp` tmpfs. Python and Java stay writable,
because the JVM writes hsperfdata and the Python core may unpack to `/tmp`.
Third-party images are left alone: several need CHOWN or SETUID at start-up.
`monitor/.dockerignore` keeps `.env`, key files and local configs out of the
build context, since that Dockerfile does `COPY . .`. **Verified** by
running each service with the exact flags `docker compose config` resolves,
against a dev server, using images from an earlier build (the Docker disk
was full, so these were not rebuilt from this tree):
- All six Go services stay up. An order completes, an agent run completes
  in 3 iterations, the Go lab lane completes 20/20, and the monitor serves
  65 samples.
- The Python and Java lab Workers complete 20/20 each.
- No `read-only file system`, `permission denied` or thread-creation errors
  in any log.

<a id="d24"></a>**D24 — Before you wire real tools into the agents · documented.**
Audit L1. The three agent tools (`lookup_order`, `check_inventory`,
`quote_shipping`, in Go and Python) are inert stubs that return constants, so
nothing here is exploitable. The pattern is what people copy. Before a tool
touches real data or changes state:
1. Validate arguments against a schema with types, ranges and patterns
   (`weight_kg` accepts negatives today) and reject, not coerce.
2. Authorize each call against the **caller's** identity, passed through
   the Workflow, never the model's say-so.
3. Put a human approval step (a Signal or Update the Workflow waits on) in
   front of anything that changes state.
4. Cap the final answer's length, and treat it as untrusted output wherever
   it is rendered.
5. Delimit tool output when it goes back to the model, and treat user, tool
   and web content as data. That is defence in depth only: it does not stop
   prompt injection, and 1–3 are the controls.
6. Keep `OPENAI_BASE_URL` operator-set; never let a request choose it
   (SSRF).
OWASP LLM01, LLM05, LLM06.

<a id="d25"></a>**D25 — Workflow history holds prompts in plaintext ·
documented.** Audit L2. Agent prompts, tool arguments and results are Activity
inputs and outputs, so they are stored in Workflow history for the retention
period and shown in the Temporal UI (read-only since D2, but readable). The
OTel side carries only provider, model, tool name, outcome and error type.
For real user data, add a payload codec (`converter.NewCodecDataConverter` in
Go, `PayloadCodec` in Python) that encrypts payloads before they leave the
Worker, and run a codec server for the UI. The demo stays plaintext so its
histories can be read.

---

### <a id="audit-open"></a>What the 2026-12-13 audit left open

Everything below was considered and deliberately not changed in code. Each
has a reason; most need a decision, a cluster, or a repository setting rather
than a file.

| Audit id | What | Why not done here |
|---|---|---|
| M5 (rest) | TLS/API key for `nsctl.sh` and the Go demo app and lab clients | They talk only to the Compose or self-hosted Frontend this repo runs. The clients people copy (monitor, Python Workers, Java) are done (P1, P12) |
| M11 | Digest-pinned Compose images; dated Karpenter AMI alias; cosign | Tags kept on purpose (D10), with Trivy in CI and Dependabot to move them. A dated AMI alias cannot be checked offline, and a wrong one stops node launches |
| M14 (Java) | `maven-enforcer-plugin`, checksum policy | Needs a Java build to prove; the Docker disk was full |
| M16 (rest) | Image signing and provenance | Nothing is published; SBOMs are generated (P18) |
| M18 (rest) | Frontend mTLS and an authorizer on EKS | Needs a CA, cert distribution and a live cluster. Opt-in NetworkPolicies were added (P17) |
| M20 | Remote encrypted backend for every example root | Forces cloud credentials onto `terraform init` for runnable examples; trade-off documented in `terraform/BEST-PRACTICES.md` (P4) |
| M22 (setting) | GitHub Private Vulnerability Reporting | A repository setting; §6 routes to it. **Enable it** |
| L16 (setting) | GitHub secret scanning and push protection | Repository settings. gitleaks runs in CI meanwhile (P18) |
| L36 (setting) | Branch protection requiring review, CI and CodeQL | Repository setting; CODEOWNERS exists |
| L23 | Pin the RDS CA bundle hash; `helm --verify` | AWS rotates the bundle (a pin breaks deploys); the charts ship no provenance files |
| L25 | Worker API key as a mounted file | Application change, paired with M5 |
| L26 | Customer-managed KMS keys and connection logging for RDS | Cost and key-ownership decisions; parameter changes need a reboot |
| L27 | Rotation runbook for the app DB and Grafana passwords | Needs verifying on a cluster |
| L29 | Split-ownership pattern reads all platform state | Pattern redesign (hand-off via SSM or Secrets Manager) |
| L31 | Self-serve folder permissions default open; cluster-wide selectors | Requiring team IDs breaks the documented first apply; selector and RBAC changes need a cluster |
| I2 | Chaos code behind a build tag | Gated at runtime by `CHAOS_ENABLED` (D12); a build-tag split is a larger refactor |
| I3 | Java Prometheus endpoint binds all interfaces | Not published on the host; a pod needs it reachable for scraping |
| I5 | `pip-audit`; dated price table | Trivy scans the installed Python packages in CI (P11) |
| I9 | `-auto-approve` behind a typed prompt | Acceptable as is (typed name, final snapshot) |
| M7 (default) | Anonymous Grafana default **on** | Deviation, explained in D4: loopback-only now, and off breaks every trace link |

---

## 4. Hardening checklist before this touches an environment

Ordered by consequence, not effort.

- [ ] **Do not deploy `demo/`.** Take the rules, dashboards and `monitor/`; leave the Compose file.
- [ ] Use an Alloy DaemonSet reading pod logs, never a runtime socket (D1). The demo now goes through a read-only socket proxy; a cluster should not need even that.
- [x] Bind every published port to `127.0.0.1` (D2). Done in `demo/`; do the same in anything you adapt from it.
- [ ] Turn off `GF_AUTH_ANONYMOUS_ENABLED`; put Grafana behind your IdP (D4).
- [ ] Source the Grafana and Postgres passwords from a secret manager (D5). The demo generates them into `.env`; a shared host needs real secret storage.
- [ ] Enable TLS and authentication on the Temporal Frontend. Nothing here does it for you (D2).
- [x] Add TLS + credentials to the monitor (P1). Configure `deployment.tls` and `deployment.api_key_env`.
- [x] Commit `.terraform.lock.hcl`; keep `.terraform/` ignored (P2).
- [ ] Encrypt and lock the Terraform state backend; restrict who can read it (P4).
- [x] Make `external_id` required on the export sink (P5). Opting out is now explicit.
- [ ] Narrow the Nexus callback allow-list and disable insecure callbacks (D11).
- [x] Move builders to Go 1.26 and bump `x/net`/`grpc` (P8). Done 2026-10-16; 0 reachable. Re-scan on every base-image move.
- [ ] Decide your redaction policy for **logs** before shipping them to Loki. The demo's Alloy pipeline redacts known secret shapes (D15); that is a net, not a policy.

---

## 5. Re-running the scans

Everything in §3 is reproducible. No proprietary tooling.

**Go vulnerabilities**, against the toolchain the images actually use — not your
local Go, which will report a different stdlib version:

```bash
docker run --rm -v "$PWD":/src -w /src golang:1.26-alpine sh -c '
  apk add --no-cache git >/dev/null
  go install golang.org/x/vuln/cmd/govulncheck@v1.11.0 >/dev/null
  for m in demo/app demo/lab monitor tools/k6protoset; do echo "== $m"; (cd $m && /go/bin/govulncheck ./...); done'
```

**Committed secrets** — history as well as the working tree:

```bash
docker run --rm -v "$PWD":/repo zricethezav/gitleaks:latest detect --source=/repo --no-git
docker run --rm -v "$PWD":/repo zricethezav/gitleaks:latest detect --source=/repo
```

**Container images** — what CI's `images` job runs. Trivy reads a saved
tarball, so it never needs the Docker socket:

```bash
TRIVY=aquasec/trivy:0.77.0@sha256:6c905f47039ccead7e05e9c452b9a880e02d5a410d7eb6b70fa71fd9f7f54a36
HADOLINT=hadolint/hadolint:v2.16.1@sha256:e34c5043282e5d76212d5aff8e0cf002fb9348d6ccf19bd487b4a4675a16ff6d
for c in demo/app demo/lab monitor demo/agent-python demo/lab/pyworker demo/lab/javaworker; do
  docker run --rm -i -v "$PWD/.hadolint.yaml:/cfg/hadolint.yaml:ro" "$HADOLINT" \
    hadolint --config /cfg/hadolint.yaml --failure-threshold warning - < "$c/Dockerfile"
  docker build --pull -q -t "scan/$(basename "$c")" "$c"
  docker save "scan/$(basename "$c")" -o /tmp/image.tar
  docker run --rm -v /tmp:/w "$TRIVY" image --input /w/image.tar \
    --scanners vuln --severity HIGH,CRITICAL --ignore-unfixed --exit-code 1
done
```

**Terraform:**

```bash
docker run --rm -v "$PWD":/src aquasec/tfsec:latest /src/terraform /src/aws/terraform
docker run --rm -v "$PWD":/src bridgecrew/checkov:latest -d /src/aws/terraform
```

**Kubernetes manifests:**

```bash
docker run --rm -v "$PWD":/src zegl/kube-score:latest score /src/aws/k8s/worker/*.yaml
```

**The lab's own checks** — `scripts/validate.sh` §9 verifies the Grafana Explore
permission and that every trace deep link resolves, which is the check that
catches D4 being changed in either direction:

```bash
cd demo && bash scripts/validate.sh
```

---

## 6. Reporting a vulnerability

This is a **community** repository. It is not a Temporal product, it is not
supported by Temporal, and it carries no security SLA — see `LICENSE` and the
statement in `README.md`.

**In this repository — privately first.** Use GitHub's private reporting:
the repository's **Security** tab → **Report a vulnerability**
(`/security/advisories/new`). Do not put exploit details in a public issue.
If that button is missing, open an issue that says only "security contact
requested", and the maintainer will open a private advisory with you.

- **What to send:** the commit, the file and key, and a reproduction.
- **What to expect:** acknowledgement within 5 working days. A fix or a
  documented decision (fixed, accepted, out of scope) within 90 days, after
  which the advisory is published whether or not a fix exists. Credit is
  given unless you ask otherwise.
- **Supported:** `main` only. There are no releases or back-ports.

**In Temporal itself** (Server, SDKs, Cloud): report to Temporal via
<https://temporal.io/security>, not here.

**In an upstream component** (Grafana, Loki, Tempo, Alloy, Pyroscope,
OpenTelemetry Collector, Postgres): report upstream. If it also needs a change
here — a version bump, a configuration default — an issue here is welcome.

No bounty is offered. Findings will be acknowledged in the risk register above.
