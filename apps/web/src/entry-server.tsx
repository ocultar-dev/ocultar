import { renderToString } from "react-dom/server";
import { StaticRouter } from "react-router-dom/server";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { TooltipProvider } from "@/components/ui/tooltip";
import { DocContentContext, type PrerenderedDoc } from "@/lib/docContent";
import { AppRoutes } from "./App.tsx";

export interface RenderOptions {
  /** Markdown for the /docs page being rendered, so its body is in the static HTML. */
  doc?: PrerenderedDoc;
}

export function render(url: string, options: RenderOptions = {}): string {
  const queryClient = new QueryClient();
  return renderToString(
    <QueryClientProvider client={queryClient}>
      <TooltipProvider>
        <DocContentContext.Provider value={options.doc ?? null}>
          <StaticRouter location={url}>
            <AppRoutes />
          </StaticRouter>
        </DocContentContext.Provider>
      </TooltipProvider>
    </QueryClientProvider>
  );
}
