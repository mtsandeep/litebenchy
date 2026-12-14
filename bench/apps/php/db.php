<?php

const HEAVY_BYTES = 65536;
const HEAVY_ROUNDS = 1024;
const HEAVY_PAYLOAD = 16384;
const HEAVY_PATTERN = 'litebenchy-heavy-';

function db_engine(): string
{
    return strtolower(getenv('DB_ENGINE') ?: 'none');
}

function db_pdo(bool $retry = false): PDO
{
    $engine = db_engine();
    $host = getenv('DB_HOST') ?: 'db';
    $user = getenv('DB_USER') ?: 'bench';
    $pass = getenv('DB_PASS') ?: 'bench';
    $name = getenv('DB_NAME') ?: 'bench';

    switch ($engine) {
        case 'mysql':
            $port = getenv('DB_PORT') ?: '3306';
            $dsn = "mysql:host=$host;port=$port;dbname=$name;charset=utf8mb4";
            break;
        case 'postgres':
            $port = getenv('DB_PORT') ?: '5432';
            $dsn = "pgsql:host=$host;port=$port;dbname=$name";
            break;
        case 'sqlite':
            $path = getenv('DB_PATH') ?: '/data/bench.db';
            $dsn = "sqlite:$path";
            break;
        default:
            throw new RuntimeException('no db configured');
    }

    $opts = [
        PDO::ATTR_ERRMODE => PDO::ERRMODE_EXCEPTION,
        PDO::ATTR_PERSISTENT => true,
    ];

    $attempts = $retry ? 60 : 1;
    $last = null;
    for ($i = 0; $i < $attempts; $i++) {
        try {
            $pdo = $engine === 'sqlite'
                ? new PDO($dsn, null, null, $opts)
                : new PDO($dsn, $user, $pass, $opts);
            if ($engine === 'sqlite') {
                $pdo->exec('PRAGMA journal_mode=WAL');
                $pdo->exec('PRAGMA synchronous=FULL');
                $pdo->exec('PRAGMA busy_timeout=5000');
            }
            return $pdo;
        } catch (Throwable $e) {
            $last = $e;
            if ($retry) {
                sleep(1);
            }
        }
    }
    throw $last;
}

function seed_db(PDO $pdo): void
{    $pdo->exec('CREATE TABLE IF NOT EXISTS items (id BIGINT PRIMARY KEY, name VARCHAR(64) NOT NULL, payload VARCHAR(512) NOT NULL)');
    $n = (int) $pdo->query('SELECT COUNT(*) FROM items')->fetchColumn();
    if ($n >= 10000) {
        return;
    }
    $pdo->exec('DELETE FROM items');
    $pdo->beginTransaction();
    $stmt = $pdo->prepare('INSERT INTO items (id, name, payload) VALUES (?, ?, ?)');
    $payload = str_repeat('abcdefghij', 20);
    for ($i = 1; $i <= 10000; $i++) {
        $stmt->execute([$i, "item-$i", $payload]);
    }
    $pdo->commit();
}

function compute_work(): array
{
    $sum = 0;
    for ($i = 1; $i <= 1000; $i++) {
        $sum += $i * $i;
    }
    return [
        'sum_squares' => $sum,
        'sha256' => substr(hash('sha256', 'litebenchy'), 0, 16),
        'reversed' => strrev('hello, world'),
        'numbers' => array_map(static fn ($i) => ($i + 1) * 2, range(0, 9)),
    ];
}

function heavy_rounds(string $raw): int
{
    $n = filter_var($raw, FILTER_VALIDATE_INT);
    if ($n === false) {
        return HEAVY_ROUNDS;
    }
    if ($n < 1) {
        return 1;
    }
    return min(4096, $n);
}

// Deterministic CPU + payload bundle: 1024 rounds of sha256(acc || 64 KiB buffer),
// then a 16 KiB payload derived from the final digest. Must match every stack.
function compute_heavy(int $rounds): array
{
    $buf = substr(
        str_repeat(HEAVY_PATTERN, intdiv(HEAVY_BYTES, strlen(HEAVY_PATTERN)) + 1),
        0,
        HEAVY_BYTES
    );
    $acc = hash('sha256', $buf, true);
    for ($i = 0; $i < $rounds; $i++) {
        $acc = hash('sha256', $acc . $buf, true);
    }
    $hex = bin2hex($acc);
    $unit = $hex . ',';
    return [
        'rounds' => $rounds,
        'bytes' => HEAVY_BYTES,
        'sha256' => substr($hex, 0, 16),
        'payload' => substr(
            str_repeat($unit, intdiv(HEAVY_PAYLOAD, strlen($unit)) + 1),
            0,
            HEAVY_PAYLOAD
        ),
    ];
}

function write_ddl(string $engine): string
{
    switch ($engine) {
        case 'postgres':
            return 'CREATE TABLE IF NOT EXISTS writes (id BIGSERIAL PRIMARY KEY, ts BIGINT NOT NULL, payload VARCHAR(64) NOT NULL)';
        case 'mysql':
            return 'CREATE TABLE IF NOT EXISTS writes (id BIGINT AUTO_INCREMENT PRIMARY KEY, ts BIGINT NOT NULL, payload VARCHAR(64) NOT NULL)';
        default:
            return 'CREATE TABLE IF NOT EXISTS writes (id INTEGER PRIMARY KEY AUTOINCREMENT, ts BIGINT NOT NULL, payload VARCHAR(64) NOT NULL)';
    }
}

function json_response(int $status, array $data): void
{
    http_response_code($status);
    header('Content-Type: application/json');
    echo json_encode($data);
}


function home_template(): string
{
    static $html = null;
    if ($html === null) {
        $html = file_get_contents(__DIR__ . '/home.html');
    }
    return $html;
}

function icon_span(string $slug, string $label): string
{
    return '<img src="https://cdn.simpleicons.org/' . $slug . '/f8f2e7" alt="' . $label . '" title="' . $label . '">';
}

function fact(string $key, string $value): string
{
    return '<div class="fact"><span class="k">' . $key . '</span><span class="v">' . $value . '</span></div>';
}

function row_get(string $route, string $desc): string
{
    return '<a class="row" href="' . $route . '"><span class="no"></span><span class="m">GET</span><span class="path">' . $route . '</span><span class="leader"></span><span class="desc">' . $desc . '</span><span class="act">→</span></a>';
}

function row_post(string $route, string $desc): string
{
    return '<form class="row" method="post" action="' . $route . '"><span class="no"></span><span class="m post">POST</span><span class="path">' . $route . '</span><span class="leader"></span><span class="desc">' . $desc . '</span><button class="act" type="submit" aria-label="Run POST ' . $route . '">→</button></form>';
}

function db_info(string $db): array
{
    switch ($db) {
        case 'sqlite':
            return ['sqlite', 'SQLite'];
        case 'mysql':
            return ['mysql', 'MySQL'];
        case 'postgres':
            return ['postgresql', 'PostgreSQL'];
        default:
            return ['', ''];
    }
}

function cpu_count(): int
{
    $s = @file_get_contents('/proc/cpuinfo');
    if (is_string($s)) {
        $n = preg_match_all('/^processor\s*:/m', $s);
        if ($n > 0) {
            return $n;
        }
    }
    return 1;
}

function read_trim(string $path): string
{
    $v = @file_get_contents($path);
    return is_string($v) ? trim($v) : '';
}

function cgroup_cpu_limit(): string
{
    $v = read_trim('/sys/fs/cgroup/cpu.max');
    if ($v !== '') {
        $p = preg_split('/\s+/', $v);
        if (is_array($p) && count($p) === 2) {
            if ($p[0] === 'max') {
                return 'unlimited';
            }
            $q = (float) $p[0];
            $per = (float) $p[1];
            if ($q > 0 && $per > 0) {
                return sprintf('%.2f cores', $q / $per);
            }
        }
    }
    return 'unlimited';
}

function cgroup_memory_limit(): string
{
    foreach (['/sys/fs/cgroup/memory.max', '/sys/fs/cgroup/memory/memory.limit_in_bytes'] as $path) {
        $v = read_trim($path);
        if ($v === '') {
            continue;
        }
        if ($v === 'max') {
            return 'unlimited';
        }
        $n = (int) $v;
        if ($n > 0 && $n < (1 << 60)) {
            return (int) ($n / (1024 * 1024)) . ' MB';
        }
    }
    return 'unlimited';
}

function first_field(string $s): string
{
    $p = preg_split('/[ -]/', $s);
    return is_array($p) && isset($p[0]) ? $p[0] : '';
}

function db_meta(): array
{
    if (db_engine() === 'none') {
        return ['none', 0];
    }
    try {
        $pdo = db_pdo();
        switch (db_engine()) {
            case 'postgres':
                $v = (string) $pdo->query('SHOW server_version')->fetchColumn();
                $mc = (int) $pdo->query('SHOW max_connections')->fetchColumn();
                return ['postgres ' . first_field($v), $mc];
            case 'mysql':
                $v = (string) $pdo->query('SELECT VERSION()')->fetchColumn();
                $row = $pdo->query("SHOW VARIABLES LIKE 'max_connections'")->fetch(PDO::FETCH_NUM);
                return ['mysql ' . first_field($v), $row ? (int) $row[1] : 0];
            case 'sqlite':
                $v = (string) $pdo->query('SELECT sqlite_version()')->fetchColumn();
                return ['sqlite ' . $v, 0];
        }
    } catch (Throwable $e) {
        // fall through to the engine name only
    }
    return [db_engine(), 0];
}

function runtime_info(): array
{
    $cpu = cpu_count();
    $threads = (int) (getenv('FRANKENPHP_NUM_THREADS') ?: $cpu);
    [$db, $mc] = db_meta();
    $hasDb = db_engine() !== 'none';
    return [
        'runtime' => 'php ' . PHP_VERSION,
        'cpu' => $cpu,
        'workers' => $threads,
        'concurrency' => 'frankenphp ' . $threads . ' threads',
        'pool_per_worker' => $hasDb ? 1 : 0,
        'pool_total' => $hasDb ? $threads : 0,
        'database' => $db,
        'max_connections' => $mc,
        'cpu_limit' => cgroup_cpu_limit(),
        'memory_limit' => cgroup_memory_limit(),
    ];
}

function cfg_item(string $k, string $v): string
{
    return '<div class="cfg-item"><span class="k">' . $k . '</span><span class="v">'
        . htmlspecialchars($v, ENT_QUOTES) . '</span></div>';
}

function config_html(): string
{
    $info = runtime_info();
    $items = [
        cfg_item('cpu', $info['cpu'] . ' visible cores'),
        cfg_item('workers', $info['concurrency']),
    ];
    if ($info['database'] === 'none') {
        $items[] = cfg_item('db pool', 'n/a');
        $items[] = cfg_item('database', 'none');
    } else {
        $items[] = cfg_item('db pool', pool_text($info));
        $items[] = cfg_item('database', db_text($info));
    }
    $items[] = cfg_item('limits', $info['cpu_limit'] . ' cpu · ' . $info['memory_limit'] . ' mem');
    return implode('', $items);
}

function pool_text(array $i): string
{
    if (!$i['pool_total']) {
        return 'n/a';
    }
    return $i['pool_per_worker'] . ' / thread · ' . $i['pool_total'] . ' total';
}

function db_text(array $i): string
{
    if (str_starts_with($i['database'], 'sqlite')) {
        return $i['database'] . ' · single writer';
    }
    return $i['max_connections'] > 0
        ? $i['database'] . ' · ' . $i['max_connections'] . ' max conns'
        : $i['database'];
}

function home_html(): string
{
    $db = db_engine();
    $icons = icon_span('php', 'PHP');
    $facts = fact('runtime', 'php ' . PHP_VERSION);
    $rows = row_get('/hello', '5-op unit-of-work bundle')
        . row_get('/hello?work=0', 'JSON only · pure HTTP floor')
        . row_get('/heavy', 'CPU + payload heavy workload');
    $count = '04';

    if ($db !== 'none') {
        [$slug, $label] = db_info($db);
        if ($slug !== '') {
            $icons .= '<span class="plus">+</span>' . icon_span($slug, $label);
            $facts .= fact('database', $label);
        }
        $facts .= fact('seeded rows', '10,000');
        $rows .= row_get('/db?id=' . random_int(1, 10000), 'read one row from items');
        $rows .= row_post('/write', 'insert one durable row');
        $count = '06';
    }

    $facts .= '<div class="fact"><span class="k">status</span><span class="v ready">ready</span></div>';
    $facts .= '<div class="fact"><span class="k">docs</span><span class="v"><a href="https://litebenchy.e4dx.com" target="_blank" rel="noreferrer">litebenchy.e4dx.com ↗</a></span></div>';
    $rows .= row_get('/health', 'readiness check');

    return str_replace(
        ['{{ICONS}}', '{{FACTS}}', '{{ROWS}}', '{{CONFIG}}', '{{COUNT}}'],
        [$icons, $facts, $rows, config_html(), $count],
        home_template()
    );
}
