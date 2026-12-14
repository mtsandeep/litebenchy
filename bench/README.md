# litebenchy — benchmark fixtures

Minimal, identical apps used to measure a deployment's web-stack capacity. See [../docs/BENCHMARK-SPEC.md](../docs/BENCHMARK-SPEC.md) for the full spec.

Source: <https://github.com/mtsandeep/litebenchy>

Published images: <https://hub.docker.com/r/mtsandeep/litebenchy>

**Status:** all five stacks implemented (`go`, `rust`, `node`, `python`, `php`), each with `/hello`, `/heavy`, `/db`, and `/write` for SQLite/Postgres/MySQL.

## Stacks

| Stack | Server | Dockerfile |
|---|---|---|
| Go | `net/http` | `apps/go/Dockerfile` |
| Rust | `axum` + `sqlx` | `apps/rust/Dockerfile` |
| Node | `node:http` (`mysql2`/`pg`/`better-sqlite3`) | `apps/node/Dockerfile` |
| Python | `uvicorn` + raw ASGI (`asyncpg`/`aiomysql`/`aiosqlite`) | `apps/python/Dockerfile` |
| PHP | FrankenPHP (Caddy + PHP) + PDO | `apps/php/Dockerfile` |

> **Baseline, not a leaderboard.** Every stack runs the same minimal app, work, and DB budget,
> with no CPU/memory caps and one process per visible CPU. That makes the comparison fair, but
> real-world performance depends on framework, queries, caching, proxy/TLS, and tuning — use
> these numbers as a starting point.

## Routes

| Route | Work |
|---|---|
| `GET /` | human-facing summary page (links to the endpoints; not used by tests) |
| `GET /hello` | tiny unit-of-work bundle + JSON (no DB) |
| `GET /hello?work=0` | JSON only (pure HTTP floor) |
| `GET /heavy` | CPU + payload heavy bundle: 1024× `sha256` over 64 KiB, 16 KiB response (no DB) |
| `GET /db?id=N` | one row from `items` via `DB_ENGINE` |
| `POST /write` | insert one small row into `writes` (durable), returns `{"ok":true,"id":N}` |
| `GET /health` | readiness |
| `GET /info` | self-reported runtime config (JSON) |
| `GET /` | landing page with the same config block |

The human-facing page is rendered from `home.html` and links to the Litebenchy docs at <https://litebenchy.e4dx.com>. Edit `home.html`, then run `.\scripts\sync-home.ps1` to copy it into every app before rebuilding.

`/hello` computes the deterministic bundle (Σi², sha256, reverse, numbers) so every stack returns identical bytes.

`/heavy` is the same contract on a heavier workload: it hashes a fixed 64 KiB buffer for 1024 rounds and returns a 16 KiB payload. Every stack returns the same digest and payload, so the shared `sha256` field is a correctness check; the default digest is `b9b39f5b92d00d1b`. Override the cost with `?rounds=N` (1–4096).

## Env

| Var | Values | Notes |
|---|---|---|
| `DB_ENGINE` | `none` \| `sqlite` \| `postgres` \| `mysql` | default `none` |
| `DB_HOST` | — | default `db` |
| `DB_PORT` | — | default `3306`/`5432` per engine |
| `DB_USER` / `DB_PASS` / `DB_NAME` | — | default `bench` |
| `DB_PATH` | — | SQLite file (default `/data/bench.db`) |
| `DB_POOL` | int | total connection budget (default 20; split across workers) |
| `PORT` | int | listen port (default 8080) |

`DB_DSN` works as an override where the driver supports it (Go, PHP). Each app **seeds itself on boot** (creates `items`, inserts 10,000 rows if empty) and retries the DB for up to 60 s.

## Resource defaults

litebenchy deploys every fixture with **no CPU or memory cap**
(`memory_limit_mb: 0`, `cpu_limit: 0` in the LiteBin deploy request). Otherwise
the node defaults (256 MiB / 0.5 vCPU, or 1024 MiB / 1.0 vCPU on larger hosts)
would cap the benchmark before the stack does. Compose-level limits still win.

| Stack | Concurrency | DB pool (compose) | Notes |
|---|---|---|---|
| Go | `GOMAXPROCS` = host CPUs | 20 (8 SQLite) | `net/http`, `ReadHeaderTimeout` 5s |
| Rust | Tokio workers = host CPUs | 20 (8 SQLite) | axum + sqlx |
| Node | 1 event-loop core (no cluster) | 20; SQLite single synchronous connection | libuv threadpool 4 |
| Python | uvicorn workers = cores | 20 total, split per worker | no uvloop, no concurrency limit |
| PHP | FrankenPHP threads = host CPUs | PDO persistent per thread | classic mode, not worker mode |

DB servers:

| Engine | Version | App pool | Server limit | Memory / durability |
|---|---|---|---|---|
| SQLite | in-process | 20 | single writer (WAL) | `synchronous=FULL`, `busy_timeout=5000` |
| MySQL | 8.4 | 20 | `max_connections=151` | buffer pool 64MB, redo log 32MB, `flush_log_at_trx_commit=1` |
| Postgres | 17 | 20 | `max_connections=151` | `shared_buffers=64MB`, `synchronous_commit=on`, `fsync=on`, `max_wal_size=256MB` |

Tune with `DB_POOL`, `GOMAXPROCS`, `UV_THREADPOOL_SIZE`, uvicorn flags, or
FrankenPHP threads. Keep them identical across stacks when comparing.

## Run locally

PowerShell:

```powershell
cd bench/apps/go
go build -o server.exe .
$env:DB_ENGINE="sqlite"; $env:DB_PATH="bench.db"; $env:PORT="8080"
.\server.exe
curl http://127.0.0.1:8080/hello
curl "http://127.0.0.1:8080/db?id=42"
```

bash / zsh:

```bash
cd bench/apps/go
go build -o server .
DB_ENGINE=sqlite DB_PATH=bench.db PORT=8080 ./server
curl http://127.0.0.1:8080/hello
curl "http://127.0.0.1:8080/db?id=42"
```

(Node: `node server.js`; Python: `uvicorn app:app --port 8080`; PHP: `frankenphp run`; Rust: `cargo run`.)

## Build + deploy

Build a local image:

```powershell
docker build -t litebenchy:go bench/apps/go
```

Run a cell with Compose:

```powershell
docker compose -f bench/compose/go-nodb.yaml up
# http://127.0.0.1:8080
```

For another stack, build its image and set `BENCH_IMAGE`.

PowerShell:

```powershell
docker build -t litebenchy:rust bench/apps/rust
$env:BENCH_IMAGE="litebenchy:rust"
docker compose -f bench/compose/go-nodb.yaml up
```

bash / zsh:

```bash
docker build -t litebenchy:rust bench/apps/rust
export BENCH_IMAGE="litebenchy:rust"
docker compose -f bench/compose/go-nodb.yaml up
```

Published images: <https://hub.docker.com/r/mtsandeep/litebenchy>

Publish to Docker Hub.

PowerShell:

```powershell
docker build -t mtsandeep/litebenchy:go bench/apps/go
docker push mtsandeep/litebenchy:go
$env:BENCH_IMAGE="mtsandeep/litebenchy:go"
```

bash / zsh:

```bash
docker build -t mtsandeep/litebenchy:go bench/apps/go
docker push mtsandeep/litebenchy:go
export BENCH_IMAGE="mtsandeep/litebenchy:go"
```

### CI publishing

The `dockerhub` GitHub Actions workflow builds the five fixture images into one Docker Hub
repository, with one tag per stack:

```text
mtsandeep/litebenchy:go
mtsandeep/litebenchy:rust
mtsandeep/litebenchy:node
mtsandeep/litebenchy:python
mtsandeep/litebenchy:php
```

Add these repository secrets:

- `DOCKERHUB_USERNAME` - `mtsandeep`
- `DOCKERHUB_TOKEN` - a Docker Hub access token with **Read, Write, and Delete** scopes.
  The description PATCH requires the delete scope in practice, per the Docker Hub
  description action docs. The same token also covers image pushes.

Publishing happens only for `v*` release tags: each stack gets its floating tag
(`go`, `rust`, …) plus the pinned version tag (`go-v0.1.0`, …). Pushes to `main` and
manual dispatches publish nothing. There is no global `latest` tag because the
repository holds five different stacks, not versions of one image. Point
`BENCH_IMAGE` at the published image to use it, e.g.
`BENCH_IMAGE=mtsandeep/litebenchy:go`.

The release workflow updates the Docker Hub short and long descriptions from
`bench/DOCKERHUB_SHORT.txt` and `bench/DOCKERHUB.md`.

Or deploy directly with the LiteBin CLI (builds the Dockerfile):

```powershell
l8b deploy --project bench-go --path bench/apps/go --port 8080 --no-auto-stop
```

If your LiteBin CLI needs a server, add `--server <your-litebin-url>`. LiteBin returns its own project URL behind its proxy.

For DB cells, deploy the matching compose:

```powershell
l8b deploy --project bench-go-mysql --compose --compose-file bench/compose/go-mysql.yaml --no-auto-stop
```

The composes in [`compose/`](./compose/) are the Go reference. Copy one and change `BENCH_IMAGE` and the DB service for another stack.

To regenerate composes for every stack:

```powershell
.\scripts\gen-compose.ps1
```

`gen-compose.ps1` is a PowerShell helper; the checked-in composes work on any OS.

## Read vs write

- **Read:** `--url "…/db?id={id}"` — the k6 script replaces `{id}` with a random id 1..10000 per request.
- **Write:** `--method POST --url "…/write"` — inserts one row and returns the id.
- Writes are **durable per commit**: Postgres/MySQL fsync on commit; SQLite uses `synchronous=FULL`. Reads are warm-cache.
- The `writes` table grows with the run (≈ duration × RPS rows). Truncate it or use a fresh volume between runs.

```bash
# read
./litebenchy --url "http://127.0.0.1:8080/db?id={id}" --cell go:mysql:read \
  --vus "10,25,50,100" --duration 10s --reps 3

# write
./litebenchy --url "http://127.0.0.1:8080/write" --method POST --cell go:mysql:write \
  --vus "10,25,50,100" --duration 10s --reps 3
```

PowerShell: use `.\litebenchy.exe` and backticks instead of `./litebenchy` and `\`.

## Run the benchmark

```bash
./litebenchy --url "http://127.0.0.1:8080/hello" --cell go:none \
  --vus "10,25,50,100,200" --duration 10s --reps 3
```

k6 is auto-detected next to the binary, in `bin/`, or on `PATH`. Add
`--k6 /path/to/k6` if it is somewhere unusual.

For a deployed target, use its public URL as-is. If it has a self-signed certificate or no DNS, add `--insecure` / `--host`.

## Phases

1. ✅ Go fixture × SQLite/Postgres/MySQL
2. ✅ Rust, Node, Python, PHP `/hello` (Table A)
3. ✅ Table B on the lightest stack + custom `stack:db`
4. ✅ Table C `/heavy` CPU + payload workload
5. ⬜ Manifest + combined report
6. ⬜ Publish pinned images; add `fio` disk probe
