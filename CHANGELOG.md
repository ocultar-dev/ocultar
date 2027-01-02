# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [1.17.0] - 2027-01-02

### Security
- **A crafted or unlucky message could crash the server**: Tier 1.5 reused text positions after changing the text. With several greetings, signatures or names in one message it redacted the wrong words, left the real name visible, wrote a token inside another token, or went out of range. In a JSON array of five or more items that last case stopped the whole process, not only the request. Tier 0 had the same mistake and could break up an email address.
- **Configured names were silently dropped**: a `dictionaries:` key in `configs/config.yaml` replaced the built-in, embedded `PROTECTED_ENTITY` (VULN-004) and `configs/names.json` dictionaries, although the log said they were loaded. Names listed only there were not redacted, in the refinery, the proxy and Sombra. `config.yaml` now adds to them, without duplicates. Startup logs one `dictionaries active` line after the merge, with counts only. Saving the configuration does not copy names from the other sources into `config.yaml`, and no longer removes `PROTECTED_ENTITY` terms that were listed there.
- **`/api/config/system` now requires `OCU_AUDITOR_TOKEN`**: anyone who could reach the refinery could read and change its concurrency and queue limits. It now uses the same Bearer auth as the other `/api/config` endpoints, except the read-only `/api/config/mapping`.
- **Invented statistics removed**: `GET /api/system/metrics` returned hardcoded or made-up values and is gone. `GET /api/vault/stats` no longer returns `vault_size` and `unique_entities`, which were not measured.

### Upgrade notes
- **`PROJECT_CODE` no longer matches three built-in project names**, and the address rule no longer matches one small place name. Add your own project names to `configs/names.json`.
- **Security contact**: report vulnerabilities to `edu@ocultar.dev`.
- **Built-in names are gone.** Earlier versions shipped a short built-in `PERSON_VIP` list and one real name in the embedded `PROTECTED_ENTITY` list. Both are removed; only a fictional placeholder remains. If you relied on a built-in term, add it to your own `configs/names.json` or to `dictionaries:` in `configs/config.yaml`.
- **`configs/names.json` is now yours and private.** The repository no longer tracks it. The sample names moved to `configs/names.json.sample` and are not loaded. If you edited the tracked file, keep a copy before you update, then put it back: Git now ignores it.
- **More names can be redacted than before.** If you have both a `dictionaries:` key and a `configs/names.json`, the names in `names.json` now take effect.

### Added
- **Names directly before an email address are redacted without Tier 2**: `Zoe Lindqvist <zoe@example.com>`, `Zoe Lindqvist (zoe@example.com)`. Team and department names are left alone.
- **Warning when Tier 2 is off**: the refinery and the proxy now warn at startup, and the docs explain, that most person names in free text are not redacted without Tier 2.

### Removed
- **Commercial license references**: deleted `COMMERCIAL_LICENSE.md` and every mention of a commercial or dual license (README badge and License FAQ, ROADMAP, website, `llms.txt`, MCP READMEs). Ocultar is licensed AGPLv3 only; there is no commercial license or paid tier.
- **Website ROI calculator**: removed the €24,900/year "OCULTAR Enterprise" license line; Ocultar's cost is now shown as local compute only.
- **Dashboard instructions**: the guides described a browser dashboard that is not part of this repository. They now cover the refinery API and CLI instead.
- **Unused `configs/automation_commands.json`**: nothing in this repository read it.

### Changed
- **MCP extensions 0.3.2**: `ocultar-claude-mcp`, `ocultar-goose-mcp` and `ocultar-mistral-mcp` re-released so their PyPI pages no longer mention a commercial license. No code changes.

### Fixed
- **Phone numbers left visible after everyday words**: words such as "standard", "note", "account" or "SEM" up to 600 bytes before a phone number stopped it from being redacted, even a valid one. Parts of names did the same ("rang" in "Rangel", "iban" in "Ibanez"). A clearly written number (`415-555-0311`, `06 12 34 56 78`, `+33 6 12 34 56 78`) is now redacted unless an identifier label such as `SIRET` or `Account number:` is directly before it. Less clear digit runs still go through the cautious check, which now matches whole words only.
- **Greetings and signatures**: a greeting no longer takes the first word of the next paragraph as a name (`Bonjour,` followed by `Intervention ...`). Names that end in an accented letter, or contain `œ`, a hyphen, an apostrophe or an inner capital, are redacted whole. Team and department names after a greeting are left alone.
- **Names after a title were restored twice**: `Dr Martin` came back from re-hydration as `Dr Martin Martin`, and a second doctor in the same text got the first one's name.
- **Proxy Docker image did not build**: `docker compose up --build` failed on a fresh clone because `apps/proxy/Dockerfile` copied a dashboard that is not in the repository, and did not copy the `pkg/gateway` module the proxy needs. The container also could not open its vault, because `/data` was not writable by its non-root user.
- **Setup guide metrics address**: the proxy serves Prometheus metrics on port `8081`, not `9090`.
- **CI/CD gate example always passed**: the setup guide claimed `--dry-run` exits non-zero when PII is found. It exits `0`, so the example now checks the reported count.
- **MCP extensions crash on install (0.3.1)**: `ocultar-claude-mcp`, `ocultar-goose-mcp` and `ocultar-mistral-mcp` 0.3.0 declared `mcp>=1.0.0` with no upper bound, so a fresh `pip install` pulled `mcp` 2.x and the servers crashed on startup (`AttributeError: 'Server' object has no attribute 'list_tools'`). 0.3.1 pins `mcp>=1.0.0,<2.0.0`.
- **MCP README quickstarts**: the Docker command now exports `OCU_AUDITOR_TOKEN` so it can be reused as `OCULTAR_AUDITOR_TOKEN` (previously generated inline and lost, making `reveal_tokens` unusable), and points at the Refinery on port `4141` rather than `docker compose up` (which starts `apps/proxy` on `8081`). Audit-log wording now matches the Refinery's plain-JSON `BasicFileLogger`.

## [1.16.0] - 2026-11-17

### Added
- **MCP extensions on PyPI**: `ocultar-claude-mcp`, `ocultar-goose-mcp` and `ocultar-mistral-mcp` are published to PyPI automatically via trusted publishing (`.github/workflows/mcp-publish.yml`, triggered by `mcp-v*.*.*` tags).
- **MCP Entity Registry tools**: `register_entity`, `list_entities`, `seed_entities` added to the Claude and Mistral MCP extensions (auditor-only, matching `reveal_tokens`'s existing gate).
- **MCP `sombra_query` tool**: added to all three MCP extensions (Claude, Goose, Mistral) — sends a prompt through the Sombra gateway for redact-route-rehydrate in one call. Requires `OCULTAR_SOMBRA_TOKEN`.

### Changed
- **Relicensed from Apache 2.0 to AGPLv3** (2026-06-28). Releases up to and including v1.15.0 remain under Apache 2.0.
- **Go toolchain raised to 1.26** across the workspace (`go.work` → `go 1.26.11`, all 7 modules → `go 1.26.0`, Dockerfiles → `golang:1.26-bookworm`). Required by `golang.org/x/crypto` v0.59.0, `google.golang.org/grpc` v1.85.0 and `prometheus/client_golang` v1.25.0, which Dependabot had been bumping per-module without updating `go.work`, breaking CI on every Go dependency PR.
- **Dependency bumps (consolidated)**: `golang.org/x/crypto` 0.55.0 → 0.59.0, `google.golang.org/grpc` 1.83.2 → 1.85.0, `github.com/prometheus/client_golang` 1.24.1 → 1.25.0 in `apps/proxy`, `apps/sombra`, `services/refinery`; `github.com/klauspost/compress` pinned to v1.20.2 (fixes GO-2026-6865, pulled in transitively at v1.20.1 by the Prometheus bump).
- **MCP Mistral extension default `OCULTAR_URL`**: changed from `http://localhost:8080` to `http://localhost:4141` to match the Claude and Goose extensions and this repo's standardized Refinery port. Existing 0.2.0 users relying on the old default will need to set `OCULTAR_URL` explicitly (or upgrade the Refinery's own `--serve` port to match) after upgrading.

### Fixed
- **Entity Registry tokens were never rehydrated**: `RehydrateString`'s token regex and Sombra's streaming `completeToken`/`incompleteToken` boundary regexes only matched the 16-hex-char hash form, so `[TYPE_N]` tokens (e.g. `[PERSON_1]`) reached authorized callers raw instead of resolving to the canonical name, in both buffered responses (Proxy, Sombra) and Sombra streaming.
- **Contextual Shield tagged pronouns as PERSON**: a blanket `(?i)` on `greetingRegex`, `nameIntroRegex` and `nameInSentenceRegex` also case-folded the capitalised-first-letter check, so "call me at …" tokenized "me" as a name. Case-insensitivity is now scoped to the trigger words only.
- **Phone Tier-B over-masking on multi-row score tables**: `phone_parser.go`'s `nonPhoneContextRe` lookback window was only 120 bytes — long enough to reach a table's header context from row 1, not from row 2 onward, so later rows in a French clinical/financial table were misread as phone numbers. Added a same-line `%`/`≤`/`≥`/`<`/`>` suffix guard (no lookback needed) and widened the window to 600 bytes (`phoneContextWindowBytes`). Verified against a real multi-row WISC-V score table; a genuine phone number 2500+ bytes past a guard keyword is still correctly detected.
- **`BIC` entity had zero validation**: the pattern matched any 8-letter all-caps run (`Validator: ValNone`) with no real-world signal, misclassifying ordinary text (e.g. an all-caps section header split at a non-ASCII character) as a bank BIC/SWIFT code. Context-gated the pattern on a nearby `bic`/`swift` label, mirroring the existing context-gated `IBAN` entry, and added `IsBICCountryValid` (ISO 3166-1 alpha-2 check on chars 5-6) as defense-in-depth.
- **Structural "greedy neighborhood" name expansion swallowed adjacent text**: `tier3_structural.go`'s entity-expansion heuristic absorbed any capitalized word immediately after a detected name/entity token, with `strings.Fields` treating newlines as plain whitespace. This ate structural labels sitting on the same line as a name (e.g. "Marta Sampleton Date" → the label "Date" disappeared) and merged entities across blank-line paragraph breaks into the next section's first capitalized word (e.g. a name in a page footer swallowing "Copyright" from the boilerplate two lines down). Fixed with a label-blocklist guard (reusing `isBlockedSLMLabel` from the Tier 2 AI-NER path) plus a hard stop at any newline in the expansion gap.
- **Docs sidebar dead links**: removed the "Secret Management" entry (pointed to `content/SECRETS.md`, never created) and swapped the "Training Program" entry (pointed to `content/reference/TRAINING_PROGRAM.md`, also never created) for the existing but previously unlinked `reference/ONBOARDING_GUIDE.md`.
- **Documentation factual audit**: corrected wrong ports, stale 8-char token-format references, deprecated env var names (`TIER2_ENGINE`, `SLM_ENGINE`, `PRIVACY_FILTER_URL`), a fictional `configs/sombra.yaml`/separate-repo Sombra setup, a pre-`go.work` module layout in the dev/setup/release guides, wrong HTTP status codes, a missing Tier 2.5 pipeline row, and leftover enterprise/community-split language across `SOMBRA_GUIDE.md`, `CONNECTORS_GUIDE.md`, `DEVELOPER_GUIDE.md`, `SETUP_GUIDE.md`, `RELEASE_GUIDE.md`, `ENTERPRISE_SETUP_GUIDE.md`, `refinery_proxy_setup.md`, `VAULT_GUIDE.md`, `API_REFERENCE.md`, `PII_DETECTION.md`, `FAQ.md`, `PRODUCT_CONTEXT.md`, `GDPR_PRIVACY_BY_DESIGN.md`, `GDPR_FRENCH_FINANCE.md`, `SECURITY_MODEL.md`, `zero-egress-supply-chain.md`, `privacy_filter_eval.md`, and `skills_summary.md`.
- **`.gitignore` audit log coverage**: `audit.log*` only matched the proxy's default audit-log basename, missing Sombra's hardcoded `sombra_audit.log` and its rotated `*.archived` segments. Widened to `*audit.log*` so a careless `git add -A` can't commit a hash-chained compliance log to the repo.
- **MCP extension license metadata**: all three MCP packages (`ocultar-claude-mcp`, `ocultar-goose-mcp`, `ocultar-mistral-mcp`) were still declaring `Apache-2.0` after the repo-wide relicense to AGPLv3 on 2026-06-28 — corrected to `AGPL-3.0-only` across `pyproject.toml`, `manifest.json`/`extension.yaml`, and README files. `extensions/{claude,mistral}/manifest.json` also still pointed at the old `Edu963/ocultar` personal fork — corrected to `ocultar-dev/ocultar`.
- **MCP Goose extension error hint**: the connection-error remediation message referenced the personal Docker registry namespace `ghcr.io/edu963/ocultar` — corrected to `ghcr.io/ocultar-dev/ocultar`.

### Security
- **Go stdlib CVEs closed** via toolchain bumps 1.25.11 → 1.25.12 (GO-2026-5856, crypto/tls ECH privacy leak) → 1.25.13 (GO-2026-6218 net/url, GO-2026-6091 html/template, GO-2026-6090 crypto/tls, GO-2026-6089 net/http, GO-2026-6088 encoding/xml, GO-2026-5972 encoding/asn1) → 1.26.11.
- **`klauspost/compress` GO-2026-6865** fixed by pinning v1.20.2 (see Changed).

## [1.15.0] - 2026-06-26

### Added
- **HMAC-SHA256 Tokenization**: Upgraded deterministic tokens from 8 to 16 characters for enhanced security.
- **File Processing API**: New `/api/refine/file` endpoint for bulk data masking.
- **Vault Management**: New `/api/vault/delete` and `/api/vault/migrate` endpoints.
- **GDPR Data Retention Loop**: Implemented 90-day TTL for sensitive data.
- **Decompression Bomb Protection**: Added safeguards for OOXML/docx file processing.
- **Structured Logging**: Migrated to `log/slog` for unified structured logs.
- **Unified Gateway Logic**: Consolidated gateway logic across Proxy and Sombra.
- **Degraded NER Opt-out**: Introduced `OCU_SOMBRA_ALLOW_DEGRADED_NER` fail-closed configuration.
- **MCP Extensions**: Updated Claude, Goose, and Mistral MCP extensions to `v0.2.0` with 16-char token compatibility.

## [1.14.0] - 2026-06-09 — Initial public release

### Added
- **Tier 1 — Deterministic Refinery**: High-speed regex and heuristic detection pipeline covering 63 PII/PHI entity types across 12 categories.
- **Tier 2 — Contextual AI (SLM)**: Model-agnostic SLM adapter (Qwen / OpenAI-compatible) expanding coverage to 114/117 entity types with regulatory-grade accuracy.
- **Zero-Egress Proxy (Sombra)**: Transparent reverse proxy for OpenAI-compatible APIs with fail-closed enforcement — raw prompts are never forwarded if masking fails.
- **Sovereign Vault**: Encrypted local storage (DuckDB) with AES-256-GCM + HKDF-SHA256 key derivation for secure PII tokenization and audit replay.
- **Ed25519 Immutable Audit Log**: SHA-256 hash-chained, Ed25519-signed audit trail for verifiable compliance.
- **Base64 / JWT Evasion Shield**: Recursive decode-and-rescan loop to detect PII obfuscated via encoding.
- **Regulatory Framework Coverage**: Minimum detection thresholds met for HIPAA, GDPR, CCPA, PCI-DSS, SOX, FERPA, BIPA, and NYDFS.
- **Identity-Aware Auditing**: JWT header extraction for actor attribution in audit logs.
- **Claude & Goose MCP Extensions**: Native extensions for Claude Desktop and Goose AI IDE.
- **Shield Manager Dashboard**: React-based UI for live redaction testing and system monitoring.

---
[1.17.0]: https://github.com/ocultar-dev/ocultar/releases/tag/v1.17.0
[1.16.0]: https://github.com/ocultar-dev/ocultar/releases/tag/v1.16.0
[1.15.0]: https://github.com/ocultar-dev/ocultar/releases/tag/v1.15.0
[1.14.0]: https://github.com/ocultar-dev/ocultar/releases/tag/v1.14.0
