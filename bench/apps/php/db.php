<?php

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

function home_html(): string
{
    $db = db_engine();
    $icons = icon_span('php', 'PHP');
    $facts = fact('runtime', 'php ' . PHP_VERSION);
    $rows = row_get('/hello', '5-op unit-of-work bundle')
        . row_get('/hello?work=0', 'JSON only · pure HTTP floor');
    $count = '03';

    if ($db !== 'none') {
        [$slug, $label] = db_info($db);
        if ($slug !== '') {
            $icons .= '<span class="plus">+</span>' . icon_span($slug, $label);
            $facts .= fact('database', $label);
        }
        $facts .= fact('seeded rows', '10,000');
        $rows .= row_get('/db?id=' . random_int(1, 10000), 'read one row from items');
        $rows .= row_post('/write', 'insert one durable row');
        $count = '05';
    }

    $facts .= '<div class="fact"><span class="k">status</span><span class="v ready">ready</span></div>';
    $facts .= '<div class="fact"><span class="k">docs</span><span class="v"><a href="https://litebenchy.e4dx.com" target="_blank" rel="noreferrer">litebenchy.e4dx.com ↗</a></span></div>';
    $rows .= row_get('/health', 'readiness check');

    return str_replace(
        ['{{ICONS}}', '{{FACTS}}', '{{ROWS}}', '{{COUNT}}'],
        [$icons, $facts, $rows, $count],
        home_template()
    );
}
