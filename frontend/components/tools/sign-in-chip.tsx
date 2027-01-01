import { Lock } from "lucide-react";
import { cn } from "@/lib/utils";

/**
 * Marks something that asks for a sign-in, over its top-right corner; the
 * parent is relative. It is not a button, and the parent says the same to
 * screen readers. compact shows only the lock below lg, where the sidebar is icons.
 */
export function SignInChip({ compact = false }: { compact?: boolean }) {
  return (
    <span
      aria-hidden="true"
      className="pointer-events-none absolute -top-1.5 end-1 flex items-center gap-1 rounded-pill bg-cream px-1.5 text-xs font-semibold whitespace-nowrap text-cream-foreground [&_svg]:size-3!"
    >
      <Lock />
      <span className={cn(compact && "max-lg:hidden")}>Sign in required</span>
    </span>
  );
}
