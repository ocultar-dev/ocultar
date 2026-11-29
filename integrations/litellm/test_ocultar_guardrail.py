"""End-to-end tests for OcultarGuardrail against a live local Ocultar Refinery."""

from __future__ import annotations

import asyncio
import json
import os
import shutil
import socket
import subprocess
import tempfile
import time
import types
import unittest
import urllib.request
from pathlib import Path

import httpx

from ocultar_guardrail import (
    OcultarGuardrail,
    OcultarGuardrailError,
    TOKEN_RE,
    split_at_token_boundary,
)

REPO_ROOT = Path(__file__).resolve().parent.parent.parent


def _pick_free_port() -> int:
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as s:
        s.bind(("127.0.0.1", 0))
        return int(s.getsockname()[1])


def _wait_health(url: str, timeout_s: float = 20.0) -> None:
    deadline = time.time() + timeout_s
    while time.time() < deadline:
        try:
            with urllib.request.urlopen(f"{url}/api/health", timeout=1.0) as r:
                if r.status == 200:
                    return
        except Exception:
            time.sleep(0.15)
    raise RuntimeError(f"Ocultar Refinery at {url} did not become healthy")


class _FakeDelta:
    def __init__(self, content: str | None) -> None:
        self.content = content


class _FakeStreamChoice:
    def __init__(self, content: str | None, finish_reason: str | None = None) -> None:
        self.delta = _FakeDelta(content)
        self.finish_reason = finish_reason


class _FakeStreamChunk:
    def __init__(self, content: str | None, finish_reason: str | None = None) -> None:
        self.choices = [_FakeStreamChoice(content, finish_reason)]


class _FakeMessage:
    def __init__(self, content: str) -> None:
        self.content = content


class _FakeChoice:
    def __init__(self, content: str) -> None:
        self.message = _FakeMessage(content)


class _FakeModelResponse:
    def __init__(self, content: str) -> None:
        self.choices = [_FakeChoice(content)]


class TestOcultarGuardrail(unittest.TestCase):
    tmp_dir: Path
    srv: subprocess.Popen
    refinery_url: str
    auditor_token: str

    @classmethod
    def setUpClass(cls) -> None:
        cls.tmp_dir = Path(tempfile.mkdtemp(prefix="ocultar-litellm-test-"))
        bin_path = cls.tmp_dir / "ocultar-refinery"
        env = os.environ.copy()
        env["CGO_ENABLED"] = "1"
        subprocess.run(
            ["go", "build", "-o", str(bin_path), "./services/refinery/cmd/"],
            cwd=str(REPO_ROOT),
            env=env,
            check=True,
        )
        port = _pick_free_port()
        cls.refinery_url = f"http://127.0.0.1:{port}"
        cls.auditor_token = "litellm-test-auditor-token"
        srv_env = os.environ.copy()
        srv_env.update(
            {
                "OCU_MASTER_KEY": "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
                "OCU_SALT": "0123456789abcdef0123456789abcdef",
                "OCU_AUDITOR_TOKEN": cls.auditor_token,
                "OCU_VAULT_PATH": str(cls.tmp_dir / "vault.db"),
                "SLM_ADAPTER": "none",
            }
        )
        cls.srv = subprocess.Popen(
            [str(bin_path), "-serve", str(port)],
            cwd=str(REPO_ROOT),
            env=srv_env,
            stdout=subprocess.DEVNULL,
            stderr=subprocess.DEVNULL,
        )
        _wait_health(cls.refinery_url)

    @classmethod
    def tearDownClass(cls) -> None:
        cls.srv.terminate()
        try:
            cls.srv.wait(timeout=5)
        except subprocess.TimeoutExpired:
            cls.srv.kill()
        shutil.rmtree(cls.tmp_dir, ignore_errors=True)

    def _guardrail(self, **overrides: object) -> OcultarGuardrail:
        kwargs = {
            "guardrail_name": "ocultar-pii",
            "ocultar_url": self.refinery_url,
            "auditor_token": self.auditor_token,
            "rehydrate_output": True,
        }
        kwargs.update(overrides)
        return OcultarGuardrail(**kwargs)

    def test_split_at_token_boundary(self) -> None:
        self.assertEqual(split_at_token_boundary("Hello [EMAIL_0123"), ("Hello ", "[EMAIL_0123"))
        self.assertEqual(
            split_at_token_boundary("Hello [EMAIL_0123456789abcdef] ok"),
            ("Hello [EMAIL_0123456789abcdef] ok", ""),
        )
        self.assertEqual(split_at_token_boundary("See [markdown]"), ("See [markdown]", ""))

    def test_pre_call_mask_and_post_call_rehydrate(self) -> None:
        g = self._guardrail()
        data = {
            "model": "gpt-4o",
            "messages": [
                {"role": "user", "content": "Email jane.roe@example.com about SSN 123-45-6789."},
                {
                    "role": "user",
                    "content": [{"type": "text", "text": "Backup: bob.smith@example.org"}],
                },
            ],
        }

        async def run() -> None:
            masked = await g.async_pre_call_hook(None, None, data, "completion")
            m0 = masked["messages"][0]["content"]
            m1 = masked["messages"][1]["content"][0]["text"]
            self.assertNotIn("jane.roe@example.com", m0)
            self.assertNotIn("123-45-6789", m0)
            self.assertNotIn("bob.smith@example.org", m1)
            self.assertGreaterEqual(len(TOKEN_RE.findall(m0)), 2)
            self.assertEqual(len(TOKEN_RE.findall(m1)), 1)
            self.assertIn("ocultar_tokens", masked["metadata"])

            # Simulate LLM echoing masked tokens back
            resp = _FakeModelResponse(f"Confirmed: {m0} / {m1}")
            rehydrated = await g.async_post_call_success_hook(masked, None, resp)
            out = rehydrated.choices[0].message.content
            self.assertIn("jane.roe@example.com", out)
            self.assertIn("123-45-6789", out)
            self.assertIn("bob.smith@example.org", out)
            self.assertEqual(TOKEN_RE.findall(out), [])

        asyncio.run(run())

    def test_streaming_iterator_rehydrates_split_tokens(self) -> None:
        g = self._guardrail()
        data = {
            "model": "gpt-4o",
            "messages": [
                {"role": "user", "content": "Contact jane.roe@example.com or 123-45-6789."},
            ],
        }

        async def run() -> None:
            masked = await g.async_pre_call_hook(None, None, data, "completion")
            redacted = masked["messages"][0]["content"]
            # Echo twice in tiny 4-char SSE chunks so every token splits across many chunks
            stream_text = f"First: {redacted} | Again: {redacted}"

            async def fake_stream():
                for i in range(0, len(stream_text), 4):
                    yield _FakeStreamChunk(stream_text[i : i + 4], finish_reason=None)
                yield _FakeStreamChunk(None, finish_reason="stop")

            parts: list[str] = []
            async for chunk in g.async_post_call_streaming_iterator_hook(None, fake_stream(), masked):
                c = chunk.choices[0].delta.content
                if c:
                    parts.append(c)

            full = "".join(parts)
            self.assertEqual(
                full,
                "First: Contact jane.roe@example.com or 123-45-6789. | "
                "Again: Contact jane.roe@example.com or 123-45-6789.",
            )

        asyncio.run(run())

    def test_apply_guardrail_request_and_response(self) -> None:
        g = self._guardrail()

        async def run() -> None:
            req_out = await g.apply_guardrail(
                inputs={"texts": ["Notify jane.roe@example.com"]},
                request_data={},
                input_type="request",
            )
            masked_text = req_out["texts"][0]
            self.assertNotIn("jane.roe@example.com", masked_text)
            self.assertTrue(TOKEN_RE.search(masked_text))

            resp_out = await g.apply_guardrail(
                inputs={"texts": [f"Done: {masked_text}"]},
                request_data={},
                input_type="response",
            )
            self.assertEqual(resp_out["texts"][0], "Done: Notify jane.roe@example.com")

        asyncio.run(run())

    def test_fail_closed_when_refinery_unreachable(self) -> None:
        dead_port = _pick_free_port()
        g = self._guardrail(ocultar_url=f"http://127.0.0.1:{dead_port}", timeout=2.0)
        data = {
            "model": "gpt-4o",
            "messages": [{"role": "user", "content": "Email jane.roe@example.com"}],
        }

        async def run() -> None:
            with self.assertRaises(httpx.HTTPError):
                await g.async_pre_call_hook(None, None, data, "completion")

        asyncio.run(run())

    def test_fail_closed_on_malformed_refine_response(self) -> None:
        """A 200 response without a string `refined` field must block, never pass raw text."""
        for body in (b"{}", b'{"refined": null}', b'{"refined": 42}', b"not json"):
            with _StubServer(200, body) as url:
                g = self._guardrail(ocultar_url=url, timeout=2.0)
                data = {
                    "model": "gpt-4o",
                    "messages": [{"role": "user", "content": "Email jane.roe@example.com"}],
                }

                async def run() -> None:
                    with self.assertRaises(OcultarGuardrailError):
                        await g.async_pre_call_hook(None, None, data, "completion")

                asyncio.run(run())
                self.assertEqual(
                    data["messages"][0]["content"],
                    "Email jane.roe@example.com",
                    "request must not be partially mutated into an unmasked-but-sent state",
                )

    def test_fail_closed_on_policy_block(self) -> None:
        with _StubServer(403, b'{"error": "policy_violation"}') as url:
            g = self._guardrail(ocultar_url=url, timeout=2.0)
            data = {"model": "gpt-4o", "messages": [{"role": "user", "content": "hi"}]}

            async def run() -> None:
                with self.assertRaises(httpx.HTTPStatusError):
                    await g.async_pre_call_hook(None, None, data, "completion")

            asyncio.run(run())

    def test_pre_call_masks_prompt_and_input_fields(self) -> None:
        """text_completion (`prompt`) and embeddings/responses (`input`) must be masked too."""
        g = self._guardrail()
        cases = [
            ({"model": "m", "prompt": "Email jane.roe@example.com"}, "text_completion", "prompt"),
            ({"model": "m", "prompt": ["Email jane.roe@example.com"]}, "text_completion", "prompt"),
            ({"model": "m", "input": "Email jane.roe@example.com"}, "embeddings", "input"),
            ({"model": "m", "input": ["Email jane.roe@example.com"]}, "embeddings", "input"),
        ]

        async def run() -> None:
            for data, call_type, key in cases:
                masked = await g.async_pre_call_hook(None, None, data, call_type)
                flat = json.dumps(masked[key])
                self.assertNotIn("jane.roe@example.com", flat, f"{call_type}/{key} leaked")
                self.assertTrue(TOKEN_RE.search(flat), f"{call_type}/{key} not tokenized")

        asyncio.run(run())

    def test_pre_call_masks_tool_call_arguments_in_history(self) -> None:
        """Earlier assistant tool calls carry PII in function.arguments; mask them, keep JSON valid."""
        g = self._guardrail()
        args = json.dumps({"to": "jane.roe@example.com", "note": 'say "hi"\nthanks'})
        data = {
            "model": "gpt-4o",
            "messages": [
                {"role": "user", "content": "Send the note"},
                {
                    "role": "assistant",
                    "content": None,
                    "tool_calls": [
                        {
                            "id": "call_1",
                            "type": "function",
                            "function": {"name": "send_email", "arguments": args},
                        }
                    ],
                },
                {"role": "tool", "tool_call_id": "call_1", "content": "sent to jane.roe@example.com"},
            ],
        }

        async def run() -> None:
            masked = await g.async_pre_call_hook(None, None, data, "completion")
            new_args = masked["messages"][1]["tool_calls"][0]["function"]["arguments"]
            self.assertNotIn("jane.roe@example.com", new_args)
            parsed = json.loads(new_args)  # must still be valid JSON
            self.assertTrue(TOKEN_RE.fullmatch(parsed["to"]))
            self.assertEqual(parsed["note"], 'say "hi"\nthanks')
            self.assertNotIn("jane.roe@example.com", masked["messages"][2]["content"])

        asyncio.run(run())


class _StubServer:
    """Minimal local HTTP server returning a fixed status/body, for fail-closed tests."""

    def __init__(self, status: int, body: bytes) -> None:
        import http.server
        import threading

        status_, body_ = status, body

        class H(http.server.BaseHTTPRequestHandler):
            def do_POST(self) -> None:  # noqa: N802
                self.rfile.read(int(self.headers.get("Content-Length") or 0))
                self.send_response(status_)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(body_)))
                self.end_headers()
                self.wfile.write(body_)

            def log_message(self, *a: object) -> None:
                pass

        self._srv = http.server.ThreadingHTTPServer(("127.0.0.1", 0), H)
        self._thread = threading.Thread(target=self._srv.serve_forever, daemon=True)

    def __enter__(self) -> str:
        self._thread.start()
        return f"http://127.0.0.1:{self._srv.server_address[1]}"

    def __exit__(self, *exc: object) -> None:
        self._srv.shutdown()
        self._srv.server_close()


if __name__ == "__main__":
    unittest.main()
