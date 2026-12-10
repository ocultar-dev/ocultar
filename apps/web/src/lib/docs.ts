// Single source of truth for the /docs section of the site. Every path here
// must exist as public/content/<path>.md and as a "/docs/<path>" entry in
// src/seo/routes.mjs (enforced by src/test/docs-routing.test.ts).

export interface DocItem {
  label: string;
  path: string;
}

export interface DocSection {
  label: string;
  items: DocItem[];
}

export const DOC_SECTIONS: DocSection[] = [
  {
    label: "Guides",
    items: [
      { label: "Setup Guide", path: "guides/SETUP_GUIDE" },
      { label: "French Finance Quickstart", path: "guides/FRENCH_FINANCE_QUICKSTART" },
      { label: "Developer Guide", path: "guides/DEVELOPER_GUIDE" },
      { label: "Enterprise Setup", path: "guides/ENTERPRISE_SETUP_GUIDE" },
      { label: "MCP Extensions", path: "guides/MCP_EXTENSIONS" },
      { label: "Connectors", path: "guides/CONNECTORS_GUIDE" },
      { label: "Refinery Proxy", path: "guides/refinery_proxy_setup" },
      { label: "Sombra Guide", path: "guides/SOMBRA_GUIDE" },
      { label: "Vault Guide", path: "guides/VAULT_GUIDE" },
      { label: "Entity Registry", path: "guides/ENTITY_REGISTRY_GUIDE" },
      { label: "Testing Guide", path: "guides/TESTING_GUIDE" },
      { label: "Release Guide", path: "guides/RELEASE_GUIDE" },
    ],
  },
  {
    label: "API",
    items: [{ label: "API Reference", path: "api/API_REFERENCE" }],
  },
  {
    label: "Reference",
    items: [
      { label: "Architecture", path: "reference/ARCHITECTURE" },
      { label: "PII Detection", path: "reference/PII_DETECTION" },
      { label: "FAQ", path: "reference/FAQ" },
      { label: "Product Context", path: "reference/PRODUCT_CONTEXT" },
      { label: "EU Sovereign Pack", path: "reference/EU_SOVEREIGN_PACK_V1" },
      { label: "Onboarding Guide", path: "reference/ONBOARDING_GUIDE" },
    ],
  },
  {
    label: "Compliance & Security",
    items: [
      { label: "GDPR / Privacy by Design", path: "compliance/GDPR_PRIVACY_BY_DESIGN" },
      { label: "GDPR — French Finance (DPO)", path: "compliance/GDPR_FRENCH_FINANCE" },
      { label: "Security Model", path: "security/SECURITY_MODEL" },
    ],
  },
  {
    label: "Blog",
    items: [
      { label: "OCULTAR is fully open source now", path: "blog/going-fully-open-source" },
      { label: "Zero-Egress Supply Chain", path: "blog/zero-egress-supply-chain" },
    ],
  },
];

export const KNOWN_DOC_PATHS: ReadonlySet<string> = new Set(
  DOC_SECTIONS.flatMap((s) => s.items.map((i) => i.path))
);

/** "guides/SETUP_GUIDE/" or "guides/SETUP_GUIDE.md" -> "guides/SETUP_GUIDE". */
export function normalizeDocPath(splat: string | undefined): string {
  return (splat ?? "").replace(/\/+$/, "").replace(/\.md$/, "");
}

/**
 * Maps a relative markdown link (e.g. "../reference/FAQ.md#licensing") found in
 * the doc at `currentDocPath` to its site route ("/docs/reference/FAQ#licensing").
 * Returns null for anything that is not a relative link to a .md file, so the
 * caller can render it as a plain anchor.
 */
export function resolveDocHref(href: string | undefined, currentDocPath: string): string | null {
  if (!href || /^[a-z][a-z0-9+.-]*:/i.test(href) || href.startsWith("#") || href.startsWith("/")) {
    return null;
  }
  const [pathPart, ...hashParts] = href.split("#");
  if (!pathPart.endsWith(".md")) return null;
  const resolved = new URL(pathPart, `https://docs.invalid/docs/${currentDocPath}`).pathname;
  const hash = hashParts.length ? `#${hashParts.join("#")}` : "";
  return `${resolved.replace(/\.md$/, "")}${hash}`;
}
