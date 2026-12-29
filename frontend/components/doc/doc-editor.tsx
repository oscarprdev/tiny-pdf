"use client";

import { useCallback, useRef } from "react";
import { DownloadButton } from "@/components/download-button";
import { Button } from "@/components/ui/button";
import type { WordDoc } from "@/lib/api";
import { readBlocks } from "@/lib/doc-dom";
import { displayName } from "@/lib/format";
import { cn } from "@/lib/utils";
import { DocHeader } from "./doc-header";
import { DocSheet } from "./doc-sheet";
import { DocToolbar } from "./doc-toolbar";
import { useAutosave, type SaveState } from "./use-autosave";

const STATUS: Record<SaveState, string> = {
  saved: "Saved",
  unsaved: "Unsaved changes",
  saving: "Saving…",
  error: "Couldn’t save.",
};

/** A converted document: edit its text, and download it as a file. Changes save by themselves. */
export function DocEditor({ id, doc }: { id: string; doc: WordDoc }) {
  const sheet = useRef<HTMLDivElement | null>(null);
  const read = useCallback(() => (sheet.current ? readBlocks(sheet.current) : null), []);
  const { state, error, touch, flush } = useAutosave(id, doc.source, read);

  return (
    <>
      <DocHeader name={displayName(id)}>
        <p role="status" className={cn("text-xs", state === "error" ? "text-destructive" : "text-muted-foreground")} title={state === "error" ? error : undefined}>
          {STATUS[state]}
          {state === "error" && <span className="sr-only"> {error}</span>}
        </p>
        {state === "error" && (
          <Button variant="ghost" size="sm" onClick={() => void flush()}>
            Try again
          </Button>
        )}
        {/* The file is written from what is stored, so the edits are saved first. */}
        <DownloadButton id={id} before={flush} />
      </DocHeader>
      <DocToolbar sheet={sheet} onEdit={touch} />
      <div className="min-h-0 flex-1 overflow-auto px-6 pb-12">
        <DocSheet id={id} doc={doc} sheet={sheet} onEdit={touch} onLeave={() => void flush()} />
      </div>
    </>
  );
}
