import { TriangleAlert, type LucideIcon } from "lucide-react";
import type { ReactNode } from "react";
import { EmptyState } from "./empty-state";

interface Props {
  icon?: LucideIcon;
  title: string;
  message: string; // why, in one sentence
  children?: ReactNode; // the one way forward
}

/** A view that couldn’t be shown: what failed, why, and one way forward. It stands in for the page. */
export function ErrorState({ icon = TriangleAlert, title, message, children }: Props) {
  return (
    <EmptyState as="h1" icon={icon} title={title}>
      <p role="alert" className="text-muted-foreground wrap-break-word">
        {message}
      </p>
      {children && <div className="mt-2 flex items-center gap-2">{children}</div>}
    </EmptyState>
  );
}
