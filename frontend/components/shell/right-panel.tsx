"use client";

import { X } from "lucide-react";
import { Button } from "@/components/ui/button";
import { TOOLS } from "@/lib/tools";
import { useActivePdf } from "@/lib/use-active-pdf";
import { useWorkspace } from "./workspace";

/**
 * On the right: the details of the action chosen on the left. It is closed on
 * the overview and while no action is chosen. Below xl it floats over the
 * main view instead of taking room from it.
 */
export function RightPanel() {
  const activePdf = useActivePdf();
  const { tool, setTool } = useWorkspace();
  const current = TOOLS.find((t) => t.id === tool);
  if (!activePdf || !current) return null;

  return (
    <aside
      aria-labelledby="panel-heading"
      className="fixed inset-y-2 end-2 z-20 flex w-80 max-w-[calc(100%-1rem)] flex-col gap-6 rounded-panel bg-popover p-4 shadow-2xl xl:static xl:z-auto xl:bg-muted xl:shadow-none"
    >
      <header className="flex items-center justify-between gap-2">
        <h2 id="panel-heading" className="text-base font-medium">
          {current.label}
        </h2>
        <Button variant="ghost" size="icon-sm" aria-label="Close panel" onClick={() => setTool(null)}>
          <X />
        </Button>
      </header>
      <p className="text-muted-foreground">The options for “{current.label}” will show here once the tool is ready.</p>
    </aside>
  );
}
