"use client";

import { CloudUpload, Pencil, Trash2 } from "lucide-react";
import Link from "next/link";
import { useRef, useState } from "react";
import { IconChip } from "@/components/ui/icon-chip";
import { useSession } from "@/components/auth/session";
import { Menu } from "@/components/ui/menu";
import { Spinner } from "@/components/ui/spinner";
import { useDownload } from "@/components/use-download";
import type { StoredFile } from "@/lib/api";
import { canOpen, fileHref, fileKind, KINDS } from "@/lib/files";
import { formatDate, formatSize } from "@/lib/format";
import { DeleteDialog, RenameDialog, SaveDialog } from "./file-dialogs";

type Action = "edit" | "save" | "delete";

const card =
  "flex w-full min-w-0 flex-col gap-3 rounded-tile border bg-muted p-2 text-start outline-none transition-colors group-hover:bg-card focus-visible:ring-3 focus-visible:ring-ring";

/**
 * A file in the grid. The card of a PDF or a document is a real link, so it
 * opens in a new tab with Cmd or Ctrl; any other file is downloaded. The
 * three-dots menu over its corner (shown on hover or focus, always on touch)
 * edits the name, deletes it, or for an admin saves a copy to the bucket, each
 * through a dialog.
 */
export function FileCard({ file }: { file: StoredFile }) {
  const { admin, canSave } = useSession();
  const [action, setAction] = useState<Action | null>(null);
  const trigger = useRef<HTMLButtonElement | null>(null);

  // The item that opened the dialog is gone with the menu, so the focus goes back to the trigger.
  const close = () => {
    setAction(null);
    trigger.current?.focus();
  };

  return (
    <div className="group relative min-w-0">
      {canOpen(file.id) ? (
        <Link href={fileHref(file.id)} className={card}>
          <CardBody file={file} />
        </Link>
      ) : (
        <DownloadCard file={file} />
      )}
      <Menu
        label={`Actions for ${file.name}`}
        triggerRef={trigger}
        className="absolute end-4 top-4 opacity-0 transition-opacity group-hover:opacity-100 group-focus-within:opacity-100 aria-expanded:opacity-100 pointer-coarse:opacity-100"
        items={[
          { label: "Edit", icon: Pencil, onSelect: () => setAction("edit") },
          // Only an admin is offered the bucket; the backend refuses everyone else.
          ...(admin
            ? [{ label: "Save", icon: CloudUpload, onSelect: () => setAction("save"), disabled: !canSave, hint: canSave ? undefined : "Not set up" }]
            : []),
          { label: "Delete", icon: Trash2, onSelect: () => setAction("delete"), destructive: true },
        ]}
      />
      {action === "edit" && <RenameDialog file={file} onClose={close} />}
      {action === "save" && <SaveDialog file={file} onClose={close} />}
      {action === "delete" && <DeleteDialog file={file} onClose={close} />}
    </div>
  );
}

/** The card of a file that has no view: a click downloads it. */
function DownloadCard({ file }: { file: StoredFile }) {
  const { download, pending, error } = useDownload(file.id);
  return (
    <>
      <button type="button" onClick={() => !pending && download()} aria-disabled={pending} title={`Download “${file.name}”`} className={card}>
        <span className="sr-only">Download</span>
        <CardBody file={file} pending={pending} />
      </button>
      {error && (
        <p role="alert" className="px-3 text-xs text-destructive">
          {error}
        </p>
      )}
    </>
  );
}

function CardBody({ file, pending }: { file: StoredFile; pending?: boolean }) {
  const { icon: Icon, label } = KINDS[fileKind(file.id)];
  return (
    <>
      <span className="grid aspect-[3/4] place-items-center rounded-icon bg-background text-muted-foreground">
        <span className="flex flex-col items-center gap-2">
          {pending ? <Spinner className="size-8" /> : <IconChip icon={Icon} className="size-11" />}
          <span className="text-xs">{label}</span>
        </span>
      </span>
      <span className="flex min-w-0 flex-col px-1">
        <span className="truncate font-medium" title={file.name}>
          {file.name}
        </span>
        <span className="truncate text-xs text-muted-foreground tabular-nums">
          {formatSize(file.size)} · {formatDate(file.updated)}
        </span>
      </span>
    </>
  );
}
