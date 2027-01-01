"use client";

import { CircleAlert, Info, X } from "lucide-react";
import { useEffect, useRef, useSyncExternalStore, type FocusEvent } from "react";
import { dismiss, getServerToasts, getToasts, hold, resume, subscribe, type ShownToast } from "@/lib/toast";
import { cn } from "@/lib/utils";
import { Button } from "./button";

/**
 * The toasts, at the bottom of the window. The shell has one and so does every
 * dialog: a modal dialog covers the rest of the page and makes it inert.
 */
export function Toaster() {
  const toasts = useSyncExternalStore(subscribe, getToasts, getServerToasts);
  const region = useRef<HTMLDivElement>(null);
  const before = useRef<HTMLElement | null>(null); // what had the focus before a toast took it

  const focused = (e: FocusEvent) => {
    const from = e.relatedTarget;
    if (from instanceof HTMLElement && !e.currentTarget.contains(from)) before.current = from;
  };

  // The focus would be lost with the toast that holds it: it goes to another one, or back.
  const close = (key: string, card: HTMLElement) => {
    if (card.contains(document.activeElement)) {
      const other = Array.from(region.current?.querySelectorAll<HTMLElement>("[data-close]") ?? []).find((b) => !card.contains(b));
      if (other) other.focus();
      else if (before.current?.isConnected) before.current.focus();
    }
    dismiss(key);
  };

  return (
    // Always here, empty or not, so that what is added to it is announced.
    <div
      ref={region}
      aria-live="polite"
      onFocus={focused}
      className="pointer-events-none fixed inset-x-0 bottom-3 z-40 mx-auto flex max-h-[50dvh] w-[min(28rem,calc(100%-1rem))] flex-col gap-2 overflow-y-auto p-1 empty:hidden"
    >
      {toasts.map((t) => (
        <Card key={t.id} toast={t} onClose={close} />
      ))}
    </div>
  );
}

function Card({ toast: { key, kind, title, message, action }, onClose }: { toast: ShownToast; onClose: (key: string, card: HTMLElement) => void }) {
  const card = useRef<HTMLDivElement>(null);
  const hovered = useRef(false);
  const focused = useRef(false);
  const update = () => (hovered.current || focused.current ? hold(key) : resume(key));
  const Icon = kind === "error" ? CircleAlert : Info;

  // A dialog can close under the pointer, and nothing then says it left.
  useEffect(
    () => () => {
      if (hovered.current || focused.current) resume(key);
    },
    [key],
  );

  return (
    <div
      ref={card}
      role={kind === "error" ? "alert" : "status"}
      onPointerEnter={() => {
        hovered.current = true;
        update();
      }}
      onPointerLeave={() => {
        hovered.current = false;
        update();
      }}
      onFocus={() => {
        focused.current = true;
        update();
      }}
      onBlur={(e) => {
        if (e.currentTarget.contains(e.relatedTarget)) return;
        focused.current = false;
        update();
      }}
      className="pointer-events-auto flex shrink-0 items-start gap-3 rounded-tile border bg-popover p-3 text-start text-sm text-foreground shadow-2xl shadow-black/40 transition-[opacity,translate] motion-reduce:transition-none starting:translate-y-2 starting:opacity-0"
    >
      <Icon aria-hidden="true" className={cn("mt-0.5 size-4 shrink-0", kind === "error" ? "text-destructive" : "text-muted-foreground")} />
      <div className="flex min-w-0 flex-1 flex-col items-start gap-1">
        <p className="font-semibold wrap-break-word">{title}</p>
        {message && <p className="whitespace-pre-line text-muted-foreground wrap-break-word">{message}</p>}
        {action && (
          <Button
            variant="secondary"
            size="sm"
            className="mt-1"
            onClick={() => {
              if (card.current) onClose(key, card.current);
              action.run();
            }}
          >
            {action.label}
          </Button>
        )}
      </div>
      <Button variant="ghost" size="icon-sm" data-close aria-label="Dismiss" onClick={() => card.current && onClose(key, card.current)}>
        <X aria-hidden="true" />
      </Button>
    </div>
  );
}
