<?php
require __DIR__ . '/db.php';

$engine = db_engine();
if ($engine === 'none') {
    exit(0);
}

try {
    $pdo = db_pdo(true);
    seed_db($pdo);
    $pdo->exec(write_ddl($engine));
    fwrite(STDOUT, "seeded 10000 rows (engine=$engine)\n");
} catch (Throwable $e) {
    fwrite(STDERR, 'seed failed: ' . $e->getMessage() . "\n");
    exit(1);
}
