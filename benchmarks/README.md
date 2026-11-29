# Ocultar Benchmark Harness

Reproducible benchmark suite comparing:
- `ocultar-tier1`: Ocultar deterministic Go tiers only (`SLM_ADAPTER=none`)
- `ocultar-tier2-slm`: Ocultar's Tier 2 sidecar called directly (`openai/privacy-filter`, the shipped default)
- `ocultar-combined`: Ocultar Go tiers + `openai/privacy-filter` sidecar
- `ocultar-gliner`: Ocultar Go tiers + GLiNER as the Tier 2 sidecar (`apps/slm-engine/python/serve_gliner.py`), showing a swapped detector
- `presidio-default`: Microsoft Presidio `AnalyzerEngine` (`presidio-analyzer==2.2.357`, `spacy==3.7.5`, `en_core_web_lg==3.7.1`)
- `gliner-pii`: GLiNER called directly (`gliner==0.2.13`, `urchade/gliner_multi_pii-v1`)

Plus added streaming time-to-first-token (TTFT) through `apps/sombra` (`benchmarks/ttft_bench.go`).

## One-command reproduction

### Via Docker Compose (recommended — self-contained Python 3.12 + Go 1.26)
```bash
docker compose -f benchmarks/compose.yml up --build --abort-on-container-exit
```

### Locally via Make
`openai/privacy-filter` needs `transformers>=5.6`, while `gliner==0.2.13` pins `transformers<5`, so the Tier 2 sidecar runs from its own interpreter:

```bash
uv venv --python 3.12 .bench-slm-venv
uv pip install --python .bench-slm-venv/bin/python \
  --extra-index-url https://download.pytorch.org/whl/cpu --index-strategy unsafe-best-match \
  "torch==2.15.0+cpu" "transformers==5.24.1" "fastapi==0.165.0" "uvicorn==0.55.0" "pydantic==2.14.4"

BENCH_PYTHON=<python with the Dockerfile's bench-venv packages> \
BENCH_SLM_PYTHON=.bench-slm-venv/bin/python make bench
```

To benchmark a different Tier 2 model, set `BENCH_SLM_MODEL` and `BENCH_SLM_SCHEMA` (`privacy-filter` or `piiranha`). Note that `iiiorg/piiranha-v1-detect-personal-information` is licensed CC BY-NC-ND 4.0 (non-commercial).

Outputs are written to `benchmarks/results/RESULTS.md` and `benchmarks/results/results.json`.

## Dataset
All records in `benchmarks/dataset.jsonl` (generated deterministically by `benchmarks/generate_dataset.py`) are 100% synthetic with exact gold character offsets across five categories:
1. `clean_english_prose` (including clean negative docs)
2. `obfuscated_chat` (multi-turn chat with spaced/obfuscated emails, phones, SSNs)
3. `eu_identifiers` (IBAN, French NIR, Spanish DNI/NIE, German Steuer-ID, Italian codice fiscale)
4. `fr_es_text` (French and Spanish prose + clean negatives)
5. `secrets_code_env` (`.env`, YAML, code snippets with synthetic keys/tokens + clean negatives)
