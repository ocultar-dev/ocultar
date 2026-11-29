# Ocultar Benchmark Harness

Reproducible benchmark suite comparing:
- `ocultar-tier1`: Ocultar deterministic Go shields (`SLM_ADAPTER=none`, Tiers 0.1–1.5 + 3)
- `ocultar-tier2-slm`: Ocultar Tier 2 sidecar standalone (`openai/privacy-filter`)
- `ocultar-combined`: Ocultar Go deterministic shields + Tier 2 `openai/privacy-filter` sidecar
- `presidio-default`: Microsoft Presidio `AnalyzerEngine` (`presidio-analyzer==2.2.357`, `spacy==3.7.5`, `en_core_web_lg==3.7.1`)
- `gliner-pii`: GLiNER-PII (`gliner==0.2.13`, `urchade/gliner_multi_pii-v1`)

Plus added streaming Time-to-First-Token (TTFT) through `apps/sombra` (`benchmarks/ttft_bench.go`).

## One-command reproduction

### Via Docker Compose (recommended — self-contained Python 3.12 + Go 1.26)
```bash
docker compose -f benchmarks/compose.yml up --build --abort-on-container-exit
```

### Locally via Make
```bash
make bench
```

Outputs are written to `benchmarks/results/RESULTS.md` and `benchmarks/results/results.json`.

## Dataset
All records in `benchmarks/dataset.jsonl` (generated deterministically by `benchmarks/generate_dataset.py`) are 100% synthetic with exact gold character offsets across five categories:
1. `clean_english_prose` (including clean negative docs)
2. `obfuscated_chat` (multi-turn chat with spaced/obfuscated emails, phones, SSNs)
3. `eu_identifiers` (IBAN, French NIR, Spanish DNI/NIE, German Steuer-ID, Italian codice fiscale)
4. `fr_es_text` (French and Spanish prose + clean negatives)
5. `secrets_code_env` (`.env`, YAML, code snippets with synthetic keys/tokens + clean negatives)
