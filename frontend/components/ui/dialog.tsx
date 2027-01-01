"use client";

import { useEffect, useId, useRef, type ReactNode } from "react";
import { Toaster } from "./toaster";

interface Props {
  title: string;
  onClose: () => void;
  busy?: boolean; // while a request runs, Escape and a click outside do nothing
  children: ReactNode; // a sentence, then the buttons (see DialogActions)
}

/**
 * A modal on the platform <dialog>: it keeps the focus inside, closes on
 * Escape and on a click outside, and sits above everything. It opens when it
 * mounts, so the caller renders it while it should show and drops it to close.
 */
export function Dialog({ title, onClose, busy = false, children }: Props) {
  const ref = useRef<HTMLDialogElement>(null);
  const titleId = useId();

  // showModal is the DOM's own API, so it runs once the element is there.
  useEffect(() => {
    const dialog = ref.current;
    if (dialog && !dialog.open) dialog.showModal();
  }, []);

  return (
    <dialog
      ref={ref}
      aria-labelledby={titleId}
      onCancel={(e) => {
        e.preventDefault(); // the caller closes it, by dropping it
        if (!busy) onClose();
      }}
      onClose={onClose} // a close the browser forces anyway (a second Escape) still reaches the caller
      onClick={(e) => e.target === e.currentTarget && !busy && onClose()} // the backdrop is the dialog itself
      className="m-auto w-[min(26rem,calc(100%-2rem))] max-h-[calc(100dvh-2rem)] rounded-panel border bg-popover p-0 text-foreground shadow-2xl shadow-black/40 backdrop:bg-black/60"
    >
      <div className="flex flex-col gap-4 p-6">
        <h2 id={titleId} className="text-xl font-medium wrap-break-word">
          {title}
        </h2>
        {children}
      </div>
      {/* Last, so that opening the dialog never puts the focus on a toast. */}
      <Toaster />
    </dialog>
  );
}

/** The buttons of a dialog, at its end: Cancel first, the action last. */
export function DialogActions({ children }: { children: ReactNode }) {
  return <div className="mt-2 flex flex-wrap justify-end gap-2">{children}</div>;
}
