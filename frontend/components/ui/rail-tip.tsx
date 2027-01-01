import type { ReactNode } from "react";
import { cn } from "@/lib/utils";

interface Props {
  label: string; // the item's name, shown while the sidebar is only icons (below lg)
  hint?: string; // something the item does not say itself, shown at every width
  id?: string; // for aria-describedby, when the hint is not otherwise announced
  side?: "end" | "bottom" | "bottom-end";
  children: ReactNode;
}

const sides = {
  end: "start-full top-1/2 ms-2 -translate-y-1/2",
  bottom: "start-1/2 top-full mt-2 -translate-x-1/2 text-center rtl:translate-x-1/2",
  "bottom-end": "end-0 top-full mt-2",
};

/**
 * A tip that appears on hover or focus. The item keeps its own accessible name;
 * this is for sighted users.
 */
export function RailTip({ label, hint, id, side = "end", children }: Props) {
  return (
    <span className="group/tip relative flex">
      {children}
      {(label || hint) && (
        <span
          aria-hidden="true"
          className={cn(
            "pointer-events-none absolute z-30 w-max max-w-56 rounded-icon bg-cream px-2.5 py-1 text-xs text-cream-foreground opacity-0 transition-opacity group-has-focus-visible/tip:opacity-100 group-hover/tip:opacity-100",
            sides[side],
            !hint && "hidden max-lg:block",
          )}
        >
          {hint ? (
            <>
              {label && <span className="lg:hidden">{label}. </span>}
              <span id={id}>{hint}</span>
            </>
          ) : (
            label
          )}
        </span>
      )}
    </span>
  );
}
