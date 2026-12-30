"use client";

import { Check, FileText, Pencil } from "lucide-react";
import Link from "next/link";
import { useActionState } from "react";
import { useSession } from "@/components/auth/session";
import { DownloadButton } from "@/components/download-button";
import { useRefreshFiles } from "@/components/files-provider";
import { Button, buttonClass } from "@/components/ui/button";
import { Spinner } from "@/components/ui/spinner";
import { useToolAccess } from "@/components/tools/use-tool-access";
import { errorText, type StoredFile } from "@/lib/api";
import { fileHref, fileKind } from "@/lib/files";
import { displayName, formatSize } from "@/lib/format";
import { openTab } from "@/lib/tabs";
import type { ToolAccess } from "@/lib/tools";
import { FORMATS, type Format } from "./formats";

type Result = { status: "idle" } | { status: "done"; file: StoredFile; format?: Format } | { status: "error"; message: string };

/** Said instead of the hint of a format that can't be chosen. */
const REASONS: Record<Exclude<ToolAccess, "ok">, string> = {
  "sign-in": "Sign in to use this format.",
  unavailable: "Not available on this server.",
};

/**
 * Choose a format, convert. The result is a new file in the library, so the
 * PDF is never changed. The new file gets a tab right away, and the panel
 * offers to edit it or download it.
 */
export function ConvertPanel({ pdfId }: { pdfId: string }) {
  const refresh = useRefreshFiles();
  const { store, signIn } = useSession();
  const accessTo = useToolAccess();
  const formats = FORMATS.map((format) => ({ ...format, access: accessTo(`convert/${format.id}`) }));
  const first = formats.find((f) => f.access === "ok");
  const [result, convert, pending] = useActionState(async (_: Result, form: FormData): Promise<Result> => {
    try {
      const to = String(form.get("format"));
      const file = await store.convert(pdfId, to);
      refresh();
      openTab(file.id);
      return { status: "done", file, format: FORMATS.find((f) => f.id === to) };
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
        {formats.map(({ id, label, extension, hint, icon: Icon, access }) => (
          <label
            key={id}
            className="group flex cursor-pointer items-center gap-3 rounded-tile bg-secondary p-3 transition-colors hover:bg-accent has-checked:bg-accent has-disabled:cursor-default has-disabled:hover:bg-secondary has-focus-visible:ring-3 has-focus-visible:ring-ring/50"
          >
            <input type="radio" name="format" value={id} defaultChecked={id === first?.id} disabled={access !== "ok"} className="sr-only" />
            <Icon aria-hidden="true" className="size-5 shrink-0 group-has-disabled:opacity-50" />
            <span className="flex min-w-0 flex-col">
              <span className="font-medium group-has-disabled:opacity-50">
                {label} <span className="font-normal text-muted-foreground">{extension}</span>
              </span>
              <span className="text-xs text-muted-foreground">{access === "ok" ? hint : REASONS[access]}</span>
            </span>
            <Check aria-hidden="true" className="ms-auto size-4 shrink-0 opacity-0 group-has-checked:opacity-100" />
          </label>
        ))}
        {formats.some((f) => f.access === "sign-in") && (
          <Button variant="ghost" size="sm" className="self-start" onClick={signIn}>
            Sign in
          </Button>
        )}
      </fieldset>

      <Button type="submit" disabled={pending || !first}>
        {pending && <Spinner />}
        {pending ? "Converting…" : "Convert"}
      </Button>

      <div role="status" aria-live="polite">
        {result.status === "done" && !pending && <Done file={result.file} format={result.format} />}
      </div>
      {result.status === "error" && !pending && (
        <p role="alert" className="text-destructive">
          {result.message}
        </p>
      )}
    </form>
  );
}

function Done({ file, format }: { file: StoredFile; format?: Format }) {
  const Icon = format?.icon ?? FileText;
  const editable = fileKind(file.id) === "docx";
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
        <Link href={fileHref(file.id)} className={buttonClass({ variant: "secondary", size: "sm" })}>
          {editable ? <Pencil aria-hidden="true" /> : <FileText aria-hidden="true" />}
          {editable ? "Edit" : "Open"}
        </Link>
        <DownloadButton id={file.id} variant="secondary" size="sm" className="items-start" />
      </div>
    </div>
  );
}
