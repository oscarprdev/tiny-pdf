"use client";

import { CloudUpload, Pencil, Trash2 } from "lucide-react";
import Link from "next/link";
import { useRef, useState } from "react";
import { useSession } from "@/components/auth/session";
import { Menu } from "@/components/ui/menu";
import type { StoredFile } from "@/lib/api";
import { fileHref, fileKind, KINDS } from "@/lib/files";
import { formatDate, formatSize } from "@/lib/format";
import { DeleteDialog, RenameDialog, SaveDialog } from "./file-dialogs";

type Action = "edit" | "save" | "delete";

/**
 * A file in the grid, a PDF or a document made from one. The card is a real
 * link, so it opens in a new tab with Cmd or Ctrl. The three-dots menu over
 * its corner (shown on hover or focus, always on touch) edits the name,
 * deletes it, or for an admin saves a copy to the bucket, each through a dialog.
 */
export function FileCard({ file }: { file: StoredFile }) {
  const { icon: Icon, label } = KINDS[fileKind(file.id)];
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
      <Link
        href={fileHref(file.id)}
        className="flex min-w-0 flex-col gap-3 rounded-tile p-2 outline-none transition-colors group-hover:bg-accent/60 focus-visible:ring-3 focus-visible:ring-ring/50"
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
      {action === "save" && admin && <SaveDialog file={file} onClose={close} />}
      {action === "delete" && <DeleteDialog file={file} onClose={close} />}
    </div>
  );
}
