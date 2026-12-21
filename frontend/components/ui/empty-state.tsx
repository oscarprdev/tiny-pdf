import type { LucideIcon } from "lucide-react";
import type { ReactNode } from "react";

interface Props {
  icon: LucideIcon;
  title: string;
  children?: ReactNode; // one sentence, then at most one action
}

/** What a place is, why it is empty or broken, and the next step. */
export function EmptyState({ icon: Icon, title, children }: Props) {
  return (
    <div className="flex flex-1 flex-col items-center justify-center gap-4 p-8 text-center">
      <Icon aria-hidden="true" className="size-8 text-muted-foreground" strokeWidth={1.5} />
      <div className="flex max-w-sm flex-col items-center gap-2">
        <h2 className="text-base font-medium">{title}</h2>
        {children}
      </div>
    </div>
  );
}
