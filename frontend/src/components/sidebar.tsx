import { component$, type QRL } from "@builder.io/qwik";
import { formatSize, type PdfFile } from "../api";

interface Props {
  files: PdfFile[];
  selected: string;
  uploading: boolean;
  onSelect$: QRL<(id: string) => void>;
  onUpload$: QRL<(files: File[]) => void>;
  onDelete$: QRL<(id: string) => void>;
}

export const Sidebar = component$<Props>(({ files, selected, uploading, onSelect$, onUpload$, onDelete$ }) => (
  <aside class="sidebar">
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
    <nav class="files">
      {files.length === 0 && <p class="muted pad">No PDFs yet. Upload or drop one anywhere.</p>}
      {files.map((f) => (
        <div key={f.id} class={["file", f.id === selected && "active"]} onClick$={(e) => !(e.target as HTMLElement).closest(".icon") && onSelect$(f.id)}>
          <span class="file-name" title={f.name}>
            {f.name}
          </span>
          <span class="muted small">
            {formatSize(f.size)} · {new Date(f.updated).toLocaleDateString()}
          </span>
          <button class="icon" title="Delete" onClick$={() => onDelete$(f.id)}>
            ×
          </button>
        </div>
      ))}
    </nav>
  </aside>
));
