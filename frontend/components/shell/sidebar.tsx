"use client";

import { FileText, LayoutGrid, LogIn, LogOut } from "lucide-react";
import Link from "next/link";
import { usePathname } from "next/navigation";
import { useSession } from "@/components/auth/session";
import { TOOLS } from "@/components/tools/registry";
import { Button } from "@/components/ui/button";
import { RailTip } from "@/components/ui/rail-tip";
import { useActivePdf } from "@/lib/use-active-file";
import { cn } from "@/lib/utils";
import { useWorkspace } from "./workspace";

const item =
  "flex h-9 w-full items-center gap-3 rounded-pill px-3 text-sm outline-none transition-colors focus-visible:ring-3 focus-visible:ring-ring/50 max-lg:justify-center max-lg:px-0 [&_svg]:size-4 [&_svg]:shrink-0";
const idle = "text-muted-foreground hover:bg-accent/60 hover:text-foreground";
const selected = "bg-accent text-foreground";

/** On the left: the overview, and the actions that work on the open PDF. */
export function Sidebar() {
  const pathname = usePathname();
  const activePdf = useActivePdf();
  const { tool, setTool } = useWorkspace();
  const { user, guest, signIn, signOut } = useSession();

  return (
    <aside className="flex w-14 shrink-0 flex-col gap-6 py-2 lg:w-60">
      <div className="flex h-9 items-center gap-2 px-3 font-semibold max-lg:justify-center max-lg:px-0">
        <FileText aria-hidden="true" className="size-5 shrink-0" />
        <span className="max-lg:sr-only">tiny-pdf</span>
      </div>

      <nav aria-label="Main" className="px-2 max-lg:px-1">
        <RailTip label="Overview">
          <Link href="/" aria-current={pathname === "/" ? "page" : undefined} className={cn(item, pathname === "/" ? selected : idle)}>
            <LayoutGrid aria-hidden="true" />
            <span className="max-lg:sr-only">Overview</span>
          </Link>
        </RailTip>
      </nav>

      <section aria-labelledby="tools-heading" className="flex flex-col gap-1 px-2 max-lg:px-1">
        <h2 id="tools-heading" className="px-3 pb-1 text-xs text-muted-foreground max-lg:sr-only">
          Tools
        </h2>
        <ul className="flex flex-col gap-1">
          {TOOLS.map(({ id, label, icon: Icon }) => {
            const disabled = !activePdf;
            const chosen = !disabled && tool === id;
            return (
              <li key={id}>
                <RailTip label={disabled ? `${label}. Open a PDF first` : label}>
                  {/* aria-disabled, not disabled: it stays focusable and says why it is off. */}
                  <button
                    type="button"
                    aria-disabled={disabled}
                    aria-pressed={disabled ? undefined : chosen}
                    onClick={() => !disabled && setTool(chosen ? null : id)}
                    className={cn(item, chosen ? selected : idle, disabled && "cursor-not-allowed opacity-40 hover:bg-transparent hover:text-muted-foreground")}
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
        {!activePdf && <p className="px-3 pt-1 text-xs text-muted-foreground max-lg:sr-only">Open a PDF to use the tools.</p>}
      </section>

      {guest && (
        <div className="mt-auto flex flex-col gap-1 px-2 max-lg:px-1">
          <p className="px-3 text-xs text-muted-foreground max-lg:sr-only">Guest · files stay in this browser</p>
          <RailTip label="Sign in">
            <button type="button" onClick={signIn} className={cn(item, idle)}>
              <LogIn aria-hidden="true" />
              <span className="max-lg:sr-only">Sign in</span>
            </button>
          </RailTip>
        </div>
      )}

      {user && (
        <div className="mt-auto flex items-center gap-1 px-2 max-lg:flex-col max-lg:px-1">
          <span className="min-w-0 flex-1 truncate ps-3 text-xs text-muted-foreground max-lg:sr-only" title={user.email}>
            {user.email}
          </span>
          <Button variant="ghost" size="icon-sm" aria-label="Sign out" onClick={signOut}>
            <LogOut />
          </Button>
        </div>
      )}
    </aside>
  );
}
