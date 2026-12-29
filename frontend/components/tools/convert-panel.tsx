"use client";

import { Check, Pencil } from "lucide-react";
import Link from "next/link";
import { useActionState } from "react";
import { useSession } from "@/components/auth/session";
import { DownloadButton } from "@/components/download-button";
import { useRefreshFiles } from "@/components/files-provider";
import { Button, buttonClass } from "@/components/ui/button";
import { Spinner } from "@/components/ui/spinner";
import { errorText, type StoredFile } from "@/lib/api";
import { docHref } from "@/lib/files";
import { displayName, formatSize } from "@/lib/format";
import { openTab } from "@/lib/tabs";
import { FORMATS } from "@/lib/tools";

type Result = { status: "idle" } | { status: "done"; file: StoredFile } | { status: "error"; message: string };

/**
 * Choose a format, convert. The result is a new file in the library, so the
 * PDF is never changed. The new file gets a tab right away, and the panel
 * offers to edit it or download it.
 */
export function ConvertPanel({ pdfId }: { pdfId: string }) {
  const refresh = useRefreshFiles();
  const { store } = useSession();
  const [result, convert, pending] = useActionState(async (_: Result, form: FormData): Promise<Result> => {
    try {
      const file = await store.convert(pdfId, String(form.get("format")));
      refresh();
      openTab(file.id);
      return { status: "done", file };
    } catch (e) {
      return { status: "error", message: errorText(e) };
    }
  }, { status: "idle" });

  return (
    <form action={convert} className="flex flex-col gap-6">
      <p className="text-muted-foreground">
        Makes a new file from “{displayName(pdfId)}”. The PDF stays as it is.
      </p>

      <fieldset className="flex flex-col gap-2">
        <legend className="pb-2 text-xs text-muted-foreground">Convert to</legend>
        {FORMATS.map(({ id, label, extension, hint, icon: Icon }, i) => (
          <label
            key={id}
            className="group flex cursor-pointer items-center gap-3 rounded-tile bg-secondary p-3 transition-colors hover:bg-accent has-checked:bg-accent has-focus-visible:ring-3 has-focus-visible:ring-ring/50"
          >
            <input type="radio" name="format" value={id} defaultChecked={i === 0} className="sr-only" />
            <Icon aria-hidden="true" className="size-5 shrink-0" />
            <span className="flex min-w-0 flex-col">
              <span className="font-medium">
                {label} <span className="font-normal text-muted-foreground">{extension}</span>
              </span>
              <span className="text-xs text-muted-foreground">{hint}</span>
            </span>
            <Check aria-hidden="true" className="ms-auto size-4 shrink-0 opacity-0 group-has-checked:opacity-100" />
          </label>
        ))}
      </fieldset>

      <Button type="submit" disabled={pending}>
        {pending && <Spinner />}
        {pending ? "Converting…" : "Convert"}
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

function Done({ file }: { file: StoredFile }) {
  const Icon = FORMATS[0].icon;
  return (
    <div className="flex flex-col gap-3 rounded-tile bg-secondary p-3">
      <div className="flex min-w-0 items-center gap-3">
        <Icon aria-hidden="true" className="size-5 shrink-0" />
        <div className="flex min-w-0 flex-col">
          <span className="truncate font-medium" title={file.name}>
            {file.name}
          </span>
          <span className="text-xs text-muted-foreground tabular-nums">Created · {formatSize(file.size)}</span>
        </div>
      </div>
      <div className="flex flex-wrap items-start gap-2">
        <Link href={docHref(file.id)} className={buttonClass({ variant: "secondary", size: "sm" })}>
          <Pencil aria-hidden="true" />
          Edit
        </Link>
        <DownloadButton id={file.id} variant="secondary" size="sm" className="items-start" />
      </div>
    </div>
  );
}
