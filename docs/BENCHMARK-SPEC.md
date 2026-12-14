# litebenchy — Benchmark Spec

> Reference spec for the litebenchy benchmark fixtures and methodology.

## TL;DR

`litebenchy` measures **how much a given VPS can serve** for a small, realistic web handler — through the machine's normal proxy/TLS, not a synthetic in-process loop.

It ships three tables:

- **Table A — stack floor:** Go, Rust, Node, Python, PHP each serving a tiny **`/hello`** workload (no DB). Answers "which stack should I pick, and what will it do on this box?"
- **Table B — DB floor:** the **lightest stack** from Table A paired with **MySQL, Postgres, SQLite**. Answers "what does a point-read cost on this box?"
- **Table C — heavy workload:** every stack serving **`/heavy`** (no DB), a fixed CPU + payload bundle. Answers "how much real work can this box do before it saturates?" Table C defaults to the **Heavy** profile (`1,2,4,8,16,32,64` VUs) because the ~50 ms workload breaks at low VU counts; the one-click run auto-scales instead (heavy VUs locally, arrival rate when uncapped). The Heavy profile is sized for a 1 vCPU box — on a large box, use the one-click run or a custom profile with higher VUs. The custom matrix can include **`/hello` and/or `/heavy`** per stack.

Every fixture supports every DB, so **custom runs** (e.g. `php:mysql`) are one cell, not a new matrix.

The headline number is **At-SLA RPS**: the best throughput whose `p95 ≤ target` (default **1000 ms**) with <5% failures. The break point is the first failing VU or rate step above the highest passing step; a lower transient dip is ignored if a higher step recovers. When no step meets the SLA, the report shows the peak observed step and its p95 as an over-SLA fallback instead of zero. We also report a real-world concurrent-user estimate; the one-click run adds a single **Litebenchy score**.

## Baseline, not a leaderboard

Every fixture runs the same minimal app, the same deterministic work, and the same DB budget, with
no CPU/memory caps and one process per visible CPU (Node is one event loop by design; PHP runs
FrankenPHP classic mode). That makes the comparison fair, but it is still a **baseline**:
real-world performance depends on framework, query patterns, caching, payloads, proxy/TLS setup,
and tuning. Use these numbers as a starting point, not a verdict.

---

## Why

- Most VPS benchmarks measure raw CPU/disk/net (YABS, nench). They don't tell you what your **web stack + DB** does.
- Framework benchmarks compare languages, but not **your** box behind your proxy/TLS.
- litebenchy is the missing middle: a fixed, boring workload deployed as a normal app, measured as deployed, so numbers are comparable across VPSes and stacks.

---

## Fixture contract (all stacks identical)

| Route | Work |
|---|---|
| `GET /hello` | tiny "unit of work" bundle, then JSON serialize |
| `GET /hello?work=0` | JSON only (pure HTTP floor) |
| `GET /heavy` | deterministic CPU + payload bundle (no DB) |
| `GET /db?id=N` | one row (`SELECT … WHERE id = ?`) from the configured DB |
| `POST /write` | insert one small row into `writes` (durable), return the new id |
| `GET /health` | readiness check |
| `GET /info` | self-reported runtime config (JSON) |
| `GET /` | landing page with the same runtime config block |

### `/info` (self-reported config)

Every fixture reports what it actually sees, so the landing page and the HTML report show the run's real config instead of assumptions:

```json
{
  "runtime": "python 3.12",
  "cpu": 4,
  "workers": 4,
  "concurrency": "uvicorn 4 workers",
  "pool_per_worker": 5,
  "pool_total": 20,
  "database": "postgres 17.2",
  "max_connections": 151,
  "cpu_limit": "unlimited",
  "memory_limit": "unlimited"
}
```

`GET /` renders the same values in a **runtime config** block. litebenchy reads `/info` after the health check and records it in the per-cell report.

### `/hello` work bundle

Built per request, deterministic, ~250 B JSON:

1. JSON encode a small object.
2. `sum_squares = Σ i² for i in 1..1000` → `333833500`
3. `sha256("litebenchy")` → first 16 hex chars
4. `reverse("hello, world")` → `"dlrow ,olleh"`
5. `numbers = [1..10] × 2` → `[2,4,6,8,10,12,14,16,18,20]`

Response:

```json
{
  "ok": true,
  "runtime": "go 1.26.2",
  "message": "hello, world",
  "work": {
    "sum_squares": 333833500,
    "sha256": "<16 hex>",
    "reversed": "dlrow ,olleh",
    "numbers": [2,4,6,8,10,12,14,16,18,20]
  },
  "ts": 1796123456789
}
```

- The deterministic fields let the runner verify every stack returned the same values (free correctness check) and keep byte size comparable.
- `runtime` is a startup constant; it adds no per-request cost.
- No file reads (disk is measured separately with `fio`).

### `/heavy` work bundle (Table C)

`/hello` is a pure HTTP floor: at high VU counts it mostly measures connections,
TLS, and the load generator. `/heavy` adds a fixed, deterministic CPU and payload
cost so the server becomes the bottleneck at low VU counts.

Per request:

1. Build a fixed **64 KiB** buffer from the repeating ASCII pattern `litebenchy-heavy-`.
2. `acc = sha256(buffer)`; then repeat **1024 times**: `acc = sha256(acc ‖ buffer)`.
   That is ~64 MiB of hashing per request, identical in every stack.
3. Return a deterministic **16 KiB** payload built by repeating `hex(acc) + ","`
   and truncating to 16 KiB.

Response:

```json
{
  "ok": true,
  "runtime": "go 1.26.2",
  "mode": "heavy",
  "work": {
    "rounds": 1024,
    "bytes": 65536,
    "sha256": "b9b39f5b92d00d1b",
    "payload": "<16 KiB>"
  },
  "ts": 1796123456789
}
```

- `rounds` can be overridden with `?rounds=N` (clamped 1..4096) for calibration;
  the suite always uses the default so runs stay comparable.
- The bytes, final digest, and payload are identical across Go, Rust, Node,
  Python, and PHP. The `sha256` field is a free correctness check; the default
  1024-round digest is `b9b39f5b92d00d1b` (it changes with `?rounds=N`).
- Reference: ~54 ms of service time on a fast dev core (≈18 RPS at
  1 VU, think 0), versus ~0.4 ms for `/hello` — over 100× the CPU per request.
  Expect roughly 50–240 ms on a 1 vCPU VPS depending on SHA extensions, so the
  heavy sweep breaks at a handful of VUs and the 16 KiB payload keeps the
  local network out of the way. Calibrate with `?rounds=N` if your target is
  much faster or slower.

---

## Stacks

| Stack | Server | Notes |
|---|---|---|
| Go | `net/http` | stdlib, single process |
| Rust | `axum` + Tokio | single process |
| Node | `node:http` | stdlib (leanest); Fastify/Express add overhead |
| Python | `uvicorn` + minimal ASGI | workers = cores (one event loop each) |
| PHP | **FrankenPHP** (Caddy + PHP, classic thread pool) | realistic PHP, no framework |

These are **runtime floors, no framework**. Framework variants (Laravel, Express, FastAPI, Next.js) are a separate, heavier matrix and are out of scope for v1.

## Resource and runtime settings

Every fixture is deployed with **no CPU or memory cap**: litebenchy sends
`memory_limit_mb: 0` and `cpu_limit: 0`, which LiteBin treats as unlimited (no
Docker cap). Without that, the node defaults (typically 256 MiB / 0.5 vCPU)
would cap the benchmark before the stack does. Compose-level limits still win
if a fixture ever sets them.

| Stack | Concurrency | DB pool (compose) | Notable defaults |
|---|---|---|---|
| Go | `GOMAXPROCS` = host CPUs | 20 (MySQL/PG), 8 (SQLite) | `net/http`, `ReadHeaderTimeout` 5s, no connection cap |
| Rust | Tokio workers = host CPUs | 20 (MySQL/PG), 8 (SQLite) | axum + sqlx, no explicit connection cap |
| Node | 1 event-loop core (no cluster) | 20 (MySQL/PG); SQLite single synchronous connection | libuv threadpool 4; Node HTTP defaults |
| Python | uvicorn workers = cores | 20 total, split per worker | no uvloop; no `--limit-concurrency` |
| PHP | FrankenPHP thread pool = host CPUs | PDO persistent, one per thread | classic mode (not worker mode) |

DB servers:

| Engine | Version | App pool | Server limit | Memory / durability |
|---|---|---|---|---|
| SQLite | in-process | 20 | single writer (WAL) | `synchronous=FULL`, `busy_timeout=5000` |
| MySQL | 8.4 | 20 | `max_connections=151` | buffer pool 64MB, redo log 32MB, `flush_log_at_trx_commit=1` |
| Postgres | 17 | 20 | `max_connections=151` | `shared_buffers=64MB`, `synchronous_commit=on`, `fsync=on`, `max_wal_size=256MB` |

These are deliberate floors, not tuned winners. `DB_POOL` is the total
connection budget per stack; multi-process stacks split it across workers.
To experiment, change `DB_POOL` (compose env), `GOMAXPROCS` (Go),
`UV_THREADPOOL_SIZE` (Node), uvicorn's `UVICORN_WORKERS` /
`--limit-concurrency`, or FrankenPHP's `num_threads` / worker mode. Keep the
settings identical across stacks when comparing them.

---

## Databases

Table `items`, identical across engines:

```sql
CREATE TABLE items (
  id      BIGINT PRIMARY KEY,
  name    VARCHAR(64)  NOT NULL,
  payload VARCHAR(512) NOT NULL
);
```

- **10,000 rows**, seeded idempotently by the app on boot (avoids mounting init scripts).
- Query: `SELECT id, name, payload FROM items WHERE id = ?` (Postgres uses `$1`).
- Response: `{"id":123,"name":"item-123","payload":"…"}` (~250 B).
- Engines: **MySQL 8.4**, **Postgres 17**, **SQLite** (in the app container, WAL mode).
- **Read vs write run on one deployment by default** (combined per database): `GET /db?id={id}` (random id per request) then `POST /write` (one durable insert). Separate read/write cells are an option on the layout screen.
- Connection and durability settings are listed under [Resource and runtime settings](#resource-and-runtime-settings).

Structural caveat (documented, not "fixed"): SQLite is **in-process**, MySQL/Postgres are **separate containers over TCP**. That is the real deployment difference and part of the comparison.

---

## Images & deployment

- **One image per stack**, pinned by digest when published. Prebuilt images keep the bytes identical on every host.
- DBs use official pinned images.
- **One compose per cell**, deployed with Docker Compose (or any orchestrator) behind your normal proxy/TLS:
  - `bench-go` (no DB)
  - `bench-go-sqlite` (SQLite volume)
  - `bench-go-mysql`, `bench-go-postgres` (app + DB)
- **One cell at a time** keeps the comparison clean; app and DB do not compete.

---

## Load profile

- Tables A/B: `10, 25, 50, 100, 200` VUs, `10s` per step, `3` reps.
- Table C: **Heavy** profile `1, 2, 4, 8, 16, 32, 64` VUs, `10s` per step,
  `1` rep. The ~50 ms workload breaks at single-digit VUs on a 1 vCPU box.
- Think time: `0.2s` (configurable)
- Target SLA: **p95 ≤ 1000 ms** (configurable)
- Through the deployed URL **as-is** (any proxy/CDN/TLS included)
- Runner: `k6` (invoked by litebenchy)
- **Auto-VU mode** (`--auto`) doubles from `--vu-start` (default 1): 1, 2, 4,
  8… until a step fails, reruns the failing step `--vu-confirm` times (default
  1), then steps up from the last pass by `min(--vu-step, 10% of the last pass)`
  (default 25 VUs) until the next step fails. It stops at the confirmed break,
  a **30-minute budget** (`--auto-budget`), or the **2000 VU ceiling**
  (`--vu-max`); the latter two are safety stops, not capacity limits. If either
  is hit without a break, the run reports that instead of a break point. A
  **2 s settle** between k6 runs lets the server drain before the next read.
- **Auto-rate mode** (`--auto-rate`) is the arrival-rate equivalent: it starts
  at `--rate-start` (default 10 req/s), confirms a failure, then either doubles
  and refines by `min(--rate-step, 10% of the last pass)` (default 50 req/s), or
  with `--rate-linear` adds `--rate-step` each time for a bounded 10, 20, 30…
  ramp and skips refinement. `--rate-step 0` also disables refinement. The VU
  pool is sized from the rate and the SLA (`rate × SLA`, capped). If k6 cannot
  drive the requested rate while the server is still inside the SLA and failure
  limit, the step is treated as a **runner limit** rather than a server break:
  the ramp stops and the report is marked runner-limited.
- **Snapshot mode** (`--rate N`) uses k6's constant-arrival-rate executor at N
  req/s; a snapshot fails on p95, failure rate, or dropped iterations.

---

## Litebenchy score (one-click run)

`Run litebenchy` deploys **Go + SQLite** once and offers two modes.

**Local (default).** Scored from the machine running litebenchy:

1. Runs the **heavy auto-VU sweep** (`/heavy`) — doubles VUs, confirms a
   failure, then steps up from the last pass — to find the highest passing
   RPS `H`.
2. Steps the light and DB gates from **10 to 50 rps in 10 rps increments**
   (`--rate-linear`) and compares the passing capacity to a reference mix:
   - `R_total = H / f_heavy`
   - light = `R_total × f_light`, DB read = `R_total × f_db_read`, DB write = `R_total × f_db_write`.
   - A gate passes if it reaches 50 rps (or the mix-implied rate when that is
     lower). A mix rate above 50 is marked capped and unverified, so a local run
     does not blame the generator above its safe ceiling.

**Uncapped.** Intended for a runner VPS near the target:

1. The heavy phase uses the **auto-rate ramp** (`10, 20, 40…` req/s, then
   `min(50, 10%)` refinement) instead of VUs.
2. Each light/DB gate also ramps until the server breaks, and reports the
   passing capacity against its mix-implied target.
3. If k6 saturates before the server does, the phase is marked
   **runner-limited** and the verdict is a lower bound, not a fail.

Both modes report one number, higher is better:

```text
Score = H × think_sec / f_heavy
      = H × 5 / 0.10
      = 50 × H
```

Defaults: **70% light / 10% DB read / 10% DB write / 10% heavy**, **5 s** think,
**p95 ≤ 1000 ms**, failure < 5%. Each gate must pass; if any fails, the score is
**unqualified** and the heavy result is an upper bound for that mix. If the heavy
sweep stops at the time budget or ceiling without a break, the score is a
**lower bound** instead. A runner-limited phase is also a lower bound.

The score is an estimate of **concurrent standard users**, not a promise: it
assumes heavy is the binding constraint and the reference mix/think time. The
heavy RPS, gate results, and verdict are recorded in the heavy report and in a
one-page **quick report** (`litebenchy-quick-*.html`) that links the individual
phase reports.

---

## Report

Per run (and combined across cells):

- **At-SLA RPS** (headline), **break point**, **peak RPS**, **elapsed time**
- Per-rep best table, winning rep highlighted
- RPS-vs-load and p95-vs-load charts (VUs for a sweep, req/s for a ramp)
- **Per-step sample response** (first successful request per step), capped by `--sample-limit` (default 16 KB, `0` = full; the one-click run uses 32 KB)
- **Concurrent-user estimate** via Little's Law: `users ≈ RPS × (real think + service time)`
- **Litebenchy score** (one-click run): heavy RPS, gate results, local/uncapped, qualified/unqualified/runner-limited, plus a one-page `litebenchy-quick-*.html` summary that links the phase reports
- Method, caveats, reproduce command
- **Auth record** (mode + header/cookie names, values redacted)

---

## Auth

Basic auth is sufficient for v1. litebenchy supports:

- `--header 'Authorization: Bearer $TOKEN'` (repeatable, `$ENV` expanded)
- `--cookie 'name=value'` (repeatable)
- `--basic user:pass`
- `--pre-auth-url` — hit once, capture `Set-Cookie`, reuse for all VUs (shared session; not per-VU login)

Secrets are never written to the report.

---

## Disk & I/O

Disk is **not** inferred from the web benchmark (per-request file reads hit page cache). Raw disk is measured separately with **`fio`** (4k random read/write) as a distinct probe.

---

## Caveats (print these next to the numbers)

- VU sweeps are single-endpoint, closed-loop; the one-click light/DB gates are 10→50 rps arrival-rate steps (local) or ramps to the break (uncapped). RPS is throughput under the test's pacing, **not a user count**.
- Target hit **as deployed**; any reverse proxy/CDN/TLS in front is included.
- Reads are **warm page cache**; SQLite is in-process, MySQL/Postgres are networked.
- `/heavy` is a synthetic CPU + payload ceiling, not a model of a specific app; real handlers mix compute, I/O, DB, and caching.
- Real pages fan out to many endpoints/assets and arrive in bursts — treat At-SLA RPS as a **capacity ceiling**.
- The uncapped run is only as good as its generator. Run it near the target; a runner-limited verdict means k6, not the server, set the ceiling.

---

## Roadmap

1. ✅ **Phase 1:** Go fixture × SQLite/Postgres/MySQL (self-seeding) + compose + smoke test.
2. ✅ **Phase 2:** Rust, Node, Python, PHP `/hello` (Table A).
3. ✅ **Phase 3:** Table B (lightest × 3 DBs); custom `stack:db` cells supported by every fixture.
4. ✅ **Phase 4:** combined summary report.
5. ⬜ **Phase 5:** `--manifest`; publish pinned images; add `fio` disk probe.

---

## Decision log

| Decision | Choice |
|---|---|
| No-DB workload | `/hello` light bundle (JSON + Σi² + sha256 + reverse + numbers) |
| Heavy workload | `/heavy` 1024-round CPU chain + 16 KiB payload; Table C uses the Heavy profile |
| Auto-VU mode | Double 1, 2, 4…, confirm a failure, step up from the last pass; 30-min budget / 2000 VU ceiling |
| Auto-rate mode | Double 10, 20, 40… req/s, confirm, refine by `min(50, 10%)`; `--rate-linear` steps 10, 20, 30…; runner-limited when k6 cannot drive the rate |
| Litebenchy score | `50 × heavy RPS`; local gates step 10→50 rps, uncapped gates ramp to the break |
| File read / disk in web test | No; `fio` separately |
| Stacks | Go, Rust, Node, Python, PHP (runtime floors) |
| DBs | MySQL, Postgres, SQLite |
| Default run | Table A (stacks) + Table B (lightest × 3 DBs) |
| Custom runs | Any `stack:db` cell |
| Auth v1 | Static headers/cookies/basic + pre-auth URL (shared session) |
| Images | One per stack, pinned digests, Docker Hub (or any OCI registry) |
| Orchestration v1 | Manifest + manual deploy |
| Target | Any VPS (one cell at a time) |
| SLA default | p95 ≤ 1000 ms |
