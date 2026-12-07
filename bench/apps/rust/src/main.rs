use axum::{
    Json, Router,
    extract::{Query, State},
    http::StatusCode,
    response::{Html, IntoResponse},
    routing::{get, post},
};
use serde::{Deserialize, Serialize};
use sha2::{Digest, Sha256};
use sqlx::{
    MySqlPool, PgPool, QueryBuilder, SqlitePool, mysql::MySqlPoolOptions, postgres::PgPoolOptions,
    sqlite::SqlitePoolOptions,
};
use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::Arc;
use std::time::{Duration, Instant, SystemTime, UNIX_EPOCH};

const ROWS: i64 = 10000;

const HOME_HTML: &str = include_str!("home.html");

#[derive(Clone)]
enum Db {
    None,
    Pg(PgPool),
    My(MySqlPool),
    Sqlite(SqlitePool),
}

#[derive(Clone)]
struct AppState {
    db: Arc<Db>,
}

#[derive(Serialize)]
struct Hello {
    ok: bool,
    runtime: String,
    message: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    work: Option<Work>,
    ts: u128,
}

#[derive(Serialize)]
struct Work {
    sum_squares: i64,
    sha256: String,
    reversed: String,
    numbers: Vec<i64>,
}

#[derive(Serialize)]
struct Item {
    id: i64,
    name: String,
    payload: String,
}

#[derive(Deserialize)]
struct HelloQuery {
    work: Option<String>,
}

#[derive(Deserialize)]
struct DbQuery {
    id: Option<i64>,
}

fn now_ms() -> u128 {
    SystemTime::now().duration_since(UNIX_EPOCH).unwrap().as_millis()
}

fn env_or(key: &str, def: &str) -> String {
    std::env::var(key).unwrap_or_else(|_| def.to_string())
}

/// Picks a row that exists in the seeded table so a home-page refresh tests a
/// different key each time. The counter guarantees consecutive calls differ.
fn random_item_id() -> u64 {
    static SEQ: AtomicU64 = AtomicU64::new(0);
    let k = SEQ.fetch_add(1, Ordering::Relaxed);
    (now_ms() as u64 + k.wrapping_mul(7919)) % 10_000 + 1
}

fn compute_work() -> Work {
    let mut sum: i64 = 0;
    for i in 1..=1000 {
        sum += i * i;
    }
    let mut h = Sha256::new();
    h.update(b"litebenchy");
    let digest = hex::encode(h.finalize());
    Work {
        sum_squares: sum,
        sha256: digest[..16].to_string(),
        reversed: "hello, world".chars().rev().collect(),
        numbers: (1..=10).map(|i| i * 2).collect(),
    }
}

async fn hello(Query(q): Query<HelloQuery>) -> impl IntoResponse {
    let with_work = q.work.as_deref() != Some("0");
    Json(Hello {
        ok: true,
        runtime: "rust".to_string(),
        message: "hello, world".to_string(),
        work: if with_work { Some(compute_work()) } else { None },
        ts: now_ms(),
    })
}

async fn health() -> &'static str {
    "ok\n"
}

fn icon_span(slug: &str, label: &str) -> String {
    format!("<img src=\"https://cdn.simpleicons.org/{slug}/f8f2e7\" alt=\"{label}\" title=\"{label}\">")
}

fn fact(key: &str, value: &str) -> String {
    format!("<div class=\"fact\"><span class=\"k\">{key}</span><span class=\"v\">{value}</span></div>")
}

fn row_get(path: &str, desc: &str) -> String {
    format!(
        "<a class=\"row\" href=\"{path}\"><span class=\"no\"></span><span class=\"m\">GET</span><span class=\"path\">{path}</span><span class=\"leader\"></span><span class=\"desc\">{desc}</span><span class=\"act\">→</span></a>"
    )
}

fn row_post(path: &str, desc: &str) -> String {
    format!(
        "<form class=\"row\" method=\"post\" action=\"{path}\"><span class=\"no\"></span><span class=\"m post\">POST</span><span class=\"path\">{path}</span><span class=\"leader\"></span><span class=\"desc\">{desc}</span><button class=\"act\" type=\"submit\" aria-label=\"Run POST {path}\">→</button></form>"
    )
}

async fn home() -> Html<String> {
    let engine = std::env::var("DB_ENGINE").unwrap_or_else(|_| "none".to_string());
    let mut icons = icon_span("rust", "Rust");
    let mut facts = fact("runtime", "rust");
    let mut rows = row_get("/hello", "5-op unit-of-work bundle");
    rows.push_str(&row_get("/hello?work=0", "JSON only · pure HTTP floor"));
    let mut count = "03";

    if engine != "none" {
        let (slug, label) = match engine.as_str() {
            "sqlite" => ("sqlite", "SQLite"),
            "mysql" => ("mysql", "MySQL"),
            "postgres" => ("postgresql", "PostgreSQL"),
            _ => ("", ""),
        };
        if !slug.is_empty() {
            icons.push_str("<span class=\"plus\">+</span>");
            icons.push_str(&icon_span(slug, label));
            facts.push_str(&fact("database", label));
        }
        facts.push_str(&fact("seeded rows", "10,000"));
        rows.push_str(&row_get(
            &format!("/db?id={}", random_item_id()),
            "read one row from items",
        ));
        rows.push_str(&row_post("/write", "insert one durable row"));
        count = "05";
    }

    facts.push_str("<div class=\"fact\"><span class=\"k\">status</span><span class=\"v ready\">ready</span></div>");
    facts.push_str("<div class=\"fact\"><span class=\"k\">docs</span><span class=\"v\"><a href=\"https://litebenchy.e4dx.com\" target=\"_blank\" rel=\"noreferrer\">litebenchy.e4dx.com ↗</a></span></div>");
    rows.push_str(&row_get("/health", "readiness check"));

    let page = HOME_HTML
        .replace("{{ICONS}}", &icons)
        .replace("{{FACTS}}", &facts)
        .replace("{{ROWS}}", &rows)
        .replace("{{COUNT}}", count);
    Html(page)
}

async fn write_handler(State(st): State<AppState>) -> impl IntoResponse {
    let ts = now_ms() as i64;
    let payload = "litebenchy-write";
    let res: Result<i64, sqlx::Error> = match &*st.db {
        Db::None => return (StatusCode::SERVICE_UNAVAILABLE, "no db configured").into_response(),
        Db::Pg(pool) => {
            sqlx::query_scalar("INSERT INTO writes (ts, payload) VALUES ($1, $2) RETURNING id")
                .bind(ts)
                .bind(payload)
                .fetch_one(pool)
                .await
        }
        Db::My(pool) => match sqlx::query("INSERT INTO writes (ts, payload) VALUES (?, ?)")
            .bind(ts)
            .bind(payload)
            .execute(pool)
            .await
        {
            Ok(r) => Ok(r.last_insert_id() as i64),
            Err(e) => Err(e),
        },
        Db::Sqlite(pool) => match sqlx::query("INSERT INTO writes (ts, payload) VALUES (?, ?)")
            .bind(ts)
            .bind(payload)
            .execute(pool)
            .await
        {
            Ok(r) => Ok(r.last_insert_rowid() as i64),
            Err(e) => Err(e),
        },
    };
    match res {
        Ok(id) => (StatusCode::CREATED, Json(serde_json::json!({"ok": true, "id": id}))).into_response(),
        Err(e) => (StatusCode::INTERNAL_SERVER_ERROR, e.to_string()).into_response(),
    }
}

async fn db_handler(State(st): State<AppState>, Query(q): Query<DbQuery>) -> impl IntoResponse {
    let id = q.id.unwrap_or(1);
    let res: Result<Option<(i64, String, String)>, sqlx::Error> = match &*st.db {
        Db::None => return (StatusCode::SERVICE_UNAVAILABLE, "no db configured").into_response(),
        Db::Pg(pool) => {
            sqlx::query_as::<_, (i64, String, String)>("SELECT id, name, payload FROM items WHERE id = $1")
                .bind(id)
                .fetch_optional(pool)
                .await
        }
        Db::My(pool) => {
            sqlx::query_as::<_, (i64, String, String)>("SELECT id, name, payload FROM items WHERE id = ?")
                .bind(id)
                .fetch_optional(pool)
                .await
        }
        Db::Sqlite(pool) => {
            sqlx::query_as::<_, (i64, String, String)>("SELECT id, name, payload FROM items WHERE id = ?")
                .bind(id)
                .fetch_optional(pool)
                .await
        }
    };
    match res {
        Ok(Some((id, name, payload))) => Json(Item { id, name, payload }).into_response(),
        Ok(None) => (StatusCode::NOT_FOUND, "not found").into_response(),
        Err(e) => (StatusCode::INTERNAL_SERVER_ERROR, e.to_string()).into_response(),
    }
}

async fn connect(engine: &str) -> Result<Db, String> {
    let host = env_or("DB_HOST", "db");
    let user = env_or("DB_USER", "bench");
    let pass = env_or("DB_PASS", "bench");
    let name = env_or("DB_NAME", "bench");
    let pool_size = env_or("DB_POOL", "10").parse::<u32>().unwrap_or(10);
    let deadline = Instant::now() + Duration::from_secs(60);

    loop {
        let attempt: Result<Db, String> = match engine {
            "postgres" => {
                let port = env_or("DB_PORT", "5432");
                let dsn = format!("postgres://{user}:{pass}@{host}:{port}/{name}?sslmode=disable");
                PgPoolOptions::new()
                    .max_connections(pool_size)
                    .connect(&dsn)
                    .await
                    .map(Db::Pg)
                    .map_err(|e| e.to_string())
            }
            "mysql" => {
                let port = env_or("DB_PORT", "3306");
                let dsn = format!("mysql://{user}:{pass}@{host}:{port}/{name}");
                MySqlPoolOptions::new()
                    .max_connections(pool_size)
                    .connect(&dsn)
                    .await
                    .map(Db::My)
                    .map_err(|e| e.to_string())
            }
            "sqlite" => {
                let path = env_or("DB_PATH", "/data/bench.db");
                let dsn = format!("sqlite://{path}?mode=rwc");
                match SqlitePoolOptions::new().max_connections(pool_size).connect(&dsn).await {
                    Ok(pool) => {
                        let _ = sqlx::query("PRAGMA journal_mode=WAL").execute(&pool).await;
                        let _ = sqlx::query("PRAGMA synchronous=FULL").execute(&pool).await;
                        let _ = sqlx::query("PRAGMA busy_timeout=5000").execute(&pool).await;
                        Ok(Db::Sqlite(pool))
                    }
                    Err(e) => Err(e.to_string()),
                }
            }
            _ => return Err(format!("DB_ENGINE must be sqlite|postgres|mysql|none, got {engine}")),
        };

        match attempt {
            Ok(db) => return Ok(db),
            Err(e) => {
                if Instant::now() > deadline {
                    return Err(e);
                }
                eprintln!("db not ready ({engine}): {e}");
                tokio::time::sleep(Duration::from_secs(1)).await;
            }
        }
    }
}

async fn seed(db: &Db) -> Result<(), sqlx::Error> {
    const CREATE: &str = "CREATE TABLE IF NOT EXISTS items (id BIGINT PRIMARY KEY, name VARCHAR(64) NOT NULL, payload VARCHAR(512) NOT NULL)";
    let rows: Vec<(i64, String, String)> =
        (1..=ROWS).map(|i| (i, format!("item-{i}"), "abcdefghij".repeat(20))).collect();

    macro_rules! seed_pool {
        ($pool:expr, $dbty:ty) => {{
            sqlx::query(CREATE).execute($pool).await?;
            let n: i64 = sqlx::query_scalar("SELECT COUNT(*) FROM items").fetch_one($pool).await?;
            if n < ROWS {
                sqlx::query("DELETE FROM items").execute($pool).await?;
                for chunk in rows.chunks(500) {
                    let mut qb: QueryBuilder<'_, $dbty> = QueryBuilder::new("INSERT INTO items (id, name, payload) ");
                    qb.push_values(chunk.iter(), |mut b, (id, name, payload)| {
                        b.push_bind(*id).push_bind(name.as_str()).push_bind(payload.as_str());
                    });
                    qb.build().execute($pool).await?;
                }
            }
        }};
    }

    match db {
        Db::None => {}
        Db::Pg(pool) => seed_pool!(pool, sqlx::Postgres),
        Db::My(pool) => seed_pool!(pool, sqlx::MySql),
        Db::Sqlite(pool) => seed_pool!(pool, sqlx::Sqlite),
    }

    match db {
        Db::None => {}
        Db::Pg(pool) => {
            sqlx::query("CREATE TABLE IF NOT EXISTS writes (id BIGSERIAL PRIMARY KEY, ts BIGINT NOT NULL, payload VARCHAR(64) NOT NULL)")
                .execute(pool)
                .await?;
        }
        Db::My(pool) => {
            sqlx::query("CREATE TABLE IF NOT EXISTS writes (id BIGINT AUTO_INCREMENT PRIMARY KEY, ts BIGINT NOT NULL, payload VARCHAR(64) NOT NULL)")
                .execute(pool)
                .await?;
        }
        Db::Sqlite(pool) => {
            sqlx::query("CREATE TABLE IF NOT EXISTS writes (id INTEGER PRIMARY KEY AUTOINCREMENT, ts BIGINT NOT NULL, payload VARCHAR(64) NOT NULL)")
                .execute(pool)
                .await?;
        }
    }
    Ok(())
}

#[tokio::main]
async fn main() {
    let engine = std::env::var("DB_ENGINE").unwrap_or_default().to_lowercase();
    let engine = if engine.is_empty() { "none".to_string() } else { engine };

    let db = if engine == "none" {
        Db::None
    } else {
        match connect(&engine).await {
            Ok(db) => {
                if let Err(e) = seed(&db).await {
                    eprintln!("seed failed: {e}");
                    std::process::exit(1);
                }
                println!("seeded {ROWS} rows (engine={engine})");
                db
            }
            Err(e) => {
                eprintln!("db init: {e}");
                std::process::exit(1);
            }
        }
    };

    let state = AppState { db: Arc::new(db) };
    let app = Router::new()
        .route("/hello", get(hello))
        .route("/", get(home))
        .route("/db", get(db_handler))
        .route("/write", post(write_handler))
        .route("/health", get(health))
        .with_state(state);

    let port = env_or("PORT", "8080");
    let listener = tokio::net::TcpListener::bind(format!("0.0.0.0:{port}")).await.expect("bind");
    println!("listening on :{port} (engine={engine})");
    axum::serve(listener, app).await.expect("serve");
}
