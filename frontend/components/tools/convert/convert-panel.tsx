"use client";

import { Check, FileText, Pencil } from "lucide-react";
import Link from "next/link";
import { useActionState, useState } from "react";
import { IconChip } from "@/components/ui/icon-chip";
import { RailTip } from "@/components/ui/rail-tip";
import { choiceRow, linkRow } from "@/components/ui/row";
import { useSession } from "@/components/auth/session";
import { DownloadButton } from "@/components/download-button";
import { useRefreshFiles } from "@/components/files-provider";
import { Button, buttonClass } from "@/components/ui/button";
import { Spinner } from "@/components/ui/spinner";
import { SignInChip } from "@/components/tools/sign-in-chip";
import { useToolAccess } from "@/components/tools/use-tool-access";
import { useErrorToast } from "@/components/use-error-toast";
import type { StoredFile } from "@/lib/api";
import { canOpen, fileHref, fileKind, KINDS } from "@/lib/files";
import { displayName, formatSize } from "@/lib/format";
import { cn } from "@/lib/utils";
import { openTab } from "@/lib/tabs";
import { signInLast } from "@/lib/tools";
import { dismiss } from "@/lib/toast";
import { FORMATS } from "./formats";

type Result = { status: "idle" } | { status: "done"; file: StoredFile };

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
  const listed = signInLast(formats, (f) => f.access);
  const [picked, setPicked] = useState("");
  const chosen = usable.find((f) => f.id === picked) ?? usable[0];
  const report = useErrorToast();
  const [result, convert, pending] = useActionState(async (_: Result, form: FormData): Promise<Result> => {
    const key = `convert:${pdfId}`;
    dismiss(key);
    try {
      const file = await store.convert(pdfId, String(form.get("format")));
      refresh();
      if (canOpen(file.id)) openTab(file.id);
      return { status: "done", file };
    } catch (e) {
      report(key, `Couldn’t convert “${displayName(pdfId)}”`, e);
      return { status: "idle" };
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
        {listed.map(({ id, label, hint, icon: Icon, access }) => {
          const locked = access === "sign-in";
          const body = (
            <>
              <IconChip icon={Icon} className={locked ? "opacity-50" : "group-has-disabled:opacity-50"} />
              <span className="flex min-w-0 flex-col">
                <span className={cn("font-medium", locked ? "opacity-50" : "group-has-disabled:opacity-50")}>
                  {label} <span className="font-normal text-muted-foreground">.{id}</span>
                </span>
                <span className="text-xs text-muted-foreground">{access === "unavailable" ? "Not available on this server." : hint}</span>
                {locked && <span className="sr-only">Sign in to use this format.</span>}
              </span>
            </>
          );
          // Not a radio: a disabled one can't be focused to say why, and an aria-disabled one could still be picked.
          // The tip goes below, as the form scrolls and would cut one beside the row.
          return locked ? (
            <RailTip key={id} label="" hint="Sign in to use this format" side="bottom">
              <button type="button" aria-disabled="true" className={cn(linkRow, "relative w-full cursor-not-allowed text-start hover:bg-card")}>
                {body}
                <SignInChip />
              </button>
            </RailTip>
          ) : (
            <label key={id} className={`${choiceRow} has-disabled:cursor-default has-disabled:hover:bg-card`}>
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
              {body}
              <Check aria-hidden="true" className="ms-auto size-4 shrink-0 opacity-0 group-has-checked:opacity-100" />
            </label>
          );
        })}
        {formats.some((f) => f.access === "sign-in") && (
          <div className="flex items-center justify-between gap-2 pt-1">
            <p className="text-xs text-muted-foreground">Sign in to use the other formats.</p>
            <Button variant="secondary" size="sm" onClick={() => signIn()}>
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
    </form>
  );
}

function Done({ file }: { file: StoredFile }) {
  const kind = fileKind(file.id);
  const { icon: Icon, opens } = KINDS[kind];
  const editable = kind === "docx";
  return (
    <div className="flex flex-col gap-3 rounded-tile border bg-card p-3">
      <div className="flex min-w-0 items-center gap-3">
        <IconChip icon={Icon} />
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
        <DownloadButton id={file.id} variant="secondary" size="sm" />
      </div>
    </div>
  );
}
