"use client";

import { Ellipsis, type LucideIcon } from "lucide-react";
import { useEffect, useId, useRef, useState, type KeyboardEvent, type RefObject, type ToggleEvent } from "react";
import { cn } from "@/lib/utils";
import { buttonClass } from "./button";

export interface MenuItem {
  label: string;
  icon: LucideIcon;
  onSelect: () => void;
  destructive?: boolean;
  disabled?: boolean;
  hint?: string; // why it is off, shown next to the label
}

interface Props {
  label: string; // the trigger's accessible name, like “Actions for report.pdf”
  items: MenuItem[];
  triggerRef?: RefObject<HTMLButtonElement | null>; // to give the trigger the focus back after a dialog
  className?: string; // for the trigger
}

const GAP = 4; // px between the trigger and the list

/**
 * A three-dots button that opens a list of actions. The list is a platform
 * popover: it closes on Escape and on a click outside, and sits above the
 * page, so no scrolling container cuts it off.
 */
export function Menu({ label, items, triggerRef, className }: Props) {
  const id = useId();
  const list = useRef<HTMLDivElement>(null);
  const own = useRef<HTMLButtonElement | null>(null);
  const trigger = triggerRef ?? own;
  const [open, setOpen] = useState(false);

  // The list is fixed to the window, so a scroll would leave it behind: it closes instead.
  useEffect(() => {
    if (!open) return;
    const close = () => list.current?.hidePopover();
    window.addEventListener("scroll", close, true);
    window.addEventListener("resize", close);
    return () => {
      window.removeEventListener("scroll", close, true);
      window.removeEventListener("resize", close);
    };
  }, [open]);

  // Below the trigger, its end edge on the trigger's.
  const place = (e: ToggleEvent<HTMLDivElement>) => {
    if (e.newState !== "open" || !trigger.current) return;
    const at = trigger.current.getBoundingClientRect();
    e.currentTarget.style.top = `${at.bottom + GAP}px`;
    e.currentTarget.style.right = `${document.documentElement.clientWidth - at.right}px`;
  };

  // Once it shows: above the trigger if it runs off the bottom, and the focus on the first item.
  const toggled = (e: ToggleEvent<HTMLDivElement>) => {
    const isOpen = e.newState === "open";
    setOpen(isOpen);
    if (!isOpen || !trigger.current) return;
    const el = e.currentTarget;
    const box = el.getBoundingClientRect();
    if (box.bottom > window.innerHeight - 8) {
      el.style.top = `${Math.max(8, trigger.current.getBoundingClientRect().top - box.height - GAP)}px`;
    }
    el.querySelector<HTMLElement>('[role="menuitem"]')?.focus();
  };

  const keys = (e: KeyboardEvent<HTMLDivElement>) => {
    if (e.key === "Tab") {
      list.current?.hidePopover();
      return;
    }
    const all = Array.from(e.currentTarget.querySelectorAll<HTMLElement>('[role="menuitem"]'));
    const at = all.indexOf(document.activeElement as HTMLElement);
    const next = ({ ArrowDown: at + 1, ArrowUp: at - 1, Home: 0, End: all.length - 1 } as Record<string, number>)[e.key];
    if (next === undefined) return;
    e.preventDefault();
    all[(next + all.length) % all.length]?.focus();
  };

  return (
    <>
      <button
        ref={trigger}
        type="button"
        popoverTarget={id}
        aria-label={label}
        aria-haspopup="menu"
        aria-expanded={open}
        className={buttonClass({ variant: "secondary", size: "icon-sm", className: cn("bg-muted", className) })}
      >
        <Ellipsis aria-hidden="true" />
      </button>
      {/* No display utilities here: the popover's own display:none hides it while closed. */}
      <div
        ref={list}
        id={id}
        popover="auto"
        role="menu"
        aria-label={label}
        onBeforeToggle={place}
        onToggle={toggled}
        onKeyDown={keys}
        className="inset-auto m-0 min-w-48 rounded-tile border bg-popover p-1 text-foreground shadow-2xl shadow-black/40"
      >
        <div className="flex flex-col gap-0.5">
          {items.map(({ label: text, icon: Icon, onSelect, destructive, disabled, hint }) => (
            <button
              key={text}
              type="button"
              role="menuitem"
              aria-disabled={disabled || undefined}
              onClick={() => {
                if (disabled) return;
                list.current?.hidePopover();
                onSelect();
              }}
              className={cn(
                "flex h-9 w-full items-center gap-3 rounded-icon px-3 text-start text-sm outline-none transition-colors [&_svg]:size-4 [&_svg]:shrink-0",
                destructive ? "text-destructive" : "text-foreground",
                disabled ? "cursor-not-allowed opacity-40 focus-visible:bg-accent/60" : "hover:bg-accent focus-visible:bg-accent",
              )}
            >
              <Icon aria-hidden="true" />
              <span className="flex-1">{text}</span>
              {hint && <span className="text-xs text-muted-foreground">{hint}</span>}
            </button>
          ))}
        </div>
      </div>
    </>
  );
}
