import { createContext } from "react";

// Markdown for the doc being prerendered. The build (scripts/prerender-head.mjs)
// passes it to the SSR render so the static HTML contains the article, and
// embeds it in the page as JSON so the client can render the same article on
// first paint without a "Loading…" flash or a second fetch.

export interface PrerenderedDoc {
  path: string;
  markdown: string;
}

export const DocContentContext = createContext<PrerenderedDoc | null>(null);

export const EMBEDDED_DOC_ID = "__doc_md__";

/** Reads the markdown the build embedded for `path`, if this page has it. */
export function readEmbeddedDoc(path: string): string | null {
  if (typeof document === "undefined") return null;
  const el = document.getElementById(EMBEDDED_DOC_ID);
  if (!el || el.dataset.path !== path || !el.textContent) return null;
  try {
    const value: unknown = JSON.parse(el.textContent);
    return typeof value === "string" ? value : null;
  } catch {
    return null;
  }
}
