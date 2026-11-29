## Ocultar PII Refinery — Goose Extension

Zero-egress PII protection for Goose AI workflows.
Runs entirely in your infrastructure — no data leaves your environment.

### Prerequisites
- **Ocultar Refinery HTTP server** running locally on port `4141` (see Quick Start below; note that `docker compose up` in the repo root starts `apps/proxy` on port `8081`, not the Refinery on port `4141`)
- Python 3.10+

### Quick Start — Docker

```bash
export OCU_MASTER_KEY=$(openssl rand -hex 32)
export OCU_SALT=$(openssl rand -hex 16)

docker run --rm -p 4141:4141 \
  -e OCU_MASTER_KEY -e OCU_SALT \
  -e SLM_ADAPTER=none \
  ghcr.io/ocultar-dev/ocultar:latest
```

`SLM_ADAPTER=none` runs the deterministic detection tiers only. The Goose extension has no reveal tool, so no auditor token is needed.

### Installation

```bash
pip install ocultar-goose-mcp
```

### Configuration in Goose
1. Open Goose settings
2. Add Extension → Command-line Extension
3. Name: `ocultar-pii`
4. Command: `ocultar-goose-mcp`
5. Environment:
   ```
   OCULTAR_URL=http://localhost:4141
   ```

### Usage
Ask Goose: `Refine this text before processing: [text with PII]`

Goose will call `ocultar-pii` which redacts PII locally before any further processing.
The tool returns the cleaned text with each PII value replaced by a deterministic token
(e.g. `[EMAIL_9c8f7a1b2d3e4f50]`).

### Available tools

| Tool | Description |
|---|---|
| `refine_text` | Redacts PII from text before AI processing |
| `sombra_query` | Asks a redacted question via the Ocultar Sombra gateway — redacts PII, routes to the chosen LLM, rehydrates the response. Requires `OCULTAR_SOMBRA_TOKEN` and Sombra running separately (`go run ./apps/sombra`). |

> **Note:** `reveal_tokens` (de-tokenization) and the Entity Registry tools
> (`register_entity`, `list_entities`, `seed_entities`) are intentionally
> omitted from this extension. They are auditor-only operations and not
> suitable for automated agent workflows. Use the Claude or Mistral MCP
> extension if you need them.

### Why local-only?
The zero-egress design means your sensitive data never leaves your infrastructure.
The MCP server runs on stdio — no network server, no remote calls, no supply chain attack surface.
If Ocultar is unreachable, the extension returns an error and withholds the raw text — it never
forwards unmasked data as a fallback.

## License

AGPLv3 — see [LICENSE](../../LICENSE). Commercial licensing available for organizations that cannot comply with AGPLv3's source-disclosure requirements — see [COMMERCIAL_LICENSE.md](../../COMMERCIAL_LICENSE.md).
