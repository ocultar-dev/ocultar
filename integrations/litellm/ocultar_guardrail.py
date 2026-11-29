"""LiteLLM CustomGuardrail for Ocultar (zero-egress PII proxy & vault).

Hooks implemented against LiteLLM's current CustomGuardrail interface
(`litellm.integrations.custom_guardrail.CustomGuardrail`):
  - async_pre_call_hook:
      Masks PII in outbound chat messages via Ocultar `POST /api/refine`
      (fail-closed: raises on Ocultar error so raw PII never reaches the LLM).
  - async_post_call_success_hook:
      Re-hydrates Ocultar tokens (`[TYPE_<16hex>]` and `[TYPE_<N>]`) in
      non-streaming responses via `POST /api/reveal` when `rehydrate_output=True`
      and `auditor_token` is configured.
  - async_post_call_streaming_iterator_hook:
      Re-hydrates Ocultar tokens across SSE streaming chunks (`stream=True`),
      holding incomplete `[TYPE_...` prefixes across chunk boundaries until
      complete and flushing on stream end.
  - apply_guardrail:
      Implements LiteLLM's GenericGuardrailAPIInputs contract so the LiteLLM
      Guardrails UI "Test Guardrail" endpoint works out of the box.
"""

from __future__ import annotations

import os
import re
from typing import Any, AsyncGenerator, AsyncIterable, Literal, Optional

import httpx

try:
    from litellm.integrations.custom_guardrail import CustomGuardrail
    from litellm.types.guardrails import GuardrailEventHooks
except ImportError:  # pragma: no cover — allows standalone unit testing without full litellm install
    class GuardrailEventHooks:  # type: ignore[no-redef]
        pre_call = "pre_call"
        post_call = "post_call"
        during_call = "during_call"
        logging_only = "logging_only"

    class CustomGuardrail:  # type: ignore[no-redef]
        def __init__(self, **kwargs: Any) -> None:
            self.guardrail_name = kwargs.get("guardrail_name")
            self.supported_event_hooks = kwargs.get("supported_event_hooks")
            self.event_hook = kwargs.get("event_hook")
            self.default_on = kwargs.get("default_on", False)

        def should_run_guardrail(self, data: dict[str, Any], event_type: Any) -> bool:
            return True


# Ocultar token syntax (mirrors services/refinery/pkg/refinery/rehydrate.go
# and apps/sombra/pkg/handler/stream_rehydrator.go).
TOKEN_RE = re.compile(r"\[[A-Z_]+_(?:[0-9a-f]{16}|[0-9]+)\]")
COMPLETE_TOKEN_RE = re.compile(r"^\[[A-Z_]+_(?:[0-9a-f]{16}|[0-9]+)\]")
INCOMPLETE_TOKEN_RE = re.compile(r"^\[[A-Z_]*(_(?:[0-9a-f]{0,16}|[0-9]+))?$")


def split_at_token_boundary(text: str) -> tuple[str, str]:
    """Split text into (safe_prefix, held_tail) for streaming token re-hydration.

    Mirrors Ocultar's `handler.SplitAtTokenBoundary`: any trailing `[` that could
    begin an incomplete vault token is held until subsequent chunks complete it.
    """
    last = text.rfind("[")
    if last == -1:
        return text, ""
    tail = text[last:]
    if COMPLETE_TOKEN_RE.match(tail):
        return text, ""
    if INCOMPLETE_TOKEN_RE.match(tail):
        return text[:last], tail
    return text, ""


class OcultarGuardrail(CustomGuardrail):
    """Zero-egress PII masking and re-hydration guardrail backed by local Ocultar Refinery."""

    def __init__(
        self,
        ocultar_url: Optional[str] = None,
        auditor_token: Optional[str] = None,
        rehydrate_output: bool = True,
        timeout: float = 15.0,
        **kwargs: Any,
    ) -> None:
        supported = kwargs.pop(
            "supported_event_hooks",
            [GuardrailEventHooks.pre_call, GuardrailEventHooks.post_call],
        )
        super().__init__(supported_event_hooks=supported, **kwargs)
        self.ocultar_url = (
            ocultar_url or os.environ.get("OCULTAR_URL", "http://127.0.0.1:4141")
        ).rstrip("/")
        self.auditor_token = (
            auditor_token
            if auditor_token is not None
            else os.environ.get("OCU_AUDITOR_TOKEN", "")
        )
        self.rehydrate_output = rehydrate_output
        self.timeout = timeout

    async def _refine(self, text: str) -> str:
        """Mask PII via Ocultar POST /api/refine. Fails closed on any transport/HTTP error."""
        if not text:
            return text
        async with httpx.AsyncClient(timeout=self.timeout) as client:
            resp = await client.post(
                f"{self.ocultar_url}/api/refine",
                content=text.encode("utf-8"),
            )
            resp.raise_for_status()
        data = resp.json()
        return str(data.get("refined", text))

    async def _reveal(self, tokens: list[str]) -> dict[str, str]:
        """Restore specific vault tokens via Ocultar POST /api/reveal."""
        if not tokens or not self.auditor_token:
            return {}
        async with httpx.AsyncClient(timeout=self.timeout) as client:
            resp = await client.post(
                f"{self.ocultar_url}/api/reveal",
                json={"tokens": tokens},
                headers={"Authorization": f"Bearer {self.auditor_token}"},
            )
            resp.raise_for_status()
        results = resp.json().get("results", {})
        return {
            tok: val
            for tok, val in results.items()
            if isinstance(val, str) and val != "ERR_NOT_FOUND"
        }

    async def _rehydrate_text(
        self, text: str, cache: Optional[dict[str, str]] = None
    ) -> str:
        """Replace all Ocultar vault tokens in text with decrypted originals."""
        if not text or not self.rehydrate_output or not self.auditor_token:
            return text
        found = list(dict.fromkeys(TOKEN_RE.findall(text)))
        if not found:
            return text

        to_fetch = [t for t in found if cache is None or t not in cache]
        if to_fetch:
            resolved = await self._reveal(to_fetch)
            if cache is not None:
                cache.update(resolved)
        else:
            resolved = {}

        lookup = cache if cache is not None else resolved
        return TOKEN_RE.sub(lambda m: lookup.get(m.group(0), m.group(0)), text)

    async def async_pre_call_hook(
        self,
        user_api_key_dict: Any,
        cache: Any,
        data: dict[str, Any],
        call_type: str,
    ) -> dict[str, Any]:
        """Mask PII in outbound messages before the LLM call (fail-closed)."""
        if not self.should_run_guardrail(data=data, event_type=GuardrailEventHooks.pre_call):
            return data

        messages = data.get("messages")
        if not isinstance(messages, list):
            return data

        collected_tokens: list[str] = []
        for msg in messages:
            if not isinstance(msg, dict):
                continue
            content = msg.get("content")
            if isinstance(content, str) and content:
                refined = await self._refine(content)
                msg["content"] = refined
                collected_tokens.extend(TOKEN_RE.findall(refined))
            elif isinstance(content, list):
                for part in content:
                    if isinstance(part, dict) and isinstance(part.get("text"), str) and part["text"]:
                        refined = await self._refine(part["text"])
                        part["text"] = refined
                        collected_tokens.extend(TOKEN_RE.findall(refined))

        if collected_tokens:
            meta = data.setdefault("metadata", {})
            if isinstance(meta, dict):
                meta["ocultar_tokens"] = list(dict.fromkeys(collected_tokens))

        return data

    async def async_post_call_success_hook(
        self,
        data: dict[str, Any],
        user_api_key_dict: Any,
        response: Any,
    ) -> Any:
        """Re-hydrate Ocultar tokens in non-streaming ModelResponse objects."""
        if not self.rehydrate_output or not self.auditor_token:
            return response

        choices = getattr(response, "choices", None)
        if not choices:
            return response

        token_cache: dict[str, str] = {}
        for choice in choices:
            message = getattr(choice, "message", None)
            content = getattr(message, "content", None) if message is not None else None
            if isinstance(content, str) and TOKEN_RE.search(content):
                message.content = await self._rehydrate_text(content, cache=token_cache)
        return response

    async def async_post_call_streaming_iterator_hook(
        self,
        user_api_key_dict: Any,
        response: AsyncIterable[Any],
        request_data: dict[str, Any],
    ) -> AsyncGenerator[Any, None]:
        """Re-hydrate Ocultar tokens across SSE streaming chunks with split-token buffering."""
        if not self.rehydrate_output or not self.auditor_token:
            async for chunk in response:
                yield chunk
            return

        buf = ""
        token_cache: dict[str, str] = {}
        last_chunk: Any = None

        async for chunk in response:
            last_chunk = chunk
            choices = getattr(chunk, "choices", None)
            if not choices:
                yield chunk
                continue

            delta = getattr(choices[0], "delta", None)
            content = getattr(delta, "content", None) if delta is not None else None
            finish_reason = getattr(choices[0], "finish_reason", None)

            if isinstance(content, str) and content:
                buf += content
                safe, buf = split_at_token_boundary(buf)
                if safe:
                    delta.content = await self._rehydrate_text(safe, cache=token_cache)
                    yield chunk
                elif finish_reason is not None:
                    # Final chunk arrived while holding tail: flush immediately
                    delta.content = await self._rehydrate_text(buf, cache=token_cache)
                    buf = ""
                    yield chunk
            else:
                if finish_reason is not None and buf:
                    delta.content = await self._rehydrate_text(buf, cache=token_cache)
                    buf = ""
                yield chunk

        if buf and last_chunk is not None:
            choices = getattr(last_chunk, "choices", None)
            if choices and getattr(choices[0], "delta", None) is not None:
                choices[0].delta.content = await self._rehydrate_text(buf, cache=token_cache)
                yield last_chunk

    async def apply_guardrail(
        self,
        inputs: dict[str, Any],
        request_data: dict[str, Any],
        input_type: Literal["request", "response"],
        logging_obj: Optional[Any] = None,
    ) -> dict[str, Any]:
        """Unified GenericGuardrailAPIInputs handler for LiteLLM Guardrails UI & API."""
        texts = inputs.get("texts", [])
        if input_type == "response":
            token_cache: dict[str, str] = {}
            out = [await self._rehydrate_text(t, cache=token_cache) for t in texts]
        else:
            out = [await self._refine(t) for t in texts]
        return {**inputs, "texts": out}
