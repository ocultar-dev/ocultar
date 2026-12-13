import { useContext, useEffect, useState, type ComponentPropsWithoutRef } from "react";
import { useParams, useNavigate, Link } from "react-router-dom";
import ReactMarkdown from "react-markdown";
import remarkGfm from "remark-gfm";
import { SiteNav } from "@/components/site/SiteNav";
import { SiteFooter } from "@/components/site/SiteFooter";
import { useSeo } from "@/hooks/useSeo";
import { DOC_SECTIONS, KNOWN_DOC_PATHS, normalizeDocPath, resolveDocHref } from "@/lib/docs";
import { DocContentContext, readEmbeddedDoc } from "@/lib/docContent";
import NotFound from "./NotFound.tsx";

interface DocState {
  path: string;
  content: string | null;
  error: boolean;
}

/** Routes /docs/* : the docs index, a known doc, or a real 404 for anything else. */
export default function DocsRoute() {
  const { "*": splat } = useParams();
  const docPath = normalizeDocPath(splat);
  if (docPath && !KNOWN_DOC_PATHS.has(docPath)) return <NotFound />;
  return <Docs docPath={docPath} />;
}

function Docs({ docPath }: { docPath: string }) {
  const navigate = useNavigate();
  useSeo({ path: docPath ? `/docs/${docPath}` : "/docs" });

  const prerendered = useContext(DocContentContext);
  const [doc, setDoc] = useState<DocState>(() => ({
    path: docPath,
    content:
      prerendered?.path === docPath ? prerendered.markdown : readEmbeddedDoc(docPath),
    error: false,
  }));
  const current: DocState =
    doc.path === docPath ? doc : { path: docPath, content: null, error: false };
  const hasContent = current.content !== null;

  useEffect(() => {
    if (!docPath || hasContent) return;
    let cancelled = false;
    setDoc({ path: docPath, content: null, error: false });

    fetch(`/content/${docPath}.md`)
      .then((r) => {
        // Guard against an HTML error page being served instead of the asset
        const contentType = r.headers.get("content-type");
        if (contentType && contentType.includes("text/html")) {
          throw new Error("Resource not found (Server returned HTML instead of Markdown)");
        }
        if (!r.ok) throw new Error("not found");
        return r.text();
      })
      .then((text) => {
        if (!cancelled) setDoc({ path: docPath, content: text, error: false });
      })
      .catch(() => {
        if (!cancelled) setDoc({ path: docPath, content: null, error: true });
      });

    return () => {
      cancelled = true;
    };
  }, [docPath, hasContent]);

  const DocLink = ({
    href,
    children,
    node: _node, // react-markdown passes the AST node; keep it off the DOM element
    ...props
  }: ComponentPropsWithoutRef<"a"> & { node?: unknown }) => {
    const to = resolveDocHref(href, docPath);
    if (to) {
      return (
        <Link to={to} {...props}>
          {children}
        </Link>
      );
    }
    return (
      <a href={href} {...props}>
        {children}
      </a>
    );
  };

  return (
    <div className="min-h-screen bg-background text-foreground flex flex-col">
      <SiteNav />
      <div className="flex flex-1 pt-16">
        {/* Sidebar */}
        <aside className="hidden md:flex flex-col w-60 shrink-0 border-r border-border px-4 py-8 sticky top-16 h-[calc(100vh-4rem)] overflow-y-auto">
          {DOC_SECTIONS.map((section) => (
            <div key={section.label} className="mb-6">
              <p className="text-[11px] font-semibold uppercase tracking-widest text-muted-foreground mb-2">
                {section.label}
              </p>
              <ul className="space-y-0.5">
                {section.items.map((item) => (
                  <li key={item.path}>
                    <Link
                      to={`/docs/${item.path}`}
                      className={`block rounded px-2 py-1 text-[13px] transition-colors ${
                        docPath === item.path
                          ? "bg-primary/10 text-primary font-medium"
                          : "text-muted-foreground hover:text-foreground hover:bg-surface"
                      }`}
                    >
                      {item.label}
                    </Link>
                  </li>
                ))}
              </ul>
            </div>
          ))}
        </aside>

        {/* Content */}
        <main className="flex-1 px-6 md:px-12 py-10 max-w-4xl">
          {/* Mobile doc picker */}
          <div className="md:hidden mb-6">
            <select
              className="w-full rounded border border-border bg-background text-foreground text-sm px-3 py-2"
              value={docPath}
              onChange={(e) => navigate(e.target.value ? `/docs/${e.target.value}` : "/docs")}
            >
              <option value="">Documentation home</option>
              {DOC_SECTIONS.map((section) =>
                section.items.map((item) => (
                  <option key={item.path} value={item.path}>
                    {section.label} — {item.label}
                  </option>
                ))
              )}
            </select>
          </div>

          {!docPath ? (
            <DocsIndex />
          ) : (
            <>
              {current.error && <p className="text-destructive">Could not load document.</p>}
              {!current.content && !current.error && (
                <p className="text-muted-foreground text-sm">Loading…</p>
              )}
              {current.content && (
                <article className="prose prose-invert max-w-none prose-headings:font-mono prose-code:text-primary prose-pre:bg-surface prose-pre:border prose-pre:border-border">
                  <ReactMarkdown remarkPlugins={[remarkGfm]} components={{ a: DocLink }}>
                    {current.content}
                  </ReactMarkdown>
                </article>
              )}
            </>
          )}
        </main>
      </div>
      <SiteFooter />
    </div>
  );
}

function DocsIndex() {
  return (
    <div>
      <h1 className="font-mono text-3xl font-bold mb-3">Documentation</h1>
      <p className="text-muted-foreground mb-10 max-w-2xl">
        Setup guides, API reference, architecture, and compliance mappings for OCULTAR, the
        open-source, zero-egress PII redaction proxy. New here? Start with the{" "}
        <Link to="/docs/guides/SETUP_GUIDE" className="text-primary underline hover:text-primary/90">
          Setup Guide
        </Link>
        . Questions? Ask in{" "}
        <a
          href="https://github.com/ocultar-dev/ocultar/discussions"
          className="text-primary underline hover:text-primary/90"
        >
          GitHub Discussions
        </a>
        .
      </p>
      <div className="grid gap-8 sm:grid-cols-2">
        {DOC_SECTIONS.map((section) => (
          <section key={section.label}>
            <h2 className="text-[11px] font-semibold uppercase tracking-widest text-muted-foreground mb-3">
              {section.label}
            </h2>
            <ul className="space-y-1.5">
              {section.items.map((item) => (
                <li key={item.path}>
                  <Link
                    to={`/docs/${item.path}`}
                    className="text-foreground hover:text-primary transition-colors"
                  >
                    {item.label}
                  </Link>
                </li>
              ))}
            </ul>
          </section>
        ))}
      </div>
    </div>
  );
}
