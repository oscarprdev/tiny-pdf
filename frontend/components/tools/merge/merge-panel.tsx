"use client";

import { FileText } from "lucide-react";
import Link from "next/link";
import { startTransition, Suspense, useActionState, useState, type FormEvent } from "react";
import { useSession } from "@/components/auth/session";
import { useFiles, useRefreshFiles } from "@/components/files-provider";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { Spinner } from "@/components/ui/spinner";
import { errorText, type StoredFile } from "@/lib/api";
import { fileKind, pdfHref } from "@/lib/files";
import { displayName, formatSize } from "@/lib/format";

/** The most PDFs one merge takes; the backend turns down more. */
const MAX_PICKED = 20;

type Result = { status: "idle" } | { status: "done"; file: StoredFile } | { status: "error"; message: string };

/**
 * Choose PDFs from the library to put after this one, in the order they are
 * chosen. The result is a new PDF in the library, so none of them is changed.
 */
export function MergePanel({ pdfId }: { pdfId: string }) {
  const refresh = useRefreshFiles();
  const { store } = useSession();
  const [picked, setPicked] = useState<string[]>([]);
  const [result, merge, pending] = useActionState(async (): Promise<Result> => {
    try {
      const file = await store.combine(pdfId, picked);
      setPicked([]);
      refresh();
      return { status: "done", file };
    } catch (e) {
      return { status: "error", message: errorText(e) };
    }
  }, { status: "idle" });

  const toggle = (id: string) => setPicked((now) => (now.includes(id) ? now.filter((p) => p !== id) : [...now, id]));

  // Not <form action>: React resets the form after an action, and the boxes
  // would no longer show what the state says.
  const submit = (event: FormEvent) => {
    event.preventDefault();
    startTransition(merge);
  };

  return (
    <form onSubmit={submit} className="flex min-h-0 flex-col gap-6">
      <p className="text-muted-foreground">
        Makes a new PDF with “{displayName(pdfId)}” followed by the PDFs you choose. They all stay as they are.
      </p>

      <fieldset disabled={pending} className="flex min-h-0 min-w-0 flex-col gap-2">
        <legend className="pb-2 text-xs text-muted-foreground">Add after it, in this order</legend>
        <Suspense fallback={<PickerSkeleton />}>
          <Picker pdfId={pdfId} picked={picked} onToggle={toggle} />
        </Suspense>
      </fieldset>

      <Button type="submit" disabled={pending || picked.length === 0}>
        {pending && <Spinner />}
        {pending ? "Merging…" : "Merge"}
      </Button>

      <div role="status" aria-live="polite">
        {result.status === "done" && !pending && <Done file={result.file} />}
      </div>
      {result.status === "error" && !pending && (
        <p role="alert" className="text-destructive">
          {result.message}
        </p>
      )}
    </form>
  );
}

function Picker({ pdfId, picked, onToggle }: { pdfId: string; picked: string[]; onToggle: (id: string) => void }) {
  const others = useFiles().filter((f) => fileKind(f.id) === "pdf" && f.id !== pdfId);
  if (others.length === 0) {
    return <p className="text-muted-foreground">There are no other PDFs yet. Upload one from the overview to merge it.</p>;
  }
  return (
    <ul className="flex min-h-0 flex-col gap-2 overflow-y-auto">
      {others.map((file) => {
        const place = picked.indexOf(file.id) + 1;
        return (
          <li key={file.id}>
            <label className="group flex cursor-pointer items-center gap-3 rounded-tile bg-secondary p-3 transition-colors hover:bg-accent has-checked:bg-accent has-disabled:cursor-default has-disabled:opacity-50 has-focus-visible:ring-3 has-focus-visible:ring-ring/50">
              <input
                type="checkbox"
                checked={place > 0}
                disabled={place === 0 && picked.length >= MAX_PICKED}
                onChange={() => onToggle(file.id)}
                className="sr-only"
              />
              <FileText aria-hidden="true" className="size-5 shrink-0" />
              <span className="flex min-w-0 flex-col">
                <span className="truncate font-medium" title={file.name}>
                  {file.name}
                </span>
                <span className="text-xs text-muted-foreground tabular-nums">{formatSize(file.size)}</span>
              </span>
              <span
                aria-hidden="true"
                className="ms-auto grid size-6 shrink-0 place-items-center rounded-pill text-xs font-medium tabular-nums group-has-checked:bg-primary group-has-checked:text-primary-foreground"
              >
                {place > 0 && place}
              </span>
            </label>
          </li>
        );
      })}
    </ul>
  );
}

function PickerSkeleton() {
  return (
    <div role="status" aria-label="Loading your PDFs" className="flex flex-col gap-2">
      {Array.from({ length: 3 }, (_, i) => (
        <Skeleton key={i} className="h-[4.25rem]" />
      ))}
    </div>
  );
}

function Done({ file }: { file: StoredFile }) {
  return (
    <div className="flex flex-col gap-2">
      <p className="text-xs text-muted-foreground">PDF created</p>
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
    </div>
  );
}
