const http = require('node:http');
const crypto = require('node:crypto');
const fs = require('node:fs');
const os = require('node:os');

const ENGINE = (process.env.DB_ENGINE || 'none').toLowerCase();
const PORT = parseInt(process.env.PORT || '8080', 10);
const POOL = parseInt(process.env.DB_POOL || '20', 10);
const ROWS = 10000;
const PAYLOAD = 'abcdefghij'.repeat(20); // 200 chars

const HEAVY_BYTES = 65536;
const HEAVY_ROUNDS = 1024;
const HEAVY_PAYLOAD = 16384;
const HEAVY_PATTERN = Buffer.from('litebenchy-heavy-');

let db = null;
let queryById = null;
let insertSql = null;
let info = {};

const CREATE_TABLE =
  'CREATE TABLE IF NOT EXISTS items (id BIGINT PRIMARY KEY, name VARCHAR(64) NOT NULL, payload VARCHAR(512) NOT NULL)';

const CREATE_WRITES = {
  sqlite:
    'CREATE TABLE IF NOT EXISTS writes (id INTEGER PRIMARY KEY AUTOINCREMENT, ts BIGINT NOT NULL, payload VARCHAR(64) NOT NULL)',
  mysql:
    'CREATE TABLE IF NOT EXISTS writes (id BIGINT AUTO_INCREMENT PRIMARY KEY, ts BIGINT NOT NULL, payload VARCHAR(64) NOT NULL)',
  postgres:
    'CREATE TABLE IF NOT EXISTS writes (id BIGSERIAL PRIMARY KEY, ts BIGINT NOT NULL, payload VARCHAR(64) NOT NULL)',
};

const HOME_HTML = fs.readFileSync(require('node:path').join(__dirname, 'home.html'), 'utf8');

function iconSpan(slug, label) {
  return `<img src="https://cdn.simpleicons.org/${slug}/f8f2e7" alt="${label}" title="${label}">`;
}

function fact(key, value) {
  return `<div class="fact"><span class="k">${key}</span><span class="v">${value}</span></div>`;
}

function rowGet(route, desc) {
  return `<a class="row" href="${route}"><span class="no"></span><span class="m">GET</span><span class="path">${route}</span><span class="leader"></span><span class="desc">${desc}</span><span class="act">→</span></a>`;
}

function rowPost(route, desc) {
  return `<form class="row" method="post" action="${route}"><span class="no"></span><span class="m post">POST</span><span class="path">${route}</span><span class="leader"></span><span class="desc">${desc}</span><button class="act" type="submit" aria-label="Run POST ${route}">→</button></form>`;
}

function dbInfo(engine) {
  if (engine === 'sqlite') return ['sqlite', 'SQLite'];
  if (engine === 'mysql') return ['mysql', 'MySQL'];
  if (engine === 'postgres') return ['postgresql', 'PostgreSQL'];
  return ['', ''];
}

function homePage() {
  let icons = iconSpan('nodedotjs', 'Node.js');
  let facts = fact('runtime', `node ${process.version}`);
  let rows =
    rowGet('/hello', '5-op unit-of-work bundle') +
    rowGet('/hello?work=0', 'JSON only · pure HTTP floor') +
    rowGet('/heavy', 'CPU + payload heavy workload');
  let count = '04';

  if (ENGINE !== 'none') {
    const [slug, label] = dbInfo(ENGINE);
    if (slug) {
      icons += `<span class="plus">+</span>` + iconSpan(slug, label);
      facts += fact('database', label);
    }
    facts += fact('seeded rows', '10,000');
    rows += rowGet(`/db?id=${Math.floor(Math.random() * ROWS) + 1}`, 'read one row from items');
    rows += rowPost('/write', 'insert one durable row');
    count = '06';
  }

  facts += '<div class="fact"><span class="k">status</span><span class="v ready">ready</span></div>';
  facts += '<div class="fact"><span class="k">docs</span><span class="v"><a href="https://litebenchy.e4dx.com" target="_blank" rel="noreferrer">litebenchy.e4dx.com ↗</a></span></div>';
  rows += rowGet('/health', 'readiness check');

  return HOME_HTML.replace('{{ICONS}}', icons)
    .replace('{{FACTS}}', facts)
    .replace('{{ROWS}}', rows)
    .replace('{{CONFIG}}', configHtml())
    .replace('{{COUNT}}', count);
}

function sleep(ms) {
  return new Promise((r) => setTimeout(r, ms));
}

function initDb() {
  const host = process.env.DB_HOST || 'db';
  const user = process.env.DB_USER || 'bench';
  const pass = process.env.DB_PASS || 'bench';
  const name = process.env.DB_NAME || 'bench';

  if (ENGINE === 'mysql') {
    const mysql = require('mysql2/promise');
    const port = parseInt(process.env.DB_PORT || '3306', 10);
    db = mysql.createPool({
      host, port, user, password: pass, database: name,
      connectionLimit: POOL, waitForConnections: true,
      supportBigNumbers: true, bigNumberStrings: false,
      allowPublicKeyRetrieval: true,
    });
    queryById = 'SELECT id, name, payload FROM items WHERE id = ?';
    insertSql = 'INSERT INTO items (id, name, payload) VALUES (?, ?, ?)';
  } else if (ENGINE === 'postgres') {
    const { Pool } = require('pg');
    const port = parseInt(process.env.DB_PORT || '5432', 10);
    db = new Pool({ host, port, user, password: pass, database: name, max: POOL });
    queryById = 'SELECT id, name, payload FROM items WHERE id = $1';
    insertSql = 'INSERT INTO items (id, name, payload) VALUES ($1, $2, $3)';
  } else if (ENGINE === 'sqlite') {
    const Database = require('better-sqlite3');
    const path = process.env.DB_PATH || '/data/bench.db';
    db = new Database(path);
    db.pragma('journal_mode = WAL');
    db.pragma('synchronous = FULL');
    db.pragma('busy_timeout = 5000');
    queryById = 'SELECT id, name, payload FROM items WHERE id = ?';
    insertSql = 'INSERT INTO items (id, name, payload) VALUES (?, ?, ?)';
  }
}

async function exec(sql, params = []) {
  if (ENGINE === 'sqlite') {
    if (params.length === 0) return db.exec(sql);
    return db.prepare(sql).run(...params);
  }
  return db.query(sql, params);
}

async function queryRows(sql, params = []) {
  if (ENGINE === 'sqlite') return db.prepare(sql).all(...params);
  const r = await db.query(sql, params);
  return Array.isArray(r) ? r[0] : r.rows;
}

async function queryOne(sql, params = []) {
  const rows = await queryRows(sql, params);
  return rows && rows.length ? rows[0] : null;
}

async function seed() {
  if (!db) return;
  await exec(CREATE_TABLE);
  await exec(CREATE_WRITES[ENGINE]);
  const row = await queryOne('SELECT COUNT(*) AS n FROM items');
  const n = parseInt(row ? (row.n ?? row.count ?? 0) : 0, 10);
  if (n >= ROWS) return;
  await exec('DELETE FROM items');

  if (ENGINE === 'sqlite') {
    const ins = db.prepare(insertSql);
    const tx = db.transaction((rows) => {
      for (const r of rows) ins.run(...r);
    });
    let chunk = [];
    for (let i = 1; i <= ROWS; i++) {
      chunk.push([i, `item-${i}`, PAYLOAD]);
      if (chunk.length === 1000) { tx(chunk); chunk = []; }
    }
    if (chunk.length) tx(chunk);
    return;
  }

  const batch = 500;
  for (let start = 1; start <= ROWS; start += batch) {
    const values = [];
    const params = [];
    let p = 1;
    const end = Math.min(start + batch - 1, ROWS);
    for (let i = start; i <= end; i++) {
      if (ENGINE === 'mysql') {
        values.push('(?, ?, ?)');
        params.push(i, `item-${i}`, PAYLOAD);
      } else {
        values.push(`($${p}, $${p + 1}, $${p + 2})`);
        p += 3;
        params.push(i, `item-${i}`, PAYLOAD);
      }
    }
    await db.query(`INSERT INTO items (id, name, payload) VALUES ${values.join(', ')}`, params);
  }
}

function computeWork() {
  let sum = 0;
  for (let i = 1; i <= 1000; i++) sum += i * i;
  const sha = crypto.createHash('sha256').update('litebenchy').digest('hex').slice(0, 16);
  const reversed = 'hello, world'.split('').reverse().join('');
  const numbers = Array.from({ length: 10 }, (_, i) => (i + 1) * 2);
  return { sum_squares: sum, sha256: sha, reversed, numbers };
}

function heavyRoundCount(raw) {
  const n = parseInt(raw || String(HEAVY_ROUNDS), 10);
  if (!Number.isFinite(n)) return HEAVY_ROUNDS;
  return Math.max(1, Math.min(4096, n));
}

// Deterministic CPU + payload bundle: 1024 rounds of sha256(acc || 64 KiB buffer),
// then a 16 KiB payload derived from the final digest. Must match every stack.
function computeHeavy(rounds) {
  const buf = Buffer.alloc(HEAVY_BYTES);
  for (let i = 0; i < HEAVY_BYTES; i++) buf[i] = HEAVY_PATTERN[i % HEAVY_PATTERN.length];
  let acc = crypto.createHash('sha256').update(buf).digest();
  for (let i = 0; i < rounds; i++) {
    acc = crypto.createHash('sha256').update(acc).update(buf).digest();
  }
  const hexSum = acc.toString('hex');
  const unit = `${hexSum},`;
  const reps = Math.ceil(HEAVY_PAYLOAD / unit.length);
  return {
    rounds,
    bytes: HEAVY_BYTES,
    sha256: hexSum.slice(0, 16),
    payload: unit.repeat(reps).slice(0, HEAVY_PAYLOAD),
  };
}

function sendJson(res, status, obj) {
  const body = JSON.stringify(obj);
  res.writeHead(status, { 'Content-Type': 'application/json', 'Content-Length': Buffer.byteLength(body) });
  res.end(body);
}

function sendText(res, status, text) {
  res.writeHead(status, { 'Content-Type': 'text/plain; charset=utf-8' });
  res.end(text);
}

function sendHtml(res, status, text) {
  res.writeHead(status, { 'Content-Type': 'text/html; charset=utf-8' });
  res.end(text);
}

async function handleHello(url, res) {
  const resp = {
    ok: true,
    runtime: `node ${process.version}`,
    message: 'hello, world',
    ts: Date.now(),
  };
  if (url.searchParams.get('work') !== '0') resp.work = computeWork();
  sendJson(res, 200, resp);
}

function handleHeavy(url, res) {
  const rounds = heavyRoundCount(url.searchParams.get('rounds'));
  sendJson(res, 200, {
    ok: true,
    runtime: `node ${process.version}`,
    mode: 'heavy',
    work: computeHeavy(rounds),
    ts: Date.now(),
  });
}

async function handleDb(url, res) {
  if (!db) return sendText(res, 503, 'no db configured');
  const id = parseInt(url.searchParams.get('id') || '1', 10);
  const row = await queryOne(queryById, [id]);
  if (!row) return sendText(res, 404, 'not found');
  row.id = Number(row.id);
  sendJson(res, 200, row);
}

async function handleWrite(res) {
  if (!db) return sendText(res, 503, 'no db configured');
  const ts = Date.now();
  const payload = 'litebenchy-write';
  if (ENGINE === 'postgres') {
    const r = await db.query('INSERT INTO writes (ts, payload) VALUES ($1, $2) RETURNING id', [ts, payload]);
    return sendJson(res, 201, { ok: true, id: Number(r.rows[0].id) });
  }
  if (ENGINE === 'mysql') {
    const [r] = await db.query('INSERT INTO writes (ts, payload) VALUES (?, ?)', [ts, payload]);
    return sendJson(res, 201, { ok: true, id: Number(r.insertId) });
  }
  const info = db.prepare('INSERT INTO writes (ts, payload) VALUES (?, ?)').run(ts, payload);
  sendJson(res, 201, { ok: true, id: Number(info.lastInsertRowid) });
}

function readTrim(path) {
  try { return fs.readFileSync(path, 'utf8').trim(); } catch { return ''; }
}

function cgroupCpuLimit() {
  const v = readTrim('/sys/fs/cgroup/cpu.max');
  if (v) {
    const [q, p] = v.split(/\s+/);
    if (q === 'max') return 'unlimited';
    const qn = parseFloat(q);
    const pn = parseFloat(p);
    if (qn > 0 && pn > 0) return `${(qn / pn).toFixed(2)} cores`;
  }
  return 'unlimited';
}

function cgroupMemoryLimit() {
  for (const p of ['/sys/fs/cgroup/memory.max', '/sys/fs/cgroup/memory/memory.limit_in_bytes']) {
    const v = readTrim(p);
    if (!v) continue;
    if (v === 'max') return 'unlimited';
    const n = parseInt(v, 10);
    if (n > 0 && n < 2 ** 60) return `${Math.round(n / 1024 / 1024)} MB`;
  }
  return 'unlimited';
}

function firstField(s) {
  return String(s || '').split(/[ -]/)[0];
}

async function gatherInfo() {
  const cpu = (os.cpus() || []).length || 1;
  const out = {
    runtime: `node ${process.version}`,
    cpu,
    workers: 1,
    concurrency: '1 event loop',
    pool_per_worker: 0,
    pool_total: 0,
    database: 'none',
    max_connections: 0,
    cpu_limit: cgroupCpuLimit(),
    memory_limit: cgroupMemoryLimit(),
  };
  if (!db) return out;
  out.pool_per_worker = POOL;
  out.pool_total = POOL;
  try {
    if (ENGINE === 'postgres') {
      const v = await db.query('SHOW server_version');
      const mc = await db.query('SHOW max_connections');
      out.database = `postgres ${firstField(v.rows[0].server_version)}`;
      out.max_connections = parseInt(mc.rows[0].max_connections, 10) || 0;
    } else if (ENGINE === 'mysql') {
      const [v] = await db.query('SELECT VERSION() AS v');
      const [mc] = await db.query("SHOW VARIABLES LIKE 'max_connections'");
      out.database = `mysql ${firstField(v[0].v)}`;
      out.max_connections = parseInt(mc[0] && mc[0].Value, 10) || 0;
    } else if (ENGINE === 'sqlite') {
      const v = db.prepare('SELECT sqlite_version() AS v').get();
      out.database = `sqlite ${v ? v.v : ''}`;
    }
  } catch (e) {
    console.error(`info: ${e.message}`);
  }
  return out;
}

function configHtml() {
  const items = [
    cfg('cpu', `${info.cpu} visible cores`),
    cfg('workers', info.concurrency),
  ];
  if (info.database === 'none') {
    items.push(cfg('db pool', 'n/a'), cfg('database', 'none'));
  } else {
    items.push(cfg('db pool', poolText()), cfg('database', dbText()));
  }
  items.push(cfg('limits', `${info.cpu_limit} cpu · ${info.memory_limit} mem`));
  return items.join('');
}

function cfg(k, v) {
  return `<div class="cfg-item"><span class="k">${k}</span><span class="v">${escapeHtml(v)}</span></div>`;
}

function escapeHtml(s) {
  return String(s).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
}

function poolText() {
  if (!info.pool_total) return 'n/a';
  if (info.pool_per_worker === info.pool_total) {
    return `${info.pool_per_worker} / process · ${info.pool_total} total`;
  }
  return `${info.pool_per_worker} / worker · ${info.pool_total} total`;
}

function dbText() {
  if (String(info.database).startsWith('sqlite')) return `${info.database} · single writer`;
  if (info.max_connections > 0) return `${info.database} · ${info.max_connections} max conns`;
  return info.database;
}

async function main() {
  if (ENGINE !== 'none') {
    let ok = false;
    for (let i = 0; i < 60; i++) {
      try {
        initDb();
        await queryRows('SELECT 1');
        await seed();
        ok = true;
        break;
      } catch (e) {
        console.error(`db not ready (${ENGINE}): ${e.message}`);
        if (db) {
          try {
            if (typeof db.end === 'function') await db.end();
            else if (typeof db.close === 'function') db.close();
          } catch {}
        }
        db = null;
        await sleep(1000);
      }
    }
    if (!ok) { console.error('db init failed'); process.exit(1); }
    console.log(`seeded ${ROWS} rows (engine=${ENGINE})`);
  }

  info = await gatherInfo();

  const server = http.createServer(async (req, res) => {
    const url = new URL(req.url, 'http://localhost');
    try {
      if (url.pathname === '/hello') return await handleHello(url, res);
      if (url.pathname === '/heavy') return handleHeavy(url, res);
      if (url.pathname === '/') return sendHtml(res, 200, homePage());
      if (url.pathname === '/info') return sendJson(res, 200, info);
      if (url.pathname === '/db') return await handleDb(url, res);
      if (url.pathname === '/write' && req.method === 'POST') return await handleWrite(res);
      if (url.pathname === '/health') return sendText(res, 200, 'ok\n');
      sendText(res, 404, 'not found');
    } catch (e) {
      sendText(res, 500, e.message);
    }
  });

  server.listen(PORT, () => console.log(`listening on :${PORT} (engine=${ENGINE})`));
}

main();
