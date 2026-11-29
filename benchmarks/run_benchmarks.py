#!/usr/bin/env python3
"""Reproducible PII Detection & Proxy Benchmark Harness for Ocultar.

Compares:
  - ocultar-tier1      : Ocultar Go deterministic shields (SLM_ADAPTER=none)
  - ocultar-tier2-slm  : Ocultar Tier 2 SLM standalone (openai/privacy-filter)
  - ocultar-combined   : Ocultar Go deterministic shields + Tier 2 SLM sidecar
  - presidio-default   : Microsoft Presidio AnalyzerEngine (en_core_web_lg)
  - gliner-pii         : GLiNER-PII (urchade/gliner_multi_pii-v1)

Measures:
  - Precision / Recall / F1 per canonical entity type, overall typed micro-F1,
    and overall redaction F1 (type-agnostic >=50% span overlap)
  - False positive count on clean negative documents
  - Latency p50 / p95 per request (ms)
  - Added time-to-first-token (TTFT) for streaming through apps/sombra
  - Peak RSS (MB) and cold-start time (ms) per system in isolated processes

Outputs:
  - benchmarks/results/results.json
  - benchmarks/results/RESULTS.md
"""

from __future__ import annotations

import argparse
import difflib
import json
import os
import platform
import re
import resource
import shutil
import socket
import subprocess
import sys
import tempfile
import time
import urllib.request
from collections import defaultdict
from datetime import datetime, timezone
from pathlib import Path
from typing import Any

REPO_ROOT = Path(__file__).resolve().parent.parent
BENCH_DIR = Path(__file__).resolve().parent
DATASET_PATH = BENCH_DIR / "dataset.jsonl"
RESULTS_DIR = BENCH_DIR / "results"

# Ocultar's shipped Tier 2 default. It needs transformers>=5.6, which conflicts
# with gliner's transformers<5 pin, so it runs from its own interpreter
# (--python-slm / BENCH_SLM_PYTHON).
PRIVACY_FILTER_MODEL_ID = os.getenv("BENCH_SLM_MODEL", "openai/privacy-filter")
PRIVACY_FILTER_SCHEMA = os.getenv("BENCH_SLM_SCHEMA", "privacy-filter")
GLINER_MODEL_ID = "urchade/gliner_multi_pii-v1"
SPACY_MODEL_ID = "en_core_web_lg"

# Entity types with gold labels. Predictions of any other type that don't
# overlap a gold entity (e.g. a URL or date the corpus doesn't label) are
# excluded from scoring for every system and reported as "unscored".
SCORED_TYPES = {"PERSON", "EMAIL", "PHONE", "SSN", "ADDRESS", "IBAN", "EU_ID", "CREDIT_CARD", "SECRET"}

TOKEN_RE = re.compile(r"\[([A-Z0-9_]+)_(?:[0-9a-f]{16}|\d+)\]")

# Map each tool's native labels into the benchmark's 9 canonical entity types.
CANONICAL_MAP: dict[str, str] = {
    # Canonical / Ocultar
    "PERSON": "PERSON",
    "PERSON_VIP": "PERSON",
    "PRIVATE_PERSON": "PERSON",
    "FULL_NAME": "PERSON",
    "FIRST_NAME": "PERSON",
    "LAST_NAME": "PERSON",
    "EMAIL": "EMAIL",
    "EMAIL_ADDRESS": "EMAIL",
    "PRIVATE_EMAIL": "EMAIL",
    "PHONE": "PHONE",
    "PHONE_NUMBER": "PHONE",
    "PRIVATE_PHONE": "PHONE",
    "SSN": "SSN",
    "US_SSN": "SSN",
    "US_SOCIAL_SECURITY_NUMBER": "SSN",
    "ADDRESS": "ADDRESS",
    "STREET_ADDRESS": "ADDRESS",
    "PRIVATE_ADDRESS": "ADDRESS",
    "HOME_ADDRESS": "ADDRESS",
    "LOCATION": "ADDRESS",
    "IBAN": "IBAN",
    "IBAN_CODE": "IBAN",
    "CREDIT_CARD": "CREDIT_CARD",
    "CREDIT_CARD_NUMBER": "CREDIT_CARD",
    "EU_ID": "EU_ID",
    "FRANCE_NIR": "EU_ID",
    "FR_NIR": "EU_ID",
    "FRANCE_INSEE": "EU_ID",
    "INSEE": "EU_ID",
    "SPAIN_DNI": "EU_ID",
    "ES_DNI": "EU_ID",
    "ES_NIF": "EU_ID",
    "SPAIN_NIE": "EU_ID",
    "ES_NIE": "EU_ID",
    "GERMANY_TAX_ID": "EU_ID",
    "DE_TAX_ID": "EU_ID",
    "DE_STEUER_ID": "EU_ID",
    "ITALY_FISCAL_CODE": "EU_ID",
    "IT_FISCAL_CODE": "EU_ID",
    "TAX_ID": "EU_ID",
    "NATIONAL_ID": "EU_ID",
    "PASSPORT": "EU_ID",
    "PATIENT_ID": "EU_ID",
    "ACCOUNT_NUMBER": "EU_ID",
    "SECRET": "SECRET",
    "CREDENTIAL": "SECRET",
    "API_KEY": "SECRET",
    "AWS_ACCESS_KEY": "SECRET",
    "GITHUB_TOKEN": "SECRET",
    "JWT": "SECRET",
    "PASSWORD": "SECRET",
    "PRIVATE_KEY": "SECRET",
    "STRIPE_KEY": "SECRET",
    "SLACK_TOKEN": "SECRET",
    # GLiNER lowercase labels
    "person": "PERSON",
    "name": "PERSON",
    "email": "EMAIL",
    "email address": "EMAIL",
    "phone number": "PHONE",
    "mobile phone number": "PHONE",
    "social security number": "SSN",
    "address": "ADDRESS",
    "street address": "ADDRESS",
    "iban": "IBAN",
    "bank account number": "IBAN",
    "credit card number": "CREDIT_CARD",
    "tax identification number": "EU_ID",
    "identity card number": "EU_ID",
    "national id": "EU_ID",
    "passport number": "EU_ID",
    "password": "SECRET",
    "api key": "SECRET",
    "secret": "SECRET",
}

GLINER_LABELS = [
    "person",
    "email address",
    "phone number",
    "social security number",
    "street address",
    "iban",
    "credit card number",
    "tax identification number",
    "identity card number",
    "password",
    "api key",
]


def canon_label(raw: str) -> str:
    raw_clean = raw.strip()
    if raw_clean in CANONICAL_MAP:
        return CANONICAL_MAP[raw_clean]
    up = raw_clean.upper().replace(" ", "_").replace("-", "_")
    if up in CANONICAL_MAP:
        return CANONICAL_MAP[up]
    if "IBAN" in up:
        return "IBAN"
    if "EMAIL" in up:
        return "EMAIL"
    if "PHONE" in up:
        return "PHONE"
    if "SSN" in up:
        return "SSN"
    if "CARD" in up:
        return "CREDIT_CARD"
    if any(k in up for k in ("DNI", "NIE", "NIR", "FISCAL", "TAX", "STEUER", "INSEE", "SIRET", "SIREN", "NATIONAL_ID")):
        return "EU_ID"
    if any(k in up for k in ("SECRET", "TOKEN", "KEY", "PASS", "CREDENTIAL", "JWT")):
        return "SECRET"
    if any(k in up for k in ("PERSON", "NAME")):
        return "PERSON"
    if any(k in up for k in ("ADDRESS", "STREET")):
        return "ADDRESS"
    return up


def pick_free_port() -> int:
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as s:
        s.bind(("127.0.0.1", 0))
        return int(s.getsockname()[1])


def read_proc_vmhwm_mb(pid: int) -> float:
    """Read Linux Peak RSS (VmHWM) in MB from /proc/<pid>/status."""
    try:
        text = Path(f"/proc/{pid}/status").read_text(encoding="utf-8")
        for line in text.splitlines():
            if line.startswith("VmHWM:"):
                kb = int(line.split()[1])
                return round(kb / 1024.0, 2)
    except Exception:
        pass
    return -1.0


def percentile(values: list[float], p: float) -> float:
    if not values:
        return 0.0
    s = sorted(values)
    idx = min(len(s) - 1, max(0, int((len(s) - 1) * p)))
    return round(s[idx], 3)


def extract_spans_from_redacted(original: str, refined: str) -> list[dict[str, Any]]:
    """Recover exact original [start, end) spans replaced by Ocultar [TYPE_...] tokens.

    Splits refined into alternating literal anchors and [TYPE_...] tokens, then
    locates each literal anchor sequentially in original. The slice between two
    adjacent anchors is the exact original span replaced by the intervening token.
    """
    matches = list(TOKEN_RE.finditer(refined))
    if not matches:
        return []

    # Build literal segments around tokens: lit[0], tok[0], lit[1], tok[1], ..., lit[n]
    literals: list[str] = []
    pos = 0
    for m in matches:
        literals.append(refined[pos:m.start()])
        pos = m.end()
    literals.append(refined[pos:])

    # Locate each literal anchor in original
    spans: list[dict[str, Any]] = []
    orig_cursor = 0
    if literals[0]:
        idx = original.find(literals[0], 0)
        if idx != -1:
            orig_cursor = idx + len(literals[0])

    for i, m in enumerate(matches):
        span_start = orig_cursor
        # Find the next non-empty literal anchor (consecutive tokens share empty literal)
        next_lit = literals[i + 1]
        if next_lit:
            found = original.find(next_lit, span_start)
            if found == -1:
                # Fallback: try prefix of next_lit (in case boundary cleanup absorbed 1-3 chars)
                for trim in range(1, min(4, len(next_lit))):
                    found = original.find(next_lit[trim:], span_start)
                    if found != -1:
                        break
            if found != -1:
                span_end = found
                orig_cursor = found + len(next_lit)
            else:
                span_end = len(original)
                orig_cursor = len(original)
        else:
            # No literal between this token and the next (or end of string)
            if i + 1 == len(matches):
                span_end = len(original)
                orig_cursor = len(original)
            else:
                # Look ahead to the next non-empty literal and split evenly across adjacent tokens
                j = i + 1
                while j < len(matches) and not literals[j + 1]:
                    j += 1
                end_bound = len(original)
                if j < len(matches) and literals[j + 1]:
                    found = original.find(literals[j + 1], span_start)
                    if found != -1:
                        end_bound = found
                span_end = max(span_start + 1, end_bound)
                orig_cursor = span_start

        if span_end > span_start:
            spans.append({
                "start": span_start,
                "end": span_end,
                "raw_type": m.group(1),
                "type": canon_label(m.group(1)),
                "text": original[span_start:span_end],
            })
    return spans


def find_value_spans(text: str, pii_map: dict[str, list[str]]) -> list[dict[str, Any]]:
    """Map /scan's {label: [values]} back to character spans in text."""
    spans: list[dict[str, Any]] = []
    seen: set[tuple[int, int, str]] = set()
    for raw_label, values in pii_map.items():
        ctype = canon_label(raw_label)
        for val in values:
            val_s = val.strip()
            if len(val_s) < 2:
                continue
            start = 0
            while True:
                idx = text.find(val_s, start)
                if idx == -1:
                    break
                key = (idx, idx + len(val_s), ctype)
                if key not in seen:
                    seen.add(key)
                    spans.append({
                        "start": idx,
                        "end": idx + len(val_s),
                        "raw_type": raw_label,
                        "type": ctype,
                        "text": val_s,
                    })
                start = idx + len(val_s)
    return spans


def span_overlap_ratio(a_start: int, a_end: int, b_start: int, b_end: int) -> float:
    inter = max(0, min(a_end, b_end) - max(a_start, b_start))
    if inter == 0:
        return 0.0
    gold_len = max(1, a_end - a_start)
    return inter / gold_len


def evaluate_predictions(
    dataset: list[dict[str, Any]],
    preds_by_id: dict[str, list[dict[str, Any]]],
) -> dict[str, Any]:
    """Compute typed per-entity P/R/F1, overall typed micro-F1, type-agnostic redaction F1, and negative FPs."""
    per_type: dict[str, dict[str, int]] = defaultdict(lambda: {"tp": 0, "fp": 0, "fn": 0})
    per_cat_redaction: dict[str, dict[str, int]] = defaultdict(lambda: {"tp": 0, "fp": 0, "fn": 0})
    overall_typed = {"tp": 0, "fp": 0, "fn": 0}
    overall_redaction = {"tp": 0, "fp": 0, "fn": 0}
    neg_fp_count = 0
    neg_doc_count = 0
    unscored_count = 0

    for rec in dataset:
        golds = rec["entities"]
        raw_preds = preds_by_id.get(rec["id"], [])
        preds = [
            p for p in raw_preds
            if p["type"] in SCORED_TYPES
            or any(span_overlap_ratio(g["start"], g["end"], p["start"], p["end"]) > 0 for g in golds)
        ]
        unscored_count += len(raw_preds) - len(preds)
        cat = rec["category"]

        if not golds:
            neg_doc_count += 1
            neg_fp_count += len(preds)

        # 1. Typed matching (>=50% overlap on gold span + matching canonical type)
        matched_pred_typed: set[int] = set()
        for g in golds:
            best_i = -1
            best_ov = 0.0
            for i, p in enumerate(preds):
                if i in matched_pred_typed:
                    continue
                if p["type"] != g["type"]:
                    continue
                ov = span_overlap_ratio(g["start"], g["end"], p["start"], p["end"])
                if ov >= 0.5 and ov > best_ov:
                    best_ov = ov
                    best_i = i
            if best_i >= 0:
                matched_pred_typed.add(best_i)
                per_type[g["type"]]["tp"] += 1
                overall_typed["tp"] += 1
            else:
                per_type[g["type"]]["fn"] += 1
                overall_typed["fn"] += 1

        for i, p in enumerate(preds):
            if i not in matched_pred_typed:
                per_type[p["type"]]["fp"] += 1
                overall_typed["fp"] += 1

        # 2. Type-agnostic redaction matching (>=50% overlap on gold span, any label)
        matched_pred_any: set[int] = set()
        for g in golds:
            best_i = -1
            best_ov = 0.0
            for i, p in enumerate(preds):
                if i in matched_pred_any:
                    continue
                ov = span_overlap_ratio(g["start"], g["end"], p["start"], p["end"])
                if ov >= 0.5 and ov > best_ov:
                    best_ov = ov
                    best_i = i
            if best_i >= 0:
                matched_pred_any.add(best_i)
                overall_redaction["tp"] += 1
                per_cat_redaction[cat]["tp"] += 1
            else:
                overall_redaction["fn"] += 1
                per_cat_redaction[cat]["fn"] += 1

        for i in range(len(preds)):
            if i not in matched_pred_any:
                overall_redaction["fp"] += 1
                per_cat_redaction[cat]["fp"] += 1

    def prf(c: dict[str, int]) -> dict[str, Any]:
        tp, fp, fn = c["tp"], c["fp"], c["fn"]
        p = tp / (tp + fp) if (tp + fp) > 0 else 0.0
        r = tp / (tp + fn) if (tp + fn) > 0 else 0.0
        f1 = 2 * p * r / (p + r) if (p + r) > 0 else 0.0
        return {
            "tp": tp,
            "fp": fp,
            "fn": fn,
            "precision": round(p, 4),
            "recall": round(r, 4),
            "f1": round(f1, 4),
        }

    return {
        "overall_typed": prf(overall_typed),
        "overall_redaction": prf(overall_redaction),
        "per_entity": {k: prf(v) for k, v in sorted(per_type.items())},
        "per_category_redaction": {k: prf(v) for k, v in sorted(per_cat_redaction.items())},
        "negative_docs": neg_doc_count,
        "negative_false_positives": neg_fp_count,
        "unscored_predictions": unscored_count,
    }


def wait_http(url: str, timeout_s: float = 120.0, proc: subprocess.Popen | None = None) -> None:
    deadline = time.time() + timeout_s
    last_err: Exception | None = None
    while time.time() < deadline:
        if proc is not None and proc.poll() is not None:
            stderr_out = ""
            if proc.stderr is not None:
                try:
                    stderr_out = proc.stderr.read()
                except Exception:
                    pass
            raise RuntimeError(f"Service process exited with code {proc.returncode} before {url} became healthy:\n{stderr_out[:1000]}")
        try:
            with urllib.request.urlopen(url, timeout=2.0) as r:
                if r.status == 200:
                    return
        except Exception as exc:
            last_err = exc
            time.sleep(0.15)
    raise RuntimeError(f"Service at {url} did not become healthy in {timeout_s}s: {last_err}")


def run_ocultar_refinery_bench(
    dataset: list[dict[str, Any]],
    refinery_bin: Path,
    slm_adapter: str,
    slm_url: str | None,
    tmp_dir: Path,
) -> dict[str, Any]:
    port = pick_free_port()
    vault_path = tmp_dir / f"vault-{slm_adapter}-{port}.db"
    env = os.environ.copy()
    env.update({
        "OCU_MASTER_KEY": "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
        "OCU_SALT": "0123456789abcdef0123456789abcdef",
        "OCU_AUDITOR_TOKEN": "bench-auditor-token",
        "OCU_VAULT_PATH": str(vault_path),
        "SLM_ADAPTER": slm_adapter,
    })
    if slm_url:
        env["SLM_SIDECAR_URL"] = slm_url

    t0 = time.perf_counter()
    proc = subprocess.Popen(
        [str(refinery_bin), "-serve", str(port)],
        cwd=str(REPO_ROOT),
        env=env,
        stdout=subprocess.DEVNULL,
        stderr=subprocess.DEVNULL,
    )
    try:
        wait_http(f"http://127.0.0.1:{port}/api/health", timeout_s=30.0)
        cold_start_ms = round((time.perf_counter() - t0) * 1000.0, 2)

        latencies: list[float] = []
        preds_by_id: dict[str, list[dict[str, Any]]] = {}
        for rec in dataset:
            req = urllib.request.Request(
                f"http://127.0.0.1:{port}/api/refine",
                data=rec["text"].encode("utf-8"),
                method="POST",
            )
            r0 = time.perf_counter()
            with urllib.request.urlopen(req, timeout=30.0) as resp:
                body = json.loads(resp.read().decode("utf-8"))
            latencies.append((time.perf_counter() - r0) * 1000.0)
            preds_by_id[rec["id"]] = extract_spans_from_redacted(rec["text"], body.get("refined", ""))

        peak_rss_mb = read_proc_vmhwm_mb(proc.pid)
        metrics = evaluate_predictions(dataset, preds_by_id)
        return {
            "cold_start_ms": cold_start_ms,
            "latency_p50_ms": percentile(latencies, 0.50),
            "latency_p95_ms": percentile(latencies, 0.95),
            "peak_rss_mb": peak_rss_mb,
            "metrics": metrics,
        }
    finally:
        proc.terminate()
        try:
            proc.wait(timeout=5)
        except subprocess.TimeoutExpired:
            proc.kill()


def run_slm_and_combined_bench(
    dataset: list[dict[str, Any]],
    refinery_bin: Path,
    py_bin: str,
    tmp_dir: Path,
    script: str = "serve_privacy_filter.py",
    model_id: str = PRIVACY_FILTER_MODEL_ID,
    extra_env: dict[str, str] | None = None,
) -> tuple[dict[str, Any], dict[str, Any]]:
    """Start a Tier 2 sidecar once; measure it standalone and behind the Ocultar Refinery.

    Any sidecar speaking the POST /scan + GET /health contract works here, which
    is how Ocultar swaps detectors in production (SLM_SIDECAR_URL).
    """
    slm_port = pick_free_port()
    env = os.environ.copy()
    env.update({
        "PORT": str(slm_port),
        "PRIVACY_FILTER_MODEL_PATH": PRIVACY_FILTER_MODEL_ID,
        "MODEL_SCHEMA": PRIVACY_FILTER_SCHEMA,
    })
    env.update(extra_env or {})
    slm_script = REPO_ROOT / "apps" / "slm-engine" / "python" / script
    t0 = time.perf_counter()
    slm_proc = subprocess.Popen(
        [py_bin, str(slm_script)],
        cwd=str(REPO_ROOT),
        env=env,
        stdout=subprocess.DEVNULL,
        stderr=subprocess.PIPE,
        text=True,
    )
    try:
        wait_http(f"http://127.0.0.1:{slm_port}/health", timeout_s=300.0, proc=slm_proc)
        slm_cold_ms = round((time.perf_counter() - t0) * 1000.0, 2)

        # 1. Standalone Tier 2 SLM benchmark
        latencies: list[float] = []
        preds_by_id: dict[str, list[dict[str, Any]]] = {}
        for rec in dataset:
            payload = json.dumps({"text": rec["text"]}).encode("utf-8")
            req = urllib.request.Request(
                f"http://127.0.0.1:{slm_port}/scan",
                data=payload,
                headers={"Content-Type": "application/json"},
                method="POST",
            )
            r0 = time.perf_counter()
            with urllib.request.urlopen(req, timeout=60.0) as resp:
                pii_map = json.loads(resp.read().decode("utf-8"))
            latencies.append((time.perf_counter() - r0) * 1000.0)
            preds_by_id[rec["id"]] = find_value_spans(rec["text"], pii_map)

        slm_rss_mb = read_proc_vmhwm_mb(slm_proc.pid)
        slm_result = {
            "model_id": model_id,
            "cold_start_ms": slm_cold_ms,
            "latency_p50_ms": percentile(latencies, 0.50),
            "latency_p95_ms": percentile(latencies, 0.95),
            "peak_rss_mb": slm_rss_mb,
            "metrics": evaluate_predictions(dataset, preds_by_id),
        }

        # 2. Ocultar combined (Go deterministic tiers + live Tier 2 SLM sidecar)
        combined = run_ocultar_refinery_bench(
            dataset=dataset,
            refinery_bin=refinery_bin,
            slm_adapter="privacy-filter",
            slm_url=f"http://127.0.0.1:{slm_port}",
            tmp_dir=tmp_dir,
        )
        slm_rss_after = read_proc_vmhwm_mb(slm_proc.pid)
        combined["model_id"] = model_id
        combined["refinery_peak_rss_mb"] = combined["peak_rss_mb"]
        combined["slm_peak_rss_mb"] = slm_rss_after
        combined["peak_rss_mb"] = round(combined["refinery_peak_rss_mb"] + slm_rss_after, 2)
        combined["cold_start_ms"] = round(max(combined["cold_start_ms"], slm_cold_ms), 2)
        return slm_result, combined
    finally:
        slm_proc.terminate()
        try:
            slm_proc.wait(timeout=5)
        except subprocess.TimeoutExpired:
            slm_proc.kill()


def run_worker_presidio(dataset_path: str) -> dict[str, Any]:
    t0 = time.perf_counter()
    from presidio_analyzer import AnalyzerEngine  # type: ignore

    analyzer = AnalyzerEngine()
    _ = analyzer.analyze(text="warmup test", language="en")
    cold_start_ms = round((time.perf_counter() - t0) * 1000.0, 2)

    dataset = [json.loads(line) for line in Path(dataset_path).read_text(encoding="utf-8").splitlines() if line.strip()]
    latencies: list[float] = []
    preds_by_id: dict[str, list[dict[str, Any]]] = {}

    for rec in dataset:
        r0 = time.perf_counter()
        results = analyzer.analyze(text=rec["text"], language="en")
        latencies.append((time.perf_counter() - r0) * 1000.0)
        preds_by_id[rec["id"]] = [
            {
                "start": r.start,
                "end": r.end,
                "raw_type": r.entity_type,
                "type": canon_label(r.entity_type),
                "text": rec["text"][r.start:r.end],
            }
            for r in results
        ]

    peak_rss_mb = round(resource.getrusage(resource.RUSAGE_SELF).ru_maxrss / 1024.0, 2)
    return {
        "model_id": f"presidio-analyzer (spacy {SPACY_MODEL_ID})",
        "cold_start_ms": cold_start_ms,
        "latency_p50_ms": percentile(latencies, 0.50),
        "latency_p95_ms": percentile(latencies, 0.95),
        "peak_rss_mb": peak_rss_mb,
        "metrics": evaluate_predictions(dataset, preds_by_id),
    }


def run_worker_gliner(dataset_path: str) -> dict[str, Any]:
    t0 = time.perf_counter()
    from gliner import GLiNER  # type: ignore

    model = GLiNER.from_pretrained(GLINER_MODEL_ID)
    _ = model.predict_entities("warmup test", GLINER_LABELS, threshold=0.5)
    cold_start_ms = round((time.perf_counter() - t0) * 1000.0, 2)

    dataset = [json.loads(line) for line in Path(dataset_path).read_text(encoding="utf-8").splitlines() if line.strip()]
    latencies: list[float] = []
    preds_by_id: dict[str, list[dict[str, Any]]] = {}

    for rec in dataset:
        r0 = time.perf_counter()
        ents = model.predict_entities(rec["text"], GLINER_LABELS, threshold=0.5)
        latencies.append((time.perf_counter() - r0) * 1000.0)
        preds_by_id[rec["id"]] = [
            {
                "start": int(e["start"]),
                "end": int(e["end"]),
                "raw_type": e["label"],
                "type": canon_label(e["label"]),
                "text": e["text"],
            }
            for e in ents
        ]

    peak_rss_mb = round(resource.getrusage(resource.RUSAGE_SELF).ru_maxrss / 1024.0, 2)
    return {
        "model_id": GLINER_MODEL_ID,
        "cold_start_ms": cold_start_ms,
        "latency_p50_ms": percentile(latencies, 0.50),
        "latency_p95_ms": percentile(latencies, 0.95),
        "peak_rss_mb": peak_rss_mb,
        "metrics": evaluate_predictions(dataset, preds_by_id),
    }


def run_isolated_worker(py_bin: str, mode: str) -> dict[str, Any]:
    proc = subprocess.run(
        [py_bin, str(Path(__file__).resolve()), "--worker", mode],
        cwd=str(REPO_ROOT),
        capture_output=True,
        text=True,
        check=True,
    )
    # Extract the final JSON object from stdout (ignore model download logs)
    marker = "__BENCH_JSON__"
    idx = proc.stdout.rfind(marker)
    if idx == -1:
        raise RuntimeError(f"Worker {mode} did not emit result marker.\nstdout:\n{proc.stdout}\nstderr:\n{proc.stderr}")
    return json.loads(proc.stdout[idx + len(marker):].strip())


def run_ttft_bench() -> dict[str, Any]:
    env = os.environ.copy()
    env["CGO_ENABLED"] = "1"
    proc = subprocess.run(
        ["go", "run", "./benchmarks/ttft_bench.go", "-runs", "30"],
        cwd=str(REPO_ROOT),
        env=env,
        capture_output=True,
        text=True,
        check=True,
    )
    return json.loads(proc.stdout)


def collect_env_info(py_bin: str, slm_py_bin: str) -> dict[str, Any]:
    def cmd_out(cmd: list[str]) -> str:
        try:
            return subprocess.check_output(cmd, cwd=str(REPO_ROOT), text=True, stderr=subprocess.DEVNULL).strip()
        except Exception:
            return "unknown"

    def versions(py: str, pkgs: list[str]) -> dict[str, str]:
        out = cmd_out([
            py,
            "-c",
            (
                "import importlib.metadata as m, json; "
                f"pkgs={pkgs!r}; "
                "print(json.dumps({p: m.version(p) for p in pkgs}))"
            ),
        ])
        return json.loads(out) if out.startswith("{") else {}

    ml_pkgs = versions(py_bin, ["presidio-analyzer", "spacy", "gliner", "transformers", "torch", "fastapi"])
    slm_pkgs = versions(slm_py_bin, ["transformers", "torch", "fastapi"])
    cpu_model = platform.processor()
    try:
        for line in Path("/proc/cpuinfo").read_text(encoding="utf-8").splitlines():
            if line.startswith("model name"):
                cpu_model = line.split(":", 1)[1].strip()
                break
    except Exception:
        pass

    return {
        "timestamp_utc": datetime.now(timezone.utc).isoformat(),
        "commit_sha": cmd_out(["git", "rev-parse", "HEAD"]),
        "branch": cmd_out(["git", "rev-parse", "--abbrev-ref", "HEAD"]),
        "os": f"{platform.system()} {platform.release()} ({platform.machine()})",
        "cpu": cpu_model,
        "cpu_count": os.cpu_count(),
        "go_version": cmd_out(["go", "version"]),
        "python_version": cmd_out([py_bin, "--version"]),
        "packages": ml_pkgs,
        "packages_slm": slm_pkgs,
        "models": {
            "ocultar_tier2": PRIVACY_FILTER_MODEL_ID,
            "presidio": SPACY_MODEL_ID,
            "gliner": GLINER_MODEL_ID,
        },
    }


SYSTEM_ORDER = [
    "ocultar-tier1",
    "ocultar-tier2-slm",
    "ocultar-combined",
    "ocultar-gliner",
    "presidio-default",
    "gliner-pii",
]
SYSTEM_DESCRIPTIONS = {
    "ocultar-tier1": "Ocultar deterministic Go tiers only (`SLM_ADAPTER=none`)",
    "ocultar-tier2-slm": "Ocultar's Tier 2 sidecar called directly, no Go tiers",
    "ocultar-combined": "Ocultar Go tiers + Tier 2 sidecar (shipped default model)",
    "ocultar-gliner": "Ocultar Go tiers + GLiNER as the Tier 2 sidecar (`serve_gliner.py`)",
    "presidio-default": "Presidio `AnalyzerEngine`, default recognizers",
    "gliner-pii": "GLiNER called directly, no Ocultar",
}
LOW_N = 10  # per-entity cells with fewer gold examples than this are flagged


def render_markdown(report: dict[str, Any]) -> str:
    env = report["environment"]
    systems = report["systems"]
    ttft = report["streaming_ttft"]
    ds = report["dataset"]
    order = [n for n in SYSTEM_ORDER if n in systems]

    gold_n: dict[str, int] = {}
    for name in order:
        for et, m in systems[name]["metrics"]["per_entity"].items():
            if et in SCORED_TYPES:
                gold_n[et] = max(gold_n.get(et, 0), m["tp"] + m["fn"])

    lines: list[str] = [
        "# Ocultar Benchmark Results",
        "",
        "Generated by `benchmarks/run_benchmarks.py`. Every number below comes from the run described in this section; re-run with `make bench`.",
        "",
        "## Environment and provenance",
        "",
        f"- **Date (UTC):** `{env['timestamp_utc']}`",
        f"- **Commit:** `{env['commit_sha']}` (branch `{env['branch']}`)",
        f"- **Hardware:** `{env['cpu']}` ({env['cpu_count']} vCPUs), CPU only",
        f"- **OS:** `{env['os']}`",
        f"- **Go:** `{env['go_version']}`",
        f"- **Python:** `{env['python_version']}`",
        f"- **Models:** Ocultar Tier 2 = `{env['models']['ocultar_tier2']}`, GLiNER = `{env['models']['gliner']}`, Presidio NLP = `{env['models']['presidio']}`",
        f"- **Packages (Presidio/GLiNER interpreter):** `{json.dumps(env['packages'])}`",
        f"- **Packages (Tier 2 sidecar interpreter):** `{json.dumps(env.get('packages_slm', {}))}`",
        f"- **Dataset:** {ds['total_records']} synthetic records, {ds['total_gold_entities']} gold entities, {ds['negative_docs']} negative (PII-free) docs, 5 categories.",
        "",
        "## Systems",
        "",
    ]
    lines += [f"- `{n}`: {SYSTEM_DESCRIPTIONS[n]}" for n in order]
    lines += [
        "",
        "## Scoring",
        "",
        "- A prediction matches a gold entity when it covers at least 50% of the gold span.",
        "- **Redaction F1** ignores labels: was the sensitive span masked at all? This is what matters for a redaction proxy.",
        "- **Typed F1** also requires the right entity type.",
        f"- Only these types have gold labels: {', '.join(sorted(SCORED_TYPES))}. Predictions of other types (e.g. URL, DATE) that don't overlap a gold entity are excluded for every system and shown as *Unscored*.",
        "- Peak RSS for systems with a sidecar is the Go process plus the Python sidecar.",
        "",
        "## Overall",
        "",
        "| System | Redaction P | Redaction R | Redaction F1 | Typed F1 | FPs on negative docs | Unscored | Latency p50 (ms) | Latency p95 (ms) | Peak RSS (MB) | Cold start (ms) |",
        "|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|",
    ]
    for name in order:
        s = systems[name]
        m = s["metrics"]
        red, typ = m["overall_redaction"], m["overall_typed"]
        lines.append(
            f"| `{name}` | {red['precision']:.3f} | {red['recall']:.3f} | **{red['f1']:.3f}** | "
            f"{typ['f1']:.3f} | {m['negative_false_positives']} | {m.get('unscored_predictions', 0)} | "
            f"{s['latency_p50_ms']:.2f} | {s['latency_p95_ms']:.2f} | "
            f"{s['peak_rss_mb']:.1f} | {s['cold_start_ms']:.1f} |"
        )

    lines += [
        "",
        f"## Per-entity typed F1 (cells marked † have fewer than {LOW_N} gold examples: treat as anecdotal)",
        "",
        "| Entity | n | " + " | ".join(f"`{n}`" for n in order) + " |",
        "|---|---:|" + "---:|" * len(order),
    ]
    for et in ["PERSON", "EMAIL", "PHONE", "SSN", "ADDRESS", "IBAN", "EU_ID", "CREDIT_CARD", "SECRET"]:
        n = gold_n.get(et, 0)
        mark = " †" if n < LOW_N else ""
        row = [f"**{et}**", str(n)]
        for name in order:
            m = systems[name]["metrics"]["per_entity"].get(et)
            row.append(f"{m['f1']:.2f}{mark}" if m else f"0.00{mark}")
        lines.append("| " + " | ".join(row) + " |")

    lines += [
        "",
        "## Per-category redaction F1",
        "",
        "| Category | " + " | ".join(f"`{n}`" for n in order) + " |",
        "|---|" + "---:|" * len(order),
    ]
    for cat in ["clean_english_prose", "obfuscated_chat", "eu_identifiers", "fr_es_text", "secrets_code_env"]:
        row = [f"`{cat}`"]
        for name in order:
            m = systems[name]["metrics"]["per_category_redaction"].get(cat)
            row.append(f"{m['f1']:.3f}" if m else "0.000")
        lines.append("| " + " | ".join(row) + " |")

    lines += [
        "",
        "## Streaming: added time-to-first-token through `apps/sombra`",
        "",
        f"{ttft['runs']} runs of `POST /v1/chat/completions` with `stream: true` against a local mock upstream that emits 10-byte SSE chunks, so tokens are split across chunk boundaries.",
        "",
        "| Metric | Direct (ms) | Through Sombra (ms) | Added (ms) |",
        "|---|---:|---:|---:|",
        f"| TTFT p50 | {ttft['direct_p50_ms']:.3f} | {ttft['proxied_p50_ms']:.3f} | **+{ttft['added_p50_ms']:.3f}** |",
        f"| TTFT p95 | {ttft['direct_p95_ms']:.3f} | {ttft['proxied_p95_ms']:.3f} | **+{ttft['added_p95_ms']:.3f}** |",
        "",
        f"Split tokens re-hydrated correctly in all runs: `{ttft['rehydrated_ok']}`. The mock upstream has no network latency, so this isolates Sombra's own overhead, including redaction of the prompt by the deterministic tiers (no Tier 2 sidecar in this measurement).",
        "",
        "## Caveats",
        "",
        f"- **Small corpus.** {ds['total_gold_entities']} gold entities in total. Differences of a few points in overall F1 are within noise; per-entity cells marked † are anecdotal.",
        "- **Synthetic, template-generated text** (`generate_dataset.py`). Real traffic is messier; treat these as relative, not absolute, numbers.",
        "- **Same-team corpus.** The corpus was written by the Ocultar team. Detection logic was not tuned against it, but an independent corpus would be a stronger test.",
        "- **CPU only, single machine, sequential requests.** No GPU and no concurrency; latency under load is not measured.",
        "- **Default configurations.** Presidio runs with default recognizers and English NLP only; adding custom recognizers or language packs would change its EU/FR/ES results.",
        "",
    ]
    return "\n".join(lines)


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--worker", choices=["presidio", "gliner"], default=None)
    parser.add_argument("--python-ml", default=sys.executable, help="Python interpreter with ML deps installed")
    parser.add_argument(
        "--python-slm",
        default=os.getenv("BENCH_SLM_PYTHON"),
        help="Python interpreter for the privacy-filter sidecar (transformers>=5.6); defaults to --python-ml",
    )
    args = parser.parse_args()

    if args.worker == "presidio":
        res = run_worker_presidio(str(DATASET_PATH))
        print("__BENCH_JSON__" + json.dumps(res))
        return 0
    if args.worker == "gliner":
        res = run_worker_gliner(str(DATASET_PATH))
        print("__BENCH_JSON__" + json.dumps(res))
        return 0

    python_slm = args.python_slm or args.python_ml

    # Ensure dataset exists
    subprocess.run([sys.executable, str(BENCH_DIR / "generate_dataset.py")], check=True)
    dataset = [json.loads(line) for line in DATASET_PATH.read_text(encoding="utf-8").splitlines() if line.strip()]

    RESULTS_DIR.mkdir(parents=True, exist_ok=True)
    tmp_dir = Path(tempfile.mkdtemp(prefix="ocultar-bench-"))
    try:
        refinery_bin = tmp_dir / "ocultar-refinery"
        print("1/7 Building Ocultar Refinery binary (CGO_ENABLED=1)...")
        build_env = os.environ.copy()
        build_env["CGO_ENABLED"] = "1"
        subprocess.run(
            ["go", "build", "-o", str(refinery_bin), "./services/refinery/cmd/"],
            cwd=str(REPO_ROOT),
            env=build_env,
            check=True,
        )

        systems: dict[str, Any] = {}

        print("2/7 Benchmarking ocultar-tier1 (deterministic Go tiers, SLM_ADAPTER=none)...")
        systems["ocultar-tier1"] = run_ocultar_refinery_bench(
            dataset=dataset,
            refinery_bin=refinery_bin,
            slm_adapter="none",
            slm_url=None,
            tmp_dir=tmp_dir,
        )

        print(f"3/7 Benchmarking ocultar-tier2-slm ({PRIVACY_FILTER_MODEL_ID}) and ocultar-combined...")
        slm_res, combined_res = run_slm_and_combined_bench(
            dataset=dataset,
            refinery_bin=refinery_bin,
            py_bin=python_slm,
            tmp_dir=tmp_dir,
        )
        systems["ocultar-tier2-slm"] = slm_res
        systems["ocultar-combined"] = combined_res

        print(f"4/7 Benchmarking ocultar-gliner (Go tiers + {GLINER_MODEL_ID} as the Tier 2 sidecar)...")
        _, gliner_combined = run_slm_and_combined_bench(
            dataset=dataset,
            refinery_bin=refinery_bin,
            py_bin=args.python_ml,
            tmp_dir=tmp_dir,
            script="serve_gliner.py",
            model_id=GLINER_MODEL_ID,
            extra_env={"GLINER_MODEL_ID": GLINER_MODEL_ID, "GLINER_LABELS": ",".join(GLINER_LABELS)},
        )
        systems["ocultar-gliner"] = gliner_combined

        print("5/7 Benchmarking presidio-default in isolated process...")
        systems["presidio-default"] = run_isolated_worker(args.python_ml, "presidio")

        print(f"6/7 Benchmarking gliner-pii ({GLINER_MODEL_ID}) in isolated process...")
        systems["gliner-pii"] = run_isolated_worker(args.python_ml, "gliner")

        print("7/7 Benchmarking apps/sombra streaming added TTFT...")
        ttft = run_ttft_bench()

        report = {
            "environment": collect_env_info(args.python_ml, python_slm),
            "dataset": {
                "path": "benchmarks/dataset.jsonl",
                "total_records": len(dataset),
                "total_gold_entities": sum(len(r["entities"]) for r in dataset),
                "negative_docs": sum(1 for r in dataset if not r["entities"]),
            },
            "systems": systems,
            "streaming_ttft": ttft,
        }

        json_path = RESULTS_DIR / "results.json"
        md_path = RESULTS_DIR / "RESULTS.md"
        json_path.write_text(json.dumps(report, indent=2), encoding="utf-8")
        md_path.write_text(render_markdown(report), encoding="utf-8")
        print(f"\nBenchmark complete!\n  JSON: {json_path}\n  Markdown: {md_path}")
        return 0
    finally:
        shutil.rmtree(tmp_dir, ignore_errors=True)


if __name__ == "__main__":
    raise SystemExit(main())
