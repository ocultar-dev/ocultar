#!/usr/bin/env bash
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$REPO_ROOT"

PY_ML="${BENCH_PYTHON:-python3}"
if [ -x /tmp/ocultar-bench-venv/bin/python ]; then
  PY_ML="/tmp/ocultar-bench-venv/bin/python"
fi

# Ocultar's default Tier 2 model needs transformers>=5.6, which conflicts with
# gliner; point BENCH_SLM_PYTHON at a separate interpreter (see README).
PY_SLM="${BENCH_SLM_PYTHON:-$PY_ML}"

exec "$PY_ML" benchmarks/run_benchmarks.py --python-ml "$PY_ML" --python-slm "$PY_SLM"
