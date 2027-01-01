import type { ComponentProps } from "react";
import { cn } from "@/lib/utils";

/** A one-line text field. Give it a <label> or an aria-label. */
export function Input({ className, type = "text", ...props }: ComponentProps<"input">) {
  return (
    <input
      type={type}
      className={cn(
        "h-10 w-full min-w-0 rounded-pill border border-input bg-background px-4 text-base outline-none transition-colors sm:text-sm",
        "placeholder:text-muted-foreground focus-visible:ring-3 focus-visible:ring-ring aria-invalid:border-destructive",
        className,
      )}
      {...props}
    />
  );
}
