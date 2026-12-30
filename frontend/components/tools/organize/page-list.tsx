"use client";

import { FileText } from "lucide-react";
import Link from "next/link";
import { startTransition, useActionState, useCallback, useEffect, useRef, useState, type DragEvent } from "react";
import { useSession } from "@/components/auth/session";
import { useRefreshFiles } from "@/components/files-provider";
import { PicturesNotice } from "@/components/pictures-notice";
import { Button } from "@/components/ui/button";
import { Spinner } from "@/components/ui/spinner";
import { errorText, type Page, type StoredFile } from "@/lib/api";
import { pdfHref } from "@/lib/files";
import { formatSize } from "@/lib/format";
import { usePictures } from "@/lib/use-pictures";
import { PageRow, type Action } from "./page-row";
import { isOriginal, MAX_PAGES, move, original, toRequest, type Item } from "./pages";

type Result = { status: "idle" } | { status: "done"; file: StoredFile } | { status: "error"; message: string };

/**
 * The pages of the new PDF, to reorder, turn, copy and delete, and the button
 * that makes it. Extracting is selecting some and keeping only those.
 */
export function PageList({ pdfId, pages }: { pdfId: string; pages: Page[] }) {
  const refresh = useRefreshFiles();
  const { store } = useSession();
  const [items, setItems] = useState(() => original(pages.length));
  const [selected, setSelected] = useState<ReadonlySet<number>>(new Set());
  const [announcement, setAnnouncement] = useState("");
  const [over, setOver] = useState<number | null>(null); // the row a dragged page is above
  const [drawings, setDrawings] = useState(0); // bumped when rows appear, whose pictures are still to be filled in
  const nextKey = useRef(pages.length);
  const dragged = useRef<number | null>(null);
  const focus = useRef<{ key: number; action: Action } | null>(null);
  const list = useRef<HTMLUListElement>(null);

  // A new function makes usePictures look again. Pictures it has are not asked for twice.
  const picture = useCallback((ref: string, signal: AbortSignal) => store.picture(ref, signal), [store, drawings]);
  const { failure, retry } = usePictures(list, picture, "li"); // a long PDF shows a few pages at a time

  const [result, create, pending] = useActionState(async (): Promise<Result> => {
    try {
      const { files } = await store.runTool(pdfId, "organize", toRequest(items));
      refresh();
      return { status: "done", file: files[0] };
    } catch (e) {
      return { status: "error", message: errorText(e) };
    }
  }, { status: "idle" });

  // Moving a row, or disabling the button that was pressed, drops the focus. Put it back.
  useEffect(() => {
    const target = focus.current;
    if (!target) return;
    focus.current = null;
    const row = list.current?.querySelector(`[data-key="${target.key}"]`);
    const button = row?.querySelector<HTMLButtonElement>(`[data-action="${target.action}"]:enabled`);
    (button ?? row?.querySelector<HTMLButtonElement>("[data-action]:enabled"))?.focus();
  }, [items]);

  const full = items.length >= MAX_PAGES;

  function reorder(from: number, to: number) {
    setItems(move(items, from, to));
    setAnnouncement(`Page ${items[from].page} moved to position ${to + 1} of ${items.length}.`);
  }

  function act(index: number, action: Action) {
    const item = items[index];
    focus.current = { key: item.key, action };
    if (action === "up") reorder(index, index - 1);
    if (action === "down") reorder(index, index + 1);
    if (action === "rotate") {
      const rotate = (item.rotate + 90) % 360;
      setItems(items.map((it) => (it === item ? { ...it, rotate } : it)));
      setAnnouncement(rotate ? `Page ${item.page} turned ${rotate}°.` : `Page ${item.page} back upright.`);
    }
    if (action === "duplicate") {
      const copy = { ...item, key: nextKey.current++ };
      setItems(items.toSpliced(index + 1, 0, copy));
      setDrawings((n) => n + 1);
      setAnnouncement(`Page ${item.page} duplicated.`);
    }
    if (action === "delete") {
      const rest = items.toSpliced(index, 1);
      focus.current = { key: rest[Math.min(index, rest.length - 1)].key, action };
      setItems(rest);
      setSelected(without(selected, item.key));
      setAnnouncement(`Page ${item.page} deleted.`);
    }
  }

  function keepSelected() {
    const kept = items.filter((item) => selected.has(item.key));
    focus.current = { key: kept[0].key, action: "up" }; // the button pressed goes away
    setItems(kept);
    setSelected(new Set());
    setAnnouncement(`${count(kept)} kept.`);
  }

  function reset() {
    focus.current = { key: 0, action: "up" }; // the button pressed goes away
    setItems(original(pages.length));
    setSelected(new Set());
    setDrawings((n) => n + 1);
    setAnnouncement("Pages back as they were.");
  }

  function endDrag() {
    dragged.current = null;
    setOver(null);
  }

  const drag = (index: number, item: Item) => ({
    draggable: !pending,
    onDragStart: (e: DragEvent) => {
      dragged.current = item.key;
      e.dataTransfer.effectAllowed = "move";
      e.dataTransfer.setData("text/plain", `Page ${item.page}`); // Firefox starts no drag without data
    },
    onDragOver: (e: DragEvent) => {
      if (dragged.current === null) return; // a file from the computer is not ours
      e.preventDefault();
      setOver(item.key);
    },
    onDrop: (e: DragEvent) => {
      const from = items.findIndex((it) => it.key === dragged.current);
      if (from < 0) return;
      e.preventDefault();
      reorder(from, index);
      endDrag(); // the row moves, and may then never hear that the drag ended
    },
    onDragEnd: endDrag,
  });

  return (
    // Not a <form action>: React would reset it, unticking the selected pages.
    <div className="flex min-h-0 flex-col gap-4">
      <fieldset disabled={pending} className="flex min-h-0 min-w-0 flex-col gap-2">
        <legend className="sr-only">Pages of the new PDF</legend>
        <div className="flex min-h-8 items-center gap-2">
          <p className="me-auto text-xs text-muted-foreground tabular-nums">
            {selected.size > 0 ? `${selected.size} selected` : count(items)}
          </p>
          {selected.size > 0 ? (
            <>
              <Button variant="ghost" size="sm" onClick={() => setSelected(new Set())}>
                Clear
              </Button>
              <Button variant="secondary" size="sm" onClick={keepSelected}>
                Keep only selected
              </Button>
            </>
          ) : (
            !isOriginal(items, pages.length) && (
              <Button variant="ghost" size="sm" onClick={reset}>
                Reset
              </Button>
            )
          )}
        </div>
        <PicturesNotice failure={failure} onRetry={retry} />
        <ul ref={list} className="flex min-h-0 flex-col gap-2 overflow-y-auto">
          {items.map((item, i) => (
            <PageRow
              key={item.key}
              item={item}
              page={pages[item.page - 1]}
              position={i + 1}
              disabled={{ up: i === 0, down: i === items.length - 1, rotate: false, duplicate: full, delete: items.length === 1 }}
              selected={selected.has(item.key)}
              onSelect={() => setSelected(selected.has(item.key) ? without(selected, item.key) : new Set(selected).add(item.key))}
              onAction={(action) => act(i, action)}
              className={over === item.key ? "bg-accent" : undefined}
              {...drag(i, item)}
            />
          ))}
        </ul>
        {full && <p className="text-xs text-muted-foreground">A PDF made here can have up to {MAX_PAGES} pages.</p>}
      </fieldset>
      <p role="status" aria-live="polite" className="sr-only">
        {announcement}
      </p>

      <Button disabled={pending || isOriginal(items, pages.length)} onClick={() => startTransition(create)}>
        {pending && <Spinner />}
        {pending ? "Creating…" : "Create PDF"}
      </Button>

      <div role="status" aria-live="polite">
        {result.status === "done" && !pending && <Done file={result.file} />}
      </div>
      {result.status === "error" && !pending && (
        <p role="alert" className="text-destructive">
          {result.message}
        </p>
      )}
    </div>
  );
}

const count = (items: Item[]) => (items.length === 1 ? "1 page" : `${items.length} pages`);

function without(set: ReadonlySet<number>, key: number) {
  const next = new Set(set);
  next.delete(key);
  return next;
}

function Done({ file }: { file: StoredFile }) {
  return (
    <div className="flex flex-col gap-2">
      <p className="text-xs text-muted-foreground">PDF created</p>
      <Link
        href={pdfHref(file.id)}
        className="flex min-w-0 items-center gap-3 rounded-tile bg-secondary p-3 outline-none transition-colors hover:bg-accent focus-visible:ring-3 focus-visible:ring-ring/50"
      >
        <FileText aria-hidden="true" className="size-5 shrink-0" />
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
