import type { LucideIcon } from "lucide-react";
import type { ReactNode } from "react";

interface Props {
  icon: LucideIcon;
  title: string;
  as?: "h1" | "h2"; // h1 when the state stands in for a whole page
  children?: ReactNode; // one sentence, then at most one action
}

/** What a place is, why it is empty or broken, and the next step. */
export function EmptyState({ icon: Icon, title, as: Heading = "h2", children }: Props) {
  return (
    <div className="flex flex-1 flex-col items-center justify-center gap-5 p-8 text-center">
      <span className="grid size-12 place-items-center rounded-tile bg-secondary text-muted-foreground">
        <Icon aria-hidden="true" className="size-6" strokeWidth={1.5} />
      </span>
      <div className="flex max-w-sm flex-col items-center gap-2">
        <Heading className="text-base font-medium wrap-break-word">{title}</Heading>
        {children}
      </div>
    </div>
  );
}
