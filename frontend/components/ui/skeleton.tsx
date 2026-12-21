import type { ComponentProps } from "react";
import { cn } from "@/lib/utils";

/** A grey block that stands in for content that is loading. It mirrors the final layout, so nothing jumps. */
export function Skeleton({ className, ...props }: ComponentProps<"div">) {
  return <div aria-hidden="true" className={cn("animate-pulse rounded-tile bg-secondary motion-reduce:animate-none", className)} {...props} />;
}
