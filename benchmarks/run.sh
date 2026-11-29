#!/usr/bin/env bash
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$REPO_ROOT"

PY_ML="${BENCH_PYTHON:-python3}"
if [ -x /tmp/ocultar-bench-venv/bin/python ]; then
  PY_ML="/tmp/ocultar-bench-venv/bin/python"
fi

exec "$PY_ML" benchmarks/run_benchmarks.py --python-ml "$PY_ML"
