import asyncio
import hashlib
import json
import os
import random
import sys
from pathlib import Path
import time
from urllib.parse import parse_qs

ENGINE = (os.environ.get("DB_ENGINE") or "none").lower()
PORT = int(os.environ.get("PORT", "8080"))
POOL = int(os.environ.get("DB_POOL", "10"))
ROWS = 10000
PAYLOAD = "abcdefghij" * 20  # 200 chars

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
    rows = row_get("/hello", "5-op unit-of-work bundle") + row_get(
        "/hello?work=0", "JSON only · pure HTTP floor"
    )
    count = "03"

    if ENGINE != "none":
        slug, label = DB_INFO.get(ENGINE, ("", ""))
        if slug:
            icons += f'<span class="plus">+</span>' + icon_span(slug, label)
            facts += fact("database", label)
        facts += fact("seeded rows", "10,000")
        rows += row_get(f"/db?id={random.randint(1, ROWS)}", "read one row from items")
        rows += row_post("/write", "insert one durable row")
        count = "05"

    facts += '<div class="fact"><span class="k">status</span><span class="v ready">ready</span></div>'
    facts += '<div class="fact"><span class="k">docs</span><span class="v"><a href="https://litebenchy.e4dx.com" target="_blank" rel="noreferrer">litebenchy.e4dx.com ↗</a></span></div>'
    rows += row_get("/health", "readiness check")

    return (
        HOME_HTML.replace("{{ICONS}}", icons)
        .replace("{{FACTS}}", facts)
        .replace("{{ROWS}}", rows)
        .replace("{{COUNT}}", count)
    )


pg_pool = None
my_pool = None
sqlite_q: asyncio.Queue | None = None
query_by_id = None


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
    if scope["type"] == "lifespan":
        while True:
            msg = await receive()
            if msg["type"] == "lifespan.startup":
                if ENGINE != "none":
                    ready = False
                    for _ in range(60):
                        try:
                            await init_db()
                            await seed()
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

    if path == "/hello":
        resp = {"ok": True, "runtime": f"python {sys.version.split()[0]}",
                "message": "hello, world", "ts": int(asyncio.get_event_loop().time() * 1000)}
        if qs.get("work", ["1"])[0] != "0":
            resp["work"] = compute_work()
        await send_json(send, 200, resp)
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
