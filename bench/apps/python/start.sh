#!/bin/sh
set -e
# Run one uvicorn worker per visible CPU, like the Go/Rust/PHP fixtures use all
# cores. DB_POOL is a total budget; app.py divides it across workers.
workers="${UVICORN_WORKERS:-$(python -c 'import os; print(os.cpu_count() or 1)')}"
export UVICORN_WORKERS="$workers"
exec uvicorn app:app --host 0.0.0.0 --port "${PORT:-8080}" --workers "$workers" --no-access-log
