param(
    [string]$ImageTemplate = "litebenchy:{stack}",
    [string]$Tag = "latest",
    [string]$Out = (Join-Path $PSScriptRoot "..\bench\compose"),
    [string[]]$Stacks = @("go", "rust", "node", "python", "php"),
    [string[]]$Dbs = @("nodb", "sqlite", "mysql", "postgres")
)

New-Item -ItemType Directory -Force -Path $Out | Out-Null

function DbEnv([string]$db) {
    switch ($db) {
        'sqlite'   { @("      DB_ENGINE: sqlite", "      DB_PATH: /data/bench.db", "      DB_POOL: `"8`"") }
        'mysql'    { @("      DB_ENGINE: mysql", "      DB_HOST: db", "      DB_PORT: `"3306`"", "      DB_USER: bench", "      DB_PASS: bench", "      DB_NAME: bench", "      DB_POOL: `"20`"") }
        'postgres' { @("      DB_ENGINE: postgres", "      DB_HOST: db", "      DB_PORT: `"5432`"", "      DB_USER: bench", "      DB_PASS: bench", "      DB_NAME: bench", "      DB_POOL: `"20`"") }
        default    { @("      DB_ENGINE: none") }
    }
}

$mysqlService = @(
    "",
    "  db:",
    "    image: mysql:8.4",
    "    environment:",
    "      MYSQL_DATABASE: bench",
    "      MYSQL_USER: bench",
    "      MYSQL_PASSWORD: bench",
    "      MYSQL_ROOT_PASSWORD: benchroot",
    "    command:",
    "      - --innodb-buffer-pool-size=64M",
    "      - --innodb-redo-log-capacity=32M",
    "      - --innodb-flush-log-at-trx-commit=1",
    "      - --performance-schema=OFF",
    "      - --max-connections=100"
)

$postgresService = @(
    "",
    "  db:",
    "    image: postgres:17",
    "    environment:",
    "      POSTGRES_DB: bench",
    "      POSTGRES_USER: bench",
    "      POSTGRES_PASSWORD: bench",
    "    command:",
    "      - -c",
    "      - shared_buffers=64MB",
    "      - -c",
    "      - max_connections=100",
    "      - -c",
    "      - synchronous_commit=on",
    "      - -c",
    "      - fsync=on",
    "      - -c",
    "      - max_wal_size=256MB"
)

foreach ($stack in $Stacks) {
    $imgName = $ImageTemplate.Replace("{stack}", $stack).Replace("{tag}", $Tag)
    $img = '${BENCH_IMAGE:-' + $imgName + '}'
    foreach ($db in $Dbs) {
        $lines = @(
            "# $stack + $db",
            "services:",
            "  app:",
            "    image: $img",
            "    ports:",
            '      - "8080:8080"',
            "    environment:"
        )
        $lines += DbEnv $db
        if ($db -eq 'sqlite') {
            $lines += @("    volumes:", "      - bench-data:/data")
        }
        if ($db -eq 'mysql' -or $db -eq 'postgres') {
            $lines += @("    depends_on:", "      - db")
        }
        if ($db -eq 'mysql') { $lines += $mysqlService }
        if ($db -eq 'postgres') { $lines += $postgresService }
        if ($db -eq 'sqlite') {
            $lines += @("", "volumes:", "  bench-data:")
        }
        $path = Join-Path $Out "$stack-$db.yaml"
        Set-Content -Path $path -Value ($lines -join "`n") -Encoding UTF8
        Write-Host "wrote $path"
    }
}
