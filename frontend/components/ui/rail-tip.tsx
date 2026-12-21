import type { ReactNode } from "react";

/**
 * A label that appears beside a sidebar item when the sidebar is only icons
 * (below lg). From lg up the label is on the item itself, so the tip never
 * shows. The item keeps its own accessible name; this is for sighted users.
 */
export function RailTip({ label, children }: { label: string; children: ReactNode }) {
  return (
    <span className="group/tip relative flex">
      {children}
      <span
        aria-hidden="true"
        className="pointer-events-none absolute start-full top-1/2 z-30 ms-2 hidden -translate-y-1/2 rounded-xl bg-primary px-2.5 py-1 text-xs whitespace-nowrap text-primary-foreground opacity-0 transition-opacity group-focus-within/tip:opacity-100 group-hover/tip:opacity-100 max-lg:block"
      >
        {label}
      </span>
    </span>
  );
}
