import { FileText } from "lucide-react";
import Link from "next/link";
import { IconChip } from "@/components/ui/icon-chip";
import { linkRow } from "@/components/ui/row";
import type { StoredFile } from "@/lib/api";
import { pdfHref } from "@/lib/files";
import { formatSize } from "@/lib/format";

/** The signed copy that was made, to open it. */
export function NewCopy({ title, file }: { title: string; file: StoredFile }) {
  return (
    <div className="flex flex-col gap-2">
      <p className="text-xs text-muted-foreground wrap-break-word">{title}</p>
      <Link
        href={pdfHref(file.id)}
        className={linkRow}
      >
        <IconChip icon={FileText} />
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
