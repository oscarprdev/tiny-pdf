import type { ComponentProps } from "react";
import { cn } from "@/lib/utils";

type Variant = "primary" | "secondary" | "ghost" | "destructive";
type Size = "default" | "sm" | "lg" | "icon" | "icon-sm";

const variants: Record<Variant, string> = {
  primary: "bg-primary text-primary-foreground hover:bg-primary/90",
  secondary: "border border-input text-foreground hover:bg-accent",
  ghost: "text-muted-foreground hover:bg-accent hover:text-foreground",
  destructive: "bg-destructive/15 text-destructive hover:bg-destructive/25", // the action of a delete dialog
};

const sizes: Record<Size, string> = {
  default: "h-10 px-5",
  sm: "h-8 px-3.5",
  lg: "h-12 px-6", // the landing page
  icon: "size-10",
  "icon-sm": "size-8",
};

interface Options {
  variant?: Variant;
  size?: Size;
  className?: string;
}

/** The classes of a button, for links that look like one. */
export const buttonClass = ({ variant = "primary", size = "default", className }: Options = {}) =>
  cn(
    "inline-flex shrink-0 items-center justify-center gap-2 rounded-pill text-sm font-semibold whitespace-nowrap outline-none transition-colors",
    "focus-visible:ring-3 focus-visible:ring-ring disabled:pointer-events-none disabled:opacity-50 [&_svg]:size-4 [&_svg]:shrink-0",
    variants[variant],
    sizes[size],
    className,
  );

export function Button({ variant, size, className, type = "button", ...props }: ComponentProps<"button"> & Options) {
  return <button type={type} className={buttonClass({ variant, size, className })} {...props} />;
}
