import { Github } from "lucide-react";
import { toast } from "sonner";
import { Link } from "react-router-dom";
import { NewsletterForm } from "./NewsletterForm";

const COLS = [
  {
    title: "Platform",
    links: [
      { label: "Architecture", href: "/#architecture" },
      { label: "Compliance", href: "/#compliance" },
      { label: "Developers", href: "/#developers" },
      { label: "Solutions", href: "/solutions" },
    ],
  },
  {
    title: "Guides & Compare",
    links: [
      { label: "vs Microsoft Presidio", href: "/vs-microsoft-presidio" },
      { label: "Claude MCP PII Guide", href: "/guides/redact-pii-claude-mcp" },
      { label: "GDPR & EU AI Act", href: "/guides/local-pii-redaction-gdpr-eu-ai-act" },
      { label: "Documentation", href: "/docs" },
    ],
  },
  {
    title: "Company",
    links: [
      { label: "About", href: "/about" },
      { label: "GitHub", href: "https://github.com/ocultar-dev/ocultar" },
      { label: "Ask a question", href: "https://github.com/ocultar-dev/ocultar/discussions" },
      { label: "Security", href: "https://github.com/ocultar-dev/ocultar/blob/main/SECURITY.md" },
      { label: "Contact", href: "mailto:edu@ocultar.dev" },
      { label: "Privacy", href: "/privacy" },
    ],
  },
];

export const SiteFooter = () => (
  <footer className="border-t border-border bg-background">
    <div className="container-page py-16">
      <div className="grid grid-cols-2 md:grid-cols-5 gap-10">
        <div className="col-span-2 flex flex-col gap-4">
          <div className="flex items-center gap-2">
            <span className="inline-block h-2 w-2 rounded-sm bg-primary" />
            <span className="font-mono text-sm font-bold tracking-[0.18em] text-foreground">
              OCULTAR
            </span>
          </div>
          <p className="max-w-xs text-[13px] leading-relaxed text-muted-foreground">
            Open-source, zero-egress PII masking engine for AI workflows.
            Runs in your infrastructure. AGPLv3.
          </p>
          <a
            href="https://github.com/ocultar-dev/ocultar"
            className="inline-flex w-fit items-center gap-2 text-[13px] text-muted-foreground hover:text-foreground transition-colors"
          >
            <Github className="h-4 w-4" /> github.com/ocultar-dev/ocultar
          </a>
          <div className="mt-2">
            <NewsletterForm />
          </div>
        </div>
        {COLS.map((c) => (
          <div key={c.title} className="flex flex-col gap-3">
            <h4 className="mono-label">{c.title}</h4>
            <ul className="flex flex-col gap-2">
              {c.links.map((l) => (
                <li key={l.label}>
                  {l.href.startsWith("mailto:") ? (
                    <button
                      onClick={(e) => {
                        e.preventDefault();
                        const email = l.href.replace("mailto:", "");
                        navigator.clipboard.writeText(email);
                        toast.success("Email copied to clipboard", {
                          description: `Reach out to ${email} to get in touch.`,
                        });
                      }}
                      className="text-[13px] text-muted-foreground hover:text-foreground transition-colors cursor-pointer text-left"
                    >
                      {l.label}
                    </button>
                    ) : l.href.startsWith("/") ? (
                      <Link
                        to={l.href}
                        className="text-[13px] text-muted-foreground hover:text-foreground transition-colors"
                      >
                        {l.label}
                      </Link>
                    ) : (
                      <a
                        href={l.href}
                        className="text-[13px] text-muted-foreground hover:text-foreground transition-colors"
                      >
                        {l.label}
                      </a>
                    )}
                </li>
              ))}
            </ul>
          </div>
        ))}
      </div>

      <div className="mt-14 pt-6 border-t border-border flex flex-col sm:flex-row items-start sm:items-center justify-between gap-3">
        <p className="font-mono text-[10px] uppercase tracking-[0.22em] text-muted-foreground">
          © {new Date().getFullYear()} OCULTAR · All rights reserved
        </p>
        <Link
          to="/about"
          className="font-mono text-[10px] uppercase tracking-[0.22em] text-muted-foreground hover:text-foreground transition-colors"
        >
          Built by Edu Trejos
        </Link>
        <p className="font-mono text-[10px] uppercase tracking-[0.22em] text-primary/70">
          Zero-egress · Sovereign · Fail-closed
        </p>
      </div>
    </div>
  </footer>
);
