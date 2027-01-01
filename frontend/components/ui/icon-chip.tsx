import type { LucideIcon } from "lucide-react";
import { cn } from "@/lib/utils";

/** The cream square an icon sits on. */
export function IconChip({ icon: Icon, className }: { icon: LucideIcon; className?: string }) {
  return (
    <span aria-hidden="true" className={cn("grid size-9 shrink-0 place-items-center rounded-icon bg-cream text-cream-foreground", className)}>
      <Icon className="size-[1.125rem]" />
    </span>
  );
}
