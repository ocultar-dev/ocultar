# Ocultar Benchmark Results

Reproducible benchmark comparing Ocultar (deterministic Go tiers, Tier 2 SLM standalone, and combined), Microsoft Presidio, and GLiNER-PII on a 100% synthetic multi-domain corpus.

## Environment & Provenance

- **Date (UTC):** `2026-11-29T14:09:48.474766+00:00`
- **Commit SHA:** `49b7917c1f11f0c92f9b501cb2ea33d04f06abe9` (branch `gtm/benchmarks`)
- **Hardware:** `11th Gen Intel(R) Core(TM) i7-1185G7 @ 3.00GHz` (8 vCPUs)
- **OS:** `Linux 7.3.4-300.fc45.x86_64 (x86_64)`
- **Go:** `go version go1.27.4-X:nodwarf5 linux/amd64`
- **Python (ML workers):** `Python 3.12.13`
- **Pinned models:** Ocultar Tier 2 = `iiiorg/piiranha-v1-detect-personal-information`, Presidio = `en_core_web_lg`, GLiNER = `urchade/gliner_multi_pii-v1`
- **Pinned packages:** `{"presidio-analyzer": "2.2.357", "spacy": "3.7.5", "gliner": "0.2.13", "transformers": "4.46.3", "torch": "2.5.1+cpu", "fastapi": "0.115.6"}`
- **Dataset:** `58` synthetic records (`87` gold entities, `8` clean negative docs) across 5 categories: `clean_english_prose`, `obfuscated_chat`, `eu_identifiers`, `fr_es_text`, `secrets_code_env`.

> **Scoring methodology:** Exact character offsets are compared between gold labels and predicted spans. A prediction counts as TP when it overlaps ≥50% of the gold span. **Typed F1** also requires the canonical entity type to match (`PERSON`, `EMAIL`, `PHONE`, `SSN`, `ADDRESS`, `IBAN`, `EU_ID`, `SECRET`, `CREDIT_CARD`); **Redaction F1** is type-agnostic (measures whether sensitive spans were masked regardless of label name).

## Overall Summary

| System | Redaction P | Redaction R | Redaction F1 | Typed F1 | Neg-Doc FPs | Latency p50 (ms) | Latency p95 (ms) | Peak RSS (MB) | Cold Start (ms) |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| `ocultar-tier1` | 0.750 | 0.586 | **0.658** | 0.581 | 1 | 7.96 | 14.69 | 63.3 | 164.7 |
| `ocultar-tier2-slm` | 0.507 | 0.425 | **0.463** | 0.325 | 0 | 266.33 | 346.27 | 905.8 | 3618.5 |
| `ocultar-combined` | 0.698 | 0.690 | **0.694** | 0.601 | 1 | 155.52 | 309.83 | 971.3 | 3618.5 |
| `presidio-default` | 0.496 | 0.736 | **0.593** | 0.500 | 6 | 8.51 | 13.09 | 1151.4 | 4231.6 |
| `gliner-pii` | 0.775 | 0.874 | **0.822** | 0.789 | 2 | 198.00 | 393.33 | 2689.0 | 9963.5 |

## Per-Entity Typed Precision / Recall / F1

| Entity Type | `ocultar-tier1` (P/R/F1) | `ocultar-tier2-slm` (P/R/F1) | `ocultar-combined` (P/R/F1) | `presidio-default` (P/R/F1) | `gliner-pii` (P/R/F1) |
|---|---|---|---|---|---|
| **PERSON** | 1.00 / 0.14 / **0.25** | 0.23 / 0.29 / **0.26** | 0.44 / 0.33 / **0.38** | 0.67 / 0.95 / **0.78** | 0.50 / 1.00 / **0.67** |
| **EMAIL** | 0.80 / 0.53 / **0.64** | 0.67 / 0.13 / **0.22** | 0.83 / 0.67 / **0.74** | 1.00 / 0.67 / **0.80** | 1.00 / 0.87 / **0.93** |
| **PHONE** | 0.53 / 0.82 / **0.64** | 1.00 / 0.91 / **0.95** | 0.53 / 0.82 / **0.64** | 1.00 / 0.91 / **0.95** | 1.00 / 1.00 / **1.00** |
| **SSN** | 1.00 / 0.67 / **0.80** | 0.00 / 0.00 / **0.00** | 1.00 / 0.67 / **0.80** | 0.00 / 0.00 / **0.00** | 0.75 / 1.00 / **0.86** |
| **ADDRESS** | 0.62 / 0.71 / **0.67** | 0.43 / 0.43 / **0.43** | 0.67 / 0.86 / **0.75** | 0.21 / 0.57 / **0.31** | 1.00 / 1.00 / **1.00** |
| **IBAN** | 1.00 / 0.86 / **0.92** | 0.00 / 0.00 / **0.00** | 1.00 / 0.86 / **0.92** | 1.00 / 1.00 / **1.00** | 1.00 / 0.57 / **0.73** |
| **EU_ID** | 0.86 / 0.55 / **0.67** | 1.00 / 0.18 / **0.31** | 0.86 / 0.55 / **0.67** | 0.00 / 0.00 / **0.00** | 0.83 / 0.45 / **0.59** |
| **CREDIT_CARD** | 1.00 / 1.00 / **1.00** | 0.50 / 1.00 / **0.67** | 0.75 / 1.00 / **0.86** | 1.00 / 1.00 / **1.00** | 0.75 / 1.00 / **0.86** |
| **SECRET** | 1.00 / 0.33 / **0.50** | 0.00 / 0.00 / **0.00** | 1.00 / 0.33 / **0.50** | 0.00 / 0.00 / **0.00** | 0.86 / 0.67 / **0.75** |

## Per-Category Redaction F1 (Type-Agnostic Span Overlap ≥50%)

| Category | `ocultar-tier1` | `ocultar-tier2-slm` | `ocultar-combined` | `presidio-default` | `gliner-pii` |
|---|---:|---:|---:|---:|---:|
| `clean_english_prose` | 0.638 | 0.508 | 0.679 | 0.722 | 1.000 |
| `obfuscated_chat` | 0.696 | 0.600 | 0.774 | 0.621 | 0.578 |
| `eu_identifiers` | 0.846 | 0.667 | 0.889 | 0.595 | 0.741 |
| `fr_es_text` | 0.683 | 0.300 | 0.683 | 0.621 | 0.952 |
| `secrets_code_env` | 0.333 | 0.000 | 0.333 | 0.000 | 0.706 |

## Streaming Proxy Added Time-to-First-Token (`apps/sombra`)

Measured over `30` runs of `POST /v1/chat/completions` (`stream: true`) against a local mock SSE upstream emitting 10-byte chunks (splitting tokens across SSE boundaries):

| Metric | Direct mock SSE (ms) | Via Sombra proxy (ms) | Added overhead (ms) |
|---|---:|---:|---:|
| **TTFT p50** | 0.226 | 5.136 | **+4.910** |
| **TTFT p95** | 0.311 | 6.081 | **+5.770** |

- Split-token streaming re-hydration verified on all `30` runs: `True`

## Honest Analysis (Including Losses)

- **Ocultar Tier 1 (`ocultar-tier1`, deterministic Go shields only)** has the lowest memory footprint and fastest cold start and latency, with strong structured PII/secret coverage, **but loses on unstructured names, addresses, and obfuscated chat** where neural NER is required.
- **Ocultar Tier 2 (`iiiorg/piiranha-v1-detect-personal-information`) and Ocultar Combined** add neural NER on top of Go shields, **at the cost of Python/PyTorch RSS and CPU inference latency** (note: `openai/privacy-filter` requires `transformers>=5.6`, which conflicts with `gliner==0.2.13`'s `transformers<5` dependency, so this harness uses Ocultar's other built-in Tier 2 schema `piiranha`; override via `BENCH_SLM_MODEL`/`BENCH_SLM_SCHEMA`).
- **Microsoft Presidio** provides strong English spaCy NER + mature structured recognizers (IBAN, phone, credit card), **but misses developer secrets and several EU national IDs** out of the box without custom recognizers or language packs.
- **GLiNER-PII (`urchade/gliner_multi_pii-v1`)** delivers the highest zero-shot multilingual detection recall across prose, FR/ES text, and secrets, **at the highest CPU memory/latency cost and without any proxy, vault, re-hydration, or audit layer** — directly supporting Ocultar's positioning as the proxy/vault layer around whichever detector fits your corpus.
