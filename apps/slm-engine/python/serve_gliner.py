"""GLiNER Tier 2 sidecar for Ocultar.

Exposes the same contract as serve_privacy_filter.py, so the Refinery uses it
unchanged (SLM_ADAPTER=privacy-filter, SLM_SIDECAR_URL=http://127.0.0.1:<PORT>):

  POST /scan   {"text": "..."} -> {"PERSON": ["Jane Roe"], "EMAIL": [...], ...}
  GET  /health -> 200 {"status": "ok", "model": ..., "labels": [...]}

GLiNER is zero-shot: the entity labels it looks for are plain-language strings,
configurable with GLINER_LABELS (comma-separated). Each one is mapped to an
Ocultar entity type below; unknown labels are upper-cased.

Environment:
  GLINER_MODEL_ID   Hugging Face model ID (default urchade/gliner_multi_pii-v1, Apache-2.0)
  GLINER_LABELS     comma-separated label list (default: DEFAULT_LABELS)
  GLINER_THRESHOLD  confidence threshold (default 0.5)
  PORT              listen port (default 8086)
  HOST              bind address (default 127.0.0.1; this process receives raw,
                    un-redacted text, so only widen it, e.g. 0.0.0.0 in a
                    container, on a trusted network)

Requires: pip install gliner fastapi uvicorn
"""

import os

import uvicorn
from fastapi import FastAPI, HTTPException
from gliner import GLiNER
from pydantic import BaseModel

MODEL_ID = os.getenv("GLINER_MODEL_ID", "urchade/gliner_multi_pii-v1")
THRESHOLD = float(os.getenv("GLINER_THRESHOLD", "0.5"))

# GLiNER label -> Ocultar entity type.
LABEL_MAP = {
    "person": "PERSON",
    "email address": "EMAIL",
    "phone number": "PHONE",
    "social security number": "SSN",
    "street address": "ADDRESS",
    "iban": "IBAN",
    "credit card number": "CREDIT_CARD",
    "tax identification number": "NATIONAL_ID",
    "identity card number": "NATIONAL_ID",
    "passport number": "PASSPORT",
    "organization": "ORGANIZATION",
    "password": "CREDENTIAL",
    "api key": "SECRET",
}
DEFAULT_LABELS = [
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
_env_labels = os.getenv("GLINER_LABELS", "")
LABELS = [l.strip() for l in _env_labels.split(",") if l.strip()] or DEFAULT_LABELS

print(f"Loading GLiNER model {MODEL_ID} (labels: {LABELS})...")
model = GLiNER.from_pretrained(MODEL_ID)
model.predict_entities("warmup", LABELS, threshold=THRESHOLD)

app = FastAPI()


class ScanRequest(BaseModel):
    text: str


def _ocultar_type(label: str) -> str:
    return LABEL_MAP.get(label.lower(), label.upper().replace(" ", "_"))


@app.post("/scan")
async def scan(request: ScanRequest):
    if not request.text:
        return {}
    try:
        entities = model.predict_entities(request.text, LABELS, threshold=THRESHOLD)
    except Exception as e:  # surface as 5xx so the Refinery sees a scan failure, never an empty result
        raise HTTPException(status_code=500, detail=str(e))
    result: dict[str, list[str]] = {}
    for e in entities:
        values = result.setdefault(_ocultar_type(e["label"]), [])
        if e["text"] not in values:
            values.append(e["text"])
    return result


@app.get("/health")
async def health():
    return {"status": "ok", "model": MODEL_ID, "labels": LABELS}


if __name__ == "__main__":
    uvicorn.run(app, host=os.getenv("HOST", "127.0.0.1"), port=int(os.getenv("PORT", 8086)))
