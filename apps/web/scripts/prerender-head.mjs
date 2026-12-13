import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import {
  DEFAULT_OG_IMAGE,
  ROUTES,
  SITE_NAME,
  buildJsonLdForRoute,
  getCanonicalUrl,
} from "../src/seo/jsonld.mjs";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const DIST_DIR = path.resolve(__dirname, "../dist");
const SSR_DIR = path.resolve(__dirname, "../dist-ssr");
const TEMPLATE_PATH = path.join(DIST_DIR, "index.html");
const CONTENT_DIR = path.resolve(__dirname, "../public/content");

// Must match EMBEDDED_DOC_ID in src/lib/docContent.ts (checked by docs-routing.test.ts).
export const EMBEDDED_DOC_ID = "__doc_md__";

const NOT_FOUND_ROUTE = {
  path: "/404",
  title: "404 — Page Not Found — OCULTAR",
  description: "The requested page could not be found on ocultar.dev.",
  ogType: "website",
  noindex: true,
};

const START_MARKER = "<!-- SEO_HEAD_START -->";
const END_MARKER = "<!-- SEO_HEAD_END -->";
const ROOT_DIV = '<div id="root"></div>';

function escapeHtml(value) {
  return String(value)
    .replace(/&/g, "&amp;")
    .replace(/"/g, "&quot;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;");
}

function renderHeadTags(route) {
  const canonical = getCanonicalUrl(route.path);
  const title = escapeHtml(route.title);
  const description = escapeHtml(route.description);
  const ogType = escapeHtml(route.ogType || "website");
  const ogImage = escapeHtml(DEFAULT_OG_IMAGE);
  const siteName = escapeHtml(SITE_NAME);
  const schemas = route.noindex ? [] : buildJsonLdForRoute(route);

  const lines = [
    `<title>${title}</title>`,
    `<meta name="description" content="${description}" />`,
    `<meta name="author" content="${siteName}" />`,
    // A noindex page (the 404) must not declare a canonical URL.
    ...(route.noindex ? [] : [`<link rel="canonical" href="${canonical}" />`]),
    `<meta property="og:site_name" content="${siteName}" />`,
    `<meta property="og:type" content="${ogType}" />`,
    ...(route.noindex ? [] : [`<meta property="og:url" content="${canonical}" />`]),
    `<meta property="og:title" content="${title}" />`,
    `<meta property="og:description" content="${description}" />`,
    `<meta property="og:image" content="${ogImage}" />`,
    `<meta property="og:image:width" content="1200" />`,
    `<meta property="og:image:height" content="630" />`,
    `<meta name="twitter:card" content="summary_large_image" />`,
    `<meta name="twitter:title" content="${title}" />`,
    `<meta name="twitter:description" content="${description}" />`,
    `<meta name="twitter:image" content="${ogImage}" />`,
  ];

  if (route.noindex) {
    lines.push(`<meta name="robots" content="noindex, nofollow" />`);
  }

  for (const schema of schemas) {
    const json = JSON.stringify(schema).replace(/</g, "\\u003c");
    lines.push(`<script type="application/ld+json">${json}</script>`);
  }

  return lines.map((line) => `    ${line}`).join("\n");
}

function injectHead(template, headHtml) {
  const startIdx = template.indexOf(START_MARKER);
  const endIdx = template.indexOf(END_MARKER);
  if (startIdx === -1 || endIdx === -1 || endIdx < startIdx) {
    throw new Error("SEO_HEAD_START / SEO_HEAD_END markers missing in dist/index.html");
  }
  return (
    template.slice(0, startIdx + START_MARKER.length) +
    "\n" +
    headHtml +
    "\n    " +
    template.slice(endIdx)
  );
}

function injectBody(html, bodyHtml) {
  if (!bodyHtml) return html;
  if (!html.includes(ROOT_DIV)) return html;
  return html.replace(ROOT_DIV, `<div id="root">${bodyHtml}</div>`);
}

function injectBeforeBodyEnd(html, snippet) {
  const idx = html.lastIndexOf("</body>");
  if (idx === -1) throw new Error("</body> missing in dist/index.html");
  return html.slice(0, idx) + snippet + "\n  " + html.slice(idx);
}

/** "/docs/guides/SETUP_GUIDE" -> "guides/SETUP_GUIDE"; null for non-doc routes. */
function docPathFor(route) {
  return route.path.startsWith("/docs/") ? route.path.slice("/docs/".length) : null;
}

function readDocMarkdown(docPath) {
  const file = path.join(CONTENT_DIR, `${docPath}.md`);
  if (!existsSync(file)) {
    throw new Error(`[prerender] ${docPath}: missing ${path.relative(process.cwd(), file)}`);
  }
  return { file, markdown: readFileSync(file, "utf8") };
}

// The markdown is embedded as JSON so the client renders the article on first
// paint (see src/lib/docContent.ts). "<" is escaped so "</script>" in a doc
// cannot close the tag.
function embeddedDocScript(id, docPath, markdown) {
  const json = JSON.stringify(markdown).replace(/</g, "\\u003c");
  return `<script type="application/json" id="${escapeHtml(id)}" data-path="${escapeHtml(docPath)}">${json}</script>`;
}

let gitDatesAvailable;
function gitLastModified(file) {
  if (gitDatesAvailable === undefined) {
    try {
      const shallow = execFileSync("git", ["rev-parse", "--is-shallow-repository"], {
        encoding: "utf8",
      }).trim();
      gitDatesAvailable = shallow === "false";
    } catch {
      gitDatesAvailable = false;
    }
    if (!gitDatesAvailable) {
      console.warn("[prerender] no full git history: docs pages get no <lastmod>");
    }
  }
  if (!gitDatesAvailable) return null;
  try {
    const date = execFileSync("git", ["log", "-1", "--format=%cs", "--", file], {
      encoding: "utf8",
    }).trim();
    return /^\d{4}-\d{2}-\d{2}$/.test(date) ? date : null;
  } catch {
    return null;
  }
}

// <lastmod> only where we know a real modification date: an article's
// dateModified, or the last commit touching a doc's markdown. Pages without
// one get no <lastmod> rather than the build date, which changes every deploy.
function lastModifiedFor(route) {
  if (route.article?.dateModified) return route.article.dateModified;
  const docPath = docPathFor(route);
  return docPath ? gitLastModified(path.join(CONTENT_DIR, `${docPath}.md`)) : null;
}

function buildSitemapXml(routes) {
  const entries = routes
    .filter((r) => !r.noindex)
    .map((r) => {
      const loc = getCanonicalUrl(r.path);
      const lastmod = lastModifiedFor(r);
      const priority = r.priority || "0.5";
      const changefreq = r.changefreq || "monthly";
      return [
        "  <url>",
        `    <loc>${escapeHtml(loc)}</loc>`,
        ...(lastmod ? [`    <lastmod>${lastmod}</lastmod>`] : []),
        `    <changefreq>${changefreq}</changefreq>`,
        `    <priority>${priority}</priority>`,
        "  </url>",
      ].join("\n");
    })
    .join("\n");

  return [
    '<?xml version="1.0" encoding="UTF-8"?>',
    '<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">',
    entries,
    "</urlset>",
    "",
  ].join("\n");
}

async function loadSsrModule() {
  const candidates = [
    path.join(SSR_DIR, "entry-server.js"),
    path.join(SSR_DIR, "entry-server.mjs"),
  ];
  for (const file of candidates) {
    if (existsSync(file)) {
      const mod = await import(pathToFileURL(file).href);
      if (typeof mod.render === "function") return mod;
    }
  }
  return null;
}

/**
 * Output file for a route. Writing "about.html" rather than "about/index.html"
 * makes Cloudflare Pages serve /about directly; with about/index.html it
 * answers /about with a 308 to /about/, so every canonical and sitemap URL
 * would be a redirect.
 */
function outputFileFor(routePath) {
  if (routePath === "/") return TEMPLATE_PATH;
  return path.join(DIST_DIR, `${routePath.replace(/^\/+/, "")}.html`);
}

async function main() {
  const template = readFileSync(TEMPLATE_PATH, "utf8");
  const ssr = await loadSsrModule();
  if (!ssr) throw new Error("[prerender] dist-ssr/entry-server.js missing: run the SSR build first");
  let prerenderedBodies = 0;

  for (const route of ROUTES) {
    let html = injectHead(template, renderHeadTags(route));

    const docPath = docPathFor(route);
    const doc = docPath ? { path: docPath, markdown: readDocMarkdown(docPath).markdown } : undefined;

    try {
      const bodyHtml = ssr.render(route.path, { doc });
      if (bodyHtml) {
        html = injectBody(html, bodyHtml);
        prerenderedBodies += 1;
      }
    } catch (err) {
      console.warn(`[prerender] body render skipped for ${route.path}:`, err.message);
    }

    if (doc) {
      html = injectBeforeBodyEnd(html, embeddedDocScript(EMBEDDED_DOC_ID, doc.path, doc.markdown));
    }

    const outFile = outputFileFor(route.path);
    mkdirSync(path.dirname(outFile), { recursive: true });
    writeFileSync(outFile, html, "utf8");
  }

  // dist/404.html: with this file present (and no SPA catch-all in _redirects),
  // Cloudflare Pages answers unknown paths with a real 404 status.
  const notFoundHtml = injectBody(
    injectHead(template, renderHeadTags(NOT_FOUND_ROUTE)),
    ssr.render("/__not-found__")
  );
  writeFileSync(path.join(DIST_DIR, "404.html"), notFoundHtml, "utf8");

  const sitemapXml = buildSitemapXml(ROUTES);
  writeFileSync(path.join(DIST_DIR, "sitemap.xml"), sitemapXml, "utf8");

  // Clean up temporary SSR bundle so it is not deployed
  if (existsSync(SSR_DIR)) {
    rmSync(SSR_DIR, { recursive: true, force: true });
  }

  console.log(
    `[prerender] wrote ${ROUTES.length} route heads (${prerenderedBodies} HTML bodies) + dist/404.html + dist/sitemap.xml`
  );
}

main();
