import { describe, it, expect } from "vitest";
import { readFileSync } from "node:fs";
import path from "node:path";
import { ROUTES } from "@/seo/jsonld.mjs";

// public/_redirects is served by Cloudflare Pages. Each line: source target status.
const rules = readFileSync(path.resolve(process.cwd(), "public/_redirects"), "utf8")
  .split("\n")
  .map((line) => line.trim())
  .filter((line) => line && !line.startsWith("#"))
  .map((line) => {
    const [source, target, status] = line.split(/\s+/);
    return { source, target, status };
  });

const routePaths = new Set(ROUTES.map((r: { path: string }) => r.path));

describe("public/_redirects", () => {
  it("has no catch-all rule that would turn missing pages into soft 404s", () => {
    for (const rule of rules) {
      expect(rule.source.includes("*"), `wildcard rule: ${rule.source}`).toBe(false);
      expect(rule.status, `${rule.source} must be a permanent 301`).toBe("301");
    }
  });

  it("redirects removed pages to pages that exist, and never redirects a live page", () => {
    for (const rule of rules) {
      expect(routePaths.has(rule.target), `${rule.source} -> missing ${rule.target}`).toBe(true);
      const source = rule.source.replace(/\/+$/, "") || "/";
      expect(routePaths.has(source), `${rule.source} is still a live page`).toBe(false);
    }
  });

  it("sends the removed Risk Assessment page to the Setup Guide", () => {
    expect(rules).toContainEqual({
      source: "/risk-assessment",
      target: "/docs/guides/SETUP_GUIDE",
      status: "301",
    });
  });
});
