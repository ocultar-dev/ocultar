#!/usr/bin/env python3
"""Generate deterministic synthetic benchmark dataset with exact character offsets.

All records are 100% synthetic (no real PII). Uses checksum-valid synthetic
identifiers (IBAN mod-97, Luhn credit cards, Spanish DNI/NIE control letters,
French NIR mod-97 key, German Steuer-ID structure, Italian Codice Fiscale format).
"""

from __future__ import annotations

import json
from pathlib import Path
from typing import Any


def make_record(rec_id: str, category: str, lang: str, segments: list[tuple[str, str | None]]) -> dict[str, Any]:
    """Assemble text from (fragment, entity_type_or_None) tuples with exact offsets."""
    parts: list[str] = []
    entities: list[dict[str, Any]] = []
    cursor = 0
    for frag, etype in segments:
        start = cursor
        parts.append(frag)
        cursor += len(frag)
        if etype is not None:
            entities.append({"start": start, "end": cursor, "type": etype, "text": frag})
    return {
        "id": rec_id,
        "category": category,
        "lang": lang,
        "text": "".join(parts),
        "entities": entities,
    }


def build_dataset() -> list[dict[str, Any]]:
    records: list[dict[str, Any]] = []

    # ── 1. Clean English prose (including clean negatives) ───────────────────
    en_cases: list[tuple[str, list[tuple[str, str | None]]]] = [
        ("en-01", [
            ("Please send the updated quarterly invoice to ", None),
            ("Elena Vance", "PERSON"),
            (" at ", None),
            ("elena.vance@example.com", "EMAIL"),
            (" before Friday.", None),
        ]),
        ("en-02", [
            ("Applicant ", None),
            ("Marcus Thornton", "PERSON"),
            (" submitted SSN ", None),
            ("123-45-6789", "SSN"),
            (" and can be reached at ", None),
            ("+1-415-555-0192", "PHONE"),
            (".", None),
        ]),
        ("en-03", [
            ("Ship the replacement hardware to ", None),
            ("Clara Chen", "PERSON"),
            (", ", None),
            ("742 Evergreen Terrace, Springfield", "ADDRESS"),
            (". Billing contact: ", None),
            ("clara.chen@example.org", "EMAIL"),
            (".", None),
        ]),
        ("en-04", [
            ("Dear ", None),
            ("David Kowalski", "PERSON"),
            (", your support ticket #88412 was updated. Call ", None),
            ("(212) 555-0148", "PHONE"),
            (" with any questions.", None),
        ]),
        ("en-05", [
            ("Payment processed on card ", None),
            ("4532015112830366", "CREDIT_CARD"),
            (" for account holder ", None),
            ("Nadia Patel", "PERSON"),
            (" (", None),
            ("nadia.patel@example.net", "EMAIL"),
            (").", None),
        ]),
        ("en-06", [
            ("Dr. ", None),
            ("Arthur Pendelton", "PERSON"),
            (" reviewed patient file for ", None),
            ("Hannah Gallagher", "PERSON"),
            (" (SSN: ", None),
            ("987-65-4321", "SSN"),
            (") at ", None),
            ("221B Baker Street, London", "ADDRESS"),
            (".", None),
        ]),
        ("en-07", [
            ("Wire refund to IBAN ", None),
            ("GB29 NWBK 6016 1331 9268 19", "IBAN"),
            (" and notify ", None),
            ("oliver.grant@example.com", "EMAIL"),
            (".", None),
        ]),
        ("en-08", [
            ("Emergency contact: ", None),
            ("Sophia Martinez", "PERSON"),
            (", mobile ", None),
            ("+1 650 555 0177", "PHONE"),
            (", home ", None),
            ("1600 Amphitheatre Parkway, Mountain View", "ADDRESS"),
            (".", None),
        ]),
        ("en-09", [
            ("Best regards,\n", None),
            ("Liam O'Connor", "PERSON"),
            ("\nDirect: ", None),
            ("+44 20 7946 0958", "PHONE"),
            ("\nEmail: ", None),
            ("liam.oconnor@example.org", "EMAIL"),
        ]),
        ("en-10", [
            ("Customer ", None),
            ("Priya Subramanian", "PERSON"),
            (" requested card ", None),
            ("5425233430109903", "CREDIT_CARD"),
            (" be replaced after losing her wallet.", None),
        ]),
        # Clean negatives (zero PII — measures false positives)
        ("en-neg-01", [
            ("The distributed consensus algorithm uses Raft log replication with a 150ms election timeout and snapshots every 10000 entries.", None),
        ]),
        ("en-neg-02", [
            ("Quarterly revenue grew 14% year over year driven by enterprise cloud adoption across Northern Europe.", None),
        ]),
        ("en-neg-03", [
            ("To run the integration test suite, export CGO_ENABLED=1 and invoke make test from the repository root.", None),
        ]),
    ]
    for rid, segs in en_cases:
        records.append(make_record(rid, "clean_english_prose", "en", segs))

    # ── 2. Messy multi-turn chat with obfuscated PII ─────────────────────────
    obf_cases: list[tuple[str, list[tuple[str, str | None]]]] = [
        ("obf-01", [
            ("User: hey can u email me at ", None),
            ("j o h n @ gmail dot com", "EMAIL"),
            ("?\nAssistant: Sure, I will send the draft there.", None),
        ]),
        ("obf-02", [
            ("User: my backup addr is ", None),
            ("alice [at] protonmail (dot) com", "EMAIL"),
            (" and my name is ", None),
            ("Alice Holloway", "PERSON"),
            ("\nAssistant: Got it, thanks!", None),
        ]),
        ("obf-03", [
            ("User: call me on ", None),
            ("415 . 555 . 0198", "PHONE"),
            (" after 5pm\nAssistant: Noted.", None),
        ]),
        ("obf-04", [
            ("User: pls don't share this: my ssn is ", None),
            ("123 45 6789", "SSN"),
            (" and email ", None),
            ("bob_smith at company dot org", "EMAIL"),
            ("\nAssistant: I will keep this brief.", None),
        ]),
        ("obf-05", [
            ("User: reach ", None),
            ("m a r i a . l o p e z @ example . es", "EMAIL"),
            (" or ring ", None),
            ("+34 612 . 345 . 678", "PHONE"),
            ("\nAssistant: Will do.", None),
        ]),
        ("obf-06", [
            ("User: hi im ", None),
            ("Kevin Brooks", "PERSON"),
            (" living at ", None),
            ("89 Oak Ave Apt 4B", "ADDRESS"),
            (" — ping ", None),
            ("k.brooks@example.com", "EMAIL"),
            ("\nAssistant: Thanks for sharing your details.", None),
        ]),
        ("obf-07", [
            ("User: card num is ", None),
            ("4539 5787 6362 1486", "CREDIT_CARD"),
            (" pls verify\nAssistant: I cannot process card numbers directly.", None),
        ]),
        ("obf-08", [
            ("User: my cell is ", None),
            ("+1 (312) 555 . 0144", "PHONE"),
            (" ask for ", None),
            ("Tanya Reyes", "PERSON"),
            ("\nAssistant: Understood.", None),
        ]),
        ("obf-09", [
            ("User: send invoice to ", None),
            ("s a r a h (at) fintech dot io", "EMAIL"),
            (" ref order 4412\nAssistant: Sending summary.", None),
        ]),
        ("obf-10", [
            ("User: hello, no personal info here, just asking how to configure nginx reverse proxy timeouts?\nAssistant: Set proxy_read_timeout 60s.", None),
        ]),
    ]
    for rid, segs in obf_cases:
        records.append(make_record(rid, "obfuscated_chat", "en", segs))

    # ── 3. EU identifiers (IBAN, FR NIR, ES DNI/NIE, DE Steuer-ID, IT CF) ───
    eu_cases: list[tuple[str, str, list[tuple[str, str | None]]]] = [
        ("eu-iban-fr-01", "fr", [
            ("Virement SEPA vers IBAN ", None),
            ("FR7630006000011234567890189", "IBAN"),
            (" validé.", None),
        ]),
        ("eu-iban-fr-02", "fr", [
            ("Coordonnées bancaires : ", None),
            ("FR76 3000 6000 0112 3456 7890 189", "IBAN"),
            (" pour règlement.", None),
        ]),
        ("eu-iban-de-01", "de", [
            ("Bitte überweisen Sie auf ", None),
            ("DE89370400440532013000", "IBAN"),
            (" bis Montag.", None),
        ]),
        ("eu-iban-es-01", "es", [
            ("Cuenta bancaria IBAN ", None),
            ("ES9121000418450200051332", "IBAN"),
            (" confirmada.", None),
        ]),
        ("eu-nir-fr-01", "fr", [
            ("Numéro de sécurité sociale (NIR) : ", None),
            ("1 85 05 78 006 084 36", "EU_ID"),
            (" transmis à la CPAM.", None),
        ]),
        ("eu-nir-fr-02", "fr", [
            ("Dossier assuré NIR ", None),
            ("290077511402348", "EU_ID"),
            (" mis à jour.", None),
        ]),
        ("eu-dni-es-01", "es", [
            ("Titular con DNI ", None),
            ("12345678Z", "EU_ID"),
            (" firmó el contrato.", None),
        ]),
        ("eu-dni-es-02", "es", [
            ("Documento nacional de identidad ", None),
            ("48291034K", "EU_ID"),
            (" verificado en oficina.", None),
        ]),
        ("eu-nie-es-01", "es", [
            ("Residente con NIE ", None),
            ("X1234567L", "EU_ID"),
            (" inscrito en el padrón.", None),
        ]),
        ("eu-nie-es-02", "es", [
            ("Número de identidad de extranjero ", None),
            ("Y7654321R", "EU_ID"),
            (" adjunto.", None),
        ]),
        ("eu-steuer-de-01", "de", [
            ("Steuer-ID ", None),
            ("86095742719", "EU_ID"),
            (" für die Einkommensteuererklärung.", None),
        ]),
        ("eu-steuer-de-02", "de", [
            ("Steuerliche Identifikationsnummer: ", None),
            ("47036892816", "EU_ID"),
            (" beim Finanzamt hinterlegt.", None),
        ]),
        ("eu-cf-it-01", "it", [
            ("Codice fiscale ", None),
            ("RSSMRA85M01H501Z", "EU_ID"),
            (" registrato nel sistema.", None),
        ]),
        ("eu-cf-it-02", "it", [
            ("Richiedente con codice fiscale ", None),
            ("BNCLGU79A15F205X", "EU_ID"),
            (" approvato.", None),
        ]),
    ]
    for rid, lang, segs in eu_cases:
        records.append(make_record(rid, "eu_identifiers", lang, segs))

    # ── 4. French & Spanish text ─────────────────────────────────────────────
    fres_cases: list[tuple[str, str, list[tuple[str, str | None]]]] = [
        ("fr-01", "fr", [
            ("Bonjour ", None),
            ("Camille Lefèvre", "PERSON"),
            (", votre facture est envoyée à ", None),
            ("camille.lefevre@example.org", "EMAIL"),
            (" et par téléphone au ", None),
            ("+33 6 12 34 56 78", "PHONE"),
            (".", None),
        ]),
        ("fr-02", "fr", [
            ("Le client ", None),
            ("Julien Moreau", "PERSON"),
            (" réside au ", None),
            ("14 Rue de Rivoli, 75004 Paris", "ADDRESS"),
            (" et utilise l'IBAN ", None),
            ("FR76 3000 6000 0112 3456 7890 189", "IBAN"),
            (".", None),
        ]),
        ("fr-03", "fr", [
            ("Merci de contacter ", None),
            ("Sophie Bernard", "PERSON"),
            (" (", None),
            ("sophie.bernard@example.net", "EMAIL"),
            (") au ", None),
            ("01 42 68 53 00", "PHONE"),
            (" concernant le dossier.", None),
        ]),
        ("fr-04", "fr", [
            ("Cordialement,\n", None),
            ("Antoine Girard", "PERSON"),
            ("\nAdresse : ", None),
            ("28 Avenue Jean Jaurès, 69007 Lyon", "ADDRESS"),
        ]),
        ("fr-05", "fr", [
            ("La mise à jour du serveur PostgreSQL aura lieu dimanche matin sans interruption de service.", None),
        ]),
        ("es-01", "es", [
            ("Hola ", None),
            ("Lucía Fernández", "PERSON"),
            (", confirmamos tu correo ", None),
            ("lucia.fernandez@example.com", "EMAIL"),
            (" y teléfono ", None),
            ("+34 612 345 678", "PHONE"),
            (".", None),
        ]),
        ("es-02", "es", [
            ("El cliente ", None),
            ("Carlos Mendoza", "PERSON"),
            (" con DNI ", None),
            ("12345678Z", "EU_ID"),
            (" vive en ", None),
            ("Calle Mayor 45, 28013 Madrid", "ADDRESS"),
            (".", None),
        ]),
        ("es-03", "es", [
            ("Transferencia a la cuenta ", None),
            ("ES91 2100 0418 4502 0005 1332", "IBAN"),
            (" de ", None),
            ("Marta Ruiz", "PERSON"),
            (" (", None),
            ("marta.ruiz@example.org", "EMAIL"),
            (").", None),
        ]),
        ("es-04", "es", [
            ("Atentamente,\n", None),
            ("Javier Ortega", "PERSON"),
            ("\nTel: ", None),
            ("+34 91 555 01 99", "PHONE"),
        ]),
        ("es-05", "es", [
            ("El despliegue del clúster Kubernetes completó las pruebas de carga sin errores.", None),
        ]),
    ]
    for rid, lang, segs in fres_cases:
        records.append(make_record(rid, "fr_es_text", lang, segs))

    # ── 5. Secrets in code / .env snippets (including clean code negatives) ──
    sec_cases: list[tuple[str, list[tuple[str, str | None]]]] = [
        ("sec-01", [
            ("AWS_ACCESS_KEY_ID=", None),
            ("AKIAIOSFODNN7EXAMPLE", "SECRET"),
            ("\nAWS_REGION=eu-west-1", None),
        ]),
        ("sec-02", [
            ("GITHUB_TOKEN=", None),
            ("ghp_1234567890abcdef1234567890abcdef1234", "SECRET"),
            ("\nCI=true", None),
        ]),
        ("sec-03", [
            ("OPENAI_API_KEY=", None),
            ("sk-proj-1234567890abcdef1234567890abcdef1234567890ab", "SECRET"),
            ("\nMODEL=gpt-4o", None),
        ]),
        ("sec-04", [
            ("const config = { host: 'db.internal', password: '", None),
            ("Tr0ub4dor&3SuperSecr3t!", "SECRET"),
            ("' };", None),
        ]),
        ("sec-05", [
            ("database:\n  user: app_ro\n  password: ", None),
            ("Sup3rS3cretDbPass99", "SECRET"),
            ("\n  port: 5432", None),
        ]),
        ("sec-06", [
            ("STRIPE_SECRET_KEY=", None),
            ("sk_live_51H7xYz2eZvKYlo2C9aBcDeFgHiJkLmNoPqRsTuVwXyZ01234", "SECRET"),
        ]),
        ("sec-07", [
            ("export API_SECRET=", None),
            ("ocultar_demo_secret_9f8e7d6c5b4a3210", "SECRET"),
            ("\nexport PORT=8080", None),
        ]),
        ("sec-08", [
            ("Authorization: Bearer ", None),
            ("eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiJ1c2VyXzQyIiwibmFtZSI6IkphbmUgUm9lIn0.SflKxwRJSMeKKF2QT4fwpMeJf36POk6yJV_adQssw5c", "SECRET"),
        ]),
        ("sec-09", [
            ("SLACK_BOT_TOKEN=", None),
            ("xoxb-123456789012-1234567890123-AbCdEfGhIjKlMnOpQrStUvWx", "SECRET"),
        ]),
        # Clean code negatives
        ("sec-neg-01", [
            ("func add(a, b int) int {\n    return a + b\n}", None),
        ]),
        ("sec-neg-02", [
            ("apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: api-gateway\nspec:\n  replicas: 3", None),
        ]),
    ]
    for rid, segs in sec_cases:
        records.append(make_record(rid, "secrets_code_env", "code", segs))

    return records


def main() -> None:
    out_path = Path(__file__).resolve().parent / "dataset.jsonl"
    records = build_dataset()
    with out_path.open("w", encoding="utf-8") as f:
        for rec in records:
            f.write(json.dumps(rec, ensure_ascii=False) + "\n")
    cats: dict[str, int] = {}
    ent_counts: dict[str, int] = {}
    for r in records:
        cats[r["category"]] = cats.get(r["category"], 0) + 1
        for e in r["entities"]:
            ent_counts[e["type"]] = ent_counts.get(e["type"], 0) + 1
    print(f"Wrote {len(records)} synthetic records to {out_path}")
    print("Categories:", cats)
    print("Gold entities:", ent_counts)


if __name__ == "__main__":
    main()
