# litebenchy — Benchmark Spec

> Reference spec for the litebenchy benchmark fixtures and methodology.

## TL;DR

`litebenchy` measures **how much a given VPS can serve** for a small, realistic web handler — through the machine's normal proxy/TLS, not a synthetic in-process loop.

It ships two tables:

- **Table A — stack floor:** Go, Rust, Node, Python, PHP each serving a tiny **`/hello`** workload (no DB). Answers "which stack should I pick, and what will it do on this box?"
- **Table B — DB floor:** the **lightest stack** from Table A paired with **MySQL, Postgres, SQLite**. Answers "what does a point-read cost on this box?"

Every fixture supports every DB, so **custom runs** (e.g. `php:mysql`) are one cell, not a new matrix.

The headline number is **At-SLA RPS**: the best throughput whose `p95 ≤ target` (default **1000 ms**) with <5% failures. The break point is the first failing VU step above the highest passing step; a lower transient dip is ignored if a higher VU step recovers. When no step meets the SLA, the report shows the peak observed step and its p95 as an over-SLA fallback instead of zero. We also report a real-world concurrent-user estimate.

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
| `GET /db?id=N` | one row (`SELECT … WHERE id = ?`) from the configured DB |
| `POST /write` | insert one small row into `writes` (durable), return the new id |
| `GET /health` | readiness check |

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

---

## Stacks

| Stack | Server | Notes |
|---|---|---|
| Go | `net/http` | stdlib, single process |
| Rust | `axum` + Tokio | single process |
| Node | `node:http` | stdlib (leanest); Fastify/Express add overhead |
| Python | `uvicorn` + minimal ASGI | 1 worker (1 vCPU) |
| PHP | **FrankenPHP** (Caddy + PHP worker mode) | realistic PHP, no framework |

These are **runtime floors, no framework**. Framework variants (Laravel, Express, FastAPI, Next.js) are a separate, heavier matrix and are out of scope for v1.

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
- Engines: **MySQL 8.x**, **Postgres 16/17**, **SQLite** (in the app container, WAL mode).
- **Read vs write are separate cells:** `GET /db?id={id}` (random id per request) vs `POST /write` (one durable insert).
- **DB config (durable, small-box):** MySQL `buffer-pool=64M`, `redo-log=32M`, `flush-log-at-trx-commit=1`; Postgres `shared_buffers=64MB`, `synchronous_commit=on`, `fsync=on`; SQLite WAL + **`synchronous=FULL`**.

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

- VU steps: `10, 25, 50, 100, 200`
- `10s` per step, `3` reps
- Think time: `0.2s` (configurable)
- Target SLA: **p95 ≤ 1000 ms** (configurable)
- Through the deployed URL **as-is** (any proxy/CDN/TLS included)
- Runner: `k6` (invoked by litebenchy)

---

## Report

Per run (and combined across cells):

- **At-SLA RPS** (headline), **break point**, **peak RPS**, **elapsed time**
- Per-rep best table, winning rep highlighted
- RPS-vs-VUs and p95-vs-VUs charts
- **Per-step sample response** (first successful request per step), capped by `--sample-limit` (default 16 KB, `0` = full)
- **Concurrent-user estimate** via Little's Law: `users ≈ RPS × (real think + service time)`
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

- Single-endpoint, closed-loop test; RPS is throughput under the test's think time, **not a user count**.
- Target hit **as deployed**; any reverse proxy/CDN/TLS in front is included.
- Reads are **warm page cache**; SQLite is in-process, MySQL/Postgres are networked.
- Real pages fan out to many endpoints/assets and arrive in bursts — treat At-SLA RPS as a **capacity ceiling**.

---

## Roadmap

1. ✅ **Phase 1:** Go fixture × SQLite/Postgres/MySQL (self-seeding) + compose + smoke test.
2. ✅ **Phase 2:** Rust, Node, Python, PHP `/hello` (Table A).
3. ✅ **Phase 3:** Table B (lightest × 3 DBs); custom `stack:db` cells supported by every fixture.
4. ⬜ **Phase 4:** `--manifest` + combined report.
5. ⬜ **Phase 5:** publish pinned images; add `fio` disk probe.

---

## Decision log

| Decision | Choice |
|---|---|
| No-DB workload | `/hello` light bundle (JSON + Σi² + sha256 + reverse + numbers) |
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
