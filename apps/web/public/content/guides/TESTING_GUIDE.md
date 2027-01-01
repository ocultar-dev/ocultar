# OCULTAR Testing Guide

This guide helps you test OCULTAR in both modes: the refinery API and the HTTP proxy. You only need to paste commands into a terminal.

---

## Part 1: Refinery API Test

The refinery runs the full detection pipeline (Tiers 0–2, including local AI NER when the SLM sidecar is active).

### Step 1 — Start the refinery

```bash
# If running from a release binary/archive:
./ocultar --serve 4141

# If running from source:
go run ./services/refinery/cmd/main.go --serve 4141
```

### Step 2 — Save test data

Save this as `sample.txt`:

```text
From: sarah.connor@cyberdyne.systems
To: john.smith@resistance.org

Hello John,

Please contact me at +1 (555) 019-8372 or my FR line: 06 12 34 56 78.
My current IP is 192.168.1.45.
Please wire funds to: IBAN DE89370400440532013000.
Our office is at 14 Rue de Rivoli, 75001 Paris.

Regards,
Sarah Connor
```

### Step 3 — Run and verify

```bash
curl -s http://localhost:4141/api/refine --data-binary @sample.txt
```

In the reply's `refined` field, all of the above should be replaced with tokens like `[EMAIL_...]`, `[PHONE_...]`, `[IP_ADDRESS_...]`, `[IBAN_...]`, `[ADDRESS_...]` and `[PERSON_...]`.

---

## Part 2: Structured Data and Audit Log

This test sends JSON records and checks the audit log. Names inside JSON fields need Tier 2 AI NER, so run the SLM sidecar and set `SLM_SIDECAR_URL` to have them detected.

### Step 1 — Save test records

With the refinery from Part 1 still running, save this as `records.json`:

```json
[
  {
    "patient_name": "Maria Garcia Rodriguez",
    "contact_email": "m.garcia@gmail.com",
    "home_address": "123 Calle Principal, Madrid",
    "medical_diagnosis": "Mild hypertension, new prescription required.",
    "passport_id": "ES123456789"
  },
  {
    "employee_name": "James Rutherford",
    "work_phone": "+44 20 7946 0958",
    "corporate_card": "4111 1111 1111 1111",
    "notes": "James visited the London office on Tuesday."
  }
]
```

### Step 2 — Run and verify

```bash
curl -s http://localhost:4141/api/refine --data-binary @records.json
```

The reply contains the redacted records in `refined`, and in `report` one entry per detection plus the `total_pii_count`. Expect at least the email, phone and card number to be tokenized without Tier 2.

### Step 3 — Check the audit log

```bash
tail -f audit.log
```

You should see structured JSON entries like:
```json
{"action":"vaulted","compliance_mapping":"GDPR","result":"[EMAIL_3a9f2b01c4e6f810]","timestamp":"2026-03-01T18:00:00Z","user":"127.0.0.1:54452"}
```

---

## Part 3: Proxy Mode Test

The proxy sits transparently in front of any upstream API (e.g. OpenAI).

### Step 1 — Start the proxy cluster

```bash
docker compose -f docker-compose.proxy.yml up -d
```

### Step 2 — Run the automated smoke test

```bash
bash tools/scripts/scripts/smoke_test.sh
```

Expected output:
```
[+] Proxy is healthy!
[*] Running smoke test with leaky payload...
[+] SUCCESS: PII successfully intercepted and redacted!
```

### Step 3 — Manual test with curl

```bash
curl -s -X POST http://localhost:8081/v1/chat/completions \
  -H "Content-Type: application/json" \
  -d '{
    "model": "gpt-4o",
    "messages": [{"role": "user", "content": "Email me at leaky@example.com"}]
  }'
```

Inspect the upstream target's received payload — `leaky@example.com` should appear as `[EMAIL_XXXXXXXX]`.

---

## Part 4: CLI Dry-Run (Quick Sanity Check)

```bash
# Scan a file without writing to the vault:
./ocultar --dry-run < raw_emails.json

# Scan and print a JSON PII report:
./ocultar --report < raw_emails.json
```

The `--report` flag outputs a JSON summary of all PII types detected, useful for CI/CD gates.
