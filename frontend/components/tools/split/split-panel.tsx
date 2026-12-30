"use client";

import { Check, FileText } from "lucide-react";
import Link from "next/link";
import { startTransition, useActionState, useId, useState, type FormEvent } from "react";
import { useSession } from "@/components/auth/session";
import { useRefreshFiles } from "@/components/files-provider";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Spinner } from "@/components/ui/spinner";
import { errorText, type SplitHow, type StoredFile } from "@/lib/api";
import { pdfHref } from "@/lib/files";
import { displayName, formatSize } from "@/lib/format";

type SplitMode = SplitHow["mode"];

/** The ways to split a PDF. The id is the mode the backend is asked for. */
const SPLIT_MODES: readonly { id: SplitMode; label: string; hint: string }[] = [
  { id: "pages", label: "Every page", hint: "One PDF for each page." },
  { id: "ranges", label: "Page ranges", hint: "Choose the pages for each PDF." },
];

type Result = { status: "idle" } | { status: "done"; files: StoredFile[] } | { status: "error"; message: string };

/**
 * Choose how to cut, split. The result is new PDFs in the library, so the PDF
 * is never changed; the panel lists them so each can be opened.
 */
export function SplitPanel({ pdfId }: { pdfId: string }) {
  const refresh = useRefreshFiles();
  const { store } = useSession();
  const [mode, setMode] = useState<SplitMode>("pages");
  const rangesId = useId();
  const hintId = useId();
  const [result, split, pending] = useActionState(async (_: Result, form: FormData): Promise<Result> => {
    try {
      const files = await store.split(pdfId, mode === "pages" ? { mode } : { mode, ranges: String(form.get("ranges") ?? "") });
      refresh();
      return { status: "done", files };
    } catch (e) {
      return { status: "error", message: errorText(e) };
    }
  }, { status: "idle" });
  const failed = result.status === "error" && !pending;

  // Not <form action>: React resets the form after an action, which would clear the ranges.
  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const form = new FormData(event.currentTarget); // read before the fields are disabled
    startTransition(() => split(form));
  };

  return (
    <form onSubmit={submit} className="flex min-h-0 flex-col gap-6">
      <p className="text-muted-foreground">Makes new PDFs from “{displayName(pdfId)}”. The PDF stays as it is.</p>

      <fieldset disabled={pending} className="flex flex-col gap-2">
        <legend className="pb-2 text-xs text-muted-foreground">Split into</legend>
        {SPLIT_MODES.map(({ id, label, hint }) => (
          <label
            key={id}
            className="group flex cursor-pointer items-center gap-3 rounded-tile bg-secondary p-3 transition-colors hover:bg-accent has-checked:bg-accent has-focus-visible:ring-3 has-focus-visible:ring-ring/50"
          >
            <input type="radio" name="mode" value={id} checked={mode === id} onChange={() => setMode(id)} className="sr-only" />
            <span className="flex min-w-0 flex-col">
              <span className="font-medium">{label}</span>
              <span className="text-xs text-muted-foreground">{hint}</span>
            </span>
            <Check aria-hidden="true" className="ms-auto size-4 shrink-0 opacity-0 group-has-checked:opacity-100" />
          </label>
        ))}
      </fieldset>

      {mode === "ranges" && (
        <div className="flex flex-col gap-2">
          <label htmlFor={rangesId} className="text-xs text-muted-foreground">
            Pages
          </label>
          <Input
            id={rangesId}
            name="ranges"
            placeholder="1-3, 5, 7-9"
            autoComplete="off"
            spellCheck={false}
            autoFocus
            disabled={pending}
            aria-invalid={failed ? true : undefined}
            aria-describedby={hintId}
          />
          <p id={hintId} className="text-xs text-muted-foreground">
            Separate ranges with commas. Each one becomes its own PDF.
          </p>
        </div>
      )}

      <Button type="submit" disabled={pending}>
        {pending && <Spinner />}
        {pending ? "Splitting…" : "Split"}
      </Button>

      <div role="status" aria-live="polite" className="flex min-h-0 flex-col">
        {result.status === "done" && !pending && <Done files={result.files} />}
      </div>
      {failed && (
        <p role="alert" className="text-destructive">
          {result.message}
        </p>
      )}
    </form>
  );
}

function Done({ files }: { files: StoredFile[] }) {
  return (
    <div className="flex min-h-0 flex-col gap-2">
      <p className="text-xs text-muted-foreground tabular-nums">{files.length === 1 ? "1 PDF created" : `${files.length} PDFs created`}</p>
      <ul className="flex min-h-0 flex-col gap-2 overflow-y-auto">
        {files.map((file) => (
          <li key={file.id}>
            <Link
              href={pdfHref(file.id)}
              className="flex min-w-0 items-center gap-3 rounded-tile bg-secondary p-3 outline-none transition-colors hover:bg-accent focus-visible:ring-3 focus-visible:ring-ring/50"
            >
              <FileText aria-hidden="true" className="size-5 shrink-0" />
              <span className="flex min-w-0 flex-col">
                <span className="truncate font-medium" title={file.name}>
                  {file.name}
                </span>
                <span className="text-xs text-muted-foreground tabular-nums">{formatSize(file.size)}</span>
              </span>
            </Link>
          </li>
        ))}
      </ul>
    </div>
  );
}
