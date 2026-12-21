"use client";

import { FileText, LayoutGrid, X } from "lucide-react";
import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import { useSyncExternalStore } from "react";
import { displayName } from "@/lib/format";
import { closeTab, getServerTabs, getTabs, subscribe } from "@/lib/tabs";
import { pdfHref, useActivePdf } from "@/lib/use-active-pdf";
import { cn } from "@/lib/utils";

const tab =
  "flex h-8 min-w-0 items-center gap-2 rounded-pill ps-3 text-sm outline-none transition-colors focus-visible:ring-3 focus-visible:ring-ring/50";

/**
 * The PDFs opened so far, as tabs above the main view. Leaving a PDF keeps its
 * tab, so the user can come back to it in one click; closing the tab drops it.
 * Nothing shows until a first PDF is opened.
 */
export function TabBar() {
  const tabs = useSyncExternalStore(subscribe, getTabs, getServerTabs);
  const pathname = usePathname();
  const activePdf = useActivePdf();
  const router = useRouter();
  if (tabs.length === 0) return null;

  const close = (id: string) => {
    const next = closeTab(id);
    if (id === activePdf) router.push(next ? pdfHref(next) : "/");
  };

  return (
    <nav aria-label="Open PDFs" className="flex shrink-0 items-center gap-1 overflow-x-auto px-3 pt-3">
      <Link
        href="/"
        aria-current={pathname === "/" ? "page" : undefined}
        className={cn(tab, "shrink-0 pe-3", pathname === "/" ? "bg-accent text-foreground" : "text-muted-foreground hover:bg-accent/60 hover:text-foreground")}
      >
        <LayoutGrid aria-hidden="true" className="size-4" />
        Overview
      </Link>
      {tabs.map((id) => {
        const name = displayName(id);
        const current = id === activePdf;
        return (
          <div key={id} className={cn(tab, "max-w-56 shrink-0 gap-0 ps-0 pe-1", current ? "bg-accent text-foreground" : "text-muted-foreground hover:bg-accent/60 hover:text-foreground")}>
            <Link
              href={pdfHref(id)}
              aria-current={current ? "page" : undefined}
              title={name}
              className="flex h-8 min-w-0 items-center gap-2 rounded-pill ps-3 pe-1 outline-none focus-visible:ring-3 focus-visible:ring-ring/50"
            >
              <FileText aria-hidden="true" className="size-4 shrink-0" />
              <span className="truncate">{name}</span>
            </Link>
            <button
              type="button"
              aria-label={`Close ${name}`}
              onClick={() => close(id)}
              className="grid size-6 shrink-0 place-items-center rounded-full outline-none hover:bg-secondary focus-visible:ring-3 focus-visible:ring-ring/50"
            >
              <X aria-hidden="true" className="size-3.5" />
            </button>
          </div>
        );
      })}
    </nav>
  );
}
