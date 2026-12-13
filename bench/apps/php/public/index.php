<?php
require __DIR__ . '/../db.php';

$path = parse_url($_SERVER['REQUEST_URI'] ?? '/', PHP_URL_PATH) ?: '/';

if ($path === '/') {
    header('Content-Type: text/html; charset=utf-8');
    echo home_html();
    return;
}

if ($path === '/info') {
    json_response(200, runtime_info());
    return;
}

if ($path === '/hello') {
    $resp = [
        'ok' => true,
        'runtime' => 'php ' . PHP_VERSION,
        'message' => 'hello, world',
        'ts' => (int) (microtime(true) * 1000),
    ];
    if (($_GET['work'] ?? '1') !== '0') {
        $resp['work'] = compute_work();
    }
    json_response(200, $resp);
    return;
}

if ($path === '/heavy') {
    $rounds = heavy_rounds((string) ($_GET['rounds'] ?? ''));
    json_response(200, [
        'ok' => true,
        'runtime' => 'php ' . PHP_VERSION,
        'mode' => 'heavy',
        'work' => compute_heavy($rounds),
        'ts' => (int) (microtime(true) * 1000),
    ]);
    return;
}

if ($path === '/db') {
    if (db_engine() === 'none') {
        http_response_code(503);
        header('Content-Type: text/plain');
        echo "no db configured";
        return;
    }
    try {
        $pdo = db_pdo();
        $id = (int) ($_GET['id'] ?? 1);
        $stmt = $pdo->prepare('SELECT id, name, payload FROM items WHERE id = ?');
        $stmt->execute([$id]);
        $row = $stmt->fetch(PDO::FETCH_ASSOC);
        if (!$row) {
            http_response_code(404);
            header('Content-Type: text/plain');
            echo "not found";
            return;
        }
        $row['id'] = (int) $row['id'];
        json_response(200, $row);
    } catch (Throwable $e) {
        http_response_code(500);
        header('Content-Type: text/plain');
        echo $e->getMessage();
    }
    return;
}

if ($path === '/write' && ($_SERVER['REQUEST_METHOD'] ?? '') === 'POST') {
    if (db_engine() === 'none') {
        http_response_code(503);
        header('Content-Type: text/plain');
        echo "no db configured";
        return;
    }
    try {
        $pdo = db_pdo();
        $ts = (int) (microtime(true) * 1000);
        $payload = 'litebenchy-write';
        if (db_engine() === 'postgres') {
            $stmt = $pdo->prepare('INSERT INTO writes (ts, payload) VALUES (?, ?) RETURNING id');
            $stmt->execute([$ts, $payload]);
            $id = (int) $stmt->fetchColumn();
        } else {
            $stmt = $pdo->prepare('INSERT INTO writes (ts, payload) VALUES (?, ?)');
            $stmt->execute([$ts, $payload]);
            $id = (int) $pdo->lastInsertId();
        }
        http_response_code(201);
        header('Content-Type: application/json');
        echo json_encode(['ok' => true, 'id' => $id]);
    } catch (Throwable $e) {
        http_response_code(500);
        header('Content-Type: text/plain');
        echo $e->getMessage();
    }
    return;
}

if ($path === '/health') {
    header('Content-Type: text/plain');
    echo "ok\n";
    return;
}

http_response_code(404);
header('Content-Type: text/plain');
echo "not found";
