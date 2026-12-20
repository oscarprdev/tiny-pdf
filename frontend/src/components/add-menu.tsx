import { component$, useSignal, type QRL } from "@builder.io/qwik";
import { formatSize, type PdfFile } from "../api";
import { Icon } from "./icons";

interface Props {
  files: PdfFile[]; // the other PDFs, the ones that can be added
  onAdd$: QRL<(id: string) => void>;
  onAddFile$: QRL<(file: File) => void>;
}

/** "Add PDF": appends the pages of another PDF to the end of the open one. */
export const AddMenu = component$<Props>(({ files, onAdd$, onAddFile$ }) => {
  const open = useSignal(false);

  return (
    <div class="menu-wrap" onKeyDown$={(e) => e.key === "Escape" && (open.value = false)}>
      <button
        class={["button ghost", open.value && "on"]}
        title="Add the pages of another PDF to the end of this one"
        aria-haspopup="menu"
        aria-expanded={open.value}
        onClick$={() => (open.value = !open.value)}
      >
        <Icon name="plus" /> Add PDF
      </button>
      {open.value && (
        <>
          <div class="backdrop" onClick$={() => (open.value = false)} />
          <div class="menu" role="menu">
            <div class="menu-title">Add to the end</div>
            {files.map((f) => (
              <button
                key={f.id}
                class="menu-item"
                role="menuitem"
                onClick$={() => {
                  open.value = false;
                  onAdd$(f.id);
                }}
              >
                <span class="file-name">{f.name}</span>
                <span class="muted small">{formatSize(f.size)}</span>
              </button>
            ))}
            {files.length === 0 && <p class="muted small menu-empty">No other PDFs to add yet.</p>}
            <div class="menu-sep" />
            <label class="menu-item" role="menuitem">
              <span>From your computer</span>
              <input
                type="file"
                accept="application/pdf,.pdf"
                hidden
                onChange$={(_, el) => {
                  const file = el.files?.[0];
                  el.value = "";
                  open.value = false;
                  if (file) onAddFile$(file);
                }}
              />
            </label>
          </div>
        </>
      )}
    </div>
  );
});
