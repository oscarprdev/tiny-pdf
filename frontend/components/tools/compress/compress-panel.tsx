"use client";

import { FileText } from "lucide-react";
import Link from "next/link";
import { useActionState } from "react";
import { useSession } from "@/components/auth/session";
import { useRefreshFiles } from "@/components/files-provider";
import { Button } from "@/components/ui/button";
import { Spinner } from "@/components/ui/spinner";
import { errorText, type StoredFile } from "@/lib/api";
import { pdfHref } from "@/lib/files";
import { displayName, formatSize } from "@/lib/format";

/** What the backend says about a compression: sizes in bytes, and how many images lost some quality. */
interface Compression {
  before: number;
  after: number;
  images: number;
}

type Result =
  | { status: "idle" }
  | { status: "done"; sizes: Compression; file?: StoredFile } // no file: it couldn't be made smaller
  | { status: "error"; message: string };

/** Makes a smaller copy of the PDF, and shows its size before and after. */
export function CompressPanel({ pdfId }: { pdfId: string }) {
  const refresh = useRefreshFiles();
  const { store } = useSession();
  const [result, compress, pending] = useActionState(async (): Promise<Result> => {
    try {
      const { files, info } = await store.runTool<Compression>(pdfId, "compress");
      if (!info) throw new Error("The server sent no sizes. Try again.");
      if (files.length > 0) refresh();
      return { status: "done", sizes: info, file: files[0] };
    } catch (e) {
      return { status: "error", message: errorText(e) };
    }
  }, { status: "idle" });

  return (
    <form action={compress} className="flex min-h-0 flex-col gap-6">
      <div className="flex flex-col gap-2">
        <p className="text-muted-foreground">Makes a smaller copy of “{displayName(pdfId)}”. The PDF stays as it is.</p>
        <p className="text-xs text-muted-foreground">Photos may lose a little quality. Text stays as sharp as it was.</p>
      </div>

      <Button type="submit" disabled={pending}>
        {pending && <Spinner />}
        {pending ? "Compressing…" : "Compress"}
      </Button>

      <div role="status" aria-live="polite">
        {result.status === "done" && !pending && <Done sizes={result.sizes} file={result.file} />}
      </div>
      {result.status === "error" && !pending && (
        <p role="alert" className="text-destructive">
          {result.message}
        </p>
      )}
    </form>
  );
}

/** "66% smaller". */
function saved({ before, after }: Compression) {
  const percent = Math.floor((1 - after / before) * 100);
  return percent < 1 ? "less than 1% smaller" : `${percent}% smaller`;
}

function Done({ sizes, file }: { sizes: Compression; file?: StoredFile }) {
  return (
    <div className="flex flex-col gap-2">
      <dl className="flex flex-col gap-2 rounded-tile bg-secondary p-3 tabular-nums">
        <div className="flex justify-between gap-3">
          <dt className="text-muted-foreground">Before</dt>
          <dd>{formatSize(sizes.before)}</dd>
        </div>
        <div className="flex justify-between gap-3">
          <dt className="text-muted-foreground">After</dt>
          <dd className="font-medium">{formatSize(sizes.after)}</dd>
        </div>
      </dl>

      {!file && <p className="text-muted-foreground">This PDF can’t be made any smaller, so no new file was made.</p>}
      {file && (
        <>
          <p className="text-xs text-muted-foreground tabular-nums">
            {saved(sizes)}
            {sizes.images > 0 && ` · ${sizes.images === 1 ? "1 image" : `${sizes.images} images`} recompressed`}
          </p>
          <Link
            href={pdfHref(file.id)}
            className="flex min-w-0 items-center gap-3 rounded-tile bg-secondary p-3 outline-none transition-colors hover:bg-accent focus-visible:ring-3 focus-visible:ring-ring/50"
          >
            <FileText aria-hidden="true" className="size-5 shrink-0" />
            <span className="truncate font-medium" title={file.name}>
              {file.name}
            </span>
          </Link>
        </>
      )}
    </div>
  );
}
