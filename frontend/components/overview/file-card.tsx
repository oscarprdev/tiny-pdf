import Link from "next/link";
import type { StoredFile } from "@/lib/api";
import { fileHref, fileKind, KINDS } from "@/lib/files";
import { formatDate, formatSize } from "@/lib/format";

/** A file in the grid, a PDF or a document made from one. It is a real link, so it opens in a new tab with Cmd or Ctrl. */
export function FileCard({ file }: { file: StoredFile }) {
  const { icon: Icon, label } = KINDS[fileKind(file.id)];
  return (
    <Link
      href={fileHref(file.id)}
      className="group flex min-w-0 flex-col gap-3 rounded-tile p-2 outline-none transition-colors hover:bg-accent/60 focus-visible:ring-3 focus-visible:ring-ring/50"
    >
      <div className="grid aspect-[3/4] place-items-center rounded-icon bg-secondary text-muted-foreground transition-colors group-hover:bg-accent">
        <div className="flex flex-col items-center gap-2">
          <Icon aria-hidden="true" className="size-8" strokeWidth={1.5} />
          <span className="text-xs">{label}</span>
        </div>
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
