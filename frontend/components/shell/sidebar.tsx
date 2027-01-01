"use client";

import { LayoutGrid } from "lucide-react";
import Link from "next/link";
import { usePathname } from "next/navigation";
import { TOOLS } from "@/components/tools/registry";
import { SignInChip } from "@/components/tools/sign-in-chip";
import { useToolAccess } from "@/components/tools/use-tool-access";
import { RailTip } from "@/components/ui/rail-tip";
import { APP_HOME } from "@/lib/files";
import { signInLast } from "@/lib/tools";
import { useActivePdf } from "@/lib/use-active-file";
import { cn } from "@/lib/utils";
import { AccountButton } from "./account-button";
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
  const accessTo = useToolAccess();
  const tools = signInLast(TOOLS, (t) => accessTo(t.backend));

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
          {tools.map(({ id, label, icon: Icon, backend }) => {
            // Signing in comes first: without it, opening a PDF wouldn't be enough.
            const locked = accessTo(backend) === "sign-in";
            const disabled = locked || !activePdf;
            const chosen = !disabled && tool === id;
            const why = locked ? "Sign in to use this tool" : disabled ? "Open a PDF first" : undefined;
            return (
              <li key={id}>
                <RailTip label={label} hint={why}>
                  {/* aria-disabled, not disabled: it stays focusable and says why it is off. */}
                  <button
                    type="button"
                    aria-disabled={disabled}
                    aria-pressed={disabled ? undefined : chosen}
                    onClick={() => !disabled && setTool(chosen ? null : id)}
                    className={cn(
                      item,
                      chosen ? selected : idle,
                      disabled && "cursor-not-allowed hover:bg-transparent hover:text-muted-foreground",
                      // A locked item dims its icon and name only, so that the chip stays readable.
                      locked ? "relative [&>span:not([aria-hidden])]:opacity-50 [&>svg]:opacity-50" : disabled && "opacity-50",
                    )}
                  >
                    <Icon aria-hidden="true" />
                    <span className="max-lg:sr-only">{label}</span>
                    {why && <span className="sr-only">. {why}.</span>}
                    {locked && <SignInChip compact />}
                  </button>
                </RailTip>
              </li>
            );
          })}
        </ul>
      </section>

      <AccountButton className={cn(item, idle)} />
    </aside>
  );
}
