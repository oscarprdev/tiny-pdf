import { FileText } from "lucide-react";
import Link from "next/link";
import { formatDate, formatSize } from "@/lib/format";
import type { PdfFile } from "@/lib/api";
import { pdfHref } from "@/lib/use-active-pdf";

/** A PDF in the grid. It is a real link, so it opens in a new tab with Cmd or Ctrl. */
export function FileCard({ file }: { file: PdfFile }) {
  return (
    <Link
      href={pdfHref(file.id)}
      className="group flex min-w-0 flex-col gap-3 rounded-tile p-2 outline-none transition-colors hover:bg-accent/60 focus-visible:ring-3 focus-visible:ring-ring/50"
    >
      <div className="grid aspect-[3/4] place-items-center rounded-icon bg-secondary text-muted-foreground transition-colors group-hover:bg-accent">
        <FileText aria-hidden="true" className="size-8" strokeWidth={1.5} />
      </div>
      <div className="flex min-w-0 flex-col px-1">
        <span className="truncate font-medium" title={file.name}>
          {file.name}
        </span>
        <span className="truncate text-xs text-muted-foreground tabular-nums">
          {formatSize(file.size)} · {formatDate(file.updated)}
        </span>
      </div>
    </Link>
  );
}
