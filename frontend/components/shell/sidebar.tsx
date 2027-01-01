"use client";

import { LayoutGrid } from "lucide-react";
import Link from "next/link";
import { usePathname } from "next/navigation";
import { TOOLS } from "@/components/tools/registry";
import { RailTip } from "@/components/ui/rail-tip";
import { APP_HOME } from "@/lib/files";
import { useActivePdf } from "@/lib/use-active-file";
import { cn } from "@/lib/utils";
import { useWorkspace } from "./workspace";

const item =
  "flex h-10 w-full items-center gap-3 rounded-tile px-3 text-sm outline-none transition-colors focus-visible:ring-3 focus-visible:ring-ring max-lg:justify-center max-lg:px-0 [&_svg]:size-4 [&_svg]:shrink-0";
const idle = "text-muted-foreground hover:bg-accent/60 hover:text-foreground";
const selected = "bg-sunken font-semibold text-foreground [&_svg]:text-ring";
const label = "px-3 pb-1 text-xs font-semibold text-muted-foreground max-lg:sr-only";

/** On the left: the overview, and the actions that work on the open PDF. */
export function Sidebar() {
  const pathname = usePathname();
  const activePdf = useActivePdf();
  const { tool, setTool } = useWorkspace();

  return (
    // No overflow on the sidebar: it would cut off the tips beside the items.
    <aside className="flex min-h-0 w-14 shrink-0 flex-col gap-6 border-e bg-muted py-4 lg:w-60">
      <nav aria-labelledby="library-nav" className="flex flex-col gap-1 px-2">
        <h2 id="library-nav" className={cn(label, "font-sans")}>
          Library
        </h2>
        <RailTip label="Overview">
          <Link href={APP_HOME} aria-current={pathname === APP_HOME ? "page" : undefined} className={cn(item, pathname === APP_HOME ? selected : idle)}>
            <LayoutGrid aria-hidden="true" />
            <span className="max-lg:sr-only">Overview</span>
          </Link>
        </RailTip>
      </nav>

      <section aria-labelledby="tools-heading" className="flex flex-col gap-1 px-2">
        <h2 id="tools-heading" className={cn(label, "font-sans")}>
          Tools
        </h2>
        <ul className="flex flex-col gap-1">
          {TOOLS.map(({ id, label, icon: Icon }) => {
            const disabled = !activePdf;
            const chosen = !disabled && tool === id;
            return (
              <li key={id}>
                <RailTip label={label} hint={disabled ? "Open a PDF first" : undefined}>
                  {/* aria-disabled, not disabled: it stays focusable and says why it is off. */}
                  <button
                    type="button"
                    aria-disabled={disabled}
                    aria-pressed={disabled ? undefined : chosen}
                    onClick={() => !disabled && setTool(chosen ? null : id)}
                    className={cn(item, chosen ? selected : idle, disabled && "cursor-not-allowed opacity-50 hover:bg-transparent hover:text-muted-foreground")}
                  >
                    <Icon aria-hidden="true" />
                    <span className="max-lg:sr-only">{label}</span>
                    {disabled && <span className="sr-only">. Open a PDF first.</span>}
                  </button>
                </RailTip>
              </li>
            );
          })}
        </ul>
      </section>
    </aside>
  );
}
