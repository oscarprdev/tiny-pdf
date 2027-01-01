import { ArrowDown, ArrowUp, Check, Copy, RotateCw, Trash2 } from "lucide-react";
import { useId, type ComponentProps } from "react";
import { Button } from "@/components/ui/button";
import type { Page } from "@/lib/api";
import { cn } from "@/lib/utils";
import { PageThumbnail } from "./page-thumbnail";
import type { Item } from "./pages";

export type Action = "up" | "down" | "rotate" | "duplicate" | "delete";

interface Props extends Omit<ComponentProps<"li">, "onSelect"> {
  item: Item;
  page: Page;
  position: number; // from 1
  disabled: Record<Action, boolean>;
  selected: boolean;
  onSelect: () => void;
  onAction: (action: Action) => void;
}

const ACTIONS = [
  { action: "up", label: "Move up", Icon: ArrowUp },
  { action: "down", label: "Move down", Icon: ArrowDown },
  { action: "rotate", label: "Turn clockwise", Icon: RotateCw },
  { action: "duplicate", label: "Duplicate", Icon: Copy },
  { action: "delete", label: "Delete", Icon: Trash2 },
] as const;

/** One page of the new PDF: its drawing, which also selects it, and what can be done with it. */
export function PageRow({ item, page, position, disabled, selected, onSelect, onAction, className, ...props }: Props) {
  const nameId = useId();
  return (
    <li
      data-key={item.key}
      className={cn("flex cursor-grab items-center gap-3 rounded-tile border p-2 transition-colors", selected ? "border-brand bg-accent" : "bg-card", className)}
      {...props}
    >
      <label className="group relative shrink-0 cursor-pointer rounded-icon has-focus-visible:ring-3 has-focus-visible:ring-ring">
        <input type="checkbox" checked={selected} onChange={onSelect} aria-label="Select" aria-describedby={nameId} className="sr-only" />
        <PageThumbnail page={page} rotate={item.rotate} prefix={`organize-${item.key}`} />
        <span
          aria-hidden="true"
          className="absolute start-0 top-0 grid size-5 place-items-center rounded-pill bg-popover text-popover group-has-checked:bg-brand group-has-checked:text-brand-foreground"
        >
          <Check className="size-3.5" />
        </span>
      </label>
      <div className="flex min-w-0 flex-col gap-1">
        <p id={nameId} className="truncate px-2 text-xs tabular-nums">
          <span className="font-medium">Page {item.page}</span>
          <span className="text-muted-foreground">
            {" "}
            · position {position}
            {item.rotate > 0 && ` · turned ${item.rotate}°`}
          </span>
        </p>
        <div className="flex">
          {ACTIONS.map(({ action, label, Icon }) => (
            <Button
              key={action}
              variant="ghost"
              size="icon-sm"
              data-action={action}
              aria-label={label}
              aria-describedby={nameId}
              title={label}
              disabled={disabled[action]}
              onClick={() => onAction(action)}
            >
              <Icon />
            </Button>
          ))}
        </div>
      </div>
    </li>
  );
}
