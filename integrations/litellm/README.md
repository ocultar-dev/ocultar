# Ocultar Guardrail for LiteLLM

Thin LiteLLM `CustomGuardrail` integration that routes outbound prompts through your local Ocultar Refinery (`POST /api/refine`) and re-hydrates responses (`POST /api/reveal`) for both buffered and SSE-streamed completions.

## Quick start

1. Start Ocultar Refinery locally:
   ```bash
   export OCU_MASTER_KEY=$(openssl rand -hex 32)
   export OCU_SALT=$(openssl rand -hex 16)
   export OCU_AUDITOR_TOKEN=$(openssl rand -hex 24)

   docker run -d --rm -p 4141:4141 \
     -e OCU_MASTER_KEY -e OCU_SALT -e OCU_AUDITOR_TOKEN -e SLM_ADAPTER=none \
     ghcr.io/ocultar-dev/ocultar:latest
   ```
2. Run LiteLLM Proxy with `config.yaml` (ensure `integrations/litellm` is on `PYTHONPATH` or mounted at `/app`):
   ```bash
   PYTHONPATH=integrations/litellm litellm --config integrations/litellm/config.yaml
   ```

## Running the integration tests

```bash
python3 -m unittest discover -s integrations/litellm -p 'test_*.py' -v
```
