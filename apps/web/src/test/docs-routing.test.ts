import { describe, it, expect } from "vitest";
import { readFileSync, readdirSync, existsSync } from "node:fs";
import path from "node:path";
import { ROUTES, getRouteMeta } from "@/seo/jsonld.mjs";
import { KNOWN_DOC_PATHS, normalizeDocPath, resolveDocHref } from "@/lib/docs";
import { render } from "@/entry-server";
import { EMBEDDED_DOC_ID } from "@/lib/docContent";

const CONTENT_DIR = path.resolve(process.cwd(), "public/content");

function markdownFiles(dir: string): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) return markdownFiles(full);
    return entry.name.endsWith(".md") ? [full] : [];
  });
}

const docPathOf = (file: string) =>
  path.relative(CONTENT_DIR, file).split(path.sep).join("/").replace(/\.md$/, "");

describe("docs routing", () => {
  it("lists every docs page in the sidebar, the SEO routes, and public/content", () => {
    const seoDocPaths = new Set(
      ROUTES.filter((r) => r.path.startsWith("/docs/")).map((r) => r.path.slice("/docs/".length))
    );
    const contentPaths = new Set(markdownFiles(CONTENT_DIR).map(docPathOf));

    expect([...seoDocPaths].sort()).toEqual([...KNOWN_DOC_PATHS].sort());
    // No orphans: every published markdown file is a routed, linked page.
    expect([...contentPaths].sort()).toEqual([...KNOWN_DOC_PATHS].sort());
    for (const docPath of KNOWN_DOC_PATHS) {
      expect(existsSync(path.join(CONTENT_DIR, `${docPath}.md`)), docPath).toBe(true);
    }
  });

  it("resolves every relative markdown link to a known docs page", () => {
    for (const file of markdownFiles(CONTENT_DIR)) {
      const docPath = docPathOf(file);
      const source = readFileSync(file, "utf8");
      for (const [, href] of source.matchAll(/\]\(([^)\s]+)\)/g)) {
        const target = resolveDocHref(href, docPath);
        if (target === null) continue;
        const targetPath = target.split("#")[0].slice("/docs/".length);
        expect(KNOWN_DOC_PATHS.has(targetPath), `${docPath}.md links to ${href}`).toBe(true);
      }
    }
  });

  it("maps relative .md links to /docs routes and leaves other links alone", () => {
    expect(resolveDocHref("./SOMBRA_GUIDE.md", "guides/CONNECTORS_GUIDE")).toBe(
      "/docs/guides/SOMBRA_GUIDE"
    );
    expect(resolveDocHref("../reference/FAQ.md#licensing", "guides/SETUP_GUIDE")).toBe(
      "/docs/reference/FAQ#licensing"
    );
    expect(resolveDocHref("ENTITY_REGISTRY_GUIDE.md", "guides/SOMBRA_GUIDE")).toBe(
      "/docs/guides/ENTITY_REGISTRY_GUIDE"
    );
    expect(resolveDocHref("https://github.com/x/y/README.md", "guides/SETUP_GUIDE")).toBeNull();
    expect(resolveDocHref("#section", "guides/SETUP_GUIDE")).toBeNull();
    expect(resolveDocHref("/about", "guides/SETUP_GUIDE")).toBeNull();
    expect(resolveDocHref("./diagram.png", "guides/SETUP_GUIDE")).toBeNull();
  });

  it("normalizes trailing slashes and .md suffixes in doc paths", () => {
    expect(normalizeDocPath("guides/SETUP_GUIDE/")).toBe("guides/SETUP_GUIDE");
    expect(normalizeDocPath("guides/SETUP_GUIDE.md")).toBe("guides/SETUP_GUIDE");
    expect(normalizeDocPath(undefined)).toBe("");
  });

  it("has no SEO metadata for unknown docs paths", () => {
    expect(getRouteMeta("/docs/nope")).toBeNull();
    expect(getRouteMeta("/docs/guides/NOT_A_GUIDE")).toBeNull();
  });
});

describe("docs server render", () => {
  it("uses the same embedded-markdown element id as the prerender script", () => {
    const script = readFileSync(path.resolve(process.cwd(), "scripts/prerender-head.mjs"), "utf8");
    expect(script).toContain(`EMBEDDED_DOC_ID = "${EMBEDDED_DOC_ID}"`);
  });

  it("renders the prerendered markdown into the static HTML", () => {
    const html = render("/docs/guides/SETUP_GUIDE", {
      doc: { path: "guides/SETUP_GUIDE", markdown: "# Hello from the setup guide" },
    });
    expect(html).toContain("Hello from the setup guide");
    expect(html).not.toContain("Loading…");
  });

  it("still renders a docs page reached with a trailing slash", () => {
    const html = render("/docs/guides/SETUP_GUIDE/", {
      doc: { path: "guides/SETUP_GUIDE", markdown: "# Trailing slash works" },
    });
    expect(html).toContain("Trailing slash works");
  });

  it("renders the 404 page for unknown docs paths and unknown routes", () => {
    expect(render("/docs/nope")).toContain("Page not found");
    expect(render("/docs/reference/DEVELOPER_GUIDE")).toContain("Page not found");
    expect(render("/no-such-page")).toContain("Page not found");
  });

  it("renders a docs index at /docs instead of duplicating the setup guide", () => {
    const html = render("/docs");
    expect(html).toContain("Documentation");
    expect(html).toContain('href="/docs/guides/VAULT_GUIDE"');
    expect(html).not.toContain("Loading…");
  });
});
