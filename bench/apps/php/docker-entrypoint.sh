#!/bin/sh
set -e
php /app/seed.php || echo "seed skipped/failed (continuing)"
exec frankenphp run --config /etc/caddy/Caddyfile
