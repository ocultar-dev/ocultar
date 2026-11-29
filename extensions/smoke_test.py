#!/usr/bin/env python3
"""Reproducible MCP smoke test for all three Ocultar MCP packages.

For each package (ocultar-claude-mcp, ocultar-goose-mcp, ocultar-mistral-mcp):
  1. Creates a fresh virtual environment in a temporary directory.
  2. Installs the package (local source path by default, or PyPI with --pypi).
  3. Starts a local Ocultar Refinery HTTP server on an ephemeral port with a
     temporary DuckDB vault and SLM_ADAPTER=none.
  4. Launches the installed MCP console script over stdio, performs MCP
     initialize + tools/list, and executes a redact -> re-hydrate round trip
     using synthetic PII (for Goose, verifies refine_text and confirms
     reveal_tokens is intentionally omitted).

Usage:
  python3 extensions/smoke_test.py          # install from local extensions/*
  python3 extensions/smoke_test.py --pypi   # install published packages from PyPI
"""

from __future__ import annotations

import argparse
import json
import os
import shutil
import socket
import subprocess
import sys
import tempfile
import time
import urllib.request
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parent.parent

PACKAGES = [
    {
        "name": "ocultar-claude-mcp",
        "dir": REPO_ROOT / "extensions" / "claude",
        "bin": "ocultar-claude-mcp",
        "expect_reveal": True,
    },
    {
        "name": "ocultar-goose-mcp",
        "dir": REPO_ROOT / "extensions" / "goose",
        "bin": "ocultar-goose-mcp",
        "expect_reveal": False,
    },
    {
        "name": "ocultar-mistral-mcp",
        "dir": REPO_ROOT / "extensions" / "mistral",
        "bin": "ocultar-mistral-mcp",
        "expect_reveal": True,
    },
]

SYNTHETIC_SAMPLE = (
    "Contact Jane Roe at jane.roe@example.com, SSN 123-45-6789, "
    "IBAN FR76 3000 6000 0112 3456 7890 189"
)
EXPECTED_ORIGINALS = {
    "PERSON": "Jane Roe",
    "EMAIL": "jane.roe@example.com",
    "SSN": "123-45-6789",
    "IBAN": "FR76 3000 6000 0112 3456 7890 189",
}


def pick_free_port() -> int:
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as s:
        s.bind(("127.0.0.1", 0))
        return int(s.getsockname()[1])


def build_refinery(dest: Path) -> None:
    env = os.environ.copy()
    env["CGO_ENABLED"] = "1"
    subprocess.run(
        ["go", "build", "-o", str(dest), "./services/refinery/cmd/"],
        cwd=str(REPO_ROOT),
        env=env,
        check=True,
    )


def wait_for_health(url: str, timeout_s: float = 15.0) -> dict:
    deadline = time.time() + timeout_s
    last_err: Exception | None = None
    while time.time() < deadline:
        try:
            with urllib.request.urlopen(f"{url}/api/health", timeout=1.0) as resp:
                if resp.status == 200:
                    return json.loads(resp.read().decode("utf-8"))
        except Exception as exc:  # noqa: BLE001
            last_err = exc
            time.sleep(0.2)
    raise RuntimeError(f"Refinery at {url} did not become healthy: {last_err}")


def run_package_smoke(pkg: dict, refinery_url: str, auditor_token: str, use_pypi: bool, tmp_root: Path) -> None:
    venv_dir = tmp_root / f"venv-{pkg['name']}"
    subprocess.run([sys.executable, "-m", "venv", str(venv_dir)], check=True)

    pip_bin = venv_dir / "bin" / "pip"
    install_target = pkg["name"] if use_pypi else str(pkg["dir"])
    print(f"[{pkg['name']}] Installing {install_target} into fresh venv...")
    subprocess.run([str(pip_bin), "install", "-q", install_target], check=True)

    exe = venv_dir / "bin" / pkg["bin"]
    if not exe.exists():
        raise AssertionError(f"Console script {exe} not found after install")

    env = os.environ.copy()
    env["OCULTAR_URL"] = refinery_url
    env["OCULTAR_AUDITOR_TOKEN"] = auditor_token

    proc = subprocess.Popen(
        [str(exe)],
        env=env,
        stdin=subprocess.PIPE,
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        text=True,
        bufsize=1,
    )
    assert proc.stdin and proc.stdout and proc.stderr

    def send(msg: dict) -> None:
        proc.stdin.write(json.dumps(msg) + "\n")
        proc.stdin.flush()

    def recv() -> dict:
        line = proc.stdout.readline()
        if not line:
            err = proc.stderr.read()
            raise RuntimeError(f"{pkg['name']} exited prematurely.\nstderr:\n{err}")
        return json.loads(line)

    try:
        send(
            {
                "jsonrpc": "2.0",
                "id": 1,
                "method": "initialize",
                "params": {
                    "protocolVersion": "2024-11-05",
                    "capabilities": {},
                    "clientInfo": {"name": "ocultar-smoke", "version": "0.1"},
                },
            }
        )
        init_resp = recv()
        if "result" not in init_resp:
            raise AssertionError(f"{pkg['name']} initialize failed: {init_resp}")

        send({"jsonrpc": "2.0", "method": "notifications/initialized"})

        send({"jsonrpc": "2.0", "id": 2, "method": "tools/list", "params": {}})
        tools_resp = recv()
        tool_names = [t["name"] for t in tools_resp["result"]["tools"]]
        if "refine_text" not in tool_names:
            raise AssertionError(f"{pkg['name']} missing refine_text in {tool_names}")

        has_reveal = "reveal_tokens" in tool_names
        if has_reveal != pkg["expect_reveal"]:
            raise AssertionError(
                f"{pkg['name']} reveal_tokens presence={has_reveal}, expected={pkg['expect_reveal']}"
            )

        send(
            {
                "jsonrpc": "2.0",
                "id": 3,
                "method": "tools/call",
                "params": {"name": "refine_text", "arguments": {"text": SYNTHETIC_SAMPLE}},
            }
        )
        refine_resp = recv()
        if refine_resp.get("result", {}).get("isError"):
            raise AssertionError(f"{pkg['name']} refine_text returned error: {refine_resp}")

        refined_data = json.loads(refine_resp["result"]["content"][0]["text"])
        clean_text = refined_data["cleanText"]
        token_map = refined_data["tokenMap"]

        for pii_type, original in EXPECTED_ORIGINALS.items():
            if original in clean_text:
                raise AssertionError(
                    f"{pkg['name']} leaked raw {pii_type} ({original!r}) in cleanText: {clean_text!r}"
                )
        if not token_map:
            raise AssertionError(f"{pkg['name']} produced empty tokenMap for {clean_text!r}")

        if pkg["expect_reveal"]:
            tokens = list(token_map.keys())
            send(
                {
                    "jsonrpc": "2.0",
                    "id": 4,
                    "method": "tools/call",
                    "params": {"name": "reveal_tokens", "arguments": {"tokens": tokens}},
                }
            )
            reveal_resp = recv()
            if reveal_resp.get("result", {}).get("isError"):
                raise AssertionError(f"{pkg['name']} reveal_tokens returned error: {reveal_resp}")

            results = json.loads(reveal_resp["result"]["content"][0]["text"])["results"]
            rehydrated = clean_text
            for tok, val in results.items():
                rehydrated = rehydrated.replace(tok, val)
            if rehydrated != SYNTHETIC_SAMPLE:
                raise AssertionError(
                    f"{pkg['name']} round-trip mismatch:\n"
                    f"  want: {SYNTHETIC_SAMPLE!r}\n"
                    f"  got:  {rehydrated!r}"
                )
            print(f"[{pkg['name']}] PASS — refine_text + reveal_tokens exact round trip ({len(tokens)} tokens)")
        else:
            print(
                f"[{pkg['name']}] PASS — refine_text masked {len(token_map)} tokens; "
                "reveal_tokens intentionally omitted"
            )
    finally:
        proc.terminate()
        try:
            proc.wait(timeout=3)
        except subprocess.TimeoutExpired:
            proc.kill()


def main() -> int:
    parser = argparse.ArgumentParser(description="Smoke-test Ocultar MCP packages")
    parser.add_argument(
        "--pypi",
        action="store_true",
        help="Install published packages from PyPI instead of local extensions/*",
    )
    args = parser.parse_args()

    tmp_root = Path(tempfile.mkdtemp(prefix="ocultar-mcp-smoke-"))
    srv = None
    try:
        refinery_bin = tmp_root / "ocultar-refinery"
        print("Building Ocultar Refinery binary...")
        build_refinery(refinery_bin)

        port = pick_free_port()
        refinery_url = f"http://127.0.0.1:{port}"
        auditor_token = "smoke-auditor-token-synthetic"
        vault_path = tmp_root / "vault.db"

        srv_env = os.environ.copy()
        srv_env.update(
            {
                "OCU_MASTER_KEY": "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
                "OCU_SALT": "0123456789abcdef0123456789abcdef",
                "OCU_AUDITOR_TOKEN": auditor_token,
                "OCU_VAULT_PATH": str(vault_path),
                "SLM_ADAPTER": "none",
            }
        )
        srv = subprocess.Popen(
            [str(refinery_bin), "-serve", str(port)],
            cwd=str(REPO_ROOT),
            env=srv_env,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            text=True,
        )
        health = wait_for_health(refinery_url)
        print(f"Refinery healthy at {refinery_url}: {health}")

        for pkg in PACKAGES:
            run_package_smoke(pkg, refinery_url, auditor_token, args.pypi, tmp_root)

        print("\nAll MCP smoke checks PASSED.")
        return 0
    finally:
        if srv is not None:
            srv.terminate()
            try:
                srv.wait(timeout=3)
            except subprocess.TimeoutExpired:
                srv.kill()
        shutil.rmtree(tmp_root, ignore_errors=True)


if __name__ == "__main__":
    raise SystemExit(main())
