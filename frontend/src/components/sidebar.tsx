import { $, component$, sync$, useSignal, type QRL } from "@builder.io/qwik";
import { formatDate, formatSize, type PdfFile } from "../api";
import { Icon } from "./icons";

interface Props {
  files: PdfFile[];
  selected: string;
  uploading: boolean;
  pending: string[]; // files still to upload, the first one is uploading
  listing: boolean; // the list is loading for the first time
  dragging: string; // id of the file being dragged, "" when none
  onSelect$: QRL<(id: string) => void>;
  onUpload$: QRL<(files: File[]) => void>;
  onDelete$: QRL<(id: string) => void>;
  onDrag$: QRL<(id: string) => void>; // a file started (id) or stopped ("") being dragged
  onDropOn$: QRL<(target: string) => void>; // the dragged file was dropped on target
  user?: string; // who is signed in, "" or missing when the backend needs no sign-in
  onSignOut$?: QRL<() => void>;
}

// The browser only lets a drag be set up while its event is being handled,
// which a lazy Qwik handler is too late for, so this one runs synchronously.
const startDrag = sync$((e: DragEvent, el: HTMLElement) => {
  e.dataTransfer!.effectAllowed = "copy";
  e.dataTransfer!.setData("application/x-tinypdf", el.dataset.id ?? "");
});

export const Sidebar = component$<Props>(
  ({
    files,
    selected,
    uploading,
    pending,
    listing,
    dragging,
    user,
    onSelect$,
    onUpload$,
    onDelete$,
    onDrag$,
    onDropOn$,
    onSignOut$,
  }) => {
    const over = useSignal(""); // the file under the dragged one

    return (
      <aside class="sidebar">
        <div class="inner">
        <header class="brand">tiny-pdf</header>
        <label class={["button upload", uploading && "busy"]}>
          <input
            type="file"
            accept="application/pdf,.pdf"
            multiple
            hidden
            onChange$={(_, el) => {
              const picked = Array.from(el.files ?? []);
              el.value = "";
              if (picked.length) onUpload$(picked);
            }}
          />
          {uploading ? (
            <>
              <span class="spinner" aria-hidden="true" /> Uploading
            </>
          ) : (
            <>
              <Icon name="plus" /> Upload
            </>
          )}
        </label>
        <h3 class="group-label list-label">
          Files {files.length > 0 && <span class="muted small">{files.length}</span>}
        </h3>
        <nav class="files">
          {listing && (
            <p class="muted pad" aria-busy="true">
              <span class="spinner" aria-hidden="true" /> Loading files
            </p>
          )}
          {!listing && files.length === 0 && pending.length === 0 && (
            <p class="muted pad">No PDFs yet. Upload one or drop it anywhere on this page.</p>
          )}
          {pending.map((name, i) => (
            <div key={`pending-${i}-${name}`} class="file pending" aria-busy="true">
              <span class="file-name" title={name}>
                {name}
              </span>
              <span class="small muted">
                {i === 0 ? (
                  <>
                    <span class="spinner" aria-hidden="true" /> Uploading
                  </>
                ) : (
                  "Waiting"
                )}
              </span>
            </div>
          ))}
          {files
            .filter((f, i) => files.findIndex((g) => g.id === f.id) === i)
            .map((f) => {
            const target = over.value === f.id && !!dragging && dragging !== f.id;
            return (
              <div
                key={f.id}
                class={["file", f.id === selected && "active", f.id === dragging && "lifted", target && "drop"]}
                draggable
                data-id={f.id}
                preventdefault:dragover
                preventdefault:drop
                onDragStart$={[startDrag, $(() => onDrag$(f.id))]}
                onDragEnd$={() => {
                  over.value = "";
                  onDrag$("");
                }}
                onDragOver$={() => (over.value = f.id)}
                onDragLeave$={() => {
                  if (over.value === f.id) over.value = "";
                }}
                onDrop$={() => {
                  over.value = "";
                  onDropOn$(f.id);
                }}
                onClick$={(e) => !(e.target as HTMLElement).closest(".row-action") && onSelect$(f.id)}
              >
                <span class="file-name" title={f.name}>
                  {f.name}
                </span>
                <span class={["small", target ? "drop-label" : "muted"]}>
                  {target ? "Drop to add here" : `${formatSize(f.size)} · ${formatDate(f.updated)}`}
                </span>
                <button
                  class="ibtn secondary row-action"
                  aria-label={`Delete “${f.name}”`}
                  title="Delete"
                  onClick$={() => onDelete$(f.id)}
                >
                  <Icon name="trash" />
                </button>
              </div>
            );
          })}
        </nav>
        {files.length > 1 && <p class="foot muted small">Drag a PDF onto another to merge them.</p>}
        {user && (
          <div class="account">
            <span class="small muted" title={user}>
              {user}
            </span>
            <button class="button ghost sm muted" onClick$={() => onSignOut$?.()}>
              Sign out
            </button>
          </div>
        )}
        </div>
      </aside>
    );
  },
);
