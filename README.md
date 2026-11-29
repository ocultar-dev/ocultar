# Ocultar — open-source PII proxy for LLMs (zero-egress, re-hydrating, auditable)

[![AGPL v3](https://img.shields.io/badge/license-AGPL%20v3-blue.svg)](LICENSE) [![Commercial License](https://img.shields.io/badge/license-Commercial-green.svg)](COMMERCIAL_LICENSE.md)
[![Go 1.26+](https://img.shields.io/badge/go-1.26%2B-00ADD8.svg)](https://go.dev)
[![Docker](https://img.shields.io/badge/docker-ghcr.io%2Focultar--dev%2Focultar-blue?logo=docker)](https://github.com/ocultar-dev/ocultar/pkgs/container/ocultar)
[![Release](https://img.shields.io/github/v/release/ocultar-dev/ocultar)](https://github.com/ocultar-dev/ocultar/releases/latest)

**Ocultar** is an open-source, zero-egress PII proxy and masking sidecar for LLM pipelines written in Go.

> Presidio, GLiNER, and Privacy Filter *detect* PII. Ocultar is the proxy, vault, re-hydration, and audit layer around whichever detector you choose.

All components — Refinery HTTP server, transparent HTTP proxy (`apps/proxy`), Sombra OpenAI-compatible streaming gateway (`apps/sombra`), DuckDB/PostgreSQL encrypted vault, and Ed25519 + SHA-256 hash-chained audit logs — are open source under AGPLv3 (with a [commercial license](COMMERCIAL_LICENSE.md) available).

---

## 60-second quickstart

Start the local Refinery sidecar in Docker (`SLM_ADAPTER=none` runs the deterministic Go shields with zero ML model download):

```bash
export OCU_MASTER_KEY=$(openssl rand -hex 32)
export OCU_SALT=$(openssl rand -hex 16)
export OCU_AUDITOR_TOKEN=$(openssl rand -hex 24)

docker run -d --rm --name ocultar -p 4141:4141 \
  -e OCU_MASTER_KEY \
  -e OCU_SALT \
  -e OCU_AUDITOR_TOKEN \
  -e SLM_ADAPTER=none \
  ghcr.io/ocultar-dev/ocultar:latest
```

**1. Mask PII before sending text to an LLM — see deterministic tokens:**

```bash
curl -s -X POST http://localhost:4141/api/refine \
  --data-binary 'Contact Jane Roe at jane.roe@example.com, SSN 123-45-6789'
```

```json
{
  "refined": "Contact [PERSON_...] at [EMAIL_...], SSN [SSN_...]",
  "report": { "total_pii_count": 3, "blocking": true }
}
```

**2. Re-hydrate tokens back to plaintext (auditor-gated):**

```bash
curl -s -X POST http://localhost:4141/api/reveal \
  -H "Authorization: Bearer $OCU_AUDITOR_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"tokens":["[PERSON_...]","[EMAIL_...]","[SSN_...]"]}'
```

```json
{
  "results": {
    "[PERSON_...]": "Jane Roe",
    "[EMAIL_...]": "jane.roe@example.com",
    "[SSN_...]": "123-45-6789"
  }
}
```

**3. Transparent proxy or OpenAI-compatible streaming gateway:**

- **Buffered HTTP reverse proxy (`apps/proxy`, port `8081`):** redacts every outbound request body and re-hydrates the full buffered response automatically (`go run ./apps/proxy` or `docker compose up`). Supports Ed25519 + SHA-256 hash-chained audit logs when `OCU_AUDIT_PRIVATE_KEY` is set.
- **OpenAI-compatible streaming gateway (`apps/sombra`, port `8086`):** drop-in `POST /v1/chat/completions` with real SSE streaming and split-token re-hydration (`OpenAI`, `Claude`, `Gemini` and `Local` adapters; streamed `tool_calls` are not forwarded yet), JWT Bearer auth, and Ed25519 + SHA-256 hash-chained audit logs (`go run ./apps/sombra`).

---

## Works with your detector

PII detection and LLM privacy infrastructure are two different jobs:

- **Detectors** (Microsoft Presidio, GLiNER-PII, OpenAI Privacy Filter, custom spaCy/regex models) inspect text and return entity spans.
- **Ocultar** wraps detection in a **fail-closed proxy/gateway**, **deterministic HMAC-SHA256 tokenization** (`[EMAIL_9c8f7a1b2d3e4f50]`), an **AES-256-GCM local vault** (DuckDB or PostgreSQL HA), **cross-session Entity Registry** (`[PERSON_1]`), **SSE split-token re-hydration** (`apps/sombra`), and **cryptographic audit logs** (`apps/proxy` and `apps/sombra`).

Ocultar ships with built-in deterministic Go shields (Base64 evasion decoding, protected dictionaries, entity registry pre-pass, regex + checksum validators, `libphonenumber`, address/greeting heuristics) and plugs into **any local HTTP detector** as Tier 2 via `SLM_SIDECAR_URL`. Any service exposing `POST /scan` (`{"text": "..."}` → `{"PERSON": ["..."]}`) and `GET /health` (`200 OK`) works as Tier 2. The repo ships a sidecar for `openai/privacy-filter` (`apps/slm-engine/python/serve_privacy_filter.py`); other detectors such as Presidio or GLiNER need a small wrapper that speaks the same contract. A local `llama.cpp` server also works (`SLM_ADAPTER=openai-chat` in the Refinery CLI). In Go, custom detectors implement the `refinery.AIScanner` interface.

### Honest comparison

| System | Detection | Reversible masking | Streaming re-hydration | Audit trail | Deployment | License |
|---|---|---|---|---|---|---|
| **Microsoft Presidio** | Built-in (regex, checksums, spaCy / Transformers NER) | Partial: the `encrypt` operator plus `DeanonymizeEngine` restores values if you keep the key and each call's results. No shared token vault or deterministic cross-call tokens | No | No built-in cryptographic audit log | Python library or 2 Flask containers (`analyzer` + `anonymizer`) | MIT |
| **GLiNER-PII** | Zero-shot neural NER model (HuggingFace / ONNX) | No (detection only) | No | No | Python library / self-hosted inference server | Apache-2.0 |
| **OpenAI Privacy Filter** | Local token-classification SLM (`openai/privacy-filter`) | No (detection only; default Tier 2 sidecar in Ocultar) | No | No | HuggingFace Transformers model | Apache-2.0 |
| **Ocultar** | Built-in deterministic Go tiers + pluggable Tier 2 HTTP/SLM sidecar (`POST /scan`) | Yes — deterministic HMAC-SHA256 tokens + AES-256-GCM vault (DuckDB / PostgreSQL) + Entity Registry | **By binary:** `apps/sombra` streams SSE with split-token buffering (`OpenAI`, `Claude`, `Gemini`, `Local` adapters; streamed `tool_calls` not yet forwarded); `apps/proxy` buffers full responses | **By binary (open source):** Ed25519 + SHA-256 hash-chained log in `apps/proxy` and `apps/sombra`; plain-JSON `BasicFileLogger` in Refinery CLI server (`-serve 4141`) | Compiled Go binary / Docker sidecar (+ optional Python or `llama.cpp` Tier 2 sidecar) | AGPLv3 (commercial license available) |

### Benchmarks

Reproducible benchmark numbers (precision/recall/F1 across English prose, obfuscated chat, EU national IDs, FR/ES text, and secrets; latency p50/p95; added streaming TTFT; peak RSS; cold start): **TBD** (pending review of the `benchmarks/` harness run).

---

## Architecture & detection pipeline

Every request passes through one linear pipeline (`services/refinery/pkg/refinery/refinery.go`, `RefineString`):

| Tier | Shield | What it does |
|---|---|---|
| 0.1 | Base64 Evasion | Decodes Base64 spans and rescans decoded content |
| 0 | Dictionary | VIP/org names from `configs/protected_entities.json` and `configs/names.json` |
| 0.5 | Entity Registry Pre-Pass | Maps registered entity variants directly to canonical `[TYPE_N]` tokens |
| 1 | Rule Engine | EMAIL, SSN, IBAN, credit cards (Luhn), national IDs, secrets (`internal/pii`) |
| 1.1 | Phone Shield | `libphonenumber` validation |
| 1.2 | Address Shield | Heuristic street address parser (EN/FR/ES/DE) |
| 1.5 | Contextual (Greeting & Signature) | Names in greetings, signatures, and interrogative sentences |
| 2 | AI NER (Optional / Pluggable) | Calls `SLM_SIDECAR_URL` (`POST /scan`) via `AIScanner` with circuit breaker and loopback-only zero-egress guard |
| 2.5 | Boundary Artifact Cleanup | Absorbs 1–3 char orphaned sub-word fragments left adjacent to tokens by SLM tokenizers |
| 3 | Structural Heuristics | Multilingual title, possessive, and semantic trigger heuristics |

Tiers 0.1–1.5 and 3 always run locally in Go. Tier 2 is pluggable via `SLM_SIDECAR_URL` (refuses non-loopback URLs unless `OCU_ALLOW_REMOTE_SLM=true` is explicitly set).

### Components & ports

| Binary | Default port | Purpose | Streaming | Audit log |
|---|---|---|---|---|
| `services/refinery/cmd` (`ocultar -serve 4141`) | `4141` | REST API (`/api/refine`, `/api/refine/file`, `/api/reveal`, `/api/vault/delete`, `/api/entities`, `/api/health`) & CLI | No | Plain-JSON `BasicFileLogger` (`audit.log`) |
| `apps/proxy` | `8081` | Transparent HTTP reverse proxy with automatic request redaction & response re-hydration | Buffered (`io.ReadAll`) | Ed25519 + SHA-256 hash-chained (`ImmutableLogger`) when `OCU_AUDIT_PRIVATE_KEY` is set |
| `apps/sombra` | `8086` | OpenAI-compatible `/v1/chat/completions` multi-model gateway, `/query`, Slack webhook | Yes — SSE with `StreamRehydrator` split-token buffering (`OpenAI` & `Claude` adapters) | Ed25519 + SHA-256 hash-chained (`ImmutableLogger`, `sombra_audit.log`) |
| `apps/slm-engine` | `8085` | Optional Go wrapper in front of the Python `privacy-filter` FastAPI sidecar (`8086`) | N/A | Structured JSON (`slog`) |

---

## API reference (Refinery HTTP server, port 4141)

- `GET /api/health` — Engine, vault, and SLM circuit status (no auth).
- `POST /api/refine` — Mask PII in raw text or JSON (no auth). Returns `{"refined": "...", "report": {...}}`.
- `POST /api/refine/file` — Mask uploaded `.json`, `.csv`, or line-delimited text (`multipart/form-data`, `file` field).
- `POST /api/reveal` — Restore tokens to plaintext. Requires `Authorization: Bearer <OCU_AUDITOR_TOKEN>` (returns `403` if `OCU_AUDITOR_TOKEN` is unset).
- `POST /api/vault/delete` — On-demand erasure of specific vault tokens (GDPR Art. 17). Requires `OCU_AUDITOR_TOKEN`.
- `GET /api/entities` · `POST /api/entities` · `POST /api/entities/seed` — Persistent Entity Registry management. Requires `OCU_AUDITOR_TOKEN`.

---

## MCP integrations

First-party MCP stdio servers are published on PyPI for local AI coding/agent clients:
- `ocultar-claude-mcp` (`extensions/claude`)
- `ocultar-goose-mcp` (`extensions/goose`)
- `ocultar-mistral-mcp` (`extensions/mistral`)

All three talk to the local Refinery HTTP server on port `4141` (and optionally `apps/sombra` on `8086` for `sombra_query`) and fail closed if unreachable. See each package's README under `extensions/` for configuration.

---

## Privacy & security model

- **Zero-egress design.** Only masked tokens (`[EMAIL_9c8f7a1b2d3e4f50]`, …) are forwarded to upstream models. Tier 2 NER refuses non-loopback URLs unless `OCU_ALLOW_REMOTE_SLM=true`.
- **Encrypted local vault.** Token mappings are stored in DuckDB (default) or PostgreSQL using AES-256-GCM with HKDF-SHA256 key derivation.
- **Data retention.** Background retention sweep purges expired vault tokens (default TTL: 90 days) and rotates audit logs (default 50 MB / 365-day archive retention).
- **Fail-closed.** If redaction fails or queues saturate, `apps/proxy` and `apps/sombra` block the request (`5xx`/`429`) rather than forwarding raw text.

---

## Configuration

| Variable | Required | Default | Purpose |
|---|---|---|---|
| `OCU_MASTER_KEY` | Yes | — | 32+ byte AES key material for HKDF |
| `OCU_SALT` | Yes (prod) | built-in default | Per-deployment HKDF salt |
| `OCU_AUDITOR_TOKEN` | For `/api/reveal` & `/api/entities` | — | Bearer token for reveal/erasure/entity endpoints |
| `OCU_VAULT_PATH` | No | `vault.db` | DuckDB vault file path |
| `SLM_SIDECAR_URL` | No | `http://localhost:8085` | Tier 2 NER sidecar URL (`POST /scan`, `GET /health`) |
| `SLM_ADAPTER` | No | `privacy-filter` | Refinery CLI Tier 2 adapter: `privacy-filter`, `openai-chat`, or `none` |
| `OCU_PILOT_MODE` | No | `0` | In `apps/proxy`, set `1` to disable Tier 2 sidecar dialing |
| `OCU_ALLOW_REMOTE_SLM` | No | `false` | Opt-in to allow a non-loopback `SLM_SIDECAR_URL` |
| `OCU_AUDIT_PRIVATE_KEY` | No | — | Hex-encoded 32-byte Ed25519 seed for `ImmutableLogger` in `apps/proxy` |
| `OCU_JWT_SECRET` | Yes (prod Sombra) | — | HS256 secret for `apps/sombra` Bearer auth |

---

## Building from source

Requires Go 1.26+ with CGO enabled (DuckDB and `libphonenumber` require a C compiler):

```bash
git clone https://github.com/ocultar-dev/ocultar.git
cd ocultar
CGO_ENABLED=1 make build
CGO_ENABLED=1 make test
```

---

## License FAQ

Ocultar is dual-licensed under **GNU AGPLv3** ([LICENSE](LICENSE)) and a **Commercial License** ([COMMERCIAL_LICENSE.md](COMMERCIAL_LICENSE.md)).

- **Does running Ocultar unmodified as a sidecar or proxy make my application AGPL?**
  No. Running Ocultar unmodified as a separate sidecar or HTTP proxy does not make your application code subject to AGPLv3. Your application talks to Ocultar over the network (HTTP) like any other infrastructure service.
- **When does AGPLv3 require me to share source code?**
  If you modify Ocultar itself and offer that modified version to users over a network (for example, as part of a hosted product or SaaS), AGPLv3 §13 requires you to make the source code of your modifications available under AGPLv3.
- **When do I need a commercial license?**
  If you need to modify Ocultar without publishing your modifications, embed Ocultar directly inside a proprietary binary/product, or require commercial terms (warranty, SLA, indemnification), the commercial license covers those uses. See [ocultar.dev](https://ocultar.dev) and [COMMERCIAL_LICENSE.md](COMMERCIAL_LICENSE.md).

*This FAQ is for general information only and is not legal advice.*
