"use client";

import { Bold, Italic, Underline } from "lucide-react";
import { useCallback, useEffect, useRef, useSyncExternalStore, type RefObject } from "react";
import { Button } from "@/components/ui/button";
import { Select } from "@/components/ui/select";
import { cn } from "@/lib/utils";

const BLOCK_STYLES = [
  { value: "p", label: "Paragraph" },
  { value: "h1", label: "Heading 1" },
  { value: "h2", label: "Heading 2" },
  { value: "h3", label: "Heading 3" },
] as const;

const STYLES = [
  { command: "bold", label: "Bold", icon: Bold, flag: "b" },
  { command: "italic", label: "Italic", icon: Italic, flag: "i" },
  { command: "underline", label: "Underline", icon: Underline, flag: "u" },
] as const;

/** What the selection looks like, as "b i p": the styles on and the kind of block. Empty when the selection is elsewhere. */
function formatOf(sheet: HTMLElement | null): string {
  const selection = document.getSelection();
  const at = selection?.anchorNode;
  if (!sheet || !at || !sheet.contains(at)) return "";
  const el = at instanceof Element ? at : at.parentElement;
  const block = el?.closest("p, h1, h2, h3")?.tagName.toLowerCase() ?? "p";
  const on = STYLES.filter((s) => document.queryCommandState(s.command)).map((s) => s.flag);
  return [...on, block].join(" ");
}

function subscribe(onChange: () => void) {
  document.addEventListener("selectionchange", onChange);
  return () => document.removeEventListener("selectionchange", onChange);
}

/** Bold, italic, underline and the kind of block, for the selection in the sheet. */
export function DocToolbar({ sheet, onEdit }: { sheet: RefObject<HTMLDivElement | null>; onEdit: () => void }) {
  const format = useSyncExternalStore(
    subscribe,
    () => formatOf(sheet.current),
    () => "",
  );
  const flags = format.split(" ");
  const block = flags.find((f) => BLOCK_STYLES.some((b) => b.value === f)) ?? "p";

  // Using the select takes the selection away in some browsers, so the last one in the sheet is kept.
  const last = useRef<Range | null>(null);
  useEffect(() => {
    const keep = () => {
      const selection = document.getSelection();
      if (selection?.rangeCount && sheet.current?.contains(selection.anchorNode)) last.current = selection.getRangeAt(0).cloneRange();
    };
    document.addEventListener("selectionchange", keep);
    return () => document.removeEventListener("selectionchange", keep);
  }, [sheet]);

  const run = useCallback(
    (command: string, value?: string) => {
      const el = sheet.current;
      if (!el) return;
      const selection = document.getSelection();
      if (last.current && !el.contains(selection?.anchorNode ?? null)) {
        selection?.removeAllRanges();
        selection?.addRange(last.current);
      }
      el.focus({ preventScroll: true });
      document.execCommand(command, false, value);
      onEdit();
    },
    [sheet, onEdit],
  );

  return (
    <div role="toolbar" aria-label="Formatting" className="mx-6 mb-3 flex w-fit shrink-0 items-center gap-1 rounded-pill border bg-muted p-1">
      {STYLES.map(({ command, label, icon: Icon, flag }) => {
        const on = flags.includes(flag);
        return (
          <Button
            key={command}
            variant="ghost"
            size="icon-sm"
            aria-label={label}
            aria-pressed={on}
            title={label}
            className={cn(on && "bg-accent text-foreground")}
            onMouseDown={(e) => e.preventDefault()} // a click must not take the focus, or the selection is lost
            onClick={() => run(command)}
          >
            <Icon />
          </Button>
        );
      })}
      <Select
        aria-label="Kind of text"
        className="ms-2 h-8"
        value={block}
        onChange={(e) => run("formatBlock", `<${e.target.value}>`)}
      >
        {BLOCK_STYLES.map(({ value, label }) => (
          <option key={value} value={value}>
            {label}
          </option>
        ))}
      </Select>
    </div>
  );
}
