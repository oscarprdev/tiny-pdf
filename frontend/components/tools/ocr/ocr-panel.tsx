"use client";

import { Check, FileText } from "lucide-react";
import Link from "next/link";
import { useActionState, useState } from "react";
import { useSession } from "@/components/auth/session";
import { DownloadButton } from "@/components/download-button";
import { useRefreshFiles } from "@/components/files-provider";
import { Button, buttonClass } from "@/components/ui/button";
import { Spinner } from "@/components/ui/spinner";
import { errorText, type StoredFile } from "@/lib/api";
import { pdfHref } from "@/lib/files";
import { displayName, formatSize } from "@/lib/format";
import { openTab } from "@/lib/tabs";

/** The languages the server reads, see the Dockerfile. */
const LANGUAGES = [
  { id: "eng", label: "English" },
  { id: "spa", label: "Spanish" },
];

/** What the backend says about the pages of the PDF. */
interface Recognition {
  pages: number;
  recognized: number; // got text
  skipped: number; // had text already
  empty: number; // had none, and none was found
  unread: number; // couldn't be read whole, and were left as they are
}

type Result =
  | { status: "idle" }
  | { status: "done"; info: Recognition; file?: StoredFile } // no file: there was no text to add
  | { status: "error"; message: string };

/** Makes a copy of a scanned PDF whose words can be selected and searched. */
export function OcrPanel({ pdfId }: { pdfId: string }) {
  const refresh = useRefreshFiles();
  const { store } = useSession();
  const [languages, setLanguages] = useState(["eng"]);
  const [result, recognize, pending] = useActionState(async (): Promise<Result> => {
    try {
      const { files, info } = await store.runTool<Recognition>(pdfId, "ocr", { languages });
      if (!info) throw new Error("The server sent no page counts. Try again.");
      const [file] = files;
      if (file) {
        refresh();
        openTab(file.id);
      }
      return { status: "done", info, file };
    } catch (e) {
      return { status: "error", message: errorText(e) };
    }
  }, { status: "idle" });

  return (
    // The margin and padding leave room for the focus rings, which scrolling would cut.
    <form action={recognize} className="-m-1 flex min-h-0 flex-col gap-6 overflow-y-auto p-1">
      <div className="flex flex-col gap-2">
        <p className="text-muted-foreground">
          Makes a new PDF from “{displayName(pdfId)}” whose scanned text you can select and search. The PDF stays as it is.
        </p>
        <p className="text-xs text-muted-foreground">
          Up to 20 pages without text at a time. Pages that already have text are skipped. It can take a few minutes.
        </p>
      </div>

      <fieldset className="flex flex-col gap-2">
        <legend className="pb-2 text-xs text-muted-foreground">Language of the text</legend>
        {LANGUAGES.map(({ id, label }) => (
          <label
            key={id}
            className="group flex cursor-pointer items-center gap-3 rounded-tile bg-secondary p-3 transition-colors hover:bg-accent has-checked:bg-accent has-focus-visible:ring-3 has-focus-visible:ring-ring/50"
          >
            {/* React resets the form after each run, to the default: that has to be the last choice. */}
            <input
              type="checkbox"
              value={id}
              defaultChecked={languages.includes(id)}
              onChange={(e) => setLanguages((chosen) => (e.target.checked ? [...chosen, id] : chosen.filter((l) => l !== id)))}
              className="sr-only"
            />
            <span className="font-medium">{label}</span>
            <Check aria-hidden="true" className="ms-auto size-4 shrink-0 opacity-0 group-has-checked:opacity-100" />
          </label>
        ))}
        {languages.length === 0 && <p className="text-xs text-muted-foreground">Choose at least one language.</p>}
      </fieldset>

      <Button type="submit" disabled={pending || languages.length === 0}>
        {pending && <Spinner />}
        {pending ? "Recognizing…" : "Recognize text"}
      </Button>

      <div role="status" aria-live="polite">
        {result.status === "done" && !pending && <Done info={result.info} file={result.file} />}
      </div>
      {result.status === "error" && !pending && (
        <p role="alert" className="text-destructive">
          {result.message}
        </p>
      )}
    </form>
  );
}

const pages = (n: number) => (n === 1 ? "1 page" : `${n} pages`);

/** "Text added to 3 pages · 1 already had text". */
function summary({ recognized, skipped, empty, unread }: Recognition) {
  return [
    `Text added to ${pages(recognized)}`,
    skipped > 0 && `${skipped} already had text`,
    empty > 0 && `no text found on ${empty}`,
    unread > 0 && `${unread} couldn’t be read`,
  ]
    .filter(Boolean)
    .join(" · ");
}

/** Why no page got text. */
function nothingToAdd({ empty, unread }: Recognition) {
  if (empty > 0) return "No text was found on the pages without it";
  return unread > 0 ? "Some pages couldn’t be read, so they were left as they are" : "Every page already has text";
}

function Done({ info, file }: { info: Recognition; file?: StoredFile }) {
  if (!file) {
    return (
      <p className="text-muted-foreground">
        {nothingToAdd(info)}. No new file was made.
      </p>
    );
  }
  return (
    <div className="flex flex-col gap-3 rounded-tile bg-secondary p-3">
      <div className="flex min-w-0 items-center gap-3">
        <FileText aria-hidden="true" className="size-5 shrink-0" />
        <div className="flex min-w-0 flex-col">
          <span className="truncate font-medium" title={file.name}>
            {file.name}
          </span>
          <span className="text-xs text-muted-foreground tabular-nums">Created · {formatSize(file.size)}</span>
        </div>
      </div>
      <p className="text-xs text-muted-foreground tabular-nums">{summary(info)}</p>
      <div className="flex flex-wrap items-start gap-2">
        <Link href={pdfHref(file.id)} className={buttonClass({ variant: "secondary", size: "sm" })}>
          <FileText aria-hidden="true" />
          Open
        </Link>
        <DownloadButton id={file.id} variant="secondary" size="sm" className="items-start" />
      </div>
    </div>
  );
}
