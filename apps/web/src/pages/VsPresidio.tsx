import { Link } from "react-router-dom";
import { ContentLayout } from "@/components/site/ContentLayout";
import { CodeBlock } from "@/components/site/CodeBlock";
import { RepoCTA } from "@/components/site/RepoCTA";
import { useSeo } from "@/hooks/useSeo";

const COMPARISON_ROWS = [
  {
    dimension: "Primary role",
    ocultar:
      "PII proxy, encrypted vault, deterministic tokenization, re-hydration, and audit layer around your detector",
    presidio:
      "PII detection and anonymization framework (Python library + Flask microservices)",
  },
  {
    dimension: "Detection",
    ocultar:
      "Built-in deterministic Go shields (Base64, dictionary, entity registry, regex/checksums, libphonenumber, address/greeting heuristics) + pluggable Tier 2 HTTP/SLM sidecar (POST /scan)",
    presidio:
      "Mature Python recognizer registry: regex + checksums + spaCy / Transformers / Stanza NER, extensively battle-tested across languages",
  },
  {
    dimension: "Reversible masking",
    ocultar:
      "Built-in deterministic HMAC-SHA256 tokens ([EMAIL_9c8f7a1b2d3e4f50]) and Entity Registry ([PERSON_1]) backed by AES-256-GCM vault (DuckDB or PostgreSQL) + auditor-gated /api/reveal",
    presidio:
      "Operators replace, mask, redact, hash or encrypt. The encrypt operator is reversible with DeanonymizeEngine if you keep the key and each call's results; there is no shared token vault or deterministic cross-call token",
  },
  {
    dimension: "Streaming re-hydration",
    ocultar:
      "By binary: apps/sombra streams OpenAI-compatible SSE with split-token buffering (OpenAI, Claude, Gemini & Local adapters; streamed tool_calls not yet forwarded); apps/proxy buffers full responses",
    presidio: "Not built in (request/response batch API)",
  },
  {
    dimension: "Audit trail",
    ocultar:
      "Open source, by binary: Ed25519 + SHA-256 hash-chained append-only audit log (ImmutableLogger) in apps/proxy and apps/sombra; plain-JSON BasicFileLogger in Refinery CLI server (-serve 4141)",
    presidio: "No built-in cryptographic audit log; bring your own logging pipeline",
  },
  {
    dimension: "Network egress & failure mode",
    ocultar:
      "Zero-egress by default; fail-closed in apps/proxy and apps/sombra (5xx/429 on error); SSRF blocklist + loopback-only Tier 2 guard",
    presidio:
      "Library / REST microservices; zero-egress and fail-closed enforcement live in your caller or API gateway",
  },
  {
    dimension: "Image / OCR redaction",
    ocultar: "Not built in (focuses on text, JSON, CSV, and file payloads via /api/refine/file)",
    presidio: "Dedicated presidio-image-redactor package/container with Tesseract OCR",
  },
  {
    dimension: "MCP integration",
    ocultar:
      "First-party PyPI stdio servers: ocultar-claude-mcp, ocultar-mistral-mcp, ocultar-goose-mcp",
    presidio: "No official first-party MCP server; community wrappers only",
  },
  {
    dimension: "Deployment & runtime",
    ocultar:
      "Compiled Go 1.26+ binaries / Docker sidecar (CGO for DuckDB & libphonenumber); optional Python or llama.cpp Tier 2 sidecar",
    presidio:
      "Python 3.11+ + Flask + NLP engine (spaCy en_core_web_lg or Transformer weights), two containers (analyzer + anonymizer)",
  },
  {
    dimension: "License",
    ocultar: "AGPLv3 (commercial license available; unmodified sidecar use does not make your app AGPL)",
    presidio: "MIT",
  },
];

const OCULTAR_START = `export OCU_MASTER_KEY=$(openssl rand -hex 32)
export OCU_SALT=$(openssl rand -hex 16)
export OCU_AUDITOR_TOKEN=$(openssl rand -hex 24)

docker run --rm -p 4141:4141 \\
  -e OCU_MASTER_KEY -e OCU_SALT -e OCU_AUDITOR_TOKEN -e SLM_ADAPTER=none \\
  ghcr.io/ocultar-dev/ocultar:latest`;

const PRESIDIO_START = `# Presidio container images (Data Privacy Stack GHCR)
docker run -d -p 5002:3000 ghcr.io/data-privacy-stack/presidio-analyzer:latest
docker run -d -p 5001:3000 ghcr.io/data-privacy-stack/presidio-anonymizer:latest

# Or as Python packages (requires a spaCy language model download):
pip install presidio_analyzer presidio_anonymizer
python -m spacy download en_core_web_lg`;

const HYBRID_SNIPPET = `# Use Presidio (or GLiNER / Privacy Filter) as Ocultar's Tier 2 detector:
# Expose a thin local HTTP adapter implementing:
#   GET  /health -> 200 OK
#   POST /scan   -> {"text": "..."} => {"PERSON": ["Jane Roe"], "LOCATION": ["Paris"]}
#
# Then point Ocultar at it over loopback:
SLM_SIDECAR_URL=http://127.0.0.1:8085 ./ocultar -serve 4141`;

const FAQS = [
  {
    q: "Should I replace Presidio with Ocultar, or use them together?",
    a: "They solve adjacent layers. Presidio detects and anonymizes PII; Ocultar is the zero-egress proxy, encrypted vault, reversible re-hydration layer, and cryptographic audit log around whichever detector you prefer. You can run Ocultar's built-in Go tiers + Privacy Filter, or wrap Presidio in a small service that speaks Ocultar's Tier 2 HTTP /scan sidecar contract.",
  },
  {
    q: "Where does Microsoft Presidio clearly beat Ocultar?",
    a: "Presidio wins on maturity of deterministic rule recognizers and checksums, in-process Python embedding for ETL/Spark notebooks, built-in image/OCR redaction (presidio-image-redactor), and a permissive MIT license.",
  },
  {
    q: "Can Ocultar restore redacted PII after an LLM responds?",
    a: "Yes. Every detected value is replaced with a deterministic HMAC-SHA256 token ([EMAIL_9c8f7a1b2d3e4f50]) and encrypted in a local AES-256-GCM vault (DuckDB or PostgreSQL). apps/proxy re-hydrates buffered HTTP responses, apps/sombra re-hydrates SSE streams with split-token buffering, and /api/reveal restores specific tokens for holders of OCU_AUDITOR_TOKEN.",
  },
  {
    q: "Where do Ed25519 hash-chained audit logs live?",
    a: "Ed25519 + SHA-256 hash-chained audit logging (ImmutableLogger) is open source in apps/proxy (when OCU_AUDIT_PRIVATE_KEY is set) and apps/sombra. The standalone Refinery CLI server (-serve 4141) writes plain-JSON entries via BasicFileLogger.",
  },
];

export default function VsPresidio() {
  useSeo({ path: "/vs-microsoft-presidio" });

  return (
    <ContentLayout
      eyebrow="Technical Teardown"
      title="Ocultar vs Microsoft Presidio"
      lead="Presidio detects PII. Ocultar is the zero-egress proxy, vault, re-hydration, and audit layer around whichever detector you choose. Here is an honest breakdown of where Presidio wins and where Ocultar adds value."
      meta="Updated Nov 2026 · Ocultar (Go, AGPLv3) vs Microsoft Presidio (Python, MIT)"
      breadcrumbs={[
        { label: "Home", to: "/" },
        { label: "Ocultar vs Microsoft Presidio" },
      ]}
    >
      <section className="space-y-4">
        <h2 className="text-2xl font-semibold text-foreground">
          Detection vs. the proxy &amp; vault layer
        </h2>
        <p>
          <strong className="text-foreground">Microsoft Presidio</strong> (maintained under the{" "}
          <code className="font-mono text-[13px] text-primary">data-privacy-stack</code> organization) is a mature
          Python toolkit for recognizing and anonymizing PII. It is widely used in Python ETL jobs, notebooks, and
          microservices where teams need well-tested recognizers and a permissive MIT license.
        </p>
        <p>
          <strong className="text-foreground">Ocultar</strong> is an open-source Go PII proxy for LLMs. Rather than
          forcing an either/or choice on NER models, Ocultar focuses on what sits <em>around</em> detection in
          production LLM pipelines: fail-closed proxying, deterministic reversible tokenization, an encrypted local
          vault, SSE split-token re-hydration (in <code className="font-mono text-[13px] text-foreground">apps/sombra</code>),
          Ed25519 + SHA-256 hash-chained audit logs (in{" "}
          <code className="font-mono text-[13px] text-foreground">apps/proxy</code> and{" "}
          <code className="font-mono text-[13px] text-foreground">apps/sombra</code>), and first-party MCP servers.
        </p>
      </section>

      <section className="space-y-4 rounded-xl border border-border bg-surface/50 p-6">
        <h2 className="text-xl font-semibold text-foreground">
          Where Microsoft Presidio wins
        </h2>
        <ul className="list-disc pl-5 space-y-2 text-[14.5px]">
          <li>
            <strong className="text-foreground">Deterministic rule maturity &amp; checksums:</strong> years of
            community-hardened country recognizers, context-word score boosting, and checksum validators across
            dozens of entity types.
          </li>
          <li>
            <strong className="text-foreground">In-process Python embedding:</strong> import{" "}
            <code className="font-mono text-[13px] text-foreground">presidio_analyzer</code> directly inside pandas,
            Spark, or FastAPI jobs with no extra network hop or Go sidecar.
          </li>
          <li>
            <strong className="text-foreground">Image &amp; OCR redaction:</strong>{" "}
            <code className="font-mono text-[13px] text-foreground">presidio-image-redactor</code> handles bounding
            boxes and Tesseract OCR out of the box; Ocultar is text/JSON/CSV-only.
          </li>
          <li>
            <strong className="text-foreground">Permissive MIT license:</strong> embed and modify inside proprietary
            software without AGPLv3 §13 obligations or a commercial license.
          </li>
        </ul>
      </section>

      <section className="space-y-4">
        <h2 className="text-2xl font-semibold text-foreground">
          Where Ocultar adds value
        </h2>
        <ul className="list-disc pl-6 space-y-2">
          <li>
            <strong className="text-foreground">Reversible tokenization &amp; local vault:</strong> deterministic
            deployment-keyed HMAC-SHA256 tokens (for example,{" "}
            <code className="font-mono text-[13px] text-primary">[EMAIL_9c8f7a1b2d3e4f50]</code>) backed by an
            AES-256-GCM DuckDB or PostgreSQL vault with GDPR retention sweeps and an Entity Registry that collapses
            name variants to a single canonical token (<code className="font-mono text-[13px] text-primary">[PERSON_1]</code>).
          </li>
          <li>
            <strong className="text-foreground">Fail-closed proxy &amp; SSE streaming re-hydration:</strong>{" "}
            <code className="font-mono text-[13px] text-foreground">apps/proxy</code> blocks requests on redaction or
            queue errors rather than leaking plaintext;{" "}
            <code className="font-mono text-[13px] text-foreground">apps/sombra</code> exposes{" "}
            <code className="font-mono text-[13px] text-foreground">/v1/chat/completions</code> with split-token SSE
            re-hydration (<code className="font-mono text-[13px] text-foreground">StreamRehydrator</code>) on its
            OpenAI and Claude adapters.
          </li>
          <li>
            <strong className="text-foreground">Tamper-evident audit logs:</strong> open-source SHA-256 hash-chained,
            Ed25519-signed audit logs in <code className="font-mono text-[13px] text-foreground">apps/proxy</code> and{" "}
            <code className="font-mono text-[13px] text-foreground">apps/sombra</code> (while the Refinery HTTP server
            uses plain-JSON <code className="font-mono text-[13px] text-foreground">BasicFileLogger</code>).
          </li>
          <li>
            <strong className="text-foreground">Zero-egress guardrails &amp; MCP servers:</strong> loopback-only Tier 2
            guard (<code className="font-mono text-[13px] text-foreground">OCU_ALLOW_REMOTE_SLM</code>), SSRF IP
            blocklist, and first-party PyPI MCP servers for Claude, Mistral, and Goose.
          </li>
        </ul>
      </section>

      <section className="space-y-4">
        <h2 className="text-2xl font-semibold text-foreground">
          Side-by-side comparison
        </h2>
        <div className="overflow-x-auto rounded-xl border border-border bg-surface/60">
          <table className="w-full border-collapse text-left text-[13.5px]">
            <thead>
              <tr className="border-b border-border bg-surface-elevated/80">
                <th className="py-3.5 px-4 font-mono text-[11px] uppercase tracking-wider text-muted-foreground">
                  Dimension
                </th>
                <th className="py-3.5 px-4 font-mono text-[11px] uppercase tracking-wider text-primary">
                  Ocultar
                </th>
                <th className="py-3.5 px-4 font-mono text-[11px] uppercase tracking-wider text-foreground">
                  Microsoft Presidio
                </th>
              </tr>
            </thead>
            <tbody className="divide-y divide-border">
              {COMPARISON_ROWS.map((row) => (
                <tr key={row.dimension} className="align-top">
                  <td className="py-3.5 px-4 font-medium text-foreground whitespace-nowrap">
                    {row.dimension}
                  </td>
                  <td className="py-3.5 px-4 text-foreground/90">{row.ocultar}</td>
                  <td className="py-3.5 px-4 text-muted-foreground">{row.presidio}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </section>

      <section className="space-y-4">
        <h2 className="text-2xl font-semibold text-foreground">
          Using Presidio behind Ocultar
        </h2>
        <p>
          You do not have to abandon existing Presidio recognizers to get Ocultar's proxy, encrypted vault, and audit
          chain. Ocultar's Tier 2 <code className="font-mono text-[13px] text-foreground">RemoteScanner</code> calls
          any local HTTP service implementing <code className="font-mono text-[13px] text-foreground">POST /scan</code>{" "}
          and <code className="font-mono text-[13px] text-foreground">GET /health</code>:
        </p>
        <CodeBlock code={HYBRID_SNIPPET} language="bash" filename="tier2-adapter.sh" />
      </section>

      <section className="space-y-4">
        <h2 className="text-2xl font-semibold text-foreground">
          Deployment commands
        </h2>
        <div className="grid grid-cols-1 gap-4">
          <CodeBlock code={OCULTAR_START} language="bash" filename="Ocultar — single sidecar container" />
          <CodeBlock code={PRESIDIO_START} language="bash" filename="Presidio — two containers or Python + spaCy" />
        </div>
      </section>

      <section className="space-y-4">
        <h2 className="text-2xl font-semibold text-foreground">
          Reproducible benchmarks
        </h2>
        <p>
          Head-to-head accuracy (precision/recall/F1 across clean English, obfuscated chat, EU national IDs, FR/ES
          text, and secrets), latency p50/p95, added streaming TTFT, peak RSS, and cold-start measurements comparing
          Ocultar, Presidio, and GLiNER-PII are tracked in the repository's reproducible{" "}
          <code className="font-mono text-[13px] text-foreground">benchmarks/</code> harness: <strong>TBD</strong>{" "}
          (published once reviewed).
        </p>
      </section>

      <section className="space-y-5">
        <h2 className="text-2xl font-semibold text-foreground">
          Frequently asked questions
        </h2>
        <div className="divide-y divide-border rounded-xl border border-border bg-surface/40">
          {FAQS.map((item) => (
            <div key={item.q} className="p-5 sm:p-6">
              <h3 className="text-[15px] font-semibold text-foreground">{item.q}</h3>
              <p className="mt-2 text-[14px] leading-relaxed text-muted-foreground">{item.a}</p>
            </div>
          ))}
        </div>
      </section>

      <RepoCTA
        heading="Pair Ocultar with your preferred detector"
        description="Open-source Go PII proxy for LLMs. Zero-egress, reversible vault, AGPLv3 with commercial licensing available."
      />
    </ContentLayout>
  );
}
