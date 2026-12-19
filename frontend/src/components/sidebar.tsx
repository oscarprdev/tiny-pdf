import { $, component$, sync$, useSignal, type QRL } from "@builder.io/qwik";
import { formatSize, type PdfFile } from "../api";

interface Props {
  files: PdfFile[];
  selected: string;
  uploading: boolean;
  dragging: string; // id of the file being dragged, "" when none
  onSelect$: QRL<(id: string) => void>;
  onUpload$: QRL<(files: File[]) => void>;
  onDelete$: QRL<(id: string) => void>;
  onDrag$: QRL<(id: string) => void>; // a file started (id) or stopped ("") being dragged
  onDropOn$: QRL<(target: string) => void>; // the dragged file was dropped on target
}

// The browser only lets a drag be set up while its event is being handled,
// which a lazy Qwik handler is too late for, so this one runs synchronously.
const startDrag = sync$((e: DragEvent, el: HTMLElement) => {
  e.dataTransfer!.effectAllowed = "copy";
  e.dataTransfer!.setData("application/x-tinypdf", el.dataset.id ?? "");
});

export const Sidebar = component$<Props>(
  ({ files, selected, uploading, dragging, onSelect$, onUpload$, onDelete$, onDrag$, onDropOn$ }) => {
    const over = useSignal(""); // the file under the dragged one

    return (
      <aside class="sidebar">
        <div class="inner">
        <header class="brand">tiny-pdf</header>
        <label class={["upload", uploading && "busy"]}>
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
          {uploading ? "Uploading…" : "+ Upload PDF"}
        </label>
        <h3 class="group-label list-label">Files{files.length > 0 && ` · ${files.length}`}</h3>
        <nav class="files">
          {files.length === 0 && <p class="muted pad">No PDFs yet. Upload or drop one anywhere.</p>}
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
                onClick$={(e) => !(e.target as HTMLElement).closest(".icon") && onSelect$(f.id)}
              >
                <span class="file-name" title={f.name}>
                  {f.name}
                </span>
                <span class={["small", target ? "drop-label" : "muted"]}>
                  {target ? "Drop to add here" : `${formatSize(f.size)} · ${new Date(f.updated).toLocaleDateString()}`}
                </span>
                <button class="icon" title="Delete" onClick$={() => onDelete$(f.id)}>
                  ×
                </button>
              </div>
            );
          })}
        </nav>
        {files.length > 1 && <p class="foot muted small">Drag a PDF onto another to merge them.</p>}
        </div>
      </aside>
    );
  },
);
