import asyncio
import hashlib
import html
import json
import os
import random
import sys
from pathlib import Path
import time
from urllib.parse import parse_qs

try:
    import fcntl
except ImportError:  # non-Linux dev machines
    fcntl = None

ENGINE = (os.environ.get("DB_ENGINE") or "none").lower()
PORT = int(os.environ.get("PORT", "8080"))
# One uvicorn worker per visible CPU; DB_POOL is the total connection budget,
# split across workers so every stack keeps the same ~20 connections.
WORKERS = max(1, int(os.environ.get("UVICORN_WORKERS") or os.cpu_count() or 1))
TOTAL_POOL = max(1, int(os.environ.get("DB_POOL", "20")))
POOL = max(1, TOTAL_POOL // WORKERS)
ROWS = 10000
PAYLOAD = "abcdefghij" * 20  # 200 chars

HEAVY_BYTES = 65536
HEAVY_ROUNDS = 1024
HEAVY_PAYLOAD = 16384
HEAVY_PATTERN = b"litebenchy-heavy-"

CREATE_TABLE = (
    "CREATE TABLE IF NOT EXISTS items ("
    "id BIGINT PRIMARY KEY, name VARCHAR(64) NOT NULL, payload VARCHAR(512) NOT NULL)"
)

CREATE_WRITES = {
    "postgres": "CREATE TABLE IF NOT EXISTS writes (id BIGSERIAL PRIMARY KEY, ts BIGINT NOT NULL, payload VARCHAR(64) NOT NULL)",
    "mysql": "CREATE TABLE IF NOT EXISTS writes (id BIGINT AUTO_INCREMENT PRIMARY KEY, ts BIGINT NOT NULL, payload VARCHAR(64) NOT NULL)",
    "sqlite": "CREATE TABLE IF NOT EXISTS writes (id INTEGER PRIMARY KEY AUTOINCREMENT, ts BIGINT NOT NULL, payload VARCHAR(64) NOT NULL)",
}

HOME_HTML = Path(__file__).with_name("home.html").read_text(encoding="utf-8")


def icon_span(slug: str, label: str) -> str:
    return f'<img src="https://cdn.simpleicons.org/{slug}/f8f2e7" alt="{label}" title="{label}">'


def fact(key: str, value: str) -> str:
    return f'<div class="fact"><span class="k">{key}</span><span class="v">{value}</span></div>'


def row_get(route: str, desc: str) -> str:
    return (
        f'<a class="row" href="{route}"><span class="no"></span><span class="m">GET</span>'
        f'<span class="path">{route}</span><span class="leader"></span>'
        f'<span class="desc">{desc}</span><span class="act">→</span></a>'
    )


def row_post(route: str, desc: str) -> str:
    return (
        f'<form class="row" method="post" action="{route}"><span class="no"></span>'
        f'<span class="m post">POST</span><span class="path">{route}</span>'
        f'<span class="leader"></span><span class="desc">{desc}</span>'
        f'<button class="act" type="submit" aria-label="Run POST {route}">→</button></form>'
    )


DB_INFO = {
    "sqlite": ("sqlite", "SQLite"),
    "mysql": ("mysql", "MySQL"),
    "postgres": ("postgresql", "PostgreSQL"),
}


def home_html() -> str:
    icons = icon_span("python", "Python")
    facts = fact("runtime", f"python {sys.version.split()[0]}")
    rows = (
        row_get("/hello", "5-op unit-of-work bundle")
        + row_get("/hello?work=0", "JSON only · pure HTTP floor")
        + row_get("/heavy", "CPU + payload heavy workload")
    )
    count = "04"

    if ENGINE != "none":
        slug, label = DB_INFO.get(ENGINE, ("", ""))
        if slug:
            icons += f'<span class="plus">+</span>' + icon_span(slug, label)
            facts += fact("database", label)
        facts += fact("seeded rows", "10,000")
        rows += row_get(f"/db?id={random.randint(1, ROWS)}", "read one row from items")
        rows += row_post("/write", "insert one durable row")
        count = "06"

    facts += '<div class="fact"><span class="k">status</span><span class="v ready">ready</span></div>'
    facts += '<div class="fact"><span class="k">docs</span><span class="v"><a href="https://litebenchy.e4dx.com" target="_blank" rel="noreferrer">litebenchy.e4dx.com ↗</a></span></div>'
    rows += row_get("/health", "readiness check")

    return (
        HOME_HTML.replace("{{ICONS}}", icons)
        .replace("{{FACTS}}", facts)
        .replace("{{ROWS}}", rows)
        .replace("{{CONFIG}}", config_html())
        .replace("{{COUNT}}", count)
    )


def read_trim(path: str) -> str:
    try:
        with open(path, encoding="utf-8") as fh:
            return fh.read().strip()
    except OSError:
        return ""


def cgroup_cpu_limit() -> str:
    v = read_trim("/sys/fs/cgroup/cpu.max")
    if v:
        parts = v.split()
        if len(parts) == 2:
            if parts[0] == "max":
                return "unlimited"
            try:
                q, p = float(parts[0]), float(parts[1])
                if q > 0 and p > 0:
                    return f"{q / p:.2f} cores"
            except ValueError:
                pass
    return "unlimited"


def cgroup_memory_limit() -> str:
    for path in ("/sys/fs/cgroup/memory.max", "/sys/fs/cgroup/memory/memory.limit_in_bytes"):
        v = read_trim(path)
        if not v:
            continue
        if v == "max":
            return "unlimited"
        try:
            n = int(v)
        except ValueError:
            continue
        if 0 < n < (1 << 60):
            return f"{n // (1024 * 1024)} MB"
    return "unlimited"


def first_field(s: str) -> str:
    return (s or "").replace("-", " ").split(" ")[0]


async def gather_info() -> dict:
    cpu = os.cpu_count() or 1
    out = {
        "runtime": f"python {sys.version.split()[0]}",
        "cpu": cpu,
        "workers": WORKERS,
        "concurrency": f"uvicorn {WORKERS} workers",
        "pool_per_worker": 0,
        "pool_total": 0,
        "database": "none",
        "max_connections": 0,
        "cpu_limit": cgroup_cpu_limit(),
        "memory_limit": cgroup_memory_limit(),
    }
    if ENGINE == "none":
        return out
    out["pool_per_worker"] = POOL
    out["pool_total"] = POOL * WORKERS
    try:
        if ENGINE == "postgres":
            async with pg_pool.acquire() as conn:
                v = await conn.fetchval("SHOW server_version")
                mc = await conn.fetchval("SHOW max_connections")
            out["database"] = f"postgres {first_field(v)}"
            out["max_connections"] = int(mc or 0)
        elif ENGINE == "mysql":
            async with my_pool.acquire() as conn:
                async with conn.cursor() as cur:
                    await cur.execute("SELECT VERSION()")
                    v = (await cur.fetchone())[0]
                    await cur.execute("SHOW VARIABLES LIKE 'max_connections'")
                    row = await cur.fetchone()
                    mc = row[1] if row else 0
            out["database"] = f"mysql {first_field(v)}"
            out["max_connections"] = int(mc or 0)
        elif ENGINE == "sqlite":
            conn = await sqlite_q.get()
            try:
                async with conn.execute("SELECT sqlite_version()") as cur:
                    v = (await cur.fetchone())[0]
            finally:
                sqlite_q.put_nowait(conn)
            out["database"] = f"sqlite {v}"
    except Exception as e:  # noqa: BLE001
        print(f"info: {e}", file=sys.stderr, flush=True)
    return out


def config_item(k: str, v: str) -> str:
    return f'<div class="cfg-item"><span class="k">{k}</span><span class="v">{html.escape(v)}</span></div>'


def config_html() -> str:
    items = [
        config_item("cpu", f"{INFO.get('cpu', 0)} visible cores"),
        config_item("workers", INFO.get("concurrency", "")),
    ]
    if INFO.get("database", "none") == "none":
        items += [config_item("db pool", "n/a"), config_item("database", "none")]
    else:
        items += [config_item("db pool", pool_text()), config_item("database", db_text())]
    items.append(config_item("limits", f"{INFO.get('cpu_limit')} cpu · {INFO.get('memory_limit')} mem"))
    return "".join(items)


def pool_text() -> str:
    per = INFO.get("pool_per_worker", 0)
    total = INFO.get("pool_total", 0)
    if not total:
        return "n/a"
    if per == total:
        return f"{per} / process · {total} total"
    return f"{per} / worker · {total} total"


def db_text() -> str:
    db = INFO.get("database", "none")
    if db.startswith("sqlite"):
        return f"{db} · single writer"
    mc = INFO.get("max_connections", 0)
    return f"{db} · {mc} max conns" if mc else db


pg_pool = None
my_pool = None
sqlite_q: asyncio.Queue | None = None
query_by_id = None
INFO: dict = {}


def _sha256_16() -> str:
    return hashlib.sha256(b"litebenchy").hexdigest()[:16]


def compute_work() -> dict:
    s = sum(i * i for i in range(1, 1001))
    return {
        "sum_squares": s,
        "sha256": _sha256_16(),
        "reversed": "hello, world"[::-1],
        "numbers": [(i + 1) * 2 for i in range(10)],
    }


def heavy_rounds(raw) -> int:
    try:
        n = int(raw)
    except (TypeError, ValueError):
        return HEAVY_ROUNDS
    return max(1, min(4096, n))


# Deterministic CPU + payload bundle: 1024 rounds of sha256(acc || 64 KiB buffer),
# then a 16 KiB payload derived from the final digest. Must match every stack.
def compute_heavy(rounds: int) -> dict:
    buf = (HEAVY_PATTERN * (HEAVY_BYTES // len(HEAVY_PATTERN) + 1))[:HEAVY_BYTES]
    acc = hashlib.sha256(buf).digest()
    for _ in range(rounds):
        acc = hashlib.sha256(acc + buf).digest()
    hex_sum = acc.hex()
    unit = hex_sum + ","
    reps = (HEAVY_PAYLOAD + len(unit) - 1) // len(unit)
    return {
        "rounds": rounds,
        "bytes": HEAVY_BYTES,
        "sha256": hex_sum[:16],
        "payload": (unit * reps)[:HEAVY_PAYLOAD],
    }


async def close_db() -> None:
    global pg_pool, my_pool, sqlite_q
    if pg_pool is not None:
        await pg_pool.close()
        pg_pool = None
    if my_pool is not None:
        my_pool.close()
        await my_pool.wait_closed()
        my_pool = None
    if sqlite_q is not None:
        while not sqlite_q.empty():
            conn = sqlite_q.get_nowait()
            await conn.close()
        sqlite_q = None


async def init_db() -> None:
    global pg_pool, my_pool, sqlite_q, query_by_id
    if ENGINE == "postgres":
        import asyncpg

        pg_pool = await asyncpg.create_pool(
            host=os.environ.get("DB_HOST", "db"),
            port=int(os.environ.get("DB_PORT", "5432")),
            user=os.environ.get("DB_USER", "bench"),
            password=os.environ.get("DB_PASS", "bench"),
            database=os.environ.get("DB_NAME", "bench"),
            min_size=1,
            max_size=POOL,
        )
        query_by_id = "SELECT id, name, payload FROM items WHERE id = $1"
    elif ENGINE == "mysql":
        import aiomysql

        my_pool = await aiomysql.create_pool(
            host=os.environ.get("DB_HOST", "db"),
            port=int(os.environ.get("DB_PORT", "3306")),
            user=os.environ.get("DB_USER", "bench"),
            password=os.environ.get("DB_PASS", "bench"),
            db=os.environ.get("DB_NAME", "bench"),
            minsize=1,
            maxsize=POOL,
            autocommit=True,
        )
        query_by_id = "SELECT id, name, payload FROM items WHERE id = %s"
    elif ENGINE == "sqlite":
        import aiosqlite

        path = os.environ.get("DB_PATH", "/data/bench.db")
        sqlite_q = asyncio.Queue()
        for _ in range(max(1, POOL)):
            conn = await aiosqlite.connect(path)
            await conn.execute("PRAGMA journal_mode=WAL")
            await conn.execute("PRAGMA synchronous=FULL")
            await conn.execute("PRAGMA busy_timeout=5000")
            sqlite_q.put_nowait(conn)
        query_by_id = "SELECT id, name, payload FROM items WHERE id = ?"
    else:
        return


async def pg_conn():
    return pg_pool


async def seed() -> None:
    if ENGINE == "postgres":
        async with pg_pool.acquire() as conn:
            await conn.execute(CREATE_TABLE)
            await conn.execute(CREATE_WRITES["postgres"])
            n = await conn.fetchval("SELECT COUNT(*) FROM items")
            if n >= ROWS:
                return
            await conn.execute("DELETE FROM items")
            await conn.executemany(
                "INSERT INTO items (id, name, payload) VALUES ($1, $2, $3)",
                [(i, f"item-{i}", PAYLOAD) for i in range(1, ROWS + 1)],
            )
    elif ENGINE == "mysql":
        async with my_pool.acquire() as conn:
            async with conn.cursor() as cur:
                await cur.execute(CREATE_TABLE)
                await cur.execute(CREATE_WRITES["mysql"])
                await cur.execute("SELECT COUNT(*) FROM items")
                n = (await cur.fetchone())[0]
                if n >= ROWS:
                    return
                await cur.execute("DELETE FROM items")
                await cur.executemany(
                    "INSERT INTO items (id, name, payload) VALUES (%s, %s, %s)",
                    [(i, f"item-{i}", PAYLOAD) for i in range(1, ROWS + 1)],
                )
    elif ENGINE == "sqlite":
        conn = await sqlite_q.get()
        try:
            await conn.execute(CREATE_TABLE)
            await conn.execute(CREATE_WRITES["sqlite"])
            async with conn.execute("SELECT COUNT(*) FROM items") as cur:
                n = (await cur.fetchone())[0]
            if n >= ROWS:
                return
            await conn.execute("DELETE FROM items")
            await conn.executemany(
                "INSERT INTO items (id, name, payload) VALUES (?, ?, ?)",
                [(i, f"item-{i}", PAYLOAD) for i in range(1, ROWS + 1)],
            )
            await conn.commit()
        finally:
            sqlite_q.put_nowait(conn)


async def seed_locked() -> None:
    """Seed once across uvicorn workers (file lock; startup only)."""
    if fcntl is None:
        await seed()
        return
    with open("/tmp/litebenchy-seed.lock", "w") as fh:
        fcntl.flock(fh, fcntl.LOCK_EX)
        try:
            await seed()
        finally:
            fcntl.flock(fh, fcntl.LOCK_UN)


async def db_fetch_one(item_id: int):
    if ENGINE == "postgres":
        async with pg_pool.acquire() as conn:
            row = await conn.fetchrow(query_by_id, item_id)
            return dict(row) if row else None
    if ENGINE == "mysql":
        async with my_pool.acquire() as conn:
            async with conn.cursor() as cur:
                await cur.execute(query_by_id, (item_id,))
                row = await cur.fetchone()
                if not row:
                    return None
                return {"id": row[0], "name": row[1], "payload": row[2]}
    if ENGINE == "sqlite":
        conn = await sqlite_q.get()
        try:
            async with conn.execute(query_by_id, (item_id,)) as cur:
                row = await cur.fetchone()
                if not row:
                    return None
                return {"id": row[0], "name": row[1], "payload": row[2]}
        finally:
            sqlite_q.put_nowait(conn)
    return None


async def send_json(send, status: int, obj) -> None:
    body = json.dumps(obj).encode()
    await send({"type": "http.response.start", "status": status,
                "headers": [(b"content-type", b"application/json"),
                            (b"content-length", str(len(body)).encode())]})
    await send({"type": "http.response.body", "body": body})


async def send_text(send, status: int, text: str) -> None:
    body = text.encode()
    await send({"type": "http.response.start", "status": status,
                "headers": [(b"content-type", b"text/plain; charset=utf-8"),
                            (b"content-length", str(len(body)).encode())]})
    await send({"type": "http.response.body", "body": body})


async def send_html(send, status: int, text: str) -> None:
    body = text.encode()
    await send({"type": "http.response.start", "status": status,
                "headers": [(b"content-type", b"text/html; charset=utf-8"),
                            (b"content-length", str(len(body)).encode())]})
    await send({"type": "http.response.body", "body": body})


async def app(scope, receive, send):
    global INFO
    if scope["type"] == "lifespan":
        while True:
            msg = await receive()
            if msg["type"] == "lifespan.startup":
                if ENGINE != "none":
                    ready = False
                    for _ in range(60):
                        try:
                            await init_db()
                            await seed_locked()
                            print(f"seeded {ROWS} rows (engine={ENGINE})", flush=True)
                            ready = True
                            break
                        except Exception as e:  # noqa: BLE001
                            print(f"db not ready ({ENGINE}): {e}", file=sys.stderr, flush=True)
                            await close_db()
                            await asyncio.sleep(1)
                    if not ready:
                        print("db init failed; refusing to start", file=sys.stderr, flush=True)
                        raise RuntimeError("db init failed")
                INFO = await gather_info()
                await send({"type": "lifespan.startup.complete"})
            elif msg["type"] == "lifespan.shutdown":
                await send({"type": "lifespan.shutdown.complete"})
                return
        return

    if scope["type"] != "http":
        return

    path = scope.get("path", "/")
    qs = parse_qs(scope.get("query_string", b"").decode())

    if path == "/":
        await send_html(send, 200, home_html())
        return

    if path == "/info":
        await send_json(send, 200, INFO)
        return

    if path == "/hello":
        resp = {"ok": True, "runtime": f"python {sys.version.split()[0]}",
                "message": "hello, world", "ts": int(asyncio.get_event_loop().time() * 1000)}
        if qs.get("work", ["1"])[0] != "0":
            resp["work"] = compute_work()
        await send_json(send, 200, resp)
        return

    if path == "/heavy":
        rounds = heavy_rounds(qs.get("rounds", [str(HEAVY_ROUNDS)])[0])
        await send_json(
            send,
            200,
            {
                "ok": True,
                "runtime": f"python {sys.version.split()[0]}",
                "mode": "heavy",
                "work": compute_heavy(rounds),
                "ts": int(asyncio.get_event_loop().time() * 1000),
            },
        )
        return

    if path == "/db":
        if ENGINE == "none":
            await send_text(send, 503, "no db configured")
            return
        try:
            item_id = int(qs.get("id", ["1"])[0])
        except ValueError:
            item_id = 1
        try:
            row = await db_fetch_one(item_id)
        except Exception as e:  # noqa: BLE001
            await send_text(send, 500, str(e))
            return
        if not row:
            await send_text(send, 404, "not found")
            return
        row["id"] = int(row["id"])
        await send_json(send, 200, row)
        return

    if path == "/write" and scope.get("method") == "POST":
        if ENGINE == "none":
            await send_text(send, 503, "no db configured")
            return
        ts = int(time.time() * 1000)
        payload = "litebenchy-write"
        try:
            if ENGINE == "postgres":
                async with pg_pool.acquire() as conn:
                    wid = await conn.fetchval(
                        "INSERT INTO writes (ts, payload) VALUES ($1, $2) RETURNING id",
                        ts,
                        payload,
                    )
            elif ENGINE == "mysql":
                async with my_pool.acquire() as conn:
                    async with conn.cursor() as cur:
                        await cur.execute(
                            "INSERT INTO writes (ts, payload) VALUES (%s, %s)",
                            (ts, payload),
                        )
                        wid = cur.lastrowid
            else:
                conn = await sqlite_q.get()
                try:
                    async with conn.execute(
                        "INSERT INTO writes (ts, payload) VALUES (?, ?)", (ts, payload)
                    ) as cur:
                        wid = cur.lastrowid
                    await conn.commit()
                finally:
                    sqlite_q.put_nowait(conn)
        except Exception as e:  # noqa: BLE001
            await send_text(send, 500, str(e))
            return
        await send_json(send, 201, {"ok": True, "id": int(wid)})
        return

    if path == "/health":
        await send_text(send, 200, "ok\n")
        return

    await send_text(send, 404, "not found")
