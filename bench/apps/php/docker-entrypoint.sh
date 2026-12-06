#!/bin/sh
set -e
# Fail fast when a database is configured but cannot be reached/seeded. The
# container should not serve /health 200 with an unusable DB behind it.
php /app/seed.php
exec frankenphp run --config /etc/caddy/Caddyfile
