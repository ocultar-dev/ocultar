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

## What gets masked (fail-closed)

The pre-call hook masks:
- chat `messages[].content`, both plain strings and `text` content parts
- assistant `tool_calls[].function.arguments` and legacy `function_call.arguments` from earlier turns (the result is still valid JSON)
- `prompt` (text completion) and `input` (embeddings / Responses API)

If Ocultar is unreachable, returns an HTTP error (including a `403` policy block), or returns a response without a string `refined` field, the hook raises an error and LiteLLM blocks the call. Raw text is never sent as a fallback. Pre-tokenized prompts (lists of token IDs) can't be inspected, so they're blocked too.

## Known limitations

- Re-hydration covers `message.content` and streamed `delta.content`. Tool-call arguments in **responses** (`tool_calls` / `delta.tool_calls`) are passed through still tokenized.
- Images, audio and file parts aren't inspected.
