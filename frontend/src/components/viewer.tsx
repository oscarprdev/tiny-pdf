import { component$, useSignal, type QRL } from "@builder.io/qwik";
import { type Page, type PdfFile, type TextSelection } from "../api";
import { AddMenu } from "./add-menu";

export type ViewMode = "edit" | "original";

interface Props {
  file?: PdfFile;
  mode: ViewMode;
  pages: Page[];
  rendering: boolean;
  pdfUrl: string;
  downloadUrl: string;
  viewing: string; // label of the old version shown, "" for the current file
  status: string;
  error: string;
  others: PdfFile[]; // the PDFs that can be added to this one
  dragName: string; // name of the PDF being dragged over, "" when none
  onMode$: QRL<(mode: ViewMode) => void>;
  onUpdate$: QRL<(sel: TextSelection) => void>;
  onExitVersion$: QRL<() => void>;
  onAdd$: QRL<(id: string) => void>;
  onAddFile$: QRL<(file: File) => void>;
  onDrop$: QRL<() => void>; // the dragged PDF was dropped on the viewer
}

interface Tip {
  x: number;
  y: number;
  sel: TextSelection;
}

const statusText: Record<string, string> = { saving: "Saving…", saved: "Saved", error: "Error" };

// readSelection maps the browser selection onto the PDF: which text runs
// (data-r) it starts and ends in, and the UTF-16 offsets inside them.
function readSelection(): Tip | null {
  const s = window.getSelection();
  if (!s || s.isCollapsed || !s.rangeCount) return null;
  const range = s.getRangeAt(0);
  const pageOf = (n: Node) => (n instanceof Element ? n : n.parentElement)?.closest<HTMLElement>("[data-page]");
  const page = pageOf(range.startContainer);
  if (!page || page !== pageOf(range.endContainer)) return null;

  const offsetIn = (el: Element, node: Node, offset: number, fallback: number) =>
    node.nodeType === Node.TEXT_NODE && el.contains(node) ? offset : fallback;
  const parts = [...page.querySelectorAll("text[data-r]")]
    .filter((t) => range.intersectsNode(t))
    .map((t) => {
      const text = t.textContent ?? "";
      return {
        run: Number(t.getAttribute("data-r")),
        text,
        from: offsetIn(t, range.startContainer, range.startOffset, 0),
        to: offsetIn(t, range.endContainer, range.endOffset, text.length),
      };
    });
  // Drop runs the range only touches at their edges.
  while (parts.length && parts[0].from >= parts[0].text.length) parts.shift();
  while (parts.length && parts[parts.length - 1].to <= 0) parts.pop();
  if (!parts.length) return null;
  parts.forEach((p, i) => {
    if (i > 0) p.from = 0;
    if (i < parts.length - 1) p.to = p.text.length;
  });
  const selected = parts.map((p) => p.text.slice(p.from, p.to)).join("");
  if (!selected.trim()) return null;

  const first = parts[0];
  const last = parts[parts.length - 1];
  const rect = range.getBoundingClientRect();
  return {
    x: rect.left + rect.width / 2,
    y: rect.top,
    sel: {
      page: Number(page.dataset.page),
      start: { run: first.run, offset: first.from },
      end: { run: last.run, offset: last.to },
      selected,
    },
  };
}

export const Viewer = component$<Props>((props) => {
  const tip = useSignal<Tip | null>(null);
  const dropping = useSignal(false);
  const { file, mode, pages } = props;

  return (
    <main class="viewer">
      <header class="panel-head">
        <span class="file-name">{file?.name ?? "No PDF selected"}</span>
        <span class={["status", props.status]} title={props.error}>
          {props.error || statusText[props.status] || ""}
        </span>
        {file && (
          <div class="actions">
            {!props.viewing && <AddMenu files={props.others} onAdd$={props.onAdd$} onAddFile$={props.onAddFile$} />}
            <a class="button primary" href={props.downloadUrl}>
              Download
            </a>
          </div>
        )}
      </header>
      {file && (
        <div class="viewbar">
          <span class="group-label">View</span>
          <div class="toggle">
            {(["edit", "original"] as const).map((m) => (
              <button key={m} class={{ on: mode === m }} onClick$={() => props.onMode$(m)}>
                {m === "edit" ? "Editor" : "Preview"}
              </button>
            ))}
          </div>
          <span class="muted small">
            {mode === "edit" ? "Select text on a page to change it" : "The PDF as a PDF viewer shows it"}
          </span>
        </div>
      )}

      {!file && <div class="empty muted">Upload a PDF to start editing.</div>}
      {file && props.viewing && (
        <div class="version-banner">
          <span>
            Viewing <strong>{props.viewing}</strong>, read only
          </span>
          <button class="button" onClick$={() => props.onExitVersion$()}>
            Back to current
          </button>
        </div>
      )}
      {file && mode === "original" && (
        <iframe key={file.id} class="pdf" title={file.name} src={props.pdfUrl} />
      )}
      {file && mode === "edit" && (
        <div
          class="pages"
          onMouseUp$={() => setTimeout(() => (tip.value = props.viewing ? null : readSelection()))}
          onScroll$={() => (tip.value = null)}
          onKeyDown$={(e) => e.key === "Escape" && (tip.value = null)}
        >
          {pages.length === 0 && (
            <p class={["pad", props.error && !props.rendering ? "page-error" : "muted"]}>
              {props.rendering ? "Rendering…" : props.error || "No pages."}
            </p>
          )}
          {pages.map((p, i) => (
            <div
              key={`${file.id}-${i}`}
              class="page"
              data-page={i}
              style={{ aspectRatio: `${p.width} / ${p.height}` }}
              dangerouslySetInnerHTML={p.svg}
            />
          ))}
        </div>
      )}
      {file && props.dragName && !props.viewing && (
        <div
          class={["drop-zone", dropping.value && "over"]}
          preventdefault:dragover
          preventdefault:drop
          onDragOver$={() => (dropping.value = true)}
          onDragLeave$={() => (dropping.value = false)}
          onDrop$={() => {
            dropping.value = false;
            props.onDrop$();
          }}
        >
          <p>
            Drop to add <strong>{props.dragName}</strong>
            <br />
            to the end of {file.name}
          </p>
        </div>
      )}
      {tip.value && mode === "edit" && (
        <button
          class="tip"
          style={{ left: `${tip.value.x}px`, top: `${tip.value.y}px` }}
          preventdefault:mousedown
          onClick$={() => {
            const sel = tip.value!.sel;
            tip.value = null;
            window.getSelection()?.removeAllRanges();
            props.onUpdate$(sel);
          }}
        >
          Update
        </button>
      )}
    </main>
  );
});
