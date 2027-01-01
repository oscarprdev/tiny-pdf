"use client";

import { LayoutGrid, X } from "lucide-react";
import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import { useSyncExternalStore } from "react";
import { displayName } from "@/lib/format";
import { APP_HOME, fileHref, fileKind, KINDS } from "@/lib/files";
import { closeTab, getServerTabs, getTabs, subscribe } from "@/lib/tabs";
import { useActiveDoc, useActivePdf } from "@/lib/use-active-file";
import { cn } from "@/lib/utils";

const tab =
  "flex h-9 min-w-0 items-center gap-2 rounded-pill border ps-3 text-sm outline-none transition-colors focus-visible:ring-3 focus-visible:ring-ring";

/**
 * The files opened so far (PDFs and documents), as tabs above the main view.
 * Leaving a file keeps its tab, so the user can come back to it in one click;
 * closing the tab drops it. Nothing shows until a first file is opened.
 */
export function TabBar() {
  const tabs = useSyncExternalStore(subscribe, getTabs, getServerTabs);
  const pathname = usePathname();
  // Both hooks run on every render: `??` would skip the second one whenever a
  // PDF is open, and a hook that comes and goes crashes the page on navigation.
  const activePdf = useActivePdf();
  const activeDoc = useActiveDoc();
  const active = activePdf ?? activeDoc;
  const router = useRouter();
  if (tabs.length === 0) return null;

  const close = (id: string) => {
    const next = closeTab(id);
    if (id === active) router.push(next ? fileHref(next) : APP_HOME);
  };

  return (
    <nav aria-label="Open files" className="flex shrink-0 items-center gap-2 overflow-x-auto border-b bg-background p-2">
      <Link
        href={APP_HOME}
        aria-current={pathname === APP_HOME ? "page" : undefined}
        className={cn(tab, "shrink-0 pe-3", pathname === APP_HOME ? "bg-muted text-foreground" : "border-transparent text-muted-foreground hover:bg-accent/60 hover:text-foreground")}
      >
        <LayoutGrid aria-hidden="true" className="size-4" />
        Overview
      </Link>
      {tabs.map((id) => {
        const name = displayName(id);
        const current = id === active;
        const { icon: Icon, label } = KINDS[fileKind(id)];
        return (
          <div key={id} className={cn(tab, "max-w-56 shrink-0 gap-0 ps-0 pe-1", current ? "bg-muted text-foreground" : "border-transparent text-muted-foreground hover:bg-accent/60 hover:text-foreground")}>
            <Link
              href={fileHref(id)}
              aria-current={current ? "page" : undefined}
              title={`${name} · ${label}`}
              className="flex h-full min-w-0 items-center gap-2 rounded-pill ps-3 pe-1 outline-none focus-visible:ring-3 focus-visible:ring-ring"
            >
              <Icon aria-hidden="true" className="size-4 shrink-0" />
              <span className="truncate">{name}</span>
            </Link>
            <button
              type="button"
              aria-label={`Close ${name}`}
              onClick={() => close(id)}
              className="grid size-6 shrink-0 place-items-center rounded-full outline-none hover:bg-secondary focus-visible:ring-3 focus-visible:ring-ring"
            >
              <X aria-hidden="true" className="size-3.5" />
            </button>
          </div>
        );
      })}
    </nav>
  );
}
