"use client";

import { Check, FileText, Pencil } from "lucide-react";
import Link from "next/link";
import { useActionState, useState } from "react";
import { useSession } from "@/components/auth/session";
import { DownloadButton } from "@/components/download-button";
import { useRefreshFiles } from "@/components/files-provider";
import { Button, buttonClass } from "@/components/ui/button";
import { Spinner } from "@/components/ui/spinner";
import { useToolAccess } from "@/components/tools/use-tool-access";
import { errorText, type StoredFile } from "@/lib/api";
import { canOpen, fileHref, fileKind, KINDS } from "@/lib/files";
import { displayName, formatSize } from "@/lib/format";
import { openTab } from "@/lib/tabs";
import { FORMATS } from "./formats";

type Result = { status: "idle" } | { status: "done"; file: StoredFile } | { status: "error"; message: string };

/**
 * Choose a format, convert. The result is a new file in the library, so the
 * PDF is never changed. One that has a view gets a tab right away, and the
 * panel offers to open it; any can be downloaded.
 */
export function ConvertPanel({ pdfId }: { pdfId: string }) {
  const refresh = useRefreshFiles();
  const { store, signIn } = useSession();
  const accessTo = useToolAccess();
  const formats = FORMATS.map((format) => ({ ...format, icon: KINDS[format.id].icon, access: accessTo(`convert/${format.id}`) }));
  const usable = formats.filter((f) => f.access === "ok");
  const [picked, setPicked] = useState("");
  const chosen = usable.find((f) => f.id === picked) ?? usable[0];
  const [result, convert, pending] = useActionState(async (_: Result, form: FormData): Promise<Result> => {
    try {
      const file = await store.convert(pdfId, String(form.get("format")));
      refresh();
      if (canOpen(file.id)) openTab(file.id);
      return { status: "done", file };
    } catch (e) {
      return { status: "error", message: errorText(e) };
    }
  }, { status: "idle" });

  return (
    // The margin and padding leave room for the focus rings, which scrolling would cut.
    <form action={convert} className="-m-1 flex min-h-0 flex-col gap-6 overflow-y-auto p-1">
      <p className="text-muted-foreground">
        Makes a new file from “{displayName(pdfId)}”. The PDF stays as it is.
      </p>

      <fieldset className="flex flex-col gap-2">
        <legend className="pb-2 text-xs text-muted-foreground">Convert to</legend>
        {formats.map(({ id, label, hint, icon: Icon, access }) => (
          <label
            key={id}
            className="group flex cursor-pointer items-center gap-3 rounded-tile bg-secondary p-3 transition-colors hover:bg-accent has-checked:bg-accent has-disabled:cursor-default has-disabled:hover:bg-secondary has-focus-visible:ring-3 has-focus-visible:ring-ring/50"
          >
            {/* React resets the form after each run, to the default: that has to be the last choice. */}
            <input
              type="radio"
              name="format"
              value={id}
              defaultChecked={id === chosen?.id}
              onChange={() => setPicked(id)}
              disabled={access !== "ok"}
              className="sr-only"
            />
            <Icon aria-hidden="true" className="size-5 shrink-0 group-has-disabled:opacity-50" />
            <span className="flex min-w-0 flex-col">
              <span className="font-medium group-has-disabled:opacity-50">
                {label} <span className="font-normal text-muted-foreground">.{id}</span>
              </span>
              <span className="text-xs text-muted-foreground">{access === "unavailable" ? "Not available on this server." : hint}</span>
              {/* Said once below for everyone who sees the list whole. */}
              {access === "sign-in" && <span className="sr-only">Sign in to use this format.</span>}
            </span>
            <Check aria-hidden="true" className="ms-auto size-4 shrink-0 opacity-0 group-has-checked:opacity-100" />
          </label>
        ))}
        {formats.some((f) => f.access === "sign-in") && (
          <div className="flex items-center justify-between gap-2 pt-1">
            <p className="text-xs text-muted-foreground">Sign in to use the other formats.</p>
            <Button variant="secondary" size="sm" onClick={signIn}>
              Sign in
            </Button>
          </div>
        )}
      </fieldset>

      <Button type="submit" disabled={pending || !chosen}>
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
  const kind = fileKind(file.id);
  const { icon: Icon, opens } = KINDS[kind];
  const editable = kind === "docx";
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
        {opens && (
          <Link href={fileHref(file.id)} className={buttonClass({ variant: "secondary", size: "sm" })}>
            {editable ? <Pencil aria-hidden="true" /> : <FileText aria-hidden="true" />}
            {editable ? "Edit" : "Open"}
          </Link>
        )}
        <DownloadButton id={file.id} variant="secondary" size="sm" className="items-start" />
      </div>
    </div>
  );
}
