"use client";

import { X } from "lucide-react";
import { TOOLS } from "@/components/tools/registry";
import { ToolGate } from "@/components/tools/tool-gate";
import { useToolAccess } from "@/components/tools/use-tool-access";
import { Button } from "@/components/ui/button";
import { useActivePdf } from "@/lib/use-active-file";
import { useWorkspace } from "./workspace";

/**
 * On the right: the details of the action chosen on the left. It is closed on
 * the overview and while no action is chosen. Below xl it floats over the
 * main view instead of taking room from it.
 */
export function RightPanel() {
  const activePdf = useActivePdf();
  const { tool, setTool } = useWorkspace();
  const accessTo = useToolAccess();
  const current = TOOLS.find((t) => t.id === tool);
  if (!activePdf || !current) return null;
  const { label, Panel, backend } = current;
  const access = accessTo(backend);

  return (
    <aside
      aria-labelledby="panel-heading"
      className="fixed inset-y-2 end-2 z-20 flex min-h-0 w-80 max-w-[calc(100%-1rem)] flex-col gap-6 rounded-panel bg-popover p-4 shadow-2xl xl:static xl:z-auto xl:bg-muted xl:shadow-none"
    >
      <header className="flex items-center justify-between gap-2">
        <h2 id="panel-heading" className="text-base font-medium">
          {label}
        </h2>
        <Button variant="ghost" size="icon-sm" aria-label="Close panel" onClick={() => setTool(null)}>
          <X />
        </Button>
      </header>
      {access === "ok" ? (
        // A new PDF is a new panel, so the result of the last run does not follow it.
        <Panel key={activePdf} pdfId={activePdf} />
      ) : (
        <ToolGate label={label} access={access} />
      )}
    </aside>
  );
}
