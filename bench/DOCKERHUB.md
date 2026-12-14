# litebenchy benchmark fixtures

Minimal, identical fixture images for [litebenchy](https://litebenchy.e4dx.com) — measure what a deployed web stack can actually serve, through its proxy and TLS.

One repository holds one tag per stack. There is intentionally no global `latest`:
the tags are five different stacks, not newer versions of one image, so a floating
`latest` would silently pick one stack for you.

## Tags

| Tag | Stack | Server |
|---|---|---|
| `go` | Go | `net/http` |
| `rust` | Rust | `axum` + Tokio |
| `node` | Node.js | `node:http` |
| `python` | Python | `uvicorn` + minimal ASGI |
| `php` | PHP | FrankenPHP (classic thread pool) |

Version tags follow the same pattern:

```text
go-v0.1.0
rust-v0.1.0
node-v0.1.0
python-v0.1.0
php-v0.1.0
```

Images are published only for `v*` release tags. Pushes to `main` publish nothing.

## Routes

| Route | Work |
|---|---|
| `GET /hello` | Deterministic unit-of-work bundle: JSON, numbers, Σi², sha256, reverse |
| `GET /hello?work=0` | JSON only — pure HTTP floor |
| `GET /heavy` | CPU + payload heavy bundle: 1024× `sha256` over 64 KiB, 16 KiB response |
| `GET /db?id=N` | One row from `items` via `DB_ENGINE` |
| `POST /write` | One durable insert into `writes` |
| `GET /health` | Readiness |
| `GET /` | Human-facing summary page |

## Run

No database:

```bash
docker run --rm -p 8080:8080 mtsandeep/litebenchy:go
curl http://127.0.0.1:8080/hello
```

SQLite:

```bash
docker run --rm -p 8080:8080 \
  -e DB_ENGINE=sqlite -e DB_PATH=/data/bench.db \
  -v bench-data:/data \
  mtsandeep/litebenchy:go
```

MySQL and Postgres need the matching database container and env; use the composes in the project repository, or set:

```text
DB_ENGINE=mysql|postgres
DB_HOST=db
DB_PORT=3306|5432
DB_USER=bench
DB_PASS=bench
DB_NAME=bench
DB_POOL=20
```

The app seeds itself on boot (10,000 rows) and listens on `:8080`.

## Notes

- Single-endpoint, closed-loop benchmark fixtures — not general-purpose apps.
- Reads are warm-cache; writes are durable per commit.
- Run one cell at a time for clean comparisons.
- Docs and methodology: <https://litebenchy.e4dx.com>
- Source: <https://github.com/mtsandeep/litebenchy>
- Docker Hub repository: <https://hub.docker.com/r/mtsandeep/litebenchy>
